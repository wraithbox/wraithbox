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
	// missing names the bindings whose item the store doesn't have.
	missing []string
	// rule is RulePlaceholderStoreLocked or RulePlaceholderStoreReadFailed
	// when a fetch failed for anything but a missing item, and then
	// values is empty.
	rule string
	// fetches is each fetch the batch made and its outcome, for the
	// StoreFetched that goes first in the answer (S15-03-access-rules,
	// rule 6).
	fetches []*egressv1.StoreFetch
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
// call with its item and status. Each fetch and its outcome goes in
// c.fetches, refused and failed ones too.
func (h *Handler) fetch(ctx context.Context) creds {
	c := creds{values: map[string][]byte{}}
	locked, failed := false, false
	for _, b := range h.bindings {
		v, err := h.store.Fetch(ctx, b.item, storeitem.RoleBinding)
		rule := ""
		switch {
		case err == nil:
			c.values[b.Name] = v
		case errors.Is(err, secretstore.ErrNotFound):
			c.missing = append(c.missing, b.Name)
			rule = egressmsg.RuleStoreItemNotFound
		case errors.Is(err, secretstore.ErrLocked):
			locked = true
			rule = egressmsg.RulePlaceholderStoreLocked
		default:
			failed = true
			rule = fetchFailure(err)
		}
		c.fetches = append(c.fetches, &egressv1.StoreFetch{Binding: b.Name, Rule: rule})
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

// fetchFailure returns the StoreFetch rule of a fetch that failed for
// another reason than a missing item or a locked store: the store's
// rule when its own checks refused the fetch, so the audit record says
// refused and why, or store-read-failed (S15-03-access-rules, rules 1
// and 6). The rule is a storeitem.Rule, never a value.
func fetchFailure(err error) string {
	var se *secretstore.Error
	if errors.As(err, &se) && egressmsg.FetchRefused(string(se.StoreRule())) {
		return string(se.StoreRule())
	}
	return egressmsg.RulePlaceholderStoreReadFailed
}

// fetched starts the answer of a message of vm with the StoreFetched of
// c's fetches, from which wb-hostd writes a 3004 read record of each
// (S15-03-access-rules, rule 6; SEC10-audit). It logs each fetch with
// its rule, and never a value.
func (h *Handler) fetched(ctx context.Context, a *handoff.PlaceholderAnswer, vm string, c creds) {
	for _, f := range c.fetches {
		rule, decision := egressmsg.FetchOutcome(f.GetRule())
		level := slog.LevelInfo
		if decision != egressmsg.FetchAccept {
			level = slog.LevelWarn
		}
		h.log.LogAttrs(ctx, level, "binding fetched",
			slog.String("decision", decision), slog.String("rule", rule),
			slog.String("vm", vm), slog.String("binding", f.GetBinding()))
	}
	a.Replies = append(a.Replies, &egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_StoreFetched{
		StoreFetched: &egressv1.StoreFetched{Vm: vm, Fetches: c.fetches},
	}})
}

// read returns the value of every binding read, with an empty value
// for a missing item, for CheckAll.
func (c creds) read() map[string][]byte {
	out := maps.Clone(c.values)
	for _, n := range c.missing {
		out[n] = nil
	}
	return out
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

// RuleRecord is the rule of a PlaceholderRecord that answers a request:
// the store held exactly one of the model credential's items
// (S09-05-credentials, "Credential kinds").
const RuleRecord = "model-credential-found"

// Request answers a PlaceholderRequest that names either binding of the
// model credential (S09-05-credentials, "Credential kinds"). It fetches
// both, and answers a PlaceholderUnavailable with the rule of a store
// that couldn't be read, of no item or of two. Otherwise the record
// names the binding of the item it found, its kind, and the VM's
// placeholder for the credential, drawn when the VM has none for it. A
// failed draw answers placeholder-draw-failed and holds the VM's
// streams. A placeholder answer releases the VM. Before it answers, a
// fetch that read the store checks every set (CheckAll). The answer
// starts with a StoreFetched of both fetches (S15-03-access-rules,
// rule 6).
func (h *Handler) Request(ctx context.Context, m *egressv1.PlaceholderRequest) handoff.PlaceholderAnswer {
	vm, asked := m.GetVm(), m.GetBinding()
	if _, ok := h.known(asked); !ok {
		return refuse(asked)
	}
	c := h.fetch(ctx)
	defer c.zero()
	var a handoff.PlaceholderAnswer
	h.fetched(ctx, &a, vm, c)
	if c.rule != "" {
		h.answerUnavailable(ctx, &a, vm, asked, c.rule)
		return a
	}
	h.checkAll(ctx, &a, c.read())
	b, rule := h.found(c)
	if rule != "" {
		h.answerUnavailable(ctx, &a, vm, asked, rule)
		return a
	}
	p, drawn, err := h.book.Request(ctx, vm, b.Name, c.values[b.Name])
	if err != nil {
		h.answerUnavailable(ctx, &a, vm, asked, egressmsg.RulePlaceholderDrawFailed)
		a.HoldVM(vm)
		return a
	}
	h.log.LogAttrs(ctx, slog.LevelInfo, "placeholder record sent",
		slog.String("decision", "record"), slog.String("rule", RuleRecord), slog.String("vm", vm),
		slog.String("asked", asked), slog.String("binding", b.Name), slog.String("kind", b.Kind.String()),
		slog.Bool("drawn", drawn))
	a.Replies = append(a.Replies, record(vm, b, p))
	a.ReleaseVM(vm)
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
// alone, draws nothing, and the Book marks the set unchecked until the
// next fetch that reads the store checks it (CheckAll). A discard with
// no fresh draw holds the VM's streams. The answer starts with a
// StoreFetched of both fetches (S15-03-access-rules, rule 6).
func (h *Handler) HandBack(ctx context.Context, m *egressv1.PlaceholderSet) handoff.PlaceholderAnswer {
	vm := m.GetVm()
	b, ok := h.known(m.GetBinding())
	if !ok {
		return refuse(m.GetBinding())
	}
	c := h.fetch(ctx)
	defer c.zero()
	var a handoff.PlaceholderAnswer
	h.fetched(ctx, &a, vm, c)
	if c.rule != "" {
		h.log.LogAttrs(ctx, slog.LevelWarn, "handed-back placeholders' substring check waits for the store",
			slog.String("decision", "form-only"), slog.String("rule", c.rule),
			slog.String("vm", vm), slog.String("binding", b.Name))
		h.checked(ctx, &a, vm, b, h.book.HandBackUnchecked(ctx, vm, b.Name, m.GetPlaceholders()))
		return a
	}
	res, _ := h.book.HandBack(ctx, vm, b.Name, m.GetPlaceholders(), c.values[b.Name], c.others(b.Name)...)
	h.checked(ctx, &a, vm, b, res)
	h.checkAll(ctx, &a, c.read())
	return a
}

// CheckAll runs the checks of every set the Book holds, of every VM,
// against values, the model credential's values by binding name that
// were just read from the store (S09-05-credentials, "Checked when
// handed back": checked when wb-proxyd has the binding). The caller
// passes every binding of the model credential, with an empty value
// for a missing item: a set whose binding values leaves out keeps its
// unchecked mark (Book.CheckAll). Each discard
// gets an Event, a fresh one drawn is sent as a record, and a VM with a
// discard and no fresh draw is held. Request and HandBack call it after
// each fetch that read the store. The injection fetch (#908) calls it
// too, and has the receiver apply the answer.
func (h *Handler) CheckAll(ctx context.Context, values map[string][]byte) handoff.PlaceholderAnswer {
	var a handoff.PlaceholderAnswer
	h.checkAll(ctx, &a, values)
	return a
}

// checkAll is CheckAll into a.
func (h *Handler) checkAll(ctx context.Context, a *handoff.PlaceholderAnswer, values map[string][]byte) {
	for _, c := range h.book.CheckAll(ctx, values) {
		b, _ := h.known(c.Binding)
		h.checked(ctx, a, c.VM, b, c.HandBack)
	}
}

// checked turns a checked set into the answer: an Event when one was
// discarded, a record of a fresh draw, and a hold when one was
// discarded and none drawn, because the draw failed or the credential
// wasn't there. A VM whose placeholder was discarded and not replaced
// may have none for its credential, so it is treated as a failed draw
// (SEC04-no-guest-secrets).
func (h *Handler) checked(ctx context.Context, a *handoff.PlaceholderAnswer, vm string, b binding, res placeholder.HandBack) {
	if len(res.Discarded) == 0 {
		return
	}
	form, substring := res.Counts()
	if h.audit != nil {
		h.audit.PlaceholderInvalid(ctx, Event{
			VM: vm, Binding: b.Name, Rule: placeholder.RuleInvalid,
			Form: form, Substring: substring, Fresh: res.Fresh != "",
		})
	}
	if res.Fresh != "" {
		a.Replies = append(a.Replies, record(vm, b, res.Fresh))
		return
	}
	a.HoldVM(vm)
}

// Forget drops the VM's placeholders and HMACs at its stop
// (S09-05-credentials, "Made by `wb-proxyd`").
func (h *Handler) Forget(ctx context.Context, vm string) {
	h.book.Forget(ctx, vm)
}
