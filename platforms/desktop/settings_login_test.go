package main

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLoginFlowBrowserShowsURLAndPasteInputLocally(t *testing.T) {
	o := testOrb(State{Self: "local"}, Home{}, nil)
	a := testApp(t, o)
	vp := &vendorPage{opened: "https://claude.ai/oauth/authorize?client_id=test"}
	flow := &Login{
		Machine:  "local",
		Provider: "anthropic",
		State:    "browser",
		URL:      "https://claude.ai/oauth/authorize?client_id=test",
		Prompt: &Prompt{
			Kind:        "manual_code",
			Message:     "Paste the code#state from your browser",
			Placeholder: "code#state",
		},
	}

	tt := ui.NewTester(func() {
		a.loginFlow(flow, vp, false, nil)
	}, 900, 700)
	tt.Frame()

	for _, want := range []string{
		flow.URL,
		"Open in browser",
		"Copy link",
		"Paste the code#state from your browser",
		"Paste",
		"Continue",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q to be rendered in browser state with manual_code prompt (local); texts=%q", want, tt.Texts())
		}
	}
	if !tt.HasText("code#state") {
		t.Fatalf("expected code input placeholder to be rendered immediately; texts=%q", tt.Texts())
	}
}

func TestLoginFlowAskingKeepsURLAndSubmitsAnswer(t *testing.T) {
	o := testOrb(State{Self: "local"}, Home{}, nil)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	o.in = w
	t.Cleanup(func() {
		_ = w.Close()
		_ = r.Close()
	})

	var mu sync.Mutex
	var sent []map[string]any
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				mu.Lock()
				sent = append(sent, m)
				mu.Unlock()
			}
		}
	}()

	a := testApp(t, o)
	vp := &vendorPage{answer: "abc123#state456", question: "Paste the authorization code"}
	flow := &Login{
		Machine:  "local",
		Provider: "anthropic",
		State:    "asking",
		URL:      "https://claude.ai/oauth/authorize?client_id=test",
		Prompt: &Prompt{
			Kind:        "manual_code",
			Message:     "Paste the authorization code",
			Placeholder: "code#state",
		},
	}

	tt := ui.NewTester(func() {
		a.loginFlow(flow, vp, false, nil)
	}, 900, 700)
	tt.Frame()

	for _, want := range []string{
		flow.URL,
		"Open in browser",
		"Copy link",
		"Paste the authorization code",
		"Paste",
		"Continue",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q to be rendered in asking state; texts=%q", want, tt.Texts())
		}
	}

	tt.Click("Continue")
	tt.Frame()
	_ = w.Close()
	<-done

	mu.Lock()
	defer mu.Unlock()
	found := false
	for _, m := range sent {
		txt, _ := m["text"].(string)
		if m["do"] == "login.answer" && strings.TrimSpace(txt) == "abc123#state456" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected login.answer with text %q, got %v", "abc123#state456", sent)
	}
}

func TestLoginFlowCodeStateShowsCodeURLAndCopyButtons(t *testing.T) {
	o := testOrb(State{Self: "local"}, Home{}, nil)
	a := testApp(t, o)
	flow := &Login{
		Machine:  "local",
		Provider: "github-copilot",
		State:    "code",
		Code:     "ABCD-1234",
		URL:      "https://github.com/login/device",
		Detail:   "Waiting for approval…",
	}
	vp := &vendorPage{opened: flow.Code + flow.URL}

	tt := ui.NewTester(func() {
		a.loginFlow(flow, vp, false, nil)
	}, 900, 700)
	tt.Frame()

	for _, want := range []string{
		"ABCD-1234",
		"Copy code",
		flow.URL,
		"Open in browser",
		"Copy link",
		"Waiting for approval…",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q to be rendered in code state; texts=%q", want, tt.Texts())
		}
	}
}

func captureOrbMessages(t *testing.T, o *Orb) (closeAndRead func() []map[string]any) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	o.in = w
	var mu sync.Mutex
	var sent []map[string]any
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				mu.Lock()
				sent = append(sent, m)
				mu.Unlock()
			}
		}
	}()
	var once sync.Once
	t.Cleanup(func() {
		once.Do(func() { _ = w.Close() })
		_ = r.Close()
	})
	return func() []map[string]any {
		once.Do(func() { _ = w.Close() })
		<-done
		mu.Lock()
		defer mu.Unlock()
		out := make([]map[string]any, len(sent))
		copy(out, sent)
		return out
	}
}

func TestLoginFlowMistralAPIKeySecretShowHideAndSubmit(t *testing.T) {
	o := testOrb(State{Self: "local"}, Home{}, nil)
	readSent := captureOrbMessages(t, o)
	a := testApp(t, o)

	vp := &vendorPage{
		question: "Enter your Mistral API key",
		answer:   "mistral-secret-key-42",
	}
	flow := &Login{
		Machine:  "local",
		Provider: "mistral",
		State:    "asking",
		Prompt: &Prompt{
			Kind:        "secret",
			Message:     "Enter your Mistral API key",
			Placeholder: "Paste API key…",
		},
	}

	tt := ui.NewTester(func() {
		a.loginFlow(flow, vp, false, nil)
	}, 900, 700)
	tt.Frame()

	for _, want := range []string{"Enter your Mistral API key", "Paste", "Show", "Save", "Cancel"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in Mistral secret prompt; texts=%q", want, tt.Texts())
		}
	}

	tt.Click("Show")
	tt.Frame()
	if !vp.visible {
		t.Fatalf("expected Show button to toggle vp.visible=true")
	}

	tt.Click("Save")
	tt.Frame()
	sent := readSent()

	found := false
	for _, m := range sent {
		if m["do"] == "login.answer" && m["text"] == "mistral-secret-key-42" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected login.answer with Mistral API key, got %v", sent)
	}
}

func TestLoginFlowMistralBrowserOAuthAndDone(t *testing.T) {
	o := testOrb(State{Self: "local"}, Home{}, nil)
	a := testApp(t, o)
	url := "https://console.mistral.ai/oauth/authorize?client_id=orb"
	vp := &vendorPage{opened: url}
	flow := &Login{
		Machine:      "local",
		Provider:     "mistral",
		State:        "browser",
		URL:          url,
		Instructions: "Approve Orb in your Mistral account to continue.",
	}

	tt := ui.NewTester(func() {
		a.loginFlow(flow, vp, false, nil)
	}, 900, 700)
	tt.Frame()

	for _, want := range []string{
		"Continue in your browser",
		"Approve Orb in your Mistral account to continue.",
		url,
		"Open in browser",
		"Copy link",
		"Cancel",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in Mistral browser OAuth state; texts=%q", want, tt.Texts())
		}
	}
	if tt.HasText("Paste") {
		t.Fatalf("did not expect manual Paste button when Mistral browser flow has no Prompt; texts=%q", tt.Texts())
	}

	flow.State = "done"
	ttDone := ui.NewTester(func() {
		a.loginFlow(flow, vp, false, nil)
	}, 900, 700)
	ttDone.Frame()
	if !ttDone.HasText("Signed in") || !ttDone.HasText("Done") {
		t.Fatalf("expected done state after Mistral OAuth; texts=%q", ttDone.Texts())
	}
}

func TestLoginFlowOpenAIChatGPTBrowserOAuth(t *testing.T) {
	o := testOrb(State{Self: "local"}, Home{}, nil)
	a := testApp(t, o)
	url := "https://auth.openai.com/oauth/authorize?client_id=codex"
	vp := &vendorPage{opened: url}
	flow := &Login{
		Machine:      "local",
		Provider:     "openai-codex",
		State:        "browser",
		URL:          url,
		Instructions: "Sign in with your ChatGPT account in the browser.",
	}

	tt := ui.NewTester(func() {
		a.loginFlow(flow, vp, false, nil)
	}, 900, 700)
	tt.Frame()

	for _, want := range []string{
		"Continue in your browser",
		"Sign in with your ChatGPT account in the browser.",
		url,
		"Open in browser",
		"Copy link",
		"Cancel",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in OpenAI ChatGPT browser OAuth state; texts=%q", want, tt.Texts())
		}
	}
}

func TestLoginFlowGitHubCopilotAllowsBlankSubmit(t *testing.T) {
	for _, tc := range []struct {
		name       string
		allowEmpty bool
		message    string
	}{
		{
			name:       "explicit_allow_empty",
			allowEmpty: true,
			message:    "GitHub Enterprise domain",
		},
		{
			name:       "blank_prompt_heuristic",
			allowEmpty: false,
			message:    "GitHub Enterprise domain (leave blank for github.com)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := testOrb(State{Self: "local"}, Home{}, nil)
			readSent := captureOrbMessages(t, o)
			a := testApp(t, o)

			vp := &vendorPage{}
			flow := &Login{
				Machine:    "local",
				Provider:   "github-copilot",
				State:      "asking",
				AllowEmpty: tc.allowEmpty,
				Prompt: &Prompt{
					Kind:        "text",
					Message:     tc.message,
					Placeholder: "github.com",
				},
			}

			tt := ui.NewTester(func() {
				a.loginFlow(flow, vp, false, nil)
			}, 900, 700)
			tt.Frame()

			if !tt.HasText("Continue") {
				t.Fatalf("expected Continue button; texts=%q", tt.Texts())
			}
			tt.Click("Continue")
			tt.Frame()
			sent := readSent()

			found := false
			for _, m := range sent {
				if m["do"] == "login.answer" {
					if txt, ok := m["text"].(string); ok && txt == "" {
						found = true
						break
					}
				}
			}
			if !found {
				t.Fatalf("expected login.answer with empty text \"\", got %v", sent)
			}
		})
	}
}

func TestLoginFlowCancelFailedAndMCPOAuth(t *testing.T) {
	o := testOrb(State{Self: "local"}, Home{}, nil)
	readSent := captureOrbMessages(t, o)
	a := testApp(t, o)

	retried := false
	vp := &vendorPage{opened: "https://mcp.example.com/oauth"}
	flow := &Login{
		Machine:  "local",
		Provider: "mcp:linear",
		State:    "failed",
		Detail:   "OAuth callback timed out",
	}

	tt := ui.NewTester(func() {
		a.loginFlow(flow, vp, false, func() { retried = true })
	}, 900, 700)
	tt.Frame()

	for _, want := range []string{"OAuth callback timed out", "Try again", "Cancel"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in failed state; texts=%q", want, tt.Texts())
		}
	}

	tt.Click("Try again")
	tt.Frame()
	if !retried {
		t.Fatalf("expected Try again to invoke retry callback")
	}

	tt.Click("Cancel")
	tt.Frame()
	sent := readSent()

	foundCancel := false
	for _, m := range sent {
		if m["do"] == "login.cancel" {
			foundCancel = true
			break
		}
	}
	if !foundCancel {
		t.Fatalf("expected login.cancel message, got %v", sent)
	}
}

func TestSettingsAccountsDisplayAndSwitch(t *testing.T) {
	o := testOrb(State{Self: "local"}, Home{}, nil)
	readSent := captureOrbMessages(t, o)
	a := testApp(t, o)

	work := Account{Provider: "anthropic", ProviderName: "Anthropic", ID: "acc-1", Name: "work@example.com", Active: true, Plan: "Max"}
	personal := Account{Provider: "anthropic", ProviderName: "Anthropic", ID: "acc-2", Name: "personal@example.com", Active: false, Plan: "Pro"}

	tt := ui.NewTester(func() {
		a.accountRow("local", work)
		a.accountRow("local", personal)
	}, 900, 700)
	tt.Frame()

	for _, want := range []string{"work@example.com", "personal@example.com"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in multi-account rows; texts=%q", want, tt.Texts())
		}
	}

	// Simulate account switch command
	o.send("account.use", "provider", "anthropic", "account", "personal@example.com")
	sent := readSent()
	found := false
	for _, m := range sent {
		if m["do"] == "account.use" && m["provider"] == "anthropic" && m["account"] == "personal@example.com" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected account.use command, got %v", sent)
	}
}
