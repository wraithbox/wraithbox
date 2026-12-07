package modelcred

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"

	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/secretstore"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/secretstore/storetest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/placeholder"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/storeitem"
)

const (
	team     = "ABCDE12345"
	oauth    = "claude-oauth-token"
	apiKeyBn = "anthropic-api-key"
	// token and apiKey have the model credential's prefixes and lengths.
	// Neither is one.
	token  = "sk-ant-oat01-" + "Xy7Kq2Lm9Np4Rs6Tv8Wz1Ab3Cd5Ef7Gh9Ij2Kl4Mn6Op8Qr0St2Uv4Wx6Yz8Ab0Cd2Ef4Gh6Ij8Kl0Mn2Op4Qr6St8Uv0Wx2Yz4-AbCdEfAA"
	apiKey = "sk-ant-api03-" + "Qw3Er5Ty7Ui9Op1As3Df5Gh7Jk9Lz2Xc4Vb6Nm8Qw0Er2Ty4Ui6Op8As0Df2Gh4Jk6Lz8Xc0Vb2Nm4-QwErTyAA"
	// statusReadFailed is a Keychain status that is neither not found
	// nor locked: errSecNotAvailable.
	statusReadFailed secretstore.Status = -25291
)

// hmacKey is the Book's HMAC key in these tests, so the no-secret
// checks can search for the HMAC of each credential.
var hmacKey = bytes.Repeat([]byte{0x5a}, sha256.Size)

// testBindings are the model credential's bindings, as wb-proxyd's main
// builds them from internal/agent/claude.
var testBindings = []Binding{
	{Name: oauth, Kind: egressv1.CredentialKind_CREDENTIAL_KIND_OAUTH_TOKEN},
	{Name: apiKeyBn, Kind: egressv1.CredentialKind_CREDENTIAL_KIND_API_KEY},
}

// syncBuffer is a log buffer that the VMs' workers write concurrently.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// fakeAudit keeps the events.
type fakeAudit struct {
	mu     sync.Mutex
	events []Event
}

func (a *fakeAudit) PlaceholderInvalid(_ context.Context, e Event) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, e)
}

func (a *fakeAudit) all() []Event {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Event(nil), a.events...)
}

// env is a Handler over the store fake, with its logs and its events.
type env struct {
	t     *testing.T
	fake  *storetest.Fake
	store secretstore.Store
	book  *placeholder.Book
	audit *fakeAudit
	logs  *syncBuffer
	log   *slog.Logger
	h     *Handler
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvWith(t, io.MultiReader(bytes.NewReader(hmacKey), rand.Reader))
}

// newEnvWith is newEnv with the Book's random source.
func newEnvWith(t *testing.T, random io.Reader) *env {
	t.Helper()
	return newEnvFake(t, random, storetest.New(storeitem.ProgramProxyd, team, storeitem.Group(team, storeitem.RoleBinding)))
}

// newRefusingEnv is newEnv over a store fake whose entitlements don't
// hold the binding group, so the store's own check refuses each fetch
// with store-group-mismatch.
func newRefusingEnv(t *testing.T) *env {
	t.Helper()
	return newEnvFake(t, io.MultiReader(bytes.NewReader(hmacKey), rand.Reader), storetest.New(storeitem.ProgramProxyd, team))
}

// stored returns a setup that makes an env and stores each binding
// name, value pair of kv in it.
func stored(kv ...string) func(t *testing.T) *env {
	return func(t *testing.T) *env {
		t.Helper()
		e := newEnv(t)
		for i := 0; i+1 < len(kv); i += 2 {
			e.set(kv[i], kv[i+1])
		}
		return e
	}
}

// newEnvFake is newEnv over fake, with the Book's random source.
func newEnvFake(t *testing.T, random io.Reader, fake *storetest.Fake) *env {
	t.Helper()
	e := &env{t: t, audit: &fakeAudit{}, logs: &syncBuffer{}}
	e.log = slog.New(slog.NewTextHandler(e.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	e.fake = fake
	store, err := secretstore.New(storeitem.ProgramProxyd, e.fake, e.log)
	if err != nil {
		t.Fatal(err)
	}
	e.store = store
	e.book, err = placeholder.New(e.log, random)
	if err != nil {
		t.Fatal(err)
	}
	e.h, err = New(Config{Store: e.store, Book: e.book, Bindings: testBindings, Audit: e.audit, Log: e.log})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// item returns the store item of a binding.
func item(t *testing.T, name string) storeitem.Name {
	t.Helper()
	n, err := storeitem.Parse(storeitem.Prefix + "binding/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// set stores value as the binding's credential in the backend, as
// `wb cred set` does through wb-credset.
func (e *env) set(name, value string) {
	e.t.Helper()
	if st := e.fake.Write(e.t.Context(), storeitem.Group(team, storeitem.RoleBinding), item(e.t, name).String(), []byte(value)); st != secretstore.StatusOK {
		e.t.Fatalf("write: %v", st)
	}
}

// remove deletes the binding's item in the backend, as `wb cred rm`
// does through wb-credset.
func (e *env) remove(name string) {
	e.t.Helper()
	if st := e.fake.Delete(e.t.Context(), storeitem.Group(team, storeitem.RoleBinding), item(e.t, name).String()); st != secretstore.StatusOK {
		e.t.Fatalf("delete: %v", st)
	}
}

// fetchStatus makes every later fetch of the binding return status.
func (e *env) fetchStatus(name string, status secretstore.Status) {
	e.t.Helper()
	e.fake.SetStatus(storeitem.AccessFetch, item(e.t, name).String(), status)
}

// secretForms returns each credential and the HMAC the Book keeps of
// it, raw, in hex and in base64, the forms a leak would take.
func secretForms(creds ...string) []string {
	var out []string
	for _, c := range creds {
		h := hmac.New(sha256.New, hmacKey)
		h.Write([]byte(c))
		sum := h.Sum(nil)
		out = append(out, c, string(sum), hex.EncodeToString(sum), strings.ToUpper(hex.EncodeToString(sum)),
			base64.StdEncoding.EncodeToString(sum), base64.RawURLEncoding.EncodeToString(sum))
	}
	return out
}

// requireNoSecret searches each of the haystacks for every form of the
// credentials.
func requireNoSecret(t *testing.T, haystacks map[string]string, creds ...string) {
	t.Helper()
	for _, s := range secretForms(creds...) {
		for where, h := range haystacks {
			if strings.Contains(h, s) {
				t.Fatalf("%s holds a credential or its HMAC", where)
			}
		}
	}
}

// afterFetched checks that the answer starts with a StoreFetched of
// vm, and returns its fetches and the replies after it.
func afterFetched(t *testing.T, a handoff.PlaceholderAnswer, vm string) ([]*egressv1.StoreFetch, []*egressv1.ProxydToHostd) {
	t.Helper()
	if len(a.Replies) == 0 {
		t.Fatalf("answer %+v has no StoreFetched", a)
	}
	f := a.Replies[0].GetStoreFetched()
	if f == nil || f.GetVm() != vm {
		t.Fatalf("answer %+v doesn't start with a StoreFetched of %s", a, vm)
	}
	return f.GetFetches(), a.Replies[1:]
}

// eventsText is the events as text, for the no-secret search.
func eventsText(events []Event) string {
	var b strings.Builder
	for _, e := range events {
		fmt.Fprintf(&b, "%+v\n", e)
	}
	return b.String()
}
