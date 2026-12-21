package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Usage opens at once on what was read last, from the composer's plan orbits too, and refreshes
// in place; a narrow pane stacks the current account, names whole, and an account without windows
// says so on its row.
func TestUsageOpensAtOnceAndFitsANarrowPane(t *testing.T) {
	now := time.Now().UnixMilli()
	usage := &Usage{Plan: "max", At: now - 60_000, Windows: []Window{{Name: "5h", Left: 40, Resets: now + 3*3600_000, Span: 5 * 3600_000}, {Name: "7d", Left: 70, Span: 7 * 24 * 3600_000}}}
	tab := Tab{ID: "w", Title: "Work", Peer: self, Loaded: true, Model: "anthropic/claude-opus-5-5", Usage: usage}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{Machines: machines(0)}, nil)
	sentLines(t, o) // the view answers nothing: Usage must not wait on it
	a := testApp(t, o)
	a.navMode = "sidebar"
	a.show("w")
	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, o)
	accounts := []Account{
		{Provider: "anthropic", ProviderName: "Anthropic (Claude)", ID: "a1", Name: "baudouin.arbaretier@ordalie-research.example", Active: true, Plan: "max"},
		{Provider: "google", ProviderName: "Google (Gemini)", ID: "g1", Name: "Default"},
		{Provider: "openai-codex", ProviderName: "OpenAI Codex (ChatGPT)", ID: "o1", Name: "lea", Plan: "pro", Windows: []Window{{Name: "7d", Left: 91, Resets: now + 6*24*3600_000, Span: 7 * 24 * 3600_000}}},
	}
	*a.providerPage(self) = providerPage{loaded: true, read: now - 120_000, accounts: accounts}
	if err := tt.Click("Claude Max · plan windows"); err != nil {
		t.Fatal(err)
	}
	tt.Frame() // one frame, nothing read back yet
	if !a.usageOpen || !tt.HasExactText("Usage") || !tt.HasExactText("60") {
		t.Fatalf("Usage did not show at once on what was read last: %q", tt.Texts())
	}
	if !a.providerPage(self).reading {
		t.Fatal("opening Usage did not read the accounts again")
	}
	if !tt.HasExactText("no limits reported") {
		t.Fatalf("an account without windows says nothing: %q", tt.Texts())
	}

	// The reading comes back (this test's view answers nothing, so it is put back by hand).
	frames(tt, o)
	pg := a.providerPage(self)
	pg.accounts, pg.read = accounts, time.Now().UnixMilli()
	tt.Resize(700, 820)
	a.bump()
	frames(tt, o)
	name, ok := tt.Find("baudouin.arbaretier@ordalie-research.example · this conversation's provider")
	if !ok || name.X+name.W > 700 {
		t.Fatalf("the account's name is cut in a narrow window: %+v %q", name, tt.Texts())
	}
	numeral, _ := tt.Find("60")
	if numeral.Y < name.Y {
		t.Fatal("narrow, the numbers do not follow the account's name")
	}
	if wide := tt.Image().Bounds().Dx(); wide > 700 {
		t.Fatalf("drawn %d wide", wide)
	}
	// Narrow, another account's bars go on their own line under its name, never over it.
	who, _ := tt.Find("lea")
	pct, ok := tt.Find("9%")
	if !ok || pct.Y < who.Y+who.H && pct.X < who.X+who.W {
		t.Fatalf("the bars draw over the account's name: name %+v, bar %+v", who, pct)
	}
	// Narrower still, they go under it.
	tt.Resize(640, 600)
	a.bump()
	frames(tt, o)
	who, _ = tt.Find("lea")
	if pct, ok = tt.Find("9%"); !ok || pct.Y < who.Y+who.H {
		t.Fatalf("640 wide, the bars are not under the account's name: name %+v, bar %+v", who, pct)
	}

	// Before any reading, the rows say so.
	a.providerPage(self).read, o.state.Tabs[0].Usage = 0, nil
	a.bump()
	frames(tt, o)
	if !tt.HasExactText("not read yet") {
		t.Fatalf("before a reading, no `not read yet`: %q", tt.Texts())
	}
}
