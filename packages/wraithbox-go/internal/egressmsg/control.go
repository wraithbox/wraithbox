package egressmsg

import (
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guesttext"

	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
)

// The rules of a HandoffSocketClosed: why wb-proxyd closed a VM's
// hand-off socket (S07-20-handoff-sockets, "Closing a socket").
const (
	// RuleNameReportMalformed: a malformed message from wb-netd
	// (S07-06-name-mapping, "Malformed reports").
	RuleNameReportMalformed = "name-report-malformed"
	// RuleStreamResetUnsent: a StreamReset wb-proxyd couldn't send
	// (S07-05-stream-hand-off, "Resets").
	RuleStreamResetUnsent = "stream-reset-unsent"
	// RuleHandoffSocketEnded: the socket ended under wb-proxyd, by its
	// peer or by a failed receive, version record or send.
	RuleHandoffSocketEnded = "handoff-socket-ended"
)

// The checks of RuleStreamResetUnsent and RuleHandoffSocketEnded.
const (
	// CheckBufferFull: the socket had no room for the reset.
	CheckBufferFull Check = "buffer-full"
	// CheckDeadline: the reset's write deadline passed.
	CheckDeadline Check = "deadline"
	// CheckPeerClosed: wb-netd closed its end.
	CheckPeerClosed Check = "peer-closed"
	// CheckControlCut: wb-netd sent control data that was cut.
	CheckControlCut Check = "control-cut"
	// CheckReceiveFailed: a receive failed with an error.
	CheckReceiveFailed Check = "receive-failed"
	// CheckVersionRecord: wb-proxyd couldn't send its version record on
	// the new socket.
	CheckVersionRecord Check = "version-record"
	// CheckSendFailed: a reset's send failed with EBADF, ENOMEM,
	// ENOTSOCK or EFAULT, a fault of wb-proxyd or the host. Any other
	// send error is charged to wb-netd as CheckPeerClosed.
	CheckSendFailed Check = "send-failed"
)

// BuildVM is the VM of the build VM's wb-netd in a NetdStart, a
// BuildConnect, a BuildSocket and a BuildConnectFailed
// (S07-18-build-network). It isn't a slot: every other message refuses
// it with CheckVMSlot, so the build VM has no hand-off socket, policy or
// active period.
const BuildVM = "build"

// The rules of a BuildConnectFailed (S07-18-build-network, "The
// connection").
const (
	// RuleBuildConnectTimeout: the connect deadline passed before the
	// connection was established.
	RuleBuildConnectTimeout = "build-connect-timeout"
	// RuleBuildConnectRefused: wb-netd refused the BuildConnect.
	RuleBuildConnectRefused = "build-connect-refused"
)

// Charge names the daemon a closed socket is charged to
// (S07-20-handoff-sockets, "Who a failure is charged to").
type Charge string

// The daemons a closed socket is charged to.
const (
	// ChargeNetd: a failure a guest can cause, through the wb-netd the
	// socket was given to.
	ChargeNetd Charge = "wb-netd"
	// ChargeProxyd: a fault of wb-proxyd or the host.
	ChargeProxyd Charge = "wb-proxyd"
)

// closedRules are the rules a HandoffSocketClosed may name, each with
// its checks and the daemon each check is charged to.
var closedRules = map[string]map[Check]Charge{
	RuleNameReportMalformed: {
		CheckMessageForm:    ChargeNetd,
		CheckNameForm:       ChargeNetd,
		CheckSyntheticRange: ChargeNetd,
	},
	RuleStreamResetUnsent: {
		CheckBufferFull: ChargeNetd,
		CheckDeadline:   ChargeNetd,
	},
	RuleHandoffSocketEnded: {
		CheckPeerClosed:    ChargeNetd,
		CheckControlCut:    ChargeNetd,
		CheckReceiveFailed: ChargeProxyd,
		CheckVersionRecord: ChargeProxyd,
		CheckSendFailed:    ChargeProxyd,
	},
}

// ClosedCharge returns the daemon a HandoffSocketClosed with this rule
// and check is charged to, and false for a pair the decoder refuses.
func ClosedCharge(rule, check string) (Charge, bool) {
	c, ok := closedRules[rule][Check(check)]
	return c, ok
}

// DecodeHostdToProxyd checks one record that wb-proxyd read from its
// control channel, and whether a descriptor came with it, against the
// comments in control.proto. The start, a hand-off socket and a policy
// change each take exactly one descriptor, and the CA messages,
// ActivePeriodStart, HandoffSocketEnd and the placeholder messages none.
func DecodeHostdToProxyd(record []byte, hasFD bool) (*egressv1.HostdToProxyd, *Refusal) {
	m := &egressv1.HostdToProxyd{}
	if r := decode(record, m); r != nil {
		return nil, r
	}
	var r *Refusal
	switch k := m.GetKind().(type) {
	case *egressv1.HostdToProxyd_ProxydStart:
		r = descriptors("proxyd_start", true, hasFD)
	case *egressv1.HostdToProxyd_HandoffSocket:
		r = handoffSocket(k.HandoffSocket, hasFD)
	case *egressv1.HostdToProxyd_PolicyChange:
		r = policyChange(k.PolicyChange, hasFD)
	case *egressv1.HostdToProxyd_CaIssue:
		r = caIssue(k.CaIssue, hasFD)
	case *egressv1.HostdToProxyd_CaSet:
		r = caSet(k.CaSet, hasFD)
	case *egressv1.HostdToProxyd_CaAccept:
		r = caAccept(k.CaAccept, hasFD)
	case *egressv1.HostdToProxyd_CaRemove:
		r = caRemove(k.CaRemove, hasFD)
	case *egressv1.HostdToProxyd_ActivePeriodStart:
		r = activePeriodStart(k.ActivePeriodStart, hasFD)
	case *egressv1.HostdToProxyd_HandoffSocketEnd:
		r = handoffSocketEnd(k.HandoffSocketEnd, hasFD)
	case *egressv1.HostdToProxyd_PlaceholderRequest:
		r = placeholderRequest(k.PlaceholderRequest, hasFD)
	case *egressv1.HostdToProxyd_PlaceholderSet:
		r = placeholderSet(k.PlaceholderSet, hasFD)
	default:
		r = refuse(CheckMessageForm, "kind", "no kind set")
	}
	if r != nil {
		return nil, r
	}
	return m, nil
}

// DecodeHostdToNetd checks one record that a wb-netd read from its
// control channel, and whether a descriptor came with it. The start, a
// hand-off socket and a policy change each take exactly one descriptor,
// and ActivePeriodStart and BuildConnect none. The start's VM is `build`
// exactly when its mode is MODE_BUILD (BuildVM), and a BuildConnect may
// name the build VM or a slot. A HandoffSocket that sets fresh is
// refused: only wb-proxyd takes it, as a new wb-netd's fresh state comes
// with NetdStart (control.proto). Whether the VM and generation are the
// wb-netd's own is its check.
func DecodeHostdToNetd(record []byte, hasFD bool) (*egressv1.HostdToNetd, *Refusal) {
	m := &egressv1.HostdToNetd{}
	if r := decode(record, m); r != nil {
		return nil, r
	}
	var r *Refusal
	switch k := m.GetKind().(type) {
	case *egressv1.HostdToNetd_NetdStart:
		r = netdStart(k.NetdStart, hasFD)
	case *egressv1.HostdToNetd_HandoffSocket:
		r = handoffSocket(k.HandoffSocket, hasFD)
		if r == nil && k.HandoffSocket.GetFresh() {
			r = refuse(CheckMessageForm, "handoff_socket.fresh", "set on a message to wb-netd")
		}
	case *egressv1.HostdToNetd_PolicyChange:
		r = policyChange(k.PolicyChange, hasFD)
	case *egressv1.HostdToNetd_ActivePeriodStart:
		r = activePeriodStart(k.ActivePeriodStart, hasFD)
	case *egressv1.HostdToNetd_BuildConnect:
		r = buildVMGeneration("build_connect", k.BuildConnect.GetVm(), k.BuildConnect.GetGeneration(), false, hasFD)
	default:
		r = refuse(CheckMessageForm, "kind", "no kind set")
	}
	if r != nil {
		return nil, r
	}
	return m, nil
}

// DecodeProxydToHostd checks one record that wb-hostd read from
// wb-proxyd's control channel, and whether a descriptor came with it.
// No kind takes a descriptor. Whether the VM, generation and sequence
// match what wb-hostd sent is wb-hostd's check. So is whether a CA reply
// answers a CA message wb-hostd sent (internal/hostd/carecord), and
// whether a placeholder record or unavailable answers a request it sent.
func DecodeProxydToHostd(record []byte, hasFD bool) (*egressv1.ProxydToHostd, *Refusal) {
	m := &egressv1.ProxydToHostd{}
	if r := decode(record, m); r != nil {
		return nil, r
	}
	var r *Refusal
	switch k := m.GetKind().(type) {
	case *egressv1.ProxydToHostd_HandoffSocketAck:
		r = handoffSocketAck(k.HandoffSocketAck, hasFD)
	case *egressv1.ProxydToHostd_PolicyAck:
		r = policyAck(k.PolicyAck, hasFD)
	case *egressv1.ProxydToHostd_HandoffSocketClosed:
		r = handoffSocketClosed(k.HandoffSocketClosed, hasFD)
	case *egressv1.ProxydToHostd_CaIssued:
		r = caIssued(k.CaIssued, hasFD)
	case *egressv1.ProxydToHostd_CaLoaded:
		r = caLoaded(k.CaLoaded, hasFD)
	case *egressv1.ProxydToHostd_CaRestoreFailed:
		r = caRestoreFailed(k.CaRestoreFailed, hasFD)
	case *egressv1.ProxydToHostd_CaRemoved:
		r = caRemoved(k.CaRemoved, hasFD)
	case *egressv1.ProxydToHostd_HandoffSocketEnded:
		r = handoffSocketEnded(k.HandoffSocketEnded, hasFD)
	case *egressv1.ProxydToHostd_PlaceholderRecord:
		r = placeholderRecord(k.PlaceholderRecord, hasFD)
	case *egressv1.ProxydToHostd_PlaceholderUnavailable:
		r = placeholderUnavailable(k.PlaceholderUnavailable, hasFD)
	case *egressv1.ProxydToHostd_StoreFetched:
		r = storeFetched(k.StoreFetched, hasFD)
	default:
		r = refuse(CheckMessageForm, "kind", "no kind set")
	}
	if r != nil {
		return nil, r
	}
	return m, nil
}

// DecodeNetdToHostd checks one record that wb-hostd read from a
// wb-netd's control channel, and whether a descriptor came with it. No
// kind takes a descriptor. Whether a HandoffSocketHeld names a socket
// wb-hostd gave that wb-netd is wb-hostd's check.
func DecodeNetdToHostd(record []byte, hasFD bool) (*egressv1.NetdToHostd, *Refusal) {
	m := &egressv1.NetdToHostd{}
	if r := decode(record, m); r != nil {
		return nil, r
	}
	var r *Refusal
	switch k := m.GetKind().(type) {
	case *egressv1.NetdToHostd_PolicyAck:
		r = policyAck(k.PolicyAck, hasFD)
	case *egressv1.NetdToHostd_HandoffSocketHeld:
		r = handoffSocketHeld(k.HandoffSocketHeld, hasFD)
	case *egressv1.NetdToHostd_BuildSocket:
		r = buildSocket(k.BuildSocket, hasFD)
	case *egressv1.NetdToHostd_BuildConnectFailed:
		r = buildConnectFailed(k.BuildConnectFailed, hasFD)
	default:
		r = refuse(CheckMessageForm, "kind", "no kind set")
	}
	if r != nil {
		return nil, r
	}
	return m, nil
}

func handoffSocket(m *egressv1.HandoffSocket, hasFD bool) *Refusal {
	if r := vmGeneration("handoff_socket", m.GetVm(), m.GetGeneration(), true, hasFD); r != nil {
		return r
	}
	return atLeastOne("handoff_socket.number", m.GetNumber())
}

func handoffSocketAck(m *egressv1.HandoffSocketAck, hasFD bool) *Refusal {
	if r := vmGeneration("handoff_socket_ack", m.GetVm(), m.GetGeneration(), false, hasFD); r != nil {
		return r
	}
	return atLeastOne("handoff_socket_ack.number", m.GetNumber())
}

// handoffSocketHeld checks a HandoffSocketHeld: a generation and a
// number, and no descriptor. Its VM is the channel's.
func handoffSocketHeld(m *egressv1.HandoffSocketHeld, hasFD bool) *Refusal {
	if r := descriptors("handoff_socket_held", false, hasFD); r != nil {
		return r
	}
	if r := atLeastOne("handoff_socket_held.generation", m.GetGeneration()); r != nil {
		return r
	}
	return atLeastOne("handoff_socket_held.number", m.GetNumber())
}

// handoffSocketEnd checks a HandoffSocketEnd: a VM slot, a generation
// and a number, and no descriptor (S07-21-vm-end).
func handoffSocketEnd(m *egressv1.HandoffSocketEnd, hasFD bool) *Refusal {
	if r := vmGeneration("handoff_socket_end", m.GetVm(), m.GetGeneration(), false, hasFD); r != nil {
		return r
	}
	return atLeastOne("handoff_socket_end.number", m.GetNumber())
}

// handoffSocketEnded checks a HandoffSocketEnded as handoffSocketEnd
// does, and refuses a socket end's answer with a sequence other than 0
// (S07-21-vm-end, "The end exchange").
func handoffSocketEnded(m *egressv1.HandoffSocketEnded, hasFD bool) *Refusal {
	if r := vmGeneration("handoff_socket_ended", m.GetVm(), m.GetGeneration(), false, hasFD); r != nil {
		return r
	}
	if r := atLeastOne("handoff_socket_ended.number", m.GetNumber()); r != nil {
		return r
	}
	if !m.GetStop() && m.GetSequence() != 0 {
		return refuse(CheckMessageForm, "handoff_socket_ended.sequence", "isn't 0 in a socket end's answer")
	}
	return nil
}

// activePeriodStart checks an ActivePeriodStart: a VM slot and no
// descriptor.
func activePeriodStart(m *egressv1.ActivePeriodStart, hasFD bool) *Refusal {
	if r := descriptors("active_period_start", false, hasFD); r != nil {
		return r
	}
	_, r := VM("active_period_start.vm", m.GetVm())
	return r
}

// netdStart checks a NetdStart: its descriptor, its VM and mode, its
// generation and its addressing. The VM is `build` exactly when the
// mode is MODE_BUILD (S07-18-build-network, "Build mode"). A mode this
// build doesn't know names a session VM's wb-netd, so its VM must be a
// slot.
func netdStart(m *egressv1.NetdStart, hasFD bool) *Refusal {
	if r := descriptors("netd_start", true, hasFD); r != nil {
		return r
	}
	build := m.GetMode() == egressv1.Mode_MODE_BUILD
	switch {
	case build && m.GetVm() != BuildVM:
		return refuse(CheckVMSlot, "netd_start.vm", "VM "+guesttext.LogField(m.GetVm(), maxVMLog)+" with mode build, which only the build VM takes")
	case !build && m.GetVm() == BuildVM:
		return refuse(CheckVMSlot, "netd_start.vm", "the build VM without mode build")
	case !build:
		if _, r := VM("netd_start.vm", m.GetVm()); r != nil {
			return r
		}
	}
	if r := atLeastOne("netd_start.generation", m.GetGeneration()); r != nil {
		return r
	}
	_, r := LinkOf(m)
	return r
}

// Build reports whether a NetdStart that DecodeHostdToNetd accepted
// starts the build VM's wb-netd. A mode this build doesn't know isn't
// build (S07-18-build-network, "Build mode").
func Build(m *egressv1.NetdStart) bool {
	return m.GetMode() == egressv1.Mode_MODE_BUILD && m.GetVm() == BuildVM
}

// buildSocket checks a BuildSocket: the build VM, a generation, and one
// descriptor. Only the build VM's wb-netd sends one.
func buildSocket(m *egressv1.BuildSocket, hasFD bool) *Refusal {
	if r := descriptors("build_socket", true, hasFD); r != nil {
		return r
	}
	if m.GetVm() != BuildVM {
		return refuse(CheckVMSlot, "build_socket.vm", "VM "+guesttext.LogField(m.GetVm(), maxVMLog)+" isn't the build VM")
	}
	return atLeastOne("build_socket.generation", m.GetGeneration())
}

// buildConnectFailed checks a BuildConnectFailed: a VM as in a
// BuildConnect, a generation, one of the two rules, and no descriptor.
func buildConnectFailed(m *egressv1.BuildConnectFailed, hasFD bool) *Refusal {
	if r := buildVMGeneration("build_connect_failed", m.GetVm(), m.GetGeneration(), false, hasFD); r != nil {
		return r
	}
	switch m.GetRule() {
	case RuleBuildConnectTimeout, RuleBuildConnectRefused:
		return nil
	}
	return refuse(CheckMessageForm, "build_connect_failed.rule", "isn't a rule of a failed build connect")
}

// buildVMGeneration is vmGeneration for a message that may also name
// the build VM.
func buildVMGeneration(kind, vm string, generation uint64, wantFD, hasFD bool) *Refusal {
	if vm == BuildVM {
		if r := descriptors(kind, wantFD, hasFD); r != nil {
			return r
		}
		return atLeastOne(kind+".generation", generation)
	}
	return vmGeneration(kind, vm, generation, wantFD, hasFD)
}

func policyChange(m *egressv1.PolicyChange, hasFD bool) *Refusal {
	return vmSequence("policy_change", m.GetVm(), m.GetSequence(), true, hasFD)
}

func policyAck(m *egressv1.PolicyAck, hasFD bool) *Refusal {
	return vmSequence("policy_ack", m.GetVm(), m.GetSequence(), false, hasFD)
}

func handoffSocketClosed(m *egressv1.HandoffSocketClosed, hasFD bool) *Refusal {
	if r := vmGeneration("handoff_socket_closed", m.GetVm(), m.GetGeneration(), false, hasFD); r != nil {
		return r
	}
	if r := atLeastOne("handoff_socket_closed.number", m.GetNumber()); r != nil {
		return r
	}
	checks, ok := closedRules[m.GetRule()]
	if !ok {
		return refuse(CheckMessageForm, "handoff_socket_closed.rule", "isn't a rule that closes a socket")
	}
	if _, ok := checks[Check(m.GetCheck())]; !ok {
		return refuse(CheckMessageForm, "handoff_socket_closed.check", "isn't a check of the rule")
	}
	return nil
}

// vmGeneration checks the fields a message with a VM and a generation
// shares, and its descriptor count.
func vmGeneration(kind, vm string, generation uint64, wantFD, hasFD bool) *Refusal {
	if r := descriptors(kind, wantFD, hasFD); r != nil {
		return r
	}
	if _, r := VM(kind+".vm", vm); r != nil {
		return r
	}
	return atLeastOne(kind+".generation", generation)
}

// vmSequence checks the fields a message with a VM and a sequence
// number shares, and its descriptor count.
func vmSequence(kind, vm string, sequence uint64, wantFD, hasFD bool) *Refusal {
	if r := descriptors(kind, wantFD, hasFD); r != nil {
		return r
	}
	if _, r := VM(kind+".vm", vm); r != nil {
		return r
	}
	return atLeastOne(kind+".sequence", sequence)
}

// StartOrder holds a daemon's check of the order of its control
// channel: the start message first, and once (control.proto,
// S04-architecture "Control channels"). The zero StartOrder expects the
// start message. Once it refuses a message it refuses every later one,
// since the daemon ends the channel. It isn't safe for concurrent use:
// one reader decides the channel's messages in order.
type StartOrder struct {
	started bool
	refused bool
}

// NextNetd checks the order of the next message a wb-netd decoded from
// its control channel, with DecodeHostdToNetd. NetdStart is its start
// message.
func (o *StartOrder) NextNetd(m *egressv1.HostdToNetd) *Refusal {
	return o.next(m.GetNetdStart() != nil)
}

// NextProxyd checks the order of the next message wb-proxyd decoded
// from its control channel, with DecodeHostdToProxyd. ProxydStart is
// its start message.
func (o *StartOrder) NextProxyd(m *egressv1.HostdToProxyd) *Refusal {
	return o.next(m.GetProxydStart() != nil)
}

// next refuses, with CheckMessageForm, a message before the start, a
// second start, and every message after a refusal.
func (o *StartOrder) next(isStart bool) *Refusal {
	var r *Refusal
	switch {
	case o.refused:
		r = refuse(CheckMessageForm, "kind", "a message after a refused one")
	case isStart && o.started:
		r = refuse(CheckMessageForm, "kind", "a second start message")
	case !isStart && !o.started:
		r = refuse(CheckMessageForm, "kind", "a message before the start message")
	}
	if r != nil {
		o.refused = true
		return r
	}
	o.started = true
	return nil
}
