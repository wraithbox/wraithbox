package placeholder

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"io"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
)

// MaxKept is the most placeholders kept per binding per VM. The oldest
// is dropped past it (S09-05-credentials, "Checked when handed back",
// "Never reused, by chance").
const MaxKept = 8

// RuleInvalid is the rule of a handed-back placeholder that failed a
// check: it is discarded and a fresh one drawn (S09-05-credentials,
// "Checked when handed back"). internal/proxyd/modelcred reports it on
// a 5019 event that names the VM and the binding, one per set.
const RuleInvalid = "placeholder-invalid"

// RuleForgetAtStop is the rule of Forget: the VM's stop end drops its
// placeholders and HMACs (S09-05-credentials, "Made by `wb-proxyd`").
const RuleForgetAtStop = "placeholder-forget-at-stop"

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
	// drawn holds the placeholders of the set the Book drew itself, as
	// opposed to ones wb-hostd handed back.
	drawn map[string]bool
	// unchecked says the set was handed back while the store couldn't be
	// read, so its substring check hasn't run yet. CheckAll clears it.
	unchecked bool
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
		e = &entry{drawn: map[string]bool{}}
		b.sets[k] = e
	case e.mac != nil:
		reason = "credential-changed"
	}
	e.placeholders = keepNewest(append(e.placeholders, p))
	e.mac = mac
	e.drawn[p] = true
	maps.DeleteFunc(e.drawn, func(q string, _ bool) bool { return !slices.Contains(e.placeholders, q) })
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
	// Index is its position in the handed-back set, from 0. The Book's
	// own placeholders that HandBack keeps after the set come after it.
	Index int
	// Check is CheckForm or CheckSubstring.
	Check string
}

// HandBack is the result of a handed-back set.
type HandBack struct {
	// Kept is the binding's set now, oldest first.
	Kept []string
	// Discarded are the placeholders that failed a check, counted on one
	// log record with RuleInvalid.
	Discarded []Discard
	// Duplicates is how many entries that passed repeated a later one,
	// and were kept once, at the later place.
	Duplicates int
	// Own is how many of the Book's own placeholders the set lacked and
	// that were kept after it: draws wb-hostd hadn't recorded when it
	// sent the set.
	Own int
	// Dropped is how many of the oldest were dropped past MaxKept, after
	// the fresh draw.
	Dropped int
	// Fresh is the placeholder drawn because one was discarded, which
	// wb-proxyd sends wb-hostd as a record, or "" when none was.
	Fresh string
}

// Counts returns how many placeholders failed each check.
func (h HandBack) Counts() (form, substring int) {
	for _, d := range h.Discarded {
		if d.Check == CheckForm {
			form++
		} else {
			substring++
		}
	}
	return form, substring
}

// HandBack takes the set of placeholders wb-hostd kept for the VM's
// binding, oldest first, and replaces the VM's set of the binding with
// the ones that pass the checks (S09-05-credentials, "Checked when
// handed back"). cred is the binding's credential, and others are the
// VM's other binding credentials that wb-proxyd fetched. A placeholder
// that fails its form, or overlaps cred or one of others, is discarded.
// The discards are logged on one record with RuleInvalid and the count
// of each check, never a placeholder. A value that passes more than once
// is kept once, at its last place.
//
// The Book's own placeholders of the binding that come after the newest
// one the set holds, all of them when it holds none, are kept after the
// set. They are draws wb-hostd hadn't recorded when it sent the set, as
// when a hand-back crosses a request's record. They are checked as the
// set is.
//
// When one was discarded and cred isn't empty, a fresh one is drawn for
// cred and becomes the newest. With an empty cred, as for a binding
// whose item is missing, none is drawn, and the caller holds the VM as
// for a failed draw. Then the oldest past MaxKept are dropped. The set's HMAC is kept when its newest is the one the
// Book drew, and set for cred with a fresh draw.
//
// The Book's lock is held for the whole call, so a Request for the same
// VM waits for the new set and can't lose a draw to it.
//
// When the fresh draw fails, the placeholders that passed are still
// stored, and HandBack returns the error with no fresh one. The VM then
// has no placeholder for cred, and the caller must serve no stream of
// that VM after the error.
func (b *Book) HandBack(ctx context.Context, vm, binding string, set []string, cred []byte, others ...[]byte) (HandBack, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.handBack(ctx, "placeholder set handed back", slotBinding{vm, binding}, set, cred, others)
}

// HandBackUnchecked is HandBack while the store can't be read: the set
// gets the form check alone, nothing is drawn, and the set is marked
// unchecked until CheckAll runs its substring check
// (S09-05-credentials, "Checked when handed back").
func (b *Book) HandBackUnchecked(ctx context.Context, vm, binding string, set []string) HandBack {
	b.mu.Lock()
	defer b.mu.Unlock()
	k := slotBinding{vm, binding}
	res, _ := b.handBack(ctx, "placeholder set handed back, substring check waits for the store", k, set, nil, nil)
	if e := b.sets[k]; e != nil {
		e.unchecked = true
	}
	return res
}

// Checked is the result of CheckAll for one VM's set of one binding
// that had a placeholder discarded.
type Checked struct {
	VM, Binding string
	HandBack
	// Err is the fresh draw's error.
	Err error
}

// CheckAll runs HandBack's checks on every set the Book holds, of every
// VM, against values, the binding credentials by binding name that
// wb-proxyd just read from the store. wb-proxyd calls it after every
// fetch that read the store, so a set is checked whenever wb-proxyd
// has the binding, also when the credential was stored or changed
// after the set was handed back (S09-05-credentials, "Checked when
// handed back"). A missing item has a key with an empty value. A set
// that passes is left as it is. A set is marked checked only when values
// has its binding: one whose binding values leaves out, as an empty
// values does, keeps its unchecked mark, also after a discard. It
// returns the sets that had a discard, in VM and binding order.
func (b *Book) CheckAll(ctx context.Context, values map[string][]byte) []Checked {
	b.mu.Lock()
	defer b.mu.Unlock()
	names := slices.Sorted(maps.Keys(values))
	all := make([][]byte, 0, len(names))
	for _, n := range names {
		all = append(all, values[n])
	}
	keys := slices.SortedFunc(maps.Keys(b.sets), func(x, y slotBinding) int {
		if x.vm != y.vm {
			return strings.Compare(x.vm, y.vm)
		}
		return strings.Compare(x.binding, y.binding)
	})
	var out []Checked
	for _, k := range keys {
		e := b.sets[k]
		_, read := values[k.binding]
		unchecked := e.unchecked && !read
		if _, res := checkSet(e.placeholders, all); len(res.Discarded) == 0 {
			e.unchecked = unchecked
			continue
		}
		var others [][]byte
		for _, n := range names {
			if n != k.binding {
				others = append(others, values[n])
			}
		}
		res, err := b.handBack(ctx, "placeholder set checked again", k, slices.Clone(e.placeholders), values[k.binding], others)
		if e := b.sets[k]; e != nil {
			e.unchecked = unchecked
		}
		out = append(out, Checked{VM: k.vm, Binding: k.binding, HandBack: res, Err: err})
	}
	return out
}

// handBack is HandBack with b.mu held. msg is its summary log record.
func (b *Book) handBack(ctx context.Context, msg string, k slotBinding, set []string, cred []byte, others [][]byte) (HandBack, error) {
	own := b.ownAfter(k, set)
	kept, res := checkSet(append(slices.Clone(set), own...), append([][]byte{cred}, others...))
	res.Own = len(own)
	if form, substring := res.Counts(); form+substring > 0 {
		b.log.LogAttrs(ctx, slog.LevelWarn, "handed-back placeholders discarded",
			slog.String("vm", k.vm), slog.String("binding", k.binding), slog.String("rule", RuleInvalid),
			slog.Int(CheckForm, form), slog.Int(CheckSubstring, substring))
	}
	var mac []byte
	var drawErr error
	if len(res.Discarded) > 0 && len(cred) > 0 {
		p, err := Draw(b.random, cred)
		if err != nil {
			b.log.LogAttrs(ctx, slog.LevelError, "placeholder not drawn",
				slog.String("vm", k.vm), slog.String("binding", k.binding), slog.String("error", err.Error()))
			drawErr = err
		} else {
			kept = append(kept, p)
			res.Fresh, mac = p, b.mac(cred)
		}
	}
	res.Dropped = max(0, len(kept)-MaxKept)
	kept = keepNewest(kept)
	b.replace(k, kept, mac, res.Fresh)
	res.Kept = slices.Clone(kept)
	b.log.LogAttrs(ctx, slog.LevelInfo, msg,
		slog.String("vm", k.vm), slog.String("binding", k.binding), slog.Int("received", len(set)),
		slog.Int("discarded", len(res.Discarded)), slog.Int("duplicates", res.Duplicates), slog.Int("own", res.Own),
		slog.Int("dropped", res.Dropped), slog.Int("kept", len(kept)), slog.Bool("fresh", res.Fresh != ""),
		slog.Bool("credential", len(cred) > 0), slog.Int("other_credentials", len(others)))
	return res, drawErr
}

// ownAfter returns the placeholders of k the Book drew that come after
// the newest one set holds, or all of them when set holds none. It
// leaves out any that set holds, so one that failed a check stays out,
// and any wb-hostd handed back before, so a second set displaces the
// first. b.mu is held.
func (b *Book) ownAfter(k slotBinding, set []string) []string {
	e := b.sets[k]
	if e == nil {
		return nil
	}
	from := 0
	for i, p := range e.placeholders {
		if slices.Contains(set, p) {
			from = i + 1
		}
	}
	var own []string
	for _, p := range e.placeholders[from:] {
		if e.drawn[p] && !slices.Contains(set, p) {
			own = append(own, p)
		}
	}
	return own
}

// checkSet returns the placeholders of set that pass Check against
// creds, oldest first and each value once at its last place, and a
// HandBack with the ones that failed and the count of duplicates.
func checkSet(set []string, creds [][]byte) ([]string, HandBack) {
	last := make(map[string]int, len(set))
	for i, p := range set {
		last[p] = i
	}
	var res HandBack
	kept := make([]string, 0, len(set))
	for i, p := range set {
		if check := Check(p, creds...); check != "" {
			res.Discarded = append(res.Discarded, Discard{Index: i, Check: check})
			continue
		}
		if last[p] != i {
			res.Duplicates++
			continue
		}
		kept = append(kept, p)
	}
	return kept, res
}

// replace replaces a binding's set, with b.mu held. mac is the HMAC of
// a fresh draw, or nil to keep the old HMAC when the newest placeholder
// is the one it was for, and to forget it otherwise. fresh is the fresh
// draw or "". The Book's own draws stay marked as drawn.
func (b *Book) replace(k slotBinding, kept []string, mac []byte, fresh string) {
	old := b.sets[k]
	if len(kept) == 0 {
		delete(b.sets, k)
		return
	}
	if mac == nil && old != nil && old.mac != nil && old.placeholders[len(old.placeholders)-1] == kept[len(kept)-1] {
		mac = old.mac
	}
	e := &entry{placeholders: kept, mac: mac, drawn: map[string]bool{}}
	for _, p := range kept {
		if p == fresh || (old != nil && old.drawn[p]) {
			e.drawn[p] = true
		}
	}
	b.sets[k] = e
}

// Forget drops every placeholder and HMAC the Book holds for the VM. The
// control loop calls it at the VM's stop, a suspend too: wb-proxyd keeps
// no placeholder state of its own past it, and wb-hostd hands the set
// back before the VM's next hand-off socket (S09-05-credentials, "Made
// by `wb-proxyd`").
func (b *Book) Forget(ctx context.Context, vm string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	dropped := 0
	for k := range b.sets {
		if k.vm == vm {
			delete(b.sets, k)
			dropped++
		}
	}
	b.log.LogAttrs(ctx, slog.LevelInfo, "placeholders forgotten at the VM's stop",
		slog.String("decision", "forget"), slog.String("rule", RuleForgetAtStop),
		slog.String("vm", vm), slog.Int("bindings", dropped))
}

// Unchecked says the VM's set of the binding was handed back while the
// store couldn't be read and its substring check hasn't run yet. The
// injection fetch (#908) calls CheckAll after it reads the store, and
// that clears it.
func (b *Book) Unchecked(vm, binding string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.sets[slotBinding{vm, binding}]
	return e != nil && e.unchecked
}

// Set returns the VM's placeholders of the binding, oldest first, for
// the scan of its requests. An unchecked set is returned too, as
// scanning for more never lets more through. Unchecked reports it.
func (b *Book) Set(vm, binding string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if e := b.sets[slotBinding{vm, binding}]; e != nil {
		return slices.Clone(e.placeholders)
	}
	return nil
}
