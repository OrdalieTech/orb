# Orb

A fully **decentralized agent that can replicate itself to other machines**. It brings its memory, API keys and MCP connections with it.

Orb is a general-purpose AI agent built on a **minimalist harness** written in Go. The CLI uses the same four default tools as [Pi](https://pi.dev) (`read`, `bash`, `edit` and `write`).

On hosts with the required CLIs, you can switch between **Claude Code**, **Google Antigravity** and Orb’s native models within [the same conversation](#claude-code-and-google-antigravity).

You choose which machines to connect. Orb can install itself on a server you control over SSH and join your trusted sync group.
**Mitosis** is Orb’s decentralized sync protocol. Peers exchange shared state without a central coordinator.

**The Orb apps for [iOS](platforms/ios/README.md) and [Android](platforms/android/README.md) each run a full Orb instance locally.** Each app has its own files, sessions and Linux terminal. With a compatible toolchain you can write, build and test an entire project on your phone without pairing it with a computer.

The same agent harness powers [ordalie.com](https://ordalie.com/) in production. Maintaining Orb as models and APIs evolve is part of our work on Ordalie.

[Install the CLI](#install-the-cli) · [See what syncs](#what-travels-with-orb) · [Run the mesh tests](#test-it-yourself) · [Go SDK](docs/sdk.md)

![Orb Desktop showing two subagents reviewing a refactor and sessions on a server and phone in the sidebar](docs/img/orb-workspace.png)

*Orb Desktop with [sample sessions](platforms/desktop/showcase_shots_test.go) on a laptop, a server and a phone.*

## What travels with Orb?

Each machine runs its own agent with its own
identity, tools and session store. Here’s what two native peers in the same sync group can share.

| Shared state | What a new native peer can use |
| --- | --- |
| [Memory](plugins/memory/sync.go) | Saved preferences, conversation summaries and a bounded window of recent turns. |
| [Model access](ai/auth/shared.go) | Eligible API keys and OAuth logins stored in Orb. Command-based credentials stay local. |
| [MCP](plugins/mcp/shared.go) | Eligible remote HTTPS server configurations and their OAuth grants. Local commands and private endpoints stay on their original host. |
| [Defaults](agent/config/shared.go) | Preferred model, provider, reasoning level and supported plugin toggles. |

### Using your laptop setup on a server

Suppose you’ve saved a briefing format in Orb’s memory on your laptop and connected
your team’s documents through a compatible remote MCP server. Once your server syncs,
you can start a new session there with this prompt.

> Prepare my usual Friday brief from this week’s meeting notes. Link each decision to its source.

Orb uses the saved format and the MCP connection you already authorized. The session
runs on the server. You can review the brief from a paired phone.

**Trust boundary.** Only admit machines you trust with your accounts and command execution.
Sync-group membership grants controller access. Removing a peer stops future sharing.
To revoke an API key it already received, rotate the key with its provider.

## How decentralized sync works in Mitosis

Each device runs Orb and keeps its own copy of the shared state. In this example,
the four devices form a full mesh. Each solid line represents a direct UDP connection.
The iPhone and Android device can sync without going through either computer.

```mermaid
block-beta
    columns 8
    block:peers:8
        columns 8
        heading["<b>Mitosis · decentralized sync over Tailcat</b>"]:8
        L["<b>Laptop</b><br/>Memory · API keys · MCP"]:3 space:2 D["<b>Desktop</b><br/>Memory · API keys · MCP"]:3
        space:8
        I["<b>iPhone</b><br/>Memory · API keys · MCP"]:3 space:2 A["<b>Android</b><br/>Memory · API keys · MCP"]:3
        L <--> D
        I <--> A
        L <--> I
        D <--> A
        L <--> A
        D <--> I
    end
    space:2 R(["<b>DERP relay</b><br/>Initial connection and fallback"]):4 space:2
    peers <-.-> R
    style heading fill:transparent,stroke:none
    style peers fill:transparent,stroke:#888,stroke-dasharray:5 5
    style R fill:transparent
```

[Tailcat](platforms/native/tailcat/tailcat.go) uses a [DERP relay](https://github.com/tailscale/tailcat/blob/v0.8.0/README.md)
for the initial handshake. Once the peers connect directly over UDP, sync traffic
bypasses the relay. If a direct path is unavailable, DERP can still forward the
WireGuard-encrypted packets. Only the peers can read their contents.

### How a saved preference travels between phones

Suppose your iPhone is a group owner. When you save a preference on it, Orb updates the
[memory vault](plugins/memory/sync.go) and signs a record containing its size and digest.
Your Android device can [fetch the encrypted vault](mitosis/sync.go) from the iPhone or
any other group member that holds it. It verifies the vault against the signed record
before decrypting it. A new session on Android can now use that preference.

Mitosis uses separate vaults for memory, eligible credentials, remote MCP configurations
and defaults. Refreshing an OAuth token leaves the memory vault untouched.

Each peer has an Ed25519 identity and can forward [signed records](mitosis/discovery.go).
Multiple owners can admit devices and publish changes independently. When they reconnect,
they merge versioned entries, including deletions.

### Pairing and network access

When you pair by short code, a temporary node hands out the invitation once.
You still approve the new device’s fingerprint on the inviting device.

Browsers use WebSockets. If you use a hosted model, its provider receives the prompt
and relevant context. [Transport and access details](docs/deployments.md#connecting-deployments-with-mitosis).

### Test it yourself

From the repository root with Go 1.27.4 or newer, run these two tests. They use local peers
and need no model account.

```sh
go test ./mitosis -run '^(TestSyncOwnersLiveWithoutEachOther|TestStressMultiPeerMesh)$' -count=1 -v
```

| Test | What to look for |
| --- | --- |
| [Independent owners](mitosis/sync_test.go) | Three in-memory peers exercise ownership changes, offline updates and conflicting removals. |
| [Mesh under load](mitosis/mesh_stress_test.go) | Four peers stream events across 24 concurrent instances over loopback TCP. One link drops, an instance restarts, and the reconnecting peer catches up. |

![Orb CLI showing the results of the independent owner and four-peer mesh tests with tool output expanded](docs/img/orb-mesh-tests.png)

## Claude Code and Google Antigravity

Ask Claude Code to investigate a failing test. Switch to Antigravity in the model picker
for a second opinion, then use a native Orb model to draft the pull request.
Orb keeps a single conversation history. A model that takes over is told what the others said;
[long tool results are shortened](plugins/antigravity/handoff.go) when it would not fit.

Install and sign in to the CLI you want on the machine running the session.
Enable either plugin or both.

| Integration | Requirements | Enable in Orb |
| --- | --- | --- |
| [Claude Code](plugins/claudesessions) | The `claude` CLI and Node.js with npm. Orb uses the official Claude Agent SDK. | `orb plugins enable claude-sessions` |
| [Google Antigravity](plugins/antigravity) | The `agy` CLI, signed in to a Google account. Orb communicates with it through `agy acp`. | `orb plugins enable antigravity` |

Each CLI handles its own sign-in. Syncing Orb’s settings does not install these tools or sign you in on another machine.

## How Orb runs on each platform

Orb started as Ordalie’s Go port of [Mario Zechner’s Pi coding agent](https://pi.dev).
The same Go core runs on desktop, mobile and the web. Each host supplies the tools
available to the agent.

### Local execution on Android and iOS

Start a local session and ask Orb to fix a failing test. The agent edits files on the phone.
Open the in-app terminal to rerun the test against those same files. Pairing is optional.
With Mitosis, an authorized desktop can even follow and control the session running on the phone.

The project’s dependencies and build tools must support the phone’s Linux environment.
If you use a hosted model, inference still happens at the provider.

- **[Android](platforms/android/README.md)** runs the Orb CLI as a native executable inside the app sandbox. On first launch the app downloads and verifies the Termux base system. The terminal and Orb’s Bash tool use that environment through PRoot. The Go core runs outside PRoot. You can use `pkg` and `apt` without installing the Termux app.
- **[iOS and iPadOS](platforms/ios/README.md)** link the Go core into the SwiftUI app as a static library. An embedded Alpine Linux environment runs through iSH-ARM64 and shares its workspace with the app.

![Orb for iOS showing sessions across four devices, a code review and the terminal on a paired MacBook Pro](docs/img/orb-mobile.png)

*In these [iOS demo sessions](platforms/apple/Sources/OrbKit/DemoFixture.swift), the iPhone runs the Alpine log parser. The conversation and terminal shown here run on the paired MacBook Pro.*

### Desktop and browser

Orb Desktop uses [MyGo](https://github.com/egoist/mygo) for its native interface on macOS, Linux and Windows.
The local CLI runs the agent and its tools. A standalone browser tab runs Orb in WebAssembly.
It provides a filesystem but no process runner, so Orb leaves shell commands out of the model’s tool list.

| Host capability | What it enables |
| --- | --- |
| `FS` | Read, write, edit and search files |
| `FS` + `Exec` | Shell commands, process-based MCP servers and JavaScript extensions with a compatible runtime |
| `Store` | Persistent settings, credentials and model catalogs |
| `Env` | Provider configuration supplied by the host |

[The conformance scenario](conformance/scenario) replays a scripted session across hosts and
compares its files, session history and journal. See [the deployment matrix](docs/deployments.md)
for the capabilities and maturity of each target.

## Install the CLI

On macOS or Linux (x86-64 or ARM64), the [installer](scripts/install.sh) checks the
release archive against the published checksum and installs `orb` in `~/.local/bin`.

```sh
curl -fsSL https://raw.githubusercontent.com/OrdalieTech/orb/main/scripts/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
```

Set `ORB_INSTALL_DIR` to change the destination. You can also build from source with
[Go](go.mod) using `go install github.com/OrdalieTech/orb/cmd/orb@latest`.
For Windows, see [the build instructions](docs/deployments.md#windows).

### Try it on your notes

Open a folder of notes you trust. Sign in with a provider such as Anthropic or use an existing
`ANTHROPIC_API_KEY` or `OPENAI_API_KEY` environment variable.

```sh
orb login anthropic  # Skip this if you already set an API key
orb -p "Summarize the Markdown notes in this folder. List open questions and cite the source files."
```

Use `orb` for an interactive session. The `-p` example prints a single answer and exits.

## Pair a phone

1. Run `orb mitosis` on the computer that hosts your session.
2. On iPhone, open **Mitosis → Pair a device**. Scan the QR code or paste the invitation.
3. Check the fingerprint and approve the pairing on the computer.
4. Open **Overview** on the phone and select a conversation on that computer.

To follow a server session, pair your phone with that server. The server must be online to run commands.

## Choose an app

- **[Web](https://orb.ordalie.com/)** · Open a local WebAssembly workspace and add a provider key. Pairing is optional. The standalone tab has file tools but no shell.
- **[iPhone and iPad](platforms/ios/README.md)** · Run Orb locally with embedded Alpine Linux, or connect to a paired machine. [TestFlight](https://testflight.apple.com/join/ejd8upJr).
- **[Android](https://github.com/OrdalieTech/orb/releases/latest)** · Download the signed ARM64 APK from the release assets.
- **[Desktop](platforms/desktop/README.md)** · Build the native UI for macOS, Linux or Windows and connect it to your local CLI.

See [deployments](docs/deployments.md) for platform status, containers, servers and Cloudflare Workers.

## Run a session without an API key

From a checkout with Go 1.27.4 or newer, run the smallest SDK example.

```sh
go run ./agent/examples/01_minimal
```

It uses a scripted provider. The example prints a canned reply and the session messages
as JSON, so you can inspect what the SDK records before connecting a model.
[Read the example](agent/examples/01_minimal/main.go) or [bring your own tools](agent/examples/05_tools).

## Coming from Pi?

Orb and `pi` can coexist. Orb leaves Pi’s directories alone. It uses `~/.orb/agent`
(override with `ORB_AGENT_DIR`), project-local `.orb`, and `~/.orb/state/orb.db` for
native CLI sessions and credentials. The SDK defaults to file storage.

- Move a session into Orb with `orb storage import <session.jsonl>`.
- Export a native session with `orb storage export <session-id> <output.jsonl>`.
- Use `--pi-files` for compatible file storage in a separate state directory.
- Before upgrading an older Orb installation, close running Orb and Mitosis processes.
  See [storage and migration](docs/sdk.md#session-management) and [the upgrade notes](CHANGELOG.md#080---2026-09-21).

Orb checks compatibility against the Pi release pinned in [UPSTREAM.lock](UPSTREAM.lock).
The [decision record](docs/DECISIONS.md) documents intentional differences.

### Try an extension

Orb can load many Pi TypeScript extensions through Node.js or Bun. Review any extension
before running it. This example comes from the pinned Pi revision.

```sh
curl -fsSLO https://raw.githubusercontent.com/earendil-works/pi/867444aa64f64a5dd69efe74a620530fa5fd37ea/packages/coding-agent/examples/extensions/pirate.ts
orb --extension ./pirate.ts
```

Enter `/pirate` in the terminal UI. See the [extension compatibility results](conformance/extensions)
for tested packages and limitations.

## Plugins and updates

Use `/plugins`, `/permissions` and `/mcp` in the terminal UI, or `orb plugins` and `orb mcp`
from a shell. [Plugin reference](docs/plugins.md).

Run `orb update` for the latest verified release. If you installed with Homebrew, Nix or Snap,
update through that package manager. [Release notes](CHANGELOG.md).

## License and credits

Orb is developed by Ordalie and released under the [MIT license](LICENSE).

Thanks to [EGOIST](https://github.com/egoist) for building [MyGo](https://github.com/egoist/mygo), the framework behind Orb’s native desktop interface.

The original [Pi coding agent](https://pi.dev) is © Mario Zechner, also under MIT.

Special thanks to the [Tailscale](https://tailscale.com/) team for [Tailcat](https://github.com/tailscale/tailcat).

[Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) · [Source archives](https://github.com/OrdalieTech/orb/releases)
