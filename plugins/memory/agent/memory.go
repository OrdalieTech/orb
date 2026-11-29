// Package agentmemory attaches Orb's OptChat timeline memory to an engine.Agent.
// The bundled memory extension delegates to the same Runtime.
package agentmemory

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	memorysdk "github.com/OrdalieTech/orb/plugins/memory"
)

const (
	maxWorkSummaryBytes = 480
	maxCommandPreview   = 80
	memoryHintLine      = "Use the `memory` tool (search, zoom, profile) to inspect older timeline entries or update the user profile."
	changesHeader       = "Memory updated by another session since last turn:"
)

var memoryToolSchema = ai.JSONSchema(`{
  "type": "object",
  "required": ["action"],
  "properties": {
    "action": {"type": "string", "enum": ["search", "zoom", "profile"], "description": "Operation to perform: search timeline/summaries, zoom into an entry or summary node (verbatim zoom includes timestamp, peer, and session), or edit USER PROFILE."},
    "query": {"type": "string", "description": "Search query for action=search, or fallback substring for action=profile remove."},
    "limit": {"type": "integer", "minimum": 1, "maximum": 50, "description": "Maximum search hits to return (default 20)."},
    "id": {"type": "integer", "minimum": 0, "description": "Entry ID for action=zoom."},
    "n": {"type": "integer", "minimum": 1, "description": "Span for action=zoom (1 for verbatim entry, power of 2 for summary node; default 1)."},
    "depth": {"type": "integer", "minimum": 1, "maximum": 3, "description": "Expansion depth for action=zoom on a summary node (default 1, max 3)."},
    "offset": {"type": "integer", "minimum": 0, "description": "Byte offset for paging a long verbatim entry in action=zoom (default 0)."},
    "op": {"type": "string", "enum": ["set", "add", "remove"], "description": "Profile mutation operation for action=profile."},
    "content": {"type": "string", "description": "Profile fact text for action=profile (add or set)."},
    "old_text": {"type": "string", "description": "Unique substring or profile entry ID to target for action=profile (set or remove)."}
  }
}`)

// Status summarizes the current state of the memory store and view.
type Status struct {
	Entries, Nodes, ProfileItems   int
	ViewBytes, HighBytes, LowBytes int
	Peer, Session                  string
}

// Option configures a Runtime.
type Option func(*Runtime)

func WithViewBytes(n int) Option                    { return func(r *Runtime) { r.viewBytes = n } }
func WithSummarizer(fn memorysdk.Summarizer) Option { return func(r *Runtime) { r.summarizer = fn } }
func WithPeer(peer string) Option                   { return func(r *Runtime) { r.peer = strings.TrimSpace(peer) } }
func WithSession(session string) Option {
	return func(r *Runtime) { r.session = strings.TrimSpace(session) }
}
func WithOnWrite(fn func()) Option { return func(r *Runtime) { r.onWrite = fn } }

// Runtime owns one session's frozen OptChat memory view, cross-session delta
// tracking, turn recording, background compaction, and the unified memory tool.
type Runtime struct {
	store      memorysdk.Store
	viewBytes  int
	summarizer memorysdk.Summarizer
	onWrite    func()

	metaMu  sync.RWMutex
	peer    string
	session string

	storeMu sync.Mutex

	stateMu      sync.RWMutex
	frozenPrompt string
	view         *memorysdk.View
	seenEntries  int
	seenProfile  map[string]string

	compMu    sync.Mutex
	compactor *memorysdk.Compactor
	compCtx   context.Context

	asyncMu sync.Mutex
	closed  bool
	wg      sync.WaitGroup
}

// New creates a memory Runtime over store.
func New(store memorysdk.Store, opts ...Option) (*Runtime, error) {
	if store == nil {
		return nil, fmt.Errorf("memory: store is required")
	}
	rt := &Runtime{store: store, viewBytes: memorysdk.DefaultViewBytes, seenProfile: make(map[string]string)}
	for _, opt := range opts {
		if opt != nil {
			opt(rt)
		}
	}
	rt.compactor = memorysdk.NewCompactor(store, rt.summarizer, rt.onWrite)
	return rt, nil
}

func (rt *Runtime) SetSession(sessionID string) {
	rt.metaMu.Lock()
	rt.session = strings.TrimSpace(sessionID)
	rt.metaMu.Unlock()
}

func (rt *Runtime) SetSummarizer(fn memorysdk.Summarizer) {
	rt.compMu.Lock()
	old, ctx := rt.compactor, rt.compCtx
	rt.summarizer = fn
	rt.compactor = memorysdk.NewCompactor(rt.store, fn, rt.onWrite)
	next := rt.compactor
	rt.compMu.Unlock()
	if old != nil {
		old.Stop()
	}
	if ctx != nil && next != nil {
		next.Start(ctx)
	}
}

func (rt *Runtime) StartCompactor(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	rt.compMu.Lock()
	rt.compCtx = ctx
	c := rt.compactor
	rt.compMu.Unlock()
	if c != nil {
		c.Start(ctx)
	}
}

func (rt *Runtime) CompactNow(ctx context.Context) (int, error) {
	rt.compMu.Lock()
	c := rt.compactor
	rt.compMu.Unlock()
	if c == nil {
		return 0, nil
	}
	return c.CompactOnce(ctx, 32)
}

func (rt *Runtime) Load(ctx context.Context) error {
	rt.storeMu.Lock()
	profile, err := rt.store.GetProfile(ctx)
	var view *memorysdk.View
	if err == nil {
		view, err = memorysdk.BuildView(ctx, rt.store, nil, rt.viewBytes)
	}
	rt.storeMu.Unlock()
	if err != nil {
		return err
	}
	frozen := renderFrozenSection(profile, view)
	seenProf := profileSnapshot(profile)

	rt.stateMu.Lock()
	rt.frozenPrompt, rt.view, rt.seenEntries, rt.seenProfile = frozen, view, view.EntryCount, seenProf
	rt.stateMu.Unlock()
	return nil
}

func (rt *Runtime) SystemPrompt(base string) string {
	rt.stateMu.RLock()
	frozen := rt.frozenPrompt
	rt.stateMu.RUnlock()
	if frozen == "" {
		return base
	}
	if base == "" {
		return frozen
	}
	return base + "\n\n" + frozen
}

func (rt *Runtime) Changes(ctx context.Context) (string, error) {
	rt.stateMu.RLock()
	lastEntries := rt.seenEntries
	rt.stateMu.RUnlock()

	count, err := rt.store.EntryCount(ctx)
	if err != nil {
		return "", err
	}
	var newEntries []memorysdk.Entry
	if count > lastEntries {
		if newEntries, err = rt.store.ListEntries(ctx, lastEntries, -1); err != nil {
			return "", err
		}
	}
	profile, err := rt.store.GetProfile(ctx)
	if err != nil {
		return "", err
	}
	currentProf := profileSnapshot(profile)

	rt.stateMu.Lock()
	var lines, profLines []string
	for _, e := range newEntries {
		if e.ID >= rt.seenEntries {
			lines = append(lines, fmt.Sprintf("+ %d+1: %s", e.ID, truncateUTF8(memorysdk.FormatEntryLine(e), 240)))
		}
	}
	for id, content := range currentProf {
		if rt.seenProfile[id] != content {
			profLines = append(profLines, "+ USER PROFILE: "+content)
		}
	}
	for id, content := range rt.seenProfile {
		if _, ok := currentProf[id]; !ok {
			profLines = append(profLines, "- USER PROFILE: "+content)
		}
	}
	slices.Sort(profLines)
	lines = append(lines, profLines...)
	rt.seenEntries = max(rt.seenEntries, count)
	rt.seenProfile = currentProf
	rt.stateMu.Unlock()

	if len(lines) == 0 {
		return "", nil
	}
	return changesHeader + "\n" + strings.Join(lines, "\n"), nil
}

func (rt *Runtime) RecordTurn(ctx context.Context, messages []ai.Message) error {
	if len(messages) == 0 {
		return nil
	}
	rt.metaMu.RLock()
	peer, session := rt.peer, rt.session
	rt.metaMu.RUnlock()

	toAppend := extractTurnEntries(messages, peer, session)
	if len(toAppend) == 0 {
		return nil
	}

	rt.storeMu.Lock()
	lastID := -1
	for _, e := range toAppend {
		saved, err := rt.store.AppendEntry(ctx, e)
		if err != nil {
			rt.storeMu.Unlock()
			return err
		}
		lastID = saved.ID
	}
	rt.storeMu.Unlock()

	if lastID >= 0 {
		rt.stateMu.Lock()
		rt.seenEntries = max(rt.seenEntries, lastID+1)
		rt.stateMu.Unlock()
	}
	if rt.onWrite != nil {
		rt.onWrite()
	}
	rt.compMu.Lock()
	c := rt.compactor
	rt.compMu.Unlock()
	if c != nil {
		c.Trigger()
	}
	return nil
}

func (rt *Runtime) RecordTurnAsync(messages []ai.Message) {
	if len(messages) == 0 {
		return
	}
	cp := slices.Clone(messages)

	rt.asyncMu.Lock()
	if rt.closed {
		rt.asyncMu.Unlock()
		return
	}
	rt.wg.Add(1)
	rt.asyncMu.Unlock()

	go func() {
		defer rt.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = rt.RecordTurn(ctx, cp)
	}()
}

func (rt *Runtime) Wait() { rt.wg.Wait() }

func (rt *Runtime) Close() {
	rt.asyncMu.Lock()
	rt.closed = true
	rt.asyncMu.Unlock()
	rt.wg.Wait()
	rt.compMu.Lock()
	c := rt.compactor
	rt.compMu.Unlock()
	if c != nil {
		c.Stop()
	}
}

func (rt *Runtime) Status(ctx context.Context) (Status, error) {
	entries, err := rt.store.EntryCount(ctx)
	if err != nil {
		return Status{}, err
	}
	nodes, err := rt.store.ListNodes(ctx)
	if err != nil {
		return Status{}, err
	}
	profile, err := rt.store.GetProfile(ctx)
	if err != nil {
		return Status{}, err
	}
	view, err := memorysdk.BuildView(ctx, rt.store, nil, rt.viewBytes)
	if err != nil {
		return Status{}, err
	}
	rt.metaMu.RLock()
	peer, session := rt.peer, rt.session
	rt.metaMu.RUnlock()
	return Status{
		Entries: entries, Nodes: len(nodes), ProfileItems: len(profile),
		ViewBytes: view.Bytes, HighBytes: view.HighBytes, LowBytes: view.LowBytes,
		Peer: peer, Session: session,
	}, nil
}

func (rt *Runtime) ViewText(ctx context.Context) (string, error) {
	profile, err := rt.store.GetProfile(ctx)
	if err != nil {
		return "", err
	}
	view, err := memorysdk.BuildView(ctx, rt.store, nil, rt.viewBytes)
	if err != nil {
		return "", err
	}
	return renderFrozenSection(profile, view), nil
}

func (rt *Runtime) Tools() []engine.AgentTool {
	return []engine.AgentTool{
		engine.AgentToolFunc{
			AgentToolSpec: engine.AgentToolSpec{
				Name:          "memory",
				Label:         "Memory",
				Description:   "Search, zoom, inspect dates in the OptChat memory timeline, or update the curated USER PROFILE.",
				Parameters:    memoryToolSchema,
				ExecutionMode: engine.ToolExecutionSequential,
			},
			Run: rt.runMemoryTool,
		},
	}
}

func (rt *Runtime) runMemoryTool(ctx context.Context, _ string, raw any, _ engine.AgentToolUpdateCallback) (engine.AgentToolResult, error) {
	var in struct {
		Action  string `json:"action"`
		Query   string `json:"query"`
		Limit   int    `json:"limit"`
		ID      int    `json:"id"`
		N       int    `json:"n"`
		Depth   int    `json:"depth"`
		Offset  int    `json:"offset"`
		Op      string `json:"op"`
		Content string `json:"content"`
		OldText string `json:"old_text"`
	}
	if err := decode(raw, &in); err != nil {
		return engine.AgentToolResult{}, err
	}
	switch strings.ToLower(strings.TrimSpace(in.Action)) {
	case "search":
		q := strings.TrimSpace(in.Query)
		if q == "" {
			return engine.AgentToolResult{}, fmt.Errorf("memory search: query is required")
		}
		hits, err := memorysdk.Search(ctx, rt.store, q, in.Limit)
		if err != nil {
			return engine.AgentToolResult{}, err
		}
		if len(hits) == 0 {
			return textResult("No memory matches found."), nil
		}
		lines := make([]string, len(hits))
		for i, h := range hits {
			ts := ""
			if !h.TS.IsZero() {
				ts = h.TS.UTC().Format("2006-01-02T15:04Z") + " "
			}
			lines[i] = fmt.Sprintf("%s %s%s", h.Ref, ts, h.Snippet)
		}
		return textResult(strings.Join(lines, "\n")), nil
	case "zoom":
		out, err := memorysdk.Zoom(ctx, rt.store, in.ID, max(in.N, 1), max(in.Depth, 1), max(in.Offset, 0))
		if err != nil {
			return engine.AgentToolResult{}, err
		}
		return textResult(out), nil
	case "profile":
		return rt.runProfileAction(ctx, in.Op, in.Content, in.OldText, in.Query)
	default:
		return engine.AgentToolResult{}, fmt.Errorf("memory: unsupported action %q (expected search, zoom, or profile)", in.Action)
	}
}

func (rt *Runtime) runProfileAction(ctx context.Context, op, content, oldText, query string) (engine.AgentToolResult, error) {
	op = strings.ToLower(strings.TrimSpace(op))
	content = strings.TrimSpace(content)
	if oldText = strings.TrimSpace(oldText); oldText == "" {
		oldText = strings.TrimSpace(query)
	}

	rt.storeMu.Lock()
	defer rt.storeMu.Unlock()

	entries, err := rt.store.GetProfile(ctx)
	if err != nil {
		return engine.AgentToolResult{}, err
	}

	now := time.Now().UTC()
	var next []memorysdk.ProfileEntry
	var msg string

	switch op {
	case "add", "set":
		if op == "set" && content == "" {
			return engine.AgentToolResult{}, fmt.Errorf("memory profile set: content is required")
		}
		if op == "add" || oldText == "" {
			added, entry, err := memorysdk.ProfileAdd(entries, content, now)
			if err != nil {
				return engine.AgentToolResult{}, err
			}
			next, msg = added, fmt.Sprintf("Profile entry saved (%s).", entry.ID)
		} else {
			targetID, err := findProfileTargetID(entries, oldText)
			if err != nil {
				return engine.AgentToolResult{}, fmt.Errorf("memory profile set: %w", err)
			}
			updated, entry, err := memorysdk.ProfileSet(entries, targetID, content, now)
			if err != nil {
				return engine.AgentToolResult{}, err
			}
			next, msg = updated, fmt.Sprintf("Profile entry updated (%s).", entry.ID)
		}
	case "remove":
		if oldText == "" {
			return engine.AgentToolResult{}, fmt.Errorf("memory profile remove: old_text is required")
		}
		targetID, err := findProfileTargetID(entries, oldText)
		if err != nil {
			return engine.AgentToolResult{}, fmt.Errorf("memory profile remove: %w", err)
		}
		removed, ok := memorysdk.ProfileRemove(entries, targetID)
		if !ok {
			return engine.AgentToolResult{}, fmt.Errorf("memory profile remove: entry %q not found", targetID)
		}
		next, msg = removed, fmt.Sprintf("Profile entry removed (%s).", targetID)
	default:
		return engine.AgentToolResult{}, fmt.Errorf("memory profile: unsupported op %q (expected add, set, or remove)", op)
	}

	if err := rt.store.SaveProfile(ctx, next); err != nil {
		return engine.AgentToolResult{}, err
	}
	rt.stateMu.Lock()
	rt.seenProfile = profileSnapshot(next)
	rt.stateMu.Unlock()
	if rt.onWrite != nil {
		rt.onWrite()
	}
	return textResult(msg), nil
}

func findProfileTargetID(entries []memorysdk.ProfileEntry, selector string) (string, error) {
	if selector = strings.TrimSpace(selector); selector == "" {
		return "", fmt.Errorf("selector is required")
	}
	lower := strings.ToLower(selector)
	var matches []string
	for _, e := range entries {
		if e.ID == selector {
			return e.ID, nil
		}
		if strings.Contains(strings.ToLower(e.Content), lower) {
			matches = append(matches, e.ID)
		}
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("no profile entry matches %q", selector)
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("multiple profile entries match %q; use a more specific substring", selector)
	}
}

// Attach loads a frozen snapshot and attaches the unified memory tool to a plain Agent.
func Attach(ctx context.Context, target *engine.Agent, store memorysdk.Store, opts ...Option) error {
	if target == nil {
		return fmt.Errorf("memory: agent is required")
	}
	rt, err := New(store, opts...)
	if err != nil {
		return err
	}
	if err := rt.Load(ctx); err != nil {
		return err
	}
	state := target.State()
	tools := rt.Tools()
	for _, existing := range state.Tools {
		for _, added := range tools {
			if existing.Spec().Name == added.Spec().Name {
				return fmt.Errorf("memory: tool %q is already registered", added.Spec().Name)
			}
		}
	}
	if prompt := rt.SystemPrompt(""); prompt != "" {
		target.SetMessages(append(state.Messages, &ai.SystemMessage{
			Sections:  ai.SystemPromptSections{{Name: "memory", Text: &prompt}},
			Timestamp: time.Now().UnixMilli(),
		}))
	}
	target.SetTools(append(state.Tools, tools...))
	return nil
}

func renderFrozenSection(profile []memorysdk.ProfileEntry, view *memorysdk.View) string {
	var sections []string
	if profText := memorysdk.RenderProfile(profile); profText != "" {
		sections = append(sections, fmt.Sprintf("USER PROFILE [%d/%d chars]\n%s",
			utf8.RuneCountInString(profText), memorysdk.ProfileMaxChars, profText))
	}
	body := memoryHintLine
	if view != nil && len(view.Lines) > 0 {
		body = view.Render()
	}
	sections = append(sections, "<memory_view>\n"+body+"\n</memory_view>")
	return strings.Join(sections, "\n\n")
}

func profileSnapshot(entries []memorysdk.ProfileEntry) map[string]string {
	out := make(map[string]string, len(entries))
	for _, e := range entries {
		if c := strings.TrimSpace(e.Content); c != "" {
			out[e.ID] = c
		}
	}
	return out
}

func extractTurnEntries(messages []ai.Message, peer, session string) []memorysdk.Entry {
	now := time.Now().UTC()
	toolErrors := make(map[string]bool)
	for _, raw := range messages {
		if tr, ok := raw.(*ai.ToolResultMessage); ok && tr != nil && tr.IsError {
			toolErrors[tr.ToolCallID] = true
		}
	}

	var userTexts, workParts []string
	var lastTalk string
	for _, raw := range messages {
		switch msg := raw.(type) {
		case *ai.UserMessage:
			if msg != nil {
				if txt := extractUserText(msg.Content); txt != "" {
					userTexts = append(userTexts, txt)
				}
			}
		case *ai.AssistantMessage:
			if msg != nil {
				txt, calls := extractAssistantParts(msg.Content, toolErrors)
				workParts = append(workParts, calls...)
				if txt != "" {
					lastTalk = txt
				}
			}
		}
	}

	mk := func(kind memorysdk.EntryKind, text string) memorysdk.Entry {
		return memorysdk.Entry{Kind: kind, Text: text, Peer: peer, Session: session, TS: now}
	}
	var entries []memorysdk.Entry
	for _, u := range userTexts {
		entries = append(entries, mk(memorysdk.KindUser, u))
	}
	if work := formatCompactWork(workParts, peer, session); work != "" {
		entries = append(entries, mk(memorysdk.KindWork, work))
	}
	if lastTalk != "" {
		entries = append(entries, mk(memorysdk.KindTalk, lastTalk))
	}
	return entries
}

func extractUserText(content ai.UserContent) string {
	if content.Text != nil {
		return strings.TrimSpace(*content.Text)
	}
	var parts []string
	for _, block := range content.Blocks {
		if tb, ok := block.(*ai.TextContent); ok && tb != nil {
			if t := strings.TrimSpace(tb.Text); t != "" {
				parts = append(parts, t)
			}
		}
	}
	return strings.Join(parts, "\n")
}

func extractAssistantParts(content ai.AssistantContent, toolErrors map[string]bool) (string, []string) {
	var textParts, workParts []string
	for _, block := range content {
		switch b := block.(type) {
		case *ai.TextContent:
			if b != nil {
				if t := strings.TrimSpace(b.Text); t != "" {
					textParts = append(textParts, t)
				}
			}
		case *ai.ToolCall:
			if b != nil {
				workParts = append(workParts, summarizeToolCall(*b, toolErrors[b.ID]))
			}
		}
	}
	return strings.Join(textParts, "\n"), workParts
}

func summarizeToolCall(tc ai.ToolCall, isErr bool) string {
	name := strings.TrimSpace(tc.Name)
	if name == "" {
		name = "tool"
	}
	if target := extractToolTarget(tc.Arguments); target != "" {
		name += "(" + target + ")"
	}
	if isErr {
		name += "[ERR]"
	}
	return name
}

func extractToolTarget(args map[string]any) string {
	for _, key := range []string{"path", "file_path", "file", "target", "url", "pattern", "query", "action", "command"} {
		if v, ok := args[key].(string); ok {
			if v = strings.Join(strings.Fields(v), " "); v != "" {
				return truncateUTF8(v, maxCommandPreview)
			}
		}
	}
	return ""
}

func formatCompactWork(parts []string, peer, session string) string {
	if len(parts) == 0 {
		return ""
	}
	suffix := ""
	if peer != "" || session != "" {
		suffix = fmt.Sprintf(" [%s, %s]", peer, session)
	}
	budget := maxWorkSummaryBytes - len(suffix)
	if budget < 32 {
		budget, suffix = maxWorkSummaryBytes, ""
	}
	body := strings.Join(parts, "; ")
	if len(body) > budget {
		const ellipsis = "…"
		body = strings.TrimRight(truncateUTF8(body, budget-len(ellipsis)), " ;,") + ellipsis
	}
	return body + suffix
}

func truncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		if maxBytes <= 0 {
			return ""
		}
		return s
	}
	n := maxBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func decode(raw, target any) error {
	var data []byte
	switch v := raw.(type) {
	case json.RawMessage:
		data = v
	case []byte:
		data = v
	default:
		var err error
		if data, err = json.Marshal(raw); err != nil {
			return fmt.Errorf("invalid tool arguments: %w", err)
		}
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("invalid tool arguments: %w", err)
	}
	return nil
}

func textResult(text string) engine.AgentToolResult {
	return engine.AgentToolResult{Content: ai.ToolResultContent{&ai.TextContent{Text: text}}}
}
