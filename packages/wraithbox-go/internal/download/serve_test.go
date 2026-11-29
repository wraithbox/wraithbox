package download

import (
	"crypto/sha1"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
	downloadv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/download/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"google.golang.org/protobuf/proto"
)

// testVersion is the build version of both ends: a test binary is
// unstamped, which no peer accepts.
const testVersion = "0.0.1-test"

// catalogXML is a catalog that lists image at imageURL for VirtualMac,
// with its SHA-1 in another product's listing, as Apple's does.
func catalogXML() string { return catalogFor(imageURL) }

// catalogFor is catalogXML with the image at firmwareURL.
func catalogFor(firmwareURL string) string {
	sum := sha1.Sum(image)
	restore := func(sha string) string {
		s := "<dict><key>Restore</key><dict><key>ProductVersion</key><string>27.2.1</string>" +
			"<key>BuildVersion</key><string>26B131</string><key>FirmwareURL</key><string>" + firmwareURL + "</string>"
		if sha != "" {
			s += "<key>FirmwareSHA1</key><string>" + sha + "</string>"
		}
		return s + "</dict></dict>"
	}
	return `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>` +
		`<key>MobileDeviceSoftwareVersionsByVersion</key><dict><key>1</key><dict><key>MobileDeviceSoftwareVersions</key><dict>` +
		`<key>VirtualMac2,1</key><dict><key>26B131</key>` + restore("") + `</dict>` +
		`<key>Mac14,2</key><dict><key>26B131</key>` + restore(hex.EncodeToString(sum[:])) + `</dict>` +
		`</dict></dict></dict></dict></plist>`
}

// hosts is a test server for every host of both entries, by path.
func hosts(t *testing.T, gets *atomic.Int32) *httptest.Server {
	t.Helper()
	files := map[string][]byte{
		record.CatalogPath:        []byte(catalogXML()),
		mustURL(t, imageURL).Path: image,
		record.ClaudeChannelPath:  []byte("2.1.7\n"),
		record.ClaudeReleasePath("2.1.7", record.ClaudeManifest):  []byte(`{"version":"2.1.7"}`),
		record.ClaudeReleasePath("2.1.7", record.ClaudeSignature): []byte("sig"),
		record.ClaudeReleasePath("2.1.7", record.ClaudeBinary):    []byte("\xcf\xfa\xed\xfe binary"),
	}
	return tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodGet && gets != nil {
			gets.Add(1)
		}
		serveBytes(b)(w, r)
	}))
}

// peer is wb-hostd's end of a run: it writes the request pipe and
// reads the result pipe.
type peer struct {
	t       *testing.T
	writes  chan func(w *io.PipeWriter)
	results chan []byte
	done    chan *Failure
}

// startServe runs Serve with pipes and the test server, and returns
// wb-hostd's end.
func startServe(t *testing.T, entry string, s *httptest.Server, files ...File) *peer {
	t.Helper()
	_, pool := testTLS(t)
	return startServeTuned(t, entry, func(f *Fetcher) {
		f.roots = pool
		f.dial = dialTo(s.Listener.Addr().String())
	}, files...)
}

// startServeTuned is startServe with the run's Fetcher changed by tune.
func startServeTuned(t *testing.T, entry string, tune func(*Fetcher), files ...File) *peer {
	t.Helper()
	reqR, reqW := io.Pipe()
	resR, resW := io.Pipe()
	p := &peer{
		t: t, writes: make(chan func(*io.PipeWriter), 16),
		results: make(chan []byte, 64), done: make(chan *Failure, 1),
	}
	// One writer, so the records reach the pipe in the order sent.
	go func() {
		for w := range p.writes {
			w(reqW)
		}
	}()
	go func() {
		defer close(p.results)
		for {
			rec, err := record.ReadFrame(resR)
			if err != nil {
				return
			}
			p.results <- rec
		}
	}()
	cfg := Config{
		Entry: entry, Own: testVersion, Log: testLog(t),
		Requests: reqR, Results: resW, Files: files, tune: tune,
	}
	go func() {
		fl := Serve(t.Context(), cfg)
		_ = resW.Close()
		p.done <- fl
	}()
	t.Cleanup(func() {
		close(p.writes)
		_ = reqW.Close()
	})
	return p
}

// send writes one record to the request pipe.
func (p *peer) send(rec []byte) {
	p.t.Helper()
	p.writes <- func(w *io.PipeWriter) { _ = record.WriteFrame(w, rec) }
}

// closeRequests closes the request pipe after the records sent.
func (p *peer) closeRequests() {
	p.writes <- func(w *io.PipeWriter) { _ = w.Close() }
}

func (p *peer) sendRequest(m *downloadv1.Request) {
	p.t.Helper()
	rec, err := proto.Marshal(m)
	if err != nil {
		p.t.Fatal(err)
	}
	p.send(rec)
}

// hello checks wb-download's version record and sends wb-hostd's.
func (p *peer) hello() {
	p.t.Helper()
	rec := <-p.results
	if _, err := hostversion.CheckRecord(testLog(p.t), testVersion, rec); err != nil {
		p.t.Fatalf("the version record: %v", err)
	}
	p.send(hostversion.Record(testVersion))
}

// next reads the next result, and checks it as wb-hostd would.
func (p *peer) next(c *record.Checker) *downloadv1.Result {
	p.t.Helper()
	select {
	case rec, ok := <-p.results:
		if !ok {
			p.t.Fatal("the result pipe ended")
		}
		m, err := record.DecodeResult(rec)
		if err == nil {
			err = c.Check(m)
		}
		if err != nil {
			p.t.Fatalf("result outside its form: %v", err)
		}
		return m
	case <-time.After(30 * time.Second):
		p.t.Fatal("no result")
	}
	return nil
}

// end reads results up to the End, and returns its rule and the run's
// failure.
func (p *peer) end(c *record.Checker) (record.Rule, *Failure) {
	p.t.Helper()
	for {
		m := p.next(c)
		if e := m.GetEnd(); e != nil {
			return record.Rule(e.GetRule()), <-p.done
		}
	}
}

func restoreStart(v string) *downloadv1.Request {
	return &downloadv1.Request{Kind: &downloadv1.Request_Restore{Restore: &downloadv1.RestoreStart{MacosVersion: v}}}
}

func restoreOffset(n uint64) *downloadv1.Request {
	return &downloadv1.Request{Kind: &downloadv1.Request_Offset{Offset: &downloadv1.RestoreOffset{Offset: n}}}
}

func claudeStart(run downloadv1.ClaudeRun, v string) *downloadv1.Request {
	return &downloadv1.Request{Kind: &downloadv1.Request_Claude{Claude: &downloadv1.ClaudeStart{Run: run, Version: v}}}
}

// entryOf reads the results up to the RestoreEntry.
func (p *peer) entryOf(c *record.Checker) *downloadv1.RestoreEntry {
	p.t.Helper()
	for {
		m := p.next(c)
		if e := m.GetEntry(); e != nil {
			return e
		}
		if m.GetEnd() != nil {
			p.t.Fatalf("the run ended with %s before the entry", m.GetEnd().GetRule())
		}
	}
}

func TestServeRestore(t *testing.T) {
	size := int64(len(image))
	for _, offset := range []int64{0, 1000, size} {
		t.Run(strconv.FormatInt(offset, 10), func(t *testing.T) {
			var gets atomic.Int32
			s := hosts(t, &gets)
			out := partialFile(t, offset)
			p := startServe(t, record.EntryRestore, s, out)
			c := record.NewChecker(record.EntryRestore)
			p.hello()
			p.sendRequest(restoreStart("27.2.1"))
			e := p.entryOf(c)
			wantImageEntry(t, e)
			p.sendRequest(restoreOffset(uint64(offset)))
			rule, fl := p.end(c)
			wantEnd(t, rule, fl, record.RuleDone)
			if got := fileBytes(t, out); string(got) != string(image) {
				t.Fatalf("the file holds %d bytes, not the image", len(got))
			}
			// The catalog, and the image unless the file held it all.
			if want := map[bool]int32{false: 2, true: 1}[offset == size]; gets.Load() != want {
				t.Fatalf("%d GETs, want %d", gets.Load(), want)
			}
		})
	}
}

// TestServeRestoreRefused: an offset above the size, an offset other
// than the partial file's size, a host macOS older than every image,
// and requests out of order.
func TestServeRestoreRefused(t *testing.T) {
	size := uint64(len(image))
	cases := []struct {
		name   string
		host   string
		offset uint64
		held   int64
		rule   record.Rule
	}{
		{"offset above size", "27.2.1", size + 1, 0, record.RuleRequestInvalid},
		{"offset not the file's", "27.2.1", 10, 20, record.RuleRequestInvalid},
		{"older host", "26.0", 0, 0, record.RuleNoRestoreImage},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := hosts(t, nil)
			out := partialFile(t, tc.held)
			p := startServe(t, record.EntryRestore, s, out)
			c := record.NewChecker(record.EntryRestore)
			p.hello()
			p.sendRequest(restoreStart(tc.host))
			if tc.rule != record.RuleNoRestoreImage {
				p.entryOf(c)
				p.sendRequest(restoreOffset(tc.offset))
			}
			rule, fl := p.end(c)
			wantEnd(t, rule, fl, tc.rule)
		})
	}
}

// TestServeRequestRefused: a request outside its form, of the wrong
// kind, or beyond the entry's ends the run with its rule.
func TestServeRequestRefused(t *testing.T) {
	cases := []struct {
		name  string
		entry string
		send  func(p *peer)
		rule  record.Rule
	}{
		{"form", record.EntryRestore, func(p *peer) { p.sendRequest(restoreStart("27")) }, record.RuleRecordForm},
		{"garbage", record.EntryRestore, func(p *peer) { p.send([]byte{0xff, 0xff}) }, record.RuleRecordForm},
		{"other entry", record.EntryClaude, func(p *peer) { p.sendRequest(restoreStart("27.2.1")) }, record.RuleRecordForm},
		{"offset first", record.EntryRestore, func(p *peer) { p.sendRequest(restoreOffset(0)) }, record.RuleRequestInvalid},
		{"cut frame", record.EntryRestore, func(p *peer) {
			p.writes <- func(w *io.PipeWriter) {
				_, _ = w.Write([]byte{0, 0, 0, 9, 1})
				_ = w.Close()
			}
		}, record.RuleRecordForm},
		{"closed pipe", record.EntryClaude, func(p *peer) { p.closeRequests() }, record.RuleCancelled},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := hosts(t, nil)
			files := []File{outFile(t), outFile(t), outFile(t)}
			if tc.entry == record.EntryRestore {
				files = files[:1]
			}
			p := startServe(t, tc.entry, s, files...)
			c := record.NewChecker(tc.entry)
			p.hello()
			tc.send(p)
			rule, fl := p.end(c)
			wantEnd(t, rule, fl, tc.rule)
		})
	}
}

// TestServeSecondRequest: the claude entry takes one request, and a
// second ends the run while the first's fetch waits for its response.
func TestServeSecondRequest(t *testing.T) {
	s := tlsServer(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	p := startServe(t, record.EntryClaude, s, outFile(t))
	c := record.NewChecker(record.EntryClaude)
	p.hello()
	p.sendRequest(claudeStart(downloadv1.ClaudeRun_CLAUDE_RUN_CHANNEL, ""))
	p.sendRequest(claudeStart(downloadv1.ClaudeRun_CLAUDE_RUN_CHANNEL, ""))
	rule, fl := p.end(c)
	wantEnd(t, rule, fl, record.RuleRequestInvalid)
}

// wantEnd checks the End record's rule and the run's failure.
func wantEnd(t *testing.T, rule record.Rule, fl *Failure, want record.Rule) {
	t.Helper()
	if want == record.RuleDone {
		if rule != want || fl != nil {
			t.Fatalf("end %s, %v, want %s", rule, fl, want)
		}
		return
	}
	if rule != want || fl == nil || fl.Rule != want {
		t.Fatalf("end %s, %v, want %s", rule, fl, want)
	}
}

// wantImageEntry checks the RestoreEntry against the catalog fixture.
func wantImageEntry(t *testing.T, e *downloadv1.RestoreEntry) {
	t.Helper()
	sum := sha1.Sum(image)
	if e.GetUrl() != imageURL || e.GetSize() != uint64(len(image)) || e.GetSha1() != hex.EncodeToString(sum[:]) || e.GetBuild() != "26B131" {
		t.Fatalf("entry %v", e)
	}
}

// TestC12DownloadCancelledPipe: closing the request pipe in the middle
// of the image's body stops the run with download-cancelled.
func TestC12DownloadCancelledPipe(t *testing.T) {
	size := uint64(len(image))
	started := make(chan struct{})
	var once atomic.Bool
	s := tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == record.CatalogPath {
			_, _ = w.Write([]byte(catalogXML()))
			return
		}
		w.Header().Set("Content-Length", strconv.FormatUint(size, 10))
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(image[:100])
		_ = http.NewResponseController(w).Flush()
		if once.CompareAndSwap(false, true) {
			close(started)
		}
		<-r.Context().Done()
	}))
	p := startServe(t, record.EntryRestore, s, outFile(t))
	c := record.NewChecker(record.EntryRestore)
	p.hello()
	p.sendRequest(restoreStart("27.2.1"))
	p.entryOf(c)
	p.sendRequest(restoreOffset(0))
	<-started
	p.closeRequests()
	rule, fl := p.end(c)
	wantEnd(t, rule, fl, record.RuleCancelled)
}

func TestServeClaude(t *testing.T) {
	t.Run("channel", func(t *testing.T) {
		s := hosts(t, nil)
		out := outFile(t)
		p := startServe(t, record.EntryClaude, s, out)
		c := record.NewChecker(record.EntryClaude)
		p.hello()
		p.sendRequest(claudeStart(downloadv1.ClaudeRun_CLAUDE_RUN_CHANNEL, ""))
		if rule, fl := p.end(c); rule != record.RuleDone || fl != nil {
			t.Fatalf("end %s, %v", rule, fl)
		}
		if got := string(fileBytes(t, out)); got != "2.1.7\n" {
			t.Fatalf("the channel file holds %q", got)
		}
	})
	t.Run("release", func(t *testing.T) {
		s := hosts(t, nil)
		outs := []*os.File{outFile(t), outFile(t), outFile(t)}
		p := startServe(t, record.EntryClaude, s, outs[0], outs[1], outs[2])
		c := record.NewChecker(record.EntryClaude)
		p.hello()
		p.sendRequest(claudeStart(downloadv1.ClaudeRun_CLAUDE_RUN_RELEASE, "2.1.7"))
		if rule, fl := p.end(c); rule != record.RuleDone || fl != nil {
			t.Fatalf("end %s, %v", rule, fl)
		}
		if got := string(fileBytes(t, outs[1])); got != "sig" {
			t.Fatalf("the signature file holds %q", got)
		}
		if got := string(fileBytes(t, outs[2])); !strings.HasSuffix(got, "binary") {
			t.Fatalf("the binary holds %q", got)
		}
	})
	t.Run("descriptors", func(t *testing.T) {
		s := hosts(t, nil)
		p := startServe(t, record.EntryClaude, s, outFile(t))
		c := record.NewChecker(record.EntryClaude)
		p.hello()
		p.sendRequest(claudeStart(downloadv1.ClaudeRun_CLAUDE_RUN_RELEASE, "2.1.7"))
		if rule, _ := p.end(c); rule != record.RuleDescriptorInvalid {
			t.Fatalf("end %s, want %s", rule, record.RuleDescriptorInvalid)
		}
	})
}

// TestServeVersionMismatch: a peer of another build gets no End record.
func TestServeVersionMismatch(t *testing.T) {
	s := hosts(t, nil)
	p := startServe(t, record.EntryClaude, s, outFile(t))
	<-p.results
	p.send(hostversion.Record("0.0.2-test"))
	fl := <-p.done
	if fl == nil || fl.Rule != hostversion.RuleMismatch {
		t.Fatalf("Serve = %v, want %s", fl, hostversion.RuleMismatch)
	}
	if rec, ok := <-p.results; ok {
		t.Fatalf("a record after the refused version: %x", rec)
	}
}
