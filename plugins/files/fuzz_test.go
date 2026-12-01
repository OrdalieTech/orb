package files

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/OrdalieTech/orb/internal/document"
)

func FuzzCleanPath(f *testing.F) {
	for _, seed := range []string{
		"", ".", "..", "/", "/etc/passwd", "../secret", "a/../../b",
		"notes/todo.md", "skills/deploy/SKILL.md", ".git/config", ".orb-pack.json",
		"a\\b", "a\x00b", "a//b", "a/./b", "notes/file.conflict-12345678.md",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		clean, err := CleanPath(raw)
		if err != nil {
			return
		}
		// Any accepted path must be idempotent under CleanPath and never escape.
		again, err := CleanPath(clean)
		if err != nil || again != clean {
			t.Fatalf("CleanPath(%q) = %q, second pass = (%q, %v)", raw, clean, again, err)
		}
	})
}

func FuzzMergeShared(f *testing.F) {
	f.Add("notes/a.md", []byte(`{"v":1,"text":"hello","sha256":"2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"}`), false, "")
	f.Add("../bad", []byte(`{"v":1,"text":"x","sha256":"00"}`), true, "notes/a.md")
	f.Add("0\xef", []byte(`{"v":1}`), false, "")
	f.Add("0", []byte(`{"v":1,"text":"hi"}`), false, "0")
	f.Add("bin/x.png", []byte(`not-json`), false, "../bad")
	f.Fuzz(func(t *testing.T, key string, payload []byte, keepOwn bool, rem string) {
		ctx := context.Background()
		p := New(NewDocumentStore(&document.Memory{}), Config{MaxBytes: 64 << 10, MaxFileBytes: 16 << 10, MaxFiles: 16})
		batch := map[string]json.RawMessage{key: json.RawMessage(payload)}
		var removed []string
		if rem != "" {
			removed = []string{rem}
		}
		if _, err := p.MergeShared(ctx, []map[string]json.RawMessage{batch}, keepOwn, removed); err != nil {
			t.Fatalf("first MergeShared error: %v", err)
		}
		// Repeating the exact same merge must be idempotent (zero changes).
		changed, err := p.MergeShared(ctx, []map[string]json.RawMessage{batch}, keepOwn, removed)
		if err != nil {
			t.Fatalf("second MergeShared error: %v", err)
		}
		if len(changed) != 0 {
			t.Fatalf("repeat merge was not idempotent: changed=%v", changed)
		}
	})
}
