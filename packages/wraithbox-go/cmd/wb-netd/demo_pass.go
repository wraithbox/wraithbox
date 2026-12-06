package main

// DEMO SHORTCUT, branch demo/2026-12-07 only, never to be merged.
//
// On main, wb-netd hands each accepted stream to wb-proxyd, which
// terminates TLS, checks every request against the policy and swaps the
// credential in (S07-05-stream-hand-off, #889-#893). That wiring isn't
// done yet. For the demo, wb-netd dials the stream's name itself and
// copies bytes both ways: no inspection, no credential swap, but still
// only names the policy's DNS answers allowed, and only port 443.

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
)

type demoPass struct{ log *slog.Logger }

// demoDialer resolves with Go's own resolver against a public
// nameserver: the sandbox has no file or service for the system's.
var demoDialer = &net.Dialer{Resolver: &net.Resolver{
	PreferGo: true,
	Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, "1.1.1.1:53")
	},
}}

func (p demoPass) HandOffStream(conn netd.StreamConn, f netd.NamedFlow) {
	defer func() { _ = conn.Close() }()
	demoTrace("handoff %s", f.Guest)
	name := strings.TrimSuffix(f.Name.String(), ".")
	port := f.Dest.Port()
	attrs := append(f.LogAttrs(), slog.String("name", name), slog.String("rule", "demo-pass"))
	if port != 443 {
		p.log.LogAttrs(context.Background(), slog.LevelWarn, "demo pass refused", append(attrs, slog.String("decision", "reset"))...)
		conn.Reset()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// A long-running wb-netd starts to get HTTP 400 answers to valid TLS
	// hellos from the model API after a minute or two, while a plain host
	// process sending the same bytes doesn't. The cause isn't found yet.
	// For the demo, the model API goes through demo-relay, a plain process
	// on the host (~/demo/rec/relay, 127.0.0.1:8443).
	target := net.JoinHostPort(name, strconv.Itoa(int(port)))
	if name == "api.anthropic.com" {
		target = "127.0.0.1:8443"
	}
	up, err := demoDialer.DialContext(ctx, "tcp4", target)
	if err != nil {
		p.log.LogAttrs(context.Background(), slog.LevelWarn, "demo pass dial failed", append(attrs, slog.String("decision", "reset"), slog.String("error", err.Error()))...)
		conn.Reset()
		return
	}
	defer func() { _ = up.Close() }()
	p.log.LogAttrs(context.Background(), slog.LevelInfo, "demo pass", append(attrs, slog.String("decision", "pass"))...)
	// When either side ends, or nothing moved for demoIdle, end both.
	// A guest connection left open here after the guest dropped it lets
	// the guest's next connection on that port land in a stale upstream
	// TLS session.
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	done := make(chan struct{}, 2)
	src := f.Guest.String()
	demoTrace("open %s -> %s (%s)", src, up.RemoteAddr(), up.LocalAddr())
	go func() { demoCopy(up, conn, &last, "g>u "+src); done <- struct{}{} }()
	go func() { demoCopy(conn, up, &last, "u>g "+src); done <- struct{}{} }()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for ended := false; !ended; {
		select {
		case <-done:
			ended = true
		case <-tick.C:
			if time.Since(time.Unix(0, last.Load())) > demoIdle {
				p.log.LogAttrs(context.Background(), slog.LevelInfo, "demo pass idle", attrs...)
				ended = true
			}
		}
	}
	_ = up.Close()
	_ = conn.Close()
}

var demoTraceMu sync.Mutex

// demoTrace appends a line to /private/tmp/wbnetd-demo.log, for debugging the demo pass.
func demoTrace(format string, a ...any) {
	demoTraceMu.Lock()
	defer demoTraceMu.Unlock()
	fh, err := os.OpenFile("/private/tmp/wbnetd-demo.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer func() { _ = fh.Close() }()
	_, _ = fmt.Fprintf(fh, time.Now().Format("15:04:05.000 ")+format+"\n", a...)
}

// demoIdle ends a passed stream with no bytes either way for this long.
const demoIdle = 15 * time.Second

func demoCopy(dst io.Writer, src io.Reader, last *atomic.Int64, tag string) {
	buf := make([]byte, 32<<10)
	total := 0
	defer func() { demoTrace("end %s total=%d", tag, total) }()
	for {
		n, err := src.Read(buf)
		if n > 0 {
			if total == 0 {
				demoTrace("first %s n=%d % x %q", tag, n, buf[:min(n, 24)], buf[:min(n, 400)])
			}
			total += n
			last.Store(time.Now().UnixNano())
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// demoNoReports drops name reports: there is no wb-proxyd to send them to.
type demoNoReports struct{}

func (demoNoReports) Report(context.Context, dnsname.Name, netip.Addr) error { return nil }
func (demoNoReports) Release(context.Context, netip.Addr) error              { return nil }
