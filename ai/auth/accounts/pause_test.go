package accounts

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/OrdalieTech/orb/ai/auth"
)

func pausable(t *testing.T, names ...string) (*Store, []string) {
	t.Helper()
	store := NewStoreWithDocument(&memoryDocument{}, nil)
	var ids []string
	for _, name := range names {
		added, err := store.Add(t.Context(), "claude-sessions", name, auth.APIKeyCredential(name))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, added.ID)
	}
	return store, ids
}

func pause(t *testing.T, store *Store, id string, refusal Refusal) {
	t.Helper()
	if err := store.Pause(t.Context(), "claude-sessions", id, refusal); err != nil {
		t.Fatal(err)
	}
}

func turns(t *testing.T, store *Store, n int) []string {
	t.Helper()
	var got []string
	for range n {
		chosen, _, err := store.NextAccount(context.Background(), "claude-sessions", "")
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, chosen.Name)
	}
	return got
}

// A refused account misses its turns until it is due another try, and waits longer each time it
// is refused again; an answer forgets the refusals.
func TestARefusedAccountWaitsThenGetsAnotherChance(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store, ids := pausable(t, "one", "two", "three")
		refused := Refusal{Reason: PauseRefused, Message: "login expired"}
		for _, wait := range []time.Duration{15 * time.Minute, time.Hour, 6 * time.Hour, 6 * time.Hour} {
			pause(t, store, ids[1], refused)
			// Sessions refused together count once.
			pause(t, store, ids[1], refused)
			if got := turns(t, store, 4); slices.Contains(got, "two") {
				t.Fatalf("a paused account took a turn: %q", got)
			}
			time.Sleep(wait - time.Second)
			if paused, _ := store.Paused("claude-sessions", ids[1]); paused == nil || paused.Message != "login expired" {
				t.Fatalf("not paused %s after the refusal: %#v", wait-time.Second, paused)
			}
			time.Sleep(time.Second)
			if got := turns(t, store, 3); !slices.Contains(got, "two") {
				t.Fatalf("no second chance after %s: %q", wait, got)
			}
		}
		sent := time.Now()
		time.Sleep(time.Second)
		pause(t, store, ids[1], refused)
		if err := store.Resume(t.Context(), "claude-sessions", ids[1], sent); err != nil {
			t.Fatal(err)
		}
		if paused, _ := store.Paused("claude-sessions", ids[1]); paused == nil {
			t.Fatal("an answer to an older request ended the pause")
		}
		time.Sleep(time.Second)
		if err := store.Resume(t.Context(), "claude-sessions", ids[1], time.Now()); err != nil {
			t.Fatal(err)
		}
		pause(t, store, ids[1], refused)
		if paused, _ := store.Paused("claude-sessions", ids[1]); paused == nil || time.Until(paused.Until) != 15*time.Minute {
			t.Fatalf("an answer did not start the waits over: %#v", paused)
		}
	})
}

// A limit lasts until the time the provider gave, and with every account paused the one due first
// is tried.
func TestTheAccountDueFirstIsTriedWhenAllArePaused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store, ids := pausable(t, "one", "two", "three")
		pause(t, store, ids[0], Refusal{Reason: PauseLimit, Until: time.Now().Add(3 * time.Hour)})
		pause(t, store, ids[1], Refusal{Reason: PauseLimit, Until: time.Now().Add(2 * time.Hour)})
		pause(t, store, ids[2], Refusal{Reason: PauseLimit, Until: time.Now().Add(-time.Hour)}) // a reset already past says nothing
		if got := turns(t, store, 2); !slices.Equal(got, []string{"three", "three"}) {
			t.Fatalf("turns = %q", got)
		}
		candidates, err := store.Candidates(t.Context(), "claude-sessions", "")
		if err != nil || len(candidates) != 3 || candidates[0].ID != ids[2] || candidates[1].ID != ids[1] {
			t.Fatalf("candidates = %#v, %v", candidates, err)
		}
		time.Sleep(2 * time.Hour)
		if got := turns(t, store, 3); slices.Contains(got, "one") || !slices.Contains(got, "two") {
			t.Fatalf("turns after two resets = %q", got)
		}
	})
}

// Choosing an account or signing in to it again ends its pause, and pauses never leave the device.
func TestAChoiceOrANewSignInEndsAPause(t *testing.T) {
	store := NewStoreWithDocument(&memoryDocument{}, nil)
	login := func(dir string) *auth.Credential {
		credential := &auth.Credential{Type: auth.CredentialOAuth}
		for key, value := range map[string]string{"claudeConfigDir": dir, "email": "me@example.com"} {
			raw, _ := json.Marshal(value)
			credential.SetExtra(key, raw)
		}
		return credential
	}
	added, err := store.Add(t.Context(), "claude-sessions", "", login("/accounts/old"))
	if err != nil {
		t.Fatal(err)
	}
	paused := func() bool {
		rows, err := store.Accounts(t.Context())
		if err != nil || len(rows) != 1 {
			t.Fatalf("rows = %#v, %v", rows, err)
		}
		return rows[0].Pause != nil
	}
	refused := Refusal{Reason: PauseRefused, Message: "secret-message"}
	pause(t, store, added.ID, refused)
	shared, err := store.Shareable(t.Context())
	if raw, _ := json.Marshal(shared); err != nil || strings.Contains(string(raw), "secret-message") || !paused() {
		t.Fatalf("shared = %s, %v", raw, err)
	}
	if err := store.Select(t.Context(), "claude-sessions", added.ID); err != nil || paused() {
		t.Fatalf("still paused after being chosen, %v", err)
	}
	pause(t, store, added.ID, refused)
	again, err := store.Add(t.Context(), "claude-sessions", "", login("/accounts/new"))
	if err != nil || again.ID != added.ID || paused() {
		t.Fatalf("signing in again = %#v, %v", again, err)
	}
	credential, err := store.Read(t.Context(), "claude-sessions")
	if err != nil || string(credential.Extra["claudeConfigDir"]) != `"/accounts/new"` {
		t.Fatalf("credential = %#v, %v", credential, err)
	}
}

// The user's own login stands in for an added account of the same subscription whose sign-in died.
func TestTheAmbientLoginReplacesItsRefusedTwin(t *testing.T) {
	store, _ := pausable(t, "spare")
	credential := &auth.Credential{Type: auth.CredentialOAuth}
	credential.SetExtra("email", []byte(`"me@example.com"`))
	twin, err := store.Add(t.Context(), "claude-sessions", "twin", credential)
	if err != nil {
		t.Fatal(err)
	}
	has := func() bool {
		candidates, err := store.Candidates(t.Context(), "claude-sessions", "me@example.com")
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(candidates, func(a Account) bool { return a.ID == DefaultID })
	}
	if has() {
		t.Fatal("one subscription counted twice")
	}
	pause(t, store, twin.ID, Refusal{Reason: PauseLimit})
	if has() {
		t.Fatal("a spent subscription was offered again through the ambient login")
	}
	pause(t, store, twin.ID, Refusal{Reason: PauseRefused})
	if !has() {
		t.Fatal("the working ambient login was left out")
	}
}
