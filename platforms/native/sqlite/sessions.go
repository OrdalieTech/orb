package sqlite

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/engine/harness"
	"github.com/OrdalieTech/orb/internal/uuidv7"
)

type Sessions struct {
	db        *DB
	namespace string
}

func (db *DB) Sessions(namespace string) *Sessions { return &Sessions{db, namespace} }

func (r *Sessions) Create(ctx context.Context, options harness.SessionCreateOptions) (*harness.Session, error) {
	return r.create(ctx, options, nil, "")
}

func (r *Sessions) create(ctx context.Context, options harness.SessionCreateOptions, entries []harness.SessionTreeEntry, parent string) (*harness.Session, error) {
	if !filepath.IsAbs(options.CWD) {
		return nil, errors.New("session workspace must be absolute")
	}
	id := options.ID
	var err error
	if id == "" {
		if id, err = uuidv7.Generate(time.Now()); err != nil {
			return nil, err
		}
	}
	metadata := harness.SessionMetadata{ID: id, CWD: options.CWD, CreatedAt: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), ParentSessionPath: options.ParentSessionPath, Metadata: options.Metadata}
	mem, err := harness.NewInMemorySessionStorage(entries, metadata)
	if err != nil {
		return nil, err
	}
	content, err := harness.MarshalSessionJSONL(mem, options.CWD)
	if err != nil {
		return nil, err
	}
	if metadata, err = r.importJournal(ctx, content, parent, false); err != nil {
		return nil, err
	}
	return r.Open(ctx, metadata)
}

func (r *Sessions) Open(ctx context.Context, metadata harness.SessionMetadata) (*harness.Session, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var header []byte
	var revision, size int64
	if err = tx.QueryRowContext(ctx, "SELECT header,revision,(SELECT coalesce(sum(length(payload)+1),0) FROM entries WHERE namespace=sessions.namespace AND session_id=sessions.id) FROM sessions WHERE namespace=? AND id=?", r.namespace, metadata.ID).Scan(&header, &revision, &size); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT payload FROM entries WHERE namespace=? AND session_id=? ORDER BY seq", r.namespace, metadata.ID)
	if err != nil {
		return nil, err
	}
	// The journal keeps this buffer for the session's life: sized once, filled
	// from the driver's own bytes.
	content := make([]byte, 0, int64(len(header)+1)+size)
	content = append(append(content, header...), '\n')
	for rows.Next() {
		var data sql.RawBytes
		if err = rows.Scan(&data); err != nil {
			_ = rows.Close()
			return nil, err
		}
		content = append(append(content, data...), '\n')
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	storage, err := harness.OpenSessionJournal(content, func(line []byte) error {
		entry, err := harness.ParseSessionTreeEntry(line)
		if err != nil {
			return err
		}
		// SessionStorage serializes callbacks. The SQL revision also fences handles
		// opened by another process; a rejected commit never advances memory.
		tx, err := r.db.begin(context.Background())
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		result, err := tx.Exec(`UPDATE sessions SET revision=revision+1, modified=?, name=CASE WHEN ?='session_info' THEN ? ELSE name END,preview=CASE WHEN preview='' THEN ? ELSE preview END,message_count=message_count+? WHERE namespace=? AND id=? AND revision=?`, time.Now().UTC().Format(time.RFC3339Nano), entry.Type, entry.Name, userPreview(entry.Message), boolInt(entry.Type == "message"), r.namespace, metadata.ID, revision)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed != 1 {
			return fmt.Errorf("%w: %s", session.ErrNotOwner, metadata.ID)
		}
		if _, err = tx.Exec("INSERT INTO entries VALUES(?,?,?,?,?)", r.namespace, metadata.ID, revision+1, entry.ID, bytes.TrimSuffix(line, []byte{'\n'})); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		revision++
		return nil
	})
	if err != nil {
		return nil, err
	}
	return harness.NewSession(storage), nil
}

// Context is what Open(id).Context() gives, read from the journal's end back to the latest
// compaction: showing a long conversation costs what it shows, not its whole history. An entry
// always follows its parent, so one pass finds the path.
func (r *Sessions) Context(ctx context.Context, id string) (harness.SessionContext, error) {
	if _, err := r.CWD(ctx, id); err != nil {
		return harness.SessionContext{}, err
	}
	rows, err := r.db.QueryContext(ctx, "SELECT id,payload FROM entries WHERE namespace=? AND session_id=? ORDER BY seq DESC", r.namespace, id)
	if err != nil {
		return harness.SessionContext{}, err
	}
	defer func() { _ = rows.Close() }()
	var path []harness.SessionTreeEntry
	next, last, first := "", "", true // the entry the path goes on to, and the one a compaction keeps from
	for (first || next != "") && rows.Next() {
		var entryID string
		var data sql.RawBytes
		if err = rows.Scan(&entryID, &data); err != nil {
			return harness.SessionContext{}, err
		}
		if !first && entryID != next {
			continue
		}
		entry, err := harness.ParseSessionTreeEntry(bytes.Clone(data))
		if err != nil {
			return harness.SessionContext{}, err
		}
		if first && entry.Type == "leaf" {
			first, next = false, deref(entry.TargetID)
			continue
		}
		first, next = false, deref(entry.ParentID)
		path = append(path, entry)
		if entryID == last {
			next = ""
		} else if entry.Type == "compaction" {
			if entry.RetainedTail != nil {
				next = ""
			}
			last = entry.FirstKeptEntryID
		}
	}
	if err = rows.Err(); err != nil {
		return harness.SessionContext{}, err
	}
	if next != "" {
		return harness.SessionContext{}, fmt.Errorf("session %s: entry %s not found", id, next)
	}
	slices.Reverse(path)
	return harness.BuildSessionContext(path), nil
}

func deref(id *string) string {
	if id == nil {
		return ""
	}
	return *id
}

// CWD is the folder session id runs in.
func (r *Sessions) CWD(ctx context.Context, id string) (string, error) {
	var cwd string
	err := r.db.QueryRowContext(ctx, "SELECT cwd FROM sessions WHERE namespace=? AND id=?", r.namespace, id).Scan(&cwd)
	return cwd, err
}

// Latest is the stored thread written in last, among those anyone wrote in: sql.ErrNoRows when none.
func (r *Sessions) Latest(ctx context.Context) (id, cwd string, err error) {
	err = r.db.QueryRowContext(ctx, "SELECT id,cwd FROM sessions WHERE namespace=? AND archived=? AND message_count>0 ORDER BY modified DESC,id LIMIT 1", r.namespace, false).Scan(&id, &cwd)
	return id, cwd, err
}

func scanString(rows *sql.Rows) (string, error) {
	var s string
	return s, rows.Scan(&s)
}

func (r *Sessions) List(ctx context.Context, options harness.SessionListOptions) ([]harness.SessionMetadata, error) {
	return queryRows(ctx, r.db,
		`SELECT header FROM sessions WHERE namespace=? AND archived=0 AND (?='' OR cwd=?) ORDER BY modified DESC,id`,
		func(rows *sql.Rows) (harness.SessionMetadata, error) {
			var header []byte
			if err := rows.Scan(&header); err != nil {
				return harness.SessionMetadata{}, err
			}
			journal, err := harness.RehydrateJSONLSession(header, "")
			if err != nil {
				return harness.SessionMetadata{}, err
			}
			return journal.Metadata(), nil
		}, r.namespace, options.CWD, options.CWD)
}

func (r *Sessions) Delete(ctx context.Context, metadata harness.SessionMetadata) error {
	_, err := r.db.exec(ctx, "DELETE FROM sessions WHERE namespace=? AND id=?", r.namespace, metadata.ID)
	return err
}

// emptySession matches a conversation nobody wrote in: no message, no name, no fork.
const emptySession = `message_count=0 AND coalesce(name,'')='' AND NOT EXISTS(SELECT 1 FROM sessions AS child WHERE child.namespace=sessions.namespace AND child.parent_id=sessions.id)`

// EmptyIDs lists empty conversations created before the given time (UTC, the stored format).
func (r *Sessions) EmptyIDs(ctx context.Context, before time.Time) ([]string, error) {
	return queryRows(ctx, r.db, "SELECT id FROM sessions WHERE namespace=? AND created<? AND "+emptySession,
		scanString, r.namespace, before.UTC().Format("2006-01-02T15:04:05.000Z"))
}

// DeleteIfEmpty removes a conversation only while it is still empty.
func (r *Sessions) DeleteIfEmpty(ctx context.Context, id string) error {
	_, err := r.db.exec(ctx, "DELETE FROM sessions WHERE namespace=? AND id=? AND "+emptySession, r.namespace, id)
	return err
}

func (r *Sessions) Fork(ctx context.Context, source harness.SessionMetadata, options harness.SessionForkOptions) (*harness.Session, error) {
	s, err := r.Open(ctx, source)
	if err != nil {
		return nil, err
	}
	entries, err := harness.EntriesToFork(s.Storage(), options.EntryID, options.Position)
	if err != nil {
		return nil, err
	}
	if options.CWD == "" {
		options.CWD = s.Metadata().CWD
	}
	return r.create(ctx, options.SessionCreateOptions, entries, source.ID)
}

var _ harness.SessionRepo = (*Sessions)(nil)

// Import upgrades legacy Pi trees without modifying their source files.
// ErrImportConflict reports a journal whose session ID is stored with other content.
var ErrImportConflict = errors.New("conflicting session import")

func (r *Sessions) Import(ctx context.Context, content []byte) (harness.SessionMetadata, error) {
	lines := bytes.Split(bytes.TrimSpace(content), []byte{'\n'})
	for i, line := range lines {
		if len(bytes.TrimSpace(line)) != 0 && !json.Valid(line) {
			return harness.SessionMetadata{}, fmt.Errorf("invalid session record at line %d", i+1)
		}
	}
	var header struct {
		Type    string
		Version int
	}
	if len(lines) == 0 || json.Unmarshal(lines[0], &header) != nil || header.Type != "session" || header.Version > 3 || header.Version < 0 {
		return harness.SessionMetadata{}, errors.New("unsupported session header")
	}
	if header.Version < 3 {
		records := session.ParseSessionEntries(string(content))
		digest, sequence := sha256.Sum256(content), 0
		if _, err := session.MigrateSessionEntries(records, func() (string, error) {
			sequence++
			id := sha256.Sum256([]byte(fmt.Sprintf("%x:%d", digest, sequence)))
			return fmt.Sprintf("%x", id[:4]), nil
		}); err != nil {
			return harness.SessionMetadata{}, err
		}
		var migrated bytes.Buffer
		for _, record := range records {
			data, err := record.MarshalJSON()
			if err != nil {
				return harness.SessionMetadata{}, err
			}
			migrated.Write(data)
			migrated.WriteByte('\n')
		}
		content = migrated.Bytes()
	}
	return r.importJournal(ctx, content, "", true)
}

func (r *Sessions) importJournal(ctx context.Context, content []byte, parent string, allowIdentical bool) (harness.SessionMetadata, error) {
	s, err := harness.RehydrateJSONLSession(content, "")
	if err != nil {
		return harness.SessionMetadata{}, err
	}
	m, header, entries := s.Metadata(), s.HeaderJSON(), s.Entries()
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if entry.ID == "" || seen[entry.ID] || (entry.ParentID != nil && !seen[*entry.ParentID]) {
			return m, fmt.Errorf("invalid session tree at entry %q", entry.ID)
		}
		seen[entry.ID] = true
	}
	for _, entry := range entries {
		if (entry.TargetID != nil && !seen[*entry.TargetID]) || (entry.FirstKeptEntryID != "" && !seen[entry.FirstKeptEntryID]) {
			return m, fmt.Errorf("missing session reference at entry %q", entry.ID)
		}
	}
	var normalized bytes.Buffer
	normalized.Write(header)
	normalized.WriteByte('\n')
	payloads := make([][]byte, len(entries))
	name, preview, count := "", "", 0
	for i, entry := range entries {
		if entry.Type == "message" {
			count++
			if preview == "" {
				preview = userPreview(entry.Message)
			}
		}
		if payloads[i], err = harness.MarshalSessionTreeEntry(entry); err != nil {
			return m, err
		}
		normalized.Write(payloads[i])
		normalized.WriteByte('\n')
		if entry.Type == "session_info" {
			name = entry.Name
		}
	}
	tx, err := r.db.begin(ctx)
	if err != nil {
		return m, err
	}
	defer func() { _ = tx.Rollback() }()
	var exists int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM sessions WHERE namespace=? AND id=?", r.namespace, m.ID).Scan(&exists); err != nil {
		return m, err
	}
	if exists != 0 {
		if !allowIdentical {
			return m, fmt.Errorf("session already exists: %s", m.ID)
		}
		// Release the write reservation before opening a read snapshot.
		if err = tx.Rollback(); err != nil {
			return m, err
		}
		current, err := r.Open(ctx, m)
		if err != nil {
			return m, err
		}
		data, err := current.Storage().(harness.ByteSessionStorage).Bytes()
		if err != nil {
			return m, err
		}
		if !bytes.Equal(data, normalized.Bytes()) {
			return m, fmt.Errorf("%w: %s", ErrImportConflict, m.ID)
		}
		return m, nil
	}
	modified := m.CreatedAt
	if len(entries) > 0 {
		modified = entries[len(entries)-1].Timestamp
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO sessions(namespace,id,header,cwd,created,modified,name,revision,parent_id,preview,message_count) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, r.namespace, m.ID, header, m.CWD, m.CreatedAt, modified, name, len(entries), parent, preview, count); err != nil {
		return m, err
	}
	for i, entry := range entries {
		if _, err = tx.ExecContext(ctx, "INSERT INTO entries VALUES(?,?,?,?,?)", r.namespace, m.ID, i+1, entry.ID, payloads[i]); err != nil {
			return m, err
		}
	}
	return m, tx.Commit()
}

type CatalogQuery struct {
	CWD, Search, Cursor string
	Limit               int
	Archived            bool
	ExcludeLocalOnly    bool
	IncludeAll          bool
}
type CatalogEntry struct {
	ParentID     string `json:"parent_id,omitempty"`
	Preview      string `json:"preview,omitempty"`
	MessageCount int    `json:"message_count"`
	ID           string `json:"id"`
	CWD          string `json:"cwd"`
	Name         string `json:"name"`
	Created      string `json:"created"`
	Modified     string `json:"modified"`
	Archived     bool   `json:"archived,omitempty"`
	LocalOnly    bool   `json:"local_only,omitempty"`
}
type CatalogPage struct {
	Sessions []CatalogEntry `json:"sessions"`
	Next     string         `json:"next,omitempty"`
}

const catalogColumns = "sessions.id,sessions.cwd,sessions.name,sessions.created,sessions.modified,sessions.preview,sessions.message_count,coalesce(sessions.parent_id,''),sessions.archived,sessions.local_only"

func scanCatalogEntry(rows *sql.Rows) (CatalogEntry, error) {
	var e CatalogEntry
	return e, rows.Scan(&e.ID, &e.CWD, &e.Name, &e.Created, &e.Modified, &e.Preview, &e.MessageCount, &e.ParentID, &e.Archived, &e.LocalOnly)
}

func decodeCatalogCursor(raw, namespace string, q CatalogQuery) (created, id string, err error) {
	var c []string
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || json.Unmarshal(data, &c) != nil || (len(c) != 6 && len(c) != 8) ||
		c[0] == "" || c[1] == "" || c[2] != q.CWD || c[3] != q.Search || c[4] != namespace || c[5] != strconv.FormatBool(q.Archived) ||
		(len(c) == 6 && (q.IncludeAll || q.ExcludeLocalOnly)) ||
		(len(c) == 8 && (c[6] != strconv.FormatBool(q.IncludeAll) || c[7] != strconv.FormatBool(q.ExcludeLocalOnly))) {
		return "", "", errors.New("invalid catalog cursor")
	}
	return c[0], c[1], nil
}

// Catalog pages on immutable creation order so streaming cannot move a row
// across page boundaries. Views can sort received summaries by live activity.
func (r *Sessions) Catalog(ctx context.Context, q CatalogQuery) (CatalogPage, error) {
	result := CatalogPage{Sessions: []CatalogEntry{}}
	if q.Limit == 0 {
		q.Limit = 128
	}
	if q.Limit < 1 || q.Limit > 128 || len(q.Cursor) > 4096 || len(q.Search) > 1024 {
		return result, errors.New("invalid catalog query")
	}
	query := "SELECT " + catalogColumns + " FROM sessions WHERE namespace=?"
	args := []any{r.namespace}
	if !q.IncludeAll {
		query += " AND archived=?"
		args = append(args, q.Archived)
	}
	if q.ExcludeLocalOnly {
		query += " AND local_only=0"
	}
	if q.CWD != "" {
		query += " AND sessions.cwd=?"
		args = append(args, q.CWD)
	}
	if words := strings.Fields(q.Search); len(words) > 0 {
		for i, w := range words {
			words[i] = `"` + strings.ReplaceAll(w, `"`, `""`) + `"*`
		}
		query = strings.Replace(query, "FROM sessions", "FROM session_search CROSS JOIN sessions ON sessions.rowid=session_search.rowid", 1)
		query += " AND session_search MATCH ?"
		args = append(args, strings.Join(words, " AND "))
	}
	if q.Cursor != "" {
		created, id, err := decodeCatalogCursor(q.Cursor, r.namespace, q)
		if err != nil {
			return result, err
		}
		query += " AND (created,id)<(?,?)"
		args = append(args, created, id)
	}
	query += " ORDER BY created DESC,id DESC LIMIT ?"
	args = append(args, q.Limit+1)
	entries, err := queryRows(ctx, r.db, query, scanCatalogEntry, args...)
	if err != nil {
		return result, err
	}
	result.Sessions = entries
	if len(result.Sessions) > q.Limit {
		result.Sessions = result.Sessions[:q.Limit]
		last := result.Sessions[q.Limit-1]
		data, _ := json.Marshal([8]string{last.Created, last.ID, q.CWD, q.Search, r.namespace, strconv.FormatBool(q.Archived), strconv.FormatBool(q.IncludeAll), strconv.FormatBool(q.ExcludeLocalOnly)})
		result.Next = base64.RawURLEncoding.EncodeToString(data)
	}
	return result, nil
}

func (r *Sessions) setSessionFlag(ctx context.Context, id, col string, val bool) error {
	tx, err := r.db.begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, "UPDATE sessions SET "+col+"=? WHERE namespace=? AND id=?", boolInt(val), r.namespace, id)
	if err != nil {
		return err
	}
	changed, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}

// ArchiveSession marks a session as archived or active.
func (r *Sessions) ArchiveSession(ctx context.Context, id string, archived bool) error {
	return r.setSessionFlag(ctx, id, "archived", archived)
}

// SetSessionLocalOnly marks a session as local-only or visible remotely.
func (r *Sessions) SetSessionLocalOnly(ctx context.Context, id string, localOnly bool) error {
	return r.setSessionFlag(ctx, id, "local_only", localOnly)
}

type SessionFilter struct {
	IDs      []string
	CWD      string
	Match    string
	Before   time.Time
	Archived *bool
	Limit    int
}

func resolveSessionIDs(all []CatalogEntry, refs []string) (map[string]bool, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	idSet := make(map[string]bool, len(refs))
	for _, ref := range refs {
		if ref == "" {
			continue
		}
		var exact string
		var prefixes []string
		for _, entry := range all {
			if entry.ID == ref {
				exact = entry.ID
				break
			}
			if strings.HasPrefix(entry.ID, ref) {
				prefixes = append(prefixes, entry.ID)
			}
		}
		switch {
		case exact != "":
			idSet[exact] = true
		case len(prefixes) == 1:
			idSet[prefixes[0]] = true
		case len(prefixes) > 1:
			return nil, fmt.Errorf("ambiguous session ID %q", ref)
		}
	}
	return idSet, nil
}

func matchesSessionFilter(entry CatalogEntry, idSet map[string]bool, cleanCWD, needle string, before time.Time) bool {
	if idSet != nil && !idSet[entry.ID] {
		return false
	}
	if cleanCWD != "" {
		entryCWD := filepath.Clean(entry.CWD)
		prefix := cleanCWD
		if !strings.HasSuffix(prefix, string(filepath.Separator)) {
			prefix += string(filepath.Separator)
		}
		if entryCWD != cleanCWD && !strings.HasPrefix(entryCWD, prefix) {
			return false
		}
	}
	if needle != "" &&
		!strings.Contains(strings.ToLower(entry.ID), needle) &&
		!strings.Contains(strings.ToLower(entry.Name), needle) &&
		!strings.Contains(strings.ToLower(entry.CWD), needle) &&
		!strings.Contains(strings.ToLower(entry.Preview), needle) {
		return false
	}
	if !before.IsZero() {
		modTime, err := time.Parse(time.RFC3339Nano, entry.Modified)
		if err != nil || !modTime.Before(before) {
			return false
		}
	}
	return true
}

func (r *Sessions) matchSessions(ctx context.Context, q sqlQueryer, f SessionFilter) ([]CatalogEntry, error) {
	query := "SELECT " + catalogColumns + " FROM sessions WHERE namespace=?"
	args := []any{r.namespace}
	if f.Archived != nil {
		query += " AND archived=?"
		args = append(args, boolInt(*f.Archived))
	}
	all, err := queryRows(ctx, q, query+" ORDER BY modified DESC,id DESC", scanCatalogEntry, args...)
	if err != nil {
		return nil, err
	}
	idSet, err := resolveSessionIDs(all, f.IDs)
	if err != nil {
		return nil, err
	}
	var cleanCWD string
	if f.CWD != "" {
		cleanCWD = filepath.Clean(f.CWD)
	}
	needle := strings.ToLower(f.Match)
	matched := make([]CatalogEntry, 0)
	for _, entry := range all {
		if !matchesSessionFilter(entry, idSet, cleanCWD, needle, f.Before) {
			continue
		}
		matched = append(matched, entry)
		if f.Limit > 0 && len(matched) >= f.Limit {
			break
		}
	}
	return matched, nil
}

// MatchSessions returns sessions matching the given filter, ordered by modified DESC, id DESC.
func (r *Sessions) MatchSessions(ctx context.Context, f SessionFilter) ([]CatalogEntry, error) {
	return r.matchSessions(ctx, r.db, f)
}

// ArchiveMatching archives or unarchives all sessions matching the filter in a single transaction.
func (r *Sessions) ArchiveMatching(ctx context.Context, f SessionFilter, archived bool) ([]CatalogEntry, error) {
	tx, err := r.db.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	matched, err := r.matchSessions(ctx, tx, f)
	if err != nil {
		return nil, err
	}
	for i := range matched {
		if _, err := tx.ExecContext(ctx, "UPDATE sessions SET archived=? WHERE namespace=? AND id=?", boolInt(archived), r.namespace, matched[i].ID); err != nil {
			return nil, err
		}
		matched[i].Archived = archived
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return matched, nil
}

// OpenPath accepts a true JSONL import path or a native session ID.
func (r *Sessions) OpenPath(ctx context.Context, reference string) (*harness.Session, error) {
	if strings.ContainsAny(reference, `/\`) || strings.HasSuffix(reference, ".jsonl") {
		data, err := os.ReadFile(reference)
		if err != nil {
			return nil, err
		}
		metadata, err := r.Import(ctx, data)
		if err != nil {
			return nil, err
		}
		return r.Open(ctx, metadata)
	}
	ids, err := queryRows(ctx, r.db,
		"SELECT id FROM sessions WHERE namespace=? AND id>=? AND id<? ORDER BY id=? DESC,id LIMIT 2",
		scanString, r.namespace, reference, reference+"\uffff", reference)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("session %q: %w", reference, fs.ErrNotExist)
	}
	if len(ids) > 1 && ids[0] != reference {
		return nil, errors.New("ambiguous session ID")
	}
	return r.Open(ctx, harness.SessionMetadata{ID: ids[0]})
}

func (r *Sessions) ListInfo(ctx context.Context, cwd string, update session.SessionListUpdateFunc) ([]session.SessionInfo, error) {
	var result []session.SessionInfo
	query := CatalogQuery{CWD: cwd}
	nextUpdate := 128
	for {
		page, err := r.Catalog(ctx, query)
		if err != nil {
			return nil, err
		}
		for _, entry := range page.Sessions {
			created, _ := time.Parse(time.RFC3339Nano, entry.Created)
			modified, _ := time.Parse(time.RFC3339Nano, entry.Modified)
			info := session.SessionInfo{ID: entry.ID, ParentID: entry.ParentID, CWD: entry.CWD, Created: created, Modified: modified, FirstMessage: entry.Preview, AllMessagesText: entry.Preview, MessageCount: entry.MessageCount}
			if entry.Name != "" {
				name := entry.Name
				info.Name = &name
			}
			result = append(result, info)
		}
		if update != nil && (len(result) >= nextUpdate || page.Next == "") {
			nextUpdate = max(nextUpdate*2, len(result)*2)
			update(session.SessionListUpdate{Loaded: len(result), Total: len(result), Sessions: append([]session.SessionInfo(nil), result...)})
		}
		if page.Next == "" {
			break
		}
		query.Cursor = page.Next
	}
	return result, nil
}

func userPreview(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var preview ForeignSession
	preview.AddMessage(raw)
	if len(preview.Messages) == 1 && preview.Messages[0].Role == "user" {
		return clip(preview.Messages[0].Text, 1024)
	}
	return ""
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

// Spend is what the assistant's messages written since since cost, by provider, as each message's
// usage priced it (the provider's billed cost where it gave one, else the catalog's estimate).
// Only conversations active since then are read, and only their assistant messages are parsed.
func (r *Sessions) Spend(ctx context.Context, since time.Time, excludeLocalOnly bool) (map[string]float64, error) {
	query := `SELECT coalesce(json_extract(e.payload,'$.message.provider'),''), coalesce(sum(json_extract(e.payload,'$.message.usage.cost.total')),0)
FROM sessions s JOIN entries e ON e.namespace=s.namespace AND e.session_id=s.id
WHERE s.namespace=? AND s.modified>=?`
	if excludeLocalOnly {
		query += " AND s.local_only=0"
	}
	query += ` AND instr(e.payload,'assistant')>0 AND json_extract(e.payload,'$.type')='message'
AND json_extract(e.payload,'$.message.role')='assistant' AND json_extract(e.payload,'$.message.timestamp')>=?
GROUP BY 1`
	type row struct {
		provider string
		cost     float64
	}
	rows, err := queryRows(ctx, r.db, query, func(rows *sql.Rows) (row, error) {
		var x row
		return x, rows.Scan(&x.provider, &x.cost)
	}, r.namespace, since.UTC().Format(time.RFC3339Nano), since.UnixMilli())
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for _, x := range rows {
		if x.provider != "" && x.cost > 0 {
			out[x.provider] = x.cost
		}
	}
	return out, nil
}
