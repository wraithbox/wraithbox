// C11-host-daemons, "Slot": the test data root of S06-05-disks, "Test
// data root". `swift test` builds without WB_TEST_DATA_ROOT, so these
// tests also check that this build is not a test build and takes
// `<data>` from the home directory.
import Darwin
import Testing

@testable import WraithBoxVMD

@Suite("Test data root")
struct TestDataRootTests {
    @Test("an absolute path is the test data root")
    func accepted() throws {
        let path = "/Users/me/repo/.scratch/go-test-vm/data"
        #expect(try TestDataRoot.parse(Array(path.utf8)) == path)
    }

    @Test(
        "a missing, empty, relative, NUL, newline or invalid UTF-8 root is refused",
        arguments: [
            [UInt8]?.none,
            [],
            Array("relative/data".utf8),
            Array("/data\0/other".utf8),
            Array("/data\n".utf8),
            [UInt8(ascii: "/"), 0xFF, 0xFE],
        ])
    func refused(bytes: [UInt8]?) throws {
        try expectRefusal(.testDataInvalid) {
            try TestDataRoot.parse(bytes)
        }
    }

    @Test("a root of PATH_MAX bytes is refused")
    func overLong() throws {
        let bytes =
            [UInt8(ascii: "/")] + [UInt8](repeating: UInt8(ascii: "a"), count: Int(PATH_MAX) - 1)
        try expectRefusal(.testDataInvalid) {
            try TestDataRoot.parse(bytes)
        }
    }

    @Test("this build is not a test build, and <data> is under the home directory")
    func releaseBuild() throws {
        #expect(!TestDataRoot.isBuilt)
        #expect(
            try SlotResolution.dataDirectory(home: "/Users/me")
                == "/Users/me/Library/Application Support/WraithBox")
    }
}
