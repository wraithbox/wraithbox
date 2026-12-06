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
	"errors"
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
	up, err := demoDialer.DialContext(ctx, "tcp4", net.JoinHostPort(name, strconv.Itoa(int(port))))
	if err != nil {
		p.log.LogAttrs(context.Background(), slog.LevelWarn, "demo pass dial failed", append(attrs, slog.String("decision", "reset"), slog.String("error", err.Error()))...)
		conn.Reset()
		return
	}
	defer func() { _ = up.Close() }()
	tcp, ok := up.(*net.TCPConn)
	if !ok {
		conn.Reset()
		return
	}
	p.log.LogAttrs(context.Background(), slog.LevelInfo, "demo pass", append(attrs, slog.String("decision", "pass"))...)
	demoRelay(conn, tcp, f.Guest.String(), up.RemoteAddr().String())
}

// demoRelay copies bytes both ways, as a NAT on an ordinary network
// path would: a FIN from one side becomes a half-close on the other, and
// the connection stays up for as long as both sides keep it. An error or
// a reset on either side ends both. A stream with no bytes either way
// for demoIdle ends too, the bound the StreamSink contract asks the hook
// to set; it is longer than any keep-alive a client holds open.
func demoRelay(guest netd.StreamConn, up *net.TCPConn, src, dst string) {
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	abort := func() { _ = guest.Close(); _ = up.Close() }
	done := make(chan struct{}, 2)
	go func() { demoCopy(up, guest, up.CloseWrite, abort, &last, "g>u "+src); done <- struct{}{} }()
	go func() { demoCopy(guest, up, guest.CloseWrite, abort, &last, "u>g "+src); done <- struct{}{} }()
	demoTrace("open %s -> %s", src, dst)
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for ended := 0; ended < 2; {
		select {
		case <-done:
			ended++
		case <-tick.C:
			if time.Since(time.Unix(0, last.Load())) > demoIdle {
				demoTrace("idle %s", src)
				abort()
			}
		}
	}
	abort()
}

var demoTraceMu sync.Mutex

// demoTrace appends a line to /private/tmp/wbnetd-demo.log: one per
// stream opened and per direction ended, no payload.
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
const demoIdle = 10 * time.Minute

// demoCopy copies src to dst. At a clean end of src it half-closes dst
// with closeWrite; at an error on either side it calls abort.
func demoCopy(dst io.Writer, src io.Reader, closeWrite func() error, abort func(), last *atomic.Int64, tag string) {
	buf := make([]byte, 32<<10)
	total := 0
	for {
		n, err := src.Read(buf)
		if n > 0 {
			total += n
			last.Store(time.Now().UnixNano())
			if _, werr := dst.Write(buf[:n]); werr != nil {
				demoTrace("end %s total=%d write error: %v", tag, total, werr)
				abort()
				return
			}
		}
		if errors.Is(err, io.EOF) {
			demoTrace("end %s total=%d fin", tag, total)
			_ = closeWrite()
			return
		}
		if err != nil {
			demoTrace("end %s total=%d read error: %v", tag, total, err)
			abort()
			return
		}
	}
}

// demoNoReports drops name reports: there is no wb-proxyd to send them to.
type demoNoReports struct{}

func (demoNoReports) Report(context.Context, dnsname.Name, netip.Addr) error { return nil }
func (demoNoReports) Release(context.Context, netip.Addr) error              { return nil }
