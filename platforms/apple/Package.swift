// swift-tools-version: 6.0
import PackageDescription

// Orb for iOS: a native renderer of `orb app` (mitosis/view). It holds no logic of its own; the
// view, shared with every Orb app, does. The orb runs in process (OrbCore, the c-archive of
// cmd/orb); platforms/ios/build.sh assembles the app.
//
// `OrbKit` holds pure portable Swift wire models, feed-patch state, Duo posture layout solver, and
// fuzzy model search so `swift test` runs fast native unit tests on macOS without duplicating code.
let package = Package(
    name: "Orb",
    platforms: [.iOS(.v18), .macOS(.v15)],
    targets: [
        .target(name: "OrbKit"),
        .executableTarget(name: "Orb", dependencies: ["OrbCore", "OrbKit"]),
        .target(name: "OrbCore"),
        .testTarget(name: "OrbTests", dependencies: ["OrbKit"]),
    ]
)
