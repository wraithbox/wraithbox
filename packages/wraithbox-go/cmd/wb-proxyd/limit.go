package main

import (
	"context"
	"log/slog"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdlimit"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/vmbundle"
)

// ownDescriptors is the room the bound keeps for wb-proxyd's own
// descriptors beside the start interface and one control message: the
// payload pipes of the control messages its VM workers haven't run yet,
// the resolver's sockets and the Go runtime's own. wb-hostd sends the
// control messages, and it is the trusted core, so the room is a
// margin, not a cap a peer can be charged with.
const ownDescriptors = 64

// decidingDescriptors is what the message a slot's decider took out of
// the queue holds: its stream socket and, while the decider takes it,
// the duplicate net.FileConn makes before the original is closed.
const decidingDescriptors = 2

// slotDescriptors is the most descriptors one VM slot's wb-netd can make
// wb-proxyd hold at once under caps (S07-20-handoff-sockets, "Who a
// failure is charged to"): the slot's hand-off socket,
// handoff.DescriptorsPerStream for each open stream, one for each
// hand-off message read and not yet decided, decidingDescriptors for the
// one being decided, and the descriptors of one
// message the socket's reader is receiving, which Recv closes when it
// refuses the message. A slot has one hand-off socket at a time: a new
// one closes the one before it.
func slotDescriptors(caps handoff.Caps) uint64 {
	n := 1 + handoff.DescriptorsPerStream*caps.Streams + caps.Pending + decidingDescriptors + fdchan.MaxMessageFDs
	if n < 0 {
		return 0
	}
	return uint64(n)
}

// descriptorBound is the descriptor limit wb-proxyd needs: every slot's
// slotDescriptors, the start interface, one control message and
// ownDescriptors. Under it one VM's flood is refused by its own caps and
// can't fill the table, so the control channel and the other VM keep
// the descriptors they need (S07-20-handoff-sockets, "Who a failure is
// charged to"; SEC13-bounded-resources; SEC08-proj-isolation).
func descriptorBound(caps handoff.Caps) uint64 {
	slots := uint64(len(vmbundle.Slots()))
	return slots*slotDescriptors(caps) + accountingFD + 1 + fdchan.MaxMessageFDs + ownDescriptors
}

// raiseLimit raises the soft descriptor limit to descriptorBound with
// the default caps, which are the receiver's. It fails when the hard
// limit is below the bound, and logs the limit it leaves.
func raiseLimit(ctx context.Context, log *slog.Logger) error {
	bound := descriptorBound(handoff.DefaultCaps())
	got, err := fdlimit.Raise(bound)
	if err != nil {
		return err
	}
	log.LogAttrs(ctx, slog.LevelInfo, "wb-proxyd descriptor limit",
		slog.String("rule", ruleDescriptorLimit), slog.String("decision", "allow"),
		slog.Uint64("bound", bound), slog.Uint64("limit", got))
	return nil
}
