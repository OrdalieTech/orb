// Package dirstore provides a native filesystem Store for plugins/files.
// Files live directly on disk under a root directory (e.g. ~/.orb/shared/) so
// agents, skills, and editors can read them as normal files.
package dirstore

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/OrdalieTech/orb/plugins/files"
)

const metaFileName = ".orb-pack.json"

type metaDoc struct {
	Version    int               `json:"v"`
	Tombstones map[string]string `json:"tombstones,omitempty"`
	Synced     map[string]string `json:"synced,omitempty"`
}

type cachedFile struct {
	modNano int64
	size    int64
	data    []byte
}

// DirStore stores pack files directly under root with atomic writes and
// symlink-escape protection.
type DirStore struct {
	root      string
	mu        sync.Mutex
	cache     map[string]cachedFile
	diskReads int
	cacheHits int
}

// Open ensures root exists and returns a DirStore rooted at root.
func Open(root string) (*DirStore, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, err
	}
	return &DirStore{root: abs, cache: make(map[string]cachedFile)}, nil
}

// Root returns the absolute root directory path.
func (d *DirStore) Root() string { return d.root }

// resolve safely maps a cleaned POSIX relative path into d.root, rejecting
// any symlink along the path or any escape outside d.root.
func (d *DirStore) resolve(relPath string) (string, error) {
	clean, err := files.CleanPath(relPath)
	if err != nil {
		return "", err
	}
	target := filepath.Join(d.root, filepath.FromSlash(clean))
	rel, err := filepath.Rel(d.root, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", files.ErrInvalidPath
	}
	// Verify no existing path component is a symlink.
	cur := d.root
	for _, seg := range strings.Split(clean, "/") {
		cur = filepath.Join(cur, seg)
		info, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", files.ErrInvalidPath
		}
	}
	return target, nil
}

func (d *DirStore) Get(_ context.Context, relPath string) (files.Entry, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	target, err := d.resolve(relPath)
	if err != nil {
		return files.Entry{}, false, err
	}
	info, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return files.Entry{}, false, nil
	}
	if err != nil {
		return files.Entry{}, false, err
	}
	if !info.Mode().IsRegular() {
		return files.Entry{}, false, nil
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return files.Entry{}, false, err
	}
	return files.Entry{
		Path:    relPath,
		Data:    data,
		ModTime: info.ModTime().UnixMilli(),
	}, true, nil
}

func (d *DirStore) Put(_ context.Context, entry files.Entry) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	target, err := d.resolve(entry.Path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Re-verify after MkdirAll that no symlink was introduced.
	if _, err := d.resolve(entry.Path); err != nil {
		return err
	}
	if err := atomicWriteFile(target, entry.Data, 0o600); err != nil {
		return err
	}
	if entry.ModTime > 0 {
		mt := time.UnixMilli(entry.ModTime)
		_ = os.Chtimes(target, mt, mt)
	}
	if clean, err := files.CleanPath(entry.Path); err == nil {
		delete(d.cache, clean)
	}
	return nil
}

func (d *DirStore) Delete(_ context.Context, relPath string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	target, err := d.resolve(relPath)
	if err != nil {
		return err
	}
	if clean, err := files.CleanPath(relPath); err == nil {
		delete(d.cache, clean)
	}
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Prune empty parent directories up to d.root.
	for dir := filepath.Dir(target); dir != d.root && strings.HasPrefix(dir, d.root+string(filepath.Separator)); dir = filepath.Dir(dir) {
		if err := os.Remove(dir); err != nil {
			break
		}
	}
	return nil
}

func (d *DirStore) List(_ context.Context) ([]files.Entry, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.cache == nil {
		d.cache = make(map[string]cachedFile)
	}
	seen := make(map[string]struct{}, len(d.cache))
	var out []files.Entry
	err := filepath.WalkDir(d.root, func(p string, de fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if p == d.root {
			return nil
		}
		name := de.Name()
		if de.Type()&os.ModeSymlink != 0 {
			if de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if name == ".git" {
			if de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if name == metaFileName || strings.HasPrefix(name, ".orb-tmp-") {
			return nil
		}
		if de.IsDir() {
			return nil
		}
		if !de.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(d.root, p)
		if err != nil {
			return nil
		}
		clean, err := files.CleanPath(filepath.ToSlash(rel))
		if err != nil {
			return nil
		}
		info, err := de.Info()
		if err != nil {
			return nil
		}
		seen[clean] = struct{}{}
		modNano := info.ModTime().UnixNano()
		size := info.Size()
		var data []byte
		if c, ok := d.cache[clean]; ok && c.modNano == modNano && c.size == size {
			d.cacheHits++
			data = slices.Clone(c.data)
		} else {
			raw, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			d.diskReads++
			d.cache[clean] = cachedFile{modNano: modNano, size: size, data: raw}
			data = slices.Clone(raw)
		}
		out = append(out, files.Entry{
			Path:    clean,
			Data:    data,
			ModTime: info.ModTime().UnixMilli(),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	for k := range d.cache {
		if _, ok := seen[k]; !ok {
			delete(d.cache, k)
		}
	}
	return out, nil
}

func (d *DirStore) metaPath() string {
	return filepath.Join(d.root, metaFileName)
}

func (d *DirStore) readMetaLocked() metaDoc {
	raw, err := os.ReadFile(d.metaPath())
	if err != nil {
		return metaDoc{Version: 1, Tombstones: map[string]string{}, Synced: map[string]string{}}
	}
	var m metaDoc
	if err := json.Unmarshal(raw, &m); err != nil {
		return metaDoc{Version: 1, Tombstones: map[string]string{}, Synced: map[string]string{}}
	}
	if m.Version == 0 {
		m.Version = 1
	}
	if m.Tombstones == nil {
		m.Tombstones = map[string]string{}
	}
	if m.Synced == nil {
		m.Synced = map[string]string{}
	}
	return m
}

func (d *DirStore) GetTombstones(_ context.Context) (map[string]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.readMetaLocked().Tombstones, nil
}

func (d *DirStore) PutTombstones(_ context.Context, tombstones map[string]string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	m := d.readMetaLocked()
	m.Tombstones = tombstones
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return atomicWriteFile(d.metaPath(), raw, 0o600)
}

func (d *DirStore) GetSynced(_ context.Context) (map[string]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.readMetaLocked().Synced, nil
}

func (d *DirStore) PutSynced(_ context.Context, synced map[string]string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	m := d.readMetaLocked()
	m.Synced = synced
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return atomicWriteFile(d.metaPath(), raw, 0o600)
}

func atomicWriteFile(target string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".orb-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	ok = true
	return nil
}
