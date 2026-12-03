// C11-host-daemons, "Layer slot": the layer slot of wb-vmd-layer. It
// resolves to the build bundle with no restore image, its profile is the
// session VMs' profile with no install rule, a start that names a MAC
// address is refused before any device exists, and its VM has no network
// device (S04-04-vm-processes, "`wb-vmd-layer`"; SEC05-default-deny,
// SEC08-proj-isolation, SEC12-least-privilege).
import Darwin
import Foundation
import GRPCCore
import Testing
import WraithBoxRPC
import WraithBoxVM

@testable import WraithBoxVMD

/// The lines of a profile that hold a rule, without comments and blank
/// lines, so two profiles compare by their rules alone.
private func ruleLines(_ profile: String) -> [String] {
    profile.split(separator: "\n").compactMap { line in
        let text = line.trimmingCharacters(in: .whitespaces)
        return text.isEmpty || text.hasPrefix(";") ? nil : text
    }
}

@Suite("Layer slot")
struct LayerSlotTests {
    @Test("the layer slot resolves to the build bundle under the real <data>, no restore image")
    func resolves() throws {
        let fixture = try BundleFixture(slot: .layer, files: [])
        let resolved = try SlotResolution.resolve(slotValue: "layer", home: fixture.home.path)
        #expect(resolved.slot == .layer)
        let realData = try #require(realPath(HostPaths.data(home: fixture.home.path)))
        #expect(resolved.realBundle == realData + "/images/macos-build.noindex")
        #expect(resolved.realBundle == fixture.path)
        #expect(resolved.realRestoreImage == nil)
    }

    @Test("a layer bundle linked to the work bundle is refused with vmd-slot-bundle-mismatch")
    func linkedToOtherSlot() throws {
        let work = try BundleFixture(slot: .work, files: [])
        let data = HostPaths.data(home: work.home.path)
        try FileManager.default.createDirectory(
            atPath: data + "/images", withIntermediateDirectories: true)
        try FileManager.default.createSymbolicLink(
            atPath: data + "/" + HostPaths.bundle(of: .layer), withDestinationPath: work.path)
        try expectRefusal(.slotBundleMismatch) {
            try SlotResolution.resolve(slotValue: "layer", home: work.home.path)
        }
    }

    @Test("the layer profile has the session profile's rules and no other")
    func profileRules() {
        let layer = ruleLines(Confinement.profile(for: .layer))
        for slot in [VMSlot.work, .isolated] {
            #expect(layer == ruleLines(Confinement.profile(for: slot)))
        }
        // The comparison would pass on two empty texts.
        #expect(layer.contains(#"(allow file-read* file-write* (subpath (param "BUNDLE")))"#))
        // The install rules name the restore image or the installation
        // service (BuildSlotTests), and the layer profile names neither.
        #expect(!layer.contains { $0.contains("IPSW") || $0.contains("Installation") })
    }

    @Test("the layer slot confines itself with BUNDLE and CACHE only")
    func parameters() throws {
        let layer = ResolvedSlot(
            slot: .layer, bundlePath: "/b", realBundle: "/b", realRestoreImage: "/r.ipsw")
        let values = try Confinement.parameters(layer, cache: "/c")
        #expect(values.map(\.0) == ["BUNDLE", "CACHE"])
        #expect(values.map(\.1) == ["/b", "/c"])
    }

    // The test process can't confine itself, and Swift refuses fork, so
    // sandbox-exec applies the layer profile with the layer slot's
    // parameters, then tries to start a program. The profile denies
    // that, as it denies every operation it doesn't allow. This test
    // doesn't cover the probe a running wb-vmd-layer makes on itself after
    // it confines itself (S04-03-self-sandboxing).
    @Test("confined by the layer profile, a process is denied what the profile doesn't allow")
    func confinedDenies() throws {
        let fixture = try BundleFixture(slot: .layer, files: [])
        let resolved = try SlotResolution.resolve(slotValue: "layer", home: fixture.home.path)
        let cache = try SlotResolution.cacheDirectory()
        let definitions = try Confinement.parameters(resolved, cache: cache).flatMap {
            ["-D", "\($0.0)=\($0.1)"]
        }
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/usr/bin/sandbox-exec")
        process.arguments =
            ["-p", Confinement.profile(for: .layer)] + definitions + ["/usr/bin/true"]
        let errors = Pipe()
        process.standardError = errors
        try process.run()
        let output = errors.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit()
        let text = String(decoding: output, as: UTF8.self)
        // 71 is EX_OSERR: the profile compiled with these parameters and
        // was applied, and then execvp failed with EPERM. A profile that
        // doesn't compile exits 65 instead. A failed sandbox_apply also
        // exits 71, so the message must name execvp and not sandbox_apply.
        #expect(process.terminationStatus == 71, "sandbox-exec: \(text)")
        #expect(text.contains("execvp()"), "sandbox-exec: \(text)")
        #expect(!text.contains("sandbox_apply"), "sandbox-exec: \(text)")
        #expect(text.contains("Operation not permitted"), "sandbox-exec: \(text)")
    }
}

@Suite("Layer slot start")
struct LayerStartTests {
    @Test("a layer start with a MAC is refused with vmd-layer-network-refused before any device")
    func macRefused() async throws {
        let fixture = try await ServiceFixture(slot: .layer)
        let (code, reason) = await refusal {
            try await fixture.withClient { client in
                _ = try await client.start(startRequest(generation: 1))
            }
        }
        #expect(code == .permissionDenied)
        #expect(reason == "vmd-layer-network-refused")
        #expect(fixture.recorded.rules == ["vmd-layer-network-refused"])
        #expect(fixture.recorded.events("vm-devices").isEmpty)
        #expect(fixture.recorded.events("network-transport-passed").isEmpty)
        #expect(await fixture.engine.requests.isEmpty)
        #expect(await fixture.supervisor.status.state == .stopped)
        #expect(receiveHandoff(fixture.handoff.host) == nil)
    }

    @Test("an invalid MAC address in the layer slot is refused with vmd-layer-network-refused too")
    func invalidMACRefused() async throws {
        let fixture = try await ServiceFixture(slot: .layer)
        let (_, reason) = await refusal {
            try await fixture.withClient { client in
                _ = try await client.start(startRequest(generation: 1, mac: [0x01]))
            }
        }
        #expect(reason == "vmd-layer-network-refused")
        #expect(await fixture.engine.requests.isEmpty)
    }

    @Test("a layer start without a MAC address boots a set with no network device")
    func bootsWithoutNetwork() async throws {
        let fixture = try await ServiceFixture(slot: .layer)
        let (code, reason) = await refusal {
            try await fixture.withClient { client in
                _ = try await client.start(startRequest(generation: 1, mac: []))
            }
        }
        #expect(code == nil)
        #expect(reason == nil)
        #expect(fixture.recorded.rules.isEmpty)
        let request = try #require(await fixture.engine.requests.first)
        #expect(
            request.description
                == VMDescription.fixedSet(bundlePath: fixture.bundlePath, slot: .layer))
        #expect(request.networks == 0)
        #expect(request.networkDescriptor == nil)
        #expect(await fixture.engine.networkEnds.isEmpty)
        // DeviceSetCheck ran on the set and passed it.
        let checks = fixture.recorded.events("device-set-check").compactMap {
            $0["detail"] as? String
        }
        #expect(checks.contains { $0.hasPrefix("device-set: accepted slot=layer") })
        let devices = try #require(
            fixture.recorded.events("vm-devices").first?["devices"] as? [String])
        #expect(!devices.contains { $0.hasPrefix("network") })
        #expect(fixture.recorded.events("network-transport-passed").isEmpty)
        #expect(receiveHandoff(fixture.handoff.host) == nil)
    }
}
