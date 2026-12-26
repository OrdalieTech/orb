//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/ai/auth/accounts"
	"github.com/OrdalieTech/orb/plugins/antigravity"
)

// Gemini conversations stay on the account the user chose: several Google accounts never take turns,
// and a refused one is not left for the next.
func TestGoogleAccountsChangeOnlyByHand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin:/bin")
	if err := os.WriteFile(filepath.Join(dir, "agy"), []byte("#!/bin/sh\necho 'Signed in as me@example.com (Google OAuth).'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	settings, err := config.NewSettingsManager(dir, config.WithAgentDir(filepath.Join(dir, "agent")))
	if err != nil {
		t.Fatal(err)
	}
	settings.SetPluginEnabled(antigravity.Name, true)
	store := accounts.NewStoreWithDocument(&testAccountsDoc{}, aiauth.NewMemoryStore(nil))
	var ids []string
	for range 2 {
		added, err := store.Add(t.Context(), antigravity.Name, "", &aiauth.Credential{Type: aiauth.CredentialOAuth, Expires: time.Now().Add(time.Hour).UnixMilli()})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, added.ID)
	}
	book := func() accountBook {
		session := newRuntimeCredentials(store)
		session.ambient = ambientEmail(settings)
		if _, err := session.Read(t.Context(), antigravity.Name); err != nil {
			t.Fatal(err)
		}
		return accountBook{store: store, credentials: session, runtime: session, settings: settings}
	}
	listed := func() string {
		rows, err := book().list(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var active []string
		for _, row := range rows {
			if row.Provider == antigravity.Name && row.Active {
				active = append(active, row.ID)
			}
		}
		if !slices.ContainsFunc(rows, func(row accounts.Account) bool { return row.ID == "ambient" && row.Name == "me@example.com" }) {
			t.Fatalf("the user's own agy sign-in is not listed: %+v", rows)
		}
		return strings.Join(active, " ")
	}
	for _, id := range []string{ids[0], ids[1], "ambient"} {
		if err := book().use(t.Context(), antigravity.Name, id); err != nil {
			t.Fatal(err)
		}
		// Failover leaves alone a provider whose requests it cannot place on one of the accounts.
		if got := book().runtime.accountFailover(store, false).Account(t.Context(), antigravity.Name); got != "" {
			t.Fatalf("a refusal would move the conversation from %q to another account", got)
		}
		for range 3 {
			if got := listed(); got != id {
				t.Fatalf("a new conversation runs on %q, want the chosen %q", got, id)
			}
		}
	}
}
