package handoff

import (
	"context"
	"log/slog"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
)

// RulePlaceholderHeld: a stream of a VM whose placeholder draw failed,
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
	// Replies go to wb-hostd in order: PlaceholderRecord and
	// PlaceholderUnavailable messages. One that can't be sent ends the
	// control channel.
	Replies []*egressv1.ProxydToHostd
	// Hold says the VM's draw failed: the receiver resets the VM's open
	// streams and refuses its new ones with RulePlaceholderHeld.
	Hold bool
	// Release says the VM has its placeholder again, and ends a hold.
	// An answer with neither leaves the hold as it is.
	Release bool
	// Err refuses the message with CheckPlaceholderBinding, which ends
	// the control channel, as control.proto says for a message the
	// receiver refuses.
	Err error
}

// placeholderRequest queues a PlaceholderRequest on the VM's worker, or
// refuses it when the receiver has no Placeholders.
func (r *Receiver) placeholderRequest(ctx context.Context, m *egressv1.PlaceholderRequest) error {
	if r.cfg.Placeholders == nil {
		return r.noHandler()
	}
	r.enqueue(m.GetVm(), job{run: func() {
		r.answerPlaceholder(m.GetVm(), r.cfg.Placeholders.Request(ctx, m))
	}})
	return nil
}

// placeholderSet queues a PlaceholderSet on the VM's worker, or refuses
// it when the receiver has no Placeholders.
func (r *Receiver) placeholderSet(ctx context.Context, m *egressv1.PlaceholderSet) error {
	if r.cfg.Placeholders == nil {
		return r.noHandler()
	}
	r.enqueue(m.GetVm(), job{run: func() {
		r.answerPlaceholder(m.GetVm(), r.cfg.Placeholders.HandBack(ctx, m))
	}})
	return nil
}

// answerPlaceholder applies a Placeholders answer on the VM's worker:
// the hold first, so no stream starts on a VM whose draw failed while
// the replies are sent, then the replies. A refusal or a reply that
// can't be sent ends the control channel.
func (r *Receiver) answerPlaceholder(slot string, a PlaceholderAnswer) {
	if a.Err != nil {
		r.refused(Event{VM: slot, Rule: RuleControlRefused, Check: CheckPlaceholderBinding},
			slog.String("reason", a.Err.Error()))
		r.endControl(a.Err)
		return
	}
	switch {
	case a.Hold:
		r.holdVM(slot)
	case a.Release:
		r.releaseVM(slot)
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
	r.cfg.Log.LogAttrs(context.Background(), slog.LevelError, "VM's streams held: its placeholder draw failed",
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
