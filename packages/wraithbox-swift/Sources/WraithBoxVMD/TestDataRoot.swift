// The test data root of S06-05-disks, "Test data root". A wb-vmd built
// with the compile condition WB_TEST_DATA_ROOT takes `<data>` from its
// __TEXT,__wb_test_data section, which the needs-vm test links in,
// instead of from the home directory. Only the needs-vm test builds with
// the condition. The condition also puts the marker section
// __DATA,__wb_test_build in the program, and the bundle check refuses a
// program with either section (S17-01-bundle, "The entitlement check").
// A build without the condition has no marker and never reads the
// section: SlotResolution.dataDirectory takes the home directory's
// `<data>`, and nothing else calls `data()`.
import Darwin
import MachO

#if WB_TEST_DATA_ROOT
    /// The marker of a test build. The bundle check refuses any program
    /// that has its section, so a test build never ships.
    @section("__DATA,__wb_test_build") @used let testBuildMarker: UInt8 = 1
#endif

/// The test data root: `<data>` of a test build.
public enum TestDataRoot {
    /// Whether this program was built with WB_TEST_DATA_ROOT.
    #if WB_TEST_DATA_ROOT
        public static let isBuilt = true
    #else
        public static let isBuilt = false
    #endif

    /// The test data root in a section's bytes, or the refusal: the
    /// bytes must be an absolute path in UTF-8, with no NUL byte and no
    /// newline, of fewer than PATH_MAX bytes. A missing section is
    /// refused, so a test build without it doesn't start at all.
    static func parse(_ bytes: [UInt8]?) throws(StartupRefusal) -> String {
        guard let bytes, !bytes.isEmpty else {
            throw StartupRefusal(.testDataInvalid, "the test build has no test data root")
        }
        guard bytes.count < Int(PATH_MAX),
            !bytes.contains(0), !bytes.contains(UInt8(ascii: "\n")),
            bytes.first == UInt8(ascii: "/"),
            let path = String(validating: bytes, as: UTF8.self)
        else {
            throw StartupRefusal(
                .testDataInvalid,
                "the test data root is not an absolute path of under \(PATH_MAX) bytes")
        }
        return path
    }

    #if WB_TEST_DATA_ROOT
        /// The test data root this program was linked with.
        static func data() throws(StartupRefusal) -> String {
            try parse(sectionBytes())
        }

        /// The bytes of __TEXT,__wb_test_data in the image this code is
        /// linked into, as WraithBoxVersion reads its stamp.
        static func sectionBytes() -> [UInt8]? {
            let header = #dsohandle.assumingMemoryBound(to: mach_header_64.self)
            var size: UInt = 0
            guard let data = getsectiondata(header, "__TEXT", "__wb_test_data", &size) else {
                return nil
            }
            return Array(UnsafeBufferPointer(start: data, count: Int(size)))
        }
    #endif
}
