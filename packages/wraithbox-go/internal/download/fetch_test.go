package download

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/upstream"
)

// The deny tests of C12-install-and-downloads, "wb-download". Each feeds
// the Fetcher one violation through a local TLS server and a fake
// dialer that stands in for the resolver, and sees it refused with its
// rule, in the failure and in the request's report.

var channelURL = "https://" + record.HostClaude + record.ClaudeChannelPath

// countRequests wraps h and counts the requests it serves.
func countRequests(n *atomic.Int32, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		h.ServeHTTP(w, r)
	})
}

func TestC12DownloadFetches(t *testing.T) {
	body := []byte("2.1.7\n")
	s := tlsServer(t, serveBytes(body))
	f, reps := testFetcher(t, record.EntryClaude, s)
	out := outFile(t)
	if fl := f.getFile(t.Context(), mustURL(t, channelURL), maxChannel, time.Minute, out); fl != nil {
		t.Fatal(fl)
	}
	if got := fileBytes(t, out); !bytes.Equal(got, body) {
		t.Fatalf("file %q, want %q", got, body)
	}
	wantReport(t, reps, "", http.StatusOK)
	rep := reps.all()[0]
	if rep.GetHost() != record.HostClaude || rep.GetPath() != record.ClaudeChannelPath || rep.GetBytes() != uint64(len(body)) || rep.GetAddress() != "127.0.0.1" {
		t.Fatalf("report %v", rep)
	}
}

// TestC12DownloadURLRefused: a host outside the entry, plain HTTP, and
// another port are refused before any connection.
func TestC12DownloadURLRefused(t *testing.T) {
	var n atomic.Int32
	s := tlsServer(t, countRequests(&n, serveBytes([]byte("x"))))
	for _, u := range []string{
		"https://example.org" + record.ClaudeChannelPath,
		"https://" + record.HostCatalog + record.CatalogPath,
		"http://" + record.HostClaude + record.ClaudeChannelPath,
		"https://" + record.HostClaude + ":8443" + record.ClaudeChannelPath,
		"https://user@" + record.HostClaude + record.ClaudeChannelPath,
	} {
		t.Run(u, func(t *testing.T) {
			f, reps := testFetcher(t, record.EntryClaude, s)
			fl := f.getFile(t.Context(), mustURL(t, u), maxChannel, time.Minute, outFile(t))
			wantRule(t, fl, record.RuleHostRefused)
			wantReport(t, reps, record.RuleHostRefused, 0)
			if rep := reps.all()[0]; rep.GetHost() != "" || rep.GetPath() != "" {
				t.Fatalf("report %v names a refused URL", rep)
			}
		})
	}
	if n.Load() != 0 {
		t.Fatalf("the server got %d requests", n.Load())
	}
}

// TestC12DownloadPathRefused: a path of the entry's host that isn't one
// the entry fetches is outside the record's form.
func TestC12DownloadPathRefused(t *testing.T) {
	s := tlsServer(t, serveBytes([]byte("x")))
	f, _ := testFetcher(t, record.EntryClaude, s)
	for _, u := range []string{channelURL + "?x=1", channelURL + "#x", "https://" + record.HostClaude + "/etc/passwd"} {
		fl := f.getFile(t.Context(), mustURL(t, u), maxChannel, time.Minute, outFile(t))
		wantRule(t, fl, record.RuleRecordForm)
	}
}

func TestC12DownloadRedirectRefused(t *testing.T) {
	for _, code := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		s := tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "http://"+record.HostClaude+record.ClaudeChannelPath)
			w.WriteHeader(code)
		}))
		f, reps := testFetcher(t, record.EntryClaude, s)
		out := outFile(t)
		fl := f.getFile(t.Context(), mustURL(t, channelURL), maxChannel, time.Minute, out)
		wantRule(t, fl, record.RuleRedirectRefused)
		wantReport(t, reps, record.RuleRedirectRefused, code)
		if len(reps.all()) != 1 || len(fileBytes(t, out)) != 0 {
			t.Fatalf("the redirect was followed: %v", reps.all())
		}
	}
}

// TestC12DownloadPrivateAddress: a name that resolves to a loopback
// address is refused by internal/proxyd/upstream's address rule, the
// one wb-download's connections go through.
func TestC12DownloadPrivateAddress(t *testing.T) {
	var n atomic.Int32
	s := tlsServer(t, countRequests(&n, serveBytes([]byte("x"))))
	f, reps := testFetcher(t, record.EntryClaude, s)
	up := upstream.New(testLog(t))
	f.dial = func(ctx context.Context, _ string, port uint16) (net.Conn, error) {
		// localhost stands in for a host whose name resolves to a
		// private address.
		return up.Dial(ctx, "localhost", port)
	}
	fl := f.getFile(t.Context(), mustURL(t, channelURL), maxChannel, time.Minute, outFile(t))
	wantRule(t, fl, record.RuleUpstreamAddressRefused)
	wantReport(t, reps, record.RuleUpstreamAddressRefused, 0)
	if a := reps.all()[0].GetAddress(); a != "127.0.0.1" && a != "::1" {
		t.Fatalf("the report names address %q, want the loopback address refused", a)
	}
	if n.Load() != 0 {
		t.Fatalf("the server got %d requests", n.Load())
	}
}

// TestC12DownloadInterfacesUnreadable: when the host's interfaces
// can't be listed, the upstream rule refuses with
// upstream-address-refused, and so does the run.
func TestC12DownloadInterfacesUnreadable(t *testing.T) {
	s := tlsServer(t, serveBytes([]byte("x")))
	f, reps := testFetcher(t, record.EntryClaude, s)
	f.dial = func(_ context.Context, host string, _ uint16) (net.Conn, error) {
		return nil, &upstream.Refusal{Rule: upstream.RuleAddressRefused, Host: host, Addr: netip.MustParseAddr("192.0.2.1"), Reason: "the host's networks can't be listed"}
	}
	fl := f.getFile(t.Context(), mustURL(t, channelURL), maxChannel, time.Minute, outFile(t))
	wantRule(t, fl, record.RuleUpstreamAddressRefused)
	wantReport(t, reps, record.RuleUpstreamAddressRefused, 0)
}

// TestC12DownloadConnectTimeout: a server that never accepts the
// connection, so the TLS handshake gets no answer, and a dial that
// doesn't finish, both end with download-connect-timeout.
func TestC12DownloadConnectTimeout(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	s := tlsServer(t, serveBytes([]byte("x")))
	f, reps := testFetcher(t, record.EntryClaude, s)
	f.limits.connect = 200 * time.Millisecond
	f.dial = dialTo(ln.Addr().String())
	fl := f.getFile(t.Context(), mustURL(t, channelURL), maxChannel, time.Minute, outFile(t))
	wantRule(t, fl, record.RuleConnectTimeout)
	wantReport(t, reps, record.RuleConnectTimeout, 0)

	f.dial = func(ctx context.Context, _ string, _ uint16) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	fl = f.getFile(t.Context(), mustURL(t, channelURL), maxChannel, time.Minute, outFile(t))
	wantRule(t, fl, record.RuleConnectTimeout)
}

// TestC12DownloadIdleTimeout: a server that sends part of the body and
// then nothing.
func TestC12DownloadIdleTimeout(t *testing.T) {
	s := tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "64")
		_, _ = w.Write([]byte("1."))
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}))
	f, reps := testFetcher(t, record.EntryClaude, s)
	f.limits.idle = 200 * time.Millisecond
	fl := f.getFile(t.Context(), mustURL(t, channelURL), maxChannel, time.Minute, outFile(t))
	wantRule(t, fl, record.RuleIdleTimeout)
	wantReport(t, reps, record.RuleIdleTimeout, http.StatusOK)

	// A server that sends no response at all.
	s = tlsServer(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	f, _ = testFetcher(t, record.EntryClaude, s)
	f.limits.idle = 200 * time.Millisecond
	fl = f.getFile(t.Context(), mustURL(t, channelURL), maxChannel, time.Minute, outFile(t))
	wantRule(t, fl, record.RuleIdleTimeout)
}

// TestC12DownloadDeadline: a server that keeps sending, slower than the
// request's deadline allows.
func TestC12DownloadDeadline(t *testing.T) {
	s := tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(maxManifest))
		for {
			if _, err := w.Write([]byte("x")); err != nil {
				return
			}
			_ = http.NewResponseController(w).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}))
	f, reps := testFetcher(t, record.EntryClaude, s)
	u := mustURL(t, "https://"+record.HostClaude+record.ClaudeReleasePath("2.1.7", record.ClaudeManifest))
	fl := f.getFile(t.Context(), u, maxManifest, 300*time.Millisecond, outFile(t))
	wantRule(t, fl, record.RuleDeadline)
	wantReport(t, reps, record.RuleDeadline, http.StatusOK)
}

// TestC12DownloadCancelled: a run cancelled in the middle of a body
// ends with the cancellation's rule.
func TestC12DownloadCancelled(t *testing.T) {
	s := tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "64")
		_, _ = w.Write([]byte("1."))
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}))
	f, reps := testFetcher(t, record.EntryClaude, s)
	ctx, cancel := context.WithCancelCause(t.Context())
	out := &cancelWriter{WriterAt: outFile(t), cancel: func() {
		cancel(fail(record.RuleCancelled, "end of file on the request pipe"))
	}}
	fl := f.getFile(ctx, mustURL(t, channelURL), maxChannel, time.Minute, out)
	wantRule(t, fl, record.RuleCancelled)
	wantReport(t, reps, record.RuleCancelled, http.StatusOK)
}

// cancelWriter cancels the run after its first write, in the middle of
// the body.
type cancelWriter struct {
	io.WriterAt
	cancel func()
}

func (w *cancelWriter) WriteAt(p []byte, off int64) (int, error) {
	n, err := w.WriterAt.WriteAt(p, off)
	w.cancel()
	return n, err
}

func TestC12DownloadTLSRefused(t *testing.T) {
	s := tlsServer(t, serveBytes([]byte("x")))
	f, reps := testFetcher(t, record.EntryClaude, s)
	f.roots = nil // the system roots, which don't hold the test CA
	fl := f.getFile(t.Context(), mustURL(t, channelURL), maxChannel, time.Minute, outFile(t))
	wantRule(t, fl, record.RuleTLSFailed)
	wantReport(t, reps, record.RuleTLSFailed, 0)
}

func TestC12DownloadStatusRefused(t *testing.T) {
	s := tlsServer(t, http.NotFoundHandler())
	f, reps := testFetcher(t, record.EntryClaude, s)
	fl := f.getFile(t.Context(), mustURL(t, channelURL), maxChannel, time.Minute, outFile(t))
	wantRule(t, fl, record.RuleStatusRefused)
	wantReport(t, reps, record.RuleStatusRefused, http.StatusNotFound)
}

// TestC12DownloadTooLarge: a manifest of 1 MiB and one byte, with its
// length in Content-Length and without one, fails, and the file holds
// no byte past 1 MiB.
func TestC12DownloadTooLarge(t *testing.T) {
	body := bytes.Repeat([]byte("m"), maxManifest+1)
	u := "https://" + record.HostClaude + record.ClaudeReleasePath("2.1.7", record.ClaudeManifest)
	for name, h := range map[string]http.HandlerFunc{
		"with a length": serveBytes(body),
		"chunked": func(w http.ResponseWriter, _ *http.Request) {
			_ = http.NewResponseController(w).Flush()
			_, _ = w.Write(body)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := tlsServer(t, h)
			f, reps := testFetcher(t, record.EntryClaude, s)
			out := outFile(t)
			fl := f.getFile(t.Context(), mustURL(t, u), maxManifest, time.Minute, out)
			wantRule(t, fl, record.RuleTooLarge)
			wantReport(t, reps, record.RuleTooLarge, http.StatusOK)
			if n := len(fileBytes(t, out)); n > maxManifest {
				t.Fatalf("the file holds %d bytes, above %d", n, maxManifest)
			}
		})
	}
}

// failWriter fails every write, as a write past the file size limit
// does.
type failWriter struct{}

func (failWriter) WriteAt([]byte, int64) (int, error) { return 0, errors.New("file too large") }

func TestC12DownloadWriteFailed(t *testing.T) {
	s := tlsServer(t, serveBytes([]byte("2.1.7\n")))
	f, reps := testFetcher(t, record.EntryClaude, s)
	fl := f.getFile(t.Context(), mustURL(t, channelURL), maxChannel, time.Minute, failWriter{})
	wantRule(t, fl, record.RuleWriteFailed)
	wantReport(t, reps, record.RuleWriteFailed, http.StatusOK)
}

// TestC12DownloadReportFails: a report that can't be written ends the
// request with the result pipe's rule.
func TestC12DownloadReportFails(t *testing.T) {
	s := tlsServer(t, serveBytes([]byte("2.1.7\n")))
	f, reps := testFetcher(t, record.EntryClaude, s)
	reps.err = errors.New("broken pipe")
	fl := f.getFile(t.Context(), mustURL(t, channelURL), maxChannel, time.Minute, outFile(t))
	wantRule(t, fl, record.RuleResultWrite)
}

// TestC12DownloadProxyUnused: HTTPS_PROXY set to a local proxy gets no
// connection, and the fetch goes to the host itself
// (S17-03-downloads, "Hosts").
func TestC12DownloadProxyUnused(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var accepted atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			_ = c.Close()
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	proxy := "http://" + ln.Addr().String()
	t.Setenv("HTTPS_PROXY", proxy)
	t.Setenv("https_proxy", proxy)
	t.Setenv("ALL_PROXY", proxy)
	s := tlsServer(t, serveBytes([]byte("2.1.7\n")))
	f, _ := testFetcher(t, record.EntryClaude, s)
	if fl := f.getFile(t.Context(), mustURL(t, channelURL), maxChannel, time.Minute, outFile(t)); fl != nil {
		t.Fatal(fl)
	}
	if accepted.Load() != 0 {
		t.Fatalf("the proxy got %d connections", accepted.Load())
	}
}
