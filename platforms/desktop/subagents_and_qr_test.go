package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestStackedMultiSubagentsAutoExpandAndPeerCard(t *testing.T) {
	tabID := "tab-subagents"
	tab := Tab{
		ID:        tabID,
		Title:     "Mitosis Sync Refactor",
		Peer:      self,
		Where:     "this computer",
		CWD:       "/home/ordalie/orb-main",
		Loaded:    true,
		Online:    true,
		Busy:      true,
		Streaming: true,
		Model:     "claude-opus-4-6",
		Thinking:  "high",
		Processes: []Process{
			{
				ID:     "sub-scout",
				Kind:   "subagent",
				Verb:   "scout",
				Target: "Audit mitosis/sync.go reconnection backoff and peer discovery",
				Detail: "reading mitosis/sync.go…",
				State:  "completed",
			},
			{
				ID:     "sub-worker",
				Kind:   "subagent",
				Verb:   "worker",
				Target: "Implement parallel subagent children payload in exchange stream",
				Detail: "editing agent/exchange.go…",
				State:  "running",
			},
			{
				ID:     "sub-reviewer",
				Kind:   "subagent",
				Verb:   "reviewer",
				Target: "Verify race-free state transitions and iOS QR invite URLs",
				Detail: "running go test -race ./mitosis/…",
				State:  "running",
			},
		},
	}

	rows := map[string][]Row{
		tabID: {
			{
				Key:  "u1",
				Kind: "you",
				Text: "Audit mitosis sync, wire parallel subagents, and review race safety in parallel.",
			},
			{
				Key:  "p1",
				Kind: "peer",
				Exchange: &Exchange{
					Dir:    "out",
					Scope:  "subagent",
					Who:    "3 subagents",
					Status: "2 running · 1 done",
					Live:   true,
					Children: []Child{
						{
							Agent:  "scout",
							Prompt: "Audit mitosis/sync.go reconnection backoff and peer discovery",
							Step:   "found 2 backoff edge cases",
							State:  "completed",
						},
						{
							Agent:  "worker",
							Prompt: "Implement parallel subagent children payload in exchange stream",
							Step:   "editing agent/exchange.go…",
							State:  "running",
						},
						{
							Agent:  "reviewer",
							Prompt: "Verify race-free state transitions and iOS QR invite URLs",
							Step:   "running go test -race ./mitosis/…",
							State:  "running",
						},
					},
				},
			},
		},
	}

	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{Machines: machines(1)}, rows)
	a := testApp(t, o)
	a.syncTabs()
	a.selectWorkspace(0, true)

	tt := ui.NewTester(a.view, 1280, 860)
	tt.SetDark(true)
	frames(tt, o)

	// 1. liveActivityBar must auto-expand when len(s.Processes) > 1 and show all 3 prompts + steps.
	for _, want := range []string{
		"scout",
		"worker",
		"reviewer",
		"Audit mitosis/sync.go reconnection backoff and peer discovery",
		"Implement parallel subagent children payload in exchange stream",
		"Verify race-free state transitions and iOS QR invite URLs",
		"reading mitosis/sync.go…",
		"editing agent/exchange.go…",
		"running go test -race ./mitosis/…",
		"found 2 backoff edge cases",
		"✓",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected stacked subagent text %q to be visible, got texts: %v", want, tt.Texts())
		}
	}

	// Capture Retina dark & light screenshots when ORB_SUBAGENT_SHOT_DIR is set.
	if dir := os.Getenv("ORB_SUBAGENT_SHOT_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		tt.SetScale(2)
		tt.SetDark(true)
		a.bump()
		frames(tt, o)
		savePNG(t, filepath.Join(dir, "01-desktop-subagents-dark.png"), tt.Image())

		tt.SetDark(false)
		a.bump()
		frames(tt, o)
		savePNG(t, filepath.Join(dir, "02-desktop-subagents-light.png"), tt.Image())

		tt.SetDark(true)
		tt.SetScale(1)
		a.bump()
		frames(tt, o)
	}

	// 2. Manual collapse must be respected even when len(s.Processes) > 1.
	if err := tt.Click("scout · worker · reviewer"); err != nil {
		t.Fatalf("click activity bar header: %v", err)
	}
	frames(tt, o)
	if !a.activityToggled["live:"+tabID] {
		t.Fatalf("expected activityToggled to record explicit user toggle")
	}
	if a.expanded["live:"+tabID] {
		t.Fatalf("expected liveActivityBar to be collapsed after explicit click")
	}
}

func TestDesktopInviteBrowserIOSQRMode(t *testing.T) {
	// Reset global pairing state for test isolation.
	origPairing := pairing
	pairing = struct {
		code, from    string
		read          string
		inviter       string
		expires       int64
		editing       bool
		err           string
		paired        time.Time
		inviting      bool
		invited       bool
		updating      map[string]string
		browserMode   bool
		spreadLoaded  bool
		spreadLoading bool
		spread        SpreadInfo
		sshTarget     string
		sshBusy       bool
		sshStatus     string
		sshErr        string
	}{}
	t.Cleanup(func() { pairing = origPairing })

	expires := time.Now().Add(9 * time.Minute).Unix()
	appCode := "orb-app-code-123"
	browserURL := "https://ordalietech.github.io/orb/#join=orb-browser-ws-token-42"

	o := testOrb(State{
		Self: self,
		Up:   true,
		Invitation: &Invitation{
			Code:    appCode,
			Expires: expires,
		},
	}, Home{Machines: machines(1)}, nil)

	var mu sync.Mutex
	var browserInviteCalled bool
	fakeView(t, o, func(in map[string]any) (any, error) {
		switch in["do"] {
		case "spread.info":
			return SpreadInfo{Machine: self, MachineName: "workstation"}, nil
		case "invite":
			if b, _ := in["browser"].(bool); b {
				mu.Lock()
				browserInviteCalled = true
				mu.Unlock()
				o.later(func() {
					o.state.Invitation = &Invitation{
						Code:          appCode,
						Expires:       expires,
						BrowserCode:   "orb-browser-ws-token-42",
						BrowserURL:    browserURL,
						BrowserRemote: true,
					}
				})
			}
			return map[string]any{"ok": true}, nil
		default:
			return map[string]any{}, nil
		}
	})

	a := testApp(t, o)
	a.stack = []screen{{kind: "invite"}}

	tt := ui.NewTester(a.view, 1100, 860)
	tt.SetDark(true)
	frames(tt, o)

	// Verify segmented toggle is present and netapy.com is never referenced.
	if !tt.HasText("Browser / iOS") || !tt.HasText("App") {
		t.Fatalf("expected Browser / iOS | App segmented toggle, got texts: %v", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if strings.Contains(strings.ToLower(txt), "netapy.com") {
			t.Fatalf("found forbidden netapy.com reference in UI: %q", txt)
		}
	}

	// Switch to Browser / iOS mode -> must send invite with browser: true.
	if err := tt.Click("Browser / iOS"); err != nil {
		t.Fatalf("click Browser / iOS: %v", err)
	}
	until(t, tt, o, "browser invite URL", func() bool {
		return o.state.Invitation != nil && o.state.Invitation.BrowserURL == browserURL
	})
	frames(tt, o)

	mu.Lock()
	called := browserInviteCalled
	mu.Unlock()
	if !called {
		t.Fatalf("expected switching to Browser / iOS to send invite with browser: true")
	}

	if !tt.HasText("Scan with iPhone Camera to open Orb Web & connect") {
		t.Fatalf("expected iPhone Camera caption in Browser / iOS mode, got texts: %v", tt.Texts())
	}

	if !tt.HasText("copy browser link") {
		t.Fatalf("expected 'copy browser link' button in Browser / iOS mode, got texts: %v", tt.Texts())
	}

	// Capture Retina dark screenshot when ORB_SUBAGENT_SHOT_DIR is set.
	if dir := os.Getenv("ORB_SUBAGENT_SHOT_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		tt.SetScale(2)
		tt.SetDark(true)
		a.bump()
		frames(tt, o)
		savePNG(t, filepath.Join(dir, "03-desktop-ios-qr-dark.png"), tt.Image())
		tt.SetScale(1)
	}
}
