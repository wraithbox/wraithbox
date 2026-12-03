package credstrip

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy/builtin"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
)

// marker starts every value the fuzz target sends, so a log that holds
// it holds a value.
const marker = "zq9MARK"

// FuzzCredentialHeaders sends a request field and a response field of
// any name and value through the step on every profile, and checks that
// no field whose folded name is a credential header's is left, that
// every other field is, that the scheme and the cookie name are what
// Scheme and CookieName promise, and that no record holds a value
// (C05-credentials-and-store, "Fuzzing"; SEC04-no-guest-secrets).
func FuzzCredentialHeaders(f *testing.F) {
	for _, seed := range [][2]string{
		{"Authorization", "Bearer x"},
		{"X.Api.Key", "k"},
		{"pRiVaTe-ToKeN", ""},
		{"Set-Cookie", "a=b; Path=/"},
		{"x-oauth-scopes", "repo"},
		{"Cookie", "valueonly"},
	} {
		f.Add(seed[0], seed[1], byte(0))
	}
	profiles := []oneProfile{
		{},
		{profile: builtin.ModelAPI},
		{profile: builtin.GitHosting, kind: builtin.GitHub},
		{profile: builtin.GitHosting, kind: builtin.GitLab},
		{profile: builtin.GitHosting, kind: builtin.Gitea},
		{profile: builtin.GitHosting},
		{profile: builtin.PackageRegistries},
		{profile: "container-registries"},
	}
	f.Fuzz(func(t *testing.T, name, value string, which byte) {
		p := profiles[int(which)%len(profiles)]
		var log bytes.Buffer
		r := newRemover(t, p, allBound{}, &log)
		req := request(t)
		req.Header[name] = []string{marker + value}
		req.Header["X-Kept-Fuzz"] = []string{"1"}
		ref := r.Apply(req)
		pl, known := placesFor(p.profile, p.kind)
		if p.profile == "" {
			known = true
		}
		if (ref != nil) != (!known || len(pl.params) > 0) {
			t.Fatalf("profile %+v: refusal %v", p, ref)
		}
		removed := append(append([]string(nil), alwaysRemoved...), pl.headers...)
		checkLeft(t, req.Header, name, removed)

		h := http.Header{name: {"n=" + marker + value}, "X-Kept-Fuzz": {"1"}}
		r.Response(req, h)
		checkLeft(t, h, name, append([]string{"Set-Cookie"}, boundResponseHeaders...))

		if strings.Contains(log.String(), marker) {
			t.Fatalf("a record holds a value:\n%s", log.String())
		}
		checkParts(t, value)
	})
}

// checkLeft fails unless h lost name when it folds to one of removed,
// and kept it and X-Kept-Fuzz otherwise.
func checkLeft(t *testing.T, h http.Header, name string, removed []string) {
	t.Helper()
	gone := false
	for _, rm := range removed {
		gone = gone || httpreq.FoldFieldName(rm) == httpreq.FoldFieldName(name)
	}
	if _, ok := h[name]; ok == gone {
		t.Fatalf("%q: removed %v, left %v", name, gone, h)
	}
	if h.Get("X-Kept-Fuzz") != "1" && httpreq.FoldFieldName(name) != "x-kept-fuzz" {
		t.Fatalf("X-Kept-Fuzz went: %v", h)
	}
}

// checkParts checks what Scheme and CookieName return for v: a listed
// scheme or a fixed word, and a name that is a part of v before any `=`
// or `;`.
func checkParts(t *testing.T, v string) {
	t.Helper()
	s := Scheme(v)
	if s != "none" && s != "unlisted" && !strings.Contains(strings.Join(schemes, " "), s) {
		t.Fatalf("Scheme(%q) = %q", v, s)
	}
	n := CookieName(v)
	if strings.ContainsAny(n, "=;") || !strings.Contains(v, n) {
		t.Fatalf("CookieName(%q) = %q", v, n)
	}
	if n != "" && !strings.Contains(v, n+"=") && !strings.Contains(v, n+" ") && !strings.Contains(v, n+"\t") {
		t.Fatalf("CookieName(%q) = %q is not before an =", v, n)
	}
}
