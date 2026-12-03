package credstrip

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guesttext"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
)

// boundResponseHeaders are the headers other than `Set-Cookie` that a
// response on a host with a binding loses: they describe the injected
// credential.
var boundResponseHeaders = []string{"X-OAuth-Scopes", "X-Accepted-OAuth-Scopes", "X-OAuth-Client-Id"}

// maxCookieRecords bounds the records of one response's cookies, one
// per `Set-Cookie`, so a server can't make an unbounded number. The
// rest are counted in one more record (SEC13-bounded-resources).
const maxCookieRecords = 16

// Response removes the credential headers of a response on a host with
// a binding (S07-08-requests-and-credentials, "Credential headers in
// responses"; SEC04-no-guest-secrets).
func (r *Remover) Response(req *httpreq.Request, h http.Header) {
	r.removeBound(req.Binding.Name, h, "header")
}

// Trailer removes the same fields from a response's trailer, which a
// client library can merge into its headers.
func (r *Remover) Trailer(req *httpreq.Request, h http.Header) {
	r.removeBound(req.Binding.Name, h, "trailer")
}

// removeBound removes the credential fields of part from h when host
// has a binding, and logs each: one record per cookie, with its name,
// up to maxCookieRecords, and one per other header with its count of
// fields.
func (r *Remover) removeBound(host dnsname.Name, h http.Header, part string) {
	if !r.bindings.Bound(host) {
		return
	}
	cookies := removeFolded(h, "Set-Cookie")
	for i, v := range cookies {
		if i == maxCookieRecords {
			r.log.LogAttrs(context.Background(), slog.LevelInfo, "response credential header removed",
				r.attrs(RuleSetCookieBound, host, slog.String("header", "Set-Cookie"), slog.String("part", part),
					slog.Int("more_cookies", len(cookies)-i))...)
			break
		}
		r.log.LogAttrs(context.Background(), slog.LevelInfo, "response credential header removed",
			r.attrs(RuleSetCookieBound, host, slog.String("header", "Set-Cookie"), slog.String("part", part),
				slog.String("cookie", guesttext.LogField(CookieName(v), logCut)))...)
	}
	for _, name := range boundResponseHeaders {
		if n := len(removeFolded(h, name)); n > 0 {
			r.log.LogAttrs(context.Background(), slog.LevelInfo, "response credential header removed",
				r.attrs(RuleHeaderBound, host, slog.String("header", name), slog.String("part", part),
					slog.Int("fields", n))...)
		}
	}
}

// CookieName returns the name of a `Set-Cookie` value: the bytes before
// its first `=`, in the part before the first `;`, without the
// whitespace around them (RFC 6265, section 5.2). A value with no `=`
// there is a cookie whose bytes some clients take as its value, so it
// returns "" for it and never logs those bytes.
func CookieName(v string) string {
	pair, _, _ := strings.Cut(v, ";")
	name, _, ok := strings.Cut(pair, "=")
	if !ok {
		return ""
	}
	return strings.Trim(name, " \t")
}
