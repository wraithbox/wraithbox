package placeholder

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"io"
	"log/slog"
	"slices"
	"sync"
)

// MaxKept is the most placeholders kept per binding per VM. The oldest
// is dropped past it (S09-05-credentials, "Checked when handed back",
// "Never reused, by chance").
const MaxKept = 8

// RuleInvalid is the rule of a handed-back placeholder that failed a
// check: it is discarded and a fresh one drawn (S09-05-credentials,
// "Checked when handed back"). wb-proxyd logs it on a 5019 event that
// names the VM and the binding (#901).
const RuleInvalid = "placeholder-invalid"

// keyLen is the length of the HMAC key, the output size of SHA-256.
const keyLen = sha256.Size

// Book is wb-proxyd's in-memory placeholders: per VM slot and binding,
// the placeholders oldest first, and the HMAC-SHA-256 of the credential
// the newest was drawn for. The HMAC key is drawn at New and lives as
// long as the Book, so after a restart the first request per VM draws a
// new placeholder. A Book is safe for concurrent use.
type Book struct {
	log    *slog.Logger
	random io.Reader
	key    []byte

	mu   sync.Mutex
	sets map[slotBinding]*entry
}

type slotBinding struct{ vm, binding string }

// entry is one binding's placeholders in one VM.
type entry struct {
	// placeholders are oldest first, at most MaxKept.
	placeholders []string
	// mac is the HMAC of the credential the newest placeholder was drawn
	// for, or nil when it isn't known, such as for a handed-back set.
	mac []byte
}

// New returns an empty Book whose HMAC key and placeholders come from
// random, crypto/rand.Reader when random is nil (S15-03-access-rules,
// rule 8).
func New(log *slog.Logger, random io.Reader) (*Book, error) {
	key, r, err := newKey(random)
	if err != nil {
		return nil, err
	}
	return &Book{log: log, random: r, key: key, sets: map[slotBinding]*entry{}}, nil
}

// mac returns the HMAC-SHA-256 of cred under the Book's key.
func (b *Book) mac(cred []byte) []byte {
	h := hmac.New(sha256.New, b.key)
	h.Write(cred)
	return h.Sum(nil)
}

// Request returns the VM's placeholder of the binding for cred, the
// binding's credential that wb-proxyd fetched, and whether it drew it
// now. The newest placeholder is reused when it was drawn for the same
// credential. A changed credential, a set handed back with no known
// HMAC, and a first request each draw a new one, which becomes the
// newest. The older ones stay in the set for the scan, up to MaxKept
// (S09-05-credentials, "Never reused, by chance").
func (b *Book) Request(ctx context.Context, vm, binding string, cred []byte) (string, bool, error) {
	mac := b.mac(cred)
	b.mu.Lock()
	defer b.mu.Unlock()
	k := slotBinding{vm, binding}
	e := b.sets[k]
	if e != nil && e.mac != nil && hmac.Equal(e.mac, mac) {
		return e.placeholders[len(e.placeholders)-1], false, nil
	}
	p, err := Draw(b.random, cred)
	if err != nil {
		b.log.LogAttrs(ctx, slog.LevelError, "placeholder not drawn",
			slog.String("vm", vm), slog.String("binding", binding), slog.String("error", err.Error()))
		return "", false, err
	}
	reason := "credential-unknown"
	switch {
	case e == nil:
		reason = "first-request"
		e = &entry{}
		b.sets[k] = e
	case e.mac != nil:
		reason = "credential-changed"
	}
	e.placeholders = keepNewest(append(e.placeholders, p))
	e.mac = mac
	b.log.LogAttrs(ctx, slog.LevelInfo, "placeholder drawn",
		slog.String("vm", vm), slog.String("binding", binding), slog.String("reason", reason),
		slog.Int("kept", len(e.placeholders)))
	return p, true, nil
}

// keepNewest drops the oldest placeholders past MaxKept.
func keepNewest(set []string) []string {
	if n := len(set); n > MaxKept {
		return slices.Clone(set[n-MaxKept:])
	}
	return set
}

// Discard is one placeholder of a handed-back set that failed a check.
type Discard struct {
	// Index is its position in the handed-back set, from 0.
	Index int
	// Check is CheckForm or CheckSubstring.
	Check string
}

// HandBack is the result of a handed-back set.
type HandBack struct {
	// Kept is the binding's set now, oldest first.
	Kept []string
	// Discarded are the placeholders that failed a check, each logged
	// with RuleInvalid.
	Discarded []Discard
	// Dropped is how many of the oldest that passed were dropped past
	// MaxKept.
	Dropped int
	// Fresh is the placeholder drawn because one was discarded, which
	// wb-proxyd sends wb-hostd as a record, or "" when none was.
	Fresh string
}

// HandBack takes the set of placeholders wb-hostd kept for the VM's
// binding, oldest first, and checks each against cred, the binding's
// credential (S09-05-credentials, "Checked when handed back"). One that
// fails its form or overlaps cred is discarded and logged with
// RuleInvalid and the check, never the placeholder. Of the rest, the
// oldest past MaxKept are dropped. When one was discarded, a fresh one
// is drawn for cred and becomes the newest. The set replaces the one
// the Book held. Its HMAC is kept when the newest is the one the Book
// drew, and set for cred with a fresh draw.
func (b *Book) HandBack(ctx context.Context, vm, binding string, set []string, cred []byte) (HandBack, error) {
	if len(cred) == 0 {
		return HandBack{}, ErrEmptyCredential
	}
	var res HandBack
	kept := make([]string, 0, len(set))
	for i, p := range set {
		if check := Check(p, cred); check != "" {
			b.log.LogAttrs(ctx, slog.LevelWarn, "handed-back placeholder discarded",
				slog.String("vm", vm), slog.String("binding", binding), slog.Int("index", i),
				slog.String("rule", RuleInvalid), slog.String("check", check))
			res.Discarded = append(res.Discarded, Discard{Index: i, Check: check})
			continue
		}
		kept = append(kept, p)
	}
	res.Dropped = max(0, len(kept)-MaxKept)
	kept = keepNewest(kept)
	var mac []byte
	if len(res.Discarded) > 0 {
		p, err := Draw(b.random, cred)
		if err != nil {
			b.log.LogAttrs(ctx, slog.LevelError, "placeholder not drawn",
				slog.String("vm", vm), slog.String("binding", binding), slog.String("error", err.Error()))
			return HandBack{}, err
		}
		kept = keepNewest(append(kept, p))
		res.Fresh, mac = p, b.mac(cred)
	}
	b.store(slotBinding{vm, binding}, kept, mac)
	res.Kept = slices.Clone(kept)
	b.log.LogAttrs(ctx, slog.LevelInfo, "placeholder set handed back",
		slog.String("vm", vm), slog.String("binding", binding), slog.Int("received", len(set)),
		slog.Int("discarded", len(res.Discarded)), slog.Int("dropped", res.Dropped),
		slog.Int("kept", len(kept)), slog.Bool("fresh", res.Fresh != ""))
	return res, nil
}

// store replaces a binding's set. mac is the HMAC of a fresh draw, or
// nil to keep the old HMAC when the newest placeholder is the one it
// was for, and to forget it otherwise.
func (b *Book) store(k slotBinding, kept []string, mac []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	old := b.sets[k]
	if len(kept) == 0 {
		delete(b.sets, k)
		return
	}
	if mac == nil && old != nil && old.mac != nil && old.placeholders[len(old.placeholders)-1] == kept[len(kept)-1] {
		mac = old.mac
	}
	b.sets[k] = &entry{placeholders: kept, mac: mac}
}

// Set returns the VM's placeholders of the binding, oldest first, for
// the scan of its requests.
func (b *Book) Set(vm, binding string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if e := b.sets[slotBinding{vm, binding}]; e != nil {
		return slices.Clone(e.placeholders)
	}
	return nil
}

// Forget drops every placeholder and HMAC of the VM: wb-proxyd keeps no
// placeholder state of a VM past its suspend, and clears it with a
// fresh hand-off socket (S09-05-credentials, "Made by `wb-proxyd`").
func (b *Book) Forget(vm string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for k := range b.sets {
		if k.vm == vm {
			delete(b.sets, k)
		}
	}
}
