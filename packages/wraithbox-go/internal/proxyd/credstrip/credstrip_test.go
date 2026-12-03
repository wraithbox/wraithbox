package credstrip

import (
	"bytes"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy/builtin"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
)

// The cases through the HTTP/1.1 request steps with a test upstream
// are TestC05* in internal/proxyd/http1. These test the tables and the
// parts of the step on their own.

// oneProfile gives every host one profile and kind; with none set, the
// host has no profile.
type oneProfile struct {
	profile builtin.Profile
	kind    builtin.Kind
}

func (o oneProfile) Profile(dnsname.Name) (builtin.Profile, builtin.Kind, bool) {
	return o.profile, o.kind, o.profile != ""
}

type allBound struct{}

func (allBound) Bound(dnsname.Name) bool { return true }

func newRemover(t testing.TB, p Profiles, b Bindings, log *bytes.Buffer) *Remover {
	t.Helper()
	r, err := New(Config{
		VM: "work", Profiles: p, Known: NothingKnown{}, Bindings: b,
		Log: slog.New(slog.NewTextHandler(log, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func request(t testing.TB) *httpreq.Request {
	t.Helper()
	n, r := dnsname.FromHost("example.com")
	if r != nil {
		t.Fatal(r)
	}
	return &httpreq.Request{Method: "GET", Header: http.Header{}, Binding: httpreq.Binding{Name: n, Port: 443, TLS: true}}
}

// TestNamedPlaces: the table of S07-08-requests-and-credentials, "Named
// places", per profile and kind, and the union for a git host with no
// kind.
func TestNamedPlaces(t *testing.T) {
	cases := []struct {
		profile       builtin.Profile
		kind          builtin.Kind
		headers       []string
		params        []string
		caseSensitive bool
	}{
		{builtin.ModelAPI, builtin.NoKind, []string{"Authorization", "X-Api-Key"}, nil, false},
		{builtin.GitHosting, builtin.GitHub, []string{"Authorization"}, nil, false},
		{
			builtin.GitHosting, builtin.GitLab,
			[]string{"Private-Token", "Job-Token", "Deploy-Token"},
			[]string{"private_token", "access_token", "job_token", "bearer_token"},
			true,
		},
		{builtin.GitHosting, builtin.Gitea, nil, []string{"token", "access_token"}, true},
		{
			builtin.GitHosting, builtin.NoKind,
			[]string{"Authorization", "Private-Token", "Job-Token", "Deploy-Token"},
			[]string{"token", "access_token", "private_token", "job_token", "bearer_token"},
			true,
		},
		{builtin.PackageRegistries, builtin.NoKind, nil, nil, false},
	}
	for _, tc := range cases {
		got, ok := placesFor(tc.profile, tc.kind)
		if !ok || !sameSet(got.headers, tc.headers) || !sameSet(got.params, tc.params) ||
			(len(tc.params) > 0 && got.paramsCaseSensitive != tc.caseSensitive) {
			t.Errorf("%s/%s: got %+v", tc.profile, tc.kind, got)
		}
	}
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// TestNewRequiresEach: a Config without one of its interfaces is
// refused, so no wiring strips less than the spec asks.
func TestNewRequiresEach(t *testing.T) {
	for _, cfg := range []Config{
		{Known: NothingKnown{}, Bindings: NoBindings{}},
		{Profiles: oneProfile{}, Bindings: NoBindings{}},
		{Profiles: oneProfile{}, Known: NothingKnown{}},
	} {
		if r, err := New(cfg); err == nil || r != nil {
			t.Errorf("New(%+v) = %v, %v, want an error", cfg, r, err)
		}
	}
}

// TestRemoveFolded: every spelling whose folded name is a credential
// header's goes, and the record names the header as listed, never the
// guest's spelling or a value.
func TestRemoveFolded(t *testing.T) {
	var log bytes.Buffer
	r := newRemover(t, oneProfile{profile: builtin.GitHosting, kind: builtin.GitHub}, NoBindings{}, &log)
	req := request(t)
	for _, k := range []string{"Authorization", "AUTHORIZATION", "Proxy.Authorization", "Cookie", "X-Kept"} {
		req.Header[k] = []string{"Token v-" + k}
	}
	if ref := r.Apply(req); ref != nil {
		t.Fatalf("refused: %v", ref)
	}
	if len(req.Header) != 1 || req.Header.Get("X-Kept") == "" {
		t.Errorf("left %v, want only X-Kept", req.Header)
	}
	out := log.String()
	if strings.Contains(out, "v-") || strings.Contains(out, "AUTHORIZATION") || strings.Contains(out, "Proxy.Authorization") {
		t.Errorf("the log holds a value or the guest's spelling:\n%s", out)
	}
	for _, want := range []string{"header=Authorization fields=2", "header=Proxy-Authorization fields=1", "header=Cookie fields=1", "scheme=Token"} {
		if !strings.Contains(out, want) {
			t.Errorf("the log lacks %q:\n%s", want, out)
		}
	}
}

// TestEmptyValueNoFinding: an empty credential header is removed and
// logged, and holds nothing to report.
func TestEmptyValueNoFinding(t *testing.T) {
	var log bytes.Buffer
	r := newRemover(t, oneProfile{}, NoBindings{}, &log)
	req := request(t)
	req.Header["Cookie"] = []string{""}
	if ref := r.Apply(req); ref != nil || len(req.Header) != 0 {
		t.Fatalf("got %v and %v", ref, req.Header)
	}
	if out := log.String(); !strings.Contains(out, RuleHeaderRemoved) || strings.Contains(out, RuleGuestCredential) {
		t.Errorf("got:\n%s", out)
	}
}

// TestParameterProfileRefused: a host whose profile names parameters
// is refused with a 403 and http-step-missing until #895, after its
// credential headers were removed.
func TestParameterProfileRefused(t *testing.T) {
	var log bytes.Buffer
	r := newRemover(t, oneProfile{profile: builtin.GitHosting, kind: builtin.GitLab}, NoBindings{}, &log)
	req := request(t)
	req.Header["Private-Token"] = []string{"glpat-x"}
	ref := r.Apply(req)
	if ref == nil || ref.Status != http.StatusForbidden || ref.Rule != httpreq.RuleStepMissing {
		t.Fatalf("got %v, want a 403 with %s", ref, httpreq.RuleStepMissing)
	}
	if len(req.Header) != 0 || !strings.Contains(log.String(), "header=Private-Token") {
		t.Errorf("left %v; log:\n%s", req.Header, log.String())
	}
}

// TestScheme: the scheme is the first token as the list spells it, and
// any other first token is never logged as it came.
func TestScheme(t *testing.T) {
	cases := map[string]string{
		"Bearer abc":         "Bearer",
		"bearer\tabc":        "Bearer",
		"  BASIC dXNlcg==":   "Basic",
		"token ghp_x":        "Token",
		"ghp_rawtoken":       "unlisted",
		"Bearerx abc":        "unlisted",
		"":                   "none",
		" \t ":               "none",
		"Negotiate":          "Negotiate",
		"\u212aelvin abc":    "unlisted",
		"AWS4-HMAC-SHA256 C": "AWS4-HMAC-SHA256",
	}
	for in, want := range cases {
		if got := Scheme(in); got != want {
			t.Errorf("Scheme(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestCookieName: the name before the first `=` of the first part, and
// "" for a cookie with no `=`, whose bytes are a value.
func TestCookieName(t *testing.T) {
	cases := map[string]string{
		"session=abc; Path=/": "session",
		" a b =c":             "a b",
		"=value":              "",
		"valueonly":           "",
		"valueonly; a=b":      "",
		"":                    "",
		"n=v=w":               "n",
	}
	for in, want := range cases {
		if got := CookieName(in); got != want {
			t.Errorf("CookieName(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestResponseManyCookies: past maxCookieRecords, the rest of a
// response's cookies are counted in one record.
func TestResponseManyCookies(t *testing.T) {
	var log bytes.Buffer
	r := newRemover(t, oneProfile{}, allBound{}, &log)
	h := http.Header{}
	for range maxCookieRecords + 5 {
		h.Add("Set-Cookie", "c=v")
	}
	r.Response(request(t), h)
	if len(h) != 0 {
		t.Fatalf("left %v", h)
	}
	if n := strings.Count(log.String(), RuleSetCookieBound); n != maxCookieRecords+1 {
		t.Errorf("%d records, want %d", n, maxCookieRecords+1)
	}
	if !strings.Contains(log.String(), "more_cookies=5") {
		t.Errorf("no count of the rest:\n%s", log.String())
	}
}

// TestUnknownProfileRefused: a host whose profile has no places here is
// refused with a 500 and http-step-missing, logged with the rule and the
// profile, after the headers every host loses were removed.
func TestUnknownProfileRefused(t *testing.T) {
	var log bytes.Buffer
	r := newRemover(t, oneProfile{profile: "container-registries"}, NoBindings{}, &log)
	req := request(t)
	req.Header["X-Api-Key"] = []string{"k"}
	req.Header["Authorization"] = []string{"Bearer x"}
	ref := r.Apply(req)
	if ref == nil || ref.Status != http.StatusInternalServerError || ref.Rule != httpreq.RuleStepMissing {
		t.Fatalf("got %v, want a 500 with %s", ref, httpreq.RuleStepMissing)
	}
	if req.Header.Get("Authorization") != "" {
		t.Errorf("Authorization left: %v", req.Header)
	}
	if out := log.String(); !strings.Contains(out, "rule="+httpreq.RuleStepMissing) ||
		!strings.Contains(out, "container-registries") {
		t.Errorf("no record of the unknown profile:\n%s", out)
	}
}

// TestEveryCatalogProfileKnown: every profile and kind in the built-in
// catalog has places, and each header they name has a findings window.
func TestEveryCatalogProfileKnown(t *testing.T) {
	names := headerNames()
	for _, e := range builtin.Entries() {
		pl, ok := placesFor(e.Profile, e.Kind)
		if !ok {
			t.Errorf("%s: profile %s/%s has no places", e.Host, e.Profile, e.Kind)
		}
		for _, h := range pl.headers {
			if !slices.Contains(names, h) {
				t.Errorf("%s: %s has no findings window", e.Host, h)
			}
		}
	}
}

// TestFindingsPerHeader: findings on two headers inside one window are
// both logged, so a decoy `Cookie` doesn't hide an `Authorization`.
func TestFindingsPerHeader(t *testing.T) {
	var log bytes.Buffer
	r, err := New(Config{
		VM: "work", Profiles: oneProfile{}, Known: NothingKnown{}, Bindings: NoBindings{},
		Log: slog.New(slog.NewTextHandler(&log, nil)), FindingWindow: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Cookie", "Cookie", "Authorization"} {
		req := request(t)
		req.Header[name] = []string{"v"}
		if ref := r.Apply(req); ref != nil {
			t.Fatalf("refused: %v", ref)
		}
	}
	out := log.String()
	for _, name := range []string{"Cookie", "Authorization"} {
		got := 0
		for line := range strings.SplitSeq(out, "\n") {
			if strings.Contains(line, RuleGuestCredential) && strings.Contains(line+" ", "header="+name+" ") {
				got++
			}
		}
		if got != 1 {
			t.Errorf("%d findings on %s, want 1:\n%s", got, name, out)
		}
	}
}
