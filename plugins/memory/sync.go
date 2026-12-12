package memory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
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

// syncEnvelope wraps v0.30 records on the Mitosis wire without a top-level "id" field
// so older v0.28 peers (which check item.ID == mapKey) ignore them cleanly instead of
// echoing back empty-content items and overwriting valid turns.
type syncEnvelope struct {
	V       int             `json:"v"`
	Profile json.RawMessage `json:"profile,omitempty"`
	Node    json.RawMessage `json:"node,omitempty"`
	Turn    json.RawMessage `json:"turn,omitempty"`
}

func wrapSyncRecord(k string, val []byte) (json.RawMessage, bool) {
	env := syncEnvelope{V: 2}
	switch {
	case strings.HasPrefix(k, PrefixProfile):
		env.Profile = json.RawMessage(val)
	case strings.HasPrefix(k, PrefixNode):
		env.Node = json.RawMessage(val)
	case strings.HasPrefix(k, PrefixTurn):
		if strings.HasSuffix(k, "-legacy") {
			return nil, false // already held under original <uuid> on legacy owners
		}
		env.Turn = json.RawMessage(val)
	default:
		return nil, false
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return nil, false
	}
	return raw, true
}

// Shareable exports profile entries, recent summary nodes, and a rolling window of recent turns,
// strictly bounded by MaxVaultBytes. Never exports m/view, m/lease, or m/del/*.
func (s Shared) Shareable(ctx context.Context) (map[string]json.RawMessage, error) {
	maxBytes, recentTurns := s.limits()
	out := make(map[string]json.RawMessage)
	totalBytes := 0

	addRecords := func(recs []Record) bool {
		for _, r := range recs {
			wire, ok := wrapSyncRecord(r.Key, r.Value)
			if !ok {
				continue
			}
			entryBytes := len(r.Key) + len(wire) + 8
			if totalBytes+entryBytes > maxBytes {
				return false
			}
			out[r.Key] = wire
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

	// The records removed entries name; a record both shared and removed is removed. A v0.28
	// name (the bare id) is never one: a v0.30 owner re-versions those names as removed once it
	// shares the same entries as p/<id>, and taking that for a removal of p/<id> deletes the
	// profile across the group. A forget made on a v0.28 device doesn't travel; v0.30 ones do.
	drop := make(map[string]bool)
	if !keepOwn {
		for _, k := range removed {
			if strings.HasPrefix(k, PrefixProfile) {
				drop[k] = true
			}
		}
	}

	// One value per record whatever order vaults and entries come in, so a repeated merge writes
	// nothing: a native entry over one converted from an older Orb's, then the later vault, then
	// the greater entry name.
	type candidate struct {
		value  []byte
		native bool
	}
	want := make(map[string]candidate)
	for _, peerMap := range incoming {
		for _, k := range slices.Sorted(maps.Keys(peerMap)) {
			raw := peerMap[k]
			if len(raw) == 0 {
				continue
			}
			targetKey, canonical, ok := normalizeIncomingRecord(k, raw)
			if !ok || drop[targetKey] {
				continue
			}
			native := isSyncableKey(k)
			if prev, seen := want[targetKey]; seen && prev.native && !native {
				continue
			}
			want[targetKey] = candidate{canonical, native}
		}
	}

	keys := slices.Sorted(maps.Keys(want))
	deleted := slices.Sorted(maps.Keys(drop))
	lookup := slices.Concat(keys, deleted)
	for _, key := range lookup {
		if strings.HasPrefix(key, PrefixProfile) {
			lookup = append(lookup, PrefixDelete+key)
		}
	}
	have, err := readShared(ctx, s.Store, lookup)
	if err != nil {
		return nil, err
	}
	var ops []BatchOp
	changedSet := make(map[string]bool)
	for _, targetKey := range keys {
		existing := have[targetKey]
		if existing != nil && (keepOwn || bytes.Equal(existing, want[targetKey].value)) {
			continue
		}
		ops = append(ops, BatchOp{Key: targetKey, Value: want[targetKey].value})
		changedSet[targetKey] = true

		// Clear any local tombstone if a profile entry is re-added.
		if strings.HasPrefix(targetKey, PrefixProfile) {
			delKey := PrefixDelete + targetKey
			if have[delKey] != nil {
				ops = append(ops, BatchOp{Key: delKey, Value: nil})
			}
		}
	}

	for _, targetKey := range deleted {
		if have[targetKey] != nil {
			ops = append(ops, BatchOp{Key: targetKey, Value: nil})
			changedSet[targetKey] = true
		}
		delKey := PrefixDelete + targetKey
		if have[delKey] != nil {
			ops = append(ops, BatchOp{Key: delKey, Value: nil})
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

func readShared(ctx context.Context, store Store, keys []string) (map[string][]byte, error) {
	if batch, ok := store.(interface {
		GetMany(context.Context, []string) (map[string][]byte, error)
	}); ok && len(keys) > 0 {
		return batch.GetMany(ctx, keys)
	}
	out := make(map[string][]byte, len(keys))
	for _, key := range keys {
		v, err := store.Get(ctx, key)
		if err != nil {
			return nil, err
		}
		out[key] = v
	}
	return out, nil
}

func isSyncableKey(k string) bool {
	return strings.HasPrefix(k, PrefixProfile) ||
		strings.HasPrefix(k, PrefixNode) ||
		strings.HasPrefix(k, PrefixTurn)
}

const legacyTagUser = "orb:memory:user"

// maxNodeChildren bounds a synced summary's children; a compactor writes at most BranchFactor.
const maxNodeChildren = 64

// normalizeIncomingRecord maps native v0.30 keys (wrapped or raw), v0.29 "ef/<fp>" entries,
// and v0.28 flat memory.Item entries into validated canonical v0.30 (key, value) pairs.
func normalizeIncomingRecord(k string, raw json.RawMessage) (string, []byte, bool) {
	if isSyncableKey(k) {
		payload := raw
		var env syncEnvelope
		if json.Unmarshal(raw, &env) == nil && env.V == 2 {
			switch {
			case strings.HasPrefix(k, PrefixProfile) && len(env.Profile) > 0:
				payload = env.Profile
			case strings.HasPrefix(k, PrefixNode) && len(env.Node) > 0:
				payload = env.Node
			case strings.HasPrefix(k, PrefixTurn) && len(env.Turn) > 0:
				payload = env.Turn
			default:
				return "", nil, false
			}
		}
		// Validate payload strictly so empty/corrupted echoes from older peers are rejected.
		switch {
		case strings.HasPrefix(k, PrefixProfile):
			var pe ProfileEntry
			if json.Unmarshal(payload, &pe) != nil || pe.ID == "" || PrefixProfile+pe.ID != k || strings.TrimSpace(pe.Content) == "" {
				return "", nil, false
			}
			canon, err := json.Marshal(pe)
			return k, canon, err == nil
		case strings.HasPrefix(k, PrefixNode):
			var n SummaryNode
			if json.Unmarshal(payload, &n) != nil || n.ID != k || strings.TrimSpace(n.Text) == "" ||
				len(n.Text) > NodeBytes || len(n.Children) > maxNodeChildren {
				return "", nil, false
			}
			canon, err := json.Marshal(n)
			return k, canon, err == nil
		case strings.HasPrefix(k, PrefixTurn):
			var t Turn
			if _, ok := turnKeyTime(k); !ok || json.Unmarshal(payload, &t) != nil || t.ID != k || (t.User == "" && t.Work == "" && t.Talk == "") {
				return "", nil, false
			}
			canon, err := json.Marshal(t)
			return k, canon, err == nil
		}
		return "", nil, false
	}

	// v0.29 "ef/<fp>" entry: {kind, text, peer, session, ts}
	if strings.HasPrefix(k, "ef/") {
		var entry struct {
			Kind    string    `json:"kind"`
			Text    string    `json:"text"`
			Peer    string    `json:"peer"`
			Session string    `json:"session"`
			TS      time.Time `json:"ts"`
		}
		if err := json.Unmarshal(raw, &entry); err != nil || entry.Text == "" {
			return "", nil, false
		}
		ts := entry.TS.UTC()
		ms := ts.UnixMilli()
		if ms < 0 {
			ms = 0
		}
		fp := strings.TrimPrefix(k, "ef/")
		fp8 := shortHex8(fp)
		targetKey := fmt.Sprintf("%s%013d-%s-%s", PrefixTurn, ms, fp8, sanitizePeer(entry.Peer))
		turn := Turn{
			ID:      targetKey,
			Session: entry.Session,
			Peer:    entry.Peer,
			TS:      ts,
		}
		switch entry.Kind {
		case "user":
			turn.User = entry.Text
		case "work":
			turn.Work = entry.Text
		case "talk":
			turn.Talk = entry.Text
		default:
			turn.User = entry.Text
		}
		val, err := json.Marshal(turn)
		if err != nil {
			return "", nil, false
		}
		return targetKey, val, true
	}

	// v0.28 flat memory.Item: key with no "/", {id, time, content, tags} where id == k && content != ""
	if !strings.Contains(k, "/") && k != "" {
		var item struct {
			ID      string    `json:"id"`
			Time    time.Time `json:"time"`
			Content string    `json:"content"`
			Tags    []string  `json:"tags"`
		}
		if err := json.Unmarshal(raw, &item); err != nil || item.ID != k || item.Content == "" {
			return "", nil, false
		}
		ts := item.Time.UTC()
		if slices.Contains(item.Tags, legacyTagUser) {
			targetKey := PrefixProfile + item.ID
			pe := ProfileEntry{
				ID:      item.ID,
				Content: item.Content,
				TS:      ts,
			}
			val, err := json.Marshal(pe)
			if err != nil {
				return "", nil, false
			}
			return targetKey, val, true
		}
		ms := ts.UnixMilli()
		if ms < 0 {
			ms = 0
		}
		sum := sha256.Sum256([]byte(item.ID))
		hash8 := hex.EncodeToString(sum[:4])
		targetKey := fmt.Sprintf("%s%013d-%s-legacy", PrefixTurn, ms, hash8)
		turn := Turn{
			ID:      targetKey,
			Session: "legacy",
			Peer:    "legacy",
			User:    item.Content,
			TS:      ts,
		}
		val, err := json.Marshal(turn)
		if err != nil {
			return "", nil, false
		}
		return targetKey, val, true
	}

	return "", nil, false
}

func shortHex8(s string) string {
	if len(s) >= 8 {
		isHex := true
		for i := 0; i < 8; i++ {
			c := s[i]
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
				isHex = false
				break
			}
		}
		if isHex {
			return strings.ToLower(s[:8])
		}
	}
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:4])
}
