package daemon

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/platforms/native"
	"github.com/OrdalieTech/orb/plugins/files"
	"github.com/OrdalieTech/orb/plugins/files/dirstore"
)

func newTestFSService(t *testing.T) (*Service, mitosis.Principal, string) {
	t.Helper()
	root := t.TempDir()
	store, err := dirstore.Open(filepath.Join(root, "shared"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	s := &Service{
		Peers: mitosis.NewPeers(t.Context(), b),
		state: &native.State{AgentDir: root, Files: true},
		files: files.New(store, files.Config{}),
	}
	return s, mitosis.Principal{}, root
}

func TestHostFSLocalListReadWriteConflict(t *testing.T) {
	s, p, root := newTestFSService(t)
	ctx := t.Context()

	work := filepath.Join(root, "work")
	if err := os.MkdirAll(filepath.Join(work, "beta"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(work, "Alpha", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(work, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	notePath := filepath.Join(work, "note.md")
	if err := os.WriteFile(notePath, []byte("hello world"), 0o640); err != nil {
		t.Fatal(err)
	}

	// List: folders first, case-insensitive, .git skipped, git flag set on Alpha.
	raw, err := s.host(ctx, p, "host.fs.list", mitosis.JSON(map[string]any{"path": work}))
	if err != nil {
		t.Fatalf("host.fs.list: %v", err)
	}
	var listRes struct {
		Path    string    `json:"path"`
		Parent  string    `json:"parent"`
		Entries []fsEntry `json:"entries"`
	}
	if err := json.Unmarshal(raw, &listRes); err != nil {
		t.Fatal(err)
	}
	if len(listRes.Entries) != 3 {
		t.Fatalf("entries = %+v, want 3 (Alpha, beta, note.md)", listRes.Entries)
	}
	if listRes.Entries[0].Name != "Alpha" || !listRes.Entries[0].Dir || !listRes.Entries[0].Git {
		t.Fatalf("entry[0] = %+v", listRes.Entries[0])
	}
	if listRes.Entries[1].Name != "beta" || !listRes.Entries[1].Dir || listRes.Entries[1].Git {
		t.Fatalf("entry[1] = %+v", listRes.Entries[1])
	}
	if listRes.Entries[2].Name != "note.md" || listRes.Entries[2].Dir {
		t.Fatalf("entry[2] = %+v", listRes.Entries[2])
	}

	// Read text file.
	raw, err = s.host(ctx, p, "host.fs.read", mitosis.JSON(map[string]any{"path": notePath}))
	if err != nil {
		t.Fatalf("host.fs.read: %v", err)
	}
	var readRes struct {
		Path    string `json:"path"`
		Name    string `json:"name"`
		Size    int64  `json:"size"`
		ModTime int64  `json:"mod_time"`
		Binary  bool   `json:"binary"`
		MIME    string `json:"mime"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(raw, &readRes); err != nil {
		t.Fatal(err)
	}
	if readRes.Binary || readRes.Content != "hello world" || readRes.Name != "note.md" {
		t.Fatalf("readRes = %+v", readRes)
	}

	// Write with stale expected_mod_time fails with conflict.
	if _, err := s.host(ctx, p, "host.fs.write", mitosis.JSON(map[string]any{
		"path":              notePath,
		"content":           "clobber",
		"expected_mod_time": readRes.ModTime - 1000,
	})); err == nil {
		t.Fatal("expected conflict error on stale expected_mod_time")
	}

	// Write with matching expected_mod_time succeeds and preserves permissions.
	if _, err := s.host(ctx, p, "host.fs.write", mitosis.JSON(map[string]any{
		"path":              notePath,
		"content":           "updated",
		"expected_mod_time": readRes.ModTime,
	})); err != nil {
		t.Fatalf("host.fs.write: %v", err)
	}
	info, err := os.Stat(notePath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o640 {
		t.Fatalf("perm = %o, want 0640", info.Mode().Perm())
	}

	// Local delete is unauthorized.
	if _, err := s.host(ctx, p, "host.fs.delete", mitosis.JSON(map[string]any{"path": notePath})); err == nil {
		t.Fatal("expected unauthorized for local host.fs.delete")
	}
}

func TestHostFSSharedScope(t *testing.T) {
	s, p, _ := newTestFSService(t)
	ctx := t.Context()

	// Write text file in shared scope.
	raw, err := s.host(ctx, p, "host.fs.write", mitosis.JSON(map[string]any{
		"path":    "skills/demo/SKILL.md",
		"scope":   "shared",
		"content": "# Demo Skill\n",
	}))
	if err != nil {
		t.Fatalf("shared write: %v", err)
	}
	var wRes struct {
		Path    string `json:"path"`
		Size    int64  `json:"size"`
		ModTime int64  `json:"mod_time"`
	}
	if err := json.Unmarshal(raw, &wRes); err != nil {
		t.Fatal(err)
	}

	// Write binary file in shared scope.
	bin := []byte{0x00, 0x01, 0x02, 0xff}
	if _, err := s.host(ctx, p, "host.fs.write", mitosis.JSON(map[string]any{
		"path":    "bin.dat",
		"scope":   "shared",
		"binary":  true,
		"content": base64.StdEncoding.EncodeToString(bin),
	})); err != nil {
		t.Fatalf("shared binary write: %v", err)
	}

	// List root of shared scope.
	raw, err = s.host(ctx, p, "host.fs.list", mitosis.JSON(map[string]any{"scope": "shared"}))
	if err != nil {
		t.Fatalf("shared list root: %v", err)
	}
	var lRes struct {
		Path    string    `json:"path"`
		Entries []fsEntry `json:"entries"`
	}
	if err := json.Unmarshal(raw, &lRes); err != nil {
		t.Fatal(err)
	}
	if len(lRes.Entries) != 2 || lRes.Entries[0].Name != "skills" || !lRes.Entries[0].Dir || lRes.Entries[1].Name != "bin.dat" {
		t.Fatalf("shared root entries = %+v", lRes.Entries)
	}

	// Read shared file.
	raw, err = s.host(ctx, p, "host.fs.read", mitosis.JSON(map[string]any{
		"path":  "skills/demo/SKILL.md",
		"scope": "shared",
	}))
	if err != nil {
		t.Fatalf("shared read: %v", err)
	}
	var rRes struct {
		Content string `json:"content"`
		Binary  bool   `json:"binary"`
	}
	if err := json.Unmarshal(raw, &rRes); err != nil {
		t.Fatal(err)
	}
	if rRes.Binary || rRes.Content != "# Demo Skill\n" {
		t.Fatalf("shared read = %+v", rRes)
	}

	// Conflict check in shared scope.
	if _, err := s.host(ctx, p, "host.fs.write", mitosis.JSON(map[string]any{
		"path":              "skills/demo/SKILL.md",
		"scope":             "shared",
		"content":           "stale",
		"expected_mod_time": wRes.ModTime - 1,
	})); err == nil {
		t.Fatal("expected conflict in shared scope")
	}

	// Delete in shared scope succeeds and records tombstone.
	if _, err := s.host(ctx, p, "host.fs.delete", mitosis.JSON(map[string]any{
		"path":  "skills/demo/SKILL.md",
		"scope": "shared",
	})); err != nil {
		t.Fatalf("shared delete: %v", err)
	}
	if _, err := s.host(ctx, p, "host.fs.read", mitosis.JSON(map[string]any{
		"path":  "skills/demo/SKILL.md",
		"scope": "shared",
	})); err == nil {
		t.Fatal("expected not_found after shared delete")
	}
}
