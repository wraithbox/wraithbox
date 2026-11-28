// X33-restore-downgrade spike: what VZMacOSRestoreImage reports for a
// restore image, and whether VZMacOSInstaller installs it. From the
// X30-installer-trust tool, without the sandbox profile: the question is
// what Apple's signing server and the installer accept, not what the
// profile allows. The bundle it writes has the layout and the
// dev-bundle.json record of wb-dev-bundle, so `mise run vm:provision`
// can boot it. Throwaway code, not held to the gates.
//
// Usage:
//   x33 info <ipsw>
//   x33 install <bundle> <ipsw> [--stop-at <fraction>]
//
// --stop-at cancels the install once the progress passes the fraction,
// after personalization (the signing server's answer) is long done.
import Darwin
import Foundation
import Virtualization

func now() -> Double { Double(clock_gettime_nsec_np(CLOCK_UPTIME_RAW)) / 1e9 }

func result(_ kv: [String: Any]) {
    var kv = kv
    kv["utc"] = ISO8601DateFormatter().string(from: Date())
    let data = try! JSONSerialization.data(withJSONObject: kv, options: [.sortedKeys])
    print(String(data: data, encoding: .utf8)!)
    fflush(stdout)
}

func log(_ s: String) {
    FileHandle.standardError.write("[\(ISO8601DateFormatter().string(from: Date()))] \(s)\n".data(using: .utf8)!)
}

func err(_ s: String) -> NSError { NSError(domain: "x33", code: 1, userInfo: [NSLocalizedDescriptionKey: s]) }

func describe(_ error: Error) -> [String: Any] {
    let e = error as NSError
    var d: [String: Any] = ["domain": e.domain, "code": e.code, "text": e.localizedDescription]
    var info: [String: String] = [:]
    for (k, v) in e.userInfo where k != NSUnderlyingErrorKey { info[k] = "\(v)" }
    d["userInfo"] = info
    if let u = e.userInfo[NSUnderlyingErrorKey] as? Error { d["underlying"] = describe(u) }
    if let us = e.userInfo[NSMultipleUnderlyingErrorsKey] as? [Error] { d["underlyings"] = us.map(describe) }
    return d
}

func versionString(_ v: OperatingSystemVersion) -> String {
    "\(v.majorVersion).\(v.minorVersion).\(v.patchVersion)"
}

@MainActor
func load(_ ipsw: String) async throws -> VZMacOSRestoreImage {
    let t0 = now()
    do {
        let img = try await VZMacOSRestoreImage.image(from: URL(fileURLWithPath: ipsw))
        var r: [String: Any] = [
            "step": "restore-image-loaded", "ipsw": ipsw, "seconds": now() - t0,
            "buildVersion": img.buildVersion,
            "operatingSystemVersion": versionString(img.operatingSystemVersion),
            "isSupported": img.isSupported,
        ]
        if let req = img.mostFeaturefulSupportedConfiguration {
            r["minimumCPUs"] = req.minimumSupportedCPUCount
            r["minimumMemoryGiB"] = Double(req.minimumSupportedMemorySize) / Double(1 << 30)
            r["hardwareModelSupported"] = req.hardwareModel.isSupported
        } else {
            r["mostFeaturefulSupportedConfiguration"] = NSNull()
        }
        result(r)
        return img
    } catch {
        result(["step": "load-failed", "ipsw": ipsw, "seconds": now() - t0, "detail": describe(error)])
        throw error
    }
}

func createSparse(_ path: String, gib: Int) throws {
    let fd = open(path, O_RDWR | O_CREAT | O_EXCL | O_NOFOLLOW, 0o600)
    guard fd >= 0 else { throw err("create \(path): \(String(cString: strerror(errno)))") }
    defer { close(fd) }
    guard ftruncate(fd, off_t(gib) << 30) == 0 else { throw err("ftruncate \(path)") }
}

/// The guest end of a datagram socket pair that nobody reads, as in
/// wb-dev-bundle's install: the installer's VM gets no network.
final class Unconnected {
    let attachment: VZFileHandleNetworkDeviceAttachment
    let hostEnd: Int32
    init() {
        var fds: [Int32] = [0, 0]
        precondition(socketpair(AF_UNIX, SOCK_DGRAM, 0, &fds) == 0)
        hostEnd = fds[0]
        attachment = VZFileHandleNetworkDeviceAttachment(fileHandle: FileHandle(fileDescriptor: fds[1], closeOnDealloc: true))
    }
}

var installFraction = 0.0

@MainActor
func install(bundle: String, ipsw: String, stopAt: Double?) async throws {
    let t0 = now()
    let img = try await load(ipsw)
    guard let req = img.mostFeaturefulSupportedConfiguration, req.hardwareModel.isSupported else {
        throw err("this host can't run macOS \(img.buildVersion)")
    }
    let cpus = max(4, req.minimumSupportedCPUCount)
    let memGiB = max(4, Int((req.minimumSupportedMemorySize + (1 << 30) - 1) >> 30))
    guard mkdir(bundle, 0o755) == 0 else { throw err("mkdir \(bundle): \(String(cString: strerror(errno)))") }
    let dir = URL(fileURLWithPath: bundle)
    try req.hardwareModel.dataRepresentation.write(to: dir.appendingPathComponent("hw.bin"))
    let mid = VZMacMachineIdentifier()
    try mid.dataRepresentation.write(to: dir.appendingPathComponent("mid.bin"))
    let aux = try VZMacAuxiliaryStorage(
        creatingStorageAt: dir.appendingPathComponent("aux.wbstore"), hardwareModel: req.hardwareModel, options: [])
    try createSparse(bundle + "/sys.wbdisk", gib: 64)
    try createSparse(bundle + "/data.wbdisk", gib: 8)

    let plat = VZMacPlatformConfiguration()
    plat.hardwareModel = req.hardwareModel
    plat.machineIdentifier = mid
    plat.auxiliaryStorage = aux
    let c = VZVirtualMachineConfiguration()
    c.platform = plat
    c.bootLoader = VZMacOSBootLoader()
    c.cpuCount = cpus
    c.memorySize = UInt64(memGiB) << 30
    let gfx = VZMacGraphicsDeviceConfiguration()
    gfx.displays = [VZMacGraphicsDisplayConfiguration(widthInPixels: 1280, heightInPixels: 800, pixelsPerInch: 80)]
    c.graphicsDevices = [gfx]
    c.storageDevices = try ["sys.wbdisk", "data.wbdisk"].map {
        VZVirtioBlockDeviceConfiguration(attachment: try VZDiskImageStorageDeviceAttachment(
            url: dir.appendingPathComponent($0), readOnly: false, cachingMode: .automatic, synchronizationMode: .full))
    }
    let net = Unconnected()
    let nic = VZVirtioNetworkDeviceConfiguration()
    nic.attachment = net.attachment
    nic.macAddress = .randomLocallyAdministered()
    c.networkDevices = [nic]
    c.entropyDevices = [VZVirtioEntropyDeviceConfiguration()]
    c.keyboards = [VZUSBKeyboardConfiguration()]
    c.pointingDevices = [VZUSBScreenCoordinatePointingDeviceConfiguration()]
    try c.validate()
    let vm = VZVirtualMachine(configuration: c)
    let inst = VZMacOSInstaller(virtualMachine: vm, restoringFromImageAt: img.url)
    var lastPct = -1
    var stopped = false
    let obs = inst.progress.observe(\.fractionCompleted, options: [.new]) { p, _ in
        let f = p.fractionCompleted
        installFraction = f
        let pct = Int(f * 100)
        if pct / 10 != lastPct / 10 { log("install \(pct)%"); lastPct = pct }
        if let stopAt, f >= stopAt, !stopped { stopped = true; p.cancel() }
    }
    result(["step": "install-start", "bundle": bundle, "cpus": cpus, "memGiB": memGiB, "seconds": now() - t0])
    do {
        try await inst.install()
    } catch {
        obs.invalidate()
        if stopped {
            result(["step": "install-stopped", "seconds": now() - t0, "fraction": installFraction])
            if vm.canStop { try? await vm.stop() }
            return
        }
        result(["step": "install-failed", "seconds": now() - t0, "fraction": installFraction, "detail": describe(error)])
        throw error
    }
    obs.invalidate()
    withExtendedLifetime(net) {}
    if vm.canStop { try? await vm.stop() }
    // The record wb-dev-bundle writes, so vm:provision boots the bundle.
    let rec: [String: Any] = [
        "restoreImage": ipsw, "buildVersion": img.buildVersion, "cpuCount": cpus, "memoryGiB": memGiB,
        "installedAt": ISO8601DateFormatter().string(from: Date()),
    ]
    let data = try JSONSerialization.data(withJSONObject: rec, options: [.prettyPrinted, .sortedKeys])
    try data.write(to: dir.appendingPathComponent("dev-bundle.json"))
    result(["step": "installed", "seconds": now() - t0, "buildVersion": img.buildVersion])
}

let argv = Array(CommandLine.arguments.dropFirst())
Task { @MainActor in
    do {
        switch argv.first {
        case "info":
            _ = try await load(argv[1])
        case "install":
            var stopAt: Double?
            if argv.count >= 5, argv[3] == "--stop-at" { stopAt = Double(argv[4])! }
            try await install(bundle: argv[1], ipsw: argv[2], stopAt: stopAt)
        default:
            log("usage: see the header of main.swift")
            exit(2)
        }
        exit(0)
    } catch {
        log("error: \(error)")
        exit(1)
    }
}
RunLoop.main.run()
