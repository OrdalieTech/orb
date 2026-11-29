package sqlite

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/internal/jsonwire"
	"github.com/OrdalieTech/orb/plugins/memory"
)

type sqlQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type sqlConnection interface {
	sqlQueryer
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func queryRows[T any](ctx context.Context, q sqlQueryer, query string, scan func(*sql.Rows) (T, error), args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []T{}
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

type Memory struct {
	db         *DB
	connection sqlConnection
	namespace  string
}

func (db *DB) Memory(namespace string) *Memory { return &Memory{db, autocommit{db}, namespace} }

var (
	_ memory.Store              = (*Memory)(nil)
	_ memory.TransactionalStore = (*Memory)(nil)
	_ memory.RemovalStore       = (*Memory)(nil)
)

const (
	memoryRemovedKey = "memory/removed.json"
	memoryTimeFormat = "2006-01-02T15:04:05.000000000Z"
)

func (store *Memory) inTx() bool {
	_, auto := store.connection.(autocommit)
	return !auto
}

func (store *Memory) withTx(ctx context.Context, fn func(*Memory) error) error {
	if store.inTx() {
		return fn(store)
	}
	return store.Transact(ctx, func(tx memory.Store) error { return fn(tx.(*Memory)) })
}

func parseTS(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, s)
}

func (store *Memory) loadRemoved(ctx context.Context) (map[string]string, error) {
	var raw []byte
	err := store.connection.QueryRowContext(ctx, "SELECT content FROM documents WHERE namespace=? AND key=?", store.namespace, memoryRemovedKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) || len(raw) == 0 {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out map[string]string
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]string{}
	}
	return out, nil
}

func (store *Memory) saveRemoved(ctx context.Context, removed map[string]string) error {
	if len(removed) == 0 {
		_, err := store.connection.ExecContext(ctx, "DELETE FROM documents WHERE namespace=? AND key=?", store.namespace, memoryRemovedKey)
		return err
	}
	data, err := json.Marshal(removed)
	if err != nil {
		return err
	}
	_, err = store.connection.ExecContext(ctx, "INSERT OR REPLACE INTO documents VALUES(?,?,?)", store.namespace, memoryRemovedKey, data)
	return err
}

func (store *Memory) AppendEntry(ctx context.Context, e memory.Entry) (memory.Entry, error) {
	err := store.withTx(ctx, func(tx *Memory) error {
		if err := tx.connection.QueryRowContext(ctx, "SELECT coalesce(max(id)+1, 0) FROM memory_entries WHERE namespace=?", tx.namespace).Scan(&e.ID); err != nil {
			return err
		}
		if e.TS.IsZero() {
			e.TS = time.Now().UTC()
		}
		_, err := tx.connection.ExecContext(ctx,
			"INSERT INTO memory_entries(namespace, id, kind, text, peer, session, ts) VALUES(?,?,?,?,?,?,?)",
			tx.namespace, e.ID, string(e.Kind), e.Text, e.Peer, e.Session, e.TS.UTC().Format(memoryTimeFormat))
		return err
	})
	if err != nil {
		return memory.Entry{}, err
	}
	return e, nil
}

func (store *Memory) PutEntry(ctx context.Context, e memory.Entry) error {
	if e.ID < 0 {
		return memory.ErrInvalidRef
	}
	if e.TS.IsZero() {
		e.TS = time.Now().UTC()
	}
	existing, err := store.GetEntry(ctx, e.ID)
	if err == nil {
		if existing.Kind == e.Kind && existing.Text == e.Text && existing.Peer == e.Peer && existing.Session == e.Session && existing.TS.UTC().Equal(e.TS.UTC()) {
			return nil
		}
	} else if !errors.Is(err, memory.ErrNotFound) {
		return err
	}
	return store.withTx(ctx, func(tx *Memory) error {
		_, err := tx.connection.ExecContext(ctx,
			"INSERT OR REPLACE INTO memory_entries(namespace, id, kind, text, peer, session, ts) VALUES(?,?,?,?,?,?,?)",
			tx.namespace, e.ID, string(e.Kind), e.Text, e.Peer, e.Session, e.TS.UTC().Format(memoryTimeFormat))
		return err
	})
}

func scanEntry(scan func(...any) error) (memory.Entry, error) {
	var e memory.Entry
	var kind, ts string
	if err := scan(&e.ID, &kind, &e.Text, &e.Peer, &e.Session, &ts); err != nil {
		return memory.Entry{}, err
	}
	e.Kind = memory.EntryKind(kind)
	var err error
	if e.TS, err = parseTS(ts); err != nil {
		return memory.Entry{}, err
	}
	return e, nil
}

func (store *Memory) GetEntry(ctx context.Context, id int) (memory.Entry, error) {
	row := store.connection.QueryRowContext(ctx,
		"SELECT id, kind, text, peer, session, ts FROM memory_entries WHERE namespace=? AND id=?",
		store.namespace, id)
	e, err := scanEntry(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return memory.Entry{}, memory.ErrNotFound
	}
	return e, err
}

func (store *Memory) ListEntries(ctx context.Context, fromID, limit int) ([]memory.Entry, error) {
	query := "SELECT id, kind, text, peer, session, ts FROM memory_entries WHERE namespace=? AND id>=? ORDER BY id ASC"
	args := []any{store.namespace, max(fromID, 0)}
	if limit > 0 {
		query += " LIMIT ?"
		args = append(args, limit)
	}
	return queryRows(ctx, store.connection, query, func(r *sql.Rows) (memory.Entry, error) { return scanEntry(r.Scan) }, args...)
}

func (store *Memory) EntryCount(ctx context.Context) (int, error) {
	var count int
	err := store.connection.QueryRowContext(ctx, "SELECT coalesce(max(id)+1, 0) FROM memory_entries WHERE namespace=?", store.namespace).Scan(&count)
	return count, err
}

func (store *Memory) PutNode(ctx context.Context, n memory.Node) error {
	existing, ok, err := store.GetNode(ctx, n.Key())
	if err != nil || (ok && existing.Level == n.Level && existing.Index == n.Index && existing.Text == n.Text) {
		return err
	}
	if n.TS.IsZero() {
		n.TS = time.Now().UTC()
	}
	return store.withTx(ctx, func(tx *Memory) error {
		_, err := tx.connection.ExecContext(ctx,
			"INSERT OR REPLACE INTO memory_nodes(namespace, level, idx, text, ts) VALUES(?,?,?,?,?)",
			tx.namespace, n.Level, n.Index, n.Text, n.TS.UTC().Format(memoryTimeFormat))
		return err
	})
}

func scanNode(scan func(...any) error) (memory.Node, error) {
	var n memory.Node
	var ts string
	if err := scan(&n.Level, &n.Index, &n.Text, &ts); err != nil {
		return memory.Node{}, err
	}
	var err error
	if n.TS, err = parseTS(ts); err != nil {
		return memory.Node{}, err
	}
	return n, nil
}

func (store *Memory) GetNode(ctx context.Context, key memory.NodeKey) (memory.Node, bool, error) {
	row := store.connection.QueryRowContext(ctx,
		"SELECT level, idx, text, ts FROM memory_nodes WHERE namespace=? AND level=? AND idx=?",
		store.namespace, key.Level, key.Index)
	n, err := scanNode(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return memory.Node{}, false, nil
	}
	return n, err == nil, err
}

func (store *Memory) ListNodes(ctx context.Context) ([]memory.Node, error) {
	return queryRows(ctx, store.connection,
		"SELECT level, idx, text, ts FROM memory_nodes WHERE namespace=? ORDER BY level ASC, idx ASC",
		func(r *sql.Rows) (memory.Node, error) { return scanNode(r.Scan) }, store.namespace)
}

func (store *Memory) GetProfile(ctx context.Context) ([]memory.ProfileEntry, error) {
	return queryRows(ctx, store.connection,
		"SELECT id, content, ts FROM memory_profile WHERE namespace=? ORDER BY ts ASC, id ASC",
		func(r *sql.Rows) (memory.ProfileEntry, error) {
			var p memory.ProfileEntry
			var ts string
			if err := r.Scan(&p.ID, &p.Content, &ts); err != nil {
				return p, err
			}
			var err error
			p.TS, err = parseTS(ts)
			return p, err
		}, store.namespace)
}

func profileEqual(a, b []memory.ProfileEntry) bool {
	if len(a) != len(b) {
		return false
	}
	byID := make(map[string]memory.ProfileEntry, len(a))
	for _, p := range a {
		byID[p.ID] = p
	}
	return len(byID) == len(a) && !slices.ContainsFunc(b, func(p memory.ProfileEntry) bool {
		old, ok := byID[p.ID]
		return !ok || old.Content != p.Content || !old.TS.UTC().Equal(p.TS.UTC())
	})
}

func (store *Memory) SaveProfile(ctx context.Context, entries []memory.ProfileEntry) error {
	current, err := store.GetProfile(ctx)
	if err != nil || profileEqual(current, entries) {
		return err
	}
	return store.withTx(ctx, func(tx *Memory) error {
		removed, err := tx.loadRemoved(ctx)
		if err != nil {
			return err
		}
		nextSet := make(map[string]struct{}, len(entries))
		removedDirty := false
		for _, e := range entries {
			nextSet[e.ID] = struct{}{}
			if _, had := removed["p/"+e.ID]; had {
				delete(removed, "p/"+e.ID)
				removedDirty = true
			}
		}
		for _, old := range current {
			if _, kept := nextSet[old.ID]; !kept && old.ID != "" {
				raw, err := json.Marshal(old)
				if err != nil {
					return err
				}
				removed["p/"+old.ID] = jsonwire.Digest(raw)
				removedDirty = true
			}
		}
		if _, err := tx.connection.ExecContext(ctx, "DELETE FROM memory_profile WHERE namespace=?", tx.namespace); err != nil {
			return err
		}
		for _, e := range entries {
			if e.TS.IsZero() {
				e.TS = time.Now().UTC()
			}
			if _, err := tx.connection.ExecContext(ctx,
				"INSERT OR REPLACE INTO memory_profile(namespace, id, content, ts) VALUES(?,?,?,?)",
				tx.namespace, e.ID, e.Content, e.TS.UTC().Format(memoryTimeFormat)); err != nil {
				return err
			}
		}
		if removedDirty {
			return tx.saveRemoved(ctx, removed)
		}
		return nil
	})
}

func (store *Memory) Removed(ctx context.Context) (map[string]string, error) {
	removed, err := store.loadRemoved(ctx)
	if err != nil || len(removed) == 0 {
		return nil, err
	}
	live, err := store.GetProfile(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range live {
		delete(removed, "p/"+p.ID)
	}
	if len(removed) == 0 {
		return nil, nil
	}
	return removed, nil
}

func (store *Memory) Purge(ctx context.Context, key string) error {
	return store.withTx(ctx, func(tx *Memory) error {
		if id, ok := strings.CutPrefix(key, "p/"); ok {
			if _, err := tx.connection.ExecContext(ctx, "DELETE FROM memory_profile WHERE namespace=? AND id=?", tx.namespace, id); err != nil {
				return err
			}
		}
		removed, err := tx.loadRemoved(ctx)
		if err != nil {
			return err
		}
		if _, had := removed[key]; had {
			delete(removed, key)
			return tx.saveRemoved(ctx, removed)
		}
		return nil
	})
}

func (store *Memory) Transact(ctx context.Context, fn func(memory.Store) error) error {
	if fn == nil {
		return errors.New("memory transaction callback required")
	}
	if store.inTx() {
		return fn(store)
	}
	tx, err := store.db.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = fn(&Memory{store.db, tx, store.namespace}); err != nil {
		return err
	}
	return tx.Commit()
}

func (store *Memory) importJournal(ctx context.Context, data []byte) error {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var entries []memory.Entry
	for scanner.Scan() {
		if line := bytes.TrimSpace(scanner.Bytes()); len(line) > 0 {
			var e memory.Entry
			if err := json.Unmarshal(line, &e); err != nil {
				return err
			}
			entries = append(entries, e)
		}
	}
	if err := scanner.Err(); err != nil || len(entries) == 0 {
		return err
	}
	return store.Transact(ctx, func(tx memory.Store) error {
		for _, e := range entries {
			if err := tx.PutEntry(ctx, e); err != nil {
				return err
			}
		}
		return nil
	})
}
