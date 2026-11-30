//go:build !windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/ai/auth/accounts"
	"github.com/OrdalieTech/orb/plugins/claudesessions"
)

// claudeOnPath puts a fake Claude Code CLI first on PATH, signed in as me@example.com (every
// fixture signs in as that address: the CLI's answer is cached process-wide), and turns Claude
// sessions on. Claude's own credentials are never read.
func claudeOnPath(t *testing.T) *config.SettingsManager {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\n[ \"$1 $2\" = \"auth status\" ] && printf '{\"loggedIn\":true,\"email\":\"me@example.com\",\"subscriptionType\":\"max\"}'\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin:/bin")
	settings, err := config.NewSettingsManager(dir, config.WithAgentDir(filepath.Join(dir, "agent")))
	if err != nil {
		t.Fatal(err)
	}
	settings.SetPluginEnabled(claudesessions.Name, true)
	return settings
}

// addedClaudeAccounts stores Claude accounts as claude-sessions signs them in: a configuration
// directory and the email it signed in with.
func addedClaudeAccounts(t *testing.T, store *accounts.Store, emails ...string) []string {
	t.Helper()
	var ids []string
	for _, email := range emails {
		credential := &aiauth.Credential{Type: aiauth.CredentialOAuth, Expires: time.Now().Add(time.Hour).UnixMilli()}
		for key, value := range map[string]string{"claudeConfigDir": "/accounts/" + email, "email": email, "label": email + " · Max"} {
			encoded, _ := json.Marshal(value)
			credential.SetExtra(key, encoded)
		}
		added, err := store.Add(t.Context(), claudesessions.Name, "", credential)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, added.ID)
	}
	return ids
}

// claudeDir is the configuration a session's Claude turns run with; the user's own login has none.
func claudeDir(t *testing.T, session *runtimeCredentials) string {
	t.Helper()
	credential, err := session.Read(t.Context(), claudesessions.Name)
	if err != nil {
		t.Fatal(err)
	}
	if credential == nil {
		return "ambient"
	}
	var dir string
	_ = json.Unmarshal(credential.Extra["claudeConfigDir"], &dir)
	return dir
}

// The user's own Claude Code login, a distinct account, takes its turn among the added ones, and
// a session on it keeps it, shows it, and leaves it when another account is chosen.
func TestRuntimeRotationTakesTurnsOnTheAmbientClaudeLogin(t *testing.T) {
	settings := claudeOnPath(t)
	store := accounts.NewStoreWithDocument(&testAccountsDoc{}, aiauth.NewMemoryStore(nil))
	ids := addedClaudeAccounts(t, store, "work@example.com", "spare@example.com")
	newSession := func() *runtimeCredentials {
		session := newRuntimeCredentials(store)
		session.ambient = claudeAmbientLogin(settings)
		return session
	}
	sessions := []*runtimeCredentials{newSession(), newSession(), newSession(), newSession()}
	want := []string{"ambient", "/accounts/work@example.com", "/accounts/spare@example.com", "ambient"}
	for range 3 {
		for i, session := range sessions {
			if got := claudeDir(t, session); got != want[i] {
				t.Fatalf("session %d runs on %q, want %q", i, got, want[i])
			}
		}
	}
	book := accountBook{store: store, credentials: sessions[0], runtime: sessions[0], settings: settings}
	active := func() string {
		t.Helper()
		rows, err := book.list(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		index := slices.IndexFunc(rows, func(row accounts.Account) bool { return row.Provider == claudesessions.Name && row.Active })
		if index < 0 {
			t.Fatalf("no active Claude account in %#v", rows)
		}
		return rows[index].ID
	}
	if got := active(); got != "ambient" {
		t.Fatalf("the session on the Claude Code login lists %q as its account", got)
	}
	if err := book.use(t.Context(), claudesessions.Name, ids[0]); err != nil {
		t.Fatal(err)
	}
	if got := claudeDir(t, sessions[0]); got != "/accounts/work@example.com" {
		t.Fatalf("after choosing an added account the session runs on %q", got)
	}
	if err := book.use(t.Context(), claudesessions.Name, "ambient"); err != nil {
		t.Fatal(err)
	}
	if got := claudeDir(t, sessions[0]); got != "ambient" || active() != "ambient" {
		t.Fatalf("after choosing the Claude Code login the session runs on %q", got)
	}
	// Signed in as an added account, the Claude Code login takes no turn of its own.
	same := accounts.NewStoreWithDocument(&testAccountsDoc{}, aiauth.NewMemoryStore(nil))
	addedClaudeAccounts(t, same, "me@example.com", "spare@example.com")
	for range 4 {
		session := newRuntimeCredentials(same)
		session.ambient = claudeAmbientLogin(settings)
		if got := claudeDir(t, session); got == "ambient" {
			t.Fatal("the Claude Code login took a turn as well as the account it is")
		}
	}
}

// An account chosen in a session before its first turn, the Claude Code login included, is the
// one it runs on, never the rotation's next.
func TestAChoiceBeforeTheFirstTurnIsHonoured(t *testing.T) {
	settings := claudeOnPath(t)
	store := accounts.NewStoreWithDocument(&testAccountsDoc{}, aiauth.NewMemoryStore(nil))
	ids := addedClaudeAccounts(t, store, "work@example.com", "spare@example.com")
	newSession := func() *runtimeCredentials {
		session := newRuntimeCredentials(store)
		session.ambient = claudeAmbientLogin(settings)
		return session
	}
	// The Claude Code login takes the first turn; the next is an added account.
	if got := claudeDir(t, newSession()); got != "ambient" {
		t.Fatalf("first turn on %q", got)
	}
	for _, choice := range []struct{ id, want string }{{"ambient", "ambient"}, {ids[1], "/accounts/spare@example.com"}} {
		session := newSession()
		book := accountBook{store: store, credentials: session, runtime: session, settings: settings}
		if err := book.use(t.Context(), claudesessions.Name, choice.id); err != nil {
			t.Fatal(err)
		}
		if got := claudeDir(t, session); got != choice.want {
			t.Fatalf("chose %s before the first turn, runs on %q", choice.id, got)
		}
	}
}
