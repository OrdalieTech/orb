package memory

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"sync"
	"time"
)

// MemoryStore is a thread-safe in-memory implementation of Store,
// TransactionalStore, and RemovalStore.
type MemoryStore struct {
	mu sync.RWMutex
	s  memState
}

// NewMemoryStore creates an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		s: memState{
			entries: make(map[int]Entry),
			nodes:   make(map[NodeKey]Node),
			removed: make(map[string]string),
		},
	}
}

func (m *MemoryStore) AppendEntry(ctx context.Context, e Entry) (Entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.s.AppendEntry(ctx, e)
}

func (m *MemoryStore) PutEntry(ctx context.Context, e Entry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.s.PutEntry(ctx, e)
}

func (m *MemoryStore) GetEntry(ctx context.Context, id int) (Entry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.s.GetEntry(ctx, id)
}

func (m *MemoryStore) ListEntries(ctx context.Context, fromID, limit int) ([]Entry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.s.ListEntries(ctx, fromID, limit)
}

func (m *MemoryStore) EntryCount(ctx context.Context) (int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.s.EntryCount(ctx)
}

func (m *MemoryStore) PutNode(ctx context.Context, n Node) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.s.PutNode(ctx, n)
}

func (m *MemoryStore) GetNode(ctx context.Context, key NodeKey) (Node, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.s.GetNode(ctx, key)
}

func (m *MemoryStore) ListNodes(ctx context.Context) ([]Node, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.s.ListNodes(ctx)
}

func (m *MemoryStore) GetProfile(ctx context.Context) ([]ProfileEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.s.GetProfile(ctx)
}

func (m *MemoryStore) SaveProfile(ctx context.Context, entries []ProfileEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.s.SaveProfile(ctx, entries)
}

func (m *MemoryStore) Removed(ctx context.Context) (map[string]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.s.Removed(ctx)
}

func (m *MemoryStore) Purge(ctx context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.s.Purge(ctx, key)
}

// Transact executes fn atomically under the store's write lock, rolling back
// all mutations if fn returns a non-nil error.
func (m *MemoryStore) Transact(ctx context.Context, fn func(Store) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	snap := memState{
		entries: maps.Clone(m.s.entries),
		nextID:  m.s.nextID,
		nodes:   maps.Clone(m.s.nodes),
		profile: slices.Clone(m.s.profile),
		removed: maps.Clone(m.s.removed),
	}
	if err := fn(&m.s); err != nil {
		m.s = snap
		return err
	}
	return nil
}

// memState implements unlocked Store + RemovalStore for MemoryStore and Transact.
type memState struct {
	entries map[int]Entry
	nextID  int
	nodes   map[NodeKey]Node
	profile []ProfileEntry
	removed map[string]string
}

func (s *memState) AppendEntry(ctx context.Context, e Entry) (Entry, error) {
	if err := ctx.Err(); err != nil {
		return Entry{}, err
	}
	e.ID = s.nextID
	if e.TS.IsZero() {
		e.TS = time.Now().UTC()
	}
	s.entries[e.ID] = e
	s.nextID++
	return e, nil
}

func (s *memState) PutEntry(ctx context.Context, e Entry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if e.ID < 0 {
		return ErrInvalidRef
	}
	if e.TS.IsZero() {
		e.TS = time.Now().UTC()
	}
	s.entries[e.ID] = e
	if e.ID >= s.nextID {
		s.nextID = e.ID + 1
	}
	return nil
}

func (s *memState) GetEntry(ctx context.Context, id int) (Entry, error) {
	if err := ctx.Err(); err != nil {
		return Entry{}, err
	}
	e, ok := s.entries[id]
	if !ok {
		return Entry{}, ErrNotFound
	}
	return e, nil
}

func (s *memState) ListEntries(ctx context.Context, fromID, limit int) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fromID = max(fromID, 0)
	out := make([]Entry, 0, len(s.entries))
	for id, e := range s.entries {
		if id >= fromID {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b Entry) int { return cmp.Compare(a.ID, b.ID) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *memState) EntryCount(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return s.nextID, nil
}

func (s *memState) PutNode(ctx context.Context, n Node) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if n.TS.IsZero() {
		n.TS = time.Now().UTC()
	}
	s.nodes[n.Key()] = n
	return nil
}

func (s *memState) GetNode(ctx context.Context, key NodeKey) (Node, bool, error) {
	if err := ctx.Err(); err != nil {
		return Node{}, false, err
	}
	n, ok := s.nodes[key]
	return n, ok, nil
}

func (s *memState) ListNodes(ctx context.Context) ([]Node, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := slices.Collect(maps.Values(s.nodes))
	slices.SortFunc(out, func(a, b Node) int {
		if c := cmp.Compare(a.Level, b.Level); c != 0 {
			return c
		}
		return cmp.Compare(a.Index, b.Index)
	})
	return out, nil
}

func (s *memState) GetProfile(ctx context.Context) ([]ProfileEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return slices.Clone(s.profile), nil
}

func (s *memState) SaveProfile(ctx context.Context, entries []ProfileEntry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	nextSet := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		nextSet[e.ID] = struct{}{}
		delete(s.removed, profileSyncKey(e.ID))
	}
	for _, old := range s.profile {
		if _, kept := nextSet[old.ID]; !kept && old.ID != "" {
			raw, _ := json.Marshal(old)
			sum := sha256.Sum256(raw)
			s.removed[profileSyncKey(old.ID)] = hex.EncodeToString(sum[:])
		}
	}
	s.profile = slices.Clone(entries)
	return nil
}

func (s *memState) Removed(ctx context.Context) (map[string]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return maps.Clone(s.removed), nil
}

func (s *memState) Purge(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	delete(s.removed, key)
	return nil
}
