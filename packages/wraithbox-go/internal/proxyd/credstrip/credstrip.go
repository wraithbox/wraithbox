// Package credstrip is the credential removal step of
// S07-08-requests-and-credentials, "Order of the steps", step 2, and
// the response step that removes credential headers on a host with a
// binding (SEC04-no-guest-secrets).
//
// On every inspected host it removes `Authorization`,
// `Proxy-Authorization` and `Cookie` from each request, whatever the
// method, and each header the host's profile names ("Headers", "Named
// places"). Names are matched after httpreq.FoldFieldName, so a name in
// another case or with another separator goes too. Each removal is
// logged with the header's name and credential-header-removed, never
// the value (SEC10-audit). A removed value that no one gave the guest
// is a finding, guest-credential-found, logged with the header's name
// and, for `Authorization` and `Proxy-Authorization`, the scheme
// ("Injection and findings"). Findings go through internal/ratelog with
// one window per header name, so one Remover per VM rate-limits that
// VM's findings, and a finding on one header never hides one on another
// (S04-08-records-and-bounds, "Host work the guest can cause").
//
// The parameter scan isn't here yet (#895). Until it is, a request to a
// host whose profile names credential parameters is refused with a 403
// and http-step-missing, which fails closed. A request to a host whose
// profile this package has no places for is refused with a 500 and
// http-step-missing.
//
// On a host with a credential binding, the response step removes every
// `Set-Cookie`, `X-OAuth-Scopes`, `X-Accepted-OAuth-Scopes` and
// `X-OAuth-Client-Id` from the response's header and trailer fields, and
// logs each with set-cookie-bound-host or credential-header-bound-host
// ("Credential headers in responses").
//
// Nothing here reads the mode: audit mode relaxes none of it, since
// credential removal runs before the HTTP policy step that audit mode
// relaxes. The package parses no header value beyond its first token
// and a cookie's name, and has no OS code.
package credstrip

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guesttext"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy/builtin"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/ratelog"
)

// The rules of this package (S07-08-requests-and-credentials,
// "Injection and findings", "Credential headers in responses").
const (
	// RuleHeaderRemoved: a credential header was removed from a request.
	RuleHeaderRemoved = "credential-header-removed"
	// RuleGuestCredential: a removed value was neither a placeholder the
	// VM was given nor a binding's fixed public value, so the guest holds
	// a credential from somewhere else. A detection finding.
	RuleGuestCredential = "guest-credential-found" //nolint:gosec // G101: a rule name, not a credential.
	// RuleSetCookieBound: a `Set-Cookie` was removed from a response on
	// a host with a credential binding.
	RuleSetCookieBound = "set-cookie-bound-host"
	// RuleHeaderBound: one of the OAuth headers that describe the
	// injected credential was removed from a response on a host with a
	// credential binding.
	RuleHeaderBound = "credential-header-bound-host"
	// RuleStepMissing: a request to a host whose profile names
	// credential parameters, while the parameter scan isn't in place.
	RuleStepMissing = httpreq.RuleStepMissing
)

// Profiles says which built-in profile and kind a host has. M3.7
// implements it from the catalog and the remotes of the VM's projects
// (S07-08-requests-and-credentials, "Named places"). Profile reports
// false for a host with no profile. A git host whose kind isn't known
// has the git hosting profile and builtin.NoKind.
type Profiles interface {
	Profile(host dnsname.Name) (builtin.Profile, builtin.Kind, bool)
}

// KnownValues says which removed values the guest was given: a
// placeholder of the VM's, or the fixed public value of a binding on
// host. M4.10 implements it (#908). Known takes the header's name as
// listed here and the whole field value.
type KnownValues interface {
	Known(host dnsname.Name, header, value string) bool
}

// Bindings says whether a host has a credential binding. M4.10
// implements it.
type Bindings interface {
	Bound(host dnsname.Name) bool
}

// NothingKnown is the KnownValues of a VM that was given no
// placeholder and has no binding: every removed value is a finding.
type NothingKnown struct{}

// Known reports false.
func (NothingKnown) Known(dnsname.Name, string, string) bool { return false }

// NoBindings is the Bindings of a VM with no credential binding.
type NoBindings struct{}

// Bound reports false.
func (NoBindings) Bound(dnsname.Name) bool { return false }

// Config is what New needs. Profiles, Known and Bindings are required,
// so a wiring that leaves one out fails at New and never strips less
// than the spec asks. Until M4.10, a VM's wiring passes NothingKnown and
// NoBindings by name.
type Config struct {
	// VM names the VM in every record.
	VM       string
	Profiles Profiles
	Known    KnownValues
	Bindings Bindings
	// Log is the logger; nil means slog.Default(). Findings go through
	// internal/ratelog with FindingWindow, one window per header name.
	Log *slog.Logger
	// FindingWindow is ratelog's window for findings; zero means
	// ratelog.Window.
	FindingWindow time.Duration
}

// Remover is the credential removal step and the response step of one
// VM. It is an httpreq.Step and an httpreq.ResponseStep, and is safe
// for concurrent use by the VM's streams.
type Remover struct {
	vm       string
	profiles Profiles
	known    KnownValues
	bindings Bindings
	log      *slog.Logger
	// findings holds one rate-limited logger per header name, so a
	// finding on one header never holds back one on another.
	findings map[string]*slog.Logger
}

var (
	_ httpreq.Step         = (*Remover)(nil)
	_ httpreq.ResponseStep = (*Remover)(nil)
)

// New returns the Remover of one VM.
func New(cfg Config) (*Remover, error) {
	if cfg.Profiles == nil || cfg.Known == nil || cfg.Bindings == nil {
		return nil, errors.New("credstrip: Profiles, Known and Bindings are required")
	}
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	window := cfg.FindingWindow
	if window == 0 {
		window = ratelog.Window
	}
	findings := map[string]*slog.Logger{}
	for _, name := range headerNames() {
		findings[name] = ratelog.NewAt(log, window, time.Now)
	}
	return &Remover{
		vm: cfg.VM, profiles: cfg.Profiles, known: cfg.Known, bindings: cfg.Bindings,
		log: log, findings: findings,
	}, nil
}

// logCut is how many bytes of a string from the guest or a server a
// record holds, as internal/proxyd/http1 cuts them.
const logCut = 253

// attrs are the attributes of every record: the rule, the VM and the
// host, then more.
func (r *Remover) attrs(rule string, host dnsname.Name, more ...slog.Attr) []slog.Attr {
	return append([]slog.Attr{
		slog.String("rule", rule),
		slog.String("vm", r.vm),
		slog.String("host", guesttext.LogField(host.String(), logCut)),
	}, more...)
}

// Apply removes the guest's credential headers from req, logs each
// removal and each finding, and refuses req when its host's profile
// names credential parameters (S07-08-requests-and-credentials,
// "Headers", "Parameters"; SEC04-no-guest-secrets).
func (r *Remover) Apply(req *httpreq.Request) *httpreq.Refusal {
	host := req.Binding.Name
	pl, known := r.placesOf(host)
	for _, name := range appendNew(slices.Clone(alwaysRemoved), pl.headers...) {
		r.removeRequestHeader(req.Header, host, name)
	}
	if !known {
		// A profile without a table here may name places this step can't
		// remove, so its host gets no request (SEC04-no-guest-secrets).
		// The caller logs the refusal with its rule.
		return &httpreq.Refusal{
			Status: http.StatusInternalServerError, Rule: RuleStepMissing,
			Detail: "the credential places of the host's profile are not known",
		}
	}
	if len(pl.params) > 0 {
		// The parameter scan is #895's. Until it is in place, a host
		// whose profile names parameters gets no request, so no
		// parameter credential goes upstream (SEC04-no-guest-secrets).
		// The caller logs the refusal with its rule.
		return &httpreq.Refusal{
			Status: http.StatusForbidden, Rule: RuleStepMissing,
			Detail: "the credential parameter scan for the host's profile is not in place",
		}
	}
	return nil
}

// placesOf returns the places host's profile names, and false when the
// profile is one placesFor doesn't know, which it logs with the profile.
// A host with no profile names none, so only alwaysRemoved goes.
func (r *Remover) placesOf(host dnsname.Name) (places, bool) {
	p, k, ok := r.profiles.Profile(host)
	if !ok {
		return places{}, true
	}
	pl, known := placesFor(p, k)
	if !known {
		r.log.LogAttrs(context.Background(), slog.LevelWarn, "the host's profile has no credential places",
			r.attrs(RuleStepMissing, host, slog.String("profile", guesttext.LogField(string(p), logCut)))...)
	}
	return pl, known
}

// removeRequestHeader removes every field of h whose name folds to
// name's, logs the removal with the count of fields, and logs a finding
// for each value no one gave the guest. An empty value holds no
// credential, so it is no finding.
func (r *Remover) removeRequestHeader(h http.Header, host dnsname.Name, name string) {
	values := removeFolded(h, name)
	if len(values) == 0 {
		return
	}
	r.log.LogAttrs(context.Background(), slog.LevelInfo, "credential header removed",
		r.attrs(RuleHeaderRemoved, host, slog.String("header", name), slog.Int("fields", len(values)))...)
	for _, v := range values {
		if v == "" || r.known.Known(host, name, v) {
			continue
		}
		more := []slog.Attr{slog.String("header", name)}
		if name == "Authorization" || name == "Proxy-Authorization" {
			more = append(more, slog.String("scheme", Scheme(v)))
		}
		r.findings[name].LogAttrs(context.Background(), slog.LevelWarn, "guest credential found",
			r.attrs(RuleGuestCredential, host, more...)...)
	}
}

// removeFolded deletes every field of h whose name folds to name's
// (httpreq.FoldFieldName), and returns their values. A reader that
// doesn't put names in canonical form, or a server that reads
// `X.Api.Key` as `X-Api-Key`, can't keep a field past it.
func removeFolded(h http.Header, name string) []string {
	want := httpreq.FoldFieldName(name)
	var values []string
	for _, key := range slices.Sorted(maps.Keys(h)) {
		if httpreq.FoldFieldName(key) == want {
			values = append(values, h[key]...)
			delete(h, key)
		}
	}
	return values
}

// schemes are the authentication schemes a finding names, from the
// IANA HTTP Authentication Scheme Registry and the token schemes git
// hosts take. A first token outside the list is logged as "unlisted":
// a value with no scheme starts with the credential itself, so no token
// of the value is ever logged as it came.
var schemes = []string{
	"AWS4-HMAC-SHA256", "Basic", "Bearer", "Concealed", "Digest", "DPoP", "GNAP", "HOBA",
	"Mutual", "Negotiate", "NTLM", "PrivateToken", "SCRAM-SHA-1", "SCRAM-SHA-256",
	"Token", "vapid",
}

// Scheme returns the scheme of an `Authorization` value as the list
// above spells it: its first token, up to a space or a tab, compared
// without ASCII case. It returns "unlisted" for any other first token
// and "none" for a value that is blank.
func Scheme(v string) string {
	v = strings.TrimLeft(v, " \t")
	if v == "" {
		return "none"
	}
	first := v
	if i := strings.IndexAny(v, " \t"); i >= 0 {
		first = v[:i]
	}
	for _, s := range schemes {
		if asciiEqualFold(first, s) {
			return s
		}
	}
	return "unlisted"
}

// asciiEqualFold compares without ASCII case, and folds nothing else.
func asciiEqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		if lower(a[i]) != lower(b[i]) {
			return false
		}
	}
	return true
}

func lower(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}
