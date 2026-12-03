package vm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	vmdv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/vmd/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/datadisk"
)

// Rule names the rule behind a refusal or a logged decision. A refusal
// passed on from wb-vmd keeps wb-vmd's rule.
type Rule string

// The rules of this package.
const (
	// RuleSlotUnknown: the request names a slot other than work and
	// isolated.
	RuleSlotUnknown Rule = "vm-slot-unknown"
	// RuleRunning: a start while the slot is starting, running or
	// stopping.
	RuleRunning Rule = "vm-running"
	// RuleNotRunning: a stop or a connection while the VM is stopped.
	RuleNotRunning Rule = "vm-not-running"
	// RuleStarting: a stop or a connection while the VM is starting.
	RuleStarting Rule = "vm-starting"
	// RuleStopping: a stop or a connection while the VM is stopping.
	RuleStopping Rule = "vm-stopping"
	// RuleLiveSessions: a stop while the VM has a session that is
	// starting, running, paused or ending (S06-09-session-lifecycle,
	// "Idle suspend").
	RuleLiveSessions Rule = "vm-live-sessions"
	// RuleBundleNotDirectory: the slot's bundle path is a symbolic link
	// or not a directory (S04-04-vm-processes, "The slot").
	RuleBundleNotDirectory Rule = "vm-bundle-not-directory"
	// RuleBundleCreateFailed: the bundle directory couldn't be read or
	// created.
	RuleBundleCreateFailed Rule = "vm-bundle-create-failed"
	// RuleToolsDiskCloneFailed: the guest tools disk couldn't be cloned
	// into the bundle (S06-12-guest-agent, "Guest tools disk").
	RuleToolsDiskCloneFailed Rule = "tools-disk-clone-failed"
	// RuleGenerationFailed: state.db couldn't hand out a generation.
	RuleGenerationFailed Rule = "vm-generation-failed"
	// RuleMACFailed: state.db couldn't hand out the slot's MAC address,
	// or holds one that isn't a locally administered unicast address
	// (S06-06-devices-and-warm-start, "MAC address").
	RuleMACFailed Rule = "vm-mac-failed"
	// RuleNetworkMissing: the provider started the VM without handing
	// over its packet transport. The run ends at once: a VM runs only
	// with the transport wb-netd is to read (S07-02-packet-path, "Packet
	// transport").
	RuleNetworkMissing Rule = "vm-network-missing"
	// RuleGenerationInvalid: a generation of 0. Generations start at 1,
	// because proto3 reads an absent field as 0 and wb-vmd refuses it
	// (proto/wraithbox/vmd/v1).
	RuleGenerationInvalid Rule = "vm-generation-invalid"
	// RuleGenerationStale: a connection for a generation other than the
	// slot's current one, as from a guest link of a run that ended.
	RuleGenerationStale Rule = "vm-generation-stale"
	// RuleLimitOtherSoftware: the start failed on the Virtualization
	// framework's limit of running VMs while Wraith Box held fewer than
	// two slots, so a VM outside Wraith Box holds one
	// (S06-07-slot-admission, "Other software").
	RuleLimitOtherSoftware Rule = "vm-limit-other-software"
	// RuleProviderFailed: the provider failed without a rule of
	// wb-vmd's, or with one that isn't a rule name.
	RuleProviderFailed Rule = "vm-provider-failed"
	// RuleGuestPort: a connection to guest port 0, or to one of 1024 or
	// above (S04-02-vm-provider, "Guest ports below 1024").
	RuleGuestPort Rule = "guest-port-invalid"
	// RuleStartTimeout: the provider didn't answer a start within
	// Config.StartTimeout.
	RuleStartTimeout Rule = "vm-start-timeout"
	// RuleStoppedUnexpectedly is logged, never returned: the VM reached
	// STOPPED or ERROR, or its wb-vmd ended, without a stop request.
	RuleStoppedUnexpectedly Rule = "vm-stopped-unexpectedly"
	// RuleNetdStartFailed: the run's wb-netd didn't start, or didn't
	// acknowledge its first policy. The run ends at once: a VM runs only
	// with the wb-netd that reads its packet transport
	// (S04-09-netd-start, "Start message and first policy").
	RuleNetdStartFailed Rule = "netd-start-failed"
	// RuleNetdExited is logged and recorded, never returned: the run's
	// wb-netd exited while the run was live, and the manager stopped the
	// VM. wb-netd isn't restarted (S04-09-netd-start, "No restart
	// yet").
	RuleNetdExited Rule = "netd-exited"
	// RuleResetting: a start or a second reset while `wb vm reset-data`
	// or `wb vm reset-ca` changes the stopped slot
	// (S05-03-management-commands, "`wb vm reset-data`").
	RuleResetting Rule = "vm-resetting"
	// RuleDataDiskFailed: the data disk step failed without a rule of
	// its own.
	RuleDataDiskFailed Rule = "data-disk-failed"
	// RuleMaintenanceSessions: a lend of the isolated slot while the
	// isolated VM has a live session, a debug shell or an open `wb vm
	// admin` connection (S06-07-slot-admission, "Refusals").
	RuleMaintenanceSessions Rule = "maintenance-vm-sessions"
	// RuleMaintenanceRunning: a lend while another maintenance VM holds
	// the isolated slot.
	RuleMaintenanceRunning Rule = "maintenance-vm-running"
	// RuleSlotLent: a start of the isolated VM while a maintenance VM
	// holds its slot (S06-07-slot-admission, "The lent slot is
	// reserved").
	RuleSlotLent Rule = "vm-slot-lent"
	// RuleLendUnchecked: a lend while the Sessions or the
	// AdminConnections hook is missing, so the manager can't tell that
	// the isolated VM is free.
	RuleLendUnchecked Rule = "slot-lend-unchecked"
	// RuleSlotLend is logged and recorded, never returned: the rule of
	// an accepted lend, and of the cold stop it makes.
	RuleSlotLend Rule = "slot-lend"
	// RuleSlotReturn is logged, never returned: the rule of a lease's
	// return.
	RuleSlotReturn Rule = "slot-return"
	// RuleStart is recorded, never returned: the rule of an accepted
	// start in its audit records.
	RuleStart Rule = "vm-start"
	// RuleStop is recorded, never returned: the rule of an accepted stop
	// request in its audit records.
	RuleStop Rule = "vm-stop"
)

// vzErrorVirtualMachineLimitExceeded is VZErrorVirtualMachineLimitExceeded
// in the Virtualization framework's VZError.h. wb-vmd passes only codes
// of VZErrorDomain in VMError.code, and 0 for any other.
const vzErrorVirtualMachineLimitExceeded = 6

// maxRuleLen bounds a rule passed on from wb-vmd.
const maxRuleLen = 64

// Refusal is the error of every refusal in this package. It carries the
// rule, a message for the user (NFR06-explained-refusals) and the fields
// the rule is about. The message can hold text from wb-vmd, which wb
// escapes before it prints it.
type Refusal struct {
	Rule Rule
	Slot Slot
	// Message says what was refused, why, and how to go on.
	Message string
	// Phase is the slot's phase when the request was refused.
	Phase Phase
	// Generation is the generation the refusal is about, 0 when none.
	Generation uint64
	// VMError is the framework error behind a failed start, nil when
	// there is none.
	VMError *vmdv1.VMError
	// Running lists the VMs Wraith Box runs, for
	// vm-limit-other-software.
	Running []Status
	// Sessions lists the live sessions, for vm-live-sessions and
	// maintenance-vm-sessions.
	Sessions []Session
	// Admin lists the open `wb vm admin` connections, for
	// maintenance-vm-sessions.
	Admin []AdminConnection
	// Owner is the maintenance VM the refusal is about, such as "image
	// build 7": the one that holds the slot for maintenance-vm-running
	// and vm-slot-lent. Empty when none.
	Owner string

	err error
}

func (r *Refusal) Error() string { return r.Message }

// Unwrap returns the cause, such as the provider's error.
func (r *Refusal) Unwrap() error { return r.err }

// refuse logs r with its rule and returns it.
func (m *Manager) refuse(ctx context.Context, op string, r *Refusal) *Refusal {
	attrs := []slog.Attr{
		slog.String("rule", string(r.Rule)), slog.String("decision", "refuse"),
		slog.String("op", op), slog.String("slot", string(r.Slot)),
		slog.String("phase", string(r.Phase)), slog.Uint64("generation", r.Generation),
		slog.String("reason", r.Message),
	}
	if r.VMError != nil {
		attrs = append(attrs, vmErrorAttrs(r.VMError, r.Rule))
	}
	if r.err != nil {
		attrs = append(attrs, slog.String("cause", BoundText(r.err.Error())))
	}
	m.log.LogAttrs(ctx, slog.LevelWarn, "vm request refused", attrs...)
	return r
}

// vmErrorAttrs groups the four fields of a framework error with the
// rule it was classified under (S06-06-devices-and-warm-start,
// "Deciding permanence").
func vmErrorAttrs(e *vmdv1.VMError, classified Rule) slog.Attr {
	return slog.Group("vm_error",
		slog.Int64("code", e.GetCode()), slog.String("failure_reason", e.GetFailureReason()),
		slog.Int("errno", int(e.GetErrno())), slog.String("description", e.GetDescription()),
		slog.String("classified", string(classified)))
}

// cloneVMError copies e, so a caller can't change the manager's copy,
// with its text fields cut to maxProviderText.
func cloneVMError(e *vmdv1.VMError) *vmdv1.VMError {
	if e == nil {
		return nil
	}
	return &vmdv1.VMError{
		Code: e.GetCode(), FailureReason: BoundText(e.GetFailureReason()),
		Errno: e.GetErrno(), Description: BoundText(e.GetDescription()),
	}
}

// maxProviderText bounds each text the provider returns: the rule, the
// detail, a framework error's failure reason and description, and any
// other error's text. A possibly compromised wb-vmd chooses them, and
// they reach the refusal, the log and the slot's status.
const maxProviderText = 1024

// BoundText cuts s to maxProviderText bytes, drops a rune the cut
// split, and marks the cut. The vmd provider cuts the texts it logs
// itself with it (S04-04-vm-processes, "Reaching an instance").
func BoundText(s string) string {
	if len(s) <= maxProviderText {
		return s
	}
	return strings.ToValidUTF8(s[:maxProviderText], "") + " [cut]"
}

// ownRules are the rules this package decides. A provider that returns
// one of them is refused with vm-provider-failed, so a refusal with one
// of these rules always comes from the manager's own check.
var ownRules = map[Rule]bool{
	RuleSlotUnknown: true, RuleRunning: true, RuleNotRunning: true, RuleStarting: true,
	RuleStopping: true, RuleLiveSessions: true, RuleBundleNotDirectory: true,
	RuleBundleCreateFailed: true, RuleToolsDiskCloneFailed: true, RuleGenerationFailed: true,
	RuleMACFailed: true, RuleNetworkMissing: true,
	RuleGenerationInvalid: true, RuleGenerationStale: true, RuleLimitOtherSoftware: true, RuleProviderFailed: true,
	RuleGuestPort: true, RuleStartTimeout: true, RuleStoppedUnexpectedly: true,
	RuleResetting: true, RuleDataDiskFailed: true, RuleStart: true, RuleStop: true,
	RuleMaintenanceSessions: true, RuleMaintenanceRunning: true, RuleSlotLent: true,
	RuleSlotLend: true, RuleSlotReturn: true, RuleLendUnchecked: true,
}

// foreignPrefixes are the rule prefixes of the data disk steps and of
// the audit writer. A provider never decides one, so a provider rule
// with one of them is refused with vm-provider-failed, as one of
// ownRules is. A wb-vmd can't make a refusal look like the audit
// writer's (SEC10-audit).
var foreignPrefixes = []string{"data-disk-", "diskfmt-", "audit-"}

// providerRefusal turns the provider's error for op into a refusal. A
// *ProviderRefusal keeps wb-vmd's rule when it is a rule name and not
// one of ownRules. Any other error, or any other rule, is
// vm-provider-failed.
func providerRefusal(slot Slot, generation uint64, op string, err error) *Refusal {
	pr, ok := errors.AsType[*ProviderRefusal](err)
	if !ok {
		return &Refusal{
			Rule: RuleProviderFailed, Slot: slot, Generation: generation, err: err,
			Message: fmt.Sprintf("the VM provider of the %s VM failed to %s: %s", slot, op, BoundText(err.Error())),
		}
	}
	rule := Rule(pr.Rule)
	if !isRuleName(pr.Rule) || ownRules[rule] || hasForeignPrefix(pr.Rule) {
		rule = RuleProviderFailed
	}
	return &Refusal{
		Rule: rule, Slot: slot, Generation: generation, VMError: cloneVMError(pr.VMError), err: err,
		Message: fmt.Sprintf("wb-vmd refused to %s the %s VM (%q): %s", op, slot, BoundText(pr.Rule), BoundText(pr.Detail)),
	}
}

func hasForeignPrefix(rule string) bool {
	for _, p := range foreignPrefixes {
		if strings.HasPrefix(rule, p) {
			return true
		}
	}
	return false
}

// dataDiskRefusal turns the data disk step's error into a refusal of
// the start or the reset, with the step's rule (S06-13-data-disk-format).
func dataDiskRefusal(slot Slot, err error) *Refusal {
	if dr, ok := errors.AsType[*datadisk.Refusal](err); ok {
		return &Refusal{Rule: Rule(dr.Rule), Slot: slot, Phase: PhaseStopped, Message: dr.Message, err: err}
	}
	return &Refusal{
		Rule: RuleDataDiskFailed, Slot: slot, Phase: PhaseStopped, err: err,
		Message: fmt.Sprintf("the %s VM's data disk step failed: %s", slot, BoundText(err.Error())),
	}
}

// auditRefusal turns the audit writer's error into a refusal of the
// start, with the writer's rule (S09-11-audit, "Free space and failed
// writes"). Any other error, such as a start whose caller went away
// before its record was written, is audit-write-failed: the start goes
// on only once its record is written.
func auditRefusal(slot Slot, generation uint64, err error) *Refusal {
	if ar, ok := errors.AsType[*audit.Refusal](err); ok {
		return &Refusal{Rule: Rule(ar.Rule), Slot: slot, Phase: PhaseStopped, Generation: generation, Message: ar.Message, err: err}
	}
	return &Refusal{
		Rule: Rule(audit.RuleWriteFailed), Slot: slot, Phase: PhaseStopped, Generation: generation, err: err,
		Message: fmt.Sprintf("the %s VM can't start: its start record wasn't written: %s", slot, BoundText(err.Error())),
	}
}

// resettingRefusal refuses what, an action on slot, while command
// holds its start lock.
func resettingRefusal(slot Slot, what, command string) *Refusal {
	return &Refusal{
		Rule: RuleResetting, Slot: slot, Phase: PhaseStopped,
		Message: fmt.Sprintf("can't %s: %s runs. Try again once it ends", what, command),
	}
}

// isRuleName reports whether s has the form of a rule: 1 to 64 bytes of
// lowercase ASCII letters, digits and hyphens.
func isRuleName(s string) bool {
	if s == "" || len(s) > maxRuleLen {
		return false
	}
	return strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789-") == ""
}

// limitRefusal is the refusal of a start that failed on the
// framework's limit of running VMs. Wraith Box counts only its own VMs,
// so the other one runs outside it. The manager doesn't retry, and
// doesn't stop a VM of its own (S06-07-slot-admission, "Other
// software"). what names the VM that didn't start, such as "the work
// VM".
func limitRefusal(base *Refusal, running []Status, what string) *Refusal {
	ours := "Wraith Box runs no other VM."
	if len(running) > 0 {
		names := make([]string, len(running))
		for i, s := range running {
			names[i] = fmt.Sprintf("the %s VM (%s, generation %d)", s.Slot, s.Phase, s.Generation)
		}
		ours = "Wraith Box runs " + strings.Join(names, " and ") + "."
	}
	r := *base
	r.Rule = RuleLimitOtherSoftware
	r.Running = running
	r.Message = fmt.Sprintf("%s can't start: macOS runs at most two macOS VMs, and a macOS VM outside Wraith Box holds a slot. %s Quit the other VM, then start %s again.",
		what, ours, what)
	return &r
}
