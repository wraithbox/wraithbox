// Package download is wb-download's fetching: the checks on every host
// and URL, the deadlines, the restore image and Claude Code runs, and
// the records it writes for wb-hostd (S17-03-downloads,
// S17-04-restore-and-release). cmd/wb-download checks its start,
// confines itself and calls Serve.
//
// Everything a server sends is untrusted. Every connection goes through
// internal/proxyd/upstream's Dialer, TLS is checked against the system
// roots, no redirect and no proxy is followed, and every body is bounded
// before it is read. Each request, and each refusal of one, is reported
// to wb-hostd with its rule and logged (SEC10-audit).
package download

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
	downloadv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/download/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guesttext"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/upstream"
)

// The deadlines of S17-03-downloads, "Deadlines". Each is the table's
// value.
const (
	// connectTimeout bounds a connection's setup, from the lookup to the
	// end of the TLS handshake (download-connect-timeout).
	connectTimeout = 30 * time.Second
	// idleTimeout bounds the wait for each byte of a response
	// (download-idle-timeout).
	idleTimeout = 60 * time.Second
	// shortDeadline bounds a whole request for the catalog, a HEAD, the
	// channel file, the manifest or the signature (download-deadline).
	shortDeadline = 2 * time.Minute
	// binaryDeadline bounds a whole request for the Claude Code binary.
	binaryDeadline = 30 * time.Minute
	// imageDeadline bounds a whole request for the restore image.
	imageDeadline = 12 * time.Hour
)

// httpsPort is the one port wb-download connects to (S17-03-downloads,
// "Hosts"). Its profile allows no other TCP port.
const httpsPort = 443

// maxHeaderBytes bounds a response's header.
const maxHeaderBytes = 64 << 10

// userAgent is the User-Agent of every request.
const userAgent = "wb-download"

// maxLogText bounds each text field from a server in a log record, such
// as a header value or a TLS error.
const maxLogText = 256

// Failure ends a request or a run with its rule. Detail is for the log,
// and may hold server text already escaped.
type Failure struct {
	Rule   record.Rule
	Detail string
}

func (f *Failure) Error() string { return string(f.Rule) + ": " + f.Detail }

func fail(rule record.Rule, format string, args ...any) *Failure {
	return &Failure{Rule: rule, Detail: fmt.Sprintf(format, args...)}
}

// serverText is text from a server as a log record holds it
// (internal/guesttext).
func serverText(s string) string { return guesttext.LogField(s, maxLogText) }

// Dialer opens a TCP connection to host on port, after the checks of
// S07-07-hosts-and-modes, "Upstream address". In the shipped program it
// is internal/proxyd/upstream's Dialer.
type Dialer func(ctx context.Context, host string, port uint16) (net.Conn, error)

// limits are the deadlines a Fetcher applies. Only tests shorten them.
type limits struct {
	connect, idle, short, binary, image time.Duration
}

var defaultLimits = limits{
	connect: connectTimeout, idle: idleTimeout,
	short: shortDeadline, binary: binaryDeadline, image: imageDeadline,
}

// Fetcher sends the requests of one run. Its hosts, dialer, trust roots
// and limits are set by NewFetcher, and only tests in this package
// replace them: no caller can widen what it reaches.
type Fetcher struct {
	entry  string
	log    *slog.Logger
	report func(*downloadv1.RequestReport) error

	hosts  []string
	dial   Dialer
	roots  *x509.CertPool
	limits limits
}

// NewFetcher returns the Fetcher of an entry. report receives each
// request's report. Every connection goes through
// internal/proxyd/upstream's Dialer: wb-download needs only the dialer
// of wb-proxyd, so it uses that type as it is instead of a copy of the
// address rule.
func NewFetcher(entry string, log *slog.Logger, report func(*downloadv1.RequestReport) error) *Fetcher {
	return &Fetcher{
		entry:  entry,
		log:    log,
		report: report,
		hosts:  record.Hosts(entry),
		dial:   upstream.New(log).Dial,
		limits: defaultLimits,
	}
}

// request is one request a run sends.
type request struct {
	method string
	url    *url.URL
	// from, when above 0, adds Range: bytes=<from>-.
	from     int64
	deadline time.Duration
}

// exchange is one request in flight.
type exchange struct {
	ctx   context.Context
	att   *attempt
	resp  *http.Response
	bytes int64
}

// checkURL refuses a URL outside the entry before any connection
// (S17-03-downloads, "Hosts"): a scheme other than https, a user, a
// port, a host outside the entry, a query or a fragment, or a path the
// entry doesn't fetch from that host.
func (f *Fetcher) checkURL(u *url.URL) *Failure {
	switch {
	case u.Scheme != "https":
		return fail(record.RuleHostRefused, "the scheme %s isn't https", serverText(u.Scheme))
	case u.User != nil:
		return fail(record.RuleHostRefused, "the URL has a user")
	case u.Port() != "":
		return fail(record.RuleHostRefused, "the URL names port %s, not the default 443", serverText(u.Port()))
	case !slices.Contains(f.hosts, u.Hostname()):
		return fail(record.RuleHostRefused, "the host %s is outside the %s entry", serverText(u.Hostname()), f.entry)
	case u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "":
		return fail(record.RuleRecordForm, "the URL has a query or a fragment")
	case !record.HostPath(f.entry, u.Hostname(), u.EscapedPath()):
		return fail(record.RuleRecordForm, "the path %s isn't one the entry fetches from %s", serverText(u.EscapedPath()), u.Hostname())
	}
	return nil
}

// fetch sends one request, hands a response that isn't a redirect to
// body, and reports the request with its outcome. Every outcome but a
// clean one is a *Failure.
func (f *Fetcher) fetch(ctx context.Context, req request, body func(*exchange) *Failure) *Failure {
	rep := &downloadv1.RequestReport{Method: req.method}
	if fl := f.checkURL(req.url); fl != nil {
		return f.finish(rep, fl)
	}
	rep.Host, rep.Path = req.url.Hostname(), req.url.EscapedPath()
	ctx, cancel := context.WithTimeoutCause(ctx, req.deadline,
		fail(record.RuleDeadline, "the request took longer than %s", req.deadline))
	defer cancel()
	x := &exchange{ctx: ctx, att: &attempt{f: f, host: rep.Host}}
	httpReq, err := http.NewRequestWithContext(ctx, req.method, req.url.String(), http.NoBody)
	if err != nil {
		return f.finish(rep, fail(record.RuleRecordForm, "the request can't be made: %v", err))
	}
	httpReq.Header.Set("User-Agent", userAgent)
	if req.from > 0 {
		httpReq.Header.Set("Range", "bytes="+strconv.FormatInt(req.from, 10)+"-")
	}
	resp, err := x.att.client().Do(httpReq)
	rep.Address = x.att.address()
	if err != nil {
		return f.finish(rep, x.classify(err, false))
	}
	defer func() { _ = resp.Body.Close() }()
	x.resp = resp
	fl := checkStatus(resp)
	if fl == nil {
		rep.Status = uint32(resp.StatusCode) //nolint:gosec // checkStatus kept it to 100-599
		fl = checkRedirect(resp)
	}
	if fl == nil {
		fl = body(x)
	}
	rep.Bytes = uint64(x.bytes) //nolint:gosec // x.bytes counts bytes read, never below 0
	return f.finish(rep, fl)
}

// checkStatus refuses a status outside 100 to 599, which net/http
// passes on from any three digits, with download-response-invalid
// (S17-03-downloads, "Failures"). The report then has no status, so its
// form holds and the request is still audited (SEC10-audit).
func checkStatus(resp *http.Response) *Failure {
	if resp.StatusCode >= 100 && resp.StatusCode <= 599 {
		return nil
	}
	return fail(record.RuleResponseInvalid, "status %d is outside 100 to 599", resp.StatusCode)
}

// checkRedirect refuses every 3xx status (S17-03-downloads, "Hosts").
func checkRedirect(resp *http.Response) *Failure {
	if resp.StatusCode < 300 || resp.StatusCode > 399 {
		return nil
	}
	return fail(record.RuleRedirectRefused, "status %d, a redirect to %s", resp.StatusCode, serverText(resp.Header.Get("Location")))
}

// finish logs the request and reports it, and returns fl. A report that
// can't be written ends the run instead. A report outside its form is
// replaced by a minimal one, so that no remote input drops a request's
// audit record (SEC10-audit, S17-03-downloads, "Audit").
func (f *Fetcher) finish(rep *downloadv1.RequestReport, fl *Failure) *Failure {
	f.logRequest(rep, fl)
	if fl != nil {
		rep.Rule = string(fl.Rule)
	}
	err := f.report(rep)
	if err == nil {
		return fl
	}
	if _, ok := errors.AsType[*record.FormError](err); !ok {
		return fail(record.RuleResultWrite, "the request's report: %v", err)
	}
	formFl := fail(record.RuleRecordForm, "the request's report: %v", err)
	f.log.Error("download request report refused", "rule", string(formFl.Rule), "decision", "refuse", "reason", formFl.Detail)
	if fl == nil {
		fl = formFl
	}
	minimal := &downloadv1.RequestReport{Method: rep.GetMethod(), Host: rep.GetHost(), Path: rep.GetPath(), Rule: string(fl.Rule)}
	if err := f.report(minimal); err != nil {
		return fail(record.RuleRecordForm, "the request's minimal report: %v", err)
	}
	return fl
}

// logRequest logs a request with its outcome, and the rule when it was
// refused.
func (f *Fetcher) logRequest(rep *downloadv1.RequestReport, fl *Failure) {
	attrs := []slog.Attr{
		slog.String("method", rep.GetMethod()), slog.String("host", rep.GetHost()),
		slog.String("address", rep.GetAddress()), slog.String("path", rep.GetPath()),
		slog.Int("status", int(rep.GetStatus())), slog.Uint64("bytes", rep.GetBytes()),
	}
	if fl == nil {
		attrs = append(attrs, slog.String("decision", "allow"))
		f.log.LogAttrs(context.Background(), slog.LevelInfo, "download request", attrs...)
		return
	}
	attrs = append(attrs, slog.String("rule", string(fl.Rule)), slog.String("decision", "refuse"), slog.String("reason", fl.Detail))
	f.log.LogAttrs(context.Background(), slog.LevelWarn, "download request refused", attrs...)
}

// classify names the rule of a request that failed with err, before its
// response (inBody false) or while its body was read.
func (x *exchange) classify(err error, inBody bool) *Failure {
	if fl, ok := errors.AsType[*Failure](context.Cause(x.ctx)); ok {
		return fl
	}
	if fl := x.att.failure.Load(); fl != nil {
		return fl
	}
	if ic := x.att.idle.Load(); ic != nil && ic.fired.Load() {
		return fail(record.RuleIdleTimeout, "no byte for %s", x.att.f.limits.idle)
	}
	if inBody {
		return fail(record.RuleShort, "the body ended early: %s", serverText(err.Error()))
	}
	return fail(record.RuleResponseInvalid, "no response: %s", serverText(err.Error()))
}

// attempt is the one connection of one request. Keep-alives are off, so
// each request dials, and is checked, on its own.
type attempt struct {
	f    *Fetcher
	host string

	// The dial runs on a goroutine of the transport, which can still
	// run after Do returned on a cancelled request, so what it learns
	// is kept atomically.
	addr    atomic.Pointer[netip.Addr]
	idle    atomic.Pointer[idleConn]
	failure atomic.Pointer[Failure]
}

// client is an HTTP client that connects only through dialTLS: no proxy
// (Transport.Proxy is nil, so HTTPS_PROXY doesn't apply), no plain
// HTTP, no redirect, no compression, HTTP/1.1 only, and one connection
// per request.
func (a *attempt) client() *http.Client {
	t := &http.Transport{
		Proxy: nil,
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New("download: plain connections are refused")
		},
		DialTLSContext:         a.dialTLS,
		DisableKeepAlives:      true,
		DisableCompression:     true,
		MaxResponseHeaderBytes: maxHeaderBytes,
		TLSNextProto:           map[string]func(string, *tls.Conn) http.RoundTripper{},
	}
	return &http.Client{
		Transport: t,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (a *attempt) address() string {
	if p := a.addr.Load(); p != nil {
		return p.String()
	}
	return ""
}

// errConnect is the cause of a connection setup past connectTimeout.
var errConnect = errors.New("connection setup timed out")

// dialTLS connects to the request's host on port 443 through the
// Dialer, and completes a TLS handshake checked against the trust roots
// for that host, all within the connect limit.
func (a *attempt) dialTLS(ctx context.Context, _, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host != a.host || port != strconv.Itoa(httpsPort) {
		fl := fail(record.RuleHostRefused, "a connection to %s, not %s:%d", serverText(address), a.host, httpsPort)
		a.failure.Store(fl)
		return nil, fl
	}
	connCtx, cancel := context.WithTimeoutCause(ctx, a.f.limits.connect, errConnect)
	defer cancel()
	raw, err := a.f.dial(connCtx, host, httpsPort)
	if err != nil {
		if r, ok := errors.AsType[*upstream.Refusal](err); ok && r.Addr.IsValid() {
			// The report names the address the rule refused.
			addr := r.Addr.Unmap().WithZone("")
			a.addr.Store(&addr)
		}
		if fl := dialFailure(ctx, connCtx, err, a.f.limits.connect); fl != nil {
			a.failure.Store(fl)
		}
		return nil, err
	}
	if ap, parseErr := netip.ParseAddrPort(raw.RemoteAddr().String()); parseErr == nil {
		addr := ap.Addr().Unmap().WithZone("")
		a.addr.Store(&addr)
	}
	ic := &idleConn{Conn: raw, idle: a.f.limits.idle}
	a.idle.Store(ic)
	tc := tls.Client(ic, &tls.Config{
		ServerName: host,
		RootCAs:    a.f.roots,
		MinVersion: tls.VersionTLS12,
		NextProtos: []string{"http/1.1"},
	})
	if err := tc.HandshakeContext(connCtx); err != nil {
		_ = raw.Close()
		switch {
		case ctx.Err() != nil:
			// The request's own deadline or the run's cancellation:
			// classify names it from the cause.
		case errors.Is(context.Cause(connCtx), errConnect):
			a.failure.Store(fail(record.RuleConnectTimeout, "no TLS session within %s", a.f.limits.connect))
		default:
			a.failure.Store(fail(record.RuleTLSFailed, "the TLS handshake failed: %s", serverText(err.Error())))
		}
		return nil, err
	}
	return tc, nil
}

// dialFailure names the rule of a failed dial. It returns nil when the
// request's ctx ended, whose cause names the rule.
func dialFailure(ctx, connCtx context.Context, err error, limit time.Duration) *Failure {
	select {
	case <-ctx.Done():
		return nil
	default:
	}
	if errors.Is(context.Cause(connCtx), errConnect) {
		return fail(record.RuleConnectTimeout, "no connection within %s", limit)
	}
	if r, ok := errors.AsType[*upstream.Refusal](err); ok {
		if r.Rule == upstream.RuleConnectFailed && timedOut(err) {
			return fail(record.RuleConnectTimeout, "no connection: %s", serverText(err.Error()))
		}
		return fail(record.Rule(r.Rule), "%s", serverText(err.Error()))
	}
	return fail(record.RuleUpstreamConnectFailed, "%s", serverText(err.Error()))
}

func timedOut(err error) bool {
	var ne net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) ||
		(errors.As(err, &ne) && ne.Timeout())
}

// idleConn sets a read deadline of idle before each read, so a server
// that stops sending fails the read, and records that it did.
type idleConn struct {
	net.Conn
	idle  time.Duration
	fired atomic.Bool
}

func (c *idleConn) Read(b []byte) (int, error) {
	if err := c.SetReadDeadline(time.Now().Add(c.idle)); err != nil {
		return 0, err
	}
	n, err := c.Conn.Read(b)
	if err != nil && errors.Is(err, os.ErrDeadlineExceeded) {
		c.fired.Store(true)
	}
	return n, err
}
