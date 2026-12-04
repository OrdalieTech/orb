package harness

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/internal/ptr"
)

// SessionErrorCode is the stable failure classification used by harness
// storage, repositories, and tree operations.
type SessionErrorCode string

const (
	SessionErrorNotFound       SessionErrorCode = "not_found"
	SessionErrorInvalidSession SessionErrorCode = "invalid_session"
	SessionErrorInvalidEntry   SessionErrorCode = "invalid_entry"
	SessionErrorInvalidFork    SessionErrorCode = "invalid_fork_target"
	SessionErrorStorage        SessionErrorCode = "storage"
	SessionErrorUnknown        SessionErrorCode = "unknown"
	SessionErrorAlreadyExists  SessionErrorCode = "already_exists"
	SessionErrorInvalidPayload SessionErrorCode = "invalid_payload"
	SessionErrorInvalidLane    SessionErrorCode = "invalid_lane"
	SessionErrorInvalidQuery   SessionErrorCode = "invalid_query"
)

// SessionError preserves upstream's machine-readable error code.
type SessionError struct {
	Code SessionErrorCode
	Err  error
}

func (failure *SessionError) Error() string {
	if failure == nil {
		return ""
	}
	if failure.Err != nil {
		return failure.Err.Error()
	}
	return string(failure.Code)
}

func (failure *SessionError) Unwrap() error {
	if failure == nil {
		return nil
	}
	return failure.Err
}

func newSessionError(code SessionErrorCode, format string, arguments ...any) *SessionError {
	return &SessionError{Code: code, Err: fmt.Errorf(format, arguments...)}
}

// FormatTimestamp writes value as Date.toISOString does.
func FormatTimestamp(value time.Time) string {
	value = value.UTC()
	year, month, day := value.Date()
	if year < 0 || year > 9999 {
		return value.Format("2006-01-02T15:04:05.000Z07:00")
	}
	// The layout written out, which Format would parse on every entry.
	hour, minute, second := value.Clock()
	digits := func(dst []byte, value, width int) []byte {
		for divisor := []int{1, 10, 100, 1000}[width-1]; divisor > 0; divisor /= 10 {
			dst = append(dst, byte('0'+value/divisor%10))
		}
		return dst
	}
	stamp := make([]byte, 0, 24)
	stamp = append(digits(stamp, year, 4), '-')
	stamp = append(digits(stamp, int(month), 2), '-')
	stamp = append(digits(stamp, day, 2), 'T')
	stamp = append(digits(stamp, hour, 2), ':')
	stamp = append(digits(stamp, minute, 2), ':')
	stamp = append(digits(stamp, second, 2), '.')
	return string(append(digits(stamp, value.Nanosecond()/1e6, 3), 'Z'))
}

// SessionMetadata is shared by memory and JSONL repositories. JSONL-only
// fields are omitted for memory sessions.
type SessionMetadata struct {
	ID                string          `json:"id"`
	CreatedAt         string          `json:"createdAt"`
	CWD               string          `json:"cwd,omitempty"`
	Path              string          `json:"path,omitempty"`
	ParentSessionPath *string         `json:"parentSessionPath,omitempty"`
	Metadata          json.RawMessage `json:"metadata,omitempty"`
}

// SessionTreeEntry is the v3 harness session union. Raw JSON members stay
// opaque so unknown application data can round-trip without coercion. An entry
// is a value: storages share its bytes with every reader and nobody modifies them.
type SessionTreeEntry struct {
	Type      string
	ID        string
	ParentID  *string
	Timestamp string

	Message          json.RawMessage
	ThinkingLevel    string
	Provider         string
	ModelID          string
	ActiveToolNames  []string
	Summary          string
	FirstKeptEntryID string
	RetainedTail     []json.RawMessage
	TokensBefore     float64
	Details          json.RawMessage
	Usage            *ai.Usage
	FromHook         *bool
	FromID           string
	CustomType       string
	Data             json.RawMessage
	Content          json.RawMessage
	Display          bool
	TargetID         *string
	HasTargetID      bool
	Label            *string
	Name             string
	// Replacement is a context_edit's replacement; JSON null omits the target.
	Replacement json.RawMessage
	// Kind, Model and Note belong to usage entries (Provider and Usage too).
	Kind, Model, Note string

	raw json.RawMessage
}

// RawJSON returns the original object for entries rehydrated from JSONL,
// shared with the storage: it must not be modified.
func (entry SessionTreeEntry) RawJSON() json.RawMessage {
	return entry.raw
}

// clone copies what a reader could change in place; the JSON bytes are shared.
func (entry SessionTreeEntry) clone() SessionTreeEntry {
	copy := entry
	copy.ParentID = ptr.Clone(entry.ParentID)
	copy.ActiveToolNames = slices.Clone(entry.ActiveToolNames)
	copy.RetainedTail = slices.Clone(entry.RetainedTail)
	copy.Usage = entry.Usage.Clone()
	copy.FromHook = ptr.Clone(entry.FromHook)
	copy.TargetID = ptr.Clone(entry.TargetID)
	copy.Label = ptr.Clone(entry.Label)
	return copy
}

func cloneHarnessEntries(entries []SessionTreeEntry) []SessionTreeEntry {
	copy := make([]SessionTreeEntry, len(entries))
	for index := range entries {
		copy[index] = entries[index].clone()
	}
	return copy
}

func cloneHarnessRaw(value json.RawMessage) json.RawMessage {
	return append(json.RawMessage(nil), value...)
}

// sharedRaw is value with no room to grow, so an append never writes into the
// bytes it shares.
func sharedRaw(value json.RawMessage) json.RawMessage {
	if value == nil {
		return nil
	}
	return value[:len(value):len(value)]
}

// SessionStorage is the backend-neutral session tree contract.
type SessionStorage interface {
	Metadata() SessionMetadata
	LeafID() (*string, error)
	SetLeafID(*string) error
	CreateEntryID() (string, error)
	AppendEntry(SessionTreeEntry) error
	Entry(string) (*SessionTreeEntry, bool)
	EntriesByType(string) []SessionTreeEntry
	Label(string) (string, bool)
	SessionName() (string, bool)
	SessionStats() SessionStats
	PathToRootOrCompaction(*string) ([]SessionTreeEntry, error)
	Entries(...SessionEntryCursorOptions) []SessionTreeEntry
}

// ByteSessionStorage exposes the exact serialized representation of a
// byte-backed session.
type ByteSessionStorage interface {
	SessionStorage
	Bytes() ([]byte, error)
	HeaderJSON() []byte
}

type ForkPosition string

const (
	ForkBefore ForkPosition = "before"
	ForkAt     ForkPosition = "at"
)

type SessionModel struct {
	Provider string `json:"provider"`
	ModelID  string `json:"modelId"`
}

// SessionStats accounts for all physical session entries, including summary
// entries outside the active branch.
type SessionStats struct {
	MessageCount   int     `json:"messageCount"`
	CachedTokens   float64 `json:"cachedTokens"`
	UncachedTokens float64 `json:"uncachedTokens"`
	TotalTokens    float64 `json:"totalTokens"`
	CostTotal      float64 `json:"costTotal"`
}

// SessionEntryCursorOptions follows Array.slice semantics for the ordinary
// non-negative cursors emitted by upstream consumers.
type SessionEntryCursorOptions struct {
	AfterEntrySeq int
	Limit         *int
}

type SessionContext struct {
	ThinkingLevel   string        `json:"thinkingLevel"`
	Model           *SessionModel `json:"model"`
	ActiveToolNames []string      `json:"activeToolNames"`
	Messages        []any         `json:"messages"`
}

// Session is the storage-backed facade used by embedders and repositories.
type Session struct {
	storage             SessionStorage
	contextBuildOptions SessionContextBuildOptions
}

func NewSession(storage SessionStorage, options ...SessionContextBuildOptions) *Session {
	var contextOptions SessionContextBuildOptions
	if len(options) > 0 {
		contextOptions = cloneSessionContextBuildOptions(options[0])
	}
	return &Session{storage: storage, contextBuildOptions: contextOptions}
}

func (session *Session) Storage() SessionStorage {
	if session == nil {
		return nil
	}
	return session.storage
}

func (session *Session) Metadata() SessionMetadata {
	if session == nil || session.storage == nil {
		return SessionMetadata{}
	}
	return session.storage.Metadata()
}

func (session *Session) Context(options ...SessionContextBuildOptions) (SessionContext, error) {
	if session == nil || session.storage == nil {
		return SessionContext{ThinkingLevel: "off", Messages: []any{}}, nil
	}
	leaf, err := session.storage.LeafID()
	if err != nil {
		return SessionContext{}, err
	}
	entries, err := session.storage.PathToRootOrCompaction(leaf)
	if err != nil {
		return SessionContext{}, err
	}
	return BuildSessionContext(entries, mergeSessionContextBuildOptions(session.contextBuildOptions, options...)), nil
}

func (session *Session) ContextEntries(options ...SessionContextBuildOptions) ([]SessionTreeEntry, error) {
	if session == nil || session.storage == nil {
		return []SessionTreeEntry{}, nil
	}
	leaf, err := session.storage.LeafID()
	if err != nil {
		return nil, err
	}
	entries, err := session.storage.PathToRootOrCompaction(leaf)
	if err != nil {
		return nil, err
	}
	return BuildContextEntries(entries, mergeSessionContextBuildOptions(session.contextBuildOptions, options...)), nil
}

func (session *Session) Name() (string, bool, error) {
	if session == nil || session.storage == nil {
		return "", false, nil
	}
	name, ok := session.storage.SessionName()
	return name, ok, nil
}

func (session *Session) Stats() SessionStats {
	if session == nil || session.storage == nil {
		return SessionStats{}
	}
	return session.storage.SessionStats()
}
