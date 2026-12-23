package sqlite

import (
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"encoding/json"
	"github.com/OrdalieTech/orb/engine/harness"
)

// Context reads from the end only what Open(id).Context() would show, whatever the journal holds.
func TestContextReadsWhatOpenShows(t *testing.T) {
	db, err := Open(t.Context(), filepath.Join(t.TempDir(), "state", "orb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	repo := db.Sessions("personal")
	s, err := repo.Create(t.Context(), harness.SessionCreateOptions{ID: "s", CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ref := func(id string) *string { return &id }
	say := func(id string, parent *string) harness.SessionTreeEntry {
		return harness.SessionTreeEntry{Type: "message", ID: id, ParentID: parent, Message: json.RawMessage(`{"role":"user","content":"` + id + `","timestamp":1}`)}
	}
	for _, step := range []struct {
		name  string
		entry harness.SessionTreeEntry
		shown int
	}{
		{"first message", say("a", nil), 1},
		{"second", say("b", ref("a")), 2},
		{"third", say("c", ref("b")), 3},
		{"a compaction keeping from b", harness.SessionTreeEntry{Type: "compaction", ID: "k1", ParentID: ref("c"), Summary: "sum", FirstKeptEntryID: "b"}, 3},
		{"after it", say("d", ref("k1")), 4},
		{"another branch, from the start", say("e", ref("a")), 2},
		{"back to the compacted branch", harness.SessionTreeEntry{Type: "leaf", ID: "l1", ParentID: ref("e"), TargetID: ref("d"), HasTargetID: true}, 4},
		{"a compaction carrying its tail", harness.SessionTreeEntry{Type: "compaction", ID: "k2", ParentID: ref("d"), Summary: "sum", FirstKeptEntryID: "d", RetainedTail: []json.RawMessage{json.RawMessage(`{"role":"user","content":"d","timestamp":1}`)}}, 2},
		{"after that", say("f", ref("k2")), 3},
		{"no branch at all", harness.SessionTreeEntry{Type: "leaf", ID: "l2", ParentID: ref("f"), HasTargetID: true}, 0},
	} {
		step.entry.Timestamp = "2026-12-21T00:00:00.000Z"
		if err := s.Storage().AppendEntry(step.entry); err != nil {
			t.Fatal(step.name, err)
		}
		opened, err := repo.Open(t.Context(), harness.SessionMetadata{ID: "s"})
		if err != nil {
			t.Fatal(step.name, err)
		}
		want, err := opened.Context()
		if err != nil {
			t.Fatal(step.name, err)
		}
		got, err := repo.Context(t.Context(), "s")
		if err != nil || len(got.Messages) != step.shown || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %v\n got %+v\nwant %+v", step.name, err, got, want)
		}
	}
	if _, err := repo.Context(t.Context(), "missing"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("missing: %v", err)
	}
}
