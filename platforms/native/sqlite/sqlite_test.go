package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/internal/jsonwire"
	"github.com/OrdalieTech/orb/plugins/memory"
)

func TestDocumentsCommitRollbackAndConcurrentWriters(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state", "orb.db")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if done, err := MigrationStatus(ctx, path, "native"); done || err != nil {
		t.Fatalf("empty initial database was not recoverable: %v %v", done, err)
	}
	a, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	b, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	writer, err := a.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	bounded, cancel := context.WithTimeout(ctx, time.Second)
	reader, openErr := Open(bounded, path)
	cancel()
	_ = writer.Rollback()
	if openErr != nil {
		t.Fatal("database open waited for writer", openErr)
	}
	_ = reader.Close()

	var wg sync.WaitGroup
	for _, db := range []*DB{a, b} {
		wg.Go(func() {
			for range 30 {
				err := db.Document("profile-a", "counter").Update(ctx, func(old []byte) ([]byte, error) {
					n, _ := strconv.Atoi(string(old))
					return []byte(strconv.Itoa(n + 1)), nil
				})
				if err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
	doc := a.Document("profile-a", "counter")
	failed := errors.New("interrupted")
	if err := doc.Update(ctx, func([]byte) ([]byte, error) { return []byte("wrong"), failed }); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	got, err := doc.Read(ctx)
	if err != nil || string(got) != "60" {
		t.Fatalf("counter = %q, %v", got, err)
	}
	got, err = b.Document("profile-b", "counter").Read(ctx)
	if err != nil || got != nil {
		t.Fatalf("namespace leaked: %q, %v", got, err)
	}
	for _, db := range []*DB{a, b} {
		for pragma, want := range map[string]string{
			"journal_mode":       "wal",
			"synchronous":        "2",
			"foreign_keys":       "1",
			"busy_timeout":       "30000",
			"journal_size_limit": "67108864",
		} {
			var got string
			if err := db.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got); err != nil || got != want {
				t.Fatalf("%s = %q, %v", pragma, got, err)
			}
		}
	}
	backup := filepath.Join(t.TempDir(), "backup.db")
	if err := os.Chmod(filepath.Dir(backup), 0700); err != nil {
		t.Fatal(err)
	}
	if err := a.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	restored, err := Open(ctx, backup)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = restored.Close() }()
	got, err = restored.Document("profile-a", "counter").Read(ctx)
	if err != nil || string(got) != "60" {
		t.Fatalf("backup = %q, %v", got, err)
	}
	if err := a.Backup(ctx, backup); err == nil {
		t.Fatal("backup overwrote existing file")
	}
	a.SetMaxOpenConns(1)
	var pages int
	if err := a.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ExecContext(ctx, "PRAGMA max_page_count="+strconv.Itoa(pages)); err != nil {
		t.Fatal(err)
	}
	if err := doc.Update(ctx, func([]byte) ([]byte, error) { return []byte(strings.Repeat("x", 2<<20)), nil }); err == nil {
		t.Fatal("full database accepted write")
	}
	if got, err := doc.Read(ctx); err != nil || string(got) != "60" {
		t.Fatal("full database lost committed state", err)
	}

}

func TestNativeSettingsAndCredentialsUseDocuments(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "state", "orb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	agentDir := filepath.Join(t.TempDir(), "unused")
	doc := db.Document("config", "settings")
	a, err := config.NewSettingsManager(t.TempDir(), config.WithAgentDir(agentDir), config.WithGlobalDocument(doc))
	if err != nil {
		t.Fatal(err)
	}
	a.SetDefaultModelAndProvider("test", "test-model")
	b, err := config.NewSettingsManager(t.TempDir(), config.WithAgentDir(agentDir), config.WithGlobalDocument(doc))
	if err != nil {
		t.Fatal(err)
	}
	if b.GetDefaultModel() != "test-model" {
		t.Fatal("settings not persisted")
	}
	credentials, err := config.NewAuthStorageWithDocument(db.Document("config", "auth"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = credentials.Modify(ctx, "test", func(*auth.Credential) (*auth.Credential, error) { return auth.APIKeyCredential("test-secret"), nil }); err != nil {
		t.Fatal(err)
	}
	other, err := config.NewAuthStorageWithDocument(db.Document("config", "auth"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := other.Read(ctx, "test")
	if err != nil || got == nil || got.Key == nil || *got.Key != "test-secret" {
		t.Fatal("credential not persisted")
	}
	if err := credentials.Delete(ctx, "test"); err != nil {
		t.Fatal(err)
	}
	if got, err = other.Read(ctx, "test"); err != nil || got != nil {
		t.Fatal("credential cache retained deleted value")
	}
	if _, err := os.Stat(agentDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("document-backed config created legacy files")
	}
	trust, err := config.NewProjectTrustStoreWithDocument(db.Document("config", "trust"))
	if err != nil {
		t.Fatal(err)
	}
	trusted := true
	if err := trust.Set("/project", &trusted); err != nil {
		t.Fatal(err)
	}
	if got, err := trust.Get("/project/child"); err != nil || got == nil || !*got {
		t.Fatal("trust not persisted")
	}
	if err := trust.Set("/project", nil); err != nil {
		t.Fatal(err)
	}
	if got, err := trust.Get("/project/child"); err != nil || got != nil {
		t.Fatal("trust deletion not persisted")
	}
}

func TestOpenRefusesUnsafeOrUnknownDatabase(t *testing.T) {
	ctx := context.Background()
	if _, err := Open(ctx, "relative.db"); err == nil {
		t.Fatal("accepted relative path")
	}
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []os.FileMode{0600, 0644} {
		path := filepath.Join(root, strconv.Itoa(int(mode))+".db")
		if err := os.WriteFile(path, []byte("not a database"), mode); err != nil {
			t.Fatal(err)
		}
		if db, err := Open(ctx, path); err == nil {
			_ = db.Close()
			t.Fatal("accepted corrupt/unsafe database")
		}
		if data, _ := os.ReadFile(path); string(data) != "not a database" {
			t.Fatal("damaged source modified")
		}
	}
	path := filepath.Join(root, "future.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DROP TABLE foreign_sessions; DROP TABLE foreign_sources; DROP TABLE chat_pending; DROP TABLE memory_records; ALTER TABLE sessions DROP COLUMN preview; ALTER TABLE sessions DROP COLUMN message_count; ALTER TABLE sessions DROP COLUMN local_only; PRAGMA user_version=1"); err != nil {
		t.Fatal(err)
	}
	if err := db.Document("upgrade", "retained").Update(ctx, func([]byte) ([]byte, error) { return []byte("retained"), nil }); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	db, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Foreign("upgrade").List(ctx, "peer"); err != nil {
		t.Fatal("cache schema upgrade failed", err)
	}
	if data, err := db.Document("upgrade", "retained").Read(ctx); err != nil || string(data) != "retained" {
		t.Fatal("migration lost data", err)
	}
	if _, err := db.Exec("PRAGMA user_version=999"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if db, err := Open(ctx, path); err == nil {
		_ = db.Close()
		t.Fatal("accepted future schema")
	}
}

func TestMigrationRestartConflictAndCutover(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	path := filepath.Join(root, "state", "orb.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	source := filepath.Join(root, "settings.json")
	broken := filepath.Join(root, "auth.json")
	if err := os.WriteFile(source, []byte(`{"future":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, []byte(`{`), 0600); err != nil {
		t.Fatal(err)
	}
	sources := []MigrationSource{{Path: source, Namespace: "config", Key: "settings", Kind: "json"}, {Path: broken, Namespace: "config", Key: "auth", Kind: "json"}}
	if err := db.Migrate(ctx, "native", sources); err == nil {
		t.Fatal("damaged source published cutover")
	}
	done, err := db.Migrated(ctx, "native")
	if err != nil || done {
		t.Fatalf("premature cutover: %v %v", done, err)
	}
	// A failed source can be repaired; a successfully imported one cannot change.
	if err := os.WriteFile(broken, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, "native", sources); err != nil {
		t.Fatal(err)
	}
	done, err = db.Migrated(ctx, "native")
	if err != nil || !done {
		t.Fatalf("no cutover: %v %v", done, err)
	}
	if err := db.Document("config", "settings").Update(ctx, func([]byte) ([]byte, error) { return []byte(`{"new":true}`), nil }); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, "native", sources); err != nil {
		t.Fatal(err)
	}
	data, err := db.Document("config", "settings").Read(ctx)
	if err != nil || string(data) != `{"new":true}` {
		t.Fatal("restart reimported stale source", err)
	}
	original, err := os.ReadFile(source)
	if err != nil || string(original) != `{"future":true}` {
		t.Fatal("source was changed", err)
	}
	sources[0].Key = "settings"
	if err := db.Migrate(ctx, "other", sources); err == nil {
		t.Fatal("conflicting document overwritten")
	}
}

func TestMigrationProcessCrashBeforeCutover(t *testing.T) {
	ctx := context.Background()
	if root := os.Getenv("ORB_MIGRATION_CRASH_ROOT"); root != "" {
		db, err := Open(ctx, filepath.Join(root, "orb.db"))
		if err != nil {
			t.Fatal(err)
		}
		err = db.Migrate(ctx, "crash", []MigrationSource{{Path: filepath.Join(root, "settings.json"), Namespace: "config", Key: "settings", Kind: "json"}}, func() error { os.Exit(23); return nil })
		t.Fatal("did not interrupt", err)
	}
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "settings.json")
	original := []byte(`{"setting":true}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(os.Args[0], "-test.run=^TestMigrationProcessCrashBeforeCutover$")
	command.Env = append(os.Environ(), "ORB_MIGRATION_CRASH_ROOT="+root)
	output, err := command.CombinedOutput()
	var failure *exec.ExitError
	if !errors.As(err, &failure) || failure.ExitCode() != 23 {
		t.Fatalf("child: %v %s", err, output)
	}
	db, err := Open(ctx, filepath.Join(root, "orb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if done, err := db.Migrated(ctx, "crash"); err != nil || done {
		t.Fatalf("premature cutover: %v %v", done, err)
	}
	sources := []MigrationSource{{Path: path, Namespace: "config", Key: "settings", Kind: "json"}}
	if err := os.WriteFile(path, []byte(`{"setting":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, "crash", sources); err == nil {
		t.Fatal("accepted changed source after crash")
	}
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, "crash", sources); err != nil {
		t.Fatal(err)
	}
	if done, err := db.Migrated(ctx, "crash"); err != nil || !done {
		t.Fatalf("restart did not finish: %v %v", done, err)
	}
}

func TestMemoryRemovalTombstones(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, filepath.Join(root, "orb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	store := db.Memory("agent")
	shared := memory.Shared{Store: store}
	ts := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	entry := memory.ProfileEntry{ID: "m1", Content: "secret forgotten fact", TS: ts}
	if err := memory.SaveProfile(ctx, store, []memory.ProfileEntry{entry}); err != nil {
		t.Fatal(err)
	}
	profile, err := memory.GetProfile(ctx, store)
	if err != nil || len(profile) != 1 {
		t.Fatalf("GetProfile = %+v, %v", profile, err)
	}
	snap, err := shared.Shareable(ctx)
	if err != nil || len(snap["p/m1"]) == 0 {
		t.Fatalf("Shareable = %+v, %v", snap, err)
	}
	wantDigest := jsonwire.Digest(snap["p/m1"])
	// Removing from profile records digest tombstone under "m/del/p/<id>" matching Shareable().
	if err := memory.SaveProfile(ctx, store, nil); err != nil {
		t.Fatal(err)
	}
	rem, err := shared.Removed(ctx)
	if err != nil || rem["p/m1"] != wantDigest {
		t.Fatalf("Removed after SaveProfile(nil) = %+v, %v; want %s", rem, err, wantDigest)
	}
	// Forgotten text must not remain in memory_records.
	var tombPayload []byte
	if err := db.QueryRowContext(ctx, "SELECT payload FROM memory_records WHERE namespace='agent' AND key=?", memory.PrefixDelete+"p/m1").Scan(&tombPayload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(tombPayload), "secret forgotten fact") {
		t.Fatalf("memory_records retained forgotten text: %s", tombPayload)
	}
	// Local re-add clears tombstone.
	if err := memory.SaveProfile(ctx, store, []memory.ProfileEntry{{ID: "m1", Content: "again", TS: ts}}); err != nil {
		t.Fatal(err)
	}
	if rem, err := shared.Removed(ctx); err != nil || len(rem) != 0 {
		t.Fatalf("Removed after re-add = %+v, %v", rem, err)
	}
	// Remove again, then delete tombstone directly.
	if err := memory.SaveProfile(ctx, store, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, memory.PrefixDelete+"p/m1"); err != nil {
		t.Fatal(err)
	}
	if rem, err := shared.Removed(ctx); err != nil || len(rem) != 0 {
		t.Fatalf("Removed after Delete tombstone = %+v, %v", rem, err)
	}
}

func TestUpgradeV4MemoryItemsToV7(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(root, "orb.db")
	f, err := os.OpenFile(dbPath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	raw, err := sql.Open("sqlite", fileURI(dbPath, ""))
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 3, 20, 9, 15, 0, 0, time.UTC)
	userPayload, err := json.Marshal(map[string]any{
		"id":      "user-1",
		"time":    ts,
		"content": "Lives in Paris",
		"tags":    []string{"orb:memory:user"},
	})
	if err != nil {
		t.Fatal(err)
	}
	memPayload, err := json.Marshal(map[string]any{
		"id":      "mem-1",
		"time":    ts.Add(2 * time.Minute),
		"content": "Fixed Mitosis sync bug",
		"tags":    []string{"orb:memory:memory"},
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := raw.ExecContext(ctx, fmt.Sprintf(`
CREATE TABLE sessions (
 namespace TEXT NOT NULL, id TEXT NOT NULL, header BLOB NOT NULL,
 cwd TEXT NOT NULL, created TEXT NOT NULL, modified TEXT NOT NULL,
 name TEXT NOT NULL DEFAULT '', revision INTEGER NOT NULL DEFAULT 0,
 parent_id TEXT, archived INTEGER NOT NULL DEFAULT 0,
 preview TEXT NOT NULL DEFAULT '', message_count INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(namespace,id)
);
CREATE TABLE memory_items(namespace TEXT NOT NULL,id TEXT NOT NULL,time TEXT NOT NULL,payload BLOB NOT NULL,PRIMARY KEY(namespace,id));
CREATE INDEX memory_recent ON memory_items(namespace,time DESC);
PRAGMA application_id=%d;
PRAGMA user_version=4;`, applicationID)); err != nil {
		_ = raw.Close()
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO memory_items(namespace, id, time, payload) VALUES(?, ?, ?, ?)`,
		"agent", "user-1", ts.Format(time.RFC3339Nano), userPayload); err != nil {
		_ = raw.Close()
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO memory_items(namespace, id, time, payload) VALUES(?, ?, ?, ?)`,
		"agent", "mem-1", ts.Add(2*time.Minute).Format(time.RFC3339Nano), memPayload); err != nil {
		_ = raw.Close()
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open(v4 -> v7): %v", err)
	}
	defer func() { _ = db.Close() }()

	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 7 {
		t.Fatalf("user_version = %d, want 7", version)
	}

	store := db.Memory("agent")
	prof, err := memory.GetProfile(ctx, store)
	if err != nil {
		t.Fatalf("GetProfile: %v", err)
	}
	if len(prof) != 1 || prof[0].ID != "user-1" || prof[0].Content != "Lives in Paris" || !prof[0].TS.Equal(ts) {
		t.Fatalf("unexpected migrated profile: %+v", prof)
	}

	turns, err := store.Scan(ctx, memory.ScanOptions{Prefix: memory.PrefixTurn, Limit: 10})
	if err != nil {
		t.Fatalf("Scan turns: %v", err)
	}
	if len(turns) != 1 {
		t.Fatalf("expected 1 migrated turn, got %d", len(turns))
	}
	if !strings.HasSuffix(turns[0].Key, "-legacy") {
		t.Fatalf("expected -legacy turn key, got %q", turns[0].Key)
	}
	var turn memory.Turn
	if err := json.Unmarshal(turns[0].Value, &turn); err != nil {
		t.Fatalf("unmarshal Turn: %v", err)
	}
	if turn.ID != turns[0].Key || turn.Session != "legacy" || turn.Peer != "legacy" || turn.User != "Fixed Mitosis sync bug" {
		t.Fatalf("unexpected migrated turn: %+v", turn)
	}
}
