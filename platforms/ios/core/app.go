//go:build ios && appshell

// The iOS app's orb: cmd/orb built as a c-archive with platforms/ios/core/*.go overlaid into it
// (platforms/ios/build.sh, go build -overlay -tags appshell[,ish]), since iOS runs no child binary
// of its own; cgo stays strictly inside this app shell (P2).
//
// Unlike a remote-only client, this runs a full standalone Orb instance locally on the iPhone:
// `orb mitosis run` (with in-process host.launch, host.login, host.accounts, host.models,
// host.plugins, host.mcp, host.fs, and iSH-ARM64 host.terminal), native Go file/search/web/memory
// tools, embedded Alpine Linux for bash + interactive terminal, and `orb app` over two pipes.
package main

import "C"

import (
	"cmp"
	"context"
	"fmt"
	"hash/crc32"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/OrdalieTech/orb/agent/tools"
	"github.com/OrdalieTech/orb/engine/harness"
	"github.com/OrdalieTech/orb/platforms/native/mitosis/daemon"
)

// The Mitosis profile's sockets must fit in sun_path (103 bytes): a short profile name under the
// app's Library fits on a device, through /var rather than /private/var; the simulator's
// container is too deep, and unsandboxed, so /tmp.
const profile = "p"

const iosBriefMark = "<!-- written by the Orb iOS app; replace it to write your own -->"

var (
	iosStartOnce sync.Once
	iosWorkspace string
	iosStatusMu  sync.RWMutex
	iosLinuxNote string
)

func setIOSLinuxStatus(msg string) {
	iosStatusMu.Lock()
	iosLinuxNote = msg
	iosStatusMu.Unlock()
}

func getIOSLinuxStatus() string {
	iosStatusMu.RLock()
	defer iosStatusMu.RUnlock()
	return iosLinuxNote
}

func ensureIOSDefaultSettings(agentDir string) {
	settingsPath := filepath.Join(agentDir, "settings.json")
	if _, err := os.Stat(settingsPath); err == nil || !os.IsNotExist(err) {
		return
	}
	_ = os.MkdirAll(agentDir, 0o700)
	_ = os.WriteFile(settingsPath, []byte("{\"plugins\":{\"memory\":true}}\n"), 0o600)
}

func writeIOSAgentBrief(agentDir, workspace string) {
	briefPath := filepath.Join(agentDir, "AGENTS.md")
	if raw, err := os.ReadFile(briefPath); err == nil && !strings.HasPrefix(string(raw), iosBriefMark) {
		return
	}
	_ = os.MkdirAll(agentDir, 0o755)
	body := iosBriefMark + "\n" + fmt.Sprintf(`You run locally on this iPhone as a standalone Orb instance with a full embedded ARM64 Alpine Linux environment (iSH-ARM64).
- Your workspace is %s (mounted inside Linux bash and Terminal at /workspace, and visible in the iOS Files app).
- File tools (read, write, edit, ls, find, grep) run natively on iOS at full speed and share the exact same /workspace files as Linux bash.
- Inside Linux bash, bash, curl, git, jq, and TLS CA certificates are pre-installed — you can download from HTTPS freely, run scripts, use git, and install any additional Alpine packages with `+"`apk add <pkg>`"+` (e.g. python3, nodejs, openssh-client, ripgrep).
- Persistent cross-device memory is enabled via the memory plugin, and you are a full Mitosis peer: paired devices can view and drive sessions here, and you can reach paired machines with the agents tool when Mitosis is connected.
`, workspace)
	_ = os.WriteFile(briefPath, []byte(body), 0o600)
}

//export OrbLinuxStatus
func OrbLinuxStatus(buf *C.char, cap C.int) C.int {
	if buf == nil || cap <= 0 {
		return 0
	}
	s := getIOSLinuxStatus()
	out := unsafe.Slice((*byte)(unsafe.Pointer(buf)), int(cap))
	n := copy(out[:int(cap)-1], s)
	out[n] = 0
	return C.int(n)
}

//export OrbApp
func OrbApp(home *C.char, deviceName *C.char, bundlePath *C.char, in, out C.int) C.int {
	stdin, stdout := os.NewFile(uintptr(in), "app-in"), os.NewFile(uintptr(out), "app-out")
	defer func() { _ = stdin.Close(); _ = stdout.Close() }()

	root := C.GoString(home)
	name := strings.TrimSpace(C.GoString(deviceName))
	if name == "" {
		name = "this iPhone"
	}
	bundle := ""
	if bundlePath != nil {
		bundle = C.GoString(bundlePath)
	}

	fits := func(dir string) bool { return len(dir+"/"+profile+"/attach.sock") <= 103 }
	mitosisDir := filepath.Join(root, "Library", "b")
	if !fits(mitosisDir) {
		mitosisDir = strings.TrimPrefix(mitosisDir, "/private")
	}
	if !fits(mitosisDir) {
		mitosisDir = fmt.Sprintf("/tmp/orb-%08x", crc32.ChecksumIEEE([]byte(root)))
	}

	libraryHome := filepath.Join(root, "Library")
	agentDir := filepath.Join(libraryHome, ".orb", "agent")
	stateHome := filepath.Join(libraryHome, ".orb", "state")
	workspace := filepath.Join(root, "Documents", "workspace")
	_ = os.MkdirAll(agentDir, 0o700)
	_ = os.MkdirAll(stateHome, 0o700)
	_ = os.Chmod(stateHome, 0o700)
	_ = os.MkdirAll(workspace, 0o755)
	_ = os.MkdirAll(filepath.Join(workspace, "cites"), 0o755)

	iosStartOnce.Do(func() {
		// Keep Go's heap compact under iOS jetsam limits while leaving headroom for iSH + SwiftUI.
		if os.Getenv("GOGC") == "" {
			debug.SetGCPercent(40)
		}
		if os.Getenv("GOMEMLIMIT") == "" {
			debug.SetMemoryLimit(380 << 20)
		}

		iosWorkspace = workspace
		// HOME points at the user's clean workspace (Documents/workspace, also mounted at
		// /workspace inside Alpine Linux and visible in iOS Files), while Orb's private state
		// stays tucked inside Library/.orb.
		_ = os.Setenv("HOME", workspace)
		_ = os.Setenv("ORB_AGENT_DIR", agentDir)
		_ = os.Setenv("ORB_STATE_HOME", stateHome)
		_ = os.Setenv("ORB_MITOSIS_HOME", mitosisDir)
		_ = os.Setenv("ORB_MITOSIS_PROFILE", profile)
		_ = os.Setenv("ORB_MITOSIS_NAME", name)
		_ = os.Chdir(workspace)
		setEntryIdentity()
		ensureIOSDefaultSettings(agentDir)
		writeIOSAgentBrief(agentDir, workspace)

		// Boot embedded ARM64 Alpine Linux (iSH) asynchronously so UI & Mitosis start immediately.
		startIOSLinux(root, bundle, workspace)

		// Wire in-process execution so this iPhone is a full standalone Orb host.
		platformLocalRunner = &daemon.LocalRunner{
			RunCLI: func(ctx context.Context, cwd string, ephemeral bool, argv []string, stdin io.Reader, stdout, stderr io.Writer) int {
				if cwd == "" {
					cwd = workspace
				}
				return runNativeCLI(ctx, argv, cliStreams{
					Stdin:     stdin,
					Stdout:    stdout,
					Stderr:    stderr,
					CWD:       cwd,
					Ephemeral: ephemeral,
				})
			},
			OpenTerminal: openIOSTerminal,
		}
		// Reuse Orb's core FileSystemToolsOptions (pure-Go find/ls/read/write/edit) and plug
		// embedded iSH-ARM64 Linux into the core BashOperations seam — zero duplicated tools.
		platformToolOptions = func(cwd string, opts *tools.ToolsOptions) *tools.ToolsOptions {
			if cwd == "" {
				cwd = workspace
			}
			if opts == nil {
				opts = &tools.ToolsOptions{}
			}
			opts.Find = tools.FileSystemToolsOptions(&harness.NodeExecutionEnv{CWD: cwd}).Find
			if bashOps := iosBashOperations(); bashOps != nil {
				opts.Bash = &tools.BashToolOptions{Operations: bashOps}
			}
			return opts
		}

		go func() {
			quiet := cliStreams{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: os.Stderr, CWD: workspace}
			for {
				runNativeCLI(context.Background(), []string{"mitosis", "run", "--profile", profile}, quiet)
				time.Sleep(time.Second)
			}
		}()
	})

	// Wait until in-process Mitosis has opened admin.sock.
	for range 300 {
		if c, err := net.Dial("unix", filepath.Join(mitosisDir, profile, "admin.sock")); err == nil {
			_ = c.Close()
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return C.int(runNativeCLI(context.Background(), []string{"app", "--profile", profile, "--name", cmp.Or(name, "this iPhone")}, cliStreams{
		Stdin:  stdin,
		Stdout: stdout,
		Stderr: os.Stderr,
		CWD:    workspace,
	}))
}
