package daemon

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/mitosis/protocol"
	"github.com/OrdalieTech/orb/plugins/wake"
)

type fakeWakeEndpoint struct {
	mu          sync.Mutex
	sessionID   string
	executionID string
	calls       []mitosis.Call
}

func (f *fakeWakeEndpoint) Close() error { return nil }

func (f *fakeWakeEndpoint) Invoke(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch method {
	case "instances.describe":
		return mitosis.JSON(map[string]any{
			"target": map[string]string{
				"session_id":       f.sessionID,
				"session_revision": "1",
				"execution_id":     f.executionID,
			},
		}), nil
	case "call":
		var req mitosis.Request
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, err
		}
		f.calls = append(f.calls, req.Call)
		return mitosis.JSON(map[string]string{"operation_id": req.Call.OperationID, "state": "running"}), nil
	default:
		return nil, mitosis.Fail("method_not_found")
	}
}

func attachFakeRuntime(t *testing.T, b *mitosis.Mitosis, alias string, ep *fakeWakeEndpoint) {
	t.Helper()
	inst, cred, err := b.Enroll(alias)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Attach(inst.ID, cred, protocol.NewID(), ep); err != nil {
		t.Fatal(err)
	}
}

func TestDaemonDeliversWakeToIdleBusyClosedAndSkipsRouted(t *testing.T) {
	ctx := t.Context()
	b, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()

	idleEP := &fakeWakeEndpoint{sessionID: "sess-idle"}
	busyEP := &fakeWakeEndpoint{sessionID: "sess-busy", executionID: "exec-42"}
	closedEP := &fakeWakeEndpoint{sessionID: "sess-closed"}
	attachFakeRuntime(t, b, "idle", idleEP)
	attachFakeRuntime(t, b, "busy", busyEP)

	launched := 0
	b.SetHost(func(_ context.Context, _ mitosis.Principal, method string, params json.RawMessage) (json.RawMessage, error) {
		if method != "host.launch" {
			return nil, mitosis.Fail("method_not_found")
		}
		var q struct {
			SessionID string `json:"session_id"`
		}
		_ = json.Unmarshal(params, &q)
		if q.SessionID == "sess-closed" {
			launched++
			attachFakeRuntime(t, b, "reopened", closedEP)
			return mitosis.JSON(map[string]string{"session_id": q.SessionID}), nil
		}
		return nil, mitosis.Fail("not_found")
	})

	s := New(ctx, nil, "personal", "dev", b, nil, "")
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	store := wake.InDocument(&document.Memory{})
	wakes := wake.New(store, func() time.Time { return now }, s.deliverWake)
	wakes.Match(func(w wake.Wake) bool { return w.Route == "" })

	for _, w := range []wake.Wake{
		{ID: "w-idle", Session: "sess-idle", Prompt: "ping idle", Due: now},
		{ID: "w-busy", Session: "sess-busy", Prompt: "ping busy", Due: now},
		{ID: "w-closed", Session: "sess-closed", Prompt: "ping closed", Due: now},
		{ID: "w-deleted", Session: "sess-deleted", Prompt: "ping deleted", Due: now},
		{ID: "w-chat", Session: "sess-chat", Route: `{"platform":"buzz"}`, Prompt: "stay for orb chat", Due: now},
	} {
		if err := store.Put(ctx, w); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := wakes.Advance(ctx); err != nil {
		t.Fatalf("Advance: %v", err)
	}

	// Idle session received prompt with [wake ...] text.
	if len(idleEP.calls) != 1 || idleEP.calls[0].Method != "prompt" || !strings.Contains(string(idleEP.calls[0].Args), "ping idle") {
		t.Fatalf("idle calls = %+v", idleEP.calls)
	}
	// Busy session received follow_up carrying its execution_id.
	if len(busyEP.calls) != 1 || busyEP.calls[0].Method != "follow_up" || !strings.Contains(string(busyEP.calls[0].Args), "exec-42") {
		t.Fatalf("busy calls = %+v", busyEP.calls)
	}
	// Closed session was reopened via host.launch and received prompt.
	if launched != 1 || len(closedEP.calls) != 1 || closedEP.calls[0].Method != "prompt" || !strings.Contains(string(closedEP.calls[0].Args), "ping closed") {
		t.Fatalf("closed launched=%d calls=%+v", launched, closedEP.calls)
	}
	// Routed orb chat wake remained unclaimed in the store.
	due, err := store.Due(ctx, now)
	if err != nil || len(due) != 1 || due[0].ID != "w-chat" {
		t.Fatalf("remaining wakes = %+v, err=%v", due, err)
	}
}

func TestDaemonWakeRetriesAsFollowUpWhenSessionTurnsBusy(t *testing.T) {
	ctx := t.Context()
	b, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()

	var mu sync.Mutex
	calls := []mitosis.Call{}
	busy := false
	ep := endpointFunc(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		mu.Lock()
		defer mu.Unlock()
		switch method {
		case "instances.describe":
			execID := ""
			if busy {
				execID = "exec-started"
			}
			return mitosis.JSON(map[string]any{
				"target": map[string]string{"session_id": "sess-race", "session_revision": "1", "execution_id": execID},
			}), nil
		case "call":
			var req mitosis.Request
			_ = json.Unmarshal(params, &req)
			calls = append(calls, req.Call)
			if req.Call.Method == "prompt" {
				busy = true
				return nil, mitosis.Fail("busy")
			}
			return mitosis.JSON(map[string]string{"operation_id": req.Call.OperationID, "state": "running"}), nil
		}
		return nil, mitosis.Fail("method_not_found")
	})
	inst, cred, err := b.Enroll("race")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Attach(inst.ID, cred, protocol.NewID(), ep); err != nil {
		t.Fatal(err)
	}

	s := New(ctx, nil, "personal", "dev", b, nil, "")
	if err := s.deliverWake(ctx, wake.Wake{ID: "w-race", Session: "sess-race", Prompt: "retry me", Due: time.Now()}); err != nil {
		t.Fatalf("deliverWake: %v", err)
	}
	if len(calls) != 2 || calls[0].Method != "prompt" || calls[1].Method != "follow_up" || !strings.Contains(string(calls[1].Args), "exec-started") {
		t.Fatalf("calls = %+v", calls)
	}
}

type endpointFunc func(context.Context, string, json.RawMessage) (json.RawMessage, error)

func (f endpointFunc) Invoke(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	return f(ctx, method, params)
}
func (endpointFunc) Close() error { return nil }
