// swift-tools-version: 5.9
// X33-restore-downgrade spike: read and install restore images. Throwaway code, not held to the project gates.
import PackageDescription

let package = Package(
    name: "x33",
    platforms: [.macOS("27.0")],
    targets: [
        .executableTarget(name: "x33", path: "Sources/x33")
    ]
)
