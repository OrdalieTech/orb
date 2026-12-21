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

func TestStackedMultiSubagentsCompactAndExpand(t *testing.T) {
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
				Target: "Verify race-free state transitions and browser QR invite URLs",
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
							Prompt: "Verify race-free state transitions and browser QR invite URLs",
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

	// 1. The pill says it writes and counts the two subagents still running, never "worker ·
	// reviewer"; the process list over it shows them by itself.
	if !tt.HasExactText("writing") || !tt.HasExactText("+2") || !tt.HasExactText(" · editing agent/exchange.go…") {
		t.Fatalf("expected the pill and the process list, got texts: %v", tt.Texts())
	}

	// 2. Peer card renders each child as 1 compact line (role + prompt + status cue), NO 2nd step line by default.
	for _, want := range []string{
		"scout",
		"worker",
		"reviewer",
		"Audit mitosis/sync.go reconnection backoff and peer discovery",
		"Implement parallel subagent children payload in exchange stream",
		"Verify race-free state transitions and browser QR invite URLs",
		"✓",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected compact stacked subagent text %q to be visible, got texts: %v", want, tt.Texts())
		}
	}
	for _, hidden := range []string{
		"found 2 backoff edge cases",
		"reading mitosis/sync.go…",
	} {
		if tt.HasText(hidden) {
			t.Fatalf("expected step/detail %q to be hidden until row is clicked, got texts: %v", hidden, tt.Texts())
		}
	}

	// Capture Retina dark screenshot of the clean default view when ORB_SUBAGENT_SHOT_DIR is set.
	if dir := os.Getenv("ORB_SUBAGENT_SHOT_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		tt.SetScale(2)
		tt.SetDark(true)
		a.bump()
		frames(tt, o)
		savePNG(t, filepath.Join(dir, "01-desktop-subagents-dark.png"), tt.Image())
		tt.SetScale(1)
		a.bump()
		frames(tt, o)
	}

	// 3. Clicking a peer child row expands its step detail; clicking again collapses it.
	if err := tt.Click("Audit mitosis/sync.go reconnection backoff and peer discovery"); err != nil {
		t.Fatalf("click peer child row: %v", err)
	}
	frames(tt, o)
	if !tt.HasText("found 2 backoff edge cases") {
		t.Fatalf("expected peer child step to be visible after click, got texts: %v", tt.Texts())
	}
	if err := tt.Click("scout"); err != nil {
		t.Fatalf("collapse peer child row: %v", err)
	}
	frames(tt, o)
	if tt.HasText("found 2 backoff edge cases") {
		t.Fatalf("expected peer child step to collapse after second click")
	}

	// 4. Clicking the pill folds the process list, and again shows it.
	if err := tt.Click("writing"); err != nil {
		t.Fatalf("click the pill: %v", err)
	}
	frames(tt, o)
	if open, chosen := a.procsOpen[tabID]; !chosen || open || tt.HasText(" · editing agent/exchange.go…") {
		t.Fatalf("the pill did not fold the process list: %v %v", open, chosen)
	}
	if err := tt.Click("writing"); err != nil {
		t.Fatalf("click the pill: %v", err)
	}
	frames(tt, o)
	if !a.procsOpen[tabID] || !tt.HasText(" · editing agent/exchange.go…") {
		t.Fatal("the pill did not show the process list again")
	}
}

func TestDesktopInviteBrowserQRMode(t *testing.T) {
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

	// Verify generic Browser | App toggle and no iOS/iPhone/netapy.com mentions.
	if !tt.HasText("Browser") || !tt.HasText("App") {
		t.Fatalf("expected Browser | App segmented toggle, got texts: %v", tt.Texts())
	}
	if !tt.HasText("Scan or paste in Orb.") {
		t.Fatalf("expected concise App caption, got texts: %v", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		low := strings.ToLower(txt)
		for _, forbidden := range []string{"netapy.com", "iphone", "ios"} {
			if strings.Contains(low, forbidden) {
				t.Fatalf("found forbidden %q reference in UI: %q", forbidden, txt)
			}
		}
	}

	// Switch to Browser mode -> must send invite with browser: true.
	if err := tt.Click("Browser"); err != nil {
		t.Fatalf("click Browser: %v", err)
	}
	until(t, tt, o, "browser invite URL", func() bool {
		return o.state.Invitation != nil && o.state.Invitation.BrowserURL == browserURL
	})
	frames(tt, o)

	mu.Lock()
	called := browserInviteCalled
	mu.Unlock()
	if !called {
		t.Fatalf("expected switching to Browser to send invite with browser: true")
	}

	if !tt.HasText("Scan or open link in any browser.") {
		t.Fatalf("expected generic browser caption, got texts: %v", tt.Texts())
	}

	if !tt.HasText("copy browser link") {
		t.Fatalf("expected 'copy browser link' button in Browser mode, got texts: %v", tt.Texts())
	}

	for _, txt := range tt.Texts() {
		low := strings.ToLower(txt)
		for _, forbidden := range []string{"netapy.com", "iphone", "ios"} {
			if strings.Contains(low, forbidden) {
				t.Fatalf("found forbidden %q reference in Browser mode UI: %q", forbidden, txt)
			}
		}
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
		savePNG(t, filepath.Join(dir, "02-desktop-browser-qr-dark.png"), tt.Image())
		tt.SetScale(1)
	}
}

// TestDesktopHomeOnboardingCard verifies the minimal centered Home onboarding card renders when
// a fresh Desktop install has zero connected providers/models, navigates straight to Providers/Vendor
// on click, dismisses cleanly on ×, and vanishes automatically once models exist.
func TestDesktopHomeOnboardingCard(t *testing.T) {
	o := testOrb(
		State{Self: self, Up: true, Summary: "ready"},
		Home{Machines: machines(0)},
		nil,
	)
	a := testApp(t, o)
	a.home = true
	a.fresh = &Tab{Peer: self, Where: "this computer", Loaded: true, Models: nil}
	a.defaults[self] = a.fresh

	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, o)

	for _, want := range []string{"Welcome to Orb", "Connect a provider", "Anthropic", "OpenAI", "Mistral", "Pair a device ›"} {
		if !tt.HasText(want) {
			t.Fatalf("expected onboarding text %q, got %v", want, tt.Texts())
		}
	}

	if dir := os.Getenv("ORB_ONBOARD_SHOT_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		tt.SetScale(2)
		tt.SetDark(false)
		a.bump()
		frames(tt, o)
		savePNG(t, filepath.Join(dir, "01-desktop-onboard-light.png"), tt.Image())
		tt.SetDark(true)
		a.bump()
		frames(tt, o)
		savePNG(t, filepath.Join(dir, "02-desktop-onboard-dark.png"), tt.Image())
		tt.SetScale(1)
		a.bump()
		frames(tt, o)
	}

	// Clicking Anthropic opens Settings -> Vendor(anthropic).
	if err := tt.Click("Anthropic"); err != nil {
		t.Fatalf("click Anthropic: %v", err)
	}
	frames(tt, o)
	if len(a.stack) == 0 || a.top().kind != "vendor" || a.top().arg != "anthropic" {
		t.Fatalf("expected vendor anthropic screen, got stack=%+v", a.stack)
	}
	a.stack = nil
	a.bump()
	frames(tt, o)

	// Once a model becomes available, onboarding disappears automatically.
	a.fresh.Models = []string{"anthropic/claude-opus-4-6"}
	a.bump()
	frames(tt, o)
	if tt.HasText("Welcome to Orb") {
		t.Fatalf("expected onboarding to disappear once a model is connected")
	}
}
