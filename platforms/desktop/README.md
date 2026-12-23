# Orb for the desktop

The desktop app for macOS, Linux and Windows draws `orb app` (`mitosis/view`): the conversations
open on this computer's Mitosis, the CLI's own, and on its paired machines. It holds no logic of
its own; the view, shared with the Android and iOS apps, does. It is Go, drawn by
[MyGo](https://github.com/egoist/mygo)'s native UI (no webview, no cgo), in the apps' shared look
(`docs/DESIGN.md`): a sidebar of every conversation ordered by activity (search and new
conversation at its top, a grid button at its foot for Overview, Usage and Settings) beside the main pane, which
shows a conversation (one centred reading column, each run of steps folded in place into a quiet
line the view words, opening to its timeline and steps, the live one open at its end while the
agent works, the composer at its foot), the new conversation's route, the overview's roster (⌘O on
macOS, Ctrl+G elsewhere), Usage, and the full-vermilion question when the agent needs you. ⌘K goes
to any conversation or thread; ⌘, opens Settings. The top bar of tabs remains a choice in
Settings, Appearance.

Tiles work with the keys and the pointer alike (⌘ is Ctrl off macOS):

- ⌘T opens a tab, ⌘W closes the one shown (its Orb runs on), ⌘⇧W the tile; ⌘⇧[ and ⌘⇧] move
  between a tile's tabs. ⌘D splits a tile right, ⌘⇧D down; ⌘[ and ⌘] move between tiles; ⌘= evens them out; ⌘⇧↩ zooms one to fill the room, and back; ⌘J
  opens a conversation's terminal under it. Tiles glide to their new places as the layout changes.
- A tab dragged onto a tile moves there: on a side, in a new tile on that side; in the middle,
  among its tabs. A tile its last tab leaves goes. Dividers drag; a tile's bar shows split and close on hover, and its menu (right click)
  has the rest.

This directory is a Go module of its own, so MyGo never reaches Orb's module or the `orb` binary.
The app runs `orb app` as a process and decodes what it prints into its own types (`model.go`).

## Run

```sh
go run .                       # the orb on PATH, or $ORB
go tool mygo dev               # the same, with the resources mygo.json lists
```

Under `go run` the terminal downloads libghostty-vt once into the user's cache, checked against
the SHA-256 MyGo pins; built apps carry it.

## Build

Go and, off macOS, `rsvg-convert` (librsvg) for the icon:

```sh
./build.sh 0.21.0 linux/amd64,darwin/arm64,windows/amd64   # dist/<os>-<arch>/
```

Each app carries the orb it runs (`resources/<os>-<arch>/bin/orb`, built from this checkout),
Iosevka Term Curly and Orb Sans (embedded in the binary), and libghostty-vt. On macOS `mygo build` signs the app
(with the certificate `ORB_SIGN_IDENTITY` names, else ad hoc) and makes a disk image; on Linux an
archive, a Debian package and a PKGBUILD; on Windows the executable, and an installer with NSIS.
