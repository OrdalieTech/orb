package memory

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OrdalieTech/orb/internal/jsonwire"
)

const (
	NodeBytes            = 512
	BranchFactor         = 4
	DefaultViewBytes     = 8 * 1024
	MinViewBytes         = 2 * 1024
	MaxViewBytes         = 64 * 1024
	ProfileMaxChars      = 1375
	MaxEntryBytes        = 32 * 1024
	MaxWorkSummaryBytes  = 480
	MaxCompactInputBytes = 12 * 1024
	CompactMaxTries      = 2
	MaxChangesEntries    = 20
	MaxChangesBytes      = 4 * 1024
	ZoomPageBytes        = 4096
	MitosisMaxVaultBytes = 16 * 1024 * 1024
	MitosisRecentTurns   = 200
	LeaseTTL             = 30 * time.Second

	dupSuppressWindow = 60 * time.Second

	// LateTurnWindow is how far before the newest turn a view or a session's change list has
	// taken in it still looks for turns: one another process wrote before a session's own last
	// turn, or one synced from a device after newer local turns, joins late instead of never.
	LateTurnWindow = 30 * time.Minute
	// MaxClockSkew bounds how far ahead of this device's clock a turn may be dated and still
	// join a view or change list; a later one joins once the clock catches up, so a device with
	// a wrong clock cannot hide the turns written meanwhile.
	MaxClockSkew = 5 * time.Minute
)

const (
	PrefixProfile = "p/"
	PrefixTurn    = "e/"
	PrefixNode    = "s/"
	KeyView       = "m/view"
	KeyLease      = "m/lease"
	PrefixDelete  = "m/del/"
)

// Record is a single key-value pair returned by Store.Scan.
type Record struct {
	Key   string
	Value []byte
}

// ScanOptions configures a lexicographical key-range scan.
type ScanOptions struct {
	Prefix     string
	StartAfter string
	Limit      int
	Reverse    bool
}

// Store is the minimal 4-method portable KV contract for memory persistence.
type Store interface {
	Get(ctx context.Context, key string) ([]byte, error) // nil, nil when not found
	Put(ctx context.Context, key string, value []byte) error
	Delete(ctx context.Context, key string) error
	Scan(ctx context.Context, opts ScanOptions) ([]Record, error)
}

// BatchOp is a single mutation in a BatchStore.Batch call. Value == nil means Delete.
type BatchOp struct {
	Key   string
	Value []byte
}

// BatchStore is an optional atomic batch interface implemented by capable stores.
type BatchStore interface {
	Batch(ctx context.Context, ops []BatchOp) error
}

// UpdateStore is an optional interface for stores that read-modify-write one key atomically,
// across every process sharing the store. change receives the current value (nil when absent)
// and returns the next one: nil deletes the key, the current bytes leave it untouched.
type UpdateStore interface {
	Update(ctx context.Context, key string, change func(cur []byte) ([]byte, error)) error
}

// SearchHit is a ranked search result across profile, summary nodes, and turns.
type SearchHit struct {
	Key     string    `json:"key"`
	Kind    string    `json:"kind"` // "profile" | "summary" | "turn"
	Session string    `json:"session,omitempty"`
	Peer    string    `json:"peer,omitempty"`
	Snippet string    `json:"snippet"`
	TS      time.Time `json:"ts,omitempty"`
	Score   float64   `json:"score,omitempty"`
}

// Searcher is an optional native search interface (e.g. SQLite FTS5) implemented by capable stores.
type Searcher interface {
	Search(ctx context.Context, query string, limit int) ([]SearchHit, error)
}

// ProfileEntry is a curated user/agent profile fact stored under "p/<id>".
type ProfileEntry struct {
	ID      string    `json:"id"`
	Content string    `json:"content"`
	TS      time.Time `json:"ts"`
}

// Turn is a single conversational turn stored under "e/<ts_ms_13d>-<rand8>-<peerShort>".
type Turn struct {
	ID      string    `json:"id"`
	Session string    `json:"session,omitempty"`
	Peer    string    `json:"peer,omitempty"`
	User    string    `json:"user,omitempty"`
	Work    string    `json:"work,omitempty"`
	Talk    string    `json:"talk,omitempty"`
	TS      time.Time `json:"ts"`
}

// SummaryNode is an immutable b=4 summary node stored under "s/<level_2d>/<ts_ms_13d>-<rand8>".
type SummaryNode struct {
	ID       string    `json:"id"`
	Level    int       `json:"level"`
	Session  string    `json:"session,omitempty"`
	Children []string  `json:"children"`
	FirstTS  time.Time `json:"first_ts"`
	LastTS   time.Time `json:"last_ts"`
	Text     string    `json:"text"`
	Fallback bool      `json:"fallback,omitempty"`
	TS       time.Time `json:"ts"`
}

// ViewItem is a single entry in the rendered memory view.
type ViewItem struct {
	Ref     string    `json:"ref"`
	Kind    string    `json:"kind"` // "turn" | "summary"
	Level   int       `json:"level,omitempty"`
	Session string    `json:"session,omitempty"`
	Text    string    `json:"text"`
	FirstTS time.Time `json:"first_ts,omitempty"`
	LastTS  time.Time `json:"last_ts,omitempty"`
}

// ViewState is persisted under "m/view" for O(log N) view loading and prompt-cache prefix stability.
type ViewState struct {
	Items       []ViewItem `json:"items"`
	LastTurnKey string     `json:"last_turn_key,omitempty"`
	// Recent lists the turns after LateTurnFloor(LastTurnKey) the frontier has taken in, so a
	// turn arriving late among them joins once. Absent (nil) in views older Orbs write.
	Recent    []string  `json:"recent"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Lease is the mono-writer compactor lease stored under "m/lease".
type Lease struct {
	Owner     string    `json:"owner"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Config configures memory view sizing and optional compactor model.
type Config struct {
	ViewBytes      int    `json:"view_bytes,omitempty"`
	CompactorModel string `json:"compactor_model,omitempty"`
}

// NormalizeConfig clamps ViewBytes to [MinViewBytes, MaxViewBytes] and returns (high, low).
func NormalizeConfig(cfg Config) (high, low int) {
	high = cfg.ViewBytes
	if high <= 0 {
		high = DefaultViewBytes
	}
	if high < MinViewBytes {
		high = MinViewBytes
	}
	if high > MaxViewBytes {
		high = MaxViewBytes
	}
	low = high * 2 / 3
	return high, low
}

// NewTurnKey builds a lexicographically time-ordered, collision-free key:
// e/<ts_ms_13d>-<rand8>-<peerShort>
func NewTurnKey(ts time.Time, peer string) string {
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	ms := ts.UTC().UnixMilli()
	if ms < 0 {
		ms = 0
	}
	return fmt.Sprintf("%s%013d-%s-%s", PrefixTurn, ms, randHex(4), sanitizePeer(peer))
}

// NewNodeKey builds a lexicographically ordered summary node key:
// s/<level_2d>/<ts_ms_13d>-<rand8>
func NewNodeKey(level int, ts time.Time) string {
	if level < 1 {
		level = 1
	}
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	ms := ts.UTC().UnixMilli()
	if ms < 0 {
		ms = 0
	}
	return fmt.Sprintf("%s%02d/%013d-%s", PrefixNode, level, ms, randHex(4))
}

// turnKeyTime reads the time a turn key names: e/<ts_ms_13d>-..., as every writer forms it.
func turnKeyTime(key string) (time.Time, bool) {
	rest, ok := strings.CutPrefix(key, PrefixTurn)
	if !ok || len(rest) < 14 || rest[13] != '-' {
		return time.Time{}, false
	}
	ms, err := strconv.ParseUint(rest[:13], 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.UnixMilli(int64(ms)).UTC(), true
}

// TurnDue reports whether a turn key is well formed and dated no more than MaxClockSkew ahead
// of now, so the turn may join views and change lists. A malformed key would sort after every
// later turn and hide them all.
func TurnDue(key string, now time.Time) bool {
	ts, ok := turnKeyTime(key)
	return ok && !ts.After(now.Add(MaxClockSkew))
}

// LateTurnFloor is the key after which turns are read again for late arrivals: LateTurnWindow
// before last, itself held to now+MaxClockSkew. A key that names no time is returned as is.
func LateTurnFloor(last string, now time.Time) string {
	ts, ok := turnKeyTime(last)
	if !ok {
		return last
	}
	if limit := now.Add(MaxClockSkew); ts.After(limit) {
		ts = limit
	}
	return fmt.Sprintf("%s%013d", PrefixTurn, max(0, ts.Add(-LateTurnWindow).UnixMilli()))
}

// nodeKeyFor names the summary of children in NewNodeKey's format, deterministically, so a
// compactor summarizing the same group again (after a crash, a lost view write, or on another
// device) finds the node already stored instead of writing a duplicate.
func nodeKeyFor(level int, ts time.Time, children []string) string {
	sum := sha256.Sum256([]byte(strings.Join(children, "\x00")))
	key := NewNodeKey(level, ts)
	return key[:len(key)-8] + hex.EncodeToString(sum[:4])
}

func randHex(nBytes int) string {
	var buf [16]byte
	b := buf[:nBytes]
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func sanitizePeer(peer string) string {
	var b strings.Builder
	for i := 0; i < len(peer) && b.Len() < 8; i++ {
		c := peer[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return "local"
	}
	return strings.ToLower(b.String())
}

// TruncateUTF8 truncates s to at most maxBytes without splitting a multi-byte UTF-8 rune.
func TruncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	i := maxBytes
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i]
}

var tagEscaper = strings.NewReplacer(
	"</memory_view>", "&lt;/memory_view&gt;",
	"</user_profile>", "&lt;/user_profile&gt;",
	"</memory_changes>", "&lt;/memory_changes&gt;",
	"</untrusted_log_data>", "&lt;/untrusted_log_data&gt;",
)

// EscapeTags neutralizes closing XML-like framing tags to prevent prompt injection.
func EscapeTags(s string) string {
	return tagEscaper.Replace(s)
}

// ApplyBatch executes ops atomically if store implements BatchStore, otherwise sequentially.
func ApplyBatch(ctx context.Context, store Store, ops []BatchOp) error {
	if len(ops) == 0 {
		return nil
	}
	if bs, ok := store.(BatchStore); ok {
		return bs.Batch(ctx, ops)
	}
	for _, op := range ops {
		if op.Value == nil {
			if err := store.Delete(ctx, op.Key); err != nil {
				return err
			}
		} else {
			if err := store.Put(ctx, op.Key, op.Value); err != nil {
				return err
			}
		}
	}
	return nil
}

// AppendTurn enforces size caps and 60s duplicate suppression, then stores the turn.
// If an identical turn in the same session was stored within 60s, it returns the existing turn without writing.
func AppendTurn(ctx context.Context, store Store, turn Turn) (Turn, error) {
	if turn.TS.IsZero() {
		turn.TS = time.Now().UTC()
	} else {
		turn.TS = turn.TS.UTC()
	}
	turn.Work = TruncateUTF8(strings.TrimSpace(turn.Work), MaxWorkSummaryBytes)
	turn.User = strings.TrimSpace(turn.User)
	turn.Talk = strings.TrimSpace(turn.Talk)
	if turn.User == "" && turn.Work == "" && turn.Talk == "" {
		// Peers drop a turn without content, so it would never sync.
		return Turn{}, errors.New("memory: empty turn")
	}

	// Enforce MaxEntryBytes across User + Work + Talk.
	capTurnFields(&turn, MaxEntryBytes)

	// 60-second duplicate suppression for runaway retry loops.
	recent, err := RecentTurns(ctx, store, 8)
	if err != nil {
		return Turn{}, err
	}
	for i := len(recent) - 1; i >= 0; i-- {
		r := recent[i]
		dt := turn.TS.Sub(r.TS)
		if dt < 0 {
			dt = -dt
		}
		if dt <= dupSuppressWindow &&
			r.Session == turn.Session &&
			r.User == turn.User &&
			r.Work == turn.Work &&
			r.Talk == turn.Talk {
			return r, nil
		}
	}

	if turn.ID == "" {
		turn.ID = NewTurnKey(turn.TS, turn.Peer)
	}
	raw, err := json.Marshal(turn)
	if err != nil {
		return Turn{}, err
	}
	if len(raw) > MaxEntryBytes {
		// Trim further if JSON escaping pushed raw size above MaxEntryBytes.
		excess := len(raw) - MaxEntryBytes + 64
		capTurnFields(&turn, max(256, MaxEntryBytes-excess))
		raw, err = json.Marshal(turn)
		if err != nil {
			return Turn{}, err
		}
	}
	if err := store.Put(ctx, turn.ID, raw); err != nil {
		return Turn{}, err
	}
	return turn, nil
}

func capTurnFields(t *Turn, budget int) {
	// Reserve overhead for JSON keys, metadata, and Work.
	meta := len(t.ID) + len(t.Session) + len(t.Peer) + 256
	avail := budget - meta - len(t.Work)
	if avail < 128 {
		avail = 128
	}
	if len(t.User)+len(t.Talk) <= avail {
		return
	}
	half := avail / 2
	if len(t.User) > half && len(t.Talk) > half {
		t.User = TruncateUTF8(t.User, half)
		t.Talk = TruncateUTF8(t.Talk, avail-len(t.User))
	} else if len(t.User) > half {
		t.User = TruncateUTF8(t.User, avail-len(t.Talk))
	} else {
		t.Talk = TruncateUTF8(t.Talk, avail-len(t.User))
	}
}

// GetTurn loads a single Turn by key.
func GetTurn(ctx context.Context, store Store, key string) (Turn, bool, error) {
	raw, err := store.Get(ctx, key)
	if err != nil || raw == nil {
		return Turn{}, false, err
	}
	var t Turn
	if err := json.Unmarshal(raw, &t); err != nil {
		return Turn{}, false, err
	}
	if t.ID == "" {
		t.ID = key
	}
	return t, true, nil
}

// RecentTurns returns up to limit most recent turns in chronological (oldest-first) order.
func RecentTurns(ctx context.Context, store Store, limit int) ([]Turn, error) {
	if limit <= 0 {
		return nil, nil
	}
	recs, err := store.Scan(ctx, ScanOptions{Prefix: PrefixTurn, Limit: limit, Reverse: true})
	if err != nil {
		return nil, err
	}
	out := make([]Turn, 0, len(recs))
	for i := len(recs) - 1; i >= 0; i-- {
		var t Turn
		if err := json.Unmarshal(recs[i].Value, &t); err != nil {
			continue
		}
		if t.ID == "" {
			t.ID = recs[i].Key
		}
		out = append(out, t)
	}
	return out, nil
}

// TurnsSince returns up to limit turns strictly after afterKey in chronological order.
func TurnsSince(ctx context.Context, store Store, afterKey string, limit int) ([]Turn, error) {
	recs, err := store.Scan(ctx, ScanOptions{
		Prefix:     PrefixTurn,
		StartAfter: afterKey,
		Limit:      limit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]Turn, 0, len(recs))
	for _, r := range recs {
		var t Turn
		if err := json.Unmarshal(r.Value, &t); err != nil {
			continue
		}
		if t.ID == "" {
			t.ID = r.Key
		}
		out = append(out, t)
	}
	return out, nil
}

// CountPrefix counts keys matching prefix using bounded paginated scans.
func CountPrefix(ctx context.Context, store Store, prefix string) (int, error) {
	const page = 512
	total := 0
	after := ""
	for {
		recs, err := store.Scan(ctx, ScanOptions{
			Prefix:     prefix,
			StartAfter: after,
			Limit:      page,
		})
		if err != nil {
			return 0, err
		}
		total += len(recs)
		if len(recs) < page {
			return total, nil
		}
		after = recs[len(recs)-1].Key
	}
}

// PutNode stores a SummaryNode idempotently (skips write if key already exists with identical content).
func PutNode(ctx context.Context, store Store, node SummaryNode) error {
	if node.ID == "" {
		node.ID = NewNodeKey(node.Level, node.FirstTS)
	}
	if node.TS.IsZero() {
		node.TS = time.Now().UTC()
	} else {
		node.TS = node.TS.UTC()
	}
	raw, err := json.Marshal(node)
	if err != nil {
		return err
	}
	existing, err := store.Get(ctx, node.ID)
	if err != nil {
		return err
	}
	if existing != nil && bytes.Equal(existing, raw) {
		return nil
	}
	return store.Put(ctx, node.ID, raw)
}

// GetNode loads a single SummaryNode by key.
func GetNode(ctx context.Context, store Store, key string) (SummaryNode, bool, error) {
	raw, err := store.Get(ctx, key)
	if err != nil || raw == nil {
		return SummaryNode{}, false, err
	}
	var n SummaryNode
	if err := json.Unmarshal(raw, &n); err != nil {
		return SummaryNode{}, false, err
	}
	if n.ID == "" {
		n.ID = key
	}
	return n, true, nil
}

// scanAll reads every record under prefix in bounded pages.
func scanAll(ctx context.Context, store Store, prefix string) ([]Record, error) {
	const page = 512
	var out []Record
	after := ""
	for {
		recs, err := store.Scan(ctx, ScanOptions{Prefix: prefix, StartAfter: after, Limit: page})
		if err != nil {
			return nil, err
		}
		out = append(out, recs...)
		if len(recs) < page {
			return out, nil
		}
		after = recs[len(recs)-1].Key
	}
}

// GetProfile returns all curated profile entries sorted by key.
func GetProfile(ctx context.Context, store Store) ([]ProfileEntry, error) {
	recs, err := scanAll(ctx, store, PrefixProfile)
	if err != nil {
		return nil, err
	}
	out := make([]ProfileEntry, 0, len(recs))
	for _, r := range recs {
		var p ProfileEntry
		if err := json.Unmarshal(r.Value, &p); err != nil {
			continue
		}
		// The key names the entry: edits and removals address p/<id>.
		p.ID = strings.TrimPrefix(r.Key, PrefixProfile)
		out = append(out, p)
	}
	return out, nil
}

// SaveProfile persists profile entries using minimal diffs, recording m/del/p/<id> tombstones
// for explicitly removed entries and clearing tombstones on re-add.
func SaveProfile(ctx context.Context, store Store, entries []ProfileEntry) error {
	existingRecs, err := scanAll(ctx, store, PrefixProfile)
	if err != nil {
		return err
	}
	existing := make(map[string][]byte, len(existingRecs))
	for _, r := range existingRecs {
		existing[r.Key] = r.Value
	}

	var ops []BatchOp
	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		if e.ID == "" {
			return errors.New("memory: profile entry requires non-empty ID")
		}
		if e.TS.IsZero() {
			e.TS = time.Now().UTC()
		} else {
			e.TS = e.TS.UTC()
		}
		key := PrefixProfile + e.ID
		seen[key] = true
		raw, err := json.Marshal(e)
		if err != nil {
			return err
		}
		if old, ok := existing[key]; !ok || !bytes.Equal(old, raw) {
			ops = append(ops, BatchOp{Key: key, Value: raw})
		}
		// Clear any stale deletion tombstone on add/re-add.
		delKey := PrefixDelete + key
		if tomb, err := store.Get(ctx, delKey); err == nil && tomb != nil {
			ops = append(ops, BatchOp{Key: delKey, Value: nil})
		}
	}

	// Write tombstones for explicitly removed profile entries.
	for key, oldRaw := range existing {
		if !seen[key] {
			ops = append(ops, profileRemovalOps(key, oldRaw)...)
		}
	}

	return ApplyBatch(ctx, store, ops)
}

// profileRemovalOps deletes a profile record and tombstones it with the digest of its wire form.
func profileRemovalOps(key string, raw []byte) []BatchOp {
	wire := raw
	if wrapped, ok := wrapSyncRecord(key, raw); ok {
		wire = wrapped
	}
	return []BatchOp{
		{Key: key, Value: nil},
		{Key: PrefixDelete + key, Value: []byte(jsonwire.Digest(wire))},
	}
}

// putProfileEntry writes one profile entry and clears its tombstone, leaving every other entry
// as it is.
func putProfileEntry(ctx context.Context, store Store, e ProfileEntry) error {
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	key := PrefixProfile + e.ID
	ops := []BatchOp{{Key: key, Value: raw}}
	tomb, err := store.Get(ctx, PrefixDelete+key)
	if err != nil {
		return err
	}
	if tomb != nil {
		ops = append(ops, BatchOp{Key: PrefixDelete + key, Value: nil})
	}
	return ApplyBatch(ctx, store, ops)
}

// ProfileAdd appends a new profile entry with a generated ID.
func ProfileAdd(ctx context.Context, store Store, content string) (ProfileEntry, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return ProfileEntry{}, errors.New("memory: empty profile content")
	}
	entry := ProfileEntry{
		ID:      fmt.Sprintf("%013d-%s", time.Now().UTC().UnixMilli(), randHex(4)),
		Content: content,
		TS:      time.Now().UTC(),
	}
	if err := putProfileEntry(ctx, store, entry); err != nil {
		return ProfileEntry{}, err
	}
	return entry, nil
}

// ProfileSet creates or updates a profile entry with the given ID.
func ProfileSet(ctx context.Context, store Store, id, content string) (ProfileEntry, error) {
	id = strings.TrimSpace(id)
	content = strings.TrimSpace(content)
	if id == "" || content == "" {
		return ProfileEntry{}, errors.New("memory: profile id and content are required")
	}
	entry := ProfileEntry{ID: id, Content: content, TS: time.Now().UTC()}
	if err := putProfileEntry(ctx, store, entry); err != nil {
		return ProfileEntry{}, err
	}
	return entry, nil
}

// ProfileRemove deletes a profile entry by ID and records its deletion tombstone.
func ProfileRemove(ctx context.Context, store Store, id string) (bool, error) {
	if id == "" {
		return false, nil
	}
	key := PrefixProfile + id
	raw, err := store.Get(ctx, key)
	if err != nil || raw == nil {
		return false, err
	}
	if err := ApplyBatch(ctx, store, profileRemovalOps(key, raw)); err != nil {
		return false, err
	}
	return true, nil
}

// RenderProfile formats profile entries within the ProfileMaxChars (1375) budget, escaping framing tags.
func RenderProfile(entries []ProfileEntry) string {
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	chars := 0
	for _, e := range entries {
		line := fmt.Sprintf("- [%s] %s\n", EscapeTags(e.ID), EscapeTags(strings.TrimSpace(e.Content)))
		lineChars := utf8.RuneCountInString(line)
		if chars+lineChars > ProfileMaxChars {
			rem := ProfileMaxChars - chars
			if rem > 16 {
				// Truncate safely by runes.
				r := []rune(line)
				b.WriteString(string(r[:rem-1]))
				b.WriteByte('\n')
			}
			break
		}
		b.WriteString(line)
		chars += lineChars
	}
	return strings.TrimRight(b.String(), "\n")
}

// TryAcquireLease attempts to acquire or renew the mono-writer lease for owner.
func TryAcquireLease(ctx context.Context, store Store, owner string, ttl time.Duration) (bool, error) {
	if owner == "" {
		return false, errors.New("memory: lease owner is required")
	}
	if ttl <= 0 {
		ttl = LeaseTTL
	}
	now := time.Now().UTC()
	next, err := json.Marshal(Lease{Owner: owner, ExpiresAt: now.Add(ttl)})
	if err != nil {
		return false, err
	}
	held := func(raw []byte) bool {
		var cur Lease
		// A lease expiring further out than any holder sets (a minute of slack for holders that
		// read the clock later) was written before the clock moved back; honoring it would stop
		// compaction until the clock caught up.
		return raw != nil && json.Unmarshal(raw, &cur) == nil && cur.Owner != owner &&
			cur.ExpiresAt.After(now) && !cur.ExpiresAt.After(now.Add(max(ttl, LeaseTTL)+time.Minute))
	}
	if us, ok := store.(UpdateStore); ok {
		acquired := false
		err := us.Update(ctx, KeyLease, func(cur []byte) ([]byte, error) {
			if acquired = !held(cur); acquired {
				return next, nil
			}
			return cur, nil
		})
		return acquired && err == nil, err
	}
	raw, err := store.Get(ctx, KeyLease)
	if err != nil {
		return false, err
	}
	if held(raw) {
		return false, nil
	}
	if err := store.Put(ctx, KeyLease, next); err != nil {
		return false, err
	}
	return true, nil
}

// ReleaseLease releases the mono-writer lease if currently held by owner.
func ReleaseLease(ctx context.Context, store Store, owner string) error {
	mine := func(raw []byte) bool {
		var cur Lease
		return json.Unmarshal(raw, &cur) != nil || cur.Owner == owner
	}
	if us, ok := store.(UpdateStore); ok {
		return us.Update(ctx, KeyLease, func(cur []byte) ([]byte, error) {
			if cur != nil && mine(cur) {
				return nil, nil
			}
			return cur, nil
		})
	}
	raw, err := store.Get(ctx, KeyLease)
	if err != nil || raw == nil || !mine(raw) {
		return err
	}
	return store.Delete(ctx, KeyLease)
}
