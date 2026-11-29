package catalog

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
)

// listing is one Restore dictionary of the fixture, under a product
// type and a build.
type listing struct {
	product, build, version, url, sha1 string
	// unknown puts it one level further down, under Unknown and
	// Universal, as the catalog does for some products.
	unknown bool
}

const urlPrefix = "https://updates.cdn-apple.com/2026FallFCS/fullrestores/093-00000/AAAA/"

func ipsw(version, build string) string {
	return urlPrefix + "UniversalMac_" + version + "_" + build + "_Restore.ipsw"
}

func sha(c byte) string { return strings.Repeat(string(c), 40) }

// fixture writes a catalog shaped like Apple's, as measured on
// 2026-11-29: MobileDeviceSoftwareVersionsByVersion, one version "1",
// MobileDeviceSoftwareVersions, the product types, their builds, and
// a Restore dictionary in each.
func fixture(ls ...listing) []byte {
	type builds map[string][]listing
	products := map[string]builds{}
	var order []string
	for _, l := range ls {
		if products[l.product] == nil {
			products[l.product] = builds{}
			order = append(order, l.product)
		}
		products[l.product][l.build] = append(products[l.product][l.build], l)
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>MobileDeviceProductTypes</key><dict><key>DFU</key><dict><key>1</key><string>VirtualMac2,1</string></dict></dict>
<key>MobileDeviceSoftwareVersionsByVersion</key><dict><key>1</key><dict><key>MobileDeviceSoftwareVersions</key><dict>
`)
	for _, p := range order {
		fmt.Fprintf(&b, "<key>%s</key><dict>\n", p)
		for build, list := range products[p] {
			for _, l := range list {
				restore := restoreXML(l)
				if l.unknown {
					fmt.Fprintf(&b, "<key>Unknown</key><dict><key>Universal</key><dict>%s</dict></dict>\n", restore)
					continue
				}
				fmt.Fprintf(&b, "<key>%s</key><dict>%s</dict>\n", build, restore)
			}
		}
		b.WriteString("</dict>\n")
	}
	b.WriteString("</dict></dict></dict></dict></plist>\n")
	return []byte(b.String())
}

func restoreXML(l listing) string {
	s := "<key>Restore</key><dict>"
	s += "<key>ProductVersion</key><string>" + l.version + "</string>"
	s += "<key>BuildVersion</key><string>" + l.build + "</string>"
	s += "<key>FirmwareURL</key><string>" + l.url + "</string>"
	if l.sha1 != "" {
		s += "<key>FirmwareSHA1</key><string>" + l.sha1 + "</string>"
	}
	s += "<key>DocumentationURL</key><string>https://example.invalid/doc</string>"
	return s + "</dict>"
}

// realShape is the shape of the measured catalog: VirtualMac2,1 lists
// its builds without a SHA-1, which other products' listings of the
// same image have.
func realShape() []listing {
	return []listing{
		{product: VirtualMac, build: "26B131", version: "27.2.1", url: ipsw("27.2.1", "26B131")},
		{product: VirtualMac, build: "26A345", version: "27.1", url: ipsw("27.1", "26A345")},
		{product: VirtualMac, build: "25F71", version: "26.5", url: ipsw("26.5", "25F71")},
		{product: "Mac14,2", build: "26B131", version: "27.2.1", url: ipsw("27.2.1", "26B131"), sha1: sha('a')},
		{product: "Mac14,2", build: "26A345", version: "27.1", url: ipsw("27.1", "26A345"), sha1: sha('b')},
		{product: "Mac13,1", build: "25F71", version: "26.5", url: ipsw("26.5", "25F71"), sha1: sha('c'), unknown: true},
	}
}

func TestParse(t *testing.T) {
	images, err := Parse(fixture(realShape()...), discard)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"26B131": sha('a'), "26A345": sha('b'), "25F71": sha('c')}
	if len(images) != len(want) {
		t.Fatalf("images %v, want %d", images, len(want))
	}
	for _, img := range images {
		if want[img.Build] != img.SHA1 || !record.ImageURL(img.URL) {
			t.Errorf("image %+v, want SHA-1 %s", img, want[img.Build])
		}
	}
}

// TestParseLeavesOut: a VirtualMac build with no SHA-1 anywhere, or with
// a field outside its form, isn't an image to pick.
func TestParseLeavesOut(t *testing.T) {
	ls := append(realShape(),
		listing{product: VirtualMac, build: "26C10", version: "27.3", url: ipsw("27.3", "26C10")},
		listing{product: VirtualMac, build: "26C20", version: "27.3.x", url: ipsw("27.3", "26C20"), sha1: sha('d')},
		listing{product: VirtualMac, build: "26C30", version: "27.3", url: ipsw("27.3", "26C30"), sha1: "ABC"},
	)
	var logs strings.Builder
	images, err := Parse(fixture(ls...), slog.New(slog.NewJSONHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	for _, img := range images {
		if strings.HasPrefix(img.Build, "26C") {
			t.Fatalf("image %+v should be left out", img)
		}
	}
	for _, build := range []string{"26C10", "26C20", "26C30"} {
		if !strings.Contains(logs.String(), `"msg":"restore image left out","rule":"download-catalog-invalid","decision":"skip","build":"\"`+build+`\""`) {
			t.Errorf("build %s left out without a log line:\n%s", build, logs.String())
		}
	}
}

// discard is the logger of the tests that don't look at the log.
var discard = slog.New(slog.DiscardHandler)

func TestParseRefuses(t *testing.T) {
	conflict := append(realShape(),
		listing{product: "Mac14,3", build: "26B131", version: "27.2.1", url: ipsw("27.2.1", "26B131"), sha1: sha('e')})
	cases := map[string][]byte{
		"two SHA-1s":      fixture(conflict...),
		"not a plist":     []byte("<html></html>"),
		"binary plist":    []byte("bplist00\x00\x01"),
		"array root":      []byte(`<plist version="1.0"><array/></plist>`),
		"no versions":     []byte(`<plist version="1.0"><dict/></plist>`),
		"two versions":    []byte(`<plist version="1.0"><dict><key>MobileDeviceSoftwareVersionsByVersion</key><dict><key>1</key><dict/><key>2</key><dict/></dict></dict></plist>`),
		"above 4 MiB":     make([]byte, MaxSize+1),
		"no product list": []byte(`<plist version="1.0"><dict><key>MobileDeviceSoftwareVersionsByVersion</key><dict><key>1</key><dict/></dict></dict></plist>`),
	}
	for name, b := range cases {
		if _, err := Parse(b, discard); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
}

func TestPick(t *testing.T) {
	images := []Image{
		{Version: "27.2.1", Build: "26B131"},
		{Version: "27.1", Build: "26A345"},
		{Version: "27.1", Build: "26A345a"},
		{Version: "26.5", Build: "25F71"},
		{Version: "27.10", Build: "26Z1"},
	}
	cases := []struct{ host, build string }{
		{"27.2.1", "26B131"},
		{"27.2", "26A345a"},
		{"27.1", "26A345a"},
		{"27.9", "26B131"},
		{"27.10.1", "26Z1"},
		{"26.5", "25F71"},
	}
	for _, tc := range cases {
		got, err := Pick(images, tc.host)
		if err != nil || got.Build != tc.build {
			t.Errorf("Pick(%s) = %+v, %v, want %s", tc.host, got, err, tc.build)
		}
	}
	for _, host := range []string{"26.4", "x", ""} {
		if got, err := Pick(images, host); !errors.Is(err, ErrNoImage) {
			t.Errorf("Pick(%q) = %+v, %v, want ErrNoImage", host, got, err)
		}
	}
}

func TestCompareBuilds(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"26B131", "26B131", 0},
		{"26B131", "26B132", -1},
		{"26C1", "26B999", 1},
		{"27A1", "26Z99", 1},
		{"26B131a", "26B131", 1},
		{"26B131a", "26B131b", -1},
		{"26B99", "26B131", -1},
	} {
		if got := CompareBuilds(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareBuilds(%s, %s) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

// FuzzParse feeds Parse arbitrary bytes. Whatever it returns is in the
// record's forms, and Pick takes it.
func FuzzParse(f *testing.F) {
	f.Add(fixture(realShape()...))
	f.Add([]byte(`<plist version="1.0"><dict/></plist>`))
	f.Add([]byte("bplist00"))
	f.Fuzz(func(t *testing.T, b []byte) {
		images, err := Parse(b, discard)
		if err != nil {
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("an error that isn't ErrInvalid: %v", err)
			}
			return
		}
		for _, img := range images {
			if !record.MacOSVersion(img.Version) || !record.Build(img.Build) || !record.SHA1(img.SHA1) || img.URL == "" {
				t.Fatalf("image %+v outside the forms", img)
			}
		}
		_, _ = Pick(images, "27.2.1")
	})
}
