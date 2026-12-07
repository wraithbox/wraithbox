// C11-host-daemons, "Slot start": a built wb-vmd started in each
// slot against a test data root, with the descriptors of its start
// interface and any extras, and its log read (S04-11-vmd-start, "How
// `wb-vmd` is started"). wb-vmd is built with the compile condition
// WB_TEST_DATA_ROOT and a test data root of this test's linked in
// (S06-05-disks, "Test data root"), so it never reads the real `<data>`.
// No VM starts: wb-vmd starts one only when asked over gRPC, and a
// refusal comes before gRPC. wb-vmd refuses a macOS older than 27
// first, so on such a host the suite is skipped (HostRequirement).
import Darwin
import Foundation
import Testing
import WraithBoxVM

@testable import WraithBoxVMD

private let hostSupported = HostRequirement.supports(
    ProcessInfo.processInfo.operatingSystemVersion)

@Suite(
    "wb-vmd started in a slot",
    .enabled(if: hostSupported, "wb-vmd refuses a macOS older than 27 first"),
    .serialized, .timeLimit(.minutes(15)))
struct SlotStartTests {
    // I998: decision 3 of #678. A spawner bug that leaked another VM's
    // packet transport would leave this VM's process holding a packet
    // path (SEC12-least-privilege, SEC05-default-deny).
    @Test(
        "an extra descriptor 6 is refused with vmd-descriptor-invalid after confinement",
        arguments: VMSlot.allCases)
    func extraDescriptorRefused(slot: VMSlot) throws {
        try expectRefused(slot: slot, target: 6)
    }

    // wb-hostd's Go runtime raises its own soft descriptor limit and
    // restores the lower one in wb-vmd, so wb-hostd can pass a descriptor
    // at or above wb-vmd's limit. wb-vmd lists its open descriptors
    // rather than walking up to its limit, and still sees it.
    @Test(
        "an extra descriptor at or above wb-vmd's soft descriptor limit is refused too",
        arguments: [100, 300])
    func aboveLimitRefused(target: Int32) throws {
        try expectRefused(slot: .layer, target: target, softLimit: 100)
    }

    // I1000: the deny probe of a running wb-vmd in each slot, the layer
    // slot of wb-vmd-layer among them (S04-03-self-sandboxing, "Confined
    // first thing in `main`"). The start interface alone starts wb-vmd,
    // so no slot refuses a descriptor of its own.
    @Test(
        "started with only its descriptors, wb-vmd logs the deny probe, then started",
        arguments: VMSlot.allCases)
    func startsWithItsDescriptors(slot: VMSlot) throws {
        let binary = try TestDataRootBuild.binary.get()
        let password = slot == .build ? try makePipe() : nil
        defer { closeAll([password?.1].compactMap { $0 }) }
        let daemon = try SpawnedDaemon(binary: binary, slot: slot, provisioning: password?.0)
        closeAll([password?.0].compactMap { $0 })
        for _ in 0..<100 where daemon.log.events("started").isEmpty {
            usleep(100_000)
        }
        try daemon.closeLifeline()
        let status = daemon.waitForExit(seconds: 30)
        daemon.finish()
        #expect(status == 0)
        let confined = try #require(daemon.log.events("confined").first)
        #expect(confined["slot"] as? String == slot.rawValue)
        #expect(confined["probe"] as? String == "/etc/passwd denied")
        let started = try #require(daemon.log.events("started").first)
        #expect(started["slot"] as? String == slot.rawValue)
        #expect(daemon.log.rules.isEmpty)
        #expect(daemon.log.events("lifeline-closed").count == 1)
        let events = daemon.log.records.compactMap { $0["event"] as? String }
        let confinedAt = try #require(events.firstIndex(of: "confined"))
        let startedAt = try #require(events.firstIndex(of: "started"))
        #expect(confinedAt < startedAt)
    }

    /// Starts wb-vmd in `slot` with its start interface and one more
    /// descriptor, a pipe end, as `target`, and expects the refusal after
    /// confinement and before started. With `softLimit`, wb-vmd starts
    /// with that soft descriptor limit.
    private func expectRefused(
        slot: VMSlot, target: Int32, softLimit: Int? = nil,
        sourceLocation: SourceLocation = #_sourceLocation
    ) throws {
        let binary = try TestDataRootBuild.binary.get()
        let password = slot == .build ? try makePipe() : nil
        let leaked = try makePipe()
        defer { closeAll([leaked.1] + [password?.1].compactMap { $0 }) }
        let daemon = try SpawnedDaemon(
            binary: binary, slot: slot, provisioning: password?.0,
            extra: [ExtraDescriptor(source: leaked.0, target: target)], softLimit: softLimit)
        closeAll([leaked.0] + [password?.0].compactMap { $0 })
        let status = daemon.waitForExit(seconds: 30)
        daemon.finish()
        #expect(status == 1, sourceLocation: sourceLocation)
        #expect(
            daemon.log.rules == [StartupRule.descriptor.rawValue], sourceLocation: sourceLocation)
        let refused = daemon.log.events("start-refused").first
        let detail = refused?["detail"] as? String ?? ""
        #expect(detail.hasPrefix("fd \(target) is open"), sourceLocation: sourceLocation)
        #expect(daemon.log.events("confined").count == 1, sourceLocation: sourceLocation)
        #expect(daemon.log.events("started").isEmpty, sourceLocation: sourceLocation)
    }
}

/// wb-vmd built with WB_TEST_DATA_ROOT and this test's test data root
/// linked in, and the test data root with a bundle directory for every
/// slot and the build slot's restore image. It is built once per test
/// run, in the scratch directory of `mise run swift:build-test-data-root`
/// with that task's flags, so the build reuses what the task compiled and
/// only links again. The linked program is then moved out of the task's
/// product path, so that path never holds a program with a test data root
/// linked in, and the task links its own again.
enum TestDataRootBuild {
    /// The path of the built wb-vmd, or why it couldn't be built.
    static let binary = buildOnce()

    private static func buildOnce() -> Result<String, TestBuildError> {
        do throws(TestBuildError) {
            return .success(try build())
        } catch {
            return .failure(error)
        }
    }

    /// The package directory: this file is in Tests/WraithBoxVMDTests.
    static var packageDirectory: URL {
        URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent()
    }

    private static func build() throws(TestBuildError) -> String {
        let package = packageDirectory.path
        let scratch = package + "/.build/test-data-root"
        let root = scratch + "/slot-start"
        let data = root + "/data"
        try makeDataRoot(data)
        let section = root + "/data-root"
        guard FileManager.default.createFile(atPath: section, contents: Data(data.utf8)) else {
            throw TestBuildError("can't write \(section)")
        }
        let flags = [
            "--package-path", package, "--force-resolved-versions", "--scratch-path", scratch,
            "-Xswiftc", "-DWB_TEST_DATA_ROOT",
        ]
        let products = try run(["build"] + flags + ["--show-bin-path"])
            .trimmingCharacters(in: .whitespacesAndNewlines)
        let program = products + "/wb-vmd"
        // SwiftPM doesn't track what is in a linked file, and a build
        // without the section links the same program, so it is removed to
        // make SwiftPM link it again with the section.
        try? FileManager.default.removeItem(atPath: program)
        _ = try run(
            ["build"] + flags + [
                "--product", "wb-vmd", "-Xlinker", "-sectcreate", "-Xlinker", "__TEXT",
                "-Xlinker", "__wb_test_data", "-Xlinker", section,
            ])
        guard FileManager.default.isExecutableFile(atPath: program) else {
            throw TestBuildError("no wb-vmd at \(program)")
        }
        let moved = root + "/wb-vmd"
        do {
            try? FileManager.default.removeItem(atPath: moved)
            try FileManager.default.moveItem(atPath: program, toPath: moved)
        } catch {
            throw TestBuildError("can't move \(program) to \(moved): \(error)")
        }
        return moved
    }

    /// A new `<data>` with every slot's bundle and the restore image.
    private static func makeDataRoot(_ data: String) throws(TestBuildError) {
        let files = FileManager.default
        do {
            if files.fileExists(atPath: data) {
                try files.removeItem(atPath: data)
            }
            for slot in VMSlot.allCases {
                try files.createDirectory(
                    atPath: data + "/" + HostPaths.bundle(of: slot),
                    withIntermediateDirectories: true)
            }
        } catch {
            throw TestBuildError("can't make \(data): \(error)")
        }
        guard files.createFile(atPath: data + "/" + HostPaths.restoreImage, contents: Data())
        else {
            throw TestBuildError("can't write the restore image in \(data)")
        }
    }

    /// Runs swift with `arguments`, and returns what it wrote to standard
    /// output.
    private static func run(_ arguments: [String]) throws(TestBuildError) -> String {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/usr/bin/env")
        process.arguments = ["swift"] + arguments
        let output = Pipe()
        process.standardOutput = output
        do {
            try process.run()
        } catch {
            throw TestBuildError("swift \(arguments.joined(separator: " ")): \(error)")
        }
        let bytes = output.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit()
        let text = String(decoding: bytes, as: UTF8.self)
        guard process.terminationStatus == 0 else {
            throw TestBuildError(
                "swift \(arguments.joined(separator: " ")) exited "
                    + "\(process.terminationStatus):\n\(text)")
        }
        return text
    }
}

/// Why the test build of wb-vmd failed.
struct TestBuildError: Error, CustomStringConvertible {
    let description: String

    init(_ description: String) {
        self.description = description
    }
}
