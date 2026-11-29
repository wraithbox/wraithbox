// C11-host-daemons, "VMService": the provisioning start, with a fake
// engine. A Start with `provisioning` set runs ProvisioningCheck first, so
// every slot but `build` refuses it with vmd-provisioning-refused before
// the engine gets a request. The build slot reads the password from its
// pipe, hands it to the engine, and wipes it after the start. The pipe is
// closed once the first Start returns, read or not (S04-10-vmd-install,
// "The build bundle", "The build password pipe"; SEC12-least-privilege).
import GRPCCore
import Testing
import WraithBoxRPC
import WraithBoxVM

@testable import WraithBoxVMD

/// Calls Start with `provisioning` set, and returns the refusal's code and
/// rule, both nil when the start succeeded.
private func provisioningStart(
    _ fixture: ServiceFixture, generation: UInt64 = 1, cpuCount: UInt32 = 4
)
    async -> (RPCError.Code?, String?)
{
    var request = startRequest(generation: generation, cpuCount: cpuCount)
    request.provisioning = true
    return await refusal {
        try await fixture.withClient { client in
            _ = try await client.start(request)
        }
    }
}

@Suite("Provisioning start")
struct ProvisioningStartTests {
    @Test(
        "a Start with provisioning outside the build slot is refused with vmd-provisioning-refused",
        arguments: [VMSlot.work, .isolated, .layer])
    func refusedSlot(slot: VMSlot) async throws {
        let fixture = try await ServiceFixture(slot: slot)
        let (code, reason) = await provisioningStart(fixture)
        #expect(code == .permissionDenied)
        #expect(reason == "vmd-provisioning-refused")
        #expect(fixture.recorded.rules == ["vmd-provisioning-refused", "vmd-provisioning-refused"])
        let refused = fixture.recorded.events("provisioning-refused")
        #expect(refused.first?["slot"] as? String == slot.rawValue)
        #expect(fixture.recorded.events("provisioning-accepted").isEmpty)
        #expect(await fixture.engine.requests.isEmpty)
    }

    @Test("the build slot starts with the password from its pipe and wipes it after the start")
    func buildProvisions() async throws {
        let fixture = try await ServiceFixture(slot: .build)
        let (code, reason) = await provisioningStart(fixture)
        #expect(code == nil)
        #expect(reason == nil)
        #expect(fixture.recorded.rules.isEmpty)
        #expect(
            fixture.recorded.events("provisioning-accepted").first?["slot"] as? String == "build")
        #expect(fixture.recorded.events("provisioning-password-read").count == 1)
        let machine = try #require(await fixture.engine.machines.first)
        #expect(await machine.provisionings == [ServiceFixture.password])
        #expect(await machine.lastPasswordCount == 0)
        // SEC04-no-guest-secrets: the password is in no log line.
        #expect(!fixture.recorded.lines.contains { $0.contains(ServiceFixture.password) })
    }

    @Test("a provisioning start the framework fails still wipes the password")
    func wipedOnStartFailure() async throws {
        let fixture = try await ServiceFixture(slot: .build)
        await MainActor.run {
            fixture.engine.startFailure = VMFailure(description: "start failed")
        }
        let (_, reason) = await provisioningStart(fixture)
        #expect(reason == "vm-start-failed")
        let machine = try #require(await fixture.engine.machines.first)
        #expect(await machine.provisionings == [ServiceFixture.password])
        #expect(await machine.lastPasswordCount == 0)
    }

    @Test("a build slot Start without provisioning sets no options and closes the pipe unread")
    func buildWithoutProvisioning() async throws {
        let fixture = try await ServiceFixture(slot: .build)
        try await fixture.withClient { client in
            _ = try await client.start(startRequest(generation: 1))
        }
        let machine = try #require(await fixture.engine.machines.first)
        #expect(await machine.provisionings == [nil])
        #expect(fixture.recorded.events("provisioning-pipe-closed-unread").count == 1)
        #expect(fixture.recorded.events("provisioning-password-read").isEmpty)

        await machine.guestStopped()
        let (code, reason) = await provisioningStart(fixture, generation: 2)
        #expect(code == .failedPrecondition)
        #expect(reason == "vmd-provisioning-password-invalid")
        #expect(await fixture.engine.requests.count == 1)
    }

    @Test("a second provisioning start in the build slot is refused: the pipe was read")
    func secondProvisioning() async throws {
        let fixture = try await ServiceFixture(slot: .build)
        #expect(await provisioningStart(fixture).1 == nil)
        await fixture.engine.machines.first?.guestStopped()
        let (_, reason) = await provisioningStart(fixture, generation: 2)
        #expect(reason == "vmd-provisioning-password-invalid")
        #expect(await fixture.engine.requests.count == 1)
    }

    @Test(
        "a bad build password is refused with vmd-provisioning-password-invalid before the engine",
        arguments: ["", "two\nlines"])
    func badPassword(password: String) async throws {
        let fixture = try await ServiceFixture(slot: .build, password: password)
        let (code, reason) = await provisioningStart(fixture)
        #expect(code == .failedPrecondition)
        #expect(reason == "vmd-provisioning-password-invalid")
        #expect(await fixture.engine.requests.isEmpty)
    }

    @Test("a provisioning start refused before the read closes the pipe unread")
    func refusedBeforeRead() async throws {
        let fixture = try await ServiceFixture(slot: .build)
        let (_, reason) = await provisioningStart(fixture, cpuCount: 0)
        #expect(reason == "vm-resources")
        #expect(fixture.recorded.events("provisioning-password-read").isEmpty)
        #expect(fixture.recorded.events("provisioning-pipe-closed-unread").count == 1)
        let (_, again) = await provisioningStart(fixture, generation: 2)
        #expect(again == "vmd-provisioning-password-invalid")
        #expect(await fixture.engine.requests.isEmpty)
    }
}
