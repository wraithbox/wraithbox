package handoff

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
)

// RulePlaceholderHeld: a stream of a VM whose placeholder draw failed,
// or whose set had a placeholder discarded and none drawn in its place,
// refused or reset, until a PlaceholderRequest gets a placeholder or
// the VM stops. A VM with no placeholder for its credential has nothing
// to scan its requests for, so wb-proxyd serves none of its streams
// (S09-05-credentials, "Made by `wb-proxyd`"; SEC04-no-guest-secrets).
const RulePlaceholderHeld = "placeholder-held"

// CheckPlaceholderHeld: the stream's VM is held by RulePlaceholderHeld.
const CheckPlaceholderHeld egressmsg.Check = "placeholder-held"

// CheckPlaceholderBinding: a placeholder message names a binding that
// isn't one of the model credential's (S09-05-credentials, "Credential
// kinds").
const CheckPlaceholderBinding egressmsg.Check = "placeholder-binding"

// Placeholders answers wb-hostd's placeholder messages
// (S09-05-credentials, "Made by `wb-proxyd`").
// internal/proxyd/modelcred implements it. The receiver calls it on the
// VM's worker, in the order the VM's messages came, so a call may wait
// on the secret store without holding up the control loop or another
// VM.
type Placeholders interface {
	// Known says the binding is one of the model credential's. The
	// control loop calls it before it queues a message, and refuses one
	// with another binding at once.
	Known(binding string) bool
	// Request answers a PlaceholderRequest.
	Request(ctx context.Context, m *egressv1.PlaceholderRequest) PlaceholderAnswer
	// HandBack takes a PlaceholderSet.
	HandBack(ctx context.Context, m *egressv1.PlaceholderSet) PlaceholderAnswer
	// Forget drops the VM's placeholder state at its stop.
	Forget(ctx context.Context, vm string)
}

// PlaceholderAnswer is what the receiver does after a placeholder
// message.
type PlaceholderAnswer struct {
	// Replies go to wb-hostd in order: first the StoreFetched of the
	// binding fetches the message made, then PlaceholderRecord and
	// PlaceholderUnavailable messages. One that can't be sent ends the
	// control channel.
	Replies []*egressv1.ProxydToHostd
	// Hold holds or releases VMs, by slot. True holds the VM: one of its
	// draws failed, or a placeholder of its set was discarded and none
	// drawn in its place, so the receiver resets its open streams and
	// refuses its new ones with RulePlaceholderHeld. False releases it:
	// it has its placeholder again. A VM the map doesn't name keeps its
	// hold as it is. The holds come first, before the replies are sent.
	// A hold for another VM is computed on this message's worker, so it
	// may land after that VM's stop or its next draw: it then holds a VM
	// that has its placeholder, until its next request releases it or
	// its stop, which fails closed.
	Hold map[string]bool
	// Err refuses the message with CheckPlaceholderBinding, which ends
	// the control channel, as control.proto says for a message the
	// receiver refuses.
	Err error
}

// HoldVM marks the VM to be held.
func (a *PlaceholderAnswer) HoldVM(vm string) { a.setHold(vm, true) }

// ReleaseVM marks the VM to be released.
func (a *PlaceholderAnswer) ReleaseVM(vm string) { a.setHold(vm, false) }

func (a *PlaceholderAnswer) setHold(vm string, hold bool) {
	if a.Hold == nil {
		a.Hold = map[string]bool{}
	}
	a.Hold[vm] = hold
}

// placeholderMessage refuses a placeholder message when the receiver has
// no Placeholders, or when it names a binding that isn't the model
// credential's. Either ends the channel at once.
func (r *Receiver) placeholderMessage(vm, binding string) error {
	if r.cfg.Placeholders == nil {
		return r.noHandler()
	}
	if !r.cfg.Placeholders.Known(binding) {
		err := fmt.Errorf("handoff: %q isn't a binding of the model credential", binding)
		r.refused(Event{VM: vm, Rule: RuleControlRefused, Check: CheckPlaceholderBinding},
			slog.String("reason", err.Error()))
		return err
	}
	return nil
}

// placeholderRequest queues a PlaceholderRequest on the VM's worker, or
// refuses it (placeholderMessage).
func (r *Receiver) placeholderRequest(ctx context.Context, m *egressv1.PlaceholderRequest) error {
	if err := r.placeholderMessage(m.GetVm(), m.GetBinding()); err != nil {
		return err
	}
	r.enqueue(m.GetVm(), job{run: func() {
		r.answerPlaceholder(m.GetVm(), r.cfg.Placeholders.Request(ctx, m))
	}})
	return nil
}

// placeholderSet queues a PlaceholderSet on the VM's worker, or refuses
// it (placeholderMessage).
func (r *Receiver) placeholderSet(ctx context.Context, m *egressv1.PlaceholderSet) error {
	if err := r.placeholderMessage(m.GetVm(), m.GetBinding()); err != nil {
		return err
	}
	r.enqueue(m.GetVm(), job{run: func() {
		r.answerPlaceholder(m.GetVm(), r.cfg.Placeholders.HandBack(ctx, m))
	}})
	return nil
}

// answerPlaceholder applies a Placeholders answer on the VM's worker:
// the holds first, so no stream starts on a held VM while the replies
// are sent, then the replies. A refusal or a reply that can't be sent
// ends the control channel. The answer may hold or release another VM
// than slot, as a fetch checks every VM's sets.
func (r *Receiver) answerPlaceholder(slot string, a PlaceholderAnswer) {
	if a.Err != nil {
		r.refused(Event{VM: slot, Rule: RuleControlRefused, Check: CheckPlaceholderBinding},
			slog.String("reason", a.Err.Error()))
		r.endControl(a.Err)
		return
	}
	for _, vm := range slices.Sorted(maps.Keys(a.Hold)) {
		if a.Hold[vm] {
			r.holdVM(vm)
		} else {
			r.releaseVM(vm)
		}
	}
	for _, m := range a.Replies {
		if err := r.sendHostd(m); err != nil {
			r.endControl(err)
			return
		}
	}
}

// holdVM marks the VM held and resets its open streams, each logged
// with RulePlaceholderHeld (SEC04-no-guest-secrets).
func (r *Receiver) holdVM(slot string) {
	r.mu.Lock()
	st := r.vm(slot)
	st.held = true
	var open []*Stream
	if st.sock != nil {
		open = st.sock.openStreams()
	}
	r.mu.Unlock()
	// Not through ratelog: wb-hostd's messages cause a hold, never the
	// guest, and the record of each must stay. The resets below share
	// the rule's window.
	r.cfg.Log.LogAttrs(context.Background(), slog.LevelError, "VM's streams held: it has no placeholder for its credential",
		slog.String("rule", RulePlaceholderHeld), slog.String("decision", "hold"), slog.String("vm", slot),
		slog.Int("open_streams", len(open)))
	for _, s := range open {
		if s.Reset() {
			r.refused(Event{VM: slot, Generation: s.Generation, Rule: RulePlaceholderHeld, Check: CheckPlaceholderHeld},
				streamAttrs(s)...)
		}
	}
}

// releaseVM ends the VM's hold, and logs it when there was one.
func (r *Receiver) releaseVM(slot string) {
	r.mu.Lock()
	st := r.vm(slot)
	was := st.held
	st.held = false
	r.mu.Unlock()
	if was {
		r.cfg.Log.LogAttrs(context.Background(), slog.LevelInfo, "VM's streams released: it has a placeholder again",
			slog.String("rule", RulePlaceholderHeld), slog.String("decision", "release"), slog.String("vm", slot))
	}
}

// forgetPlaceholders runs at a VM's stop: the Placeholders drop the
// VM's state, and the hold ends with it.
func (r *Receiver) forgetPlaceholders(slot string) {
	if r.cfg.Placeholders == nil {
		return
	}
	r.cfg.Placeholders.Forget(context.Background(), slot)
	r.mu.Lock()
	r.vm(slot).held = false
	r.mu.Unlock()
}
