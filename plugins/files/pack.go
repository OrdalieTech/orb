// Package files implements a decentralized shared file pack for Mitosis sync.
// It is pure portable Go (no os/exec, no os.Getenv, no mitosis import) and builds
// on native, js/wasm, and wasip1/wasm targets.
package files

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/OrdalieTech/orb/internal/jsonwire"
)

const (
	DefaultMaxBytes     int64 = 16 << 20 // 16 MiB
	DefaultMaxFileBytes int64 = 4 << 20  // 4 MiB
	DefaultMaxFiles     int   = 512
)

var (
	ErrInvalidPath = errors.New("files: invalid path")
	ErrTooLarge    = errors.New("files: file or pack exceeds size limit")
	ErrTooMany     = errors.New("files: pack exceeds file count limit")
)

// Config bounds the size and count of files in a Pack.
type Config struct {
	MaxBytes     int64
	MaxFileBytes int64
	MaxFiles     int
}

func (c Config) withDefaults() Config {
	if c.MaxBytes <= 0 {
		c.MaxBytes = DefaultMaxBytes
	}
	if c.MaxFileBytes <= 0 {
		c.MaxFileBytes = DefaultMaxFileBytes
	}
	if c.MaxFiles <= 0 {
		c.MaxFiles = DefaultMaxFiles
	}
	return c
}

// Entry is a single file stored in a Pack.
type Entry struct {
	Path    string
	Data    []byte
	ModTime int64 // Unix milliseconds
}

// Store is the persistence backend for a Pack.
type Store interface {
	Get(ctx context.Context, relPath string) (Entry, bool, error)
	Put(ctx context.Context, entry Entry) error
	Delete(ctx context.Context, relPath string) error
	List(ctx context.Context) ([]Entry, error)
	GetTombstones(ctx context.Context) (map[string]string, error)
	PutTombstones(ctx context.Context, tombstones map[string]string) error
}

// SyncedStore is an optional interface implemented by Stores that record the
// last synced SHA-256 hash per path, distinguishing normal remote updates from
// genuine concurrent local edits.
type SyncedStore interface {
	GetSynced(ctx context.Context) (map[string]string, error)
	PutSynced(ctx context.Context, synced map[string]string) error
}

// wireEntry is the compact JSON wire envelope (v: 1) synced across Mitosis peers.
type wireEntry struct {
	V      int    `json:"v"`
	MIME   string `json:"mime,omitempty"`
	Text   string `json:"text,omitempty"`
	Data   string `json:"data,omitempty"`
	ModMs  int64  `json:"mod_ms,omitempty"`
	SHA256 string `json:"sha256"`
}

// CleanPath validates and normalizes a POSIX relative path for the shared pack.
// It rejects empty paths, leading/trailing slashes, backslashes, "..", ".",
// NUL/control characters, ".orb-pack.json", and ".git".
func CleanPath(p string) (string, error) {
	if p == "" || !utf8.ValidString(p) || strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") || strings.Contains(p, "\\") {
		return "", ErrInvalidPath
	}
	for i := 0; i < len(p); i++ {
		if p[i] < 0x20 || p[i] == 0x7f {
			return "", ErrInvalidPath
		}
	}
	parts := strings.Split(p, "/")
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." || seg == ".git" || seg == ".orb-pack.json" {
			return "", ErrInvalidPath
		}
	}
	return strings.Join(parts, "/"), nil
}

// IsBinary reports whether data should be treated as binary (invalid UTF-8 or contains NUL).
func IsBinary(data []byte) bool {
	return bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data)
}

var extMIME = map[string]string{
	".md":   "text/markdown; charset=utf-8",
	".go":   "text/x-go; charset=utf-8",
	".ts":   "text/typescript; charset=utf-8",
	".tsx":  "text/tsx; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".jsx":  "text/jsx; charset=utf-8",
	".json": "application/json; charset=utf-8",
	".yaml": "text/yaml; charset=utf-8",
	".yml":  "text/yaml; charset=utf-8",
	".toml": "text/toml; charset=utf-8",
	".html": "text/html; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".svg":  "image/svg+xml",
	".txt":  "text/plain; charset=utf-8",
	".sh":   "text/x-shellscript; charset=utf-8",
	".py":   "text/x-python; charset=utf-8",
	".rs":   "text/x-rust; charset=utf-8",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".mp4":  "video/mp4",
	".mov":  "video/quicktime",
	".webm": "video/webm",
	".pdf":  "application/pdf",
}

// DetectMIME returns a MIME type for relPath and data.
func DetectMIME(relPath string, data []byte) string {
	if m, ok := extMIME[strings.ToLower(path.Ext(relPath))]; ok {
		return m
	}
	if len(data) == 0 {
		return "text/plain; charset=utf-8"
	}
	return http.DetectContentType(data)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func encodeWire(e Entry) (json.RawMessage, error) {
	w := wireEntry{
		V:      1,
		MIME:   DetectMIME(e.Path, e.Data),
		ModMs:  e.ModTime,
		SHA256: sha256Hex(e.Data),
	}
	if IsBinary(e.Data) {
		w.Data = base64.StdEncoding.EncodeToString(e.Data)
	} else {
		w.Text = string(e.Data)
	}
	return json.Marshal(w)
}

func decodeWire(raw json.RawMessage) (wireEntry, []byte, error) {
	var w wireEntry
	if err := json.Unmarshal(raw, &w); err != nil {
		return wireEntry{}, nil, err
	}
	if w.V != 1 {
		return wireEntry{}, nil, errors.New("files: unsupported wire version")
	}
	var data []byte
	if w.Data != "" {
		var err error
		data, err = base64.StdEncoding.DecodeString(w.Data)
		if err != nil {
			return wireEntry{}, nil, err
		}
	} else {
		data = []byte(w.Text)
	}
	actual := sha256Hex(data)
	if w.SHA256 != "" && w.SHA256 != actual {
		return wireEntry{}, nil, errors.New("files: sha256 mismatch")
	}
	w.SHA256 = actual
	return w, data, nil
}

func conflictPath(relPath, sha8 string) string {
	dir := path.Dir(relPath)
	base := path.Base(relPath)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if stem == "" {
		stem = base
		ext = ""
	}
	name := stem + ".conflict-" + sha8 + ext
	if dir == "." {
		return name
	}
	return dir + "/" + name
}

// Pack is a conflict-safe shared file pack implementing mitosis.EditableClass
// and mitosis.RemovalClass via structural typing. All operations are serialized
// by mu so concurrent local writes/deletes and background Mitosis MergeShared
// rounds never lose tombstones or synced digests.
type Pack struct {
	mu    sync.Mutex
	store Store
	cfg   Config
}

// New creates a Pack backed by store with cfg (zero fields use defaults).
func New(store Store, cfg Config) *Pack {
	return &Pack{store: store, cfg: cfg.withDefaults()}
}

// Editable marks Pack as a mitosis.EditableClass.
func (*Pack) Editable() {}

// Removed implements mitosis.RemovalClass, returning path -> jsonwire.Digest tombstones.
func (p *Pack) Removed(ctx context.Context) (map[string]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	tombstones, err := p.store.GetTombstones(ctx)
	if err != nil {
		return nil, err
	}
	if len(tombstones) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(tombstones))
	for k, v := range tombstones {
		out[k] = v
	}
	return out, nil
}

// ReadFile reads a single file from the pack.
func (p *Pack) ReadFile(ctx context.Context, relPath string) (Entry, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	clean, err := CleanPath(relPath)
	if err != nil {
		return Entry{}, false, err
	}
	return p.store.Get(ctx, clean)
}

// ListFiles returns all valid files in the pack sorted by path.
func (p *Pack) ListFiles(ctx context.Context) ([]Entry, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.listFilesLocked(ctx)
}

func (p *Pack) listFilesLocked(ctx context.Context) ([]Entry, error) {
	entries, err := p.store.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		clean, err := CleanPath(e.Path)
		if err != nil {
			continue
		}
		e.Path = clean
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b Entry) int { return cmp.Compare(a.Path, b.Path) })
	return out, nil
}

// WriteFile writes a file to the pack, enforcing size and count caps and clearing any tombstone.
func (p *Pack) WriteFile(ctx context.Context, relPath string, data []byte, modMs int64) (Entry, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	clean, err := CleanPath(relPath)
	if err != nil {
		return Entry{}, err
	}
	if int64(len(data)) > p.cfg.MaxFileBytes {
		return Entry{}, ErrTooLarge
	}
	entries, err := p.store.List(ctx)
	if err != nil {
		return Entry{}, err
	}
	var totalBytes int64
	exists := false
	for _, e := range entries {
		if e.Path == clean {
			exists = true
			continue
		}
		totalBytes += int64(len(e.Data))
	}
	if !exists && len(entries) >= p.cfg.MaxFiles {
		return Entry{}, ErrTooMany
	}
	if totalBytes+int64(len(data)) > p.cfg.MaxBytes {
		return Entry{}, ErrTooLarge
	}
	if modMs <= 0 {
		modMs = time.Now().UnixMilli()
	}
	entry := Entry{Path: clean, Data: append([]byte(nil), data...), ModTime: modMs}
	if err := p.store.Put(ctx, entry); err != nil {
		return Entry{}, err
	}
	if tombstones, err := p.store.GetTombstones(ctx); err == nil && len(tombstones) > 0 {
		if _, ok := tombstones[clean]; ok {
			delete(tombstones, clean)
			_ = p.store.PutTombstones(ctx, tombstones)
		}
	}
	return entry, nil
}

// DeleteFile deletes a file from the pack and records a jsonwire.Digest tombstone
// so the deletion propagates across Mitosis peers.
func (p *Pack) DeleteFile(ctx context.Context, relPath string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	clean, err := CleanPath(relPath)
	if err != nil {
		return err
	}
	existing, found, err := p.store.Get(ctx, clean)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	raw, err := encodeWire(existing)
	if err != nil {
		return err
	}
	if err := p.store.Delete(ctx, clean); err != nil {
		return err
	}
	tombstones, err := p.store.GetTombstones(ctx)
	if err != nil {
		return err
	}
	if tombstones == nil {
		tombstones = map[string]string{}
	}
	tombstones[clean] = jsonwire.Digest(raw)
	return p.store.PutTombstones(ctx, tombstones)
}

// Shareable returns the pack's files encoded as wire envelopes, deterministically sorted
// and bounded by MaxBytes, MaxFileBytes, and MaxFiles. Zero writes.
func (p *Pack) Shareable(ctx context.Context) (map[string]json.RawMessage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	entries, err := p.listFilesLocked(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]json.RawMessage, min(len(entries), p.cfg.MaxFiles))
	var totalBytes int64
	for _, e := range entries {
		if len(out) >= p.cfg.MaxFiles {
			break
		}
		if int64(len(e.Data)) > p.cfg.MaxFileBytes {
			continue
		}
		if totalBytes+int64(len(e.Data)) > p.cfg.MaxBytes {
			continue
		}
		raw, err := encodeWire(e)
		if err != nil {
			continue
		}
		out[e.Path] = raw
		totalBytes += int64(len(e.Data))
	}
	return out, nil
}

// MergeShared folds incoming shared files and explicit removals into the local store.
// Identical SHA-256 content performs zero writes. Divergent concurrent edits preserve
// the displaced version as a deterministic idempotent conflict sibling.
func (p *Pack) MergeShared(ctx context.Context, incoming []map[string]json.RawMessage, keepOwn bool, removed []string) ([]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	entries, err := p.store.List(ctx)
	if err != nil {
		return nil, err
	}
	localMap := make(map[string]Entry, len(entries))
	var totalBytes int64
	for _, e := range entries {
		if clean, err := CleanPath(e.Path); err == nil {
			e.Path = clean
			localMap[clean] = e
			totalBytes += int64(len(e.Data))
		}
	}

	tombstones, err := p.store.GetTombstones(ctx)
	if err != nil {
		return nil, err
	}
	tombstonesDirty := false

	var synced map[string]string
	syncedStore, hasSynced := p.store.(SyncedStore)
	if hasSynced {
		if synced, err = syncedStore.GetSynced(ctx); err != nil {
			return nil, err
		}
	}
	if synced == nil {
		synced = map[string]string{}
	}
	syncedDirty := false
	changedSet := map[string]struct{}{}

	dropSet := make(map[string]bool, len(removed))
	for _, r := range removed {
		clean, err := CleanPath(r)
		if err != nil {
			continue
		}
		dropSet[clean] = true
		if cur, ok := localMap[clean]; ok {
			if err := p.store.Delete(ctx, clean); err != nil {
				return nil, err
			}
			totalBytes -= int64(len(cur.Data))
			delete(localMap, clean)
			changedSet[clean] = struct{}{}
		}
		if _, ok := tombstones[clean]; ok {
			delete(tombstones, clean)
			tombstonesDirty = true
		}
		if _, ok := synced[clean]; ok {
			delete(synced, clean)
			syncedDirty = true
		}
	}

	putEntry := func(e Entry, recordSynced bool) (bool, error) {
		prev, exists := localMap[e.Path]
		var nextBytes int64
		if exists {
			nextBytes = totalBytes - int64(len(prev.Data)) + int64(len(e.Data))
		} else {
			if len(localMap) >= p.cfg.MaxFiles {
				return false, nil
			}
			nextBytes = totalBytes + int64(len(e.Data))
		}
		if nextBytes > p.cfg.MaxBytes {
			return false, nil
		}
		if err := p.store.Put(ctx, e); err != nil {
			return false, err
		}
		localMap[e.Path] = e
		totalBytes = nextBytes
		changedSet[e.Path] = struct{}{}
		if _, ok := tombstones[e.Path]; ok {
			delete(tombstones, e.Path)
			tombstonesDirty = true
		}
		if recordSynced {
			h := sha256Hex(e.Data)
			if synced[e.Path] != h {
				synced[e.Path] = h
				syncedDirty = true
			}
		}
		return true, nil
	}

	preserveConflict := func(relPath string, displaced Entry, hash string) error {
		// Never spawn recursive conflict copies of an existing conflict sibling.
		if strings.Contains(path.Base(relPath), ".conflict-") {
			return nil
		}
		cPath := conflictPath(relPath, hash[:8])
		if existing, ok := localMap[cPath]; ok && sha256Hex(existing.Data) == hash {
			return nil // already preserved idempotently
		}
		_, err := putEntry(Entry{
			Path:    cPath,
			Data:    displaced.Data,
			ModTime: displaced.ModTime,
		}, false)
		return err
	}

	// Track files already updated by an earlier batch in this same MergeShared call
	// (e.g. two members handing in divergent edits of the same file in one round).
	updatedInCall := map[string]bool{}

	for _, batch := range incoming {
		keys := make([]string, 0, len(batch))
		for k := range batch {
			keys = append(keys, k)
		}
		slices.Sort(keys)

		for _, k := range keys {
			clean, err := CleanPath(k)
			if err != nil || dropSet[clean] {
				continue
			}
			w, data, err := decodeWire(batch[k])
			if err != nil || int64(len(data)) > p.cfg.MaxFileBytes {
				continue
			}
			inEntry := Entry{Path: clean, Data: data, ModTime: w.ModMs}

			local, exists := localMap[clean]
			if !exists {
				if ok, err := putEntry(inEntry, true); err != nil {
					return nil, err
				} else if ok {
					updatedInCall[clean] = true
				}
				continue
			}

			localHash := sha256Hex(local.Data)
			if localHash == w.SHA256 {
				updatedInCall[clean] = true
				if synced[clean] != localHash {
					synced[clean] = localHash
					syncedDirty = true
				}
				continue // converged: zero file writes
			}

			if keepOwn {
				// Owner folding member hand-ins (EditableClass): mitosis/sync already dropped
				// member edits made over a version the owner changed since. Accept the first
				// hand-in for this path; preserve any second concurrent member's divergent edit
				// in the same call as a conflict sibling.
				if updatedInCall[clean] {
					if err := preserveConflict(clean, inEntry, w.SHA256); err != nil {
						return nil, err
					}
				} else {
					if ok, err := putEntry(inEntry, true); err != nil {
						return nil, err
					} else if ok {
						updatedInCall[clean] = true
					}
				}
			} else {
				// Member taking group's version: if local differs from the last synced hash,
				// this device edited or created the file offline concurrently, so preserve local
				// as a conflict sibling before taking the group's version. A normal remote update
				// (localHash == synced[clean]) updates cleanly with no bogus conflict file.
				if localHash != synced[clean] {
					if err := preserveConflict(clean, local, localHash); err != nil {
						return nil, err
					}
				}
				if ok, err := putEntry(inEntry, true); err != nil {
					return nil, err
				} else if ok {
					updatedInCall[clean] = true
				}
			}
		}
	}

	if tombstonesDirty {
		if err := p.store.PutTombstones(ctx, tombstones); err != nil {
			return nil, err
		}
	}
	if hasSynced && syncedDirty {
		if err := syncedStore.PutSynced(ctx, synced); err != nil {
			return nil, err
		}
	}

	changed := make([]string, 0, len(changedSet))
	for k := range changedSet {
		changed = append(changed, k)
	}
	slices.Sort(changed)
	return changed, nil
}
