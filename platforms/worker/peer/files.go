package peer

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	stdpath "path"
	"slices"
	"strings"

	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/mitosis/protocol"
	"github.com/OrdalieTech/orb/platforms/worker"
	"github.com/OrdalieTech/orb/plugins/files"
)

const fsWriteMaxBytes = 4 << 20 // 4 MiB

type fsEntry struct {
	Name    string `json:"name"`
	Dir     bool   `json:"dir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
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

func hostFSHandler(pack *files.Pack, b *mitosis.Mitosis, instance *worker.Instance) mitosis.Host {
	return func(ctx context.Context, _ mitosis.Principal, method string, params json.RawMessage) (json.RawMessage, error) {
		switch method {
		case "host.launch":
			var q struct {
				SessionID string `json:"session_id,omitempty"`
			}
			if err := protocol.Decode(params, &q); err != nil {
				return nil, err
			}
			if q.SessionID != "" || instance == nil {
				return nil, mitosis.Fail("not_found")
			}
			sess := instance.Session()
			if sess == nil || sess.Manager() == nil || sess.Manager().GetSessionID() == "" {
				return nil, mitosis.Fail("not_found")
			}
			return mitosis.JSON(map[string]string{"session_id": sess.Manager().GetSessionID()}), nil
		case "host.fs.list":
			return hostFSList(ctx, pack, params)
		case "host.fs.find":
			return hostFSFind(ctx, pack, params)
		case "host.fs.read":
			return hostFSRead(ctx, pack, params)
		case "host.fs.write":
			return hostFSWrite(ctx, pack, b, params)
		case "host.fs.delete":
			return hostFSDelete(ctx, pack, b, params)
		default:
			return nil, mitosis.Fail("method_not_found")
		}
	}
}

func hostFSList(ctx context.Context, pack *files.Pack, params json.RawMessage) (json.RawMessage, error) {
	var q struct {
		Path  string `json:"path,omitempty"`
		Scope string `json:"scope,omitempty"`
	}
	if err := protocol.Decode(params, &q); err != nil {
		return nil, err
	}
	if q.Scope != "shared" {
		return nil, mitosis.Fail("unavailable")
	}
	if pack == nil {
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
	all, err := pack.ListFiles(ctx)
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

func hostFSRead(ctx context.Context, pack *files.Pack, params json.RawMessage) (json.RawMessage, error) {
	var q struct {
		Path  string `json:"path"`
		Scope string `json:"scope,omitempty"`
	}
	if err := protocol.Decode(params, &q); err != nil {
		return nil, err
	}
	if q.Scope != "shared" {
		return nil, mitosis.Fail("unavailable")
	}
	if pack == nil {
		return nil, mitosis.Fail("unavailable")
	}
	entry, found, err := pack.ReadFile(ctx, q.Path)
	if err != nil {
		return nil, mitosis.Fail("invalid_params")
	}
	if !found {
		return nil, mitosis.Fail("not_found")
	}
	binary := files.IsBinary(entry.Data)
	mimeType := files.DetectMIME(entry.Path, entry.Data)
	var content string
	if binary {
		content = base64.StdEncoding.EncodeToString(entry.Data)
	} else {
		content = string(entry.Data)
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
		Path:    entry.Path,
		Name:    stdpath.Base(entry.Path),
		Size:    int64(len(entry.Data)),
		ModTime: entry.ModTime,
		Binary:  binary,
		MIME:    mimeType,
		Content: content,
	}), nil
}

func hostFSWrite(ctx context.Context, pack *files.Pack, b *mitosis.Mitosis, params json.RawMessage) (json.RawMessage, error) {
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
	if q.Scope != "shared" {
		return nil, mitosis.Fail("unavailable")
	}
	if pack == nil {
		return nil, mitosis.Fail("unavailable")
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
	if q.ExpectedModTime > 0 {
		existing, found, err := pack.ReadFile(ctx, q.Path)
		if err != nil {
			return nil, mitosis.Fail("invalid_params")
		}
		if found && existing.ModTime != q.ExpectedModTime {
			return nil, mitosis.Fail("conflict")
		}
	}
	entry, err := pack.WriteFile(ctx, q.Path, data, 0)
	if err != nil {
		if errors.Is(err, files.ErrInvalidPath) {
			return nil, mitosis.Fail("invalid_params")
		}
		if errors.Is(err, files.ErrTooLarge) || errors.Is(err, files.ErrTooMany) {
			return nil, mitosis.Fail("resource_exhausted")
		}
		return nil, err
	}
	if b != nil {
		b.Notify()
	}
	return mitosis.JSON(struct {
		Path    string `json:"path"`
		Size    int64  `json:"size"`
		ModTime int64  `json:"mod_time"`
	}{Path: entry.Path, Size: int64(len(entry.Data)), ModTime: entry.ModTime}), nil
}

func hostFSDelete(ctx context.Context, pack *files.Pack, b *mitosis.Mitosis, params json.RawMessage) (json.RawMessage, error) {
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
	if pack == nil {
		return nil, mitosis.Fail("unavailable")
	}
	if err := pack.DeleteFile(ctx, q.Path); err != nil {
		if errors.Is(err, files.ErrInvalidPath) {
			return nil, mitosis.Fail("invalid_params")
		}
		return nil, err
	}
	if b != nil {
		b.Notify()
	}
	return mitosis.JSON(struct {
		Path    string `json:"path"`
		Deleted bool   `json:"deleted"`
	}{Path: q.Path, Deleted: true}), nil
}

const (
	fsFindDefaultLimit = 40
	fsFindMaxLimit     = 100
)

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

func hostFSFind(ctx context.Context, pack *files.Pack, params json.RawMessage) (json.RawMessage, error) {
	var q struct {
		Root  string `json:"root,omitempty"`
		Query string `json:"query,omitempty"`
		Scope string `json:"scope,omitempty"`
		Limit int    `json:"limit,omitempty"`
	}
	if err := protocol.Decode(params, &q); err != nil {
		return nil, err
	}
	if q.Scope != "shared" {
		return nil, mitosis.Fail("unavailable")
	}
	if pack == nil {
		return nil, mitosis.Fail("unavailable")
	}
	limit := q.Limit
	if limit <= 0 {
		limit = fsFindDefaultLimit
	}
	if limit > fsFindMaxLimit {
		limit = fsFindMaxLimit
	}
	lq := strings.ToLower(strings.TrimSpace(q.Query))
	prefix := strings.TrimSuffix(q.Root, "/")
	if prefix != "" {
		var err error
		prefix, err = files.CleanPath(prefix)
		if err != nil {
			return nil, mitosis.Fail("invalid_params")
		}
	}
	all, err := pack.ListFiles(ctx)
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
	if lq == "" {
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
	return mitosis.JSON(struct {
		Root    string        `json:"root"`
		Matches []fsFindMatch `json:"matches"`
	}{Root: prefix, Matches: out}), nil
}
