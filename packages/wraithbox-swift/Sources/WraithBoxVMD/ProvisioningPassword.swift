// The build password as bytes, from the read of the build password pipe to
// the framework call that sets the provisioning options. It is kept in one
// buffer of its own, never in an Array or a String that could leave a copy
// behind, and wiped by wipe() or when it goes away (S04-10-vmd-install,
// "The build password pipe"; SEC04-no-guest-secrets).
import Darwin

/// The build password's bytes, wiped after use.
public final class ProvisioningPassword {
    private var storage: UnsafeMutableBufferPointer<UInt8>

    /// Copies `bytes` into a buffer of its own. The caller wipes its copy.
    init(copying bytes: UnsafeRawBufferPointer) {
        storage = .allocate(capacity: bytes.count)
        _ = storage.initialize(from: bytes)
    }

    deinit {
        wipe()
        storage.deallocate()
    }

    /// How many bytes the password has, 0 after wipe().
    public var count: Int {
        storage.count
    }

    /// Whether every byte is printable ASCII.
    var isPrintableASCII: Bool {
        storage.allSatisfy { (0x20...0x7e).contains($0) }
    }

    /// Calls `body` with the password as a String, for the framework call
    /// that takes one. That String can't be wiped: the caller keeps it
    /// only for the call and wipes these bytes right after.
    public func withString<T, E: Error>(_ body: (String) throws(E) -> T) throws(E) -> T {
        try body(String(decoding: storage, as: UTF8.self))
    }

    /// Zeroes the bytes and empties the password. A second call does
    /// nothing.
    public func wipe() {
        guard let base = storage.baseAddress, storage.count > 0 else {
            return
        }
        _ = memset_s(base, storage.count, 0, storage.count)
        storage.deallocate()
        storage = .allocate(capacity: 0)
    }
}
