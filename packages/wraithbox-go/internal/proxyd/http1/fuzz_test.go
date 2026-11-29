package http1

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/inspect"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/stream"
)

// memConn is a net.Conn whose reads come from r and whose writes are
// dropped. Its deadlines do nothing.
type memConn struct{ r io.Reader }

func (m *memConn) Read(b []byte) (int, error)       { return m.r.Read(b) }
func (m *memConn) Write(b []byte) (int, error)      { return len(b), nil }
func (m *memConn) Close() error                     { return nil }
func (m *memConn) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (m *memConn) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (m *memConn) SetDeadline(time.Time) error      { return nil }
func (m *memConn) SetReadDeadline(time.Time) error  { return nil }
func (m *memConn) SetWriteDeadline(time.Time) error { return nil }

// FuzzHTTP1Conn feeds the Handler arbitrary guest bytes, and the
// upstream's answers arbitrary bytes too: requests, bodies, responses
// and upgrades in any order. It checks that Serve returns and ends the
// stream, whatever the bytes (SEC05-default-deny, fail closed).
func FuzzHTTP1Conn(f *testing.F) {
	f.Add([]byte(get("/a")+get("/b")), []byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nokHTTP/1.1 200 OK\r\n\r\n"))
	f.Add([]byte("POST / HTTP/1.1\r\nHost: example.com\r\nTransfer-Encoding: chunked\r\nExpect: 100-continue\r\n\r\n3\r\nabc\r\n0\r\n\r\n"),
		[]byte("HTTP/1.1 100 Continue\r\n\r\nHTTP/1.1 204 No Content\r\n\r\n"))
	f.Add([]byte(wsRequest+"\x81\x02hi"), []byte("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n\x81\x02hi"))
	f.Add([]byte("HEAD / HTTP/1.0\r\nHost: example.com\r\n\r\n"), []byte("HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n2\r\nok\r\n0\r\n\r\n"))
	f.Add([]byte("GET https://u:p@example.com/%2e%2e HTTP/1.1\r\nHost: example.com\r\n\r\n"), []byte(""))
	n, ref := dnsname.FromHost(testName)
	if ref != nil {
		f.Fatal(ref)
	}
	f.Fuzz(func(t *testing.T, guestBytes, upstreamBytes []byte) {
		steps := &httpreq.Steps{RemoveCredentials: &passStep{}, Policy: &policyStep{}, Response: dropCookies{}}
		h := New(Config{
			Log:   slog.New(slog.DiscardHandler),
			Steps: func(*stream.Inspected) *httpreq.Steps { return steps },
		})
		conn := &memConn{r: bytes.NewReader(guestBytes)}
		ctl := newFakeCtl(conn)
		s := &inspect.Stream{
			Inspected: &stream.Inspected{
				VM: "work", Generation: 1, ID: 1, Name: n, Port: 443,
				Protocol: policy.StreamTLS, Mode: stream.ModeInspect, Conn: conn, Control: ctl, Began: time.Now(),
			},
			Conn: conn, TLS: true,
			Upstream: func(context.Context) (net.Conn, error) {
				return &memConn{r: bytes.NewReader(upstreamBytes)}, nil
			},
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			h.Serve(s)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("Serve didn't return")
		}
		select {
		case <-ctl.done:
		default:
			t.Fatal("Serve returned with the stream open")
		}
	})
}
