package http1

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy/builtin"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/credstrip"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/stream"
)

// The C05-credentials-and-store cases of S07-08-requests-and-credentials,
// "Credential replacement", that need no binding of a VM, no VM and no
// parameter scan, through the request steps over HTTP/1.1 with a test
// upstream. The secret each test sends never reaches the log.

// secret is the credential the guest sends in these tests.
const secret = "ghp_c05secretvalue0123456789"

// fakeProfile gives every host one profile and kind; with none set, the
// host has no profile.
type fakeProfile struct {
	profile builtin.Profile
	kind    builtin.Kind
}

func (f fakeProfile) Profile(dnsname.Name) (builtin.Profile, builtin.Kind, bool) {
	return f.profile, f.kind, f.profile != ""
}

// fakeKnown knows the values it holds.
type fakeKnown map[string]bool

func (f fakeKnown) Known(_ dnsname.Name, _ string, v string) bool { return f[v] }

// fakeBound gives every host a binding.
type fakeBound struct{}

func (fakeBound) Bound(dnsname.Name) bool { return true }

// credEnv is newEnv with a credstrip.Remover as the credential removal
// step and the response step, logging to the env's log.
func credEnv(t *testing.T, o *origin, cfg credstrip.Config) *env {
	t.Helper()
	e := newEnv(t, o)
	if cfg.Profiles == nil {
		cfg.Profiles = fakeProfile{}
	}
	if cfg.Known == nil {
		cfg.Known = credstrip.NothingKnown{}
	}
	if cfg.Bindings == nil {
		cfg.Bindings = credstrip.NoBindings{}
	}
	cfg.VM = "work"
	cfg.Log = slog.New(slog.NewTextHandler(e.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	r, err := credstrip.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	e.steps = &httpreq.Steps{RemoveCredentials: r, Policy: e.policy, Response: r}
	return e
}

// wantNoSecret fails the test when the log holds the secret, or any
// part of it after its first five bytes.
func (e *env) wantNoSecret() {
	e.t.Helper()
	if logs := e.logs.String(); strings.Contains(logs, secret[5:]) {
		e.t.Errorf("the log holds the secret:\n%s", logs)
	}
}

// count is how many log lines hold every one of want.
func (e *env) count(want ...string) int {
	n := 0
	for line := range strings.SplitSeq(e.logs.String(), "\n") {
		all := line != ""
		for _, w := range want {
			all = all && strings.Contains(line, w)
		}
		if all {
			n++
		}
	}
	return n
}

// wantUpstreamWithout fails the test unless o got one request, without
// any of gone and with kept set to "kept".
func wantUpstreamWithout(t *testing.T, o *origin, gone []string, kept string) {
	t.Helper()
	reqs := o.requests()
	if len(reqs) != 1 {
		t.Fatalf("the origin got %d requests", len(reqs))
	}
	for _, f := range gone {
		if v := reqs[0].header.Values(f); len(v) > 0 {
			t.Errorf("upstream got %s: %q", f, v)
		}
	}
	if reqs[0].header.Get(kept) != "kept" {
		t.Errorf("upstream lost %s: %v", kept, reqs[0].header)
	}
}

// TestC05TokenOnGetRemoved: a token on a GET goes no further than
// wb-proxyd, and it is a finding with its scheme and header name and no
// value. Audit mode relaxes none of it.
func TestC05TokenOnGetRemoved(t *testing.T) {
	for _, mode := range modes {
		t.Run(mode.String(), func(t *testing.T) {
			o := newOrigin(t, nil)
			e := credEnv(t, o, credstrip.Config{})
			g := e.start(mode)
			g.send("GET /r HTTP/1.1\r\nHost: example.com\r\nauthorization: bearer " + secret + "\r\nX-Kept: kept\r\n\r\n")
			if resp := g.response(); resp.StatusCode != 200 {
				t.Fatalf("got %d, want 200", resp.StatusCode)
			}
			wantUpstreamWithout(t, o, []string{"Authorization"}, "X-Kept")
			e.wantLog("rule="+credstrip.RuleHeaderRemoved+" vm=work", "header=Authorization fields=1",
				"rule="+credstrip.RuleGuestCredential, "header=Authorization scheme=Bearer")
			e.wantNoSecret()
		})
	}
}

// TestC05HeadersRemoved: `Proxy-Authorization` and `Cookie` go on a host
// with no profile, in any case and with another separator, and
// `x-api-key` goes on the model API host. A host with no profile keeps
// a header only a profile names.
func TestC05HeadersRemoved(t *testing.T) {
	cases := []struct {
		name    string
		profile fakeProfile
		fields  string
		gone    []string
		kept    string
		// records is the removal records: one per name of the list,
		// however the guest spelled it.
		records int
	}{
		{
			name:    "no profile",
			fields:  "Proxy-Authorization: Basic " + secret + "\r\ncookie: s=" + secret + "\r\nCOOKIE: t=1\r\nX-Api-Key: kept\r\n",
			gone:    []string{"Proxy-Authorization", "Cookie"},
			kept:    "X-Api-Key",
			records: 2,
		},
		{
			name:    "model API",
			profile: fakeProfile{profile: builtin.ModelAPI},
			fields:  "x-api-key: " + secret + "\r\nX.Api.Key: " + secret + "\r\nX-Other: kept\r\n",
			gone:    []string{"X-Api-Key", "X.Api.Key"},
			kept:    "X-Other",
			records: 1,
		},
		{
			name:    "GitHub",
			profile: fakeProfile{profile: builtin.GitHosting, kind: builtin.GitHub},
			fields:  "Authorization: token " + secret + "\r\nPrivate-Token: kept\r\n",
			gone:    []string{"Authorization"},
			kept:    "Private-Token",
			records: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := newOrigin(t, nil)
			e := credEnv(t, o, credstrip.Config{Profiles: tc.profile})
			g := e.start(stream.ModeInspect)
			g.send("GET /r HTTP/1.1\r\nHost: example.com\r\n" + tc.fields + "\r\n")
			if resp := g.response(); resp.StatusCode != 200 {
				t.Fatalf("got %d, want 200", resp.StatusCode)
			}
			wantUpstreamWithout(t, o, tc.gone, tc.kept)
			if e.count("rule="+credstrip.RuleHeaderRemoved) != tc.records {
				t.Errorf("want one removal record per header name:\n%s", e.logs.String())
			}
			e.wantNoSecret()
		})
	}
}

// TestC05KnownValueNoFinding: a removed value that the known-values
// fake holds is removed and logged, and is no finding.
func TestC05KnownValueNoFinding(t *testing.T) {
	o := newOrigin(t, nil)
	e := credEnv(t, o, credstrip.Config{Known: fakeKnown{"Bearer " + secret: true}})
	g := e.start(stream.ModeInspect)
	g.send("GET /r HTTP/1.1\r\nHost: example.com\r\nAuthorization: Bearer " + secret + "\r\n\r\n")
	if resp := g.response(); resp.StatusCode != 200 {
		t.Fatalf("got %d, want 200", resp.StatusCode)
	}
	if reqs := o.requests(); len(reqs) != 1 || reqs[0].header.Get("Authorization") != "" {
		t.Fatalf("the origin got %+v", reqs)
	}
	e.wantLog("rule=" + credstrip.RuleHeaderRemoved)
	if n := e.count("rule=" + credstrip.RuleGuestCredential); n != 0 {
		t.Errorf("%d findings for a known value:\n%s", n, e.logs.String())
	}
	e.wantNoSecret()
}

// TestC05FindingsRateLimited: past the VM's rate limit, findings aren't
// logged one by one, while every removal still is.
func TestC05FindingsRateLimited(t *testing.T) {
	o := newOrigin(t, nil)
	e := credEnv(t, o, credstrip.Config{FindingWindow: time.Hour})
	g := e.start(stream.ModeInspect)
	const requests = 5
	for range requests {
		g.send("GET /r HTTP/1.1\r\nHost: example.com\r\nAuthorization: Basic " + secret + "\r\n\r\n")
		if resp := g.response(); resp.StatusCode != 200 {
			t.Fatalf("got %d, want 200", resp.StatusCode)
		}
	}
	if n := e.count("rule=" + credstrip.RuleHeaderRemoved); n != requests {
		t.Errorf("%d removal records, want %d", n, requests)
	}
	if n := e.count("rule=" + credstrip.RuleGuestCredential); n != 1 {
		t.Errorf("%d finding records, want 1 within the window:\n%s", n, e.logs.String())
	}
	e.wantNoSecret()
}

// TestC05ParameterProfileRefused: until the parameter scan is in place
// (#895), a request to a host whose profile names credential
// parameters is refused with a 403 and http-step-missing, and nothing
// goes upstream. A git host with no kind gets every kind's parameters.
func TestC05ParameterProfileRefused(t *testing.T) {
	for _, kind := range []builtin.Kind{builtin.GitLab, builtin.Gitea, builtin.NoKind} {
		for _, mode := range modes {
			t.Run(string(kind)+"/"+mode.String(), func(t *testing.T) {
				o := newOrigin(t, nil)
				e := credEnv(t, o, credstrip.Config{Profiles: fakeProfile{profile: builtin.GitHosting, kind: kind}})
				g := e.start(mode)
				g.send("GET /group/project.git/info/refs HTTP/1.1\r\nHost: " + testName + "\r\nPrivate-Token: " + secret + "\r\n\r\n")
				e.wantRefusal(g, mode, http.StatusForbidden, httpreq.RuleStepMissing)
				e.wantLog("parameter scan")
				e.wantNoUpstream(o)
				e.wantNoSecret()
			})
		}
	}
}

// TestC05UnknownProfileRefused: a host whose profile the step has no
// credential places for is refused with a 500 and http-step-missing, in
// both modes, and nothing goes upstream, so no header that profile might
// name leaves wb-proxyd.
func TestC05UnknownProfileRefused(t *testing.T) {
	for _, mode := range modes {
		t.Run(mode.String(), func(t *testing.T) {
			o := newOrigin(t, nil)
			e := credEnv(t, o, credstrip.Config{Profiles: fakeProfile{profile: "container-registries"}})
			g := e.start(mode)
			g.send("GET /v2/ HTTP/1.1\r\nHost: " + testName + "\r\nX-Api-Key: " + secret + "\r\n\r\n")
			e.wantRefusal(g, mode, http.StatusInternalServerError, httpreq.RuleStepMissing)
			e.wantLog("container-registries")
			e.wantNoUpstream(o)
			e.wantNoSecret()
		})
	}
}

// boundOrigin answers with two cookies and the three OAuth headers, as
// header fields and as trailer fields.
func boundOrigin(t *testing.T) *origin {
	t.Helper()
	return newOrigin(t, func(w http.ResponseWriter, _ *http.Request) {
		h := w.Header()
		h.Set("Trailer", "Set-Cookie, X-OAuth-Scopes, X-Accepted-OAuth-Scopes, X-OAuth-Client-Id, X-Trailer-Kept")
		h.Add("Set-Cookie", "session="+secret+"; Path=/; HttpOnly")
		h.Add("Set-Cookie", "other=1")
		h.Set("X-OAuth-Scopes", "repo, "+secret)
		h.Set("X-Accepted-OAuth-Scopes", "repo")
		h.Set("X-OAuth-Client-Id", secret)
		h.Set("X-Kept", "1")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
		h.Set("Set-Cookie", "late="+secret)
		h.Set("X-OAuth-Scopes", secret)
		h.Set("X-Accepted-OAuth-Scopes", secret)
		h.Set("X-OAuth-Client-Id", secret)
		h.Set("X-Trailer-Kept", "1")
	})
}

// boundFields are the fields a response on a host with a binding loses.
var boundFields = []string{"Set-Cookie", "X-Oauth-Scopes", "X-Accepted-Oauth-Scopes", "X-Oauth-Client-Id"}

// TestC05BoundHostResponse: with a binding on the host, a response's
// `Set-Cookie` and OAuth headers, as headers and as trailers, reach the
// guest without them over HTTP/1.1, with a record per name and cookie
// and no value.
func TestC05BoundHostResponse(t *testing.T) {
	o := boundOrigin(t)
	e := credEnv(t, o, credstrip.Config{Bindings: fakeBound{}})
	g := e.start(stream.ModeInspect)
	g.send(get("/user"))
	resp := g.response()
	if resp.StatusCode != 200 || resp.Body != "ok" || resp.Header.Get("X-Kept") != "1" {
		t.Fatalf("got %d %q %v", resp.StatusCode, resp.Body, resp.Header)
	}
	for _, f := range boundFields {
		if v, ok := resp.Header[f]; ok {
			t.Errorf("the guest got the header %s: %q", f, v)
		}
		if v, ok := resp.Trailer[f]; ok {
			t.Errorf("the guest got the trailer %s: %q", f, v)
		}
	}
	e.wantBoundRecords()
	e.wantNoSecret()
}

// wantBoundRecords fails the test unless the log holds one record of
// each OAuth header boundOrigin sends, in the header and in the trailer,
// and one of each cookie, with its name.
func (e *env) wantBoundRecords() {
	e.t.Helper()
	for _, part := range []string{"header", "trailer"} {
		for _, name := range []string{"X-OAuth-Scopes", "X-Accepted-OAuth-Scopes", "X-OAuth-Client-Id"} {
			if e.count("rule="+credstrip.RuleHeaderBound, "header="+name, "part="+part) != 1 {
				e.t.Errorf("no one record of %s in the %s:\n%s", name, part, e.logs.String())
			}
		}
	}
	for _, c := range [][2]string{{"session", "header"}, {"other", "header"}, {"late", "trailer"}} {
		if e.count("rule="+credstrip.RuleSetCookieBound, `cookie="\"`+c[0]+`\""`, "part="+c[1]) != 1 {
			e.t.Errorf("no one record of the cookie %s:\n%s", c[0], e.logs.String())
		}
	}
}

// TestC05UnboundHostSetCookie: without a binding on the host, the
// response's `Set-Cookie` reaches the guest.
func TestC05UnboundHostSetCookie(t *testing.T) {
	o := boundOrigin(t)
	e := credEnv(t, o, credstrip.Config{})
	g := e.start(stream.ModeInspect)
	g.send(get("/user"))
	resp := g.response()
	if got := resp.Header.Values("Set-Cookie"); len(got) != 2 || resp.Header.Get("X-Oauth-Scopes") == "" {
		t.Errorf("the guest got %v, want both cookies and the OAuth headers", resp.Header)
	}
	if n := e.count("bound-host"); n != 0 {
		t.Errorf("%d removal records without a binding:\n%s", n, e.logs.String())
	}
	e.wantNoSecret()
}
