# Orb for iOS & iPhone Duo

Orb for iOS is a full standalone local Orb instance — not a remote-only client — sharing the exact
same Go core (`cmd/orb` + `mitosis/view`) and Android's Teenage Engineering UI, with native iOS 27.1+
multi-posture support for iPhone Duo.

## Architecture

1. **Same Go core, in process.** `cmd/orb` is linked into `Orb.app` as a static library
   (`go build -buildmode=c-archive` with `platforms/ios/core/*.go` overlaid via `-overlay -tags "appshell ish"`).
   `daemon.LocalRunner` runs `host.launch`, `host.login.*`, `host.accounts`, `host.models`,
   `host.plugins`, and `host.terminal.*` in-process without spawning child OS binaries, reusing
   Orb's core `tools.FileSystemToolsOptions` and `tools.BashToolOptions`.
2. **Embedded ARM64 Alpine Linux (`platforms/ios/ish/`).** Builds pinned iSH-ARM64 (`libish.a`,
   `libish_emu.a`, `libfakefs.a`), a 10 KB freestanding AArch64 PID-1 supervisor (`supervisor.c`),
   and a bundled Alpine 3.21.3 aarch64 fakefs rootfs. At boot, `Documents/workspace` (visible in
   iOS Files) is mounted via `realfs` at `/workspace`, so native Go file tools (`read`, `write`,
   `edit`, `ls`, `find`), the `bash` tool, and the in-app interactive Terminal share the exact same
   workspace. No JIT, no RWX memory, no jailbreak.
3. **Native SwiftUI renderer + iPhone Duo postures (`platforms/apple`).** Pure renderer over
   `orb app` (`mitosis/view`) with full Android parity (Home MAGI cards, Overview Grid, Model Deck,
   message editing & branching, stacked parallel subagents, Files/Shared Files editor, interactive
   VT100 Terminal, Providers/OAuth, Plugins, MCP, Mitosis QR/Invite/SSH spread). Uses iOS 27.1+
   `onHingeChange`, `GeometryProxy.reservedRegions(kind: .division / .occlusion)`, and
   `toolbarVerticalEdge`:
   - **Unfolded inner display (flat)**: 1/3 left direct open-windows sidebar + 2/3 right stage (no top tabs).
   - **Book posture (vertical hinge)**: left windows sidebar and right chat split strictly around the crease.
   - **Tabletop / Laptop posture (horizontal hinge)**: live transcript above the crease, window switcher and composer below.
   - **Folded outer display (portrait & tent/landscape)**: Android-style TopBar, swipeable Deck, and pinch-to-Overview grid.

## Build

Requires Xcode (iOS 27.2 SDK recommended for iPhone Duo), Go, and `brew install meson ninja llvm lld`:

```sh
# Simulator
./build.sh 0.34.7-dev simulator

# Signed development build for physical device (e.g. iPhone Duo)
./build.sh 0.34.7-dev dev "Apple Development: …" ~/.mobilecli/dev.mobileprovision
xcrun devicectl device install app --device <udid> build/iphoneos/Orb.app

# App Store / TestFlight IPA
./build.sh 0.34.7 device "Apple Distribution: …" Orb_App_Store.mobileprovision
```

Set `ORB_IOS_NO_ISH=1` to build without embedded iSH Linux when Meson/LLVM are unavailable.
