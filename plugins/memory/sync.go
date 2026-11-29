package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
)

// Shared adapts Store to the Mitosis sync class contract (mitosis.Class) with strict vault caps.
// Keys are directly synced using the collision-free KV namespaces:
//   - "p/<id>"                           curated profile entries (with explicit deletion tombstones)
//   - "s/<level_2d>/<ts_ms_13d>-<rand8>" immutable summary nodes
//   - "e/<ts_ms_13d>-<rand8>-<peerShort>" rolling window of recent immutable turns
type Shared struct {
	Store         Store
	MaxVaultBytes int
	RecentTurns   int
}

func (s Shared) limits() (maxBytes, recentTurns int) {
	maxBytes = s.MaxVaultBytes
	if maxBytes <= 0 {
		maxBytes = MitosisMaxVaultBytes
	}
	recentTurns = s.RecentTurns
	if recentTurns <= 0 {
		recentTurns = MitosisRecentTurns
	}
	return maxBytes, recentTurns
}

// Shareable exports profile entries, recent summary nodes, and a rolling window of recent turns,
// strictly bounded by MaxVaultBytes. Never exports m/view, m/lease, or m/del/*.
func (s Shared) Shareable(ctx context.Context) (map[string]json.RawMessage, error) {
	maxBytes, recentTurns := s.limits()
	out := make(map[string]json.RawMessage)
	totalBytes := 0

	addRecords := func(recs []Record) bool {
		for _, r := range recs {
			entryBytes := len(r.Key) + len(r.Value) + 8
			if totalBytes+entryBytes > maxBytes {
				return false
			}
			out[r.Key] = json.RawMessage(slices.Clone(r.Value))
			totalBytes += entryBytes
		}
		return true
	}

	// 1. Profile entries (always prioritized).
	profRecs, err := s.Store.Scan(ctx, ScanOptions{Prefix: PrefixProfile, Limit: 200})
	if err != nil {
		return nil, err
	}
	if !addRecords(profRecs) {
		return out, nil
	}

	// 2. Summary nodes (newest first, up to 1000).
	nodeRecs, err := s.Store.Scan(ctx, ScanOptions{Prefix: PrefixNode, Limit: 1000, Reverse: true})
	if err != nil {
		return nil, err
	}
	if !addRecords(nodeRecs) {
		return out, nil
	}

	// 3. Rolling window of newest turns (newest first).
	turnRecs, err := s.Store.Scan(ctx, ScanOptions{Prefix: PrefixTurn, Limit: recentTurns, Reverse: true})
	if err != nil {
		return nil, err
	}
	addRecords(turnRecs)

	return out, nil
}

// Removed returns explicit deletion tombstones (m/del/*) ONLY — aged-out turns are never tombstoned.
func (s Shared) Removed(ctx context.Context) (map[string]string, error) {
	recs, err := s.Store.Scan(ctx, ScanOptions{Prefix: PrefixDelete, Limit: 500})
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(recs))
	for _, r := range recs {
		origKey := strings.TrimPrefix(r.Key, PrefixDelete)
		if origKey != "" {
			out[origKey] = string(r.Value)
		}
	}
	return out, nil
}

// MergeShared folds incoming peer records into the store idempotently via ApplyBatch.
// Performs zero writes and returns (nil, nil) when converged or when incoming/removed are empty.
func (s Shared) MergeShared(ctx context.Context, incoming []map[string]json.RawMessage, keepOwn bool, removed []string) ([]string, error) {
	hasIncoming := slices.ContainsFunc(incoming, func(m map[string]json.RawMessage) bool { return len(m) > 0 })
	if !hasIncoming && len(removed) == 0 {
		return nil, nil
	}

	var ops []BatchOp
	changedSet := make(map[string]bool)

	for _, peerMap := range incoming {
		for k, raw := range peerMap {
			if !isSyncableKey(k) || len(raw) == 0 {
				continue
			}
			existing, err := s.Store.Get(ctx, k)
			if err != nil {
				return nil, err
			}
			if existing != nil {
				if keepOwn || bytes.Equal(existing, raw) {
					continue
				}
			}
			ops = append(ops, BatchOp{Key: k, Value: slices.Clone(raw)})
			changedSet[k] = true

			// Clear any local tombstone if a profile entry is re-added.
			if strings.HasPrefix(k, PrefixProfile) {
				delKey := PrefixDelete + k
				if tomb, err := s.Store.Get(ctx, delKey); err == nil && tomb != nil {
					ops = append(ops, BatchOp{Key: delKey, Value: nil})
				}
			}
		}
	}

	if !keepOwn {
		for _, k := range removed {
			if !strings.HasPrefix(k, PrefixProfile) {
				continue
			}
			existing, err := s.Store.Get(ctx, k)
			if err != nil {
				return nil, err
			}
			if existing != nil {
				ops = append(ops, BatchOp{Key: k, Value: nil})
				changedSet[k] = true
			}
			delKey := PrefixDelete + k
			if tomb, err := s.Store.Get(ctx, delKey); err == nil && tomb != nil {
				ops = append(ops, BatchOp{Key: delKey, Value: nil})
			}
		}
	}

	if len(ops) == 0 {
		return nil, nil
	}
	if err := ApplyBatch(ctx, s.Store, ops); err != nil {
		return nil, err
	}

	changed := make([]string, 0, len(changedSet))
	for k := range changedSet {
		changed = append(changed, k)
	}
	slices.Sort(changed)
	return changed, nil
}

func isSyncableKey(k string) bool {
	return strings.HasPrefix(k, PrefixProfile) ||
		strings.HasPrefix(k, PrefixNode) ||
		strings.HasPrefix(k, PrefixTurn)
}
