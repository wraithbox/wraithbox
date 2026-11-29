// Package catalog reads Apple's restore image catalog, an XML property
// list fetched from the internet, and picks the image an image build
// installs (S17-04-restore-and-release, "The entry", steps 2 and 3).
//
// Every byte of the catalog is untrusted. Parse decodes it with
// internal/plist, which refuses binary lists and bounds the nesting, and
// keeps only entries whose fields are in the forms of
// internal/download/record. FuzzParse feeds it arbitrary bytes.
package catalog

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guesttext"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/plist"
)

// MaxSize bounds the catalog, 4 MiB (S17-04-restore-and-release, "The
// entry", step 2).
const MaxSize = 4 << 20

// VirtualMac is the product type of a macOS virtual machine. Its
// listing names the builds a VM installs.
const VirtualMac = "VirtualMac2,1"

// The keys of the catalog, as measured on 2026-11-29: a dictionary of
// catalog versions, each with a dictionary of product types, each with
// a dictionary of builds, each with a Restore dictionary.
const (
	keyByVersion  = "MobileDeviceSoftwareVersionsByVersion"
	keyVersions   = "MobileDeviceSoftwareVersions"
	keyRestore    = "Restore"
	keyProduct    = "ProductVersion"
	keyBuild      = "BuildVersion"
	keyURL        = "FirmwareURL"
	keySHA1       = "FirmwareSHA1"
	maxCandidates = 4096
)

// Image is one restore image of the catalog.
type Image struct {
	Version string
	Build   string
	URL     string
	SHA1    string
}

// ErrInvalid is the error of a catalog that isn't of the expected
// shape. ErrNoImage is the error of a catalog with no image to pick.
var (
	ErrInvalid = errors.New("the catalog isn't of the expected shape")
	ErrNoImage = errors.New("the catalog lists no image to pick")
)

// Parse decodes the catalog and returns the images listed for
// VirtualMac. The VirtualMac listing has no SHA-1, so each image takes
// the SHA-1 of the other listings of the same URL, build and version.
// Listings that disagree on it make the catalog invalid, and an image
// with no SHA-1 is left out. Each build left out is logged with its
// reason, so that a pick of an older build can be traced.
func Parse(b []byte, log *slog.Logger) ([]Image, error) {
	if len(b) > MaxSize {
		return nil, fmt.Errorf("%w: %d bytes, above %d", ErrInvalid, len(b), MaxSize)
	}
	v, err := plist.Decode(b)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	products, err := productTypes(v)
	if err != nil {
		return nil, err
	}
	sums, err := sha1s(products)
	if err != nil {
		return nil, err
	}
	vm, _ := products[VirtualMac].(map[string]any)
	var out []Image
	for _, build := range slices.Sorted(maps.Keys(vm)) {
		img, ok := restoreOf(vm[build])
		switch {
		case !ok:
			leftOut(log, build, img, "its fields are outside their forms")
		case img.Build != build:
			leftOut(log, build, img, "its listing names another build")
		case sums[img.key()] == "":
			leftOut(log, build, img, "no listing gives its SHA-1")
		default:
			img.SHA1 = sums[img.key()]
			out = append(out, img)
		}
	}
	return out, nil
}

// maxLogText bounds each catalog string Parse logs.
const maxLogText = 64

// leftOut logs a VirtualMac build Parse leaves out, with the reason.
// The build and version are the catalog's, bounded and escaped.
func leftOut(log *slog.Logger, build string, img Image, reason string) {
	log.Info("restore image left out", "rule", string(record.RuleCatalogInvalid), "decision", "skip",
		"build", guesttext.LogField(build, maxLogText), "macos_version", guesttext.LogField(img.Version, maxLogText),
		"reason", reason)
}

// productTypes returns the product types of the catalog's one version.
func productTypes(v any) (map[string]any, error) {
	root, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: the root isn't a dictionary", ErrInvalid)
	}
	byVersion, ok := root[keyByVersion].(map[string]any)
	if !ok || len(byVersion) != 1 {
		return nil, fmt.Errorf("%w: %s isn't a dictionary of one version", ErrInvalid, keyByVersion)
	}
	for _, ver := range byVersion {
		d, _ := ver.(map[string]any)
		if products, ok := d[keyVersions].(map[string]any); ok {
			return products, nil
		}
	}
	return nil, fmt.Errorf("%w: no dictionary %s", ErrInvalid, keyVersions)
}

// key is what binds two listings of one image.
func (i Image) key() string { return i.URL + "\x00" + i.Build + "\x00" + i.Version }

// sha1s collects the SHA-1 of every listing with one, by its image. It
// looks at each build's Restore dictionary, and one level further down,
// where the catalog keeps a product's "Unknown" listings.
func sha1s(products map[string]any) (map[string]string, error) {
	c := &sumCollector{sums: map[string]string{}}
	for _, p := range products {
		builds, _ := p.(map[string]any)
		for _, b := range builds {
			if err := c.listing(b); err != nil {
				return nil, err
			}
		}
	}
	return c.sums, nil
}

// sumCollector holds the SHA-1s that sha1s found so far.
type sumCollector struct {
	sums map[string]string
	seen int
}

// listing adds the SHA-1 of one build's listing and of the listings
// one level below it.
func (c *sumCollector) listing(b any) error {
	if err := c.add(b); err != nil {
		return err
	}
	inner, _ := b.(map[string]any)
	for _, sub := range inner {
		if err := c.add(sub); err != nil {
			return err
		}
	}
	return nil
}

// add adds the SHA-1 of the Restore dictionary in v, if it has one.
func (c *sumCollector) add(v any) error {
	img, ok := restoreOf(v)
	if !ok || img.SHA1 == "" {
		return nil
	}
	if c.seen++; c.seen > maxCandidates {
		return fmt.Errorf("%w: more than %d listings", ErrInvalid, maxCandidates)
	}
	if old, dup := c.sums[img.key()]; dup && old != img.SHA1 {
		return fmt.Errorf("%w: two SHA-1s for build %s", ErrInvalid, img.Build)
	}
	c.sums[img.key()] = img.SHA1
	return nil
}

// restoreOf reads the Restore dictionary of one listing. It gives false
// when a field is missing or outside its form. The SHA-1 may be
// missing, and is otherwise in its form.
func restoreOf(v any) (Image, bool) {
	d, _ := v.(map[string]any)
	r, ok := d[keyRestore].(map[string]any)
	if !ok {
		return Image{}, false
	}
	img := Image{}
	img.Version, _ = r[keyProduct].(string)
	img.Build, _ = r[keyBuild].(string)
	img.URL, _ = r[keyURL].(string)
	img.SHA1, _ = r[keySHA1].(string)
	// A listing outside the forms is returned with ok false, for the
	// log line of Parse only.
	if !record.MacOSVersion(img.Version) || !record.Build(img.Build) || img.URL == "" {
		return img, false
	}
	if img.SHA1 != "" && !record.SHA1(img.SHA1) {
		return img, false
	}
	return img, true
}

// Pick returns the newest image whose version isn't newer than host's,
// the host's macOS version. Versions compare as numbers, part by part,
// with a missing part 0. Between images of the same version, the newer
// build wins (CompareBuilds).
func Pick(images []Image, host string) (Image, error) {
	hv, ok := parseVersion(host)
	if !ok {
		return Image{}, fmt.Errorf("%w: the host's version %q is outside its form", ErrNoImage, host)
	}
	var best Image
	var bestV [3]int
	found := false
	for _, img := range images {
		v, ok := parseVersion(img.Version)
		if !ok || compareVersions(v, hv) > 0 {
			continue
		}
		c := compareVersions(v, bestV)
		if !found || c > 0 || (c == 0 && CompareBuilds(img.Build, best.Build) > 0) {
			best, bestV, found = img, v, true
		}
	}
	if !found {
		return Image{}, fmt.Errorf("%w: none of %d images is %s or older", ErrNoImage, len(images), host)
	}
	return best, nil
}

// parseVersion reads a macOS version in its form into three numbers.
func parseVersion(s string) ([3]int, bool) {
	var v [3]int
	if !record.MacOSVersion(s) {
		return v, false
	}
	for i, part := range strings.Split(s, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

func compareVersions(a, b [3]int) int { return slices.Compare(a[:], b[:]) }

// CompareBuilds compares two builds in their form: by the leading
// number, the letter, the number after it, and then the trailing
// letter, a build without one first.
func CompareBuilds(a, b string) int {
	pa, pb := buildParts(a), buildParts(b)
	return slices.Compare(pa[:], pb[:])
}

// buildParts splits a build such as 26B131a into 26, 'B', 131 and 'a'.
// A string outside the form gives zeros.
func buildParts(s string) [4]int {
	if !record.Build(s) {
		return [4]int{}
	}
	major, _ := strconv.Atoi(s[:2])
	rest := s[3:]
	suffix := 0
	if last := rest[len(rest)-1]; last >= 'a' && last <= 'z' {
		suffix = int(last)
		rest = rest[:len(rest)-1]
	}
	minor, _ := strconv.Atoi(rest)
	return [4]int{major, int(s[2]), minor, suffix}
}
