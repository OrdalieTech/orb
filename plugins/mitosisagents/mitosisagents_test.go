package mitosisagents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	sessionstore "github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/ai/providers/faux"
)

// fakeMitosis is this machine's agent, mac (p0), where this Orb holds s0, and a connected
// device's, lab (p1). An agent missing from conversations is out of reach.
type fakeMitosis struct {
	mu            sync.Mutex
	conversations map[string][]string        // peer → the conversations open in its agent
	stored        map[string][]storedSession // peer → closed stored sessions returned by host.sessions
	launches      []map[string]any           // host.launch calls
	calls         []map[string]any           // agent.call payloads but inspect
	open          int                        // snapshots not given back
}

var descriptors = map[string]string{
	"s0": `{"name":"me","cwd":"/work","target":{"session_id":"s0"}}`,
	"s1": `{"name":"Docs","cwd":"/work/docs","registration_generation":"g1","target":{"session_id":"s1","session_revision":"r1"}}`,
	"s2": `{"name":"Build","cwd":"/srv/app","registration_generation":"g2","target":{"session_id":"s2","session_revision":"r2","execution_id":"e2"}}`,
}

func (b *fakeMitosis) Machines(context.Context) ([]string, error) { return []string{"p0", "p1"}, nil }
func (b *fakeMitosis) Self() string                               { return "s0" }

func (b *fakeMitosis) Call(_ context.Context, peer, method string, params, result any) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	encoded, _ := json.Marshal(params)
	var p map[string]any
	_ = json.Unmarshal(encoded, &p)
	var reply string
	switch method {
	case "agent.describe":
		sessions, ok := b.conversations[peer]
		if !ok {
			return errors.New("unavailable")
		}
		items := []map[string]any{}
		for _, id := range sessions {
			var d struct {
				Name, CWD string
				Target    struct {
					Execution string `json:"execution_id"`
				}
			}
			_ = json.Unmarshal([]byte(descriptors[id]), &d)
			items = append(items, map[string]any{"session_id": id, "title": d.Name, "cwd": d.CWD, "state": map[bool]string{true: "running", false: "idle"}[d.Target.Execution != ""]})
		}
		data, _ := json.Marshal(map[string]any{"name": map[string]string{"p0": "mac", "p1": "lab"}[peer], "items": items})
		reply = string(data)
	case "conversation.describe":
		reply = descriptors[p["session_id"].(string)]
	case "events.subscribe":
		b.open++
		reply = `{"snapshot_id":"x","messages":[` +
			`{"role":"user","content":"Fix the docs build","timestamp":1},` +
			`{"role":"assistant","content":[{"type":"text","text":"Running it."},{"type":"toolCall","id":"c1","name":"bash","arguments":{"command":"make docs"}}],"api":"faux","provider":"faux","model":"x","usage":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"totalTokens":0,"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"total":0}},"stopReason":"toolUse","timestamp":2},` +
			`{"role":"toolResult","toolCallId":"c1","toolName":"bash","content":[{"type":"text","text":"huge build log"}],"isError":false,"timestamp":3}]}`
	case "events.unsubscribe":
		b.open--
		return nil
	case "host.sessions":
		items := b.stored[peer]
		if items == nil {
			items = []storedSession{}
		}
		data, _ := json.Marshal(map[string]any{"host": map[string]string{"p0": "mac", "p1": "lab"}[peer], "items": items})
		reply = string(data)
	case "host.launch":
		b.launches = append(b.launches, p)
		sid := fmt.Sprintf("launched-%d", len(b.launches))
		cwd, _ := p["cwd"].(string)
		descriptors[sid] = fmt.Sprintf(`{"name":"new","cwd":%q,"registration_generation":"gn","target":{"session_id":%q,"session_revision":"rn"}}`, cwd, sid)
		b.conversations[peer] = append(b.conversations[peer], sid)
		reply = fmt.Sprintf(`{"session_id":%q}`, sid)
	case "agent.call":
		session, _ := p["session_id"].(string)
		if session == "" { // the agent's default conversation: its first here
			session = b.conversations[peer][0]
		}
		if p["method"] == "inspect" {
			var d map[string]any
			_ = json.Unmarshal([]byte(descriptors[session]), &d)
			d["session_id"] = session
			data, _ := json.Marshal(d)
			reply = string(data)
			break
		}
		b.calls = append(b.calls, p)
		return nil
	default:
		return errors.New("unexpected " + method)
	}
	return json.Unmarshal([]byte(reply), result)
}

// An agent sees the agents tool only while another conversation is reachable, lists the agents
// with their conversations but itself, reads one's latest messages without tool output, and
// messages them, saying who writes: a prompt to an idle one, a follow-up to a working one (an
// agent's default conversation when none is named), each fenced by the revision it described.
func TestAgentsListReadAndMessageOtherConversations(t *testing.T) {
	alone := &fakeMitosis{conversations: map[string][]string{"p0": {"s0"}}}
	offered := func(request ai.Context) bool {
		return request.Tools != nil && slices.ContainsFunc(*request.Tools, func(tool ai.Tool) bool { return tool.Name == name })
	}
	var shownAlone bool
	run(t, alone, faux.Factory(func(_ context.Context, request ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
		shownAlone = offered(request)
		return faux.AssistantMessage("nobody else"), nil
	}))
	if shownAlone {
		t.Fatal("agents tool offered with no other conversation reachable")
	}

	others := &fakeMitosis{conversations: map[string][]string{"p0": {"s0", "s1"}, "p1": {"s2"}}}
	script := []map[string]any{
		{"action": "list"},
		{"action": "read", "conversation": "s1"},
		{"action": "send", "agent": "p0", "conversation": "s1", "text": "Docs build is green?"},
		{"action": "send", "agent": "p1", "conversation": "Build", "text": "Stop after the build."},
	}
	var shown bool
	var results []string
	steps := make([]faux.ResponseStep, 0, len(script)+1)
	for step := range len(script) + 1 {
		steps = append(steps, faux.Factory(func(_ context.Context, request ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
			shown = shown || offered(request)
			if last, ok := request.Messages[len(request.Messages)-1].(*ai.ToolResultMessage); ok {
				results = append(results, ai.ContentText(last.Content))
			}
			if step == len(script) {
				return faux.AssistantMessage("done"), nil
			}
			return faux.AssistantMessage(faux.ToolCall(name, script[step], faux.ToolCallOptions{ID: fmt.Sprint("call-", step)})), nil
		}))
	}
	run(t, others, steps...)

	if !shown {
		t.Fatal("agents tool not offered with other conversations reachable")
	}
	if len(results) != len(script) {
		t.Fatalf("results = %q", results)
	}
	if want := "Agent p0 · mac (this machine)\n  s1 · /work/docs · Docs · idle\nAgent p1 · lab\n  s2 · /srv/app · Build · working"; results[0] != want {
		t.Fatalf("list = %q, want %q", results[0], want)
	}
	if read := results[1]; !strings.Contains(read, "state: idle") || !strings.Contains(read, "user: Fix the docs build") ||
		!strings.Contains(read, "assistant: Running it.") || strings.Contains(read, "huge build log") {
		t.Fatalf("read = %q", read)
	}
	if !strings.HasPrefix(results[2], "Sent") || !strings.HasPrefix(results[3], "Queued") || others.open != 0 {
		t.Fatalf("send results = %q, %q; snapshots left open %d", results[2], results[3], others.open)
	}
	if len(others.calls) != 2 {
		t.Fatalf("calls = %v", others.calls)
	}
	idle, busy := others.calls[0], others.calls[1]
	if text := idle["args"].(map[string]any)["text"]; text != "Message from Orb agent p0, conversation s0 (me, mac):\n\nDocs build is green?" {
		t.Fatalf("sent text = %q", text)
	}
	if idle["method"] != "prompt" || idle["session_id"] != "s1" || idle["expected"].(map[string]any)["session_revision"] != "r1" ||
		busy["method"] != "follow_up" || busy["session_id"] != "s2" || busy["args"].(map[string]any)["execution_id"] != "e2" || busy["expected"].(map[string]any)["registration_generation"] != "g2" {
		t.Fatalf("calls = %v", others.calls)
	}
}

func run(t *testing.T, b Mitosis, steps ...faux.ResponseStep) {
	t.Helper()
	root := t.TempDir()
	provider := faux.New(faux.Options{TokenSize: faux.FixedTokenSize(1000)})
	provider.SetResponses(steps)
	registry := extensions.NewRegistry(root)
	if err := registry.Register("builtin:mitosis", Extension(b)); err != nil {
		t.Fatal(err)
	}
	settings, err := config.NewSettingsManager(root, config.WithAgentDir(root+"/agent"))
	if err != nil {
		t.Fatal(err)
	}
	manager, err := sessionstore.InMemory(root)
	if err != nil {
		t.Fatal(err)
	}
	prompt := "parent"
	result, err := agent.NewAgentSession(agent.AgentSessionOptions{
		CWD: root, AgentDir: root + "/agent", Settings: settings, SessionManager: manager,
		Model: provider.GetModel(), StreamFn: provider.StreamSimple, Resources: &agent.Resources{SystemPrompt: &prompt},
		ExtensionRegistry: registry,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer result.Session.Dispose()
	if err := result.Session.PromptSync(context.Background(), "check on the others"); err != nil {
		t.Fatal(err)
	}
}

func TestAgentsLocateByName(t *testing.T) {
	others := &fakeMitosis{conversations: map[string][]string{"p0": {"s0", "s1"}, "p1": {"s2"}}}
	agents := &tool{mitosis: others}
	peer, err := agents.locate(context.Background(), "lab", "")
	if err != nil || peer != "p1" {
		t.Fatalf("locate(\"lab\") = %q, %v; want p1", peer, err)
	}
	peer, err = agents.locate(context.Background(), "MAC", "")
	if err != nil || peer != "p0" {
		t.Fatalf("locate(\"MAC\") = %q, %v; want p0", peer, err)
	}
	if _, err := agents.locate(context.Background(), "unknown", ""); err == nil {
		t.Fatal("locate(\"unknown\") succeeded, want error")
	}
}

// TestAgentsStoredPreviewQueryRecentAndSafeSend verifies:
//   - list stays compact (max 3 stored sessions + "+N more stored" hint, never bloating context),
//   - query filters across all open + stored sessions cleanly,
//   - previously contacted sessions are prioritized first,
//   - send without conversation or folder refuses instead of hijacking an unrelated default session,
//   - send with folder launches a dedicated conversation via host.launch({cwd: folder}).
func TestAgentsStoredPreviewQueryRecentAndSafeSend(t *testing.T) {
	stored := []storedSession{
		{ID: "st-1", Name: "Alpha", CWD: "/work/a", Modified: 500},
		{ID: "st-2", Name: "Beta", CWD: "/work/b", Modified: 400},
		{ID: "st-3", Name: "Gamma", CWD: "/work/c", Modified: 300},
		{ID: "st-4", Name: "Folio Mac", CWD: "/work/folio", Modified: 200},
		{ID: "st-5", Name: "Old Task", CWD: "/work/old", Modified: 100},
	}
	descriptors["st-4"] = `{"name":"Folio Mac","cwd":"/work/folio","registration_generation":"g4","target":{"session_id":"st-4","session_revision":"r4"}}`
	others := &fakeMitosis{
		conversations: map[string][]string{"p0": {"s0", "s1"}, "p1": {"s2"}},
		stored:        map[string][]storedSession{"p1": stored},
	}
	agents := &tool{mitosis: others}

	// 1. Default list shows open + at most 3 stored + compact "+2 more stored" hint.
	out, _, err := agents.run(context.Background(), "list", "", "", "", "", "")
	if err != nil {
		t.Fatalf("list failed: %v", err)
	}
	if !strings.Contains(out, "st-1 · /work/a · Alpha · stored") ||
		!strings.Contains(out, "(+2 more stored") ||
		strings.Contains(out, "st-5") {
		t.Fatalf("default list should cap stored preview to 3 without bloating context:\n%s", out)
	}

	// 2. Query search finds deep stored session "Folio Mac" without listing unrelated ones.
	qOut, _, err := agents.run(context.Background(), "list", "", "", "", "folio", "")
	if err != nil {
		t.Fatalf("query list failed: %v", err)
	}
	if !strings.Contains(qOut, "st-4 · /work/folio · Folio Mac · stored") || strings.Contains(qOut, "Alpha") {
		t.Fatalf("query list did not filter cleanly:\n%s", qOut)
	}

	// 3. send WITHOUT conversation AND WITHOUT folder MUST fail (never hijack buzz/latest!).
	if _, _, err := agents.run(context.Background(), "send", "lab", "", "", "", "hello?"); err == nil {
		t.Fatal("send without conversation or folder succeeded; must refuse to guess an unrelated conversation")
	}

	// 4. send addressing stored session by unique title wakes it and prioritizes it in subsequent list!
	if _, _, err := agents.run(context.Background(), "send", "lab", "Folio Mac", "", "", "sync please"); err != nil {
		t.Fatalf("send by stored title failed: %v", err)
	}
	outAfter, _, err := agents.run(context.Background(), "list", "lab", "", "", "", "")
	if err != nil {
		t.Fatalf("list after send failed: %v", err)
	}
	idxFolio := strings.Index(outAfter, "st-4")
	idxAlpha := strings.Index(outAfter, "st-1")
	if idxFolio < 0 || idxAlpha < 0 || idxFolio > idxAlpha {
		t.Fatalf("recently contacted session st-4 was not prioritized above st-1:\n%s", outAfter)
	}

	// 5. send with folder (no conversation) launches a fresh dedicated session via host.launch!
	res, _, err := agents.run(context.Background(), "send", "lab", "", "/work/new-proj", "", "bootstrap this")
	if err != nil {
		t.Fatalf("send with folder failed: %v", err)
	}
	if len(others.launches) != 1 || others.launches[0]["cwd"] != "/work/new-proj" || !strings.Contains(res, "launched-1") {
		t.Fatalf("send with folder launches=%v res=%q", others.launches, res)
	}
}
