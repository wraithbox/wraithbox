package modelcred

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/secretstore"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/placeholder"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/storeitem"
)

// creds are the model credential's values for one message, by binding
// name, or the rule of a store that couldn't be read.
type creds struct {
	values map[string][]byte
	// rule is RulePlaceholderStoreLocked or RulePlaceholderStoreReadFailed
	// when a fetch failed for anything but a missing item, and then
	// values is empty.
	rule string
}

// zero clears every value, at the end of the message's work
// (S15-03-access-rules, rule 3).
func (c creds) zero() {
	for _, v := range c.values {
		clear(v)
	}
}

// others returns the values of every binding but name.
func (c creds) others(name string) [][]byte {
	out := make([][]byte, 0, len(c.values))
	for _, k := range slices.Sorted(maps.Keys(c.values)) {
		if k != name {
			out = append(out, c.values[k])
		}
	}
	return out
}

// fetch fetches every binding of the model credential in one batch
// (S15-03-access-rules, rule 4). A missing item is left out. A locked
// store gives store-locked, which comes before any other failure, and
// any other failure store-read-failed (S15-03-access-rules, rule 7). On
// either, no value of the batch is kept. secretstore logs each failed
// call with its item and status.
func (h *Handler) fetch(ctx context.Context) creds {
	c := creds{values: map[string][]byte{}}
	locked, failed := false, false
	for _, b := range h.bindings {
		v, err := h.store.Fetch(ctx, b.item, storeitem.RoleBinding)
		switch {
		case err == nil:
			c.values[b.Name] = v
		case errors.Is(err, secretstore.ErrNotFound):
		case errors.Is(err, secretstore.ErrLocked):
			locked = true
		default:
			failed = true
		}
	}
	switch {
	case locked:
		c.rule = egressmsg.RulePlaceholderStoreLocked
	case failed:
		c.rule = egressmsg.RulePlaceholderStoreReadFailed
	}
	if c.rule != "" {
		c.zero()
		c.values = map[string][]byte{}
	}
	return c
}

// found returns the binding whose item exists, or the rule when none or
// more than one does (S09-05-credentials, "Credential kinds").
func (h *Handler) found(c creds) (binding, string) {
	var out []binding
	for _, b := range h.bindings {
		if _, ok := c.values[b.Name]; ok {
			out = append(out, b)
		}
	}
	switch len(out) {
	case 0:
		return binding{}, egressmsg.RuleModelCredentialMissing
	case 1:
		return out[0], ""
	default:
		return binding{}, egressmsg.RuleModelCredentialAmbiguous
	}
}

// Request answers a PlaceholderRequest that names either binding of the
// model credential (S09-05-credentials, "Credential kinds"). It fetches
// both, and answers a PlaceholderUnavailable with the rule of a store
// that couldn't be read, of no item or of two. Otherwise the record
// names the binding of the item it found, its kind, and the VM's
// placeholder for the credential, drawn when the VM has none for it. A
// failed draw answers placeholder-draw-failed and holds the VM's
// streams. A placeholder answer ends a hold. Before it answers, the
// substring check of a set handed back while the store couldn't be
// read runs.
func (h *Handler) Request(ctx context.Context, m *egressv1.PlaceholderRequest) handoff.PlaceholderAnswer {
	vm, asked := m.GetVm(), m.GetBinding()
	if _, ok := h.known(asked); !ok {
		return refuse(asked)
	}
	c := h.fetch(ctx)
	defer c.zero()
	var a handoff.PlaceholderAnswer
	if c.rule != "" {
		h.answerUnavailable(ctx, &a, vm, asked, c.rule)
		return a
	}
	h.recheck(ctx, &a, vm, c)
	b, rule := h.found(c)
	if rule != "" {
		h.answerUnavailable(ctx, &a, vm, asked, rule)
		return a
	}
	p, drawn, err := h.book.Request(ctx, vm, b.Name, c.values[b.Name])
	if err != nil {
		h.answerUnavailable(ctx, &a, vm, asked, egressmsg.RulePlaceholderDrawFailed)
		a.Hold, a.Release = true, false
		return a
	}
	h.log.LogAttrs(ctx, slog.LevelInfo, "placeholder record sent",
		slog.String("decision", "record"), slog.String("vm", vm), slog.String("asked", asked),
		slog.String("binding", b.Name), slog.String("kind", b.Kind.String()), slog.Bool("drawn", drawn))
	a.Replies = append(a.Replies, record(vm, b, p))
	a.Hold, a.Release = false, true
	return a
}

// answerUnavailable adds a PlaceholderUnavailable with the rule, and
// logs it.
func (h *Handler) answerUnavailable(ctx context.Context, a *handoff.PlaceholderAnswer, vm, name, rule string) {
	h.log.LogAttrs(ctx, slog.LevelWarn, "placeholder unavailable",
		slog.String("decision", "unavailable"), slog.String("rule", rule),
		slog.String("vm", vm), slog.String("binding", name))
	a.Replies = append(a.Replies, unavailable(vm, name, rule))
}

// HandBack takes a PlaceholderSet (S09-05-credentials, "Checked when
// handed back"). It checks the set against the binding's credential and
// the VM's other binding credentials. A placeholder that fails is
// discarded, a fresh one is drawn and sent as a record, and an Event
// goes to the audit. When the store can't be read, it checks the form
// alone and draws nothing, and the substring check waits for the VM's
// next message that reads the store. A failed draw holds the VM's
// streams.
func (h *Handler) HandBack(ctx context.Context, m *egressv1.PlaceholderSet) handoff.PlaceholderAnswer {
	vm := m.GetVm()
	b, ok := h.known(m.GetBinding())
	if !ok {
		return refuse(m.GetBinding())
	}
	c := h.fetch(ctx)
	defer c.zero()
	var a handoff.PlaceholderAnswer
	// This set takes the place of the binding's set, so a wait for its
	// substring check ends here, and starts again below when the store
	// still can't be read.
	h.setUnchecked(vm, b.Name, false)
	if c.rule != "" {
		h.log.LogAttrs(ctx, slog.LevelWarn, "handed-back placeholders' substring check waits for the store",
			slog.String("decision", "form-only"), slog.String("rule", c.rule),
			slog.String("vm", vm), slog.String("binding", b.Name))
		h.setUnchecked(vm, b.Name, true)
	} else {
		h.recheck(ctx, &a, vm, c)
	}
	res, err := h.book.HandBack(ctx, vm, b.Name, m.GetPlaceholders(), c.values[b.Name], c.others(b.Name)...)
	h.checked(ctx, &a, vm, b, res, err)
	return a
}

// recheck runs the substring check of the VM's sets that waited for the
// store, now that c holds its values.
func (h *Handler) recheck(ctx context.Context, a *handoff.PlaceholderAnswer, vm string, c creds) {
	h.mu.Lock()
	names := slices.Sorted(maps.Keys(h.unchecked[vm]))
	delete(h.unchecked, vm)
	h.mu.Unlock()
	for _, name := range names {
		b, _ := h.known(name)
		res, err := h.book.Recheck(ctx, vm, name, c.values[name], c.others(name)...)
		h.checked(ctx, a, vm, b, res, err)
	}
}

// checked turns a checked set into the answer: an Event when one was
// discarded, a record of a fresh draw, and a hold when the draw failed.
func (h *Handler) checked(ctx context.Context, a *handoff.PlaceholderAnswer, vm string, b binding, res placeholder.HandBack, err error) {
	if form, substring := res.Counts(); form+substring > 0 && h.audit != nil {
		h.audit.PlaceholderInvalid(ctx, Event{
			VM: vm, Binding: b.Name, Rule: placeholder.RuleInvalid,
			Form: form, Substring: substring, Fresh: res.Fresh != "",
		})
	}
	if res.Fresh != "" {
		a.Replies = append(a.Replies, record(vm, b, res.Fresh))
	}
	if err != nil {
		a.Hold, a.Release = true, false
	}
}

// setUnchecked marks or clears the wait of the VM's binding for the
// substring check.
func (h *Handler) setUnchecked(vm, name string, wait bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !wait {
		delete(h.unchecked[vm], name)
		if len(h.unchecked[vm]) == 0 {
			delete(h.unchecked, vm)
		}
		return
	}
	if h.unchecked[vm] == nil {
		h.unchecked[vm] = map[string]bool{}
	}
	h.unchecked[vm][name] = true
}

// Forget drops the VM's placeholders and HMACs, and its waits for the
// substring check, at its stop (S09-05-credentials, "Made by
// `wb-proxyd`").
func (h *Handler) Forget(ctx context.Context, vm string) {
	h.mu.Lock()
	delete(h.unchecked, vm)
	h.mu.Unlock()
	h.book.Forget(ctx, vm)
}
