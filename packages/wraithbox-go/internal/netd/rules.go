package netd

import (
	"context"
	"log/slog"
	"sync"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/ratelog"
)

// Rule names the rule behind a drop or a reset. It is the "rule"
// attribute of the log record, and the key the drop is counted under.
type Rule string

// The rules of the link endpoint and its filter, in the order of
// S07-02-packet-path, "Link filter" and "Stack".
const (
	// RuleFrameTruncated: a read filled the buffer of MTU + 15 bytes, so
	// the datagram was longer than the largest frame and arrived cut
	// ("Stack").
	RuleFrameTruncated Rule = "frame-truncated"
	// RuleFrameSize: step 1, a frame shorter than 14 or longer than
	// MTU + 14 bytes.
	RuleFrameSize Rule = "frame-size"
	// RuleFrameMAC: step 2, a source MAC other than the guest's, or a
	// destination MAC other than the gateway's or broadcast.
	RuleFrameMAC Rule = "frame-mac"
	// RuleFrameEtherType: step 3, an EtherType other than ARP and IPv4,
	// IPv6 included.
	RuleFrameEtherType Rule = "frame-ethertype"
	// RuleARPForm: step 4, ARP that isn't Ethernet/IPv4, isn't a request
	// or reply, or names a sender other than the guest's MAC and leased
	// address, or a target other than the gateway.
	RuleARPForm Rule = "arp-form"
	// RuleIPv4Form: step 5, an IPv4 header with options, a fragment, or
	// a header that doesn't parse: version, length or checksum.
	RuleIPv4Form Rule = "ipv4-form"
	// RuleIPv4Source: step 5, a source other than the leased address,
	// or 0.0.0.0 on anything but DHCP from port 68 to port 67.
	RuleIPv4Source Rule = "ipv4-source"
	// RuleIPv4Destination: step 5, a destination that is the leased
	// address, or in 0.0.0.0/8 or 127.0.0.0/8.
	RuleIPv4Destination Rule = "ipv4-destination"
	// RuleIPBroadcast: step 6, multicast, or broadcast other than DHCP.
	RuleIPBroadcast Rule = "ip-broadcast"
	// RuleUDPNotDNS: step 6, UDP other than to the gateway's port 53 and
	// other than DHCP from port 68 to port 67 at the gateway or
	// broadcast.
	RuleUDPNotDNS Rule = "udp-not-dns"
	// RuleICMPNotEcho: step 6, ICMP other than an echo request to the
	// gateway.
	RuleICMPNotEcho Rule = "icmp-not-echo"
	// RuleIPProtocol: step 6, an IP protocol other than TCP, UDP and
	// ICMP.
	RuleIPProtocol Rule = "ip-protocol"

	// RuleLinkNotStarted: a frame that arrived before wb-netd's stack
	// started. It is read and dropped unparsed, so a guest that sends
	// before the start can't fill the packet socket ("Packet
	// transport").
	RuleLinkNotStarted Rule = "link-not-started"
	// RuleLinkQueueFull: an outbound frame over the queue's frame or
	// byte cap ("Per-VM caps").
	RuleLinkQueueFull Rule = "link-queue-full"
	// RuleLinkWriteFailed: an outbound frame the transport didn't take,
	// after the retries for a full peer buffer.
	RuleLinkWriteFailed Rule = "link-write-failed"
)

// The rules of the stack, after S07-02-packet-path, "Connections" and
// "Per-VM caps".
const (
	// RuleGatewayPortRefused: TCP to the gateway on a port other than
	// 53, or on port 53 while no DNS-over-TCP server is bound.
	RuleGatewayPortRefused Rule = "gateway-port-refused"
	// RuleSyntheticUnmapped: TCP to a synthetic address while no stream
	// policy is bound, or to one with no live entry in the name mapping.
	RuleSyntheticUnmapped Rule = "synthetic-unmapped"
	// RulePortNotAllowed: TCP to a synthetic address on a port the
	// effective policy doesn't allow for its name.
	RulePortNotAllowed Rule = "port-not-allowed"
	// RuleHandoffUnavailable: TCP to a synthetic address on an allowed
	// port while no stream hand-off is bound.
	RuleHandoffUnavailable Rule = "handoff-unavailable"
	// RuleStreamRefused: the stream policy accepted a connection without
	// a sink, or refused it without a rule.
	RuleStreamRefused Rule = "stream-refused"
	// RuleTCPDestinationRefused: TCP to an address that is neither the
	// gateway nor synthetic.
	RuleTCPDestinationRefused Rule = "tcp-destination-refused"
	// RuleTCPCap: a SYN over the cap of established connections, or a
	// connection reset at its hook's close because the stack couldn't
	// bound how long it would keep the connection's place.
	RuleTCPCap Rule = "tcp-cap"
	// RuleTCPHalfOpenCap: a SYN over the cap of half-open connections.
	RuleTCPHalfOpenCap Rule = "tcp-half-open-cap"
	// RuleTCPHandshakeFailed: an accepted SYN whose handshake didn't
	// complete.
	RuleTCPHandshakeFailed Rule = "tcp-handshake-failed"
	// RuleUDPUnbound: UDP the filter passed to a port nothing is bound
	// to. It is dropped without an ICMP port unreachable.
	RuleUDPUnbound Rule = "udp-unbound"
)

// The rules of the synthetic pool, after S07-03-dns, "Synthetic pool",
// and S07-04-dns-refusals, "Order at arrival". The DNS server refuses a
// name with the rule the pool returns.
const (
	// RuleSyntheticPoolFull: a new name while no address is free.
	RuleSyntheticPoolFull Rule = "synthetic-pool-full"
	// RuleAccountingWriteFailed: an accounting record that failed or
	// took more than 100 ms (S04-08-records-and-bounds).
	RuleAccountingWriteFailed Rule = "accounting-write-failed"
	// RuleHandoffSendFailed: a name report or release that failed or
	// took more than 100 ms (S07-05-stream-hand-off, "Transport").
	RuleHandoffSendFailed Rule = "handoff-send-failed"
	// RuleSyntheticRelease: an entry released, recorded and reported. It
	// is logged, rate-limited, but not refused.
	RuleSyntheticRelease Rule = "synthetic-release"
)

// The rules of the hand-off socket and the control channel, after
// S07-05-stream-hand-off and S04-07-supervision, "New hand-off sockets".
// A stream whose send failed is reset with RuleHandoffSendFailed.
const (
	// RuleHandoffSocketRefused: a hand-off socket from wb-hostd whose
	// descriptor isn't an AF_UNIX SOCK_DGRAM socket, or whose VM or
	// generation isn't wb-netd's own. Its descriptor is closed.
	RuleHandoffSocketRefused Rule = "handoff-socket-refused"
	// RuleHandoffSocketEnded: the hand-off socket closed, failed, or was
	// replaced by a new one. Every stream of it is reset.
	RuleHandoffSocketEnded Rule = "handoff-socket-ended"
	// RuleProxydMessageRefused: a message from wb-proxyd that fails its
	// form check (egressmsg.DecodeProxydMessage) or its version record.
	// wb-netd closes the hand-off socket.
	RuleProxydMessageRefused Rule = "proxyd-message-refused"
	// RuleStreamReset: a stream wb-proxyd reset. The guest gets an RST.
	RuleStreamReset Rule = "stream-reset"
	// RuleStreamResetUnknown: a StreamReset that names no open stream.
	// It is logged and ignored.
	RuleStreamResetUnknown Rule = "stream-reset-unknown"
	// RuleStreamHoldExpired: the hold deadline (handoff.StreamHoldTimeout)
	// passed before wb-proxyd's first byte or a StreamReset on a stream,
	// so wb-netd closes its copy of the end it sent. It is routine on a
	// stream whose client speaks first and is idle, and no fault of
	// wb-proxyd. It is logged, not refused, and the stream goes on.
	RuleStreamHoldExpired Rule = "stream-hold-expired"
	// RuleGuestWriteTimeout: the guest took none of a stream's bytes
	// within handoff.GuestWriteTimeout (SEC13-bounded-resources). The
	// guest gets an RST.
	RuleGuestWriteTimeout Rule = "guest-write-timeout"
	// RuleGuestWriteFailed: a write of a stream's bytes to the guest
	// failed. The guest gets an RST. The guest may have reset the
	// connection itself just before, while wb-netd hadn't read that yet.
	RuleGuestWriteFailed Rule = "guest-write-failed"
	// RuleProxydStreamReadFailed: a read from wb-proxyd's end of a
	// stream failed with an error other than end of file. The guest gets
	// an RST.
	RuleProxydStreamReadFailed Rule = "proxyd-stream-read-failed"
	// RuleControlMessageRefused: a control message from wb-hostd of the
	// wrong form or order, a policy change wb-netd can't apply, or a
	// record on the accounting channel, where wb-hostd sends none after
	// its version record. A refused control message ends the control
	// channel.
	RuleControlMessageRefused Rule = "control-message-refused"
	// RuleActivePeriodStart: wb-hostd's ActivePeriodStart cleared the
	// names that debited the wildcard budget, and their count
	// (S07-03-dns, "Wildcard budget"). It isn't a drop.
	RuleActivePeriodStart Rule = "active-period-start"
)

// The rules of build mode, the build VM's network, after
// S07-18-build-network.
const (
	// RuleBuildEgressRefused: in build mode, a TCP connection the guest
	// opened, reset, or a UDP datagram other than DHCP, dropped. DNS is
	// dropped too ("What the build VM's wb-netd serves").
	RuleBuildEgressRefused Rule = "build-egress-refused"
	// RuleBuildModeRefused: a control message that tried to change the
	// mode, which is fixed for the life of the process: a second start
	// that names a mode, or, in build mode, a hand-off socket, a policy
	// change or an active period start. In build mode the message's
	// descriptor is closed, and the channel goes on. The second start
	// ends the channel, as any second start does ("Build mode").
	RuleBuildModeRefused Rule = "build-mode-refused"
	// RuleBuildConnectRefused: a BuildConnect refused, with the check
	// that failed: mode, vm, generation, running or handed ("The
	// connection"). wb-hostd gets a BuildConnectFailed.
	RuleBuildConnectRefused Rule = "build-connect-refused"
	// RuleBuildConnect: the connection to the guest's port 22 is
	// established. It is recorded before its socket is sent to wb-hostd,
	// and a failed send follows it with control-message-refused. It
	// isn't a drop.
	RuleBuildConnect Rule = "build-connect"
	// RuleBuildConnectTimeout: the connect deadline passed before a
	// connection was established. wb-hostd gets a BuildConnectFailed.
	RuleBuildConnectTimeout Rule = "build-connect-timeout"
)

// The rules of the DNS server, after S07-03-dns and S07-04-dns-refusals.
// Every refusal of a name is held and gets the same bytes, whatever its
// rule. The rule is only logged and counted.
const (
	// RuleDNSMessageForm: a message that isn't one query of class IN with
	// one question, read as S07-03-dns, "Messages" says. It is dropped
	// without an answer.
	RuleDNSMessageForm Rule = "dns-message-form"
	// RuleDNSNameForm: a name that fails the name form rule
	// (internal/dnsname).
	RuleDNSNameForm Rule = dnsname.RuleForm
	// RuleDNSQueryRate: a query over the VM's query rate. It is dropped
	// without an answer and isn't held (S07-04-dns-refusals, "Over the
	// rate").
	RuleDNSQueryRate Rule = "dns-query-rate"
	// RuleDNSHoldFull: a refused query over Caps.HeldQueries. It is
	// dropped without an answer.
	RuleDNSHoldFull Rule = "dns-hold-full"
	// RuleNameNotAllowed: a name the effective policy doesn't allow.
	RuleNameNotAllowed Rule = "name-not-allowed"
	// RuleNameDenied: a name the effective policy denies.
	RuleNameDenied Rule = "name-denied"
	// RuleProfilePartOff: a name whose built-in rules are all in profile
	// parts that are off (S07-04-dns-refusals, "Parts that are off").
	RuleProfilePartOff Rule = "profile-part-off"
	// RuleGuestOSBackground: a name on the guest OS's background list
	// that the policy doesn't allow (S07-04-dns-refusals, "Quiet
	// refusals").
	RuleGuestOSBackground Rule = "guest-os-background"
	// RuleWildcardBudget: a name that would debit the wildcard budget
	// while it is used up.
	RuleWildcardBudget Rule = "wildcard-budget"
	// RuleAuditBudget, RuleAuditBytes and RuleEventChannelBlocked: the
	// host state refusals of S09-11-audit, which refuse new lookups and
	// connections.
	RuleAuditBudget         Rule = "audit-budget"
	RuleAuditBytes          Rule = "audit-bytes"
	RuleEventChannelBlocked Rule = "event-channel-blocked"
	// RuleDNSSendFailed: an answer the socket didn't take.
	RuleDNSSendFailed Rule = "dns-send-failed"

	// The rules an answer that isn't a refusal is logged with
	// (Recorder.Note).
	//
	// RuleDNSLocalAnswer: a name under arpa or local, answered with
	// NXDOMAIN at once (S07-03-dns, "Local answers").
	RuleDNSLocalAnswer Rule = "dns-local-answer"
	// RuleDNSAnswer: an A answer with a synthetic address.
	RuleDNSAnswer Rule = "dns-answer"
	// RuleDNSEmptyAnswer: an empty AAAA, HTTPS or SVCB answer for an
	// allowed name.
	RuleDNSEmptyAnswer Rule = "dns-empty-answer"
	// RuleDNSTypeRefused: another record type for an allowed name,
	// answered with REFUSED at once.
	RuleDNSTypeRefused Rule = "dns-type-refused"
)

// The rules of the DHCP server, after S07-02-packet-path, "Addressing".
// A request dropped with one of the first four gets no answer.
const (
	// RuleDHCPForm: a message that isn't a well-formed DHCP request. It
	// is too short or too long, isn't a BOOTREQUEST for a 6-byte Ethernet
	// address, has no magic cookie, has an option that runs past the
	// message, repeats or is malformed, has no END, uses option overload,
	// or has no message type.
	RuleDHCPForm Rule = "dhcp-form"
	// RuleDHCPMAC: a request whose chaddr isn't the guest's MAC.
	RuleDHCPMAC Rule = "dhcp-mac"
	// RuleDHCPType: a message type the server doesn't answer, such as an
	// OFFER or ACK from the guest.
	RuleDHCPType Rule = "dhcp-type"
	// RuleDHCPDecline: a DHCPDECLINE. Something answered for the guest's
	// address, so it is a finding.
	RuleDHCPDecline Rule = "dhcp-decline"
	// RuleDHCPSendFailed: a reply the stack didn't take.
	RuleDHCPSendFailed Rule = "dhcp-send-failed"

	// The rules a request the server answers or keeps is logged with
	// (Recorder.Note). An INFORM is answered with an ACK, logged as
	// dhcp-inform.
	RuleDHCPOffer   Rule = "dhcp-offer"
	RuleDHCPAck     Rule = "dhcp-ack"
	RuleDHCPNak     Rule = "dhcp-nak"
	RuleDHCPInform  Rule = "dhcp-inform"
	RuleDHCPRelease Rule = "dhcp-release"
)

// Decision is what happened to a frame, connection, query or hand-off
// socket: a drop, a reset sent to its SYN or to a stream, a close of a
// connection whose handshake had finished, a refusal of a DNS query's
// name or of a hand-off socket from wb-hostd, or the close of the
// hand-off socket wb-netd held.
type Decision string

// The decisions a Recorder counts.
const (
	Drop        Decision = "drop"
	Reset       Decision = "reset"
	Close       Decision = "close"
	Refuse      Decision = "refuse"
	CloseSocket Decision = "close-socket"
)

// Events receives every recorded decision (drop, reset, close, refuse
// and close-socket) with its rule, the count of the
// rule so far, and the fields it was logged with (S07-02-packet-path,
// "Events and rate limits"). wb-netd's event channel implements it
// (S04-08-records-and-bounds). It is called on the packet path, so it
// returns at once.
type Events interface {
	Event(d Decision, rule Rule, count uint64, attrs []slog.Attr)
}

// Recorder counts every recorded decision per rule, logs it through a
// ratelog handler, at most one record per rule per window, and passes
// it to Events (S07-02-packet-path, "Events and rate limits",
// SEC10-audit, SEC13-bounded-resources). It is safe for concurrent use.
type Recorder struct {
	log    *slog.Logger
	events Events

	mu     sync.Mutex
	counts map[Rule]uint64
}

// NewRecorder returns a Recorder that logs through log, nil for
// slog.Default, rate-limited per rule, and calls events, which may be
// nil.
func NewRecorder(log *slog.Logger, events Events) *Recorder {
	if log == nil {
		log = slog.Default()
	}
	return &Recorder{log: ratelog.New(log), events: events, counts: map[Rule]uint64{}}
}

// NewRecorderWith is NewRecorder with a logger used as it is, without
// the rate limit, for tests.
func NewRecorderWith(log *slog.Logger, events Events) *Recorder {
	return &Recorder{log: log, events: events, counts: map[Rule]uint64{}}
}

// Record counts one decision (drop, reset, close, refuse or
// close-socket) with its rule, logs it with attrs, and passes it to
// Events.
func (r *Recorder) Record(d Decision, rule Rule, attrs ...slog.Attr) {
	r.mu.Lock()
	r.counts[rule]++
	n := r.counts[rule]
	r.mu.Unlock()
	all := append([]slog.Attr{
		slog.String("decision", string(d)),
		slog.String("rule", string(rule)),
		slog.Uint64("count", n),
	}, attrs...)
	r.log.LogAttrs(context.Background(), slog.LevelInfo, "netd "+string(d), all...)
	if r.events != nil {
		r.events.Event(d, rule, n, attrs)
	}
}

// Note logs an event that is neither a drop nor a reset, such as a DHCP
// request the server answered, with its rule. It is counted, and logged
// at most once per rule per window like Record (S07-02-packet-path,
// "Events and rate limits"), but not passed to Events.
func (r *Recorder) Note(rule Rule, attrs ...slog.Attr) {
	r.mu.Lock()
	r.counts[rule]++
	n := r.counts[rule]
	r.mu.Unlock()
	all := append([]slog.Attr{
		slog.String("rule", string(rule)),
		slog.Uint64("count", n),
	}, attrs...)
	r.log.LogAttrs(context.Background(), slog.LevelInfo, "netd "+string(rule), all...)
}

// Count returns how many drops, resets and notes of a rule were
// recorded.
func (r *Recorder) Count(rule Rule) uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.counts[rule]
}
