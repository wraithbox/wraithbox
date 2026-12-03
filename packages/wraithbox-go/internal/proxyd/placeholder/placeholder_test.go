package placeholder

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/secretstore"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/secretstore/storetest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/storeitem"
)

const (
	team    = "ABCDE12345"
	binding = "claude-oauth-token"
	// token has the model credential prefix and the length of a
	// long-lived token. It isn't one.
	token = "sk-ant-oat01-" + "Xy7Kq2Lm9Np4Rs6Tv8Wz1Ab3Cd5Ef7Gh9Ij2Kl4Mn6Op8Qr0St2Uv4Wx6Yz8Ab0Cd2Ef4Gh6Ij8Kl0Mn2Op4Qr6St8Uv0Wx2Yz4-AbCdEfAA"
)

// env is a Book over a store fake that holds the binding's credential,
// with its log in a buffer.
type env struct {
	t     *testing.T
	store secretstore.Store
	logs  *bytes.Buffer
	log   *slog.Logger
	book  *Book
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, logs: &bytes.Buffer{}}
	e.log = slog.New(slog.NewTextHandler(e.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	store, err := secretstore.New(storeitem.ProgramProxyd, storetest.New(storeitem.ProgramProxyd, team, storeitem.Group(team, storeitem.RoleBinding)), e.log)
	if err != nil {
		t.Fatalf("secretstore.New: %v", err)
	}
	e.store = store
	e.restart()
	return e
}

// restart replaces the Book with a new one, as a new wb-proxyd process
// with a new HMAC key.
func (e *env) restart() {
	e.t.Helper()
	b, err := New(e.log, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	e.book = b
}

// set stores cred as the binding's credential, as `wb cred set` does.
func (e *env) set(cred string) {
	e.t.Helper()
	if err := e.store.Write(e.t.Context(), e.item(), storeitem.RoleBinding, []byte(cred)); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) item() storeitem.Name {
	e.t.Helper()
	n, err := storeitem.Parse(storeitem.Prefix + "binding/" + binding)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

// request fetches the binding and asks the Book for the VM's
// placeholder, as wb-proxyd's control loop does.
func (e *env) request(vm string) (string, bool) {
	e.t.Helper()
	cred, err := e.store.Fetch(e.t.Context(), e.item(), storeitem.RoleBinding)
	if err != nil {
		e.t.Fatal(err)
	}
	p, drawn, err := e.book.Request(e.t.Context(), vm, binding, cred)
	if err != nil {
		e.t.Fatal(err)
	}
	if !egressmsg.ValidPlaceholder(p) {
		e.t.Fatalf("placeholder of %d bytes isn't of the form", len(p))
	}
	return p, drawn
}

// requireNoSecret sees neither the credential nor a placeholder in the
// logs.
func (e *env) requireNoSecret(secrets ...string) {
	e.t.Helper()
	for _, s := range secrets {
		if s != "" && strings.Contains(e.logs.String(), s) {
			e.t.Fatalf("the log holds a secret or a placeholder:\n%s", e.logs.String())
		}
	}
}

// requireLogged sees each of subs in the logs.
func (e *env) requireLogged(subs ...string) {
	e.t.Helper()
	for _, s := range subs {
		if !strings.Contains(e.logs.String(), s) {
			e.t.Errorf("the log doesn't hold %s:\n%s", s, e.logs.String())
		}
	}
}

// TestTwoVMs: two VMs with the same stored credential get two different
// placeholders, each with the credential's length and prefix
// (C06-model-api, "Placeholders").
func TestTwoVMs(t *testing.T) {
	e := newEnv(t)
	e.set(token)
	work, _ := e.request("work")
	isolated, _ := e.request("isolated")
	if work == isolated {
		t.Fatal("two VMs got the same placeholder")
	}
	for _, p := range []string{work, isolated} {
		if len(p) != len(token) || !strings.HasPrefix(p, "sk-ant-oat01-") || p == token {
			t.Errorf("placeholder %q for a credential of %d characters", p, len(token))
		}
		if strings.ContainsFunc(p[len("sk-ant-oat01-"):], func(r rune) bool { return !egressmsg.IsAlnum(byte(r)) || r > 0x7f }) {
			t.Errorf("random part of %q isn't letters and digits", p)
		}
	}
	e.requireNoSecret(token, work, isolated)
}

// TestRandomThroughout: a credential without the fixed prefix gets a
// placeholder of letters and digits only, of its length.
func TestRandomThroughout(t *testing.T) {
	for _, cred := range []string{
		"sk-proj-" + strings.Repeat("abcdefgh", 6),
		"sk-ant-toolongtag-" + strings.Repeat("x", 40),
		"ghp_" + strings.Repeat("Z", 40),
	} {
		e := newEnv(t)
		e.set(cred)
		p, _ := e.request("work")
		if len(p) != len(cred) || egressmsg.PrefixLen(p) != 0 || strings.Contains(p, "-") {
			t.Errorf("credential %q got placeholder %q", cred, p)
		}
	}
}

// TestShortCredential: a credential shorter than 32 characters gets a
// placeholder with at least 32 random characters, also behind the
// prefix.
func TestShortCredential(t *testing.T) {
	for cred, want := range map[string]int{"abc": 32, "sk-ant-a-b": len("sk-ant-a-") + 32} {
		e := newEnv(t)
		e.set(cred)
		p, _ := e.request("work")
		if len(p) != want {
			t.Errorf("credential %q got a placeholder of %d characters, want %d", cred, len(p), want)
		}
	}
}

// TestLongCredential: a credential over 256 characters gets a
// placeholder of 256, with its prefix.
func TestLongCredential(t *testing.T) {
	e := newEnv(t)
	e.set("sk-ant-api03-" + strings.Repeat("k", 400))
	p, _ := e.request("work")
	if len(p) != egressmsg.MaxPlaceholder || !strings.HasPrefix(p, "sk-ant-api03-") {
		t.Fatalf("placeholder of %d characters: %q", len(p), p)
	}
}

// TestChangedCredential: the same credential keeps the VM's placeholder,
// a changed one draws a new one and keeps the old one in the set, and a
// restart, whose HMAC key is new, draws a new one at the first request
// (C06-model-api, "Placeholders").
func TestChangedCredential(t *testing.T) {
	e := newEnv(t)
	e.set(token)
	first, drawn := e.request("work")
	if !drawn {
		t.Fatal("the first request didn't draw")
	}
	if again, drawn := e.request("work"); drawn || again != first {
		t.Fatal("the same credential drew a new placeholder")
	}
	e.set(token[:len(token)-1] + "B")
	second, drawn := e.request("work")
	if !drawn || second == first {
		t.Fatal("a changed credential kept the placeholder")
	}
	if set := e.book.Set("work", binding); len(set) != 2 || set[0] != first || set[1] != second {
		t.Fatalf("set %q, want the old and the new placeholder", set)
	}
	e.requireLogged("reason=credential-changed")

	e.restart()
	if _, err := e.book.HandBack(t.Context(), "work", binding, []string{first, second}, []byte(token[:len(token)-1]+"B")); err != nil {
		t.Fatal(err)
	}
	third, drawn := e.request("work")
	if !drawn || third == second {
		t.Fatal("the first request after a restart didn't draw")
	}
	if set := e.book.Set("work", binding); len(set) != 3 {
		t.Fatalf("set of %d after the restart, want 3", len(set))
	}
	e.requireNoSecret(token, first, second, third)
}

// TestNineChangesLeaveEight: nine credentials in turn leave the newest
// eight placeholders (C06-model-api, "Placeholders").
func TestNineChangesLeaveEight(t *testing.T) {
	e := newEnv(t)
	var all []string
	for i := range 9 {
		e.set(token + strings.Repeat("Q", i))
		p, _ := e.request("work")
		all = append(all, p)
	}
	set := e.book.Set("work", binding)
	if len(set) != MaxKept {
		t.Fatalf("%d placeholders kept, want %d", len(set), MaxKept)
	}
	for i, p := range set {
		if p != all[i+1] {
			t.Fatalf("kept %d is %q, want %q: the oldest isn't the one dropped", i, p, all[i+1])
		}
	}
}

// TestHandBackDiscards: a handed-back set holding a placeholder that is
// too short, one with a character outside letters, digits and -, and
// one that is a substring of the credential has each discarded and
// logged with placeholder-invalid and its check, and a fresh one drawn
// as the newest (C06-model-api, "Placeholders").
func TestHandBackDiscards(t *testing.T) {
	e := newEnv(t)
	good, err := Draw(rand.Reader, []byte(token))
	if err != nil {
		t.Fatal(err)
	}
	short := "sk-ant-oat01-" + strings.Repeat("a", 31)
	outside := strings.Repeat("b", 40) + "_"
	substring := token[13 : 13+40]
	res, err := e.book.HandBack(t.Context(), "work", binding, []string{short, good, outside, substring}, []byte(token))
	if err != nil {
		t.Fatal(err)
	}
	if want := []Discard{{0, CheckForm}, {2, CheckForm}, {3, CheckSubstring}}; !slices.Equal(res.Discarded, want) {
		t.Fatalf("discarded %+v, want %+v", res.Discarded, want)
	}
	if res.Fresh == "" || Check(res.Fresh, []byte(token)) != "" {
		t.Fatalf("fresh placeholder %q", res.Fresh)
	}
	if len(res.Kept) != 2 || res.Kept[0] != good || res.Kept[1] != res.Fresh {
		t.Fatalf("kept %q, want the good one and the fresh one", res.Kept)
	}
	if n := strings.Count(e.logs.String(), "rule="+RuleInvalid); n != 3 {
		t.Errorf("%d log records with %s, want 3:\n%s", n, RuleInvalid, e.logs.String())
	}
	e.requireLogged("check=form", "check=substring", "vm=work", "binding="+binding)
	e.requireNoSecret(token, short, outside, substring, good, res.Fresh)
	// The fresh draw was for this credential, so a request reuses it.
	if p, drawn, err := e.book.Request(t.Context(), "work", binding, []byte(token)); err != nil || drawn || p != res.Fresh {
		t.Fatalf("request after the hand-back: %q, drawn %v, %v", p, drawn, err)
	}
}

// TestHandBackHoldsCredential: a placeholder that holds the credential
// is discarded with the substring check.
func TestHandBackHoldsCredential(t *testing.T) {
	e := newEnv(t)
	cred := "abcdefgh"
	holds := strings.Repeat("Z", 30) + cred
	res, err := e.book.HandBack(t.Context(), "isolated", binding, []string{holds}, []byte(cred))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Discarded) != 1 || res.Discarded[0].Check != CheckSubstring || res.Fresh == "" {
		t.Fatalf("hand-back %+v", res)
	}
}

// TestHandBackKeepsValid: a valid set is kept as it is, with no fresh
// draw, and past eight its oldest are dropped. A request after a
// hand-back with no known HMAC draws, and a Book that drew the newest
// keeps its HMAC.
func TestHandBackKeepsValid(t *testing.T) {
	e := newEnv(t)
	var set []string
	for range 10 {
		p, err := Draw(rand.Reader, []byte(token))
		if err != nil {
			t.Fatal(err)
		}
		set = append(set, p)
	}
	res, err := e.book.HandBack(t.Context(), "work", binding, set, []byte(token))
	if err != nil {
		t.Fatal(err)
	}
	if res.Fresh != "" || len(res.Discarded) != 0 || res.Dropped != 2 || len(res.Kept) != MaxKept || res.Kept[0] != set[2] {
		t.Fatalf("hand-back %+v", res)
	}
	p, drawn, err := e.book.Request(t.Context(), "work", binding, []byte(token))
	if err != nil || !drawn {
		t.Fatalf("a request with no known HMAC didn't draw: %v", err)
	}
	if _, err := e.book.HandBack(t.Context(), "work", binding, e.book.Set("work", binding), []byte(token)); err != nil {
		t.Fatal(err)
	}
	if again, drawn, _ := e.book.Request(t.Context(), "work", binding, []byte(token)); drawn || again != p {
		t.Fatal("a hand-back of the Book's own newest lost its HMAC")
	}
}

// draws returns n placeholders drawn for cred.
func draws(t *testing.T, n int, cred string) []string {
	t.Helper()
	out := make([]string, 0, n)
	for range n {
		p, err := Draw(rand.Reader, []byte(cred))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

// TestHandBackDropsAfterDraw: nine handed back with one invalid leave
// the eight newest, the fresh one included, and Dropped counts the one
// the fresh draw pushed out.
func TestHandBackDropsAfterDraw(t *testing.T) {
	e := newEnv(t)
	set := append(draws(t, 8, token), "short")
	res, err := e.book.HandBack(t.Context(), "work", binding, set, []byte(token))
	if err != nil {
		t.Fatal(err)
	}
	if res.Fresh == "" || res.Dropped != 1 || len(res.Kept) != MaxKept {
		t.Fatalf("hand-back %+v", res)
	}
	if want := append(slices.Clone(set[1:8]), res.Fresh); !slices.Equal(res.Kept, want) {
		t.Fatalf("kept %q, want %q", res.Kept, want)
	}
}

// TestHandBackDuplicates: a value handed back more than once is kept
// once, at its last place, before the cap of 8.
func TestHandBackDuplicates(t *testing.T) {
	e := newEnv(t)
	d := draws(t, 8, token)
	set := []string{d[0], d[1], d[0], d[2], d[3], d[4], d[5], d[6], d[7], d[1]}
	res, err := e.book.HandBack(t.Context(), "work", binding, set, []byte(token))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{d[0], d[2], d[3], d[4], d[5], d[6], d[7], d[1]}
	if res.Duplicates != 2 || res.Dropped != 0 || !slices.Equal(res.Kept, want) {
		t.Fatalf("hand-back %+v, want kept %q", res, want)
	}
	e.requireLogged("duplicates=2")
}

// TestHandBackDrawFails: when the fresh draw fails, the placeholders
// that passed are stored and the error is returned with no fresh one,
// and the failure is logged.
func TestHandBackDrawFails(t *testing.T) {
	e := newEnv(t)
	key := bytes.NewReader(make([]byte, keyLen))
	b, err := New(e.log, io.MultiReader(key, iotest.ErrReader(io.ErrUnexpectedEOF)))
	if err != nil {
		t.Fatal(err)
	}
	good := draws(t, 2, token)
	res, err := b.HandBack(t.Context(), "work", binding, []string{good[0], "short", good[1]}, []byte(token))
	if err == nil || res.Fresh != "" {
		t.Fatalf("hand-back %+v, %v: want the draw's error", res, err)
	}
	if set := b.Set("work", binding); !slices.Equal(set, good) {
		t.Fatalf("set %q after a failed draw, want the two that passed", set)
	}
	e.requireLogged("placeholder not drawn", "rule="+RuleInvalid)
	e.requireNoSecret(token, good[0], good[1])
}

// TestDrawAgain: a draw that equals the credential, which holds it, is
// drawn again.
func TestDrawAgain(t *testing.T) {
	cred := strings.Repeat("A", 40)
	// Byte 0 is 'A'. The first 40 characters are the credential, and
	// the rest of the source is other letters.
	src := append(bytes.Repeat([]byte{0}, 40+40/4+1), bytes.Repeat([]byte{1}, 64)...)
	p, err := Draw(bytes.NewReader(src), []byte(cred))
	if err != nil {
		t.Fatal(err)
	}
	if p != strings.Repeat("B", 40) {
		t.Fatalf("placeholder %q, want the second draw", p)
	}
}

// TestDrawGivesUp: a source that only ever gives the credential fails
// the draw, and an empty credential, a failing source and a failing
// key are refused.
func TestDrawGivesUp(t *testing.T) {
	cred := []byte(strings.Repeat("A", 32))
	if _, err := Draw(zeros{}, cred); !errors.Is(err, ErrNoDraw) {
		t.Errorf("draw from a source of the credential: %v", err)
	}
	if _, err := Draw(rand.Reader, nil); !errors.Is(err, ErrEmptyCredential) {
		t.Errorf("draw for an empty credential: %v", err)
	}
	if _, err := Draw(iotest.ErrReader(io.ErrUnexpectedEOF), cred); err == nil {
		t.Error("draw from a failing source")
	}
	if _, err := New(slog.New(slog.DiscardHandler), iotest.ErrReader(io.ErrUnexpectedEOF)); err == nil {
		t.Error("a Book with a failing key source")
	}
	b, err := New(slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.HandBack(t.Context(), "work", binding, []string{"x"}, nil); !errors.Is(err, ErrEmptyCredential) {
		t.Errorf("hand-back with an empty credential: %v", err)
	}
	if _, _, err := b.Request(t.Context(), "work", binding, nil); !errors.Is(err, ErrEmptyCredential) {
		t.Errorf("request with an empty credential: %v", err)
	}
}

// zeros is a random source of zero bytes, which draw only 'A'.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestCheck(t *testing.T) {
	cred := []byte(token)
	for _, tc := range []struct {
		p    string
		want string
	}{
		{"sk-ant-oat01-" + strings.Repeat("a", 32), ""},
		{strings.Repeat("a", 32), ""},
		{strings.Repeat("a", 31), CheckForm},
		{strings.Repeat("a", 257), CheckForm},
		{strings.Repeat("a", 40) + " ", CheckForm},
		{"sk-ant-oat01-" + strings.Repeat("a", 31), CheckForm},
		{"sk-ant-oat01-" + token[13:60], CheckSubstring},
		{token, CheckForm},
		{token[13:60], CheckSubstring},
	} {
		if got := Check(tc.p, cred); got != tc.want {
			t.Errorf("Check(%q) = %q, want %q", tc.p, got, tc.want)
		}
	}
}
