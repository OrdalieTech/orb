package files

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/OrdalieTech/orb/internal/document"
)

// Regression: when MergeShared (keepOwn=false) cannot fit the incoming file within MaxBytes,
// it must not persist an orphan .conflict-* duplicate copy of the unchanged local file.
func TestMergeSharedDoesNotLeaveOrphanConflictWhenQuotaRejectsIncoming(t *testing.T) {
	ctx := context.Background()
	ownerStore := NewDocumentStore(&document.Memory{})
	memberStore := NewDocumentStore(&document.Memory{})
	owner := New(ownerStore, Config{MaxBytes: 1024, MaxFiles: 10, MaxFileBytes: 512})
	member := New(memberStore, Config{MaxBytes: 120, MaxFiles: 4, MaxFileBytes: 120})

	// Fill member near MaxBytes (120 bytes): 80B + 30B = 110B.
	if _, err := member.WriteFile(ctx, "other.bin", bytes.Repeat([]byte("x"), 80), 0); err != nil {
		t.Fatalf("member write other: %v", err)
	}
	if _, err := member.WriteFile(ctx, "c.go", bytes.Repeat([]byte("a"), 30), 0); err != nil {
		t.Fatalf("member write c.go: %v", err)
	}
	// Owner has a larger conflicting c.go (60B): 80 + 60 = 140 > 120 (quota rejects it).
	if _, err := owner.WriteFile(ctx, "c.go", bytes.Repeat([]byte("b"), 60), 0); err != nil {
		t.Fatalf("owner write c.go: %v", err)
	}

	shareable, err := owner.Shareable(ctx)
	if err != nil {
		t.Fatalf("owner Shareable: %v", err)
	}
	if _, err := member.MergeShared(ctx, []map[string]json.RawMessage{shareable}, false, nil); err != nil {
		t.Fatalf("member MergeShared: %v", err)
	}

	entries, err := memberStore.List(ctx)
	if err != nil {
		t.Fatalf("member List: %v", err)
	}
	for _, e := range entries {
		if strings.Contains(e.Path, ".conflict-") {
			t.Fatalf("orphan conflict sibling persisted despite quota rejection: %s", e.Path)
		}
	}
}
