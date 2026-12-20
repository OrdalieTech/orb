package daemon

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	stdpath "path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/mitosis/protocol"
	"github.com/OrdalieTech/orb/plugins/files"
)

const (
	fsReadMaxBytes  = protocol.MaxFrame / 2 // 8 MiB
	fsWriteMaxBytes = 4 << 20               // 4 MiB
)

type fsEntry struct {
	Name    string `json:"name"`
	Dir     bool   `json:"dir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
	Git     bool   `json:"git,omitempty"`
}

func expandHostPath(raw string) (string, error) {
	if raw == "" {
		return "", mitosis.Fail("invalid_params")
	}
	if raw == "~" || strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, "~\\") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if raw == "~" {
			raw = home
		} else {
			raw = filepath.Join(home, raw[2:])
		}
	}
	if !filepath.IsAbs(raw) {
		return "", mitosis.Fail("invalid_params")
	}
	return filepath.Clean(raw), nil
}

func (s *Service) notifyFiles() {
	if s.Peers != nil && s.Mitosis != nil {
		s.Mitosis.Notify()
	}
}

func (s *Service) hostFS(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	switch method {
	case "host.fs.list":
		return s.hostFSList(ctx, params)
	case "host.fs.find":
		return s.hostFSFind(ctx, params)
	case "host.fs.read":
		return s.hostFSRead(ctx, params)
	case "host.fs.write":
		return s.hostFSWrite(ctx, params)
	case "host.fs.delete":
		return s.hostFSDelete(ctx, params)
	default:
		return nil, mitosis.Fail("method_not_found")
	}
}

func (s *Service) hostFSList(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
	var q struct {
		Path  string `json:"path,omitempty"`
		Scope string `json:"scope,omitempty"`
	}
	if err := protocol.Decode(params, &q); err != nil {
		return nil, err
	}
	if q.Scope == "shared" {
		if s.files == nil {
			return nil, mitosis.Fail("unavailable")
		}
		prefix := strings.TrimSuffix(q.Path, "/")
		if prefix != "" {
			var err error
			prefix, err = files.CleanPath(prefix)
			if err != nil {
				return nil, mitosis.Fail("invalid_params")
			}
		}
		all, err := s.files.ListFiles(ctx)
		if err != nil {
			return nil, err
		}
		dirs := map[string]int64{}
		var outEntries []fsEntry
		for _, e := range all {
			var rest string
			if prefix == "" {
				rest = e.Path
			} else if strings.HasPrefix(e.Path, prefix+"/") {
				rest = strings.TrimPrefix(e.Path, prefix+"/")
			} else {
				continue
			}
			if idx := strings.IndexByte(rest, '/'); idx >= 0 {
				name := rest[:idx]
				if e.ModTime > dirs[name] {
					dirs[name] = e.ModTime
				}
			} else {
				outEntries = append(outEntries, fsEntry{
					Name:    rest,
					Dir:     false,
					Size:    int64(len(e.Data)),
					ModTime: e.ModTime,
				})
			}
		}
		for name, mod := range dirs {
			outEntries = append(outEntries, fsEntry{
				Name:    name,
				Dir:     true,
				ModTime: mod,
			})
		}
		sortFSEntries(outEntries)
		parent := ""
		if prefix != "" {
			if d := stdpath.Dir(prefix); d != "." {
				parent = d
			}
		}
		if outEntries == nil {
			outEntries = []fsEntry{}
		}
		return mitosis.JSON(struct {
			Path    string    `json:"path"`
			Parent  string    `json:"parent,omitempty"`
			Entries []fsEntry `json:"entries"`
		}{Path: prefix, Parent: parent, Entries: outEntries}), nil
	}

	dir, err := expandHostPath(cmp.Or(q.Path, "~"))
	if err != nil {
		return nil, err
	}
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		return nil, mitosis.Fail("not_found")
	}
	outEntries := make([]fsEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if name == ".git" {
			continue
		}
		full := filepath.Join(dir, name)
		info, err := os.Stat(full)
		if err != nil {
			continue
		}
		isDir := info.IsDir()
		isGit := false
		if isDir {
			_, gErr := os.Stat(filepath.Join(full, ".git"))
			isGit = gErr == nil
		}
		size := info.Size()
		if isDir {
			size = 0
		}
		outEntries = append(outEntries, fsEntry{
			Name:    name,
			Dir:     isDir,
			Size:    size,
			ModTime: info.ModTime().UnixMilli(),
			Git:     isGit,
		})
	}
	sortFSEntries(outEntries)
	parent := ""
	if p := filepath.Dir(dir); p != dir {
		parent = p
	}
	return mitosis.JSON(struct {
		Path    string    `json:"path"`
		Parent  string    `json:"parent,omitempty"`
		Entries []fsEntry `json:"entries"`
	}{Path: dir, Parent: parent, Entries: outEntries}), nil
}

func sortFSEntries(entries []fsEntry) {
	slices.SortFunc(entries, func(a, b fsEntry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return cmp.Or(
			cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
			cmp.Compare(a.Name, b.Name),
		)
	})
}

func (s *Service) hostFSRead(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
	var q struct {
		Path  string `json:"path"`
		Scope string `json:"scope,omitempty"`
	}
	if err := protocol.Decode(params, &q); err != nil {
		return nil, err
	}
	if q.Scope == "shared" {
		if s.files == nil {
			return nil, mitosis.Fail("unavailable")
		}
		entry, found, err := s.files.ReadFile(ctx, q.Path)
		if err != nil {
			return nil, mitosis.Fail("invalid_params")
		}
		if !found {
			return nil, mitosis.Fail("not_found")
		}
		return encodeFSRead(entry.Path, stdpath.Base(entry.Path), entry.Data, entry.ModTime), nil
	}

	target, err := expandHostPath(q.Path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(target)
	if err != nil {
		return nil, mitosis.Fail("not_found")
	}
	if !info.Mode().IsRegular() {
		return nil, mitosis.Fail("invalid_params")
	}
	if info.Size() > fsReadMaxBytes {
		return nil, mitosis.Fail("resource_exhausted")
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return nil, err
	}
	return encodeFSRead(target, filepath.Base(target), data, info.ModTime().UnixMilli()), nil
}

func encodeFSRead(p, name string, data []byte, modMs int64) json.RawMessage {
	binary := files.IsBinary(data)
	mimeType := files.DetectMIME(p, data)
	var content string
	if binary {
		content = base64.StdEncoding.EncodeToString(data)
	} else {
		content = string(data)
	}
	return mitosis.JSON(struct {
		Path    string `json:"path"`
		Name    string `json:"name"`
		Size    int64  `json:"size"`
		ModTime int64  `json:"mod_time"`
		Binary  bool   `json:"binary"`
		MIME    string `json:"mime"`
		Content string `json:"content"`
	}{
		Path:    p,
		Name:    name,
		Size:    int64(len(data)),
		ModTime: modMs,
		Binary:  binary,
		MIME:    mimeType,
		Content: content,
	})
}

func (s *Service) hostFSWrite(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
	var q struct {
		Path            string `json:"path"`
		Scope           string `json:"scope,omitempty"`
		Content         string `json:"content"`
		Binary          bool   `json:"binary,omitempty"`
		ExpectedModTime int64  `json:"expected_mod_time,omitempty"`
	}
	if err := protocol.Decode(params, &q); err != nil {
		return nil, err
	}
	var data []byte
	if q.Binary {
		var err error
		data, err = base64.StdEncoding.DecodeString(q.Content)
		if err != nil {
			return nil, mitosis.Fail("invalid_params")
		}
	} else {
		data = []byte(q.Content)
	}
	if len(data) > fsWriteMaxBytes {
		return nil, mitosis.Fail("resource_exhausted")
	}

	if q.Scope == "shared" {
		if s.files == nil {
			return nil, mitosis.Fail("unavailable")
		}
		if q.ExpectedModTime > 0 {
			existing, found, err := s.files.ReadFile(ctx, q.Path)
			if err != nil {
				return nil, mitosis.Fail("invalid_params")
			}
			if found && existing.ModTime != q.ExpectedModTime {
				return nil, mitosis.Fail("conflict")
			}
		}
		entry, err := s.files.WriteFile(ctx, q.Path, data, 0)
		if err != nil {
			if errors.Is(err, files.ErrInvalidPath) {
				return nil, mitosis.Fail("invalid_params")
			}
			if errors.Is(err, files.ErrTooLarge) || errors.Is(err, files.ErrTooMany) {
				return nil, mitosis.Fail("resource_exhausted")
			}
			return nil, err
		}
		s.notifyFiles()
		return mitosis.JSON(struct {
			Path    string `json:"path"`
			Size    int64  `json:"size"`
			ModTime int64  `json:"mod_time"`
		}{Path: entry.Path, Size: int64(len(entry.Data)), ModTime: entry.ModTime}), nil
	}

	target, err := expandHostPath(q.Path)
	if err != nil {
		return nil, err
	}
	perm := os.FileMode(0o644)
	if info, err := os.Stat(target); err == nil {
		if !info.Mode().IsRegular() {
			return nil, mitosis.Fail("invalid_params")
		}
		if q.ExpectedModTime > 0 && info.ModTime().UnixMilli() != q.ExpectedModTime {
			return nil, mitosis.Fail("conflict")
		}
		perm = info.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	dir := filepath.Dir(target)
	// A new file may name folders that do not exist yet (`notes/q1/plan.md`): make them, as
	// writing the file there could only fail otherwise.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(dir, ".orb-fs-tmp-*")
	if err != nil {
		return nil, err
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
		return nil, err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return nil, err
	}
	ok = true

	info, err := os.Stat(target)
	if err != nil {
		return nil, err
	}
	return mitosis.JSON(struct {
		Path    string `json:"path"`
		Size    int64  `json:"size"`
		ModTime int64  `json:"mod_time"`
	}{Path: target, Size: int64(len(data)), ModTime: info.ModTime().UnixMilli()}), nil
}

func (s *Service) hostFSDelete(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
	var q struct {
		Path  string `json:"path"`
		Scope string `json:"scope,omitempty"`
	}
	if err := protocol.Decode(params, &q); err != nil {
		return nil, err
	}
	if q.Scope != "shared" {
		return nil, mitosis.Fail("unauthorized")
	}
	if s.files == nil {
		return nil, mitosis.Fail("unavailable")
	}
	if err := s.files.DeleteFile(ctx, q.Path); err != nil {
		if errors.Is(err, files.ErrInvalidPath) {
			return nil, mitosis.Fail("invalid_params")
		}
		return nil, err
	}
	s.notifyFiles()
	return mitosis.JSON(struct {
		Path    string `json:"path"`
		Deleted bool   `json:"deleted"`
	}{Path: q.Path, Deleted: true}), nil
}

const (
	fsFindDefaultLimit = 40
	fsFindMaxLimit     = 100
	fsFindMaxDepth     = 6
	fsFindMaxDirs      = 2500
	fsFindMaxFiles     = 20000
)

var fsFindSkipNames = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	"target":       true,
	".gradle":      true,
	".tools":       true,
	"__pycache__":  true,
	".venv":        true,
	".cache":       true,
	"vendor":       true,
	".next":        true,
	".nuxt":        true,
	".DS_Store":    true,
}

type fsFindMatch struct {
	Path    string `json:"path"`
	Rel     string `json:"rel"`
	Name    string `json:"name"`
	Dir     bool   `json:"dir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
}

type scoredFSMatch struct {
	match fsFindMatch
	score int
}

func scoreFSMatch(name, rel, lq string) (int, bool) {
	if lq == "" {
		return 0, true
	}
	lname := strings.ToLower(name)
	lrel := strings.ToLower(rel)
	if lname == lq {
		return 10000 - len(lrel), true
	}
	if strings.HasPrefix(lname, lq) {
		return 8000 - len(lname)*4 - len(lrel), true
	}
	if idx := strings.Index(lname, lq); idx >= 0 {
		return 6000 - idx*10 - len(lname)*2 - len(lrel), true
	}
	if idx := strings.Index(lrel, lq); idx >= 0 {
		return 4000 - idx*5 - len(lrel), true
	}
	// Ordered subsequence match on relative path.
	qi := 0
	first := -1
	last := -1
	consecutive := 0
	boundary := 0
	for i := 0; i < len(lrel) && qi < len(lq); i++ {
		if lrel[i] == lq[qi] {
			if first < 0 {
				first = i
			}
			if last >= 0 && i == last+1 {
				consecutive++
			}
			if i == 0 || lrel[i-1] == '/' || lrel[i-1] == '.' || lrel[i-1] == '-' || lrel[i-1] == '_' {
				boundary++
			}
			last = i
			qi++
		}
	}
	if qi < len(lq) {
		return 0, false
	}
	span := last - first
	return 2000 + consecutive*20 + boundary*15 - span*2 - len(lrel), true
}

func finalizeFSFindMatches(scored []scoredFSMatch, query string, limit int) []fsFindMatch {
	if query == "" {
		slices.SortFunc(scored, func(a, b scoredFSMatch) int {
			return cmp.Or(
				cmp.Compare(b.match.ModTime, a.match.ModTime),
				cmp.Compare(strings.ToLower(a.match.Name), strings.ToLower(b.match.Name)),
				cmp.Compare(a.match.Rel, b.match.Rel),
			)
		})
	} else {
		slices.SortFunc(scored, func(a, b scoredFSMatch) int {
			return cmp.Or(
				cmp.Compare(b.score, a.score),
				cmp.Compare(b.match.ModTime, a.match.ModTime),
				cmp.Compare(a.match.Rel, b.match.Rel),
			)
		})
	}
	if len(scored) > limit {
		scored = scored[:limit]
	}
	out := make([]fsFindMatch, len(scored))
	for i, s := range scored {
		out[i] = s.match
	}
	return out
}

func (s *Service) hostFSFind(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
	var q struct {
		Root  string `json:"root,omitempty"`
		Query string `json:"query,omitempty"`
		Scope string `json:"scope,omitempty"`
		Limit int    `json:"limit,omitempty"`
	}
	if err := protocol.Decode(params, &q); err != nil {
		return nil, err
	}
	limit := q.Limit
	if limit <= 0 {
		limit = fsFindDefaultLimit
	}
	if limit > fsFindMaxLimit {
		limit = fsFindMaxLimit
	}
	lq := strings.ToLower(strings.TrimSpace(q.Query))

	if q.Scope == "shared" {
		if s.files == nil {
			return nil, mitosis.Fail("unavailable")
		}
		prefix := strings.TrimSuffix(q.Root, "/")
		if prefix != "" {
			var err error
			prefix, err = files.CleanPath(prefix)
			if err != nil {
				return nil, mitosis.Fail("invalid_params")
			}
		}
		all, err := s.files.ListFiles(ctx)
		if err != nil {
			return nil, err
		}
		dirs := map[string]int64{}
		var scored []scoredFSMatch
		for _, e := range all {
			var rel string
			if prefix == "" {
				rel = e.Path
			} else if strings.HasPrefix(e.Path, prefix+"/") {
				rel = strings.TrimPrefix(e.Path, prefix+"/")
			} else {
				continue
			}
			// Synthesize ancestor directory entries within rel.
			for d := stdpath.Dir(rel); d != "." && d != ""; d = stdpath.Dir(d) {
				if e.ModTime > dirs[d] {
					dirs[d] = e.ModTime
				}
			}
			name := stdpath.Base(e.Path)
			if sc, ok := scoreFSMatch(name, rel, lq); ok {
				scored = append(scored, scoredFSMatch{
					match: fsFindMatch{
						Path:    e.Path,
						Rel:     rel,
						Name:    name,
						Dir:     false,
						Size:    int64(len(e.Data)),
						ModTime: e.ModTime,
					},
					score: sc,
				})
			}
		}
		for rel, mod := range dirs {
			full := rel
			if prefix != "" {
				full = prefix + "/" + rel
			}
			name := stdpath.Base(rel)
			if sc, ok := scoreFSMatch(name, rel, lq); ok {
				scored = append(scored, scoredFSMatch{
					match: fsFindMatch{
						Path:    full,
						Rel:     rel,
						Name:    name,
						Dir:     true,
						ModTime: mod,
					},
					score: sc,
				})
			}
		}
		return mitosis.JSON(struct {
			Root    string        `json:"root"`
			Matches []fsFindMatch `json:"matches"`
		}{Root: prefix, Matches: finalizeFSFindMatches(scored, lq, limit)}), nil
	}

	root, err := expandHostPath(cmp.Or(q.Root, "~"))
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil, mitosis.Fail("not_found")
	}

	type queueItem struct {
		dir   string
		rel   string
		depth int
	}
	queue := []queueItem{{dir: root, rel: "", depth: 0}}
	dirsVisited := 0
	filesVisited := 0
	var scored []scoredFSMatch

	for len(queue) > 0 {
		if ctx.Err() != nil {
			break
		}
		cur := queue[0]
		queue = queue[1:]
		dirsVisited++

		entries, err := os.ReadDir(cur.dir)
		if err != nil {
			continue
		}
		for _, de := range entries {
			if ctx.Err() != nil {
				break
			}
			name := de.Name()
			if fsFindSkipNames[name] {
				continue
			}
			isDir := de.IsDir()
			if !isDir {
				filesVisited++
				if filesVisited > fsFindMaxFiles {
					break
				}
			}
			full := filepath.Join(cur.dir, name)
			rel := name
			if cur.rel != "" {
				rel = cur.rel + "/" + name
			}
			var size, modTime int64
			if fi, err := de.Info(); err == nil {
				modTime = fi.ModTime().UnixMilli()
				if !isDir {
					size = fi.Size()
				}
			}
			if sc, ok := scoreFSMatch(name, rel, lq); ok {
				scored = append(scored, scoredFSMatch{
					match: fsFindMatch{
						Path:    full,
						Rel:     rel,
						Name:    name,
						Dir:     isDir,
						Size:    size,
						ModTime: modTime,
					},
					score: sc,
				})
			}
			if isDir && cur.depth+1 < fsFindMaxDepth && dirsVisited+len(queue) < fsFindMaxDirs {
				queue = append(queue, queueItem{dir: full, rel: rel, depth: cur.depth + 1})
			}
		}
		if filesVisited > fsFindMaxFiles {
			break
		}
	}

	return mitosis.JSON(struct {
		Root    string        `json:"root"`
		Matches []fsFindMatch `json:"matches"`
	}{Root: root, Matches: finalizeFSFindMatches(scored, lq, limit)}), nil
}
