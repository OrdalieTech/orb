package accounts

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/OrdalieTech/orb/ai/auth"
)

// memoryDocument serializes updates like a host Store document.
type memoryDocument struct {
	mu   sync.Mutex
	data []byte
}

func (d *memoryDocument) Read(context.Context) ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.data, nil
}

func (d *memoryDocument) Update(_ context.Context, change func([]byte) ([]byte, error)) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	next, err := change(d.data)
	if err == nil {
		d.data = next
	}
	return err
}

func TestOAuthIdentityKeepsAccountsSeparateAndRefreshesExisting(t *testing.T) {
	token := func(account, plan string) string {
		return "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user","https://api.openai.com/auth":{"chatgpt_account_id":"`+account+`","chatgpt_plan_type":"`+plan+`"}}`)) + ".signature"
	}
	store := NewStoreWithDocument(&memoryDocument{}, nil)
	first, err := store.Add(t.Context(), "openai-codex", "Work", auth.OAuthCredential("first-refresh", token("work", "plus"), 0))
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Add(t.Context(), "openai-codex", "Personal", auth.OAuthCredential("second-refresh", token("personal", "plus"), 0))
	if err != nil || first.ID == second.ID {
		t.Fatal("merged distinct subscription accounts", err)
	}
	renewed, err := store.Add(t.Context(), "openai-codex", "Work", auth.OAuthCredential("renewed-refresh", token("work", "pro"), 0))
	if err != nil || renewed.ID != first.ID {
		t.Fatal("duplicated a reconnected account", err)
	}
	rows, err := store.Accounts(t.Context())
	if err != nil || len(rows) != 2 {
		t.Fatal("unexpected account count", err)
	}
	// Re-signing in without passing a name (as orb login --json does) preserves the account's name.
	relogged, err := store.Add(t.Context(), "openai-codex", "", auth.OAuthCredential("renewed-refresh-2", token("work", "pro"), 10))
	if err != nil || relogged.ID != first.ID || relogged.Name != "Work" {
		t.Fatalf("re-login erased account name: %#v, %v", relogged, err)
	}
	// Same for a named default account in auth.json.
	base := auth.NewMemoryStore(map[string]*auth.Credential{"openai-codex": auth.OAuthCredential("base-r", token("base", "plus"), 0)})
	withBase := NewStoreWithDocument(&memoryDocument{}, base)
	if err := withBase.Rename(t.Context(), "openai-codex", DefaultID, "Main"); err != nil {
		t.Fatal(err)
	}
	reloggedBase, err := withBase.Add(t.Context(), "openai-codex", "", auth.OAuthCredential("base-r2", token("base", "plus"), 20))
	if err != nil || reloggedBase.ID != DefaultID || reloggedBase.Name != "Main" {
		t.Fatalf("re-login erased default account name: %#v, %v", reloggedBase, err)
	}
}

// A credential held by another program (a CLI's own sign-in) has no token to
// read a name from; it names itself, and deselecting it returns the provider to
// its default source even when Orb stores no default.
func TestExternalAccountNamesItselfAndDeselects(t *testing.T) {
	ctx := context.Background()
	doc := &memoryDocument{}
	store := NewStoreWithDocument(doc, nil)
	credential := &auth.Credential{Type: auth.CredentialOAuth}
	credential.SetExtra("label", []byte(`"second@example.com · Max"`))
	added, err := store.Add(ctx, "external", "", credential)
	if err != nil || added.Name != "second@example.com · Max" || !added.Active {
		t.Fatalf("added = %#v, %v", added, err)
	}
	if err := store.Deselect(ctx, "external"); err != nil {
		t.Fatal(err)
	}
	rows, err := store.Accounts(ctx)
	if err != nil || len(rows) != 1 || rows[0].Active {
		t.Fatalf("after deselect = %#v, %v", rows, err)
	}
	if current, err := store.Read(ctx, "external"); err != nil || current != nil {
		t.Fatalf("deselected provider still reads %#v, %v", current, err)
	}
	// On-disk compatibility with 0.25.0: Deselect never writes DefaultID into Active, so an older
	// binary that validates Active entries against Accounts (and ignores unknown fields) reads it.
	var older struct {
		Version  int               `json:"version"`
		Accounts []record          `json:"accounts"`
		Active   map[string]string `json:"active"`
	}
	if err := json.Unmarshal(doc.data, &older); err != nil {
		t.Fatalf("unmarshal accounts.json: %v", err)
	}
	seen := map[string]string{}
	for _, a := range older.Accounts {
		seen[a.ID] = a.Provider
	}
	for provider, id := range older.Active {
		if id == DefaultID || seen[id] != provider {
			t.Fatalf("active[%q] = %q violates 0.25.0 rule: %s", provider, id, doc.data)
		}
	}
	// Selecting the named account again clears ambient and reactivates it.
	if err := store.Select(ctx, "external", added.ID); err != nil {
		t.Fatal(err)
	}
	if rows, err := store.Accounts(ctx); err != nil || len(rows) != 1 || !rows[0].Active {
		t.Fatalf("after re-select = %#v, %v", rows, err)
	}
}

func TestRenameEveryAccountAndClearName(t *testing.T) {
	ctx := t.Context()
	base := auth.NewMemoryStore(map[string]*auth.Credential{"provider": auth.APIKeyCredential("default-key")})
	doc := &memoryDocument{data: []byte(`{"version":1,"accounts":[],"active":{},"names":{"provider":"Existing default"}}`)}
	store := NewStoreWithDocument(doc, base)
	added, err := store.Add(ctx, "provider", "Work", auth.APIKeyCredential("work-key"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{DefaultID, added.ID, "ambient", "runtime", "external-source"} {
		t.Run(id, func(t *testing.T) {
			if err := store.Rename(ctx, "provider", id, "  Renamed  "); err != nil {
				t.Fatal(err)
			}
			if err := store.Rename(ctx, "provider", id, strings.Repeat("x", 129)); err == nil {
				t.Fatal("accepted an oversized name")
			}
			if err := store.Rename(ctx, "provider", id, " \t "); err != nil {
				t.Fatalf("clear name: %v", err)
			}
		})
	}
	rows, err := NewStoreWithDocument(doc, base).Accounts(ctx)
	if err != nil || len(rows) != 2 {
		t.Fatalf("accounts = %v, %v", rows, err)
	}
	for _, row := range rows {
		if row.Name != "Default" {
			t.Fatalf("cleared name = %q", row.Name)
		}
	}
	credential, err := store.Read(ctx, "provider")
	if err != nil || credential == nil || credential.Key == nil || *credential.Key != "work-key" {
		t.Fatal("renaming changed the active credential", err)
	}
}

func TestSynthesizedNamesSurviveReopeningAndStayScopedToIdentity(t *testing.T) {
	doc := &memoryDocument{data: []byte(`{"version":1,"accounts":[],"active":{},"names":{"provider":"Existing default"}}`)}
	store := NewStoreWithDocument(doc, nil)
	for _, item := range []struct{ provider, id, name string }{
		{"provider", "ambient", "  Personal ☀  "},
		{"provider", "runtime", "Command line"},
		{"provider/source", "ambient", "Other provider"},
		{"provider", "source/ambient", "Other identity"},
	} {
		if err := store.Rename(t.Context(), item.provider, item.id, item.name); err != nil {
			t.Fatal(err)
		}
	}
	rows := []Account{
		{Provider: "provider", ID: DefaultID, Name: "Default"},
		{Provider: "provider", ID: "ambient", Name: "Original ambient", Active: true},
		{Provider: "provider", ID: "runtime", Name: "Original runtime"},
		{Provider: "provider/source", ID: "ambient"},
		{Provider: "provider", ID: "source/ambient"},
		{Provider: "unrelated", ID: "ambient", Name: "Unrelated"},
	}
	if err := NewStoreWithDocument(doc, nil).ApplyNames(rows); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"Existing default", "Personal ☀", "Command line", "Other provider", "Other identity", "Unrelated"} {
		if rows[i].Name != want {
			t.Errorf("row %d name = %q, want %q", i, rows[i].Name, want)
		}
	}
	if !rows[1].Active {
		t.Fatal("applying names changed selection")
	}
	if err := store.Rename(t.Context(), "provider", "ambient", ""); err != nil {
		t.Fatal(err)
	}
	rows[1].Name = "Updated ambient label"
	if err := NewStoreWithDocument(doc, nil).ApplyNames(rows); err != nil {
		t.Fatal(err)
	}
	if rows[1].Name != "Updated ambient label" {
		t.Fatal("clearing retained the old override")
	}
}

func TestAccountRoundRobin(t *testing.T) {
	ctx := t.Context()

	t.Run("single account does not rotate or write", func(t *testing.T) {
		doc := &memoryDocument{}
		base := auth.NewMemoryStore(map[string]*auth.Credential{
			"openai-codex": auth.APIKeyCredential("only-key"),
		})
		store := NewStoreWithDocument(doc, base)

		chosen, rotated, err := store.NextAccount(ctx, "openai-codex")
		if err != nil {
			t.Fatal(err)
		}
		if rotated || chosen.ID != "" {
			t.Fatalf("expected no rotation for single account, got chosen=%#v rotated=%v", chosen, rotated)
		}
		if len(doc.data) != 0 {
			t.Fatalf("expected zero writes to accounts document, got %s", doc.data)
		}
		active, err := store.ActiveID(ctx, "openai-codex")
		if err != nil || active != DefaultID {
			t.Fatalf("ActiveID = %q, %v; want %q", active, err, DefaultID)
		}
	})

	t.Run("two accounts default plus named rotates cleanly without changing active", func(t *testing.T) {
		doc := &memoryDocument{}
		base := auth.NewMemoryStore(map[string]*auth.Credential{
			"openai-codex": auth.APIKeyCredential("default-key"),
		})
		store := NewStoreWithDocument(doc, base)
		acct2, err := store.Add(ctx, "openai-codex", "Second", auth.APIKeyCredential("second-key"))
		if err != nil {
			t.Fatal(err)
		}
		activeBefore, err := store.ActiveID(ctx, "openai-codex")
		if err != nil || activeBefore != acct2.ID {
			t.Fatalf("ActiveID before = %q, %v; want %q", activeBefore, err, acct2.ID)
		}

		want := []string{DefaultID, acct2.ID, DefaultID, acct2.ID}
		for i, wantID := range want {
			chosen, rotated, err := store.NextAccount(ctx, "openai-codex")
			if err != nil {
				t.Fatalf("step %d: %v", i, err)
			}
			if !rotated || chosen.ID != wantID {
				t.Fatalf("step %d: got (%q, %v), want (%q, true)", i, chosen.ID, rotated, wantID)
			}
		}

		activeAfter, err := store.ActiveID(ctx, "openai-codex")
		if err != nil || activeAfter != activeBefore {
			t.Fatalf("NextAccount mutated ActiveID: got %q, want %q", activeAfter, activeBefore)
		}

		// Verify Shareable does NOT include Rotation.
		shared, err := store.Shareable(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range shared {
			if strings.Contains(k, "rotation") || strings.Contains(string(v), "rotation") {
				t.Fatalf("Shareable leaked rotation state: %s = %s", k, v)
			}
		}
	})

	t.Run("three named accounts rotate in slice order", func(t *testing.T) {
		doc := &memoryDocument{}
		store := NewStoreWithDocument(doc, nil)
		acct1, err := store.Add(ctx, "claude-sessions", "One", auth.APIKeyCredential("k1"))
		if err != nil {
			t.Fatal(err)
		}
		acct2, err := store.Add(ctx, "claude-sessions", "Two", auth.APIKeyCredential("k2"))
		if err != nil {
			t.Fatal(err)
		}
		acct3, err := store.Add(ctx, "claude-sessions", "Three", auth.APIKeyCredential("k3"))
		if err != nil {
			t.Fatal(err)
		}

		want := []string{acct1.ID, acct2.ID, acct3.ID, acct1.ID}
		for i, wantID := range want {
			chosen, rotated, err := store.NextAccount(ctx, "claude-sessions")
			if err != nil {
				t.Fatalf("step %d: %v", i, err)
			}
			if !rotated || chosen.ID != wantID {
				t.Fatalf("step %d: got (%q, %v), want (%q, true)", i, chosen.ID, rotated, wantID)
			}
		}
	})
}
