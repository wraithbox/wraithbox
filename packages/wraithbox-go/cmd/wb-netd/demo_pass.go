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
	"io"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"strings"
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
	up, err := demoDialer.DialContext(ctx, "tcp", net.JoinHostPort(name, strconv.Itoa(int(port))))
	if err != nil {
		p.log.LogAttrs(context.Background(), slog.LevelWarn, "demo pass dial failed", append(attrs, slog.String("decision", "reset"), slog.String("error", err.Error()))...)
		conn.Reset()
		return
	}
	defer func() { _ = up.Close() }()
	p.log.LogAttrs(context.Background(), slog.LevelInfo, "demo pass", append(attrs, slog.String("decision", "pass"))...)
	// When either side ends, end both: a guest connection that lingers
	// half-open while the upstream keeps its side open lets the guest
	// reuse the port into a stale upstream session.
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(up, conn); done <- struct{}{} }()
	go func() { _, _ = io.Copy(conn, up); done <- struct{}{} }()
	<-done
	_ = up.Close()
	_ = conn.Close()
	<-done
}

// demoNoReports drops name reports: there is no wb-proxyd to send them to.
type demoNoReports struct{}

func (demoNoReports) Report(context.Context, dnsname.Name, netip.Addr) error { return nil }
func (demoNoReports) Release(context.Context, netip.Addr) error              { return nil }
