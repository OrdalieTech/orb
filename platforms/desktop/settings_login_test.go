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
