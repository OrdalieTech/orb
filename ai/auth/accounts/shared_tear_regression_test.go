package accounts

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/OrdalieTech/orb/ai/auth"
)

// Regression: MergeShared updating an active account ID to a different provider must clear
// d.Active[oldProvider] instead of leaving a dangling selection that breaks decodeDocument.
func TestMergeSharedProviderChangeClearsStaleActiveSelection(t *testing.T) {
	ctx := context.Background()
	store := NewStoreWithDocument(&memoryDocument{}, auth.NewMemoryStore(nil))

	added, err := store.Add(ctx, "openai", "Work", auth.APIKeyCredential("sk-old"))
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := store.Select(ctx, "openai", added.ID); err != nil {
		t.Fatalf("Select: %v", err)
	}

	raw, err := json.Marshal(map[string]any{
		"provider":   "anthropic",
		"name":       "Reassigned",
		"credential": auth.APIKeyCredential("sk-new"),
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if _, err := store.MergeShared(ctx, []map[string]json.RawMessage{{added.ID: raw}}, false, nil); err != nil {
		t.Fatalf("MergeShared: %v", err)
	}
	accts, err := store.Accounts(ctx)
	if err != nil {
		t.Fatalf("Accounts failed after provider reassignment (store corrupted): %v", err)
	}
	if len(accts) != 1 || accts[0].Provider != "anthropic" {
		t.Fatalf("unexpected accounts after merge: %+v", accts)
	}
}
