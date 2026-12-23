package mitosis

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/mitosis/protocol"
)

type Model struct {
	ID       string   `json:"id"`
	Provider string   `json:"provider"`
	Name     string   `json:"name"`
	Thinking []string `json:"thinking,omitempty"`
	Score    float64  `json:"score,omitempty"` // its Artificial Analysis Intelligence Index, once measured
	Older    bool     `json:"older,omitempty"` // pickers keep it behind "older models"
}

// Endpoint is implemented by in-process attachments and native IPC clients.
// Close releases remote availability; it never disposes the attached runtime.
type Endpoint interface {
	Invoke(context.Context, string, json.RawMessage) (json.RawMessage, error)
	Close() error
}

// Subject is who acts for a peer: "controller", a person, or "agent", the peer's agent itself.
type Subject struct {
	Kind string `json:"kind"`
}
type Principal struct {
	PeerID  string  `json:"peer_id"`
	Subject Subject `json:"subject"`
}
type Expected struct {
	Generation string `json:"registration_generation"`
	Revision   string `json:"session_revision"`
}
type Call struct {
	InstanceID  string          `json:"instance_id"`
	Service     string          `json:"service"`
	Method      string          `json:"method"`
	SessionID   string          `json:"session_id,omitempty"`
	Expected    Expected        `json:"expected"`
	OperationID string          `json:"operation_id,omitempty"`
	Args        json.RawMessage `json:"args"`
}
type Request struct {
	PageLimit  int       `json:"page_limit,omitempty"`
	Principal  Principal `json:"principal"`
	Generation string    `json:"generation"`
	Call       Call      `json:"call"`
}
type Receipt struct {
	InstanceID  string          `json:"instance_id"`
	SessionID   string          `json:"session_id,omitempty"`
	Method      string          `json:"method"`
	Expected    Expected        `json:"expected"`
	AcceptedAt  int64           `json:"accepted_at"`
	OperationID string          `json:"operation_id"`
	Status      string          `json:"status"`
	Result      json.RawMessage `json:"result,omitempty"`
	Error       string          `json:"error,omitempty"`
	Digest      string          `json:"digest"`
}
type Error struct {
	Kind string `json:"kind"`
}

func (e *Error) Error() string { return e.Kind }
func Fail(code string) error   { return &Error{Kind: code} }
func Code(err error) string {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	var rpc *protocol.RPCError
	if errors.As(err, &rpc) {
		switch rpc.Message {
		case "unauthorized", "not_found", "busy", "stale_target", "cursor_expired", "resource_exhausted", "operation_conflict", "identity_conflict", "unsupported_version", "method_not_found", "not_a_peer":
			return rpc.Message
		}
	}
	return "unavailable"
}
func JSON(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

type Ledger struct {
	poisoned bool
	mu       sync.Mutex
	store    document.Document
	quota    int
	entries  map[string]Receipt
}
type ledgerFile struct {
	Version int                `json:"version"`
	Entries map[string]Receipt `json:"entries"`
}

func OpenLedger(store document.Document, quota int) (*Ledger, error) {
	if store == nil || quota < 1024 {
		return nil, errors.New("ledger requires storage and quota")
	}
	l := &Ledger{store: store, quota: quota, entries: map[string]Receipt{}}
	b, err := store.Read(context.Background())
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return l, nil
	}
	if len(b) > quota {
		return nil, Fail("resource_exhausted")
	}
	var f ledgerFile
	if err = protocol.Decode(b, &f); err != nil {
		return nil, err
	}
	if f.Version != 1 || f.Entries == nil {
		return nil, Fail("unsupported_version")
	}
	l.entries = f.Entries
	changed := false
	for k, r := range l.entries {
		var parts []string
		digest, decodeErr := hex.DecodeString(r.Digest)
		if json.Unmarshal([]byte(k), &parts) != nil || len(parts) != 5 || parts[4] != r.OperationID || parts[3] != r.InstanceID || decodeErr != nil || len(digest) != 32 || r.AcceptedAt <= 0 {
			return nil, errors.New("corrupt operation receipt")
		}

		switch r.Status {
		case "accepted", "running":
			r.Status = "outcome_unknown"
			l.entries[k] = r
			changed = true
		case "succeeded", "failed", "cancelled", "outcome_unknown":
		default:
			return nil, errors.New("invalid receipt state")
		}
	}
	if changed {
		if err = l.persist(""); err != nil {
			return nil, err
		}
	}
	return l, nil
}
func ledgerKey(p Principal, instance, op string) string {
	return string(JSON([]string{p.PeerID, p.Subject.Kind, "", instance, op}))
}
func digestRequest(r Request) (string, error) {
	b, err := protocol.Canonical(JSON(struct {
		Principal Principal `json:"principal"`
		Call      Call      `json:"call"`
	}{r.Principal, r.Call}))
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}
func (l *Ledger) Accept(r Request) (Receipt, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.poisoned {
		return Receipt{}, false, Fail("unavailable")
	}
	d, err := digestRequest(r)
	if err != nil {
		return Receipt{}, false, err
	}
	k := ledgerKey(r.Principal, r.Call.InstanceID, r.Call.OperationID)
	if old, ok := l.entries[k]; ok {
		if old.Digest != d {
			return Receipt{}, true, Fail("operation_conflict")
		}
		return old, true, nil
	}
	receipt := Receipt{InstanceID: r.Call.InstanceID, SessionID: r.Call.SessionID, Method: r.Call.Method, Expected: r.Call.Expected, AcceptedAt: time.Now().UnixMilli(), OperationID: r.Call.OperationID, Status: "accepted", Digest: d}
	l.entries[k] = receipt
	if err = l.persist(k); err != nil {
		delete(l.entries, k)
		return Receipt{}, false, err
	}
	return receipt, false, nil
}
func (l *Ledger) Get(p Principal, instance, op string) (Receipt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r, ok := l.entries[ledgerKey(p, instance, op)]
	if !ok {
		return Receipt{}, Fail("not_found")
	}
	r.Result = append(json.RawMessage(nil), r.Result...)
	return r, nil
}
func (l *Ledger) Set(r Request, status string, result json.RawMessage, code string) (Receipt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	k := ledgerKey(r.Principal, r.Call.InstanceID, r.Call.OperationID)
	old, ok := l.entries[k]
	if !ok {
		return Receipt{}, Fail("not_found")
	}
	if l.poisoned {
		return Receipt{}, Fail("unavailable")
	}
	if status != "running" && status != "succeeded" && status != "failed" && status != "cancelled" && status != "outcome_unknown" {
		return Receipt{}, Fail("operation_conflict")
	}
	if old.Status != "accepted" && old.Status != "running" {
		return Receipt{}, Fail("operation_conflict")
	}
	next := old
	next.Status = status
	next.Result = append(json.RawMessage(nil), result...)
	next.Error = code
	l.entries[k] = next
	if err := l.persist(k); err != nil {
		l.entries[k] = old
		return Receipt{}, err
	}
	return next, nil
}

// persist evicts the oldest terminal receipts, never keep, when the file would
// exceed its quota; accepted and running receipts guard operations in flight.
func (l *Ledger) persist(keep string) error {
	b := JSON(ledgerFile{Version: 1, Entries: l.entries})
	if over := len(b) - l.quota; over > 0 {
		var done []string
		for k, r := range l.entries {
			if k != keep && r.Status != "accepted" && r.Status != "running" {
				done = append(done, k)
			}
		}
		slices.SortFunc(done, func(a, b string) int {
			return cmp.Or(cmp.Compare(l.entries[a].AcceptedAt, l.entries[b].AcceptedAt), strings.Compare(a, b))
		})
		n := 0
		for ; n < len(done) && over > 0; n++ {
			over -= len(JSON(done[n])) + len(JSON(l.entries[done[n]])) + 2
		}
		if over > 0 {
			return Fail("resource_exhausted")
		}
		for _, k := range done[:n] {
			delete(l.entries, k)
		}
		b = JSON(ledgerFile{Version: 1, Entries: l.entries})
	}
	if err := document.Replace(context.Background(), l.store, b); err != nil {
		l.poisoned = true
		return err
	}
	return nil
}

type Event struct {
	Cursor string          `json:"cursor"`
	Data   json.RawMessage `json:"data"`
}
type Stream struct {
	mu                  sync.Mutex
	epoch               string
	sequence            uint64
	events              []Event
	limit, quota, bytes int
	wake                chan struct{}
}

func NewStream(limit, quota int) *Stream {
	if limit < 1 || quota < 1 {
		panic("invalid stream limits")
	}
	return &Stream{epoch: protocol.NewID(), limit: limit, quota: quota, wake: make(chan struct{})}
}

// Wait returns a channel closed when the next event is published to this stream.
func (s *Stream) Wait() <-chan struct{} {
	s.mu.Lock()
	ch := s.wake
	s.mu.Unlock()
	return ch
}
func (s *Stream) cursor() string { return s.epoch + ":" + strconv.FormatUint(s.sequence, 10) }

// Cursor names the position after the last published event.
func (s *Stream) Cursor() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cursor()
}
func (s *Stream) Publish(data json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer func() {
		close(s.wake)
		s.wake = make(chan struct{})
	}()
	if s.sequence == ^uint64(0) {
		s.epoch = protocol.NewID()
		s.sequence = 0
		s.events = nil
		s.bytes = 0
	}
	s.sequence++
	if len(data) > s.quota {
		s.events = nil
		s.bytes = 0
		return
	}
	for len(s.events) > 0 && (len(s.events) >= s.limit || s.bytes+len(data) > s.quota) {
		s.bytes -= len(s.events[0].Data)
		s.events = s.events[1:]
	}
	s.events = append(s.events, Event{Cursor: s.cursor(), Data: append(json.RawMessage(nil), data...)})
	s.bytes += len(data)
}
func (s *Stream) Replay(cursor string) ([]Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	epoch, n, ok := strings.Cut(cursor, ":")
	seq, err := protocol.Counter(n)
	if !ok || err != nil || epoch != s.epoch || seq > s.sequence || s.sequence-seq > uint64(len(s.events)) {
		return nil, Fail("cursor_expired")
	}
	// Published data is never mutated, so replays share it.
	return slices.Clone(s.events[len(s.events)-int(s.sequence-seq):]), nil
}

func ValidateCall(c Call) error {
	if !protocol.ValidID(c.InstanceID) || c.Service != protocol.Service {
		return Fail("unsupported_version")
	}
	switch c.Method {
	case "inspect", "session.list", "complete", "image":
	case "input.reply", "prompt", "steer", "follow_up", "cancel", "session.new", "session.switch", "session.fork", "session.edit", "session.branch", "session.model", "session.name", "session.compact", "shell":
		if _, err := protocol.Counter(c.Expected.Generation); err != nil {
			return Fail("stale_target")
		}
		if _, err := protocol.Counter(c.Expected.Revision); err != nil {
			return Fail("stale_target")
		}
		if c.SessionID == "" || len(c.SessionID) > 128 {
			return Fail("stale_target")
		}
		if !protocol.ValidID(c.OperationID) {
			return Fail("operation_conflict")
		}
	default:
		return fmt.Errorf("unsupported method: %w", Fail("not_found"))
	}
	return protocol.Validate(c.Args)
}

// Local is a non-owning in-process registration channel. Closing it fences
// delivery without closing the runtime adapter or its operation ledger.
type Local struct {
	mu      sync.RWMutex
	handler func(context.Context, string, json.RawMessage) (json.RawMessage, error)
	closed  bool
}

func NewLocal(handler func(context.Context, string, json.RawMessage) (json.RawMessage, error)) *Local {
	return &Local{handler: handler}
}
func (l *Local) Invoke(ctx context.Context, method string, p json.RawMessage) (json.RawMessage, error) {
	l.mu.RLock()
	closed, handler := l.closed, l.handler
	l.mu.RUnlock()
	if closed || handler == nil {
		return nil, Fail("unavailable")
	}
	return handler(ctx, method, p)
}
func (l *Local) Close() error { l.mu.Lock(); l.closed = true; l.mu.Unlock(); return nil }
