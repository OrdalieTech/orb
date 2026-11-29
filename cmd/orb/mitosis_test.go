package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	attach "github.com/OrdalieTech/orb/agent/mitosis"
	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai/providers/faux"
	"github.com/OrdalieTech/orb/engine/harness"
	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/mitosis/protocol"
	"github.com/OrdalieTech/orb/platforms/native"
	nativemitosis "github.com/OrdalieTech/orb/platforms/native/mitosis"
	"github.com/OrdalieTech/orb/platforms/native/mitosis/daemon"
	"github.com/OrdalieTech/orb/platforms/native/sqlite"
	transport "github.com/OrdalieTech/orb/platforms/native/tailcat"
	"github.com/OrdalieTech/orb/tui"
)

// socketTempRoot keeps Unix socket paths under the 104-byte sun_path limit of
// long per-test temp paths; Windows has no /tmp and a short temp directory.
func socketTempRoot() string {
	if runtime.GOOS == "windows" {
		return ""
	}
	return "/tmp"
}

// A phone asks an Orb what `@` completes to, as its message box does: the session's skills,
// which insert their token, then the files in its folder; a path asks for files only.
func TestAPhoneCompletesAnAtToken(t *testing.T) {
	ctx := t.Context()
	b, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	phone, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = phone.Close() }()
	cwd := t.TempDir()
	if err = os.WriteFile(filepath.Join(cwd, "notes.md"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	manager, _ := session.InMemory(cwd)
	provider := faux.New(faux.Options{})
	skills := []agent.Skill{{Name: "review", Description: "Review a change", Content: "Read the diff.", FilePath: "/virtual/SKILL.md"}}
	host, err := agent.NewAgentSessionRuntime(ctx, agent.AgentSessionOptions{CWD: cwd, AgentDir: t.TempDir(), SessionManager: manager, Model: provider.GetModel(), StreamFn: provider.StreamSimple, Resources: &agent.Resources{Skills: skills}})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Dispose(ctx)
	enrolled, token, err := b.Enroll("test")
	if err != nil {
		t.Fatal(err)
	}
	a, err := attach.Attach(ctx, host, attach.Options{InstanceID: enrolled.ID, Store: &document.Memory{}, Authorize: b.Authorize, Complete: completeAt})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	gen, err := b.Attach(enrolled.ID, token, protocol.NewID(), mitosis.NewLocal(a.Invoke))
	if err != nil {
		t.Fatal(err)
	}
	if err = a.SetGeneration(gen); err != nil {
		t.Fatal(err)
	}
	if err = b.AddGrant(mitosis.Grant{Principal: phone.Principal(), Permissions: []string{"agent.prompt"}}); err != nil {
		t.Fatal(err)
	}
	complete := func(query string) string {
		raw, err := b.Call(ctx, phone.Principal(), mitosis.Call{InstanceID: enrolled.ID, Service: protocol.Service, Method: "complete", Args: mitosis.JSON(map[string]string{"query": query})})
		if err != nil {
			t.Fatal(query, err)
		}
		return string(raw)
	}
	if got := complete("rev"); !strings.Contains(got, `"text":"/skill:review","label":"review","detail":"Review a change"`) {
		t.Fatal(got)
	}
	if got := complete("note"); !strings.Contains(got, `"text":"@notes.md"`) || strings.Contains(got, "skill") {
		t.Fatal(got)
	}
	if got := complete("./"); strings.Contains(got, "skill") {
		t.Fatal(got)
	}
}

func TestMitosisRuntimeReceiptReconnectAndSessionFence(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	bStore := &document.Memory{}
	b, err := mitosis.Open(bStore, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	phone, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = phone.Close() }()
	cwd := t.TempDir()
	manager, _ := session.InMemory(cwd)
	provider := faux.New(faux.Options{TokenSize: faux.FixedTokenSize(1000)})
	provider.SetResponses([]faux.ResponseStep{faux.AssistantMessage("remote answer")})
	host, err := agent.NewAgentSessionRuntime(ctx, agent.AgentSessionOptions{CWD: cwd, AgentDir: t.TempDir(), SessionManager: manager, Model: provider.GetModel(), StreamFn: provider.StreamSimple})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Dispose(ctx)
	enrolled, token, err := b.Enroll("test")
	if err != nil {
		t.Fatal(err)
	}
	a, err := attach.Attach(ctx, host, attach.Options{InstanceID: enrolled.ID, Store: &document.Memory{}, Authorize: b.Authorize})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	gen, err := b.Attach(enrolled.ID, token, protocol.NewID(), mitosis.NewLocal(a.Invoke))
	if err != nil {
		t.Fatal(err)
	}
	if err = a.SetGeneration(gen); err != nil {
		t.Fatal(err)
	}
	if err = b.AddGrant(mitosis.Grant{Principal: phone.Principal(), Permissions: []string{"agent.inspect", "agent.prompt", "agent.session.manage"}}); err != nil {
		t.Fatal(err)
	}
	control, _ := host.EnableControl()
	target := control.Target()
	call := mitosis.Call{InstanceID: enrolled.ID, Service: protocol.Service, Method: "prompt", SessionID: target.SessionID, Expected: mitosis.Expected{Generation: gen, Revision: target.Revision}, OperationID: protocol.NewID(), Args: mitosis.JSON(map[string]string{"text": "hello"})}
	raw, err := b.Call(ctx, phone.Principal(), call)
	if err != nil {
		t.Fatal(err)
	}
	var receipt mitosis.Receipt
	_ = json.Unmarshal(raw, &receipt)
	if receipt.Status != "accepted" {
		t.Fatal(string(raw))
	}
	get := mitosis.JSON(map[string]any{"principal": phone.Principal(), "params": map[string]string{"instance_id": enrolled.ID, "operation_id": call.OperationID}})
	for receipt.Status == "accepted" || receipt.Status == "running" {
		select {
		case <-ctx.Done():
			t.Fatal("receipt did not finish")
		case <-time.After(time.Millisecond):
		}
		raw, err = a.Invoke(ctx, "operations.get", get)
		if err != nil {
			t.Fatal(err)
		}
		_ = json.Unmarshal(raw, &receipt)
	}
	if receipt.Status != "succeeded" {
		t.Fatal(string(raw))
	}
	b.Detach(enrolled.ID, gen)
	next, err := b.Attach(enrolled.ID, token, protocol.NewID(), mitosis.NewLocal(a.Invoke))
	if err != nil {
		t.Fatal(err)
	}
	_ = a.SetGeneration(next)
	raw, err = b.Call(ctx, phone.Principal(), call)
	if err != nil {
		t.Fatal("old-generation identical retry rejected", err)
	}
	_ = json.Unmarshal(raw, &receipt)
	if receipt.Status != "succeeded" {
		t.Fatal(string(raw))
	}
	call.Args = mitosis.JSON(map[string]string{"text": "different"})
	if _, err = b.Call(ctx, phone.Principal(), call); mitosis.Code(err) != "operation_conflict" {
		t.Fatal(err)
	}
	call.OperationID = protocol.NewID()
	if _, err = b.Call(ctx, phone.Principal(), call); mitosis.Code(err) != "stale_target" {
		t.Fatal(err)
	}
	_ = b.Close()
	if _, err = host.NewSession(ctx, nil); err != nil {
		t.Fatal("mitosis owned runtime", err)
	}
}

// This separate live fixture uses no model credentials and never touches the
// owner's profiles. Run the compiled test binary with an isolated mitosis home.
func TestMitosisLiveAttach(t *testing.T) {
	if os.Getenv("ORB_MITOSIS_LIVE_ATTACH") != "1" {
		t.Skip("native live fixture")
	}
	root := os.Getenv("ORB_MITOSIS_HOME")
	if !filepath.IsAbs(root) {
		t.Fatal("isolated ORB_MITOSIS_HOME required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	agentDir := os.Getenv(config.EnvAgentDir)
	if !filepath.IsAbs(agentDir) {
		t.Fatal("isolated agent directory required")
	}
	state, err := openNativeState(ctx, agentDir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = state.Close() }()
	ctx = context.WithValue(ctx, nativeStateKey{}, state)
	for n := 0; n < 20; n++ {
		cwd := filepath.Join(root, "runtime", fmt.Sprint(n))
		if err := os.MkdirAll(cwd, 0700); err != nil {
			t.Fatal(err)
		}
		provider := faux.New(faux.Options{TokenSize: faux.FixedTokenSize(1000)})
		provider.SetResponses([]faux.ResponseStep{faux.AssistantMessage("live mitosis answer")})
		saved, err := state.Sessions().List(ctx, harness.SessionListOptions{CWD: cwd})
		if err != nil {
			t.Fatal(err)
		}
		var stored *harness.Session
		if len(saved) > 0 {
			stored, err = state.Sessions().Open(ctx, saved[0])
		} else {
			stored, err = state.Sessions().Create(ctx, harness.SessionCreateOptions{CWD: cwd})
		}
		if err != nil {
			t.Fatal(err)
		}
		manager, err := session.FromHarnessStorage(stored.Storage(), session.WithHarnessRepo(state.Sessions()))
		if err != nil {
			t.Fatal(err)
		}
		host, err := agent.NewAgentSessionRuntime(ctx, agent.AgentSessionOptions{SessionManager: manager, CWD: cwd, AgentDir: cwd, Model: provider.GetModel(), StreamFn: provider.StreamSimple})
		if err != nil {
			t.Fatal(err)
		}
		defer host.Dispose(context.Background())
		detach, err := attachEnabledMitosis(ctx, host, CLIArgs{native: state, MitosisProfile: "personal", InstanceAlias: fmt.Sprintf("live-%02d", n), mitosisLink: &cliMitosisLink{}}, nil, os.Stderr)
		if err != nil {
			t.Fatal(err)
		}
		defer detach()
	}
	fmt.Println("LIVE_ATTACH_READY")
	<-ctx.Done()
}

type mitosisScriptUI struct {
	extensions.NoopUI
	t       *testing.T
	actions []string
	screens []string
	status  []string
	observe func(*mitosisSettingsPanel)
}

func (*mitosisScriptUI) Width() int  { return 80 }
func (*mitosisScriptUI) Height() int { return 24 }
func (*mitosisScriptUI) Invalidate() {}
func (ui *mitosisScriptUI) SetStatus(_ string, value *string) {
	if value != nil {
		ui.status = append(ui.status, *value)
	}
}
func (ui *mitosisScriptUI) Custom(_ context.Context, factory extensions.CustomFactory, _ *extensions.CustomOptions) (any, bool, error) {
	ui.t.Helper()
	if len(ui.actions) == 0 {
		ui.t.Fatal("unexpected Mitosis screen")
	}
	action := ui.actions[0]
	ui.actions = ui.actions[1:]
	var result any
	component, err := factory(ui, ui.Theme(), nil, func(value any) { result = value })
	if err != nil {
		return nil, false, err
	}
	panel := component.(*mitosisSettingsPanel)
	defer panel.Dispose()
	if ui.observe != nil {
		ui.observe(panel)
	}
	ui.screens = append(ui.screens, strings.Join(panel.Render(80), "\n"))
	if action == "back" || action == "close" {
		panel.HandleInput(tui.KeyEvent{Raw: "\x1b"})
		return result, true, nil
	}
	for i := 0; i < 30; i++ {
		panel.mu.Lock()
		panel.list.ListSelectRow(i)
		selected := panel.list.SelectedValue()
		panel.mu.Unlock()
		if selected == action {
			panel.HandleInput(tui.KeyEvent{Raw: "\r"})
			return result, true, nil
		}
	}
	ui.t.Fatalf("action %q missing from screen:\n%s", action, ui.screens[len(ui.screens)-1])
	return nil, false, nil
}

func TestMitosisManagementNavigatesAndStopsNativeService(t *testing.T) {
	root, err := os.MkdirTemp(socketTempRoot(), "orb-mitosis-ui-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(root) }()
	t.Setenv("ORB_MITOSIS_HOME", root)
	dir := filepath.Join(root, "personal")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	token := "local-owner-token"
	if err := os.WriteFile(filepath.Join(dir, "admin.token"), []byte(token), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	service, stop := context.WithCancel(t.Context())
	defer stop()
	closeServer, err := nativemitosis.Listen(service, filepath.Join(dir, "admin.sock"), b, token, func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		if method == "stop" {
			time.AfterFunc(10*time.Millisecond, stop)
			return mitosis.JSON(struct{}{}), nil
		}
		return b.Admin(ctx, method, params)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer closeServer()
	settings, err := config.NewSettingsManager(t.TempDir(), config.WithAgentDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	var configured []bool
	link := &cliMitosisLink{configure: func(enabled bool) error { configured = append(configured, enabled); return nil }}
	registry := extensions.NewRegistry(t.TempDir())
	if err := registry.Register("mitosis", mitosisExtension(CLIArgs{mitosisLink: link}, settings)); err != nil {
		t.Fatal(err)
	}
	ui := &mitosisScriptUI{t: t, actions: []string{"Start", "page:add", "back", "Status", "Stop", "close"}}
	observed := false
	ui.observe = func(panel *mitosisSettingsPanel) {
		if observed {
			return
		}
		observed = true
		if err := b.SavePeer(b.PeerID(), "test-locator"); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(2 * time.Second)
		for !strings.Contains(strings.Join(panel.Render(80), "\n"), mitosisDeviceLabel(b.PeerID(), nil)) {
			if time.Now().After(deadline) {
				t.Fatal("new device did not appear while the home screen stayed open")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	reloads := 0
	runner := extensions.NewRunner(registry, extensions.RunnerOptions{Mode: extensions.ModeTUI, UI: ui, CommandActions: &extensions.CommandActions{Reload: func(context.Context) error { reloads++; return nil }}, ErrorHandler: func(err extensions.ExtensionError) { t.Error(err) }})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	runner.ExecuteCommand(ctx, "mitosis", "")
	if len(configured) != 2 || !configured[0] || configured[1] || settings.GetPlugins()["mitosis"] || reloads != 1 {
		t.Fatalf("configured=%v settings=%v reloads=%d", configured, settings.GetPlugins(), reloads)
	}
	if !strings.Contains(ui.screens[0], "○ Off here") {
		t.Fatalf("initial screen when daemon runs without plugin enabled should not claim Mitosis is on:\n%s", ui.screens[0])
	}
	if !strings.Contains(ui.screens[len(ui.screens)-1], "Enable Mitosis") {
		t.Fatal("screen did not reflect stopped service")
	}
	if got := strings.Join(ui.status, " "); got != "● ○" {
		t.Fatalf("footer dot = %q, want on after start then off after stop", got)
	}
}

func TestMitosisExtensionRegistersAgentsToolOnlyWhenEnabled(t *testing.T) {
	settings, err := config.NewSettingsManager(t.TempDir(), config.WithAgentDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	off := extensions.NewRegistry(t.TempDir())
	if err := off.Register("mitosis", mitosisExtension(CLIArgs{}, settings)); err != nil {
		t.Fatal(err)
	}
	if extensions.NewRunner(off, extensions.RunnerOptions{}).ToolDefinition("agents") != nil {
		t.Fatal("agents tool registered while mitosis plugin is off")
	}
	settings.SetPluginEnabled("mitosis", true)
	on := extensions.NewRegistry(t.TempDir())
	if err := on.Register("mitosis", mitosisExtension(CLIArgs{}, settings)); err != nil {
		t.Fatal(err)
	}
	if extensions.NewRunner(on, extensions.RunnerOptions{}).ToolDefinition("agents") == nil {
		t.Fatal("agents tool not registered while mitosis plugin is on")
	}
}

func TestMitosisDeviceLabelPrefersPeerName(t *testing.T) {
	peer := "orb:ed25519:DF5dC9WqssPNO76eEYPcFNXm8ecV8ruSAmM0TD5bzt8"
	if got := mitosisDeviceLabel(peer, map[string]string{peer: "fedora"}); got != "fedora" {
		t.Fatalf("label with name = %q, want fedora", got)
	}
	if got := mitosisDeviceLabel(peer, nil); got != "Device DF5dC9Wqss" {
		t.Fatalf("fallback label = %q, want Device DF5dC9Wqss", got)
	}
}

func TestMitosisSSHArgumentsKeepHostVerificationAndQuoteRemoteCommand(t *testing.T) {
	for _, target := range []string{"", "-oProxyCommand=bad", "host;touch /tmp/bad", "user@host command", "user@$(bad)"} {
		if _, err := daemon.SSHCommand(target, "orb", "personal"); err == nil {
			t.Fatalf("unsafe SSH target accepted: %q", target)
		}
	}
	args, err := daemon.SSHCommand("user@server", "/opt/Orb's tools/orb", "personal", "pair", "approve", "invitation", "peer")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"-oStrictHostKeyChecking=yes", "-oBatchMode=yes", "-oClearAllForwardings=yes"} {
		if !strings.Contains(joined, want) {
			t.Fatal("missing SSH safeguard", want)
		}
	}
	// Let a real shell decode the remote quoting without executing a remote command.
	command := strings.TrimPrefix(args[len(args)-1], "exec ")
	output, err := exec.Command("sh", "-c", "set -- "+command+`; printf '%s\n' "$@"`).Output()
	if err != nil {
		t.Fatal(err)
	}
	want := "/opt/Orb's tools/orb\nmitosis\n--profile\npersonal\npair\napprove\ninvitation\npeer\n"
	if string(output) != want {
		t.Fatalf("remote arguments changed: %q", output)
	}
}

type pairingTestUI struct {
	extensions.NoopUI
	action       string
	shown        func(string)
	approve      bool
	confirmation string
	qr           bool // a QR code was drawn under the panel
}

func (*pairingTestUI) Width() int  { return 80 }
func (*pairingTestUI) Height() int { return 24 }
func (*pairingTestUI) Invalidate() {}
func (ui *pairingTestUI) Custom(ctx context.Context, f extensions.CustomFactory, _ *extensions.CustomOptions) (any, bool, error) {
	done := make(chan any, 1)
	var once sync.Once
	component, err := f(ui, ui.Theme(), nil, func(value any) { once.Do(func() { done <- value }) })
	if err != nil {
		return nil, false, err
	}
	panel, _ := component.(*mitosisSettingsPanel)
	if q, ok := component.(*qrPanel); ok {
		panel, ui.qr = q.mitosisSettingsPanel, strings.Contains(strings.Join(q.Render(80), "\n"), "▀")
	}
	defer panel.Dispose()
	_ = panel.Render(80)
	action := ui.action
	ui.action = ""
	if action == "close" {
		panel.HandleInput(tui.KeyEvent{Raw: "\x1b"})
	}
	if action == "qr" {
		ui.action = "copy"
		panel.HandleInput(tui.KeyEvent{Raw: "\r"})
	}
	if action == "show" {
		panel.list.ListSelectRow(2)
		panel.HandleInput(tui.KeyEvent{Raw: "\r"})
	}
	if action == "copy" {
		ui.action = "show"
		panel.list.ListSelectRow(1)
		panel.HandleInput(tui.KeyEvent{Raw: "\r"})
	}
	select {
	case value := <-done:
		return value, true, nil
	case <-ctx.Done():
		return nil, false, ctx.Err()
	}
}
func (ui *pairingTestUI) Editor(_ context.Context, _ string, text *string) (string, bool, error) {
	if ui.shown != nil {
		ui.shown(*text)
	}
	return "", false, nil
}
func (ui *pairingTestUI) Confirm(_ context.Context, _ string, text string, _ *extensions.DialogOptions) (bool, error) {
	ui.confirmation = text
	return ui.approve, nil
}

func TestGuidedShareWaitsForClaimAndRequiresApproval(t *testing.T) {
	bin := t.TempDir()
	copied := filepath.Join(bin, "copied")
	switch runtime.GOOS {
	case "windows":
		// clip.exe cannot be faked with a batch file that preserves stdin bytes.
		build := exec.CommandContext(t.Context(), "go", "build", "-o", filepath.Join(bin, "clip.exe"), "./testdata/fakeclip")
		if output, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build fake clip: %v\n%s", err, output)
		}
		// Defender can hold a new executable's first run past the clipboard's
		// 5-second limit; that run must not count against the pairing timeout.
		warm := exec.CommandContext(t.Context(), filepath.Join(bin, "clip.exe"))
		warm.Env = append(os.Environ(), "ORB_TEST_CLIPBOARD="+copied)
		if output, err := warm.CombinedOutput(); err != nil {
			t.Fatalf("run fake clip: %v\n%s", err, output)
		}
	default:
		command := "xclip"
		if runtime.GOOS == "darwin" {
			command = "pbcopy"
		}
		if err := os.WriteFile(filepath.Join(bin, command), []byte("#!/bin/sh\ncat > \"$ORB_TEST_CLIPBOARD\"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ORB_TEST_CLIPBOARD", copied)
	for _, name := range []string{"SSH_CONNECTION", "SSH_CLIENT", "MOSH_CONNECTION", "WAYLAND_DISPLAY", "XDG_SESSION_TYPE", "TERMUX_VERSION"} {
		t.Setenv(name, "")
	}
	t.Setenv("DISPLAY", ":test")
	for _, approve := range []bool{false, true} {
		t.Run(fmt.Sprint(approve), func(t *testing.T) {
			b, err := mitosis.Open(&document.Memory{}, true)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = b.Close() }()
			other, err := mitosis.Open(&document.Memory{}, true)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = other.Close() }()
			inv, err := b.Invite([]mitosis.Grant{{Permissions: []string{"agent.inspect"}}})
			if err != nil {
				t.Fatal(err)
			}
			inv.Locator = "private-locator"
			x, y := net.Pipe()
			server := protocol.NewConn(y, b.Admin)
			client := protocol.NewConn(x, nil)
			defer func() { _ = client.Close(); _ = server.Close() }()
			ui := &pairingTestUI{action: "qr", approve: approve, shown: func(code string) {
				clipboard, err := os.ReadFile(copied)
				if err != nil || string(clipboard) != code {
					t.Fatal("Copy invitation did not copy the complete invitation shown in the editor")
				}
				parsed, err := mitosis.ParseInvitation(code)
				if err != nil {
					t.Error(err)
					return
				}
				if _, err = b.Claim(other.PeerID(), parsed.ID, parsed.Token); err != nil {
					t.Error(err)
				}
			}}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			if err := shareMitosisInvitation(ctx, ui, client, inv); err != nil {
				t.Fatal(err)
			}
			status, err := b.PairStatus(other.PeerID(), inv.ID)
			if err != nil {
				t.Fatal(err)
			}
			if (status.Status == "approved") != approve {
				t.Fatal("approval choice ignored")
			}
			if !ui.qr {
				t.Fatal("Show QR code drew no QR code")
			}
			if !strings.Contains(ui.confirmation, other.PeerID()) || !strings.Contains(ui.confirmation, "agent.inspect") {
				t.Fatal("approval omitted identity or authority")
			}
		})
	}
}

func TestPairingWaitCancelsWorkAndRejectsDifferentInvitation(t *testing.T) {
	inv := mitosis.Invitation{ID: protocol.NewID(), PeerID: "expected", Expires: time.Now().Add(time.Minute).Unix()}
	stopped := make(chan struct{})
	_, err := waitMitosisPairing(t.Context(), &pairingTestUI{action: "close"}, "Pair", "Wait", inv, "", func(ctx context.Context) (mitosis.Invitation, error) {
		<-ctx.Done()
		close(stopped)
		return inv, ctx.Err()
	}, func(mitosis.Invitation) bool { return false })
	if err != context.Canceled {
		t.Fatalf("cancel=%v", err)
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("cancel left pairing work running")
	}
	_, err = waitMitosisPairing(t.Context(), &pairingTestUI{}, "Pair", "Wait", inv, "", func(context.Context) (mitosis.Invitation, error) {
		wrong := inv
		wrong.ID = protocol.NewID()
		return wrong, nil
	}, func(mitosis.Invitation) bool { return true })
	if err == nil || !strings.Contains(err.Error(), "identity") {
		t.Fatalf("substituted invitation accepted: %v", err)
	}
}

func TestMitosisCLIStopWaitsForDisconnection(t *testing.T) {
	root, err := os.MkdirTemp(socketTempRoot(), "orb-stop-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(root) }()
	t.Setenv("ORB_MITOSIS_HOME", root)
	dir := filepath.Join(root, "personal")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "admin.token"), []byte("owner"), 0600); err != nil {
		t.Fatal(err)
	}
	service, stop := context.WithCancel(t.Context())
	defer stop()
	closeServer, err := nativemitosis.Listen(service, filepath.Join(dir, "admin.sock"), nil, "owner", func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		time.AfterFunc(100*time.Millisecond, stop)
		return mitosis.JSON(struct{}{}), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer closeServer()
	var output, errors bytes.Buffer
	if code := runMitosisCommand(t.Context(), []string{"stop"}, cliStreams{Stdout: &output, Stderr: &errors}); code != 0 {
		t.Fatalf("stop: %s", errors.String())
	}
	select {
	case <-service.Done():
	default:
		t.Fatal("stop returned while the old service still accepts connections")
	}
}

// fakeMitosisOwner serves the owner API of profile "personal" from handle.
func fakeMitosisOwner(t *testing.T, handle func(method string, params json.RawMessage) (json.RawMessage, error)) {
	t.Helper()
	root, err := os.MkdirTemp(socketTempRoot(), "orb-pipe-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	t.Setenv("ORB_MITOSIS_HOME", root)
	// Pairing writes this machine's settings (the mitosis plugin): never the developer's own.
	t.Setenv(config.EnvAgentDir, filepath.Join(root, "agent"))
	t.Setenv("ORB_STATE_HOME", filepath.Join(root, "state"))
	dir := filepath.Join(root, "personal")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "admin.token"), []byte("owner"), 0600); err != nil {
		t.Fatal(err)
	}
	closeServer, err := nativemitosis.Listen(t.Context(), filepath.Join(dir, "admin.sock"), nil, "owner", func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		return handle(method, params)
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeServer)
}

func TestAStopMarkerNeverKeepsOrbFromARunningMitosis(t *testing.T) {
	fakeMitosisOwner(t, func(method string, _ json.RawMessage) (json.RawMessage, error) {
		return mitosis.JSON(struct{}{}), nil
	})
	if err := os.WriteFile(filepath.Join(os.Getenv("ORB_MITOSIS_HOME"), "personal", "stopped"), []byte("stopped\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A systemd service runs the Mitosis while an earlier `orb mitosis stop` left its marker.
	if err := startMitosis(t.Context(), "personal", false); err != nil {
		t.Fatalf("an Orb could not attach to the running Mitosis: %v", err)
	}
}

func TestMitosisPairApprovesOnlyAfterAnExplicitYes(t *testing.T) {
	offerShortCode = func(context.Context, string) (string, func(), error) { return "", nil, errors.New("offline") }
	t.Cleanup(func() { offerShortCode = transport.Offer })
	inv := mitosis.Invitation{ID: protocol.NewID(), PeerID: "orb:ed25519:me", Token: "secret", Locator: "here", Expires: time.Now().Add(time.Minute).Unix()}
	for _, answer := range []string{"y\n", "\n"} {
		approved := ""
		fakeMitosisOwner(t, func(method string, params json.RawMessage) (json.RawMessage, error) {
			switch method {
			case "status":
				claimed := inv
				claimed.Claimant = "orb:ed25519:phone"
				return mitosis.JSON(map[string]any{"pending": []mitosis.Invitation{claimed}}), nil
			case "invite":
				return mitosis.JSON(inv), nil
			case "approve":
				approved = string(params)
				return mitosis.JSON(struct{}{}), nil
			case "sync": // the approved device joins this Orb's group
				return mitosis.JSON(map[string]any{"self": inv.PeerID, "members": []string{inv.PeerID, "orb:ed25519:phone"}, "names": map[string]string{inv.PeerID: "laptop", "orb:ed25519:phone": "phone"}, "in_sync": true}), nil
			}
			return nil, mitosis.Fail("not_found")
		})
		var out, errs bytes.Buffer
		code := runMitosisCommand(t.Context(), nil, cliStreams{Stdin: strings.NewReader(answer), Stdout: &out, Stderr: &errs})
		if strings.Contains(out.String(), "▀") || !strings.Contains(out.String(), mitosis.InvitationCode(inv)) || !strings.Contains(out.String(), "orb:ed25519:phone") {
			t.Fatalf("output has a QR off a terminal, or lacks the code or claimant: %s %s", out.String(), errs.String())
		}
		if yes := answer == "y\n"; (code == 0) != yes || (approved != "") != yes || yes && (!strings.Contains(approved, `"claimant":"orb:ed25519:phone"`) || !strings.Contains(out.String(), "laptop and phone (orb:ed25519:phone) in sync, 2 devices.")) {
			t.Fatalf("answer %q: code %d approved %q output %s", answer, code, approved, out.String())
		}
	}
}

func TestMitosisJoinTrustsAndFollowsTheInviterOnceItApproves(t *testing.T) {
	b, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	inv, err := b.Invite(nil)
	if err != nil {
		t.Fatal(err)
	}
	inv.Locator = "there"
	polls, granted, joined := 0, "", ""
	fakeMitosisOwner(t, func(method string, params json.RawMessage) (json.RawMessage, error) {
		switch method {
		case "sync":
			if strings.Contains(string(params), "join") {
				joined = string(params)
			}
			if joined == "" {
				return nil, mitosis.Fail("not_found")
			}
			return mitosis.JSON(map[string]any{"self": "orb:ed25519:me", "owner": inv.PeerID, "members": []string{inv.PeerID, "orb:ed25519:me"}, "names": map[string]string{inv.PeerID: "laptop", "orb:ed25519:me": "box"}, "in_sync": true}), nil
		case "status":
			return mitosis.JSON(map[string]any{"peer_id": "orb:ed25519:me"}), nil
		case "join":
			return mitosis.JSON(inv), nil
		case "remote":
			polls++
			status := inv
			if polls > 1 {
				status.Status = "approved"
			}
			return mitosis.JSON(status), nil
		case "grant":
			granted = string(params)
			return mitosis.JSON(struct{}{}), nil
		}
		return nil, mitosis.Fail("not_found")
	})
	var out, errs bytes.Buffer
	if code := runMitosisCommand(t.Context(), []string{"join", mitosis.InvitationCode(inv)}, cliStreams{Stdout: &out, Stderr: &errs}); code != 0 {
		t.Fatalf("join: %s", errs.String())
	}
	// The inviter gets the conversations back, never the machine: that is the owner's own call.
	// This Orb, in no group yet, follows the inviter's.
	if polls != 2 || !strings.Contains(granted, inv.PeerID) || strings.Contains(granted, "host.launch") || !strings.Contains(joined, inv.PeerID) || !strings.Contains(out.String(), "box and laptop ("+inv.PeerID+") in sync, 2 devices.") {
		t.Fatalf("polls %d granted %q joined %q output %s", polls, granted, joined, out.String())
	}
	// A paired machine shares its Orbs, terminal ones included, unless its owner said otherwise.
	out.Reset()
	if runNativeCLI(t.Context(), []string{"plugins", "list"}, cliStreams{Stdout: &out, Stderr: &errs}) != 0 || !strings.Contains(out.String(), "mitosis\ton") {
		t.Fatalf("mitosis plugin after pairing: %s %s", out.String(), errs.String())
	}
}

// A code a plain member showed pairs, but only an owner adds a device to the group: the join says
// so at once instead of waiting a minute for logins and memory that never come.
func TestMitosisJoinThroughAMemberPointsAtTheOwners(t *testing.T) {
	b, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	inv, err := b.Invite(nil)
	if err != nil {
		t.Fatal(err)
	}
	inv.Locator = "there"
	joined := false
	fakeMitosisOwner(t, func(method string, params json.RawMessage) (json.RawMessage, error) {
		switch method {
		case "sync":
			if strings.Contains(string(params), "join") {
				joined = true
			}
			if !joined {
				return nil, mitosis.Fail("not_found")
			}
			return mitosis.JSON(map[string]any{"self": "orb:ed25519:me", "owners": []string{"orb:ed25519:owner"}, "members": []string{inv.PeerID, "orb:ed25519:me", "orb:ed25519:owner"}, "names": map[string]string{}, "in_sync": false}), nil
		case "status":
			return mitosis.JSON(map[string]any{"peer_id": "orb:ed25519:me"}), nil
		case "join":
			return mitosis.JSON(inv), nil
		case "remote":
			status := inv
			status.Status = "approved"
			return mitosis.JSON(status), nil
		case "grant":
			return mitosis.JSON(struct{}{}), nil
		}
		return nil, mitosis.Fail("not_found")
	})
	var out, errs bytes.Buffer
	start := time.Now()
	if code := runMitosisCommand(t.Context(), []string{"join", mitosis.InvitationCode(inv)}, cliStreams{Stdout: &out, Stderr: &errs}); code != 0 {
		t.Fatalf("join: %s", errs.String())
	}
	if !joined || !strings.Contains(out.String(), "run orb mitosis on one of its owners") || time.Since(start) > 30*time.Second {
		t.Fatalf("joined %v after %s, output %s", joined, time.Since(start), out.String())
	}
}

// An inviter that withdrew its code (its owner said no) answers not_found: the join says what
// happened rather than the bare code.
func TestMitosisJoinSaysWhenTheInviterWithdrewItsCode(t *testing.T) {
	b, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	inv, err := b.Invite(nil)
	if err != nil {
		t.Fatal(err)
	}
	inv.Locator = "there"
	// Withdrawn after the claim (pair.status), or before it (pair.claim: also an expiry by the
	// inviter's clock).
	for claim, want := range map[error]string{nil: "did not pair with this one", mitosis.Fail("unauthorized"): "no longer offers this code"} {
		granted := false
		fakeMitosisOwner(t, func(method string, params json.RawMessage) (json.RawMessage, error) {
			switch method {
			case "status":
				return mitosis.JSON(map[string]any{"peer_id": "orb:ed25519:me"}), nil
			case "join":
				if claim != nil {
					return nil, claim
				}
				return mitosis.JSON(inv), nil
			case "remote":
				return nil, mitosis.Fail("not_found")
			case "grant":
				granted = true
			}
			return nil, mitosis.Fail("not_found")
		})
		var out, errs bytes.Buffer
		if code := runMitosisCommand(t.Context(), []string{"join", mitosis.InvitationCode(inv)}, cliStreams{Stdout: &out, Stderr: &errs}); code == 0 || granted || !strings.Contains(errs.String(), want) {
			t.Fatalf("claim %v: code %d granted %v stderr %s", claim, code, granted, errs.String())
		}
	}
}

// Ctrl-C while a paired device is still syncing ends the wait at once: `orb mitosis` holds the
// signal to withdraw its code, so a wait deaf to it kept the terminal for up to a minute.
func TestReportInSyncStopsWaitingWhenCancelled(t *testing.T) {
	fakeMitosisOwner(t, func(method string, _ json.RawMessage) (json.RawMessage, error) {
		return mitosis.JSON(map[string]any{"in_sync": false}), nil
	})
	client, err := mitosisAdmin(t.Context(), "personal")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	var out bytes.Buffer
	start := time.Now()
	if code := reportInSync(ctx, client, cliStreams{Stdout: &out, Stderr: io.Discard}, "orb:ed25519:phone", nil); code != 0 || time.Since(start) > 5*time.Second || !strings.Contains(out.String(), "Paired.") {
		t.Fatalf("code %d after %s: %s", code, time.Since(start), out.String())
	}
}

func TestMitosisPipeServesOwnerCallsAsJSONLines(t *testing.T) {
	fakeMitosisOwner(t, func(method string, params json.RawMessage) (json.RawMessage, error) {
		switch method {
		case "status":
			return mitosis.JSON(map[string]any{"peer_id": "me"}), nil
		case "echo":
			return params, nil
		}
		return nil, mitosis.Fail("not_found")
	})
	input := strings.NewReader(`{"id":1,"method":"status"}` + "\n" + `{"id":"b","method":"echo","params":{"x":2}}` + "\n" + "not json\n" + `{"id":3,"method":"nope"}` + "\n")
	var output, errors bytes.Buffer
	if code := runMitosisCommand(t.Context(), []string{"pipe"}, cliStreams{Stdin: input, Stdout: &output, Stderr: &errors}); code != 0 {
		t.Fatalf("pipe: %s", errors.String())
	}
	replies := map[string]map[string]json.RawMessage{}
	for _, line := range strings.Split(strings.TrimSpace(output.String()), "\n") {
		var reply map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &reply); err != nil {
			t.Fatalf("line %q: %v", line, err)
		}
		replies[string(reply["id"])] = reply
	}
	if len(replies) != 3 || !strings.Contains(string(replies["1"]["result"]), `"peer_id":"me"`) || string(replies[`"b"`]["result"]) != `{"x":2}` || !strings.Contains(string(replies["3"]["error"]), `"code":"not_found"`) {
		t.Fatalf("replies = %s", output.String())
	}
}

func TestSSHSetupInstallsMissingOrOldOrbAndReusesCompatibleOrb(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake ssh impersonates the remote POSIX server by running its scripts with the local /bin/sh and uname, which Windows does not have")
	}
	for _, test := range []struct {
		name, failure string
		old           bool
	}{{name: "missing"}, {name: "old", old: true}, {name: "shadowed", old: true}, {name: "unsupported", old: true, failure: "support Mitosis"}, {name: "checksum", old: true, failure: "checksum"}, {name: "truncated", old: true, failure: "checksum"}, {name: "ssh", old: true, failure: "SSH login failed"}, {name: "custom-old", old: true, failure: "support Mitosis"}} {
		t.Run(test.name, func(t *testing.T) {
			bin, dest := t.TempDir(), t.TempDir()
			ssh := "#!/bin/sh\nfor arg do command=$arg; done\nexec /bin/sh -c \"$command\"\n"
			if test.name == "ssh" {
				ssh = "#!/bin/sh\nexit 255\n"
			}
			if test.name == "truncated" {
				ssh = strings.Replace(ssh, "exec /bin/sh", "head -c 12 | /bin/sh", 1)
			}
			if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(ssh), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+":/usr/bin:/bin")
			t.Setenv("ORB_INSTALL_DIR", dest)
			if test.name == "shadowed" {
				if err := os.WriteFile(filepath.Join(bin, "orb"), []byte("#!/bin/sh\necho old-orb\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if test.old {
				if err := os.WriteFile(filepath.Join(dest, "orb"), []byte("#!/bin/sh\necho old-orb\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			payload := []byte("#!/bin/sh\necho 'orb mitosis trust <peer-id>'\n")
			if test.name == "unsupported" {
				payload = []byte("#!/bin/sh\necho old-orb\n")
			}
			state := &release{archive: buildArchive(t, tarEntry{name: "orb", body: payload})}
			if test.name == "checksum" {
				state.checksums = "invalid"
			}
			updater := updaterFor(t, "dev", state)
			remoteOrb := "orb"
			if test.name == "custom-old" {
				remoteOrb = filepath.Join(dest, "orb")
			}
			path, err := daemon.EnsureSSH(t.Context(), "server", remoteOrb, updater.Updater)
			if test.failure != "" {
				if err == nil || !strings.Contains(err.Error(), test.failure) {
					t.Fatalf("wrong failure: %v", err)
				}
				got, readErr := os.ReadFile(filepath.Join(dest, "orb"))
				if readErr != nil || string(got) != "#!/bin/sh\necho old-orb\n" {
					t.Fatal("failed install changed the original Orb")
				}
				assertOnlyOrb(t, dest)
				if test.name == "ssh" && (state.metadataHits != 0 || strings.Count(err.Error(), "\n") != 1) {
					t.Fatal("login failure downloaded an installer or did not produce two error lines")
				}
				if test.name == "custom-old" && state.metadataHits != 0 {
					t.Fatal("explicit executable was replaced by an automatic install")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != string(payload) || path != filepath.Join(dest, "orb") {
				t.Fatal("verified Orb was not installed")
			}
			path, err = daemon.EnsureSSH(t.Context(), "server", "orb", updater.Updater)
			if err != nil || path != filepath.Join(dest, "orb") || state.archiveHits != 1 {
				t.Fatalf("compatible Orb was not reused: %v", err)
			}
		})
	}
}

func TestMitosisConversationListFollowsPagesAndUsesStableIDs(t *testing.T) {
	x, y := net.Pipe()
	server := protocol.NewConn(y, func(_ context.Context, method string, raw json.RawMessage) (json.RawMessage, error) {
		var req struct {
			Peer   string `json:"peer_id"`
			Method string `json:"method"`
			Params struct {
				Cursor string `json:"cursor"`
			} `json:"params"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		if method != "remote" || req.Method != "agent.describe" || req.Peer != "peer" {
			t.Errorf("wrong catalog request: %s", raw)
		}
		if req.Params.Cursor == "" {
			return mitosis.JSON(map[string]any{"items": []mitosis.Conversation{{SessionID: "first", Title: "same · title"}}, "cursor": "next"}), nil
		}
		if req.Params.Cursor != "next" {
			t.Errorf("wrong cursor: %s", req.Params.Cursor)
		}
		return mitosis.JSON(map[string]any{"items": []mitosis.Conversation{{SessionID: "second", Title: "same · title"}}}), nil
	})
	client := protocol.NewConn(x, nil)
	defer func() { _ = client.Close(); _ = server.Close() }()
	rows, err := mitosisConversationRows(t.Context(), client, "peer", extensions.NewNoopUI().Theme())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, row := range rows {
		if !row.Header {
			ids = append(ids, row.Value)
		}
	}
	if strings.Join(ids, ",") != "first,second" {
		t.Fatalf("wrong live conversations: %v", ids)
	}
}

func TestRemotePreviewCacheReconnectAndRevocation(t *testing.T) {
	db, err := sqlite.Open(t.Context(), filepath.Join(t.TempDir(), "private", "orb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	// The deadline bounds the conversation, not creating the database.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cache := db.Foreign("personal")
	var phase, commands atomic.Int32
	x, y := net.Pipe()
	server := protocol.NewConn(y, func(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
		if phase.Load() == 1 {
			return nil, mitosis.Fail("unavailable")
		}
		if phase.Load() == 2 {
			return nil, &protocol.RPCError{Code: -32000, Message: "unauthorized"}
		}
		switch method {
		case "conversation.describe":
			revision := "1"
			if phase.Load() == 5 {
				revision = "2"
			}
			id := "remote-session"
			if phase.Load() == 3 {
				id = "another-session"
			}
			descriptor := attach.Descriptor{Status: "Claude 5h 75% left", Name: "Remote title", CWD: "/remote/project", Generation: "1", Target: agent.ControlTarget{SessionID: id, Revision: revision}, Methods: []string{"prompt", "input.reply"}}
			if phase.Load() == 6 {
				descriptor.Input = &agent.InputRequest{ID: "question", Title: "Allow this action?", Choices: []string{"Deny", "Allow once"}}
				descriptor.Target.ExecutionID = "execution"
			}
			return mitosis.JSON(descriptor), nil
		case "events.subscribe":
			if phase.Load() == 4 {
				phase.Store(5)
			}
			return mitosis.JSON(map[string]any{"snapshot_id": "snapshot", "cursor": "1", "messages": []json.RawMessage{json.RawMessage(`{"role":"user","content":"hello from remote"}`), json.RawMessage(`{"role":"assistant","content":[{"type":"thinking","thinking":"hidden"},{"type":"text","text":"remote answer"}]}`)}}), nil
		case "agent.call":
			commands.Add(1)
		}
		return mitosis.JSON(struct{}{}), nil
	})
	client := protocol.NewConn(x, nil)
	defer func() { _ = client.Close(); _ = server.Close() }()
	requests := make(chan remoteRequest, 1)
	body, status := &remoteTranscript{}, &remoteTranscript{}
	changed := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runRemoteConversation(ctx, "remote-session", func(method string, p, result any) error { return client.Call(ctx, method, p, result) }, requests, body, status, func() {
			select {
			case changed <- struct{}{}:
			default:
			}
		}, cache, "peer", "remote-session")
	}()
	defer func() { cancel(); <-done }()
	wait := func(contains string) {
		t.Helper()
		for {
			text := strings.Join(status.Render(400), "\n")
			if strings.Contains(text, contains) {
				return
			}
			select {
			case <-changed:
			case <-ctx.Done():
				t.Fatal("status never reached", contains, text)
			}
		}
	}
	wait("Claude 5h 75% left")
	rows, err := cache.List(ctx, "peer")
	if err != nil || len(rows) != 1 || rows[0].CWD != "/remote/project" {
		t.Fatalf("cache: %+v %v", rows, err)
	}
	if text := cachedTranscript(rows[0]); !strings.Contains(text, "remote answer") || strings.Contains(text, "hidden") {
		t.Fatal(text)
	}
	phase.Store(6)
	wait("Allow this action?")
	requests <- remoteRequest{text: "/reply Allow once", inputID: "old-question"}
	wait("No question is waiting")
	if commands.Load() != 0 {
		t.Fatal("stale dialog answered a newer question")
	}
	phase.Store(0)
	wait("idle")
	requests <- remoteRequest{text: "/reply Allow once"}
	wait("No question is waiting")
	if commands.Load() != 0 {
		t.Fatal("late input became a command")
	}
	phase.Store(1)
	wait("Offline")
	requests <- remoteRequest{text: "must not execute"}
	wait("Read-only")
	if commands.Load() != 0 {
		t.Fatal("offline control was dispatched")
	}
	phase.Store(0)
	wait("idle")
	phase.Store(4)
	wait("Session changed")
	phase.Store(1)
	wait("Offline")
	phase.Store(3)
	wait("no longer active")
	requests <- remoteRequest{text: "must not retarget"}
	wait("Read-only")
	if commands.Load() != 0 {
		t.Fatal("cached session was retargeted")
	}
	phase.Store(2)
	wait("Access revoked")
	rows, err = cache.List(ctx, "peer")
	if err != nil || len(rows) != 0 {
		t.Fatal("revoked cache retained", err)
	}
	if len(body.Render(80)) != 0 {
		t.Fatal("revoked transcript remained visible")
	}
}

// Two Orbs on one machine open one conversation: the second follows the one holding it, live both
// ways, and once that Orb ends the second opens the conversation itself.
func TestASecondOrbFollowsTheOrbHoldingItsConversation(t *testing.T) {
	root, err := os.MkdirTemp(socketTempRoot(), "orb-held-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(root) }()
	agentDir := filepath.Join(root, "agent")
	t.Setenv(config.EnvAgentDir, agentDir)
	t.Setenv("HOME", root)
	t.Chdir(root)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	open := func() *native.State {
		state, err := openNativeState(ctx, agentDir, true)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = state.Close() })
		return state
	}
	first, second := open(), open()
	stored, err := first.Sessions().Create(ctx, harness.SessionCreateOptions{CWD: root})
	if err != nil {
		t.Fatal(err)
	}
	id := stored.Metadata().ID

	// The first Orb holds the conversation, driven over RPC.
	provider := faux.New(faux.Options{API: "faux", Provider: "faux"})
	provider.SetResponses([]faux.ResponseStep{faux.AssistantMessage("first answer"), faux.AssistantMessage("second answer")})
	stdin, input := io.Pipe()
	output, stdout := io.Pipe()
	exited := make(chan int, 1)
	go func() {
		exited <- runCLIWithDependencies(context.WithValue(ctx, nativeStateKey{}, first), []string{"--mode", "rpc", "--session", id}, cliStreams{Stdin: stdin, Stdout: stdout, Stderr: io.Discard}, scriptedRuntime(provider))
		_ = stdout.Close()
	}()
	var mu sync.Mutex
	var events strings.Builder
	go func() {
		lines := bufio.NewScanner(output)
		lines.Buffer(nil, protocol.MaxFrame)
		for lines.Scan() {
			mu.Lock()
			events.WriteString(lines.Text() + "\n")
			mu.Unlock()
		}
	}()
	held := func() string { mu.Lock(); defer mu.Unlock(); return events.String() }
	for !second.Held(id) {
		if ctx.Err() != nil {
			t.Fatal("the first Orb never held the conversation")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// The second follows it, as a terminal opening the conversation does.
	requests := make(chan remoteRequest, 1)
	body, status := &remoteTranscript{}, &remoteTranscript{}
	released := make(chan struct{})
	remote, closeRemote := heldRemote(ctx, second, id, func() { close(released) })
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer closeRemote()
		runRemoteConversation(ctx, id, remote, requests, body, status, func() {}, nil, "", id)
	}()
	wait := func(what string, text func() string, want ...string) {
		t.Helper()
		for {
			got := text()
			found := true
			for _, w := range want {
				found = found && strings.Contains(got, w)
			}
			if found {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatalf("%s never showed %q:\n%s", what, want, got)
			case <-time.After(20 * time.Millisecond):
			}
		}
	}
	followed := func() string { return strings.Join(append(body.Render(200), status.Render(200)...), "\n") }
	wait("the follower", followed, "idle")

	if _, err := input.Write([]byte(`{"type":"prompt","message":"from the first"}` + "\n")); err != nil {
		t.Fatal(err)
	}
	wait("the follower", followed, "user: from the first", "assistant: first answer", "idle")
	requests <- remoteRequest{text: "from the second"}
	wait("the holder", held, `"text":"from the second"`, `"text":"second answer"`)
	wait("the follower", followed, "assistant: second answer")

	// Closing the holder leaves the follower free to open the conversation here.
	_ = input.Close()
	if code := <-exited; code != 0 {
		t.Fatalf("the first Orb exited %d", code)
	}
	_ = first.Close() // as its process does on exit
	select {
	case <-released:
	case <-ctx.Done():
		t.Fatal("the follower never saw the conversation released")
	}
	cancel()
	<-done
	reopened, err := second.Sessions().OpenPath(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	manager, err := session.FromHarnessStorage(reopened.Storage(), session.WithHarnessRepo(second.Sessions()))
	if err != nil {
		t.Fatal(err)
	}
	if err := second.BindSession(manager); err != nil {
		t.Fatal("the conversation stayed held:", err)
	}
	if saved, _ := json.Marshal(manager.BuildSessionContext().Messages); !strings.Contains(string(saved), "from the first") || !strings.Contains(string(saved), "second answer") {
		t.Fatalf("the conversation lost a turn: %s", saved)
	}
}

func TestMitosisLiveForeignPreview(t *testing.T) {
	if os.Getenv("ORB_MITOSIS_LIVE_CACHE") != "1" {
		t.Skip("isolated native live fixture")
	}
	peer := os.Getenv("ORB_MITOSIS_LIVE_PEER")
	if peer == "" || !filepath.IsAbs(os.Getenv("ORB_MITOSIS_HOME")) {
		t.Fatal("isolated Mitosis home and peer required")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	agentDir := os.Getenv(config.EnvAgentDir)
	if !filepath.IsAbs(agentDir) {
		t.Fatal("isolated agent directory required")
	}
	nativeState, err := openNativeState(ctx, agentDir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = nativeState.Close() }()
	ctx = context.WithValue(ctx, nativeStateKey{}, nativeState)
	client, err := mitosisAdmin(ctx, "personal")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	remote := func(method string, p, result any) error {
		return client.Call(ctx, "remote", map[string]any{"peer_id": peer, "method": method, "params": p}, result)
	}
	var catalog struct {
		Items []mitosis.Conversation `json:"items"`
	}
	if err := remote("agent.describe", struct{}{}, &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Items) == 0 {
		t.Fatal("no live conversation")
	}
	session := catalog.Items[0].SessionID
	cache, closeCache, err := daemon.Cache(ctx, stateFromContext(ctx), "personal")
	if err != nil {
		t.Fatal(err)
	}
	defer closeCache()
	requests := make(chan remoteRequest, 1)
	body, status := &remoteTranscript{}, &remoteTranscript{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		runRemoteConversation(ctx, session, remote, requests, body, status, func() {}, cache, peer, "")
	}()
	defer func() { cancel(); <-done }()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	sent := false
	for {
		select {
		case <-ctx.Done():
			t.Fatal("live preview timeout")
		case <-ticker.C:
		}
		state := strings.Join(status.Render(400), "\n")
		if !sent && strings.HasPrefix(state, "idle") {
			requests <- remoteRequest{text: "Please answer for the isolated preview cache check."}
			sent = true
		}
		rows, err := cache.List(ctx, peer)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) > 0 && strings.Contains(cachedTranscript(rows[0]), "live mitosis answer") {
			if err := client.Call(ctx, "block", map[string]string{"peer_id": peer}, nil); err != nil {
				t.Fatal(err)
			}
			rows, err = cache.List(ctx, peer)
			if err != nil || len(rows) != 0 {
				t.Fatal("local block retained foreign preview", err)
			}
			t.Log("native Mitosis prompt, completed preview persistence, and block purge verified")
			return
		}
	}
}

func TestPeerTextDrawsNoEscapes(t *testing.T) {
	in := "a\x1b]52;c;cGF3bmVk\x07b\x1b]8;;https://evil\x1b\\c\u009b31md\ne\tf"
	if got := peerText(in, false); got != "abc31md e f" { // a lone C1 CSI loses its byte; what followed is plain text
		t.Fatalf("one line: %q", got)
	}
	if got := peerText(in, true); got != "abc31md\ne\tf" {
		t.Fatalf("transcript: %q", got)
	}
}
