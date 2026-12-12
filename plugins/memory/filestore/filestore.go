package filestore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/plugins/memory"
	"github.com/gofrs/flock"
)

// compactAt is the journal size threshold above which a write rewrites the
// journal to a compact snapshot once it exceeds 4x the live compacted size.
const compactAt = 256 << 10

type logOp struct {
	K string  `json:"k"`
	V *[]byte `json:"v,omitempty"` // nil = Delete
}

type logLine struct {
	K string  `json:"k,omitempty"`
	V *[]byte `json:"v,omitempty"`
	B []logOp `json:"b,omitempty"`
}

// ParseJournal replays a JSONL journal into its live key-value map.
func ParseJournal(data []byte) (map[string][]byte, error) {
	state := make(map[string][]byte)
	for len(data) > 0 {
		var line []byte
		if idx := bytes.IndexByte(data, '\n'); idx >= 0 {
			line, data = data[:idx], data[idx+1:]
		} else {
			line, data = data, nil
		}
		torn := data == nil
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var rec logLine
		if err := json.Unmarshal(line, &rec); err != nil {
			if torn {
				// An append cut short by a crash never committed.
				break
			}
			return nil, err
		}
		if len(rec.B) > 0 {
			for _, op := range rec.B {
				applyOp(state, op)
			}
		} else if rec.K != "" {
			applyOp(state, logOp{K: rec.K, V: rec.V})
		}
	}
	return state, nil
}

// journalTail drops a torn last line ParseJournal skipped, so the next append starts a clean
// line, and reports whether a complete last line still lacks its newline.
func journalTail(raw []byte) (kept []byte, newline bool) {
	n := len(raw)
	if n == 0 || raw[n-1] == '\n' {
		return raw, false
	}
	cut := bytes.LastIndexByte(raw, '\n') + 1
	var rec logLine
	if json.Unmarshal(raw[cut:], &rec) == nil {
		return raw, true
	}
	return raw[:cut], false
}

func applyOp(state map[string][]byte, op logOp) {
	if op.V == nil {
		delete(state, op.K)
	} else {
		state[op.K] = *op.V
	}
}

func diffOps(state map[string][]byte, ops []memory.BatchOp) []logOp {
	var out []logOp
	for _, op := range ops {
		cur, exists := state[op.Key]
		if op.Value == nil {
			if !exists {
				continue
			}
			delete(state, op.Key)
			out = append(out, logOp{K: op.Key})
			continue
		}
		if exists && bytes.Equal(cur, op.Value) {
			continue
		}
		v := slices.Clone(op.Value)
		state[op.Key] = v
		out = append(out, logOp{K: op.Key, V: &v})
	}
	return out
}

func encodeLine(ops []logOp) ([]byte, error) {
	var rec logLine
	if len(ops) == 1 {
		rec = logLine{K: ops[0].K, V: ops[0].V}
	} else {
		rec = logLine{B: ops}
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func compactSnapshot(state map[string][]byte) ([]byte, error) {
	keys := make([]string, 0, len(state))
	for k := range state {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var buf bytes.Buffer
	for _, k := range keys {
		v := state[k]
		line, err := encodeLine([]logOp{{K: k, V: &v}})
		if err != nil {
			return nil, err
		}
		buf.Write(line)
	}
	return buf.Bytes(), nil
}

// opsFunc derives the mutations to apply from the live state read under the write lock.
type opsFunc func(state map[string][]byte) ([]memory.BatchOp, error)

type kvOps struct {
	read  func(context.Context) (map[string][]byte, error)
	apply func(context.Context, opsFunc) error
}

func (k kvOps) GetMany(ctx context.Context, keys []string) (map[string][]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	state, err := k.read(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]byte, len(keys))
	for _, key := range keys {
		out[key] = state[key]
	}
	return out, nil
}

func (k kvOps) Get(ctx context.Context, key string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	state, err := k.read(ctx)
	if err != nil {
		return nil, err
	}
	v, ok := state[key]
	if !ok {
		return nil, nil
	}
	return slices.Clone(v), nil
}

func (k kvOps) Put(ctx context.Context, key string, value []byte) error {
	if value == nil {
		value = []byte{}
	}
	return k.Batch(ctx, []memory.BatchOp{{Key: key, Value: value}})
}

func (k kvOps) Delete(ctx context.Context, key string) error {
	return k.Batch(ctx, []memory.BatchOp{{Key: key, Value: nil}})
}

func (k kvOps) Batch(ctx context.Context, ops []memory.BatchOp) error {
	if err := ctx.Err(); err != nil || len(ops) == 0 {
		return err
	}
	return k.apply(ctx, func(map[string][]byte) ([]memory.BatchOp, error) { return ops, nil })
}

func (k kvOps) Update(ctx context.Context, key string, change func([]byte) ([]byte, error)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return k.apply(ctx, func(state map[string][]byte) ([]memory.BatchOp, error) {
		cur, ok := state[key]
		if ok && cur == nil {
			cur = []byte{}
		}
		next, err := change(slices.Clone(cur))
		if err != nil {
			return nil, err
		}
		return []memory.BatchOp{{Key: key, Value: next}}, nil
	})
}

func (k kvOps) Scan(ctx context.Context, opts memory.ScanOptions) ([]memory.Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	state, err := k.read(ctx)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(state))
	for key := range state {
		if opts.Prefix != "" && !strings.HasPrefix(key, opts.Prefix) {
			continue
		}
		if opts.StartAfter != "" {
			if opts.Reverse {
				if key >= opts.StartAfter {
					continue
				}
			} else if key <= opts.StartAfter {
				continue
			}
		}
		keys = append(keys, key)
	}
	slices.Sort(keys)
	if opts.Reverse {
		slices.Reverse(keys)
	}
	if opts.Limit > 0 && len(keys) > opts.Limit {
		keys = keys[:opts.Limit]
	}
	out := make([]memory.Record, len(keys))
	for i, key := range keys {
		out[i] = memory.Record{Key: key, Value: slices.Clone(state[key])}
	}
	return out, nil
}

// FileStore is a file-backed ordered KV store using an append-only JSONL journal.
type FileStore struct {
	kvOps
	path     string
	lockPath string
}

var (
	_ memory.Store       = (*FileStore)(nil)
	_ memory.BatchStore  = (*FileStore)(nil)
	_ memory.UpdateStore = (*FileStore)(nil)
)

// NewFileStore opens or creates a FileStore in dir.
func NewFileStore(dir string) (*FileStore, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("filestore: directory is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "memory.jsonl")
	s := &FileStore{path: path, lockPath: path + ".lock"}
	s.kvOps = kvOps{read: s.readState, apply: s.applyBatch}
	return s, nil
}

func (s *FileStore) locked(ctx context.Context, shared bool, fn func() error) error {
	lock := flock.New(s.lockPath)
	try := lock.TryLockContext
	if shared {
		try = lock.TryRLockContext
	}
	ok, err := try(ctx, 10*time.Millisecond)
	if err != nil {
		return err
	}
	if !ok {
		return ctx.Err()
	}
	defer func() { _ = lock.Unlock() }()
	return fn()
}

func (s *FileStore) readRawLocked() ([]byte, error) {
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return raw, err
}

func (s *FileStore) readState(ctx context.Context) (state map[string][]byte, err error) {
	err = s.locked(ctx, true, func() error {
		raw, err := s.readRawLocked()
		if err != nil {
			return err
		}
		state, err = ParseJournal(raw)
		return err
	})
	return state, err
}

func (s *FileStore) applyBatch(ctx context.Context, opsFor opsFunc) error {
	return s.locked(ctx, false, func() error {
		raw, err := s.readRawLocked()
		if err != nil {
			return err
		}
		state, err := ParseJournal(raw)
		if err != nil {
			return err
		}
		ops, err := opsFor(state)
		if err != nil {
			return err
		}
		delta := diffOps(state, ops)
		if len(delta) == 0 {
			return nil
		}
		line, err := encodeLine(delta)
		if err != nil {
			return err
		}
		kept, newline := journalTail(raw)
		if newline {
			line = append([]byte{'\n'}, line...)
		} else if len(kept) < len(raw) {
			if err := os.Truncate(s.path, int64(len(kept))); err != nil {
				return err
			}
			raw = kept
		}
		f, err := os.OpenFile(s.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		if _, err = f.Write(line); err == nil {
			err = f.Sync()
		}
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil || len(raw)+len(line) < compactAt {
			return err
		}
		live, err := compactSnapshot(state)
		if err != nil || len(raw)+len(line) <= 4*len(live) {
			return err
		}
		tmp, err := os.CreateTemp(filepath.Dir(s.path), ".memory-*")
		if err != nil {
			return err
		}
		if _, err = tmp.Write(live); err == nil {
			err = tmp.Sync()
		}
		if closeErr := tmp.Close(); err == nil {
			err = closeErr
		}
		if err == nil {
			err = os.Rename(tmp.Name(), s.path)
		}
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
		return err
	})
}

// Journal is the same append-only JSONL journal stored in a document.Document,
// for hosts whose storage is documents (e.g. Cloudflare Workers, browsers, tests).
type Journal struct {
	Document document.Document
}

var (
	_ memory.Store       = Journal{}
	_ memory.BatchStore  = Journal{}
	_ memory.UpdateStore = Journal{}
)

func (j Journal) ops() kvOps { return kvOps{read: j.readState, apply: j.applyBatch} }

func (j Journal) readState(ctx context.Context) (map[string][]byte, error) {
	raw, err := j.Document.Read(ctx)
	if err != nil {
		return nil, err
	}
	return ParseJournal(raw)
}

func (j Journal) applyBatch(ctx context.Context, opsFor opsFunc) error {
	return j.Document.Update(ctx, func(raw []byte) ([]byte, error) {
		state, err := ParseJournal(raw)
		if err != nil {
			return nil, err
		}
		ops, err := opsFor(state)
		if err != nil {
			return nil, err
		}
		delta := diffOps(state, ops)
		if len(delta) == 0 {
			return raw, nil
		}
		line, err := encodeLine(delta)
		if err != nil {
			return nil, err
		}
		raw, newline := journalTail(raw)
		if newline {
			line = append([]byte{'\n'}, line...)
		}
		next := append(slices.Clone(raw), line...)
		if len(next) < compactAt {
			return next, nil
		}
		live, err := compactSnapshot(state)
		if err != nil || len(next) <= 4*len(live) {
			return next, err
		}
		return live, nil
	})
}

func (j Journal) GetMany(ctx context.Context, keys []string) (map[string][]byte, error) {
	return j.ops().GetMany(ctx, keys)
}
func (j Journal) Get(ctx context.Context, key string) ([]byte, error) { return j.ops().Get(ctx, key) }
func (j Journal) Put(ctx context.Context, key string, value []byte) error {
	return j.ops().Put(ctx, key, value)
}
func (j Journal) Delete(ctx context.Context, key string) error { return j.ops().Delete(ctx, key) }
func (j Journal) Batch(ctx context.Context, ops []memory.BatchOp) error {
	return j.ops().Batch(ctx, ops)
}
func (j Journal) Update(ctx context.Context, key string, change func([]byte) ([]byte, error)) error {
	return j.ops().Update(ctx, key, change)
}
func (j Journal) Scan(ctx context.Context, opts memory.ScanOptions) ([]memory.Record, error) {
	return j.ops().Scan(ctx, opts)
}
