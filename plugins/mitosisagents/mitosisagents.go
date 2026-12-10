// Package mitosisagents lets an agent see and talk to its owner's other Orb
// conversations, on this machine and on connected devices, through Mitosis. Its
// tool exists for the model only while one of them is reachable.
package mitosisagents

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/OrdalieTech/orb/agent/exchange"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/mitosis/protocol"
	"github.com/OrdalieTech/orb/plugins/internal/toolutil"
)

// Mitosis is how the plugin reaches Mitosis, with its owner's reach.
type Mitosis interface {
	// Machines are the peer IDs of this machine's agent, first, and of the connected devices'.
	Machines(ctx context.Context) ([]string, error)
	// Call runs a peer method as the owner does.
	Call(ctx context.Context, peer, method string, params, result any) error
	// Self is the conversation this Orb holds on Mitosis, empty when it is not attached.
	Self() string
}

const (
	name              = "agents"
	maxStoredPreview  = 3
	maxQueryMatches   = 10
	maxSessionPages   = 4
	storedFirstCutLen = 48
)

var schema = ai.JSONSchema(`{"type":"object","required":["action"],"properties":{"action":{"type":"string","enum":["list","read","send"]},"agent":{"type":"string","description":"An agent's id from list, or an unambiguous start of it or its device name."},"conversation":{"type":"string","description":"A conversation's id, unique id prefix, or unique title from list (open or stored). Required for read and send unless folder is given on send."},"folder":{"type":"string","description":"For send without conversation: start a new dedicated conversation in this folder on the target machine (e.g. ~/project)."},"query":{"type":"string","description":"For list: optional case-insensitive filter across open and stored sessions (title, folder, id, or device name)."},"text":{"type":"string","description":"The message to send."}}}`)

// Extension registers the agents tool, active only while another conversation
// is reachable: no Mitosis, or nobody else on it, costs the model nothing.
func Extension(b Mitosis) extensions.Factory {
	return func(api extensions.API) error {
		t := &tool{mitosis: b}
		api.RegisterTool(extensions.ToolDefinition{
			Name: name, Label: "Agents", Parameters: schema,
			Description: "Your Orb agents, this machine's and those of connected devices, and their conversations. list shows open conversations and up to 3 recent stored ones per machine (prioritizing sessions you already contacted); pass query to search all stored sessions without context bloat. read shows a conversation's latest messages. send delivers a message to a specific conversation (waking stored ones automatically) or starts a fresh conversation in folder when conversation is omitted; send never guesses an unrelated default conversation.",
			Execute: func(ctx context.Context, _ string, raw any, _ engine.AgentToolUpdateCallback, _ extensions.Context) (engine.AgentToolResult, error) {
				var input struct{ Action, Agent, Conversation, Folder, Query, Text string }
				if err := toolutil.Decode(raw, &input); err != nil {
					return engine.AgentToolResult{}, err
				}
				text, details, err := t.run(ctx, input.Action, input.Agent, input.Conversation, input.Folder, input.Query, input.Text)
				if err != nil {
					return engine.AgentToolResult{}, err
				}
				res := toolutil.TextResult(text)
				if len(details) > 0 {
					res.Details = details
				}
				return res, nil
			},
		})
		// The tool shows only while someone is reachable; one the host left out
		// (--tools) stays out.
		hidden := false
		refresh := func(ctx context.Context, _ extensions.Event, _ extensions.Context) (any, error) {
			active, err := api.GetActiveTools()
			if err != nil {
				return nil, nil //nolint:nilerr // ponytail: no tool list, nothing to show or hide.
			}
			shown := slices.Contains(active, name)
			if !shown && !hidden {
				return nil, nil
			}
			if reachable := t.reachable(ctx); reachable != shown {
				if reachable {
					active = append(active, name)
				} else {
					active = slices.DeleteFunc(active, func(tool string) bool { return tool == name })
				}
				hidden = !reachable
				_ = api.SetActiveTools(active)
			}
			return nil, nil
		}
		api.On(extensions.EventSessionStart, refresh)
		api.On(extensions.EventBeforeAgentStart, refresh)
		return nil
	}
}

type tool struct {
	mitosis Mitosis
	mu      sync.Mutex
	home    string // this machine's agent and its name, from the last list
	machine string
	names   map[string]string // peer -> clean machine name from the last list
	recent  map[string]int64  // peer+"\x00"+session -> last interaction seq (prioritized in list)
	seq     int64
	seen    time.Time // when reachable last looked
	others  bool
}

// orbAgent is one Orb agent as list shows it: a peer, its live open conversations, and its stored sessions.
type orbAgent struct {
	peer, name    string
	conversations []conversation
	stored        []storedSession
}

// conversation is one agent.describe lists.
type conversation struct {
	ID    string `json:"session_id"`
	Title string `json:"title"`
	CWD   string `json:"cwd"`
	State string `json:"state"`
}

// storedSession is a closed session returned by host.sessions.
type storedSession struct {
	ID       string `json:"session_id"`
	Name     string `json:"name"`
	CWD      string `json:"cwd"`
	Modified int64  `json:"modified"`
	First    string `json:"first"`
}

func (s storedSession) label() string {
	if title := strings.TrimSpace(s.Name); title != "" {
		return title
	}
	first := strings.TrimSpace(strings.ReplaceAll(s.First, "\n", " "))
	if len(first) > storedFirstCutLen {
		first = strings.ToValidUTF8(first[:storedFirstCutLen], "") + "…"
	}
	return first
}

func (c conversation) state() string {
	return map[string]string{"asking": "waiting for an answer", "running": "working"}[c.State]
}

func (t *tool) markRecent(peer, sessionID string) {
	if peer == "" || sessionID == "" {
		return
	}
	t.mu.Lock()
	if t.recent == nil {
		t.recent = map[string]int64{}
	}
	t.seq++
	t.recent[peer+"\x00"+sessionID] = t.seq
	t.mu.Unlock()
}

func (t *tool) recentRank(peer, sessionID string) int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.recent == nil {
		return 0
	}
	return t.recent[peer+"\x00"+sessionID]
}

func (t *tool) run(ctx context.Context, action, agentID, session, folder, query, text string) (string, map[string]any, error) {
	switch action {
	case "list":
		return t.list(ctx, agentID, query), nil, nil
	case "read":
		peer, resolved, err := t.locateTarget(ctx, agentID, session)
		if err != nil {
			return "", nil, err
		}
		if resolved == "" {
			return "", nil, errors.New("agents: conversation is required for read (pick an id or title from list)")
		}
		out, err := t.read(ctx, peer, resolved)
		if err == nil {
			t.markRecent(peer, resolved)
		}
		return out, nil, err
	case "send":
		if strings.TrimSpace(text) == "" {
			return "", nil, errors.New("agents: text is required")
		}
		folder = strings.TrimSpace(folder)
		session = strings.TrimSpace(session)
		if session == "" && folder == "" {
			return "", nil, errors.New("agents: specify conversation (id or unique title from list) or folder (to start a new conversation) — refusing to guess an unrelated conversation")
		}
		if session == "" && folder != "" {
			peer, err := t.locate(ctx, agentID, "")
			if err != nil {
				return "", nil, err
			}
			var launched struct {
				SessionID string `json:"session_id"`
			}
			if err := t.mitosis.Call(ctx, peer, "host.launch", map[string]string{"cwd": folder}, &launched); err != nil {
				return "", nil, fmt.Errorf("agents: launch in %q failed: %w", folder, err)
			}
			if launched.SessionID == "" {
				return "", nil, errors.New("agents: host.launch returned no session_id")
			}
			out, details, err := t.send(ctx, peer, launched.SessionID, text)
			if err == nil {
				t.markRecent(peer, launched.SessionID)
			}
			return out, details, err
		}
		peer, resolved, err := t.locateTarget(ctx, agentID, session)
		if err != nil {
			return "", nil, err
		}
		out, details, err := t.send(ctx, peer, resolved, text)
		if err == nil {
			t.markRecent(peer, resolved)
		}
		return out, details, err
	}
	return "", nil, errors.New("agents: action must be list, read or send")
}

func (t *tool) list(ctx context.Context, agentFilter, query string) string {
	found, err := t.agents(ctx, true)
	if err != nil {
		return "Error listing agents: " + err.Error()
	}
	if len(found) == 0 {
		return "No other agent is reachable."
	}
	q := strings.ToLower(strings.TrimSpace(query))
	af := strings.ToLower(strings.TrimSpace(agentFilter))
	matchesQuery := func(machineName, id, cwd, title string) bool {
		if q == "" {
			return true
		}
		hay := strings.ToLower(machineName + " " + id + " " + cwd + " " + title)
		for _, tok := range strings.Fields(q) {
			if !strings.Contains(hay, tok) {
				return false
			}
		}
		return true
	}
	var lines []string
	for _, a := range found {
		if af != "" {
			full := strings.ToLower(a.peer + " " + a.name)
			if !strings.Contains(full, af) {
				continue
			}
		}
		openList := slices.Clone(a.conversations)
		slices.SortStableFunc(openList, func(x, y conversation) int {
			rx, ry := t.recentRank(a.peer, x.ID), t.recentRank(a.peer, y.ID)
			if rx != ry {
				return cmp.Compare(ry, rx)
			}
			return 0
		})
		storedList := slices.Clone(a.stored)
		slices.SortStableFunc(storedList, func(x, y storedSession) int {
			rx, ry := t.recentRank(a.peer, x.ID), t.recentRank(a.peer, y.ID)
			if rx != ry {
				return cmp.Compare(ry, rx)
			}
			return cmp.Compare(y.Modified, x.Modified)
		})

		var agentLines []string
		shown := 0
		for _, c := range openList {
			if !matchesQuery(a.name, c.ID, c.CWD, c.Title) {
				continue
			}
			if q != "" && shown >= maxQueryMatches {
				break
			}
			fields := []string{c.ID, c.CWD, c.Title, cmp.Or(c.state(), "idle")}
			agentLines = append(agentLines, "  "+strings.Join(slices.DeleteFunc(fields, func(field string) bool { return field == "" }), " · "))
			shown++
		}
		storedMatches := make([]storedSession, 0, len(storedList))
		for _, s := range storedList {
			if matchesQuery(a.name, s.ID, s.CWD, s.label()) {
				storedMatches = append(storedMatches, s)
			}
		}
		storedCap := maxStoredPreview
		if q != "" {
			storedCap = max(maxQueryMatches-shown, 0)
		}
		for i, s := range storedMatches {
			if i >= storedCap {
				break
			}
			fields := []string{s.ID, s.CWD, s.label(), "stored"}
			agentLines = append(agentLines, "  "+strings.Join(slices.DeleteFunc(fields, func(field string) bool { return field == "" }), " · "))
		}
		if extra := len(storedMatches) - min(len(storedMatches), storedCap); extra > 0 {
			if q == "" {
				agentLines = append(agentLines, fmt.Sprintf("  (+%d more stored — pass query=\"...\" to search, or folder=\"...\" on send to start fresh)", extra))
			} else {
				agentLines = append(agentLines, fmt.Sprintf("  (+%d more matching stored sessions)", extra))
			}
		}
		if q != "" && len(agentLines) == 0 {
			continue
		}
		lines = append(lines, "Agent "+a.peer+" · "+a.name)
		if len(agentLines) == 0 {
			lines = append(lines, "  no conversation open (pass folder=\"...\" on send to start a new one)")
		} else {
			lines = append(lines, agentLines...)
		}
	}
	if len(lines) == 0 {
		return fmt.Sprintf("No agent or conversation matches %q.", cmp.Or(query, agentFilter))
	}
	return strings.Join(lines, "\n")
}

// agents are the reachable agents, this machine's first, each with its conversations (excluding self).
// When includeStored is true, also fetches stored sessions via host.sessions (best-effort).
func (t *tool) agents(ctx context.Context, includeStored bool) ([]orbAgent, error) {
	machines, err := t.mitosis.Machines(ctx)
	if err != nil {
		return nil, err
	}
	self := t.mitosis.Self()
	listed := make([]*orbAgent, len(machines))
	var wg sync.WaitGroup
	for i, peer := range machines {
		wg.Go(func() {
			a := orbAgent{peer: peer}
			cursor := ""
			for range 32 {
				var page struct {
					Name   string
					Items  []conversation
					Cursor string
				}
				if err := t.mitosis.Call(ctx, peer, "agent.describe", map[string]string{"cursor": cursor}, &page); err != nil {
					return
				}
				a.name = cmp.Or(page.Name, a.name)
				a.conversations = append(a.conversations, slices.DeleteFunc(page.Items, func(c conversation) bool { return c.ID == self })...)
				if cursor = page.Cursor; cursor == "" {
					break
				}
			}
			if includeStored {
				openIDs := make(map[string]bool, len(a.conversations)+1)
				if self != "" {
					openIDs[self] = true
				}
				for _, c := range a.conversations {
					openIDs[c.ID] = true
				}
				sCursor := ""
				for range maxSessionPages {
					var sp struct {
						Host   string          `json:"host"`
						Items  []storedSession `json:"items"`
						Cursor string          `json:"cursor"`
					}
					if err := t.mitosis.Call(ctx, peer, "host.sessions", map[string]any{"cursor": sCursor}, &sp); err != nil {
						break
					}
					a.name = cmp.Or(a.name, sp.Host)
					for _, s := range sp.Items {
						if s.ID != "" && !openIDs[s.ID] {
							openIDs[s.ID] = true
							a.stored = append(a.stored, s)
						}
					}
					if sCursor = sp.Cursor; sCursor == "" {
						break
					}
				}
			}
			listed[i] = &a
		})
	}
	wg.Wait()
	var found []orbAgent
	for i, a := range listed {
		if a == nil {
			continue
		}
		if i == 0 {
			rawName := strings.TrimSpace(a.name)
			a.name = cmp.Or(a.name, "this machine") + " (this machine)"
			t.mu.Lock()
			t.home, t.machine = a.peer, strings.TrimSuffix(a.name, " (this machine)")
			if t.names == nil {
				t.names = map[string]string{}
			}
			t.names[a.peer] = cmp.Or(rawName, "this machine")
			t.mu.Unlock()
		} else {
			rawName := strings.TrimSpace(a.name)
			a.name = cmp.Or(a.name, "a connected device")
			if rawName != "" {
				t.mu.Lock()
				if t.names == nil {
					t.names = map[string]string{}
				}
				t.names[a.peer] = rawName
				t.mu.Unlock()
			}
		}
		found = append(found, *a)
	}
	return found, nil
}

// locateTarget resolves both peer and concrete session ID from agent + conversation (exact ID,
// unique ID prefix, or unique case-insensitive title match across open and stored sessions).
func (t *tool) locateTarget(ctx context.Context, agentID, session string) (string, string, error) {
	session = strings.TrimSpace(session)
	if session == "" {
		peer, err := t.locate(ctx, agentID, "")
		return peer, "", err
	}
	var peer string
	if agentID != "" {
		var err error
		peer, err = t.locate(ctx, agentID, "")
		if err != nil {
			return "", "", err
		}
	}
	found, err := t.agents(ctx, true)
	if err != nil {
		return "", "", err
	}
	type cand struct {
		peer, id string
	}
	var exactID, prefixID, exactTitle, subTitle []cand
	q := strings.ToLower(session)
	check := func(p, id, title string) {
		if id == session {
			exactID = append(exactID, cand{p, id})
			return
		}
		if strings.HasPrefix(id, session) {
			prefixID = append(prefixID, cand{p, id})
		}
		lt := strings.ToLower(strings.TrimSpace(title))
		if lt != "" && lt == q {
			exactTitle = append(exactTitle, cand{p, id})
		} else if lt != "" && strings.Contains(lt, q) {
			subTitle = append(subTitle, cand{p, id})
		}
	}
	for _, a := range found {
		if peer != "" && a.peer != peer {
			continue
		}
		for _, c := range a.conversations {
			check(a.peer, c.ID, c.Title)
		}
		for _, s := range a.stored {
			check(a.peer, s.ID, s.label())
		}
	}
	for _, bucket := range [][]cand{exactID, prefixID, exactTitle, subTitle} {
		if len(bucket) == 1 {
			return bucket[0].peer, bucket[0].id, nil
		}
		if len(bucket) > 1 {
			return "", "", fmt.Errorf("agents: %d conversations match %q; pass the exact session_id from list", len(bucket), session)
		}
	}
	if peer != "" {
		return peer, session, nil
	}
	return "", "", fmt.Errorf("agents: no conversation %q is reachable; list them again", session)
}

// locate is the agent a name, id or start of one names, or the one where a conversation from list is.
func (t *tool) locate(ctx context.Context, id, session string) (string, error) {
	if id == "" {
		if session == "" {
			return "", errors.New("agents: agent or conversation is required")
		}
		found, err := t.agents(ctx, true)
		if err != nil {
			return "", err
		}
		for _, a := range found {
			if slices.ContainsFunc(a.conversations, func(c conversation) bool { return c.ID == session }) ||
				slices.ContainsFunc(a.stored, func(s storedSession) bool { return s.ID == session }) {
				return a.peer, nil
			}
		}
		return "", fmt.Errorf("agents: no conversation %q is reachable; list them again", session)
	}
	machines, err := t.mitosis.Machines(ctx)
	if err != nil {
		return "", err
	}
	matches := slices.DeleteFunc(slices.Clone(machines), func(peer string) bool {
		return !strings.HasPrefix(peer, id) && !strings.HasPrefix(peer[strings.LastIndex(peer, ":")+1:], id)
	})
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return "", fmt.Errorf("agents: %d reachable agents match %q; list them again", len(matches), id)
	}
	// No peer ID prefix matched: resolve by device name from list.
	found, err := t.agents(ctx, false)
	if err != nil {
		return "", err
	}
	query := strings.ToLower(strings.TrimSpace(id))
	var exact, prefixed []string
	if query != "" {
		for _, a := range found {
			full := strings.ToLower(a.name)
			short := strings.TrimSuffix(full, " (this machine)")
			if full == query || short == query {
				exact = append(exact, a.peer)
			} else if strings.HasPrefix(short, query) {
				prefixed = append(prefixed, a.peer)
			}
		}
	}
	if len(exact) == 1 {
		return exact[0], nil
	}
	if len(exact) == 0 && len(prefixed) == 1 {
		return prefixed[0], nil
	}
	count := len(exact)
	if count == 0 {
		count = len(prefixed)
	}
	return "", fmt.Errorf("agents: %d reachable agents match %q; list them again", count, id)
}

// descriptor is what the tool reads of a conversation (agent.call inspect) and the session it
// answers for: the agent's default one when none was named.
type descriptor struct {
	SessionID  string `json:"session_id"`
	Name, CWD  string
	Generation string `json:"registration_generation"`
	Target     struct {
		Session   string `json:"session_id"`
		Revision  string `json:"session_revision"`
		Execution string `json:"execution_id"`
	}
	Input any `json:"input"`
}

func (d descriptor) state() string {
	switch {
	case d.Input != nil:
		return "waiting for an answer"
	case d.Target.Execution != "":
		return "working"
	}
	return "idle"
}

func (t *tool) inspect(ctx context.Context, peer, session string) (descriptor, error) {
	var d descriptor
	err := t.mitosis.Call(ctx, peer, "agent.call", map[string]any{"session_id": session, "method": "inspect", "args": map[string]any{}}, &d)
	if err == nil && d.SessionID == "" {
		err = errors.New("agents: that conversation is not ready for messages")
	}
	return d, err
}

// read looks at a conversation's last readTail messages and shows the last
// readShown of them with text: tool calls and output are left out.
const readTail, readShown = 30, 6

func (t *tool) read(ctx context.Context, peer, session string) (string, error) {
	d, err := t.inspect(ctx, peer, session)
	if err != nil {
		return "", err
	}
	var snapshot struct {
		ID       string            `json:"snapshot_id"`
		Messages []json.RawMessage `json:"messages"`
	}
	if err := t.mitosis.Call(ctx, peer, "events.subscribe", map[string]any{"session_id": d.SessionID, "tail": readTail}, &snapshot); err != nil {
		return "", err
	}
	_ = t.mitosis.Call(ctx, peer, "events.unsubscribe", map[string]string{"session_id": d.SessionID, "snapshot_id": snapshot.ID}, nil)
	var lines []string
	for _, raw := range snapshot.Messages {
		if line := messageLine(raw); line != "" {
			lines = append(lines, line)
		}
	}
	lines = lines[max(0, len(lines)-readShown):]
	return strings.Join(append([]string{"Conversation " + d.SessionID + " · state: " + d.state()}, lines...), "\n\n"), nil
}

// messageLine is a message as read shows it: who said it and its text.
func messageLine(raw json.RawMessage) string {
	message, err := ai.UnmarshalMessage(raw)
	if err != nil {
		return ""
	}
	var role, text string
	switch m := message.(type) {
	case *ai.UserMessage:
		role = "user"
		if m.Content.Text != nil {
			text = *m.Content.Text
		} else {
			text = ai.ContentText(m.Content.Blocks)
		}
	case *ai.AssistantMessage:
		role = "assistant"
		var parts []string
		for _, block := range m.Content {
			if b, ok := block.(*ai.TextContent); ok {
				parts = append(parts, b.Text)
			}
		}
		text = strings.Join(parts, "\n")
	default:
		return ""
	}
	if text = strings.TrimSpace(text); text == "" {
		return ""
	}
	if len(text) > 1200 {
		text = strings.ToValidUTF8(text[:1200], "") + " …"
	}
	return role + ": " + text
}

func (t *tool) send(ctx context.Context, peer, session, text string) (string, map[string]any, error) {
	d, err := t.inspect(ctx, peer, session)
	if err != nil {
		return "", nil, err
	}
	if self := t.mitosis.Self(); self != "" && d.SessionID == self {
		return "", nil, errors.New("agents: that is this conversation")
	}
	method, status, done := "prompt", "sent", "Sent to conversation "+d.SessionID+"."
	args := map[string]any{"text": t.formatOutgoing(ctx, text)}
	if d.Target.Execution != "" {
		method, status, args["execution_id"], done = "follow_up", "queued", d.Target.Execution, "Queued: conversation "+d.SessionID+" reads it after its current turn."
	}
	call := map[string]any{
		"session_id": d.SessionID, "method": method, "operation_id": protocol.NewID(), "args": args,
		"expected": map[string]string{"registration_generation": d.Generation, "session_revision": d.Target.Revision},
	}
	if err := t.mitosis.Call(ctx, peer, "agent.call", call, nil); err != nil {
		return "", nil, err
	}
	t.mu.Lock()
	peerName := t.names[peer]
	t.mu.Unlock()
	whoParts := slices.DeleteFunc([]string{peerName, strings.TrimSpace(d.Name)}, func(s string) bool { return s == "" })
	who := strings.Join(whoParts, " · ")
	if who == "" {
		who = peer[strings.LastIndex(peer, ":")+1:]
		if len(who) > 10 {
			who = who[:10]
		}
	}
	details := map[string]any{
		"who":     who,
		"peer":    peer,
		"session": d.SessionID,
		"status":  status,
	}
	return done, details, nil
}

// formatOutgoing wraps text with the standard incoming peer envelope so its
// recipient knows who wrote and can both render it as a peer exchange and reply.
func (t *tool) formatOutgoing(ctx context.Context, text string) string {
	t.mu.Lock()
	home, machine := t.home, t.machine
	t.mu.Unlock()
	self := t.mitosis.Self()
	var d descriptor
	if self != "" {
		_ = t.mitosis.Call(ctx, home, "conversation.describe", map[string]string{"session_id": self}, &d)
	}
	return exchange.FormatIncoming(home, self, d.Name, machine, text)
}

// reachable reports whether another conversation is reachable, looking at most
// every half minute: it decides whether the tool shows before each prompt.
func (t *tool) reachable(ctx context.Context) bool {
	t.mu.Lock()
	if time.Since(t.seen) < 30*time.Second {
		others := t.others
		t.mu.Unlock()
		return others
	}
	t.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	found, err := t.agents(ctx, false)
	if err != nil {
		return false
	}
	others := len(found) > 1 || len(found) == 1 && len(found[0].conversations) > 0
	t.mu.Lock()
	t.seen, t.others = time.Now(), others
	t.mu.Unlock()
	return others
}
