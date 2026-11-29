package download

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
	downloadv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/download/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/upstream"
)

// restoreUntilEnd starts a restore run for macOS 27.2.1 with tune, and
// returns the End's rule, the run's failure and every request report.
func restoreUntilEnd(t *testing.T, tune func(*Fetcher)) (record.Rule, *Failure, []*downloadv1.RequestReport) {
	t.Helper()
	p := startServeTuned(t, record.EntryRestore, tune, partialFile(t, 0))
	c := record.NewChecker(record.EntryRestore)
	p.hello()
	p.sendRequest(restoreStart("27.2.1"))
	var reps []*downloadv1.RequestReport
	for {
		m := p.next(c)
		if r := m.GetReport(); r != nil {
			reps = append(reps, r)
		}
		if e := m.GetEnd(); e != nil {
			return record.Rule(e.GetRule()), <-p.done, reps
		}
	}
}

// serverTune is the tune of a run against s.
func serverTune(t *testing.T, addr string) func(*Fetcher) {
	_, pool := testTLS(t)
	return func(f *Fetcher) {
		f.roots = pool
		f.dial = dialTo(addr)
	}
}

// TestServeHostileFirmwareURL: a catalog whose image URL isn't on the
// image host, over HTTPS on port 443, ends the run with
// download-catalog-invalid before any request to it
// (S17-03-downloads, "Hosts").
func TestServeHostileFirmwareURL(t *testing.T) {
	path := strings.TrimPrefix(imageURL, record.ImageURLPrefix)
	urls := map[string]string{
		"another host":  "https://downloads.example.com/" + path,
		"an IP literal": "https://17.253.0.1/" + path,
		"a port":        "https://updates.cdn-apple.com:8443/" + path,
		"a user":        "https://user@updates.cdn-apple.com/" + path,
		"plain HTTP":    "http://updates.cdn-apple.com/" + path,
	}
	for name, u := range urls {
		t.Run(name, func(t *testing.T) {
			var others atomic.Int32
			s := tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != record.CatalogPath {
					others.Add(1)
					http.NotFound(w, r)
					return
				}
				serveBytes([]byte(catalogFor(u)))(w, r)
			}))
			rule, fl, reps := restoreUntilEnd(t, serverTune(t, s.Listener.Addr().String()))
			wantEnd(t, rule, fl, record.RuleCatalogInvalid)
			if others.Load() != 0 || len(reps) != 1 || reps[0].GetHost() != record.HostCatalog {
				t.Fatalf("%d requests past the catalog, reports %v", others.Load(), reps)
			}
		})
	}
}

// TestServeRemoteFailures: a response or a connection outside what the
// run takes ends it with its rule, and the request is still reported
// (SEC10-audit). A status outside 100 to 599 is reported without it.
func TestServeRemoteFailures(t *testing.T) {
	refuse := func(rule upstream.Rule) func(*testing.T) func(*Fetcher) {
		return func(*testing.T) func(*Fetcher) {
			return func(f *Fetcher) {
				f.dial = func(_ context.Context, host string, _ uint16) (net.Conn, error) {
					return nil, &upstream.Refusal{Rule: rule, Host: host, Addr: netip.MustParseAddr("192.0.2.1"), Reason: "test"}
				}
			}
		}
	}
	serve := func(h http.HandlerFunc) func(*testing.T) func(*Fetcher) {
		return func(t *testing.T) func(*Fetcher) {
			return serverTune(t, tlsServer(t, h).Listener.Addr().String())
		}
	}
	cases := []struct {
		name string
		tune func(*testing.T) func(*Fetcher)
		rule record.Rule
	}{
		{"status 600", serve(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(600) }), record.RuleResponseInvalid},
		{"not HTTP", serve(func(w http.ResponseWriter, _ *http.Request) {
			conn, buf, err := http.NewResponseController(w).Hijack()
			if err != nil {
				return
			}
			_, _ = buf.WriteString("NOT HTTP\r\n\r\n")
			_ = buf.Flush()
			_ = conn.Close()
		}), record.RuleResponseInvalid},
		{"resolve failed", refuse(upstream.RuleResolveFailed), record.RuleUpstreamResolveFailed},
		{"connect failed", refuse(upstream.RuleConnectFailed), record.RuleUpstreamConnectFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rule, fl, reps := restoreUntilEnd(t, tc.tune(t))
			wantEnd(t, rule, fl, tc.rule)
			if len(reps) != 1 || reps[0].GetRule() != string(tc.rule) || reps[0].GetStatus() != 0 ||
				reps[0].GetHost() != record.HostCatalog || reps[0].GetPath() != record.CatalogPath {
				t.Fatalf("reports %v, want the catalog's with %s and no status", reps, tc.rule)
			}
		})
	}
}

// TestServeCatalogErrorBounded: a catalog error that quotes a megabyte
// of the catalog is bounded in the run's failure and its log line
// (SEC13-bounded-resources).
func TestServeCatalogErrorBounded(t *testing.T) {
	body := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>` +
		strings.Repeat("k", 1<<20) + `</key><` + strings.Repeat("t", 1<<20) + `/></dict></plist>`
	s := tlsServer(t, serveBytes([]byte(body)))
	rule, fl, _ := restoreUntilEnd(t, serverTune(t, s.Listener.Addr().String()))
	wantEnd(t, rule, fl, record.RuleCatalogInvalid)
	if len(fl.Detail) > 4*maxLogText+64 {
		t.Fatalf("the failure's detail is %d bytes", len(fl.Detail))
	}
}

// TestServeClaudeOutputNotEmpty: a Claude Code output that already
// holds bytes is refused with download-descriptor-invalid before any
// request, so no old byte stays past a shorter file's end.
func TestServeClaudeOutputNotEmpty(t *testing.T) {
	var gets atomic.Int32
	s := hosts(t, &gets)
	p := startServe(t, record.EntryClaude, s, partialFile(t, 10))
	c := record.NewChecker(record.EntryClaude)
	p.hello()
	p.sendRequest(claudeStart(downloadv1.ClaudeRun_CLAUDE_RUN_CHANNEL, ""))
	rule, fl := p.end(c)
	wantEnd(t, rule, fl, record.RuleDescriptorInvalid)
	if gets.Load() != 0 {
		t.Fatalf("%d GETs for a refused output", gets.Load())
	}
}
