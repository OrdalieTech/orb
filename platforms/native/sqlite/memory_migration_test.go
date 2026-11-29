package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/plugins/memory"
)

// legacySchema is the DDL earlier releases ran to reach each user_version.
var legacySchema = []string{
	1: fmt.Sprintf(`CREATE TABLE documents (namespace TEXT NOT NULL, key TEXT NOT NULL, content BLOB NOT NULL, PRIMARY KEY(namespace,key)) WITHOUT ROWID;
CREATE TABLE sessions (namespace TEXT NOT NULL, id TEXT NOT NULL, header BLOB NOT NULL, cwd TEXT NOT NULL, created TEXT NOT NULL, modified TEXT NOT NULL, name TEXT NOT NULL DEFAULT '', revision INTEGER NOT NULL DEFAULT 0, parent_id TEXT, archived INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(namespace,id));
CREATE INDEX sessions_activity ON sessions(namespace,cwd,modified DESC,id);
CREATE INDEX sessions_created ON sessions(namespace,archived,created DESC,id DESC);
CREATE INDEX sessions_project_created ON sessions(namespace,archived,cwd,created DESC,id DESC);
CREATE VIRTUAL TABLE session_search USING fts5(name,cwd,content='sessions',content_rowid='rowid');
CREATE TRIGGER sessions_insert AFTER INSERT ON sessions BEGIN INSERT INTO session_search(rowid,name,cwd) VALUES(new.rowid,new.name,new.cwd); END;
CREATE TRIGGER sessions_delete AFTER DELETE ON sessions BEGIN INSERT INTO session_search(session_search,rowid,name,cwd) VALUES('delete',old.rowid,old.name,old.cwd); END;
CREATE TRIGGER sessions_update AFTER UPDATE OF name,cwd ON sessions WHEN new.name<>old.name OR new.cwd<>old.cwd BEGIN
 INSERT INTO session_search(session_search,rowid,name,cwd) VALUES('delete',old.rowid,old.name,old.cwd);
 INSERT INTO session_search(rowid,name,cwd) VALUES(new.rowid,new.name,new.cwd);
END;
CREATE TABLE entries (namespace TEXT NOT NULL, session_id TEXT NOT NULL, seq INTEGER NOT NULL, id TEXT NOT NULL, payload BLOB NOT NULL, PRIMARY KEY(namespace,session_id,seq), UNIQUE(namespace,session_id,id), FOREIGN KEY(namespace,session_id) REFERENCES sessions(namespace,id) ON DELETE CASCADE) WITHOUT ROWID;
PRAGMA application_id=%d;`, applicationID),
	2: `CREATE TABLE foreign_sources(profile TEXT NOT NULL,peer TEXT NOT NULL,revision INTEGER NOT NULL,floor INTEGER NOT NULL,PRIMARY KEY(profile,peer)) WITHOUT ROWID;
CREATE TABLE foreign_sessions(profile TEXT NOT NULL,peer TEXT NOT NULL,namespace TEXT NOT NULL,id TEXT NOT NULL,instance TEXT NOT NULL,name TEXT NOT NULL,cwd TEXT NOT NULL,messages BLOB NOT NULL,refreshed INTEGER NOT NULL,version INTEGER NOT NULL,PRIMARY KEY(profile,peer,namespace,id));
CREATE INDEX foreign_recent ON foreign_sessions(profile,peer,refreshed DESC,version DESC);
CREATE INDEX foreign_expiry ON foreign_sessions(profile,refreshed DESC,version DESC);`,
	3: `CREATE TABLE memory_items(namespace TEXT NOT NULL,id TEXT NOT NULL,time TEXT NOT NULL,payload BLOB NOT NULL,PRIMARY KEY(namespace,id));
CREATE INDEX memory_recent ON memory_items(namespace,time DESC);
CREATE TABLE chat_pending(seq INTEGER PRIMARY KEY,namespace TEXT NOT NULL,event_id TEXT NOT NULL,payload BLOB NOT NULL);
CREATE INDEX chat_pending_events ON chat_pending(namespace,event_id,seq);
CREATE INDEX chat_pending_order ON chat_pending(namespace,seq);`,
	4: `ALTER TABLE sessions ADD COLUMN preview TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN message_count INTEGER NOT NULL DEFAULT 0;`,
	5: `ALTER TABLE sessions ADD COLUMN local_only INTEGER NOT NULL DEFAULT 0;`,
	6: `CREATE TABLE memory_entries(namespace TEXT NOT NULL, id INTEGER NOT NULL, kind TEXT NOT NULL, text TEXT NOT NULL, peer TEXT NOT NULL DEFAULT '', session TEXT NOT NULL DEFAULT '', ts TEXT NOT NULL, PRIMARY KEY(namespace, id)) WITHOUT ROWID;
CREATE TABLE memory_nodes(namespace TEXT NOT NULL, level INTEGER NOT NULL, idx INTEGER NOT NULL, text TEXT NOT NULL, ts TEXT NOT NULL DEFAULT '', PRIMARY KEY(namespace, level, idx)) WITHOUT ROWID;
CREATE TABLE memory_profile(namespace TEXT NOT NULL, id TEXT NOT NULL, content TEXT NOT NULL, ts TEXT NOT NULL, PRIMARY KEY(namespace, id)) WITHOUT ROWID;`,
}

const legacyTimeFormat = "2006-01-02T15:04:05.000000000Z"

// buildLegacyDB writes a database as the release at version left it, then lets fill add rows.
func buildLegacyDB(t *testing.T, version int, fill func(*sql.DB)) string {
	t.Helper()
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "state", "orb.db")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	raw, err := sql.Open("sqlite", fileURI(path, "_pragma=journal_mode(WAL)"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	for v := 1; v <= version; v++ {
		if _, err := raw.Exec(legacySchema[v] + fmt.Sprintf("\nPRAGMA user_version=%d;", v)); err != nil {
			t.Fatalf("schema v%d: %v", v, err)
		}
	}
	if _, err := raw.Exec(`INSERT INTO sessions(namespace,id,header,cwd,created,modified,name) VALUES('personal','sess-1','{"type":"session","id":"sess-1"}','/work','2026-03-01T00:00:00Z','2026-03-01T00:00:00Z','old chat')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO documents VALUES('personal','settings.json','{"theme":"dark"}')`); err != nil {
		t.Fatal(err)
	}
	fill(raw)
	return path
}

func mustExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func legacyItem(t *testing.T, id string, ts time.Time, content string, tags ...string) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"id": id, "time": ts, "content": content, "tags": tags})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func snapshotMemory(t *testing.T, db *DB) map[string]string {
	t.Helper()
	rows, err := db.Query("SELECT namespace, key, payload FROM memory_records ORDER BY namespace, key")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var ns, key string
		var payload []byte
		if err := rows.Scan(&ns, &key, &payload); err != nil {
			t.Fatal(err)
		}
		out[ns+" "+key] = string(payload)
	}
	return out
}

func checkUpgradedRest(t *testing.T, db *DB) {
	t.Helper()
	ctx := context.Background()
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != 7 {
		t.Fatalf("user_version = %d, %v", version, err)
	}
	var leftover int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE name IN ('memory_items','memory_entries','memory_nodes','memory_profile','memory_recent')").Scan(&leftover); err != nil || leftover != 0 {
		t.Fatalf("legacy memory tables left: %d, %v", leftover, err)
	}
	if doc, err := db.Document("personal", "settings.json").Read(ctx); err != nil || string(doc) != `{"theme":"dark"}` {
		t.Fatalf("settings document = %q, %v", doc, err)
	}
	var name string
	if err := db.QueryRowContext(ctx, "SELECT name FROM sessions WHERE namespace='personal' AND id='sess-1'").Scan(&name); err != nil || name != "old chat" {
		t.Fatalf("session = %q, %v", name, err)
	}
}

func TestUpgradeFullV4MemoryItemsToV7(t *testing.T) {
	ctx := context.Background()
	ts := time.Date(2026, 3, 20, 9, 15, 0, 123456789, time.UTC)
	path := buildLegacyDB(t, 4, func(raw *sql.DB) {
		for _, row := range []struct {
			ns, id string
			ts     time.Time
			data   []byte
		}{
			{"personal", "u1", ts, legacyItem(t, "u1", ts, "Lives in Paris 🇫🇷", "orb:memory:user")},
			{"personal", "m1", ts.Add(time.Minute), legacyItem(t, "m1", ts.Add(time.Minute), "Fixed the sync bug — שלום", "orb:memory:memory")},
			{"personal", "m2", time.Time{}, legacyItem(t, "", time.Time{}, "no id or time in payload")},
			{"personal", "empty", ts, legacyItem(t, "empty", ts, "")},
			{"personal", "bad", ts, []byte(`{not json`)},
			{"other", "u1", ts, legacyItem(t, "u1", ts, "another namespace", "orb:memory:user")},
		} {
			mustExec(t, raw, "INSERT INTO memory_items VALUES(?,?,?,?)", row.ns, row.id, row.ts.Format(legacyTimeFormat), row.data)
		}
	})
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open v4: %v", err)
	}
	checkUpgradedRest(t, db)
	store := db.Memory("personal")
	prof, err := memory.GetProfile(ctx, store)
	if err != nil || len(prof) != 1 || prof[0].ID != "u1" || prof[0].Content != "Lives in Paris 🇫🇷" || !prof[0].TS.Equal(ts) {
		t.Fatalf("profile = %+v, %v", prof, err)
	}
	turns, err := memory.RecentTurns(ctx, store, 10)
	if err != nil || len(turns) != 2 {
		t.Fatalf("turns = %+v, %v", turns, err)
	}
	for _, tu := range turns {
		if !strings.HasSuffix(tu.ID, "-legacy") || tu.Session != "legacy" {
			t.Fatalf("migrated turn %+v", tu)
		}
	}
	// A v0.28 peer's item reaches the same record the migration wrote, so syncing adds nothing.
	changed, err := memory.Shared{Store: store}.MergeShared(ctx, []map[string]json.RawMessage{{
		"m1": legacyItem(t, "m1", ts.Add(time.Minute), "Fixed the sync bug — שלום", "orb:memory:memory"),
		"u1": legacyItem(t, "u1", ts, "Lives in Paris 🇫🇷", "orb:memory:user"),
	}}, false, nil)
	if err != nil || len(changed) != 0 {
		t.Fatalf("merging the peer's copy changed %v, %v", changed, err)
	}
	if other, err := memory.GetProfile(ctx, db.Memory("other")); err != nil || len(other) != 1 || other[0].Content != "another namespace" {
		t.Fatalf("other namespace = %+v, %v", other, err)
	}
	before := snapshotMemory(t, db)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	after := snapshotMemory(t, db)
	if fmt.Sprint(before) != fmt.Sprint(after) {
		t.Fatalf("reopen changed memory:\n%v\n%v", before, after)
	}
}

// v029Fingerprint is how v0.29 named an entry on the sync wire (ef/<fp>).
func v029Fingerprint(ts time.Time, kind, peer, session, text string) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%d\x00%s\x00%s\x00%s\x00%s", ts.UTC().UnixNano(), kind, peer, session, text)
	return hex.EncodeToString(h.Sum(nil)[:12])
}

func TestUpgradeFullV6MemoryToV7(t *testing.T) {
	ctx := context.Background()
	ts := time.Date(2026, 10, 2, 8, 0, 0, 987654321, time.UTC)
	type entry struct {
		id                        int
		kind, text, peer, session string
		ts                        time.Time
	}
	entries := []entry{
		{0, "user", "Deploy the 日本語 build", "mac", "s1", ts},
		{1, "work", "bash(command=go test ./...)", "mac", "s1", ts.Add(time.Second)},
		{2, "talk", "Done — مرحبا", "mac", "s1", ts.Add(2 * time.Second)},
		{3, "user", "same millisecond", "phone", "s2", ts.Add(2 * time.Second)},
		{4, "summary", "an unknown kind", "", "", ts.Add(3 * time.Second)},
		{5, "user", "", "mac", "s1", ts.Add(4 * time.Second)},
	}
	path := buildLegacyDB(t, 6, func(raw *sql.DB) {
		for _, e := range entries {
			mustExec(t, raw, "INSERT INTO memory_entries VALUES(?,?,?,?,?,?,?)", "personal", e.id, e.kind, e.text, e.peer, e.session, e.ts.Format(legacyTimeFormat))
		}
		mustExec(t, raw, "INSERT INTO memory_profile VALUES('personal','tz','Timezone is Europe/Paris',?)", ts.Format(legacyTimeFormat))
		mustExec(t, raw, "INSERT INTO memory_profile VALUES('personal','blank','','')")
		mustExec(t, raw, "INSERT INTO memory_nodes VALUES('personal',1,0,'old level-1 summary',?)", ts.Format(legacyTimeFormat))
		mustExec(t, raw, "INSERT INTO memory_items VALUES('personal','u9',?,?)", ts.Format(legacyTimeFormat), legacyItem(t, "u9", ts, "Left over from v0.28", "orb:memory:user"))
		mustExec(t, raw, `INSERT INTO documents VALUES('personal','memory/removed.json','{"p/old":"digest"}')`)
	})
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open v6: %v", err)
	}
	defer func() { _ = db.Close() }()
	checkUpgradedRest(t, db)
	store := db.Memory("personal")
	prof, err := memory.GetProfile(ctx, store)
	if err != nil || len(prof) != 2 || prof[0].ID != "tz" || prof[1].ID != "u9" || !prof[0].TS.Equal(ts) {
		t.Fatalf("profile = %+v, %v", prof, err)
	}
	turns, err := memory.RecentTurns(ctx, store, 20)
	if err != nil || len(turns) != 5 {
		t.Fatalf("turns = %d %+v, %v", len(turns), turns, err)
	}
	// Every device that ran v0.29 held the same entries under its own local IDs and shared them
	// as ef/<fingerprint>: the migration names each turn as converting that entry does, so the
	// devices' migrated turns, and those of a v0.29 peer still syncing, are one set.
	incoming := map[string]json.RawMessage{}
	for _, e := range entries[:5] {
		raw, _ := json.Marshal(map[string]any{"kind": e.kind, "text": e.text, "peer": e.peer, "session": e.session, "ts": e.ts})
		incoming["ef/"+v029Fingerprint(e.ts, e.kind, e.peer, e.session, e.text)] = raw
	}
	changed, err := memory.Shared{Store: store}.MergeShared(ctx, []map[string]json.RawMessage{incoming}, false, nil)
	if err != nil || len(changed) != 0 {
		t.Fatalf("a v0.29 peer's copies of the migrated entries added %v, %v", changed, err)
	}
	byText := map[string]memory.Turn{}
	for _, tu := range turns {
		byText[tu.User+tu.Work+tu.Talk] = tu
	}
	if tu := byText["bash(command=go test ./...)"]; tu.Work == "" || tu.Session != "s1" || tu.Peer != "mac" || !tu.TS.Equal(ts.Add(time.Second)) {
		t.Fatalf("work entry = %+v", tu)
	}
	if tu := byText["an unknown kind"]; tu.User == "" || !strings.HasSuffix(tu.ID, "-local") {
		t.Fatalf("unknown kind entry = %+v", tu)
	}
	// The view and compactor run on what the migration wrote.
	v, err := memory.BuildView(ctx, store, memory.DefaultViewBytes)
	if err != nil || len(v.Items) != 5 {
		t.Fatalf("view = %+v, %v", v, err)
	}
}

func TestConcurrentOpensDuringUpgrade(t *testing.T) {
	ctx := context.Background()
	ts := time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC)
	path := buildLegacyDB(t, 6, func(raw *sql.DB) {
		for i := range 300 {
			mustExec(t, raw, "INSERT INTO memory_entries VALUES('personal',?,?,?,?,?,?)", i, "user", fmt.Sprintf("entry %d", i), "mac", "s", ts.Add(time.Duration(i)*time.Second).Format(legacyTimeFormat))
		}
		mustExec(t, raw, "INSERT INTO memory_profile VALUES('personal','tz','Paris',?)", ts.Format(legacyTimeFormat))
	})
	const openers = 6
	dbs := make([]*DB, openers)
	errs := make([]error, openers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range openers {
		wg.Go(func() {
			<-start
			dbs[i], errs[i] = Open(ctx, path)
		})
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("opener %d: %v", i, err)
		}
		defer func() { _ = dbs[i].Close() }()
	}
	checkUpgradedRest(t, dbs[0])
	for _, db := range dbs {
		n, err := memory.CountPrefix(ctx, db.Memory("personal"), memory.PrefixTurn)
		if err != nil || n != 300 {
			t.Fatalf("turns = %d, %v", n, err)
		}
	}
}
