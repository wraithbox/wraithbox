// C11-host-daemons, "Hand-off acknowledgment": wb-vmd's acknowledgment
// reader skips a failed receive and reads on, and ends only as
// S04-12-descriptor-passing ("Acknowledgments are input") says: wb-hostd
// closed its end, control data was cut off, or a run of failed receives
// in a row reached HandoffKeeper.maxFailedReceives (I751).
import Darwin
import Testing
import WraithBoxRPC

@testable import WraithBoxVMD

/// What the keeper's receives return: the scripted results first, then
/// `thereafter` for every receive when it is set, or else the channel's
/// own receive.
@MainActor
final class ReceiveScript {
    var next: [HandoffChannel.Received] = []
    var thereafter: HandoffChannel.Received?
    /// How many receives the keeper made.
    private(set) var calls = 0

    func receive(_ channel: HandoffChannel) -> HandoffChannel.Received {
        calls += 1
        if !next.isEmpty {
            return next.removeFirst()
        }
        return thereafter ?? channel.receive()
    }
}

/// A HandoffKeeper on a real hand-off socketpair whose receives a test
/// scripts.
@MainActor
final class ScriptedKeeper {
    let recorded = RecordedLog()
    let script = ReceiveScript()
    let keeper: HandoffKeeper
    /// wb-hostd's end of the channel.
    let host: Int32
    /// How many kept copies the keeper closed.
    private(set) var closes = 0
    private var hostClosed = false

    init(deadline: Duration = HandoffKeeper.defaultDeadline) throws {
        let pair = try makeSocketPair(SOCK_DGRAM)
        host = pair.1
        let channel = HandoffChannel(fd: pair.0)
        let script = script
        keeper = HandoffKeeper(channel: channel, log: recorded.log, deadline: deadline) {
            script.receive(channel)
        }
    }

    isolated deinit {
        keeper.close()
        if !hostClosed {
            close(host)
        }
    }

    /// Sends a connection record for request 7 of generation 1, which the
    /// keeper then keeps, and reads it at wb-hostd's end.
    func keepOne() throws {
        let pair = try makeSocketPair(SOCK_STREAM)
        var message = Wraithbox_Vmd_V1_HandoffMessage()
        message.kind = .connection
        message.requestID = 7
        message.generation = 1
        let failure = keeper.send(message, descriptor: pair.0) { [weak self] in
            close(pair.0)
            self?.closes += 1
        }
        #expect(failure == nil)
        let received = try #require(receiveHandoff(host))
        closeAll(received.descriptors + [pair.1])
    }

    /// Closes wb-hostd's end.
    func closeHost() {
        close(host)
        hostClosed = true
    }

    /// The details of the handoff-ack-channel-ended lines.
    var endings: [String] {
        recorded.events("handoff-ack-channel-ended").compactMap { $0["detail"] as? String }
    }
}

@Suite("Hand-off acknowledgment reader")
@MainActor
struct HandoffReaderTests {
    static let failure = HandoffChannel.Received.failed("recvmsg: Input/output error")

    @Test("a failed receive is logged and skipped, and the next acknowledgment releases its copy")
    func failedThenAck() async throws {
        let fixture = try ScriptedKeeper()
        try fixture.keepOne()
        fixture.script.next = [Self.failure]
        sendRecord(fixture.host, try ackRecord { _ in })
        #expect(
            try await closeShows { fixture.closes == 1 },
            "the acknowledgment after the failed receive did not release the copy within 2 s")
        #expect(fixture.keeper.keptCount == 0)
        let failed = fixture.recorded.events("handoff-ack-receive-failed")
        #expect(failed.count == 1)
        #expect(failed.first?["rule"] as? String == HandoffAckRule.receiveFailed.rawValue)
        #expect(failed.first?["detail"] as? String == "recvmsg: Input/output error")
        #expect(failed.first?["in_a_row"] as? Int == 1)
        #expect(fixture.endings.isEmpty)
    }

    @Test("a receive that succeeds resets the count of failed receives in a row")
    func successResets() async throws {
        let fixture = try ScriptedKeeper()
        let shortOfBound = HandoffKeeper.maxFailedReceives - 1
        for round in 1...2 {
            try fixture.keepOne()
            fixture.script.next = Array(repeating: Self.failure, count: shortOfBound)
            sendRecord(fixture.host, try ackRecord { _ in })
            #expect(
                try await closeShows { fixture.closes == round },
                "round \(round): the acknowledgment did not release the copy within 2 s")
        }
        let failed = fixture.recorded.events("handoff-ack-receive-failed")
        #expect(failed.count == 2 * shortOfBound)
        #expect(failed.last?["in_a_row"] as? Int == shortOfBound)
        #expect(fixture.endings.isEmpty)
    }

    @Test("a run of failed receives that reaches the bound ends the reader")
    func boundEnds() async throws {
        let fixture = try ScriptedKeeper(deadline: .milliseconds(200))
        try fixture.keepOne()
        fixture.script.thereafter = Self.failure
        // A record wakes the reader. It is never read.
        sendRecord(fixture.host, try ackRecord { _ in })
        #expect(
            try await closeShows { !fixture.endings.isEmpty },
            "no handoff-ack-channel-ended within 2 s")
        let bound = HandoffKeeper.maxFailedReceives
        #expect(
            fixture.endings == [
                "\(bound) receives in a row failed, the last recvmsg: Input/output error"
            ])
        #expect(fixture.recorded.events("handoff-ack-receive-failed").count == bound - 1)
        #expect(fixture.script.calls == bound)
        let ended = try #require(fixture.recorded.events("handoff-ack-channel-ended").first)
        #expect(ended["kept"] as? Int == 1)
        #expect(
            try await closeShows { fixture.closes == 1 },
            "the deadline did not close the kept copy within 2 s")
        #expect(fixture.recorded.events("handoff-ack-timeout").count == 1)
    }

    @Test("a record with cut control data ends the reader")
    func cutEnds() async throws {
        let fixture = try ScriptedKeeper(deadline: .milliseconds(200))
        try fixture.keepOne()
        fixture.script.next = [.ended("control data truncated")]
        // The acknowledgment wakes the reader, which ends on the cut
        // record before it reads the acknowledgment.
        sendRecord(fixture.host, try ackRecord { _ in })
        #expect(
            try await closeShows { !fixture.endings.isEmpty },
            "no handoff-ack-channel-ended within 2 s")
        #expect(fixture.endings == ["control data truncated"])
        #expect(fixture.script.calls == 1)
        #expect(fixture.closes == 0)
        #expect(
            try await closeShows { fixture.closes == 1 },
            "the deadline did not close the kept copy within 2 s")
        #expect(fixture.recorded.events("handoff-ack-timeout").count == 1)
        #expect(fixture.recorded.events("handoff-ack-receive-failed").isEmpty)
    }

    @Test("a receive that fails because wb-hostd closed its end ends the reader at once")
    func closedPeerEnds() async throws {
        let fixture = try ScriptedKeeper(deadline: .milliseconds(200))
        try fixture.keepOne()
        // A record for nothing kept wakes the reader, and the close comes
        // before the keeper drains it: darwin doesn't wake a read source
        // for the close of a datagram peer alone. The receive after the
        // record then fails.
        sendRecord(fixture.host, try ackRecord { $0.generation = 2 })
        fixture.closeHost()
        #expect(
            try await closeShows { !fixture.endings.isEmpty },
            "no handoff-ack-channel-ended within 2 s")
        #expect(fixture.endings.count == 1)
        #expect(fixture.endings.first?.hasPrefix("wb-hostd closed its end, recvmsg: ") == true)
        #expect(fixture.recorded.events("handoff-ack-receive-failed").isEmpty)
        #expect(
            try await closeShows { fixture.closes == 1 },
            "the deadline did not close the kept copy within 2 s")
    }
}
