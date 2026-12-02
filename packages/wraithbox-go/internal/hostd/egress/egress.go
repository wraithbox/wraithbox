// Package egress is wb-hostd's side of the egress daemons' channels:
// the accounting records it reads from wb-netd and wb-proxyd and the
// name mapping it keeps from them (S04-08-records-and-bounds,
// "Accounting and event channels"; S04-07-supervision, "The kept name
// mapping"), and its end of wb-proxyd's control channel, where it sets
// up each VM's hand-off socket, keeps its state, reads wb-proxyd's
// notices and runs the end exchange (S07-05-stream-hand-off, "One
// hand-off socket per VM"; S07-20-handoff-sockets; S07-21-vm-end).
//
// Both daemons read guest-shaped input, so every record and message
// they send is treated as adversarial (SEC08-proj-isolation,
// SEC13-bounded-resources). What wb-hostd refuses is a crash of the
// sender: it is logged with its rule and check, and the sender is ended
// through its Ender, which also stops the VMs it serves. Nothing from a
// refused record is kept.
package egress

import (
	"syscall"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

// The rules of this package's log records.
const (
	// RuleRecordMalformed: an accounting record that isn't a mapping
	// entry failed a check, or the channel refused a datagram. It ends
	// the sender (S04-08-records-and-bounds, "Accounting and event
	// channels"; S07-06-name-mapping, "Kept by wb-hostd").
	RuleRecordMalformed = "accounting-record-malformed"
	// RuleEntryInvalid: a mapping entry failed a check
	// (S04-08-records-and-bounds, "Mapping entries are checked";
	// S07-06-name-mapping, "Kept by wb-hostd"). It ends the wb-netd that
	// sent it. Its log records are rate-limited.
	RuleEntryInvalid = "mapping-entry-invalid"
	// RuleReleaseUnheld: a release for an address the kept mapping
	// doesn't hold, logged and ignored (S07-06-name-mapping, "Kept by
	// wb-hostd"). Its log records are rate-limited.
	RuleReleaseUnheld = "mapping-release-unheld"
	// RuleAccountingFailed: reading an accounting channel failed with an
	// error that is neither a refusal nor the sender's exit, or the
	// version record couldn't be sent. It ends the sender.
	RuleAccountingFailed = "accounting-channel-failed"
	// RuleSenderGone: the sender of an accounting channel exited or
	// closed its end, and the reader read what was queued and stopped.
	// After the exit it reads at most DrainMax records, and leaves the
	// rest unread (S07-06-name-mapping, "Kept by wb-hostd").
	RuleSenderGone = "accounting-sender-gone"
	// RuleControlRefused: wb-hostd refused a message from wb-proxyd on
	// its control channel. It ends wb-proxyd (S04-architecture, "Control
	// channels").
	RuleControlRefused = "control-message-refused"
	// RuleControlFailed: a send, a read or a payload write on wb-proxyd's
	// control channel failed. It ends wb-proxyd.
	RuleControlFailed = "control-channel-failed"
	// RuleSetupFailed: a hand-off socket's setup failed: a message to
	// wb-proxyd or wb-netd couldn't be sent, an acknowledgment didn't
	// come within its deadline, or the socket closed before it served. A
	// start fails. A Handoff that fails closes both ends of the new
	// hand-off socket (S07-20-handoff-sockets, "States").
	RuleSetupFailed = "proxyd-setup-failed"
	// RuleNoticeStale: a HandoffSocketAck, HandoffSocketHeld or
	// HandoffSocketClosed for a socket in a final state. It is logged,
	// rate-limited per VM, and ignored (S07-20-handoff-sockets, "Notices
	// for another socket").
	RuleNoticeStale = "handoff-notice-stale"
	// RuleNetdEnded: a failure on a running VM's hand-off socket charged
	// to wb-netd, a HandoffSocketClosed rule or held-timeout, ended the
	// wb-netd the socket was given to (S07-20-handoff-sockets, "Who a
	// failure is charged to").
	RuleNetdEnded = "handoff-netd-ended"
	// RuleProxydEnded: a failure on a running VM's hand-off socket
	// charged to wb-proxyd, a HandoffSocketClosed rule or ack-timeout,
	// ended wb-proxyd (S07-20-handoff-sockets, "Who a failure is charged
	// to").
	RuleProxydEnded = "handoff-proxyd-ended"
	// RuleEndTimeout: wb-proxyd didn't answer a HandoffSocketEnd within
	// AckTimeout. It ends wb-proxyd (S07-21-vm-end, "Deadline").
	RuleEndTimeout = "handoff-end-timeout"
	// RuleNoStopEnd: a VM's stop end wasn't sent to a wb-proxyd that was
	// given no socket of the generation. It is logged only
	// (S07-21-vm-end, "When `wb-proxyd` exits").
	RuleNoStopEnd = "handoff-stop-end-skipped"
	// RuleNameUnserved: a wb-proxyd wildcard name for a VM that is
	// stopped, or whose hand-off socket wb-proxyd hasn't acknowledged
	// since its start. It is logged, rate-limited, and kept, or dropped
	// after a start that cleared the VM's state (S07-06-name-mapping,
	// "Kept by wb-hostd").
	RuleNameUnserved = "proxyd-name-unserved"
)

// The checks this package adds to those of egressmsg.
const (
	// CheckVMNotServed: a record for a VM slot wb-hostd never started.
	CheckVMNotServed = "vm-not-served"
	// CheckEntryCount: a new mapping entry past the bound on live
	// entries per VM, egressmsg.MaxEntries.
	CheckEntryCount = "entry-count"
	// CheckMappingConflict: a mapping entry whose address the kept
	// mapping holds for another name, or whose name it holds at another
	// address. wb-netd's pool releases an address before it gives it out
	// again.
	CheckMappingConflict = "mapping-conflict"
	// CheckWildcardCount: a new wildcard debit or wb-proxyd wildcard name
	// past egressmsg.MaxWildcardNames for the VM.
	CheckWildcardCount = "wildcard-count"
	// CheckDescriptor: a version record with a descriptor.
	CheckDescriptor = "descriptor"
)

// Ender ends a daemon: wb-hostd's supervisor stops the process, stops
// the VMs it serves, and applies its restart rules (S04-07-supervision;
// the restarts are #480).
type Ender interface {
	End(rule string)
}

// Conn is a channel to wb-netd or wb-proxyd: an *fdchan.Channel, or a
// fake in tests.
type Conn interface {
	Send(record []byte, fd syscall.Conn) error
	Recv() (*fdchan.Message, error)
	SetReadDeadline(t time.Time) error
	Close() error
}

// AccountingConn is the reader's end of an accounting channel: a Conn
// that can also take a queued message without waiting. TryRecv returns
// fdchan.ErrNoMessage when none is queued.
type AccountingConn interface {
	Conn
	TryRecv() (*fdchan.Message, error)
}
