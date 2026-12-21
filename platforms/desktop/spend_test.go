package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/mitosis/view"
	"github.com/egoist/mygo/ui"
)

// planAndSpend is this computer with a Claude conversation reading its Max windows, the plans its
// conversations read by provider, and this week's spend on Google, paid by API key.
func planAndSpend() (State, Home) {
	now := time.Now().UnixMilli()
	max5h := Usage{Plan: "Max", At: now - 60_000, Windows: []Window{{Name: "5h", Left: 16, Resets: now + 3600_000}}}
	sessions := Usage{Plan: "Pro", At: now - 30_000, Windows: []Window{{Name: "5h", Left: 70, Resets: now + 3600_000}}}
	m := machines(0)
	m[0].Plans = map[string]Usage{"anthropic": max5h, "claude-sessions": sessions}
	m[0].Spend = &Spend{Since: now - 7*24*3600_000, At: now - 60_000, Providers: map[string]float64{"google": 4.21, "openai": 0}}
	state := State{Self: self, Up: true, Tabs: []Tab{
		{ID: "claude", Title: "Rate limiter", Peer: self, Loaded: true, Model: "anthropic/claude-opus-5-5", Usage: &max5h},
		{ID: "gemini", Title: "Payments latency", Peer: self, Loaded: true, Model: "google/gemini-4-neon"},
		{ID: "sessions", Title: "Docs pass", Peer: self, Loaded: true, Model: "claude-sessions/claude-opus-5-5"},
		{ID: "codex", Title: "Log parser", Peer: self, Loaded: true, Model: "openai/gpt-6.3"},
	}}
	return state, Home{Machines: m}
}

// The composer's instrument belongs to the model's provider: a Gemini route or conversation on an
// API key says this week's spend, never Claude's 84%; a conversation on claude-sessions reads
// that provider's plan; with neither plan nor spend there is nothing.
func TestPlanOrSpendNeverBorrowsAnotherProvider(t *testing.T) {
	state, home := planAndSpend()
	o := testOrb(state, home, nil)
	a := testApp(t, o)
	a.navMode, a.onboardDismissed = "sidebar", true // one conversation drawn at a time

	route := &Tab{Peer: self, Model: "google/gemini-4-neon"}
	if u := a.planFor(route); u != nil {
		t.Fatalf("a Gemini route borrowed a plan: %+v", u)
	}
	if d, p := a.spendFor(route); d != 4.21 || p != "google" {
		t.Fatalf("a Gemini route's spend is %v on %q", d, p)
	}
	if u := a.planFor(o.tab("sessions")); u == nil || u.Plan != "Pro" {
		t.Fatalf("a claude-sessions conversation reads %+v, want its provider's Pro windows", u)
	}
	if u := a.planFor(o.tab("claude")); u == nil || u.Plan != "Max" {
		t.Fatalf("a Claude conversation reads %+v, want its own Max windows", u)
	}
	if u, d := a.planFor(o.tab("codex")), a.spendFor; u != nil {
		t.Fatalf("an OpenAI conversation borrowed %+v", u)
	} else if spent, _ := d(o.tab("codex")); spent != 0 {
		t.Fatalf("an OpenAI conversation that cost nothing says %v", spent)
	}

	for _, c := range []struct {
		tab, want, never string
	}{
		{"gemini", "$4.21 on google this week, on this computer", "Max"},
		{"codex", "", "$"},
	} {
		a.show(c.tab)
		tt := ui.NewTesterWith(a.view, 1280, 800, ui.TesterOptions{Now: time.Now()})
		frames(tt, o)
		var names []string
		for _, n := range tt.AccessAll() {
			names = append(names, n.Name)
		}
		if c.want != "" && !slices.Contains(names, c.want) {
			t.Errorf("%s: no %q in %q", c.tab, c.want, names)
		}
		if c.want != "" && !tt.HasExactText("$4.21") {
			t.Errorf("%s: the composer does not say $4.21: %q", c.tab, tt.Texts())
		}
		if tt.HasExactText("84%") || slices.ContainsFunc(names, func(n string) bool { return len(n) >= len(c.never) && n[:len(c.never)] == c.never }) {
			t.Errorf("%s: the composer borrowed another provider's reading: %q", c.tab, names)
		}
	}
}

// Dollars read as cents under $100, whole dollars from there, <$0.01 below a cent.
func TestMoney(t *testing.T) {
	for d, want := range map[float64]string{4.21: "$4.21", 0.004: "<$0.01", 0.01: "$0.01", 99.994: "$99.99", 99.996: "$100", 128.4: "$128"} {
		if got := money(d); got != want {
			t.Errorf("money(%v) = %q, want %q", d, got, want)
		}
	}
}

// Usage says the spend on the account it belongs to, in place of `no limits reported`: on the
// conversation's own account, `$4.21` with `spent on google this week, on this computer` beside
// it; on another account's row, `$4.21 this week`; and a provider with spend and no account
// listed gets its own `google · API key` row. No provider shows twice.
func TestUsageSaysSpendOnItsAccount(t *testing.T) {
	now := time.Now().UnixMilli()
	google := Account{Provider: "google", ProviderName: "Google (Gemini)", ID: "g", Name: "API key", Active: true}
	claude := Account{Provider: "anthropic", ProviderName: "Anthropic (Claude)", ID: "c", Name: "me", Active: true, Plan: "max",
		Windows: []Window{{Name: "5h", Left: 16, Resets: now + 3600_000}}}
	for _, c := range []struct {
		name, tab string
		accounts  []Account
		want      []string
		never     []string
	}{
		{"its own account", "gemini", []Account{google, claude}, []string{"$4.21", "spent on google this week, on this computer"}, []string{"google · API key", "no limits reported", "$4.21 this week"}},
		{"another account's row", "claude", []Account{google, claude}, []string{"$4.21 this week"}, []string{"google · API key", "no limits reported"}},
		{"no account listed", "claude", []Account{claude}, []string{"google · API key", "$4.21 this week"}, []string{"openai · API key"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			state, home := planAndSpend()
			o := testOrb(state, home, nil)
			a := testApp(t, o)
			a.navMode, a.onboardDismissed = "sidebar", true
			*a.providerPage(self) = providerPage{loaded: true, read: now, accounts: c.accounts}
			a.show(c.tab)
			a.openUsage()
			tt := ui.NewTesterWith(a.view, 1280, 800, ui.TesterOptions{Now: time.Now()})
			frames(tt, o)
			for _, w := range c.want {
				if !tt.HasExactText(w) {
					t.Errorf("no %q: %q", w, tt.Texts())
				}
			}
			for _, n := range c.never {
				if tt.HasExactText(n) {
					t.Errorf("says %q: %q", n, tt.Texts())
				}
			}
		})
	}
}

// The composer with spend on an API-key conversation, and Usage with the spend row, in light and
// dark, into ORB_SPEND_SHOT_DIR.
func TestSpendShots(t *testing.T) {
	dir := os.Getenv("ORB_SPEND_SHOT_DIR")
	if dir == "" {
		t.Skip("set ORB_SPEND_SHOT_DIR to draw the composer's spend and Usage's spend row")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		theme := map[bool]string{false: "light", true: "dark"}[dark]
		for _, usage := range []bool{false, true} {
			state, home := planAndSpend()
			o := testOrb(state, home, map[string][]Row{"gemini": {{Key: "u", Kind: "you", Text: "Why did payments p99 jump at 14:00?"},
				{Key: "m", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "The retry budget doubled under the new client, so each slow call came back twice."}}}}}})
			a := testApp(t, o)
			a.navMode, a.onboardDismissed = "sidebar", true
			now := time.Now().UnixMilli()
			*a.providerPage(self) = providerPage{loaded: true, read: now, accounts: []Account{
				{Provider: "google", ProviderName: "Google (Gemini)", ID: "g", Name: "API key", Active: true},
				{Provider: "anthropic", ProviderName: "Anthropic (Claude)", ID: "c", Name: "me", Active: true, Plan: "max", Windows: []Window{{Name: "5h", Left: 16, Resets: now + 3600_000}, {Name: "7d", Left: 58, Resets: now + 4*24*3600_000}}},
			}}
			o.home.Machines[0].Spend.Providers["openai"] = 0.37 // no account listed: a row of its own
			a.show("gemini")
			name := "composer-spend"
			if usage {
				a.openUsage()
				name = "usage-spend"
			}
			tt := ui.NewTesterWith(a.view, 1280, 800, ui.TesterOptions{Now: time.Now()})
			tt.SetScale(2)
			tt.SetDark(dark)
			frames(tt, o)
			savePNG(t, filepath.Join(dir, name+"-"+theme+".png"), tt.Image())
		}
	}
}

// What the view sends of a machine's plans and spend reads into the app's Machine as it is.
func TestPlansAndSpendReadFromTheView(t *testing.T) {
	sent := view.Machine{ID: self, Name: "this computer",
		Plans: map[string]view.Usage{"anthropic": {Plan: "Max", At: 42, Windows: []view.Window{{Name: "5h", Left: 16}}}},
		Spend: &view.Spend{Since: 1, At: 2, Providers: map[string]float64{"google": 4.21}}}
	var got Machine
	if err := json.Unmarshal(mitosis.JSON(sent), &got); err != nil {
		t.Fatal(err)
	}
	if p := got.Plans["anthropic"]; p.Plan != "Max" || p.At != 42 || len(p.Windows) != 1 || p.Windows[0].Left != 16 {
		t.Fatalf("plans read as %+v", got.Plans)
	}
	if got.Spend == nil || got.Spend.Since != 1 || got.Spend.At != 2 || got.Spend.Providers["google"] != 4.21 {
		t.Fatalf("spend read as %+v", got.Spend)
	}
}
