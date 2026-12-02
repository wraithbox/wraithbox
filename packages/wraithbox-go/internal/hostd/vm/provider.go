package vm

import (
	"context"
	"net"

	vmdv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/vmd/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/datadisk"
)

// Provider starts one Instance for each VM run. On macOS each Instance
// is a new wb-vmd with a new hand-off socketpair (S04-04-vm-processes,
// "One `wb-vmd` per VM"). The interface is wb-hostd's, not
// internal/platform's: the platform boundary is wb-vmd's gRPC contract,
// proto/wraithbox/vmd/v1 (S12-01-platform-interfaces, "VM provider").
type Provider interface {
	// Open starts a new instance for slot, for the run of generation. The
	// slot is the only thing wb-vmd is given: on macOS it becomes the
	// instance's WB_VMD_SLOT, and the bundle path follows from it there
	// (S04-04-vm-processes, "The slot"). No request names a path, a slot
	// or a device. The generation stays on the host: it names the
	// instance's gRPC socket, so no two runs share one. The manager
	// passes a ctx that is never cancelled, so an instance may keep it for
	// its life, which ends at Close. The manager bounds its own wait for
	// Open, and closes an instance that opens after that wait ended.
	Open(ctx context.Context, slot Slot, generation uint64) (Instance, error)
}

// Instance is one VM run: one wb-vmd, and the VM of one generation.
// Every method but Close and States is a VMService call of the same
// name. A refusal of wb-vmd is a *ProviderRefusal.
type Instance interface {
	// Start boots the VM, and returns once it has started, with the host
	// end of the VM's packet transport, which wb-vmd handed off before
	// the VM started (S07-02-packet-path, "Packet transport"). A start
	// the framework failed returns a *ProviderRefusal whose VMError holds
	// the framework's error, from the state wb-vmd published with it.
	Start(ctx context.Context, req *vmdv1.StartRequest) (PacketTransport, error)
	// Stop asks for a stop in req's mode. It returns without waiting for
	// the VM to stop: States says when it has.
	Stop(ctx context.Context, req *vmdv1.StopRequest) error
	// States sends the current state, then each change, as WatchState
	// does. It is closed when the instance ends: a wb-vmd that exits
	// means its VM stopped (S04-07-supervision, "`wb-vmd` and
	// `wb-vmd-install`"). The manager reads it until it is closed, Close
	// included.
	States() <-chan *vmdv1.VMState
	// ConnectGuest opens a connection to port in the guest of
	// generation, and returns the handed-off descriptor as a net.Conn.
	ConnectGuest(ctx context.Context, generation uint64, port uint32) (net.Conn, error)
	// Close ends the instance: on macOS it closes wb-vmd's lifeline,
	// which stops the VM at once, and waits for wb-vmd to exit. It is
	// safe to call more than once.
	Close() error
}

// PacketTransport is the host end of a VM's packet transport. The
// manager holds it for the run and closes it when the run ends. It has
// no read or write method: nothing in wb-hostd reads the guest's frames.
// The descriptor is for the VM's wb-netd (S04-07-supervision, "A new
// `wb-netd`"). *vmhandoff.Transport implements it.
type PacketTransport interface {
	Close() error
}

// Network starts each run's wb-netd on the run's packet transport
// (S04-09-netd-start). internal/hostd/netdproc
// implements it.
type Network interface {
	// Prepare checks the guest's MAC address mac and loads the policy of
	// slot's run of generation. The manager calls it before the
	// provider's start, so no packet transport is held unread while the
	// policy is read (S04-09-netd-start, "The held transport"). A failed
	// prepare returns an error, and the VM doesn't start.
	Prepare(ctx context.Context, slot Slot, generation uint64, mac []byte) (NetworkStart, error)
}

// NetworkStart is a prepared start of one run's wb-netd.
type NetworkStart interface {
	// Start starts the wb-netd on t and returns once wb-netd acknowledged
	// its first policy. The transport stays the manager's: it closes it
	// after the NetworkRun's Stop. A failed start returns an error, and
	// has ended the wb-netd it started.
	Start(ctx context.Context, t PacketTransport) (NetworkRun, error)
}

// NetworkRun is one run's wb-netd.
type NetworkRun interface {
	// Exited is closed when wb-netd exits, for any reason.
	Exited() <-chan struct{}
	// NewActivePeriod tells wb-netd that the VM's new active period
	// began, so it clears its wildcard debits (S07-03-dns, "Wildcard
	// budget"). It returns once the message is sent: wb-netd doesn't
	// acknowledge it. A send that fails ends wb-netd, unless Stop began.
	NewActivePeriod() error
	// Stop closes wb-netd's control channel, waits for it to exit, reads
	// what is left in its accounting and event channels, and returns the
	// runs it left open, for the VM's stop record (S09-11-audit, "Runs
	// with a count"). It is called once.
	Stop() []audit.OpenRun
}

// ProviderRefusal is a refusal of the provider: wb-vmd's rule, from the
// google.rpc.ErrorInfo reason of its gRPC error (proto/wraithbox/vmd/v1).
// Every field is data a possibly compromised wb-vmd chose.
type ProviderRefusal struct {
	Rule   string
	Detail string
	// VMError is the framework error behind a failed start, nil when
	// there is none.
	VMError *vmdv1.VMError
}

func (p *ProviderRefusal) Error() string { return p.Rule + ": " + p.Detail }

// Cloner makes the VM bundle's copy of the guest tools disk
// (S06-12-guest-agent, "Guest tools disk"). On macOS it is an APFS
// clone, clonefile(2).
type Cloner interface {
	// Clone creates dst as a copy of src. It creates dst exclusively: it
	// fails when anything is at dst, a symbolic link included, and never
	// follows one there. It doesn't follow a symbolic link at src.
	// clonefile(2) with CLONE_NOFOLLOW does both. After a failure it may
	// leave a partial dst, which the caller deletes.
	Clone(src, dst string) error
}

// DataDisks is the data disk side of each VM. *datadisk.Manager
// implements it (S06-13-data-disk-format). Each method takes the slot's name, work
// or isolated, and returns a *datadisk.Refusal for a refusal.
type DataDisks interface {
	// Prepare runs the checks before a start, and makes a new disk when
	// the slot has none.
	Prepare(ctx context.Context, slot string) error
	// Started records that the VM started with its disk.
	Started(ctx context.Context, slot string) error
	// Reset replaces the slot's disk. The manager holds the slot's start
	// lock while it runs.
	Reset(ctx context.Context, slot string) (datadisk.ResetResult, error)
}

// Audit is the audit writer as the manager sees it. *audit.Writer
// implements it (S09-11-audit). The manager never sees the file.
type Audit interface {
	// Record queues a record and returns at once. The manager calls it
	// while it holds its lock, so that a run's stop record is accepted
	// before the run can end (I983). The lock order is the manager's lock,
	// then the writer's: Record must not call the manager, and the writer
	// calls ForceStop without its own lock held.
	Record(r audit.Record)
	// Write queues a record and returns once it is written, or the
	// writer's refusal.
	Write(ctx context.Context, r audit.Record) error
	// CanStart returns an *audit.Refusal when slot's VM may not start
	// (S09-11-audit, "Free space and failed writes").
	CanStart(slot string) error
}

// Generations hands out VM generations. *state.DB implements it: each
// call commits the next generation of the slot before it returns, from
// 1 up, so a generation is never used twice, across restarts of
// wb-hostd too (S04-02-vm-provider, "Restore").
type Generations interface {
	NextGeneration(ctx context.Context, slot string) (uint64, error)
}

// MACAddresses hands out the MAC address of each slot's network device.
// *state.DB implements it: a slot's first call makes a random, locally
// administered unicast address and records it, and later calls return
// the same one, across restarts of wb-hostd too
// (S06-06-devices-and-warm-start, "MAC address").
type MACAddresses interface {
	MACAddress(ctx context.Context, slot string) ([]byte, error)
}
