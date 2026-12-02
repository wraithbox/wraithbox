// What wb-vmd does before it confines itself (S04-03-self-sandboxing,
// "`wb-vmd` before it confines itself"): it reads its slot from
// WB_VMD_SLOT, looks up the home directory in the user database, and
// resolves its slot's bundle with realpath, to get its profile
// parameter. A test build takes `<data>` from its test data root instead
// of the home directory (TestDataRoot.swift). The slot checks of S04-04-vm-processes ("Slot checks")
// keep it from confining itself to a bundle its slot doesn't own
// (SEC08-proj-isolation). Nothing here reads anything from the guest or
// wb-hostd.
import Darwin
import WraithBoxVM

/// The rule a refusal at start names. wb-vmd logs it and exits.
public enum StartupRule: String, Sendable, Equatable, CaseIterable {
    /// The host's macOS is older than HostRequirement.minimumMacOS
    /// (NFR04-host-platforms).
    case hostUnsupported = "vmd-host-unsupported"
    /// WB_VMD_SLOT isn't set.
    case slotMissing = "vmd-slot-missing"
    /// WB_VMD_SLOT holds a value that isn't a slot.
    case slotUnknown = "vmd-slot-unknown"
    /// The layer slot, which only wb-vmd-layer serves, and wb-vmd-layer
    /// isn't built yet (S04-04-vm-processes, "`wb-vmd-layer`").
    case slotLayerUnsupported = "vmd-slot-layer-unsupported"
    /// The slot's bundle path doesn't exist or isn't a directory.
    case bundleMissing = "vmd-bundle-missing"
    /// The bundle's real path isn't the slot's bundle under the real path
    /// of `<data>`.
    case slotBundleMismatch = "vmd-slot-bundle-mismatch"
    /// In the build slot, the restore image isn't a regular file whose real
    /// path is `images/macos-restore.ipsw` under the real path of `<data>`
    /// (S04-10-vmd-install, "The restore image").
    case restoreImageMismatch = "vmd-restore-image-mismatch"
    /// The user database gave an empty or relative home directory.
    case homeInvalid = "paths-home-invalid"
    /// The per-user cache directory can't be found.
    case cacheDirectory = "vmd-cache-dir"
    /// A sandbox parameter value is empty or holds a NUL byte.
    case sandboxParameter = "vmd-sandbox-param-invalid"
    /// A test build's test data root is missing or isn't an absolute
    /// path (S06-05-disks, "Test data root").
    case testDataInvalid = "vmd-test-data-invalid"
    /// `sandbox_init_with_parameters` failed.
    case sandboxInit = "vmd-sandbox-init"
    /// An operation the profile denies succeeded after confinement.
    case sandboxProbe = "vmd-sandbox-probe"
    /// wb-vmd was started with a command-line argument.
    case arguments = "vmd-arguments"
    /// An inherited descriptor isn't what the start interface says.
    case descriptor = "vmd-descriptor-invalid"
}

/// Why wb-vmd refused to start.
public struct StartupRefusal: Error, Sendable, Equatable, CustomStringConvertible {
    public let rule: StartupRule
    public let detail: String

    public init(_ rule: StartupRule, _ detail: String) {
        self.rule = rule
        self.detail = detail
    }

    public var description: String {
        "\(rule.rawValue): \(detail)"
    }
}

/// The paths of S04-architecture "Host state" that wb-vmd needs, on
/// macOS (S12-01-platform-interfaces, "Paths").
public enum HostPaths {
    /// `<data>` for a home directory.
    public static func data(home: String) -> String {
        home + "/Library/Application Support/WraithBox"
    }

    /// A slot's bundle, relative to `<data>` (S04-04-vm-processes, "One
    /// `wb-vmd` per VM"; S04-10-vmd-install, "The build bundle"). The build
    /// and layer slots share the build bundle, and wb-hostd never runs both
    /// at once (S04-04-vm-processes, "`wb-vmd-layer`").
    public static func bundle(of slot: VMSlot) -> String {
        switch slot {
        case .work: "vms/macos-work.noindex"
        case .isolated: "vms/macos-isolated.noindex"
        case .build, .layer: "images/macos-build.noindex"
        }
    }

    /// The restore image the build slot installs from, relative to
    /// `<data>` (S04-10-vmd-install, "The restore image").
    public static let restoreImage = "images/macos-restore.ipsw"
}

/// The slot, and the bundle it confines itself to.
public struct ResolvedSlot: Sendable, Equatable {
    public let slot: VMSlot
    /// The bundle path as `<data>` names it.
    public let bundlePath: String
    /// The bundle's real path: the profile's BUNDLE parameter.
    public let realBundle: String
    /// In the build slot, the restore image's real path: the profile's
    /// IPSW parameter. Nil in every other slot.
    public let realRestoreImage: String?
}

/// The slot checks of S04-04-vm-processes, "Slot checks".
public enum SlotResolution {
    /// The environment variable the launcher entry sets
    /// (S04-04-vm-processes, "The slot").
    public static let variable = "WB_VMD_SLOT"

    /// Resolves the slot and its bundle, or throws the refusal.
    /// `slotValue` is the variable's value, nil when it isn't set.
    public static func resolve(slotValue: String?, home: String) throws(StartupRefusal)
        -> ResolvedSlot
    {
        let slot = try parseSlot(slotValue)
        guard !home.isEmpty, home.hasPrefix("/") else {
            throw StartupRefusal(.homeInvalid, "home directory \"\(home)\" is not absolute")
        }
        let data = try dataDirectory(home: home)
        let relative = HostPaths.bundle(of: slot)
        let bundlePath = data + "/" + relative
        var info = stat()
        guard stat(bundlePath, &info) == 0, info.st_mode & S_IFMT == S_IFDIR else {
            throw StartupRefusal(.bundleMissing, "\(bundlePath) is not a directory")
        }
        // A bundle that resolves anywhere else, such as a symbolic link to
        // the other slot's bundle, is refused (SEC08-proj-isolation).
        guard let realData = realPath(data), let realBundle = realPath(bundlePath),
            realBundle == realData + "/" + relative
        else {
            throw StartupRefusal(
                .slotBundleMismatch,
                "\(bundlePath) does not resolve to the \(slot.rawValue) slot's bundle")
        }
        let realRestoreImage =
            slot == .build ? try restoreImage(data: data, realData: realData) : nil
        return ResolvedSlot(
            slot: slot, bundlePath: bundlePath, realBundle: realBundle,
            realRestoreImage: realRestoreImage)
    }

    /// `<data>`: the home directory's, or in a test build the test data
    /// root it was linked with (S06-05-disks, "Test data root"). Only a
    /// build with the compile condition WB_TEST_DATA_ROOT has the second.
    static func dataDirectory(home: String) throws(StartupRefusal) -> String {
        #if WB_TEST_DATA_ROOT
            return try TestDataRoot.data()
        #else
            return HostPaths.data(home: home)
        #endif
    }

    /// The restore image check of S04-10-vmd-install, "The restore
    /// image". It opens the file once, without following a symbolic link,
    /// and checks that descriptor: a regular file with one link, owned by
    /// this user, whose path is the fixed one under the real path of
    /// `<data>`. A hard link to a file elsewhere has a second link, so it
    /// is refused. The profile then reads that one file
    /// (SEC12-least-privilege).
    static func restoreImage(data: String, realData: String) throws(StartupRefusal) -> String {
        let path = data + "/" + HostPaths.restoreImage
        let expected = realData + "/" + HostPaths.restoreImage
        let fd = open(path, O_RDONLY | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC)
        guard fd >= 0 else {
            throw StartupRefusal(
                .restoreImageMismatch,
                "\(path) can't be opened: \(String(cString: strerror(errno)))")
        }
        defer { close(fd) }
        var info = stat()
        guard fstat(fd, &info) == 0, info.st_mode & S_IFMT == S_IFREG else {
            throw StartupRefusal(.restoreImageMismatch, "\(path) is not a regular file")
        }
        guard info.st_nlink == 1 else {
            throw StartupRefusal(
                .restoreImageMismatch, "\(path) has \(info.st_nlink) links, not 1")
        }
        guard info.st_uid == getuid() else {
            throw StartupRefusal(.restoreImageMismatch, "\(path) is not owned by this user")
        }
        guard let real = descriptorPath(fd), real == expected else {
            throw StartupRefusal(
                .restoreImageMismatch, "\(path) does not resolve to \(expected)")
        }
        return real
    }

    /// The path the kernel holds for an open descriptor (`F_GETPATH`).
    static func descriptorPath(_ fd: Int32) -> String? {
        var buffer = [CChar](repeating: 0, count: Int(MAXPATHLEN))
        guard fcntl(fd, F_GETPATH, &buffer) == 0 else {
            return nil
        }
        return String(cString: buffer)
    }

    static func parseSlot(_ value: String?) throws(StartupRefusal) -> VMSlot {
        guard let value else {
            throw StartupRefusal(.slotMissing, "\(variable) is not set")
        }
        guard let slot = VMSlot(rawValue: value) else {
            throw StartupRefusal(.slotUnknown, "\(variable) is \"\(value)\"")
        }
        switch slot {
        case .work, .isolated, .build:
            return slot
        case .layer:
            throw StartupRefusal(
                .slotLayerUnsupported, "the layer slot needs wb-vmd-layer, which is not built yet"
            )
        }
    }

    /// The home directory from the user database, never from HOME
    /// (S04-03-self-sandboxing).
    public static func homeDirectory() -> String {
        guard let entry = getpwuid(getuid()), let directory = entry.pointee.pw_dir else {
            return ""
        }
        return String(cString: directory)
    }

    /// The per-user cache directory, resolved, without a trailing slash:
    /// the profile's CACHE parameter. libSystem keeps the answer, so the
    /// framework's later lookup works under the profile, which denies the
    /// service behind it (X25-vmd-sandbox, condition 1).
    public static func cacheDirectory() throws(StartupRefusal) -> String {
        var buffer = [CChar](repeating: 0, count: Int(PATH_MAX))
        let length = confstr(_CS_DARWIN_USER_CACHE_DIR, &buffer, buffer.count)
        guard length > 0 else {
            throw StartupRefusal(.cacheDirectory, "confstr: \(String(cString: strerror(errno)))")
        }
        // confstr sets no errno when the value doesn't fit.
        guard length <= buffer.count else {
            throw StartupRefusal(
                .cacheDirectory, "confstr: the path needs \(length) bytes, over \(buffer.count)")
        }
        let raw = String(
            decoding: buffer.prefix(length - 1).map { UInt8(bitPattern: $0) }, as: UTF8.self)
        guard let resolved = realPath(raw) else {
            throw StartupRefusal(
                .cacheDirectory, "realpath \(raw): \(String(cString: strerror(errno)))")
        }
        return resolved
    }
}

/// realpath(3), or nil when it fails.
func realPath(_ path: String) -> String? {
    guard let resolved = realpath(path, nil) else {
        return nil
    }
    defer { free(resolved) }
    return String(cString: resolved)
}
