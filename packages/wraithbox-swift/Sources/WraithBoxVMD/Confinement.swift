// wb-vmd's self-sandbox (S04-03-self-sandboxing, "The `wb-vmd` profile",
// SEC12-least-privilege). The profile is compiled in, and its parameters
// are the bundle's real path and the per-user cache directory, both
// worked out before confinement. It is the X25-vmd-sandbox profile
// `vmd-final-narrow.sb`, measured with the X18-vsock-handoff device set.
// The build slot's profile adds the three install rules X30-installer-trust
// measured, with a third parameter, the restore image's real path
// (S04-10-vmd-install, "`wb-vmd-install`"). The layer slot of
// wb-vmd-layer gets the session VMs' profile with none of the install
// rules, and the build bundle as BUNDLE (S04-04-vm-processes,
// "`wb-vmd-layer`"; SEC12-least-privilege).
import Darwin
import WraithBoxVM

/// The profile and how wb-vmd applies it.
public enum Confinement {
    /// The `wb-vmd` profile of S04-03-self-sandboxing. It allows reading
    /// and writing the one bundle, the Virtualization service, the system
    /// reads the framework makes, and the sandbox extensions it hands to
    /// its service process. It denies the rest: the user's other files,
    /// the other VMs' bundles among them, the network, starting programs
    /// and other services.
    public static let profile = """
        (version 1)
        (deny default)

        ; The VM bundle: disks, auxiliary storage, identity, saved state.
        (allow file-read* file-write* (subpath (param "BUNDLE")))

        ; The service process that runs the VM.
        (allow mach-lookup (xpc-service-name "com.apple.Virtualization.VirtualMachine"))

        ; Configuration checks. The CPU name goes into a saved state, so a
        ; state restores only in a process that could read it too
        ; (X25-vmd-sandbox, condition 2).
        (allow sysctl-read (sysctl-name "kern.hv_support" "hw.memsize" "machdep.cpu.brand_string"))
        (allow file-read* (literal "/System/Library/CoreServices/SystemVersion.plist"))

        ; The framework's error texts. Without them a configuration error
        ; ends the process in an uncaught exception (X25-vmd-sandbox,
        ; condition 3).
        (allow file-read* (subpath "/System/Library/Frameworks/Virtualization.framework"))

        ; Finding the cache directory, whose value comes from before
        ; confinement.
        (allow file-read-metadata (literal "/var") (literal "/private/var/folders"))

        ; Sandbox extensions the framework hands to its service process.
        (allow generic-issue-extension
          (extension-class
            "com.apple.virtualization.extension.avp.rtc"
            "com.apple.virtualization.extension.fp"
            "com.apple.virtualization.extension.io-surface"
            "com.apple.virtualization.extension.paravirtualized-graphics"
            "com.apple.virtualization.extension.strong-identity"
            "com.apple.virtualization.extension.usb-hci"
            "com.apple.virtualization.extension.videotoolbox"))
        (allow file-issue-extension
          (require-all (subpath (param "BUNDLE")) (extension-class "com.apple.app-sandbox.read")))
        (allow file-issue-extension
          (require-all
            (extension-class "com.apple.app-sandbox.read-write")
            (prefix
              (string-append (param "CACHE") "/com.apple.metal-")
              (string-append (param "CACHE") "/com.apple.paravirtualizedgraphics-"))))
        """

    /// The rules an install needs, which only the build slot's profile
    /// has (SEC12-least-privilege): reading the one restore image, a read
    /// extension for it, and the installation service, which calls Apple
    /// (X30-installer-trust, `vmd-install.sb`).
    public static let installRules = """

        ; Installing: the restore image (parameter IPSW) and the service
        ; that installs from it.
        (allow file-read* (literal (param "IPSW")))
        (allow mach-lookup (xpc-service-name "com.apple.Virtualization.Installation"))
        (allow file-issue-extension
          (require-all (literal (param "IPSW")) (extension-class "com.apple.app-sandbox.read")))
        """

    /// The profile text of a slot: the `wb-vmd` profile, plus the install
    /// rules in the build slot only (S04-10-vmd-install,
    /// "`wb-vmd-install`"; S04-04-vm-processes, "`wb-vmd-layer`").
    public static func profile(for slot: VMSlot) -> String {
        switch slot {
        case .build: profile + installRules
        case .work, .isolated, .layer: profile
        }
    }

    /// The file the deny probe opens. The profile denies reading it, and
    /// every user can read it unconfined.
    public static let probePath = "/etc/passwd"

    private typealias SandboxInit =
        @convention(c) (
            UnsafePointer<CChar>, UInt64, UnsafePointer<UnsafePointer<CChar>?>?,
            UnsafeMutablePointer<UnsafeMutablePointer<CChar>?>
        ) -> Int32

    private typealias SandboxFreeError = @convention(c) (UnsafeMutablePointer<CChar>?) -> Void

    /// Applies the slot's profile to this process, with the bundle and
    /// cache directory as its parameters, and in the build slot the
    /// restore image too. The function is looked up with dlsym and called
    /// with the C calling convention: it has no public header.
    public static func apply(_ resolved: ResolvedSlot, cache: String) throws(StartupRefusal) {
        let values = try parameters(resolved, cache: cache)
        let text = profile(for: resolved.slot)
        guard
            let initSymbol = dlsym(
                UnsafeMutableRawPointer(bitPattern: -2), "sandbox_init_with_parameters")
        else {
            throw StartupRefusal(.sandboxInit, "sandbox_init_with_parameters not found")
        }
        let sandboxInit = unsafeBitCast(initSymbol, to: SandboxInit.self)
        let pairs: [String] = values.flatMap { [$0.0, $0.1] }
        let strings: [UnsafeMutablePointer<CChar>?] = pairs.map { strdup($0) }
        defer {
            for string in strings {
                free(string)
            }
        }
        var parameters: [UnsafePointer<CChar>?] = strings.map { pointer in
            pointer.map { UnsafePointer<CChar>($0) }
        }
        parameters.append(nil)
        var errorText: UnsafeMutablePointer<CChar>?
        let result = parameters.withUnsafeBufferPointer { list in
            sandboxInit(text, 0, list.baseAddress, &errorText)
        }
        guard result == 0 else {
            let detail = errorText.map { String(cString: $0) } ?? "error \(result)"
            if let freeSymbol = dlsym(UnsafeMutableRawPointer(bitPattern: -2), "sandbox_free_error")
            {
                unsafeBitCast(freeSymbol, to: SandboxFreeError.self)(errorText)
            }
            throw StartupRefusal(.sandboxInit, detail)
        }
    }

    /// The profile parameters of a slot, checked. The build slot has IPSW,
    /// and refuses to confine itself without it. No other slot gets it.
    static func parameters(_ resolved: ResolvedSlot, cache: String) throws(StartupRefusal)
        -> [(String, String)]
    {
        var values = [("BUNDLE", resolved.realBundle), ("CACHE", cache)]
        switch resolved.slot {
        case .build:
            values.append(("IPSW", resolved.realRestoreImage ?? ""))
        case .work, .isolated, .layer:
            break
        }
        try checkParameters(values)
        return values
    }

    /// Refuses a parameter value that is empty or holds a NUL byte, while
    /// the process is still unconfined (S04-03-self-sandboxing, "Confined
    /// first thing in `main`"). An empty value names no path, and `strdup`
    /// would cut a value at its first NUL, so the profile would get
    /// another path than the one resolved.
    static func checkParameters(_ values: [(String, String)]) throws(StartupRefusal) {
        for (name, value) in values where value.isEmpty || value.utf8.contains(0) {
            throw StartupRefusal(
                .sandboxParameter, "sandbox parameter \(name) is empty or holds a NUL byte")
        }
    }

    /// Tries one operation the profile denies, and refuses unless the
    /// sandbox denied it (S04-03-self-sandboxing, "Confined first thing in
    /// `main`").
    public static func probe(path: String = probePath) throws(StartupRefusal) {
        let fd = open(path, O_RDONLY | O_CLOEXEC)
        let error = errno
        if fd >= 0 {
            close(fd)
        }
        try checkProbe(path: path, opened: fd >= 0, error: error)
    }

    /// A sandbox denial fails with EPERM. Success, or any other error,
    /// such as a missing file, doesn't show that the profile holds.
    static func checkProbe(path: String, opened: Bool, error: Int32) throws(StartupRefusal) {
        guard !opened else {
            throw StartupRefusal(.sandboxProbe, "opened \(path) after confinement")
        }
        guard error == EPERM else {
            let text = String(cString: strerror(error))
            throw StartupRefusal(.sandboxProbe, "open \(path) failed with \(text), not EPERM")
        }
    }
}
