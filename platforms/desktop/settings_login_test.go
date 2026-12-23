package main

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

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

// An account Orb left out says why and when it is tried again; a refused login offers its sign-in,
// the machine's own login does not.
func TestSettingsAccountsSayWhyTheyArePaused(t *testing.T) {
	a := testApp(t, testOrb(State{Self: "local"}, Home{}, nil))
	due := time.Now().Add(time.Hour)
	dead := Account{Provider: "claude-sessions", ProviderName: "Claude", ID: "dead", Name: "dead@example.com", Active: true, Paused: "refused", Due: due.UnixMilli(), Refusal: "login expired"}
	own := dead
	own.ID, own.Name, own.Active = "ambient", "own@example.com", false
	spent := Account{Provider: "claude-sessions", ProviderName: "Claude", ID: "spent", Name: "spent@example.com", Paused: "limit", Due: due.UnixMilli()}
	tt := ui.NewTester(func() {
		for _, ac := range []Account{own, spent, dead} {
			a.accountRow("local", ac)
		}
	}, 900, 700)
	tt.Frame()
	for _, want := range []string{"Claude · not connected, next try " + resetsAt(dead.Due), "Claude · limit reached, next try " + resetsAt(dead.Due), "reconnect"} {
		if !tt.HasText(want) {
			t.Fatalf("%q missing; texts=%q", want, tt.Texts())
		}
	}
	tt.Click("reconnect")
	if n := len(a.stack); n == 0 || a.stack[n-1].kind != "vendor" || a.stack[n-1].arg != "claude-sessions" {
		t.Fatalf("reconnect opened %+v", a.stack)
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

func TestAdversarialConsecutiveLoginsAcrossProvidersAndNoStateLeak(t *testing.T) {
	o := testOrb(State{Self: "local"}, Home{}, nil)
	readSent := captureOrbMessages(t, o)
	a := testApp(t, o)

	var flow *Login
	var vp *vendorPage
	render := func() *ui.Tester {
		tt := ui.NewTester(func() {
			a.loginFlow(flow, vp, false, nil)
		}, 900, 700)
		tt.Frame()
		return tt
	}

	// 1. Mistral account OAuth: browser -> done
	vp = &vendorPage{opened: "https://console.mistral.ai/oauth/authorize"}
	flow = &Login{Machine: "local", Provider: "mistral", State: "browser", URL: "https://console.mistral.ai/oauth/authorize"}
	tt := render()
	if !tt.HasText("Continue in your browser") {
		t.Fatalf("mistral browser state missing heading; texts=%q", tt.Texts())
	}
	flow = &Login{Machine: "local", Provider: "mistral", State: "done"}
	tt = render()
	tt.Click("Done")
	tt.Frame()

	// 2. Mistral API key: asking secret -> Show -> Hide -> Save
	vp = &vendorPage{answer: "sk-mistral-secret-999", question: "Enter your Mistral API key"}
	flow = &Login{
		Machine: "local", Provider: "mistral", State: "asking",
		Prompt: &Prompt{Kind: "secret", Message: "Enter your Mistral API key"},
	}
	tt = render()
	tt.Click("Show")
	tt = render()
	if !vp.visible {
		t.Fatalf("expected vp.visible=true after clicking Show")
	}
	tt.Click("Hide")
	tt = render()
	if vp.visible {
		t.Fatalf("expected vp.visible=false after clicking Hide")
	}
	tt.Click("Save")
	tt.Frame()

	// 2b. Cancel clears vp.answer and vp.visible so re-opening same provider/prompt does NOT leak!
	vp.answer = "sk-leaked-key"
	vp.visible = true
	tt = render()
	tt.Click("Cancel")
	tt.Frame()
	if vp.answer != "" || vp.visible || vp.question != "" {
		t.Fatalf("expected Cancel to clear vp state, got answer=%q visible=%v question=%q", vp.answer, vp.visible, vp.question)
	}
	// Re-render same prompt: signal must be empty, not "sk-leaked-key"
	_ = render()
	if sig := a.sigs["login-answer"]; sig != nil && sig.Peek() != "" {
		t.Fatalf("expected login-answer signal to be cleared, got %q", sig.Peek())
	}

	// 3. Anthropic OAuth: browser + paste code -> done
	vp = &vendorPage{opened: "https://claude.ai/oauth/authorize", answer: "anth-code#st1", question: "Paste code#state"}
	flow = &Login{
		Machine: "local", Provider: "anthropic", State: "browser",
		URL:    "https://claude.ai/oauth/authorize",
		Prompt: &Prompt{Kind: "manual_code", Message: "Paste code#state", Placeholder: "code#state"},
	}
	tt = render()
	tt.Click("Continue")
	tt.Frame()
	flow = &Login{Machine: "local", Provider: "anthropic", State: "done"}
	tt = render()
	tt.Click("Done")
	tt.Frame()

	// 4. GitHub Copilot: asking blank submit -> code -> done
	vp = &vendorPage{question: "GitHub Enterprise domain (leave blank for github.com)"}
	flow = &Login{
		Machine: "local", Provider: "github-copilot", State: "asking", AllowEmpty: true,
		Prompt: &Prompt{Kind: "text", Message: "GitHub Enterprise domain (leave blank for github.com)", AllowEmpty: true},
	}
	tt = render()
	tt.Click("Continue")
	tt.Frame()
	flow = &Login{Machine: "local", Provider: "github-copilot", State: "code", Code: "WXYZ-9876", URL: "https://github.com/login/device"}
	vp.opened = flow.Code + flow.URL
	tt = render()
	if !tt.HasText("WXYZ-9876") {
		t.Fatalf("expected device code WXYZ-9876; texts=%q", tt.Texts())
	}
	flow = &Login{Machine: "local", Provider: "github-copilot", State: "done"}
	tt = render()
	tt.Click("Done")
	tt.Frame()

	// 5. OpenAI ChatGPT: browser -> done
	vp = &vendorPage{opened: "https://auth.openai.com/oauth/authorize"}
	flow = &Login{Machine: "local", Provider: "openai-codex", State: "browser", URL: "https://auth.openai.com/oauth/authorize"}
	_ = render()
	flow = &Login{Machine: "local", Provider: "openai-codex", State: "done"}
	tt = render()
	tt.Click("Done")
	tt.Frame()

	// 6. OpenRouter, xAI, Kimi, Meta API key logins in sequence — verify zero cross-provider leak!
	for _, tc := range []struct {
		provider string
		key      string
	}{
		{"openrouter", "sk-or-v1-test"},
		{"xai", "xai-key-test"},
		{"kimi", "kimi-key-test"},
		{"meta", "meta-key-test"},
	} {
		vp = &vendorPage{}
		flow = &Login{
			Machine: "local", Provider: tc.provider, State: "asking",
			Prompt: &Prompt{Kind: "secret", Message: "Enter API key for " + tc.provider},
		}
		_ = render()
		// Must start empty (no leak from previous provider)
		if sig := a.sigs["login-answer"]; sig != nil && sig.Peek() != "" {
			t.Fatalf("provider %s leaked previous login-answer: %q", tc.provider, sig.Peek())
		}
		vp.answer = tc.key
		tt = render()
		tt.Click("Save")
		tt.Frame()
	}

	sent := readSent()
	answers := map[string]bool{}
	for _, m := range sent {
		if m["do"] == "login.answer" {
			txt, _ := m["text"].(string)
			answers[txt] = true
		}
	}
	for _, want := range []string{"sk-mistral-secret-999", "anth-code#st1", "", "sk-or-v1-test", "xai-key-test", "kimi-key-test", "meta-key-test"} {
		if !answers[want] {
			t.Fatalf("expected login.answer %q in sent messages; got answers=%v", want, answers)
		}
	}
}

func TestAdversarialHostileInterruptedLoginTransitions(t *testing.T) {
	o := testOrb(State{Self: "local"}, Home{}, nil)
	readSent := captureOrbMessages(t, o)
	a := testApp(t, o)

	// 1. Nil flow and nil vp must not panic
	ttNil := ui.NewTester(func() {
		a.loginFlow(nil, nil, false, nil)
		a.loginFlow(&Login{State: "starting"}, nil, false, nil)
	}, 900, 700)
	ttNil.Frame()

	// 2. Whitespace-only input when !AllowEmpty must NOT send login.answer
	vp := &vendorPage{answer: "   \t  ", question: "Enter API key"}
	flow := &Login{
		Machine: "local", Provider: "xai", State: "asking", AllowEmpty: false,
		Prompt: &Prompt{Kind: "secret", Message: "Enter API key", AllowEmpty: false},
	}
	render := func() *ui.Tester {
		tt := ui.NewTester(func() {
			a.loginFlow(flow, vp, false, nil)
		}, 900, 700)
		tt.Frame()
		return tt
	}

	tt := render()
	tt.Click("Save")
	tt.Frame()

	// 3. Empty URL & Code in code/asking states render without panics
	flow = &Login{Machine: "local", Provider: "github-copilot", State: "code", Code: "", URL: ""}
	vp = &vendorPage{}
	tt = render()
	if !tt.HasText("Copy code") {
		t.Fatalf("expected Copy code button even with empty code; texts=%q", tt.Texts())
	}

	flow = &Login{
		Machine: "local", Provider: "anthropic", State: "asking", URL: "",
		Prompt: &Prompt{Kind: "manual_code", Message: "Paste code"},
	}
	tt = render()
	if !tt.HasText("Paste") {
		t.Fatalf("expected Paste button in asking state; texts=%q", tt.Texts())
	}

	// 4. Prompt with Options (Anthropic browser vs copy_code, OpenAI Codex browser vs device_code)
	flow = &Login{
		Machine: "local", Provider: "anthropic", State: "asking",
		Prompt: &Prompt{
			Kind:    "choice",
			Message: "Choose sign-in method",
			Options: []Option{
				{ID: "browser", Label: "Open browser"},
				{ID: "copy_code", Label: "Paste code manually"},
			},
		},
	}
	tt = render()
	tt.Click("Paste code manually")
	tt.Frame()

	flow = &Login{
		Machine: "local", Provider: "openai-codex", State: "asking",
		Prompt: &Prompt{
			Kind:    "choice",
			Message: "Choose OpenAI sign-in",
			Options: []Option{
				{ID: "browser", Label: "Browser OAuth"},
				{ID: "device_code", Label: "Device code"},
			},
		},
	}
	tt = render()
	tt.Click("Device code")
	tt.Frame()

	// 5. Failed state: empty Detail vs huge 500-char Detail -> Try again
	retried := 0
	hugeErr := strings.Repeat("E", 500)
	flow = &Login{Machine: "local", Provider: "mistral", State: "failed", Detail: ""}
	ttRetry := ui.NewTester(func() {
		a.loginFlow(flow, vp, false, func() { retried++ })
	}, 900, 700)
	ttRetry.Frame()
	if !ttRetry.HasText("Sign-in failed") {
		t.Fatalf("expected fallback 'Sign-in failed' for empty Detail; texts=%q", ttRetry.Texts())
	}
	flow.Detail = hugeErr
	ttRetry = ui.NewTester(func() {
		a.loginFlow(flow, vp, false, func() { retried++ })
	}, 900, 700)
	ttRetry.Frame()
	ttRetry.Click("Try again")
	ttRetry.Frame()
	if retried != 1 {
		t.Fatalf("expected retried=1, got %d", retried)
	}

	sent := readSent()
	foundCopyCode, foundDeviceCode := false, false
	for _, m := range sent {
		if m["do"] == "login.answer" {
			txt, _ := m["text"].(string)
			if strings.TrimSpace(txt) == "" {
				t.Fatalf("whitespace-only input should NOT have sent login.answer, got %v", m)
			}
			if txt == "copy_code" {
				foundCopyCode = true
			}
			if txt == "device_code" {
				foundDeviceCode = true
			}
		}
	}
	if !foundCopyCode || !foundDeviceCode {
		t.Fatalf("expected option answers copy_code=%v device_code=%v; sent=%v", foundCopyCode, foundDeviceCode, sent)
	}
}

func TestAdversarialMultiAccountAndModelSwitching(t *testing.T) {
	o := testOrb(State{Self: "local"}, Home{
		Machines: []Machine{{ID: "local", Name: "Workstation", Self: true, Connected: true}},
	}, nil)
	readSent := captureOrbMessages(t, o)
	a := testApp(t, o)

	// Reset global providerPages for clean test isolation
	providerPages["local"] = &providerPage{
		loaded: true,
		accounts: []Account{
			{
				Provider: "anthropic", ProviderName: "Anthropic", ID: "anth-1", Name: "work@orb.dev", Active: true, Plan: "max",
				Windows: []Window{{Name: "5h", Left: 82}, {Name: "7d", Left: 10}},
			},
			{
				Provider: "anthropic", ProviderName: "Anthropic", ID: "anth-2", Name: "personal@orb.dev", Active: false, Plan: "pro",
				Windows: []Window{{Name: "5h", Left: 100}},
			},
			{
				Provider: "openai-codex", ProviderName: "OpenAI", ID: "oai-1", Name: "oai@orb.dev", Active: true, Plan: "plus",
			},
		},
	}

	// Test default model rendering across all 4 models & thinking tiers (including bare model name without "/")
	models := []struct {
		model    string
		thinking string
		want     string
	}{
		{"antigravity/gemini-4-neon", "off", "gemini-4-neon · off"},
		{"anthropic/claude-opus-4-6", "xhigh", "claude-opus-4-6 · xhigh"},
		{"mistral/mistral-medium-latest", "medium", "mistral-medium-latest · medium"},
		{"openai/gpt-5.4", "high", "gpt-5.4 · high"},
		{"gpt-5.4", "low", "gpt-5.4 · low"},
	}

	var tt *ui.Tester
	for _, tc := range models {
		a.defaults["local"] = &Tab{
			Model:    tc.model,
			Thinking: tc.thinking,
			Models:   []string{"antigravity/gemini-4-neon", "anthropic/claude-opus-4-6", "mistral/mistral-medium-latest", "openai/gpt-5.4"},
		}
		tt = ui.NewTester(func() {
			a.providersScreen("local")
		}, 900, 700)
		tt.Frame()
		if !tt.HasText(tc.want) {
			t.Fatalf("expected default model %q in providersScreen; texts=%q", tc.want, tt.Texts())
		}
	}

	// Click inactive Anthropic account to switch
	tt.Click("personal@orb.dev")
	tt.Frame()
	if providerPages["local"].switching != "anthropic/anth-2" {
		t.Fatalf("expected switching='anthropic/anth-2', got %q", providerPages["local"].switching)
	}
	_ = readSent()
}

func TestAdversarialMCPScreenEndToEnd(t *testing.T) {
	o := testOrb(State{Self: "local"}, Home{
		Machines: []Machine{
			{ID: "local", Name: "MacBook", Self: true, Connected: true},
			{ID: "remote-1", Name: "Studio", Self: false, Connected: true},
		},
	}, nil)
	readSent := captureOrbMessages(t, o)
	a := testApp(t, o)
	a.stack = []screen{{kind: "mcp", peer: "local"}}

	mcpPages["local"] = &mcpPage{
		loaded: true,
		servers: []MCPServer{
			{Name: "linear", Transport: "http", URL: "https://mcp.linear.app/mcp", Enabled: true, OAuth: true, SignedIn: false},
			{Name: "fs", Transport: "stdio", Command: "npx -y @modelcontextprotocol/server-filesystem /tmp", Enabled: true},
		},
	}

	renderMCP := func() *ui.Tester {
		tt := ui.NewTester(func() {
			a.mcpScreen(a.stack[len(a.stack)-1].peer)
		}, 900, 700)
		tt.Frame()
		return tt
	}
	tt := renderMCP()

	// 1. Validate submitMCPAdd error handling: empty name, invalid URL, valid remote URL, valid local command
	pg := mcpPages["local"]
	pg.name, pg.url, pg.local = "", "https://mcp.example.com/mcp", false
	a.submitMCPAdd("local", pg)
	if pg.note != "enter a server name" {
		t.Fatalf("expected 'enter a server name', got %q", pg.note)
	}

	pg.name, pg.url = "bad", "not-a-url"
	a.submitMCPAdd("local", pg)
	if !strings.Contains(pg.note, "valid http:// or https://") {
		t.Fatalf("expected invalid URL error, got %q", pg.note)
	}

	pg.name, pg.url, pg.token = "notion", "https://mcp.notion.so/mcp", ""
	a.submitMCPAdd("local", pg)
	pg.busy = false

	pg.local = true
	pg.name, pg.command = "git-mcp", "npx -y @modelcontextprotocol/server-git /repo"
	a.submitMCPAdd("local", pg)
	pg.busy = false

	// 2. Click "sign in ›" on linear -> sends login for mcp:linear
	tt.Click("sign in ›")
	tt.Frame()

	// 3. Simulate failed MCP OAuth -> must show Try again and Cancel (not stuck!)
	o.state.Login = &Login{
		Machine:  "local",
		Provider: "mcp:linear",
		State:    "failed",
		Detail:   "OAuth state mismatch",
	}
	tt = renderMCP()
	for _, want := range []string{"OAuth state mismatch", "Try again", "Cancel"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in failed MCP OAuth flow; texts=%q", want, tt.Texts())
		}
	}
	tt.Click("Cancel")
	tt.Frame()
	o.state.Login = nil
	tt = renderMCP()

	// 4. Switch target machine chip from MacBook -> Studio
	tt.Click("Studio")
	tt.Frame()
	if a.stack[len(a.stack)-1].peer != "remote-1" {
		t.Fatalf("expected MCP screen peer to switch to remote-1, got %q", a.stack[len(a.stack)-1].peer)
	}

	sent := readSent()
	foundMCPLogin, foundCancel := false, false
	for _, m := range sent {
		switch m["do"] {
		case "login":
			if m["provider"] == "mcp:linear" {
				foundMCPLogin = true
			}
		case "login.cancel":
			foundCancel = true
		}
	}
	if !foundMCPLogin || !foundCancel {
		t.Fatalf("missing expected MCP RPCs: mcpLogin=%v cancel=%v; sent=%v",
			foundMCPLogin, foundCancel, sent)
	}
}
