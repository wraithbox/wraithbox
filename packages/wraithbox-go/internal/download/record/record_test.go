package record

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"

	downloadv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/download/v1"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

const goodURL = ImageURLPrefix + "2026FallFCS/c202a724/UniversalMac_27.2.1_26B131_Restore.ipsw"

func goodEntry() *downloadv1.RestoreEntry {
	return &downloadv1.RestoreEntry{
		MacosVersion: "27.2.1", Build: "26B131", Url: goodURL,
		Sha1: strings.Repeat("a", 40), Size: 19 << 30,
	}
}

func goodReport() *downloadv1.RequestReport {
	return &downloadv1.RequestReport{
		Method: "GET", Host: HostImages, Address: "17.253.1.2",
		Path: strings.TrimPrefix(goodURL, "https://"+HostImages), Status: 206, Bytes: 1 << 20,
	}
}

func entryResult(e *downloadv1.RestoreEntry) *downloadv1.Result {
	return &downloadv1.Result{Kind: &downloadv1.Result_Entry{Entry: e}}
}

func reportResult(r *downloadv1.RequestReport) *downloadv1.Result {
	return &downloadv1.Result{Kind: &downloadv1.Result_Report{Report: r}}
}

func endResult(rule Rule) *downloadv1.Result {
	return &downloadv1.Result{Kind: &downloadv1.Result_End{End: &downloadv1.End{Rule: string(rule)}}}
}

func TestCheckGood(t *testing.T) {
	c := NewChecker(EntryRestore)
	for _, m := range []*downloadv1.Result{
		reportResult(&downloadv1.RequestReport{Method: "GET", Host: HostCatalog, Address: "2a01:b740::1", Path: CatalogPath, Status: 200, Bytes: 100}),
		reportResult(&downloadv1.RequestReport{Method: "HEAD", Host: HostImages, Address: "17.253.1.2", Path: goodReport().GetPath(), Status: 200}),
		entryResult(goodEntry()),
		reportResult(goodReport()),
		endResult(RuleDone),
	} {
		if err := c.Check(m); err != nil {
			t.Fatalf("Check(%v): %v", m, err)
		}
	}
}

// TestC12DownloadRecordForm: each field outside its form, the URL
// cases of C12-install-and-downloads, and a 17th report fail the
// check with a FormError, which ends a run with download-record-form.
func TestC12DownloadRecordForm(t *testing.T) {
	entry := func(f func(*downloadv1.RestoreEntry)) *downloadv1.Result {
		e := goodEntry()
		f(e)
		return entryResult(e)
	}
	report := func(f func(*downloadv1.RequestReport)) *downloadv1.Result {
		r := goodReport()
		f(r)
		return reportResult(r)
	}
	cases := map[string]*downloadv1.Result{
		"version":          entry(func(e *downloadv1.RestoreEntry) { e.MacosVersion = "27" }),
		"build":            entry(func(e *downloadv1.RestoreEntry) { e.Build = "26b131" }),
		"sha1 uppercase":   entry(func(e *downloadv1.RestoreEntry) { e.Sha1 = strings.Repeat("A", 40) }),
		"sha1 short":       entry(func(e *downloadv1.RestoreEntry) { e.Sha1 = "abc" }),
		"size 0":           entry(func(e *downloadv1.RestoreEntry) { e.Size = 0 }),
		"size above":       entry(func(e *downloadv1.RestoreEntry) { e.Size = uint64(MaxImageSize) + 1 }),
		"url port":         entry(func(e *downloadv1.RestoreEntry) { e.Url = "https://updates.cdn-apple.com:443/a/b.ipsw" }),
		"url user":         entry(func(e *downloadv1.RestoreEntry) { e.Url = "https://u@updates.cdn-apple.com/a/b.ipsw" }),
		"url query":        entry(func(e *downloadv1.RestoreEntry) { e.Url = goodURL + "?a=1" }),
		"url fragment":     entry(func(e *downloadv1.RestoreEntry) { e.Url = goodURL + "#a" }),
		"url empty seg":    entry(func(e *downloadv1.RestoreEntry) { e.Url = ImageURLPrefix + "a//b.ipsw" }),
		"url dotdot":       entry(func(e *downloadv1.RestoreEntry) { e.Url = ImageURLPrefix + "a/../b.ipsw" }),
		"url dot":          entry(func(e *downloadv1.RestoreEntry) { e.Url = ImageURLPrefix + "./b.ipsw" }),
		"url http":         entry(func(e *downloadv1.RestoreEntry) { e.Url = "http://updates.cdn-apple.com/a/b.ipsw" }),
		"url host":         entry(func(e *downloadv1.RestoreEntry) { e.Url = "https://example.org/a/b.ipsw" }),
		"url suffix":       entry(func(e *downloadv1.RestoreEntry) { e.Url = ImageURLPrefix + "a/b.dmg" }),
		"url long":         entry(func(e *downloadv1.RestoreEntry) { e.Url = ImageURLPrefix + strings.Repeat("a", 510) + ".ipsw" }),
		"url space":        entry(func(e *downloadv1.RestoreEntry) { e.Url = ImageURLPrefix + "a b.ipsw" }),
		"report method":    report(func(r *downloadv1.RequestReport) { r.Method = "POST" }),
		"report host":      report(func(r *downloadv1.RequestReport) { r.Host = HostClaude }),
		"report path":      report(func(r *downloadv1.RequestReport) { r.Path = "/etc/passwd" }),
		"report address":   report(func(r *downloadv1.RequestReport) { r.Address = "fe80::1%en0" }),
		"report status":    report(func(r *downloadv1.RequestReport) { r.Status = 99 }),
		"report status 6x": report(func(r *downloadv1.RequestReport) { r.Status = 600 }),
		"report neither":   report(func(r *downloadv1.RequestReport) { r.Status = 0 }),
		"report rule":      report(func(r *downloadv1.RequestReport) { r.Rule = "made-up" }),
		"report bytes":     report(func(r *downloadv1.RequestReport) { r.Bytes = uint64(MaxImageSize) + 1 }),
		"refusal address": report(func(r *downloadv1.RequestReport) {
			r.Host, r.Path, r.Status, r.Rule = "", "", 0, string(RuleHostRefused)
		}),
		"end rule": endResult("made-up"),
		"no kind":  {},
	}
	for name, m := range cases {
		err := NewChecker(EntryRestore).Check(m)
		if _, ok := errors.AsType[*FormError](err); !ok {
			t.Errorf("%s: Check = %v, want a FormError", name, err)
		}
	}

	c := NewChecker(EntryRestore)
	for i := range MaxReports {
		if err := c.Check(reportResult(goodReport())); err != nil {
			t.Fatalf("report %d: %v", i+1, err)
		}
	}
	if err := c.Check(reportResult(goodReport())); err == nil {
		t.Fatal("the 17th report passed")
	}
}

func TestCheckOrder(t *testing.T) {
	c := NewChecker(EntryRestore)
	if err := c.Check(entryResult(goodEntry())); err != nil {
		t.Fatal(err)
	}
	if err := c.Check(entryResult(goodEntry())); err == nil {
		t.Fatal("a second entry passed")
	}
	c = NewChecker(EntryClaude)
	if err := c.Check(entryResult(goodEntry())); err == nil {
		t.Fatal("an entry from the claude entry passed")
	}
	if err := c.Check(endResult(RuleTooLarge)); err != nil {
		t.Fatal(err)
	}
	if err := c.Check(endResult(RuleDone)); err == nil {
		t.Fatal("a record after the end passed")
	}
	if NewChecker("other") != nil {
		t.Fatal("a Checker for an unknown entry")
	}
}

func TestClaudePath(t *testing.T) {
	for p, want := range map[string]bool{
		ClaudeChannelPath:                           true,
		ClaudeReleasePath("2.1.7", ClaudeManifest):  true,
		ClaudeReleasePath("2.1.7", ClaudeSignature): true,
		ClaudeReleasePath("2.1.7", ClaudeBinary):    true,
		ClaudeReleasePath("2.1", ClaudeBinary):      false,
		ClaudeReleasePath("2.1.7", "other"):         false,
		ClaudeReleasePath("../x", ClaudeBinary):     false,
		"/claude-code-releases/latest":              false,
	} {
		if got := ClaudePath(p); got != want {
			t.Errorf("ClaudePath(%s) = %v, want %v", p, got, want)
		}
	}
}

func TestCheckRequest(t *testing.T) {
	restore := func(v string) *downloadv1.Request {
		return &downloadv1.Request{Kind: &downloadv1.Request_Restore{Restore: &downloadv1.RestoreStart{MacosVersion: v}}}
	}
	offset := func(n uint64) *downloadv1.Request {
		return &downloadv1.Request{Kind: &downloadv1.Request_Offset{Offset: &downloadv1.RestoreOffset{Offset: n}}}
	}
	claude := func(run downloadv1.ClaudeRun, v string) *downloadv1.Request {
		return &downloadv1.Request{Kind: &downloadv1.Request_Claude{Claude: &downloadv1.ClaudeStart{Run: run, Version: v}}}
	}
	cases := []struct {
		entry string
		m     *downloadv1.Request
		ok    bool
	}{
		{EntryRestore, restore("27.2.1"), true},
		{EntryRestore, restore("27"), false},
		{EntryClaude, restore("27.2.1"), false},
		{EntryRestore, offset(0), true},
		{EntryRestore, offset(uint64(MaxImageSize)), true},
		{EntryRestore, offset(uint64(MaxImageSize) + 1), false},
		{EntryClaude, offset(0), false},
		{EntryClaude, claude(downloadv1.ClaudeRun_CLAUDE_RUN_CHANNEL, ""), true},
		{EntryClaude, claude(downloadv1.ClaudeRun_CLAUDE_RUN_CHANNEL, "2.1.7"), false},
		{EntryClaude, claude(downloadv1.ClaudeRun_CLAUDE_RUN_RELEASE, "2.1.7"), true},
		{EntryClaude, claude(downloadv1.ClaudeRun_CLAUDE_RUN_RELEASE, "2.1.7/../x"), false},
		{EntryClaude, claude(downloadv1.ClaudeRun_CLAUDE_RUN_RELEASE, "12345.1.1"), false},
		{EntryClaude, claude(downloadv1.ClaudeRun_CLAUDE_RUN_RELEASE, "2.01.7"), false},
		{EntryClaude, claude(downloadv1.ClaudeRun_CLAUDE_RUN_UNSPECIFIED, ""), false},
		{EntryClaude, claude(7, ""), false},
		{EntryRestore, claude(downloadv1.ClaudeRun_CLAUDE_RUN_CHANNEL, ""), false},
		{EntryRestore, &downloadv1.Request{}, false},
	}
	for i, tc := range cases {
		if err := CheckRequest(tc.entry, tc.m); (err == nil) != tc.ok {
			t.Errorf("case %d: CheckRequest(%s, %v) = %v, want ok %v", i, tc.entry, tc.m, err, tc.ok)
		}
	}
}

func TestFrame(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteFrame(&buf, []byte("abc")); err != nil {
		t.Fatal(err)
	}
	got, err := ReadFrame(&buf)
	if err != nil || string(got) != "abc" {
		t.Fatalf("ReadFrame = %q, %v", got, err)
	}
	if _, err := ReadFrame(&buf); !errors.Is(err, io.EOF) {
		t.Fatalf("ReadFrame at the end = %v, want io.EOF", err)
	}
	if err := WriteFrame(&buf, make([]byte, MaxRecord+1)); err == nil {
		t.Fatal("WriteFrame of a record above the bound passed")
	}
	for name, b := range map[string][]byte{
		"zero length":  {0, 0, 0, 0},
		"above bound":  binary.BigEndian.AppendUint32(nil, MaxRecord+1),
		"huge":         {0xff, 0xff, 0xff, 0xff},
		"cut length":   {0, 0},
		"cut contents": {0, 0, 0, 4, 'a'},
	} {
		if _, err := ReadFrame(bytes.NewReader(b)); err == nil || errors.Is(err, io.EOF) {
			t.Errorf("%s: ReadFrame = %v, want a refusal that isn't io.EOF", name, err)
		}
	}
}

func TestDecodeRefusesUnknownFields(t *testing.T) {
	rec, err := proto.Marshal(endResult(RuleDone))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeResult(rec); err != nil {
		t.Fatal(err)
	}
	extra := protowire.AppendTag(append([]byte(nil), rec...), 99, protowire.VarintType)
	extra = protowire.AppendVarint(extra, 1)
	if _, err := DecodeResult(extra); err == nil {
		t.Fatal("a result with an unknown field passed")
	}
	if _, err := DecodeRequest([]byte{}); err == nil {
		t.Fatal("a request with no kind passed")
	}
}

// FuzzResults feeds the result decoder and the Checker arbitrary
// frames, as wb-hostd reads them from wb-download's pipe
// (S17-03-downloads, "The result record"). It never panics, and a
// result that passes encodes within the record bound.
func FuzzResults(f *testing.F) {
	for _, m := range []*downloadv1.Result{entryResult(goodEntry()), reportResult(goodReport()), endResult(RuleDone)} {
		rec, err := proto.Marshal(m)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(binary.BigEndian.AppendUint32(nil, uint32(len(rec))), rec)
	}
	f.Fuzz(func(t *testing.T, prefix, rec []byte) {
		r := bytes.NewReader(append(append([]byte(nil), prefix...), rec...))
		c := NewChecker(EntryRestore)
		for range MaxReports + 3 {
			b, err := ReadFrame(r)
			if err != nil {
				return
			}
			m, err := DecodeResult(b)
			if err != nil || c.Check(m) != nil {
				continue
			}
			if _, err := Marshal(m); err != nil {
				t.Fatalf("a result that passed doesn't encode: %v", err)
			}
		}
	})
}

// FuzzRequests feeds the request decoder and CheckRequest arbitrary
// records, as wb-download reads them from wb-hostd.
func FuzzRequests(f *testing.F) {
	rec, err := proto.Marshal(&downloadv1.Request{Kind: &downloadv1.Request_Restore{Restore: &downloadv1.RestoreStart{MacosVersion: "27.2.1"}}})
	if err != nil {
		f.Fatal(err)
	}
	f.Add(rec)
	f.Fuzz(func(_ *testing.T, rec []byte) {
		m, err := DecodeRequest(rec)
		if err != nil {
			return
		}
		_ = CheckRequest(EntryRestore, m)
		_ = CheckRequest(EntryClaude, m)
	})
}
