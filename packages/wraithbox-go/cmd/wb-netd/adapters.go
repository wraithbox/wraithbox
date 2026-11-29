package main

import (
	"context"
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"

	auditv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/audit/v1"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/eventchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/ratelog"
)

// policies holds the VM's current effective policy, which the control
// channel replaces at each policy change, and answers the DNS server's
// and the stream policy's questions from it. Until the first change it
// holds none, and allows no name and no port (SEC05-default-deny).
type policies struct {
	p atomic.Pointer[policy.Policy]
}

// ApplyPolicy makes p the current policy (hostlink.PolicyTarget).
func (h *policies) ApplyPolicy(p *policy.Policy) { h.p.Store(p) }

// Class returns the class of name in the current policy, with the
// policy's generation as the rule it came from (netd.NamePolicy).
// A name the policy doesn't allow is NameNotAllowed.
func (h *policies) Class(name dnsname.Name) (netd.NameClass, string) {
	p := h.p.Load()
	if p == nil {
		return netd.NameNotAllowed, "no-policy"
	}
	from := "effective-policy-" + strconv.FormatUint(p.Generation, 10)
	switch p.NameAllowance(name) {
	case policy.NameByExact:
		return netd.NameExact, from
	case policy.NameByWildcardOnly:
		return netd.NameWildcard, from
	case policy.NameRefused:
		return netd.NameNotAllowed, from
	}
	return netd.NameNotAllowed, from
}

// WildcardBudget returns the current policy's wildcard budget, and 0
// before the first policy (netd.NamePolicy).
func (h *policies) WildcardBudget() int {
	p := h.p.Load()
	if p == nil {
		return 0
	}
	return int(p.WildcardBudget)
}

// PortAllowed reports whether the current policy allows port for name
// (netd.PortPolicy). policy.Policy.PortAllowed allows none on nil.
func (h *policies) PortAllowed(name dnsname.Name, port uint16) bool {
	return h.p.Load().PortAllowed(name, port)
}

// runEvents counts each drop, reset and refusal of the stack, the DNS
// server and the pool in a run of the event channel, as a network
// activity event of the VM (S07-02-packet-path, "Events and rate
// limits"; S04-08-records-and-bounds, "Event records").
type runEvents struct {
	s  *eventchan.Sender
	vm eventchan.VM
}

// Event counts one event (netd.Events). The record carries no guest
// field: the attributes go to the rate-limited log only.
func (e runEvents) Event(d netd.Decision, rule netd.Rule, _ uint64, _ []slog.Attr) {
	e.s.CountRun(e.vm, auditv1.EventClass_EVENT_CLASS_NETWORK_ACTIVITY, string(d), string(rule))
}

// lateEvents is the netd.Events of every part of wb-netd, including the
// ones it makes before the start message names its VM: the hand-off
// Sender and the control channel. set points it at the VM's event
// channel once build made it, and end takes it away again before the
// VM's runs end
// (S07-20-handoff-sockets, "Audit"). An event before set or after end
// has no flushed run to go to. The recorder that raised it counted and
// logged it, and lateEvents logs that it didn't reach the event
// channel, rate-limited per rule, so the loss isn't silent
// (SEC10-audit). The build VM's wb-netd has no event channel, and
// build calls none instead of set: each event is then only logged.
type lateEvents struct {
	log *slog.Logger
	// mu makes end wait for an event being counted, so no event goes
	// into a run after end returns.
	mu      sync.RWMutex
	to      *runEvents
	ended   bool
	noAudit bool // the build VM's: no event channel
}

// newLateEvents returns a lateEvents that logs through log, rate-limited
// per rule, until set.
func newLateEvents(log *slog.Logger) *lateEvents {
	return &lateEvents{log: ratelog.New(log)}
}

// set sends every later event to ev, until end.
func (e *lateEvents) set(ev runEvents) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.to = &ev
}

// none marks wb-netd as the build VM's, which has no event channel
// (S07-18-build-network): every event is logged, with its rule, and
// not sent.
func (e *lateEvents) none() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.noAudit = true
}

// end logs every later event as not sent. daemon.close calls it right
// before it ends the VM's runs, so the event of a stream that is still
// closing isn't counted in a run nothing flushes.
func (e *lateEvents) end() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ended = true
}

// Event passes one event to the event channel between set and end, and
// logs it as not sent otherwise (netd.Events).
func (e *lateEvents) Event(d netd.Decision, rule netd.Rule, count uint64, attrs []slog.Attr) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.to != nil && !e.ended {
		e.to.Event(d, rule, count, attrs)
		return
	}
	msg, level := "netd event before the event channel, not sent", slog.LevelError
	switch {
	case e.noAudit:
		// The build VM has no event channel (S07-18-build-network): the
		// recorder's own line already logged the decision, so this is
		// no loss and no error.
		msg, level = "netd event of the build VM, which has no event channel, not sent", slog.LevelInfo
	case e.ended:
		msg = "netd event after the event channel ended, not sent"
	}
	e.log.LogAttrs(context.Background(), level, msg,
		slog.String("rule", string(rule)), slog.String("decision", string(d)), slog.Uint64("count", count))
}

// hostState refuses new lookups and connections while the event channel
// refuses new network activity for the VM: over its audit budget, or
// with a blocked channel (S09-11-audit, netd.HostState).
type hostState struct {
	s  *eventchan.Sender
	vm eventchan.VM
}

// Refusal returns the event channel's rule, or "".
func (h hostState) Refusal() netd.Rule {
	return netd.Rule(h.s.Admit(h.vm, auditv1.EventClass_EVENT_CLASS_NETWORK_ACTIVITY))
}
