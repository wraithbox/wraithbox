package placeholder

import (
	"slices"
	"strings"
	"testing"
)

// apiKey is another binding's credential of the same VM. It isn't one.
const apiKey = "sk-ant-api03-" + "Qw3Er5Ty7Ui9Op1As3Df5Gh7Jk9Lz2Xc4Vb6Nm8Qw0Er2Ty4Ui6Op8As0Df2Gh4Jk6Lz8Xc0Vb2Nm4-QwErTyAA"

// TestHandBackOtherCredential: a placeholder that is a substring of
// another binding credential of the VM is discarded too
// (S09-05-credentials, "Checked when handed back": "any of the VM's
// binding credentials"), and the fresh one is drawn for the binding's
// own credential.
func TestHandBackOtherCredential(t *testing.T) {
	e := newEnv(t)
	good := draws(t, 1, token)[0]
	other := apiKey[13 : 13+40]
	res, err := e.book.HandBack(t.Context(), "work", binding, []string{other, good}, []byte(token), []byte(apiKey))
	if err != nil {
		t.Fatal(err)
	}
	if want := []Discard{{0, CheckSubstring}}; !slices.Equal(res.Discarded, want) {
		t.Fatalf("discarded %+v, want %+v", res.Discarded, want)
	}
	if res.Fresh == "" || !slices.Equal(res.Kept, []string{good, res.Fresh}) {
		t.Fatalf("hand-back %+v", res)
	}
	e.requireLogged("other_credentials=1")
	e.requireNoSecret(token, apiKey, other, good, res.Fresh)
}

// TestHandBackKeepsOwnDraws: a set that lacks the Book's newer draws, as
// when a hand-back crosses a request's record, keeps them after the
// set. The Book's draws older than the newest one the set holds stay
// out, and the HMAC of the newest stays, so a request reuses it.
func TestHandBackKeepsOwnDraws(t *testing.T) {
	e := newEnv(t)
	e.set(token)
	first, _ := e.request("work")
	e.set(token + "B")
	second, _ := e.request("work")
	e.set(token + "C")
	third, _ := e.request("work")

	// wb-hostd had recorded the second, but the third crossed the set.
	res, err := e.book.HandBack(t.Context(), "work", binding, []string{second}, []byte(token+"C"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Own != 1 || !slices.Equal(res.Kept, []string{second, third}) {
		t.Fatalf("hand-back %+v, want the set and the crossed draw %q, without %q", res, third, first)
	}
	if p, drawn, _ := e.book.Request(t.Context(), "work", binding, []byte(token+"C")); drawn || p != third {
		t.Fatal("the crossed draw lost its HMAC")
	}

	// A set that holds none of the Book's keeps all of them after it.
	set := draws(t, 1, token)
	res, err = e.book.HandBack(t.Context(), "work", binding, set, []byte(token+"C"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Own != 2 || !slices.Equal(res.Kept, []string{set[0], second, third}) {
		t.Fatalf("hand-back %+v", res)
	}
	e.requireLogged("own=1", "own=2")
}

// TestHandBackWithoutCredential: with the store unreadable, a hand-back
// checks the form only and draws nothing. Recheck then runs the
// substring check once the binding is fetched, and draws a fresh one.
func TestHandBackWithoutCredential(t *testing.T) {
	e := newEnv(t)
	good := draws(t, 1, token)[0]
	substring := token[13 : 13+40]
	res, err := e.book.HandBack(t.Context(), "work", binding, []string{substring, "short", good}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []Discard{{1, CheckForm}}; !slices.Equal(res.Discarded, want) || res.Fresh != "" {
		t.Fatalf("hand-back %+v, want the form check alone and no draw", res)
	}
	e.requireLogged("credential=false")

	res, err = e.book.Recheck(t.Context(), "work", binding, []byte(token))
	if err != nil {
		t.Fatal(err)
	}
	if want := []Discard{{0, CheckSubstring}}; !slices.Equal(res.Discarded, want) {
		t.Fatalf("recheck discarded %+v, want %+v", res.Discarded, want)
	}
	if res.Fresh == "" || !slices.Equal(res.Kept, []string{good, res.Fresh}) {
		t.Fatalf("recheck %+v", res)
	}
	e.requireLogged("placeholder set checked again")
	e.requireNoSecret(token, substring, good, res.Fresh)
}

// TestRecheckFailedNewest: a Recheck that discards the newest
// placeholder doesn't keep it as one of the Book's own draws.
func TestRecheckFailedNewest(t *testing.T) {
	e := newEnv(t)
	substring := token[13 : 13+40]
	if _, err := e.book.HandBack(t.Context(), "work", binding, []string{substring}, nil); err != nil {
		t.Fatal(err)
	}
	res, err := e.book.Recheck(t.Context(), "work", binding, []byte(token))
	if err != nil {
		t.Fatal(err)
	}
	if res.Own != 0 || slices.Contains(res.Kept, substring) || !slices.Equal(res.Kept, []string{res.Fresh}) {
		t.Fatalf("recheck %+v", res)
	}
}

// TestForget: Forget drops every binding of the VM, and leaves other
// VMs alone.
func TestForget(t *testing.T) {
	e := newEnv(t)
	e.set(token)
	e.request("work")
	kept, _ := e.request("isolated")
	if _, err := e.book.HandBack(t.Context(), "work", "anthropic-api-key", draws(t, 1, apiKey), []byte(apiKey)); err != nil {
		t.Fatal(err)
	}
	e.book.Forget(t.Context(), "work")
	if s := e.book.Set("work", binding); s != nil {
		t.Errorf("set %q after Forget", s)
	}
	if s := e.book.Set("work", "anthropic-api-key"); s != nil {
		t.Errorf("set %q after Forget", s)
	}
	if s := e.book.Set("isolated", binding); !slices.Equal(s, []string{kept}) {
		t.Errorf("another VM's set %q after Forget", s)
	}
	if !strings.Contains(e.logs.String(), "bindings=2") {
		t.Errorf("Forget's log:\n%s", e.logs.String())
	}
	if _, drawn, _ := e.book.Request(t.Context(), "work", binding, []byte(token)); !drawn {
		t.Error("a request after Forget reused a placeholder")
	}
}
