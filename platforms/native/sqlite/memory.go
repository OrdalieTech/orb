package sqlite

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/OrdalieTech/orb/plugins/memory"
)

type Memory struct {
	db        *DB
	namespace string
}

func (db *DB) Memory(namespace string) *Memory { return &Memory{db, namespace} }

var (
	_ memory.Store       = (*Memory)(nil)
	_ memory.BatchStore  = (*Memory)(nil)
	_ memory.UpdateStore = (*Memory)(nil)
)

// Update reads and rewrites key in one write transaction, so it is atomic across processes.
func (m *Memory) Update(ctx context.Context, key string, change func([]byte) ([]byte, error)) error {
	tx, err := m.db.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var cur []byte
	err = tx.QueryRowContext(ctx, "SELECT payload FROM memory_records WHERE namespace=? AND key=?", m.namespace, key).Scan(&cur)
	missing := errors.Is(err, sql.ErrNoRows)
	if err != nil && !missing {
		return err
	}
	if missing {
		cur = nil
	} else if cur == nil {
		cur = []byte{}
	}
	next, err := change(bytes.Clone(cur))
	if err != nil {
		return err
	}
	switch {
	case next == nil && missing, next != nil && !missing && bytes.Equal(cur, next):
		return nil
	case next == nil:
		_, err = tx.ExecContext(ctx, "DELETE FROM memory_records WHERE namespace=? AND key=?", m.namespace, key)
	default:
		_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO memory_records(namespace, key, payload) VALUES(?,?,?)", m.namespace, key, next)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (m *Memory) Get(ctx context.Context, key string) ([]byte, error) {
	var payload []byte
	err := m.db.QueryRowContext(ctx, "SELECT payload FROM memory_records WHERE namespace=? AND key=?", m.namespace, key).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return payload, err
}

func (m *Memory) GetMany(ctx context.Context, keys []string) (map[string][]byte, error) {
	raw, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	rows, err := m.db.QueryContext(ctx, `SELECT key,payload FROM memory_records WHERE namespace=? AND key IN (SELECT value FROM json_each(?))`, m.namespace, string(raw))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string][]byte, len(keys))
	for rows.Next() {
		var key string
		var value []byte
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, rows.Err()
}

func (m *Memory) Put(ctx context.Context, key string, value []byte) error {
	if value == nil {
		value = []byte{}
	}
	if cur, err := m.Get(ctx, key); err != nil || (cur != nil && bytes.Equal(cur, value)) {
		return err
	}
	tx, err := m.db.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO memory_records(namespace, key, payload) VALUES(?,?,?)", m.namespace, key, value); err != nil {
		return err
	}
	return tx.Commit()
}

func (m *Memory) Delete(ctx context.Context, key string) error {
	var exists int
	err := m.db.QueryRowContext(ctx, "SELECT 1 FROM memory_records WHERE namespace=? AND key=?", m.namespace, key).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	tx, err := m.db.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, "DELETE FROM memory_records WHERE namespace=? AND key=?", m.namespace, key); err != nil {
		return err
	}
	return tx.Commit()
}

func prefixUpperBound(prefix string) (string, bool) {
	b := []byte(prefix)
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] < 0xff {
			b[i]++
			return string(b[:i+1]), true
		}
	}
	return "", false
}

func (m *Memory) Scan(ctx context.Context, opts memory.ScanOptions) ([]memory.Record, error) {
	var b strings.Builder
	b.WriteString("SELECT key, payload FROM memory_records WHERE namespace=?")
	args := []any{m.namespace}
	if opts.Prefix != "" {
		b.WriteString(" AND key >= ?")
		args = append(args, opts.Prefix)
		if upper, ok := prefixUpperBound(opts.Prefix); ok {
			b.WriteString(" AND key < ?")
			args = append(args, upper)
		}
	}
	if opts.StartAfter != "" {
		if opts.Reverse {
			b.WriteString(" AND key < ?")
		} else {
			b.WriteString(" AND key > ?")
		}
		args = append(args, opts.StartAfter)
	}
	if opts.Reverse {
		b.WriteString(" ORDER BY key DESC")
	} else {
		b.WriteString(" ORDER BY key ASC")
	}
	if opts.Limit > 0 {
		b.WriteString(" LIMIT ?")
		args = append(args, opts.Limit)
	}
	rows, err := m.db.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []memory.Record{}
	for rows.Next() {
		var rec memory.Record
		if err := rows.Scan(&rec.Key, &rec.Value); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (m *Memory) Batch(ctx context.Context, ops []memory.BatchOp) error {
	if len(ops) == 0 {
		return nil
	}
	tx, err := m.db.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	dirty := false
	for _, op := range ops {
		var cur []byte
		err := tx.QueryRowContext(ctx, "SELECT payload FROM memory_records WHERE namespace=? AND key=?", m.namespace, op.Key).Scan(&cur)
		missing := errors.Is(err, sql.ErrNoRows)
		if err != nil && !missing {
			return err
		}
		if op.Value == nil {
			if missing {
				continue
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM memory_records WHERE namespace=? AND key=?", m.namespace, op.Key); err != nil {
				return err
			}
			dirty = true
		} else {
			if !missing && bytes.Equal(cur, op.Value) {
				continue
			}
			if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO memory_records(namespace, key, payload) VALUES(?,?,?)", m.namespace, op.Key, op.Value); err != nil {
				return err
			}
			dirty = true
		}
	}
	if !dirty {
		return nil
	}
	return tx.Commit()
}

func (m *Memory) importJournal(ctx context.Context, data []byte) error {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var ops []memory.BatchOp
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var rec struct {
			K string          `json:"k"`
			V json.RawMessage `json:"v"`
		}
		if err := json.Unmarshal(line, &rec); err != nil {
			return err
		}
		if rec.K == "" {
			continue
		}
		ops = append(ops, memory.BatchOp{Key: rec.K, Value: rec.V})
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return m.Batch(ctx, ops)
}
