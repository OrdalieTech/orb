// swift-tools-version: 6.0
import Foundation
import PackageDescription

// Orb for iOS: a native renderer of `orb app` (mitosis/view). It holds no logic of its own; the
// view, shared with every Orb app, does. The orb runs in process (OrbCore, the c-archive of
// cmd/orb); platforms/ios/build.sh assembles the app.
//
// `OrbKit` holds pure portable Swift wire models, feed-patch state, Duo posture layout solver,
// fuzzy model search, and synthetic demo fixtures so `ORB_KIT_ONLY=1 swift test` runs fast native
// unit tests on macOS (Xcode 26 & 27) without building the iOS-only UIKit executable target.
let kitOnly = ProcessInfo.processInfo.environment["ORB_KIT_ONLY"] == "1"

var targets: [Target] = [
    .target(name: "OrbKit"),
    .testTarget(name: "OrbTests", dependencies: ["OrbKit"]),
]
if !kitOnly {
    targets.append(.executableTarget(name: "Orb", dependencies: ["OrbCore", "OrbKit"]))
    targets.append(.target(name: "OrbCore"))
}

let package = Package(
    name: "Orb",
    platforms: [.iOS(.v18), .macOS(.v15)],
    targets: targets
)
