package antigravity

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	work "github.com/OrdalieTech/orb/plugins/activity"
)

var errNoUI = errors.New("no interactive UI available for permission approval")

// Options configures an Antigravity ACP Driver bound to one Orb session.
type Options struct {
	Manager         *session.SessionManager
	CWD             string
	Env             []string
	SkipPermissions bool
	Ask             func(ctx context.Context, title string, choices []string) (string, error)
	Activity        func(work.Record)
	OnModels        func([]ai.Model)
	spawn           processSpawner // injectable for pure-Go & WASM tests
}

// Driver manages a single unmodified `agy acp` subprocess for one Orb session,
// preserving full pi-compatible JSONL portability across model switches.
type Driver struct {
	opts Options

	mu              sync.Mutex
	proc            *acpProcess
	rpc             *rpcClient
	procCancel      context.CancelFunc
	sessionID       string
	sessionCWD      string
	currentModel    string
	currentThought  string
	availableModels []ai.Model
	thoughtOptions  []string
	lastSyncedLeaf  string
	lastSyncedCount int
	closed          bool
	activeTurnMu    sync.Mutex
	activeTurn      *turnStream
}

// New constructs a Driver with the provided options.
func New(opts Options) (*Driver, error) {
	if opts.spawn == nil {
		opts.spawn = spawnAgyACP
	}
	return &Driver{opts: opts}, nil
}

// Close shuts down the `agy acp` subprocess cleanly.
func (d *Driver) Close() error {
	d.mu.Lock()
	d.closed = true
	proc, rpc, cancel, sid := d.proc, d.rpc, d.procCancel, d.sessionID
	d.proc, d.rpc, d.procCancel, d.sessionID = nil, nil, nil, ""
	d.mu.Unlock()

	if rpc != nil && sid != "" {
		cctx, ccancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = rpc.Call(cctx, "session/close", map[string]any{"sessionId": sid}, nil)
		ccancel()
	}
	if cancel != nil {
		cancel()
	}
	if proc != nil && proc.close != nil {
		return proc.close()
	}
	return nil
}

func (d *Driver) resetProcess() {
	d.mu.Lock()
	proc, cancel := d.proc, d.procCancel
	d.proc, d.rpc, d.procCancel = nil, nil, nil
	d.sessionID, d.currentModel, d.currentThought = "", "", ""
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if proc != nil && proc.close != nil {
		_ = proc.close()
	}
}

func (d *Driver) ensureInitialized(ctx context.Context) (*rpcClient, error) {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil, errors.New("antigravity driver closed")
	}
	if d.rpc != nil {
		select {
		case <-d.rpc.Done():
			// Process died: fall through and respawn cleanly.
		default:
			rpc := d.rpc
			d.mu.Unlock()
			return rpc, nil
		}
	}
	d.mu.Unlock()

	d.resetProcess()

	cwd := d.cwd()
	procCtx, procCancel := context.WithCancel(context.Background())
	proc, err := d.opts.spawn(procCtx, cwd, d.opts.Env, d.opts.SkipPermissions)
	if err != nil {
		procCancel()
		return nil, err
	}
	rpc := newRPCClient(procCtx, proc.stdout, proc.stdin, d.handleNotify, d.handleServerRequest)

	initCtx, initCancel := context.WithTimeout(ctx, 20*time.Second)
	defer initCancel()
	var initRes struct {
		ProtocolVersion int `json:"protocolVersion"`
	}
	if err := rpc.Call(initCtx, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{},
		"clientInfo":         map[string]any{"name": "orb", "version": "1.0.0"},
	}, &initRes); err != nil {
		procCancel()
		if proc.close != nil {
			_ = proc.close()
		}
		return nil, formatActionableError(err)
	}

	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		procCancel()
		if proc.close != nil {
			_ = proc.close()
		}
		return nil, errors.New("antigravity driver closed")
	}
	d.proc, d.rpc, d.procCancel = proc, rpc, procCancel
	d.mu.Unlock()
	return rpc, nil
}

func (d *Driver) cwd() string {
	if d.opts.CWD != "" {
		return d.opts.CWD
	}
	if d.opts.Manager != nil {
		return d.opts.Manager.GetCWD()
	}
	return ""
}

// Loop executes one or more user/steering/follow-up turns on the official `agy acp`
// runtime while emitting standard pi-compatible Orb AgentEvents and preserving full
// session portability.
func (d *Driver) Loop(
	ctx context.Context,
	prompts engine.AgentMessages,
	agentContext engine.AgentContext,
	config engine.AgentLoopConfig,
	emit engine.EventSink,
) error {
	if emit == nil {
		emit = func(context.Context, engine.AgentEvent) error { return nil }
	}
	sendEv := func(ev engine.AgentEvent) { _ = emit(ctx, ev) }
	sendEv(engine.AgentStartEvent{})

	var activeModel ai.Model
	if config.Model != nil {
		activeModel = *config.Model
	}
	var reasoning ai.ThinkingLevel
	if config.Reasoning != nil {
		reasoning = *config.Reasoning
	}

	var generated engine.AgentMessages
	pending := prompts
	history := append(engine.AgentMessages(nil), agentContext.Messages...)

	for len(pending) > 0 {
		for _, m := range pending {
			sendEv(engine.MessageStartEvent{Message: m})
			sendEv(engine.MessageEndEvent{Message: m})
			generated = append(generated, m)
		}

		sendEv(engine.TurnStartEvent{})
		turnMsgs, turnErr := d.runOneTurn(ctx, pending, history, activeModel, reasoning, sendEv)
		generated = append(generated, turnMsgs...)
		history = append(history, pending...)
		history = append(history, turnMsgs...)

		if turnErr != nil {
			errMsg := buildErrorAssistantMessage(activeModel, turnErr)
			sendEv(engine.MessageStartEvent{Message: errMsg})
			sendEv(engine.MessageEndEvent{Message: errMsg})
			sendEv(engine.TurnEndEvent{Message: errMsg})
			generated = append(generated, errMsg)
			sendEv(engine.AgentEndEvent{Messages: generated})
			return nil
		}

		var finalAssistant engine.AgentMessage
		var toolResults []*ai.ToolResultMessage
		for _, m := range turnMsgs {
			switch v := m.(type) {
			case ai.AssistantMessage:
				finalAssistant = v
			case *ai.AssistantMessage:
				if v != nil {
					finalAssistant = *v
				}
			case ai.ToolResultMessage:
				cp := v
				toolResults = append(toolResults, &cp)
			case *ai.ToolResultMessage:
				if v != nil {
					toolResults = append(toolResults, v)
				}
			}
		}
		sendEv(engine.TurnEndEvent{Message: finalAssistant, ToolResults: toolResults})

		pending = nil
		if ctx.Err() == nil && config.GetSteeringMessages != nil {
			if steer, err := config.GetSteeringMessages(ctx); err == nil && len(steer) > 0 {
				pending = steer
			}
		}
		if len(pending) == 0 && ctx.Err() == nil && config.GetFollowUpMessages != nil {
			if follow, err := config.GetFollowUpMessages(ctx); err == nil && len(follow) > 0 {
				pending = follow
			}
		}
	}

	sendEv(engine.AgentEndEvent{Messages: generated})
	return nil
}

func (d *Driver) runOneTurn(
	ctx context.Context,
	prompts engine.AgentMessages,
	history engine.AgentMessages,
	model ai.Model,
	reasoning ai.ThinkingLevel,
	emit func(engine.AgentEvent),
) (engine.AgentMessages, error) {
	rpc, err := d.ensureInitialized(ctx)
	if err != nil {
		return nil, err
	}

	sid, handoff, err := d.ensureSession(ctx, rpc, history)
	if err != nil {
		return nil, err
	}

	// Apply requested model and thinking level cleanly per turn.
	if err := d.syncModelAndThinking(ctx, rpc, sid, model, reasoning); err != nil {
		return nil, err
	}

	ts := newTurnStream(model, emit, d.opts.Activity)
	d.activeTurnMu.Lock()
	d.activeTurn = ts
	d.activeTurnMu.Unlock()
	detachTurn := func() {
		d.activeTurnMu.Lock()
		if d.activeTurn == ts {
			d.activeTurn = nil
		}
		d.activeTurnMu.Unlock()
		ts.closeActivities()
	}
	defer detachTurn()

	// Propagate cancellation to `agy acp` via session/cancel.
	promptCtx, promptCancel := context.WithCancel(ctx)
	defer promptCancel()
	cancelDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = rpc.Notify("session/cancel", map[string]any{"sessionId": sid})
		case <-cancelDone:
		}
	}()

	var promptRes struct {
		StopReason string `json:"stopReason"`
		Usage      *struct {
			InputTokens       int64 `json:"inputTokens"`
			OutputTokens      int64 `json:"outputTokens"`
			CachedReadTokens  int64 `json:"cachedReadTokens"`
			CachedWriteTokens int64 `json:"cachedWriteTokens"`
			ThoughtTokens     int64 `json:"thoughtTokens"`
			TotalTokens       int64 `json:"totalTokens"`
		} `json:"usage"`
	}
	blocks := buildPromptBlocks(prompts, handoff)
	callErr := rpc.Call(promptCtx, "session/prompt", map[string]any{
		"sessionId": sid,
		"prompt":    blocks,
	}, &promptRes)
	close(cancelDone)

	if callErr != nil {
		if ctx.Err() != nil {
			// User aborted cleanly: detach & close in-flight tool calls BEFORE resetting
			// and finalizing so no late notification can leak a pending tool call.
			detachTurn()
			d.resetProcess()
			return ts.finalize("aborted", nil, history, prompts, d.recordContext, d.saveBinding, sid, model), nil
		}
		// Process crash or broken pipe: reset so the next turn respawns cleanly.
		detachTurn()
		if !IsAuthRequired(callErr) {
			d.resetProcess()
		}
		return nil, formatActionableError(callErr)
	}
	detachTurn()

	var usage *ai.Usage
	if promptRes.Usage != nil {
		usage = &ai.Usage{
			Input:       promptRes.Usage.InputTokens,
			Output:      promptRes.Usage.OutputTokens,
			CacheRead:   promptRes.Usage.CachedReadTokens,
			CacheWrite:  promptRes.Usage.CachedWriteTokens,
			TotalTokens: promptRes.Usage.TotalTokens,
		}
	}
	return ts.finalize(promptRes.StopReason, usage, history, prompts, d.recordContext, d.saveBinding, sid, model), nil
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (d *Driver) ensureSession(ctx context.Context, rpc *rpcClient, history engine.AgentMessages) (sid string, handoff string, err error) {
	cwd := d.cwd()
	curLeaf := ""
	if d.opts.Manager != nil {
		curLeaf = derefString(d.opts.Manager.GetLeafID())
	}

	// Check whether our live in-memory session still matches the current branch cleanly.
	d.mu.Lock()
	liveSID, liveCWD, syncedCount := d.sessionID, d.sessionCWD, d.lastSyncedCount
	d.mu.Unlock()
	if liveSID != "" && liveCWD == cwd && len(history) == syncedCount {
		return liveSID, "", nil
	}

	// Check persisted `antigravity.state` on the current branch for seamless resume after restart.
	// loadBinding walks only the active branch, and MessageCount == len(history) guarantees
	// no intervening turns from another executor occurred since the binding was saved.
	if persisted, ok := d.loadBinding(); ok && persisted.SessionID != "" && persisted.CWD == cwd && persisted.MessageCount == len(history) {
		var resumeRes struct {
			ConfigOptions []acpConfigOption `json:"configOptions"`
			Models        struct {
				AvailableModels []acpAvailableModel `json:"availableModels"`
			} `json:"models"`
		}
		rctx, rcancel := context.WithTimeout(ctx, 12*time.Second)
		rerr := rpc.Call(rctx, "session/resume", map[string]any{
			"sessionId":  persisted.SessionID,
			"cwd":        cwd,
			"mcpServers": []any{},
		}, &resumeRes)
		rcancel()
		if rerr == nil {
			d.updateSessionMetadata(persisted.SessionID, cwd, resumeRes.ConfigOptions, resumeRes.Models.AvailableModels, len(history), curLeaf)
			return persisted.SessionID, "", nil
		}
		// Resume failed (e.g. session pruned on disk or server doesn't hold it):
		// transparently fall through to session/new with portable handoff!
	}

	// Start a fresh `agy acp` session; if this Orb session already has prior turns
	// (e.g. switched from Claude/GPT/Gemini API or branched via /tree), attach a
	// concise portable handoff so context carries over seamlessly.
	var newRes struct {
		SessionID     string            `json:"sessionId"`
		ConfigOptions []acpConfigOption `json:"configOptions"`
		Models        struct {
			AvailableModels []acpAvailableModel `json:"availableModels"`
			CurrentModelID  string              `json:"currentModelId"`
		} `json:"models"`
	}
	nctx, ncancel := context.WithTimeout(ctx, 15*time.Second)
	defer ncancel()
	if err := rpc.Call(nctx, "session/new", map[string]any{
		"cwd":        cwd,
		"mcpServers": []any{},
	}, &newRes); err != nil {
		return "", "", formatActionableError(err)
	}
	if newRes.SessionID == "" {
		return "", "", errors.New("antigravity: session/new returned empty sessionId")
	}

	d.updateSessionMetadata(newRes.SessionID, cwd, newRes.ConfigOptions, newRes.Models.AvailableModels, len(history), curLeaf)
	return newRes.SessionID, buildHandoffPreamble(history), nil
}

func (d *Driver) updateSessionMetadata(sid, cwd string, cfgOpts []acpConfigOption, avail []acpAvailableModel, msgCount int, leafID string) {
	models := parseACPModels(cfgOpts, avail)
	var curModel, curThought string
	var thoughtOpts []string
	for _, opt := range cfgOpts {
		switch {
		case opt.ID == "model" || opt.Category == "model":
			curModel = opt.CurrentValue
		case opt.ID == "thought_level" || opt.Category == "thought_level":
			curThought = opt.CurrentValue
			for _, o := range opt.Options {
				thoughtOpts = append(thoughtOpts, strings.ToLower(o.Value))
			}
		}
	}

	d.mu.Lock()
	d.sessionID = sid
	d.sessionCWD = cwd
	d.currentModel = curModel
	d.currentThought = curThought
	d.lastSyncedCount = msgCount
	d.lastSyncedLeaf = leafID
	if len(models) > 0 {
		d.availableModels = models
	}
	if len(thoughtOpts) > 0 {
		d.thoughtOptions = thoughtOpts
	}
	onModels := d.opts.OnModels
	d.mu.Unlock()

	if onModels != nil && len(models) > 0 {
		onModels(models)
	}
}

func (d *Driver) syncModelAndThinking(ctx context.Context, rpc *rpcClient, sid string, model ai.Model, reasoning ai.ThinkingLevel) error {
	wantModel := strings.TrimSpace(model.ID)
	d.mu.Lock()
	curModel := d.currentModel
	curThought := d.currentThought
	thoughtOpts := append([]string(nil), d.thoughtOptions...)
	d.mu.Unlock()

	if wantModel != "" && wantModel != curModel {
		var res struct {
			ConfigOptions []acpConfigOption `json:"configOptions"`
		}
		if err := rpc.Call(ctx, "session/set_config_option", map[string]any{
			"sessionId": sid,
			"configId":  "model",
			"value":     wantModel,
		}, &res); err == nil {
			d.mu.Lock()
			d.currentModel = wantModel
			for _, opt := range res.ConfigOptions {
				if opt.ID == "thought_level" || opt.Category == "thought_level" {
					d.currentThought = opt.CurrentValue
					curThought = opt.CurrentValue
					thoughtOpts = nil
					for _, o := range opt.Options {
						thoughtOpts = append(thoughtOpts, strings.ToLower(o.Value))
					}
					d.thoughtOptions = thoughtOpts
				}
			}
			d.mu.Unlock()
		}
	}

	if wantThought := mapThinkingToACP(reasoning, thoughtOpts); wantThought != "" && wantThought != curThought {
		if err := rpc.Call(ctx, "session/set_config_option", map[string]any{
			"sessionId": sid,
			"configId":  "thought_level",
			"value":     wantThought,
		}, nil); err == nil {
			d.mu.Lock()
			d.currentThought = wantThought
			d.mu.Unlock()
		}
	}
	return nil
}

func (d *Driver) handleNotify(method string, params json.RawMessage) {
	if method != "session/update" {
		return
	}
	var env struct {
		SessionID string          `json:"sessionId"`
		Update    json.RawMessage `json:"update"`
	}
	if json.Unmarshal(params, &env) != nil || len(env.Update) == 0 {
		return
	}
	var hdr struct {
		Kind          string            `json:"sessionUpdate"`
		Title         string            `json:"title"`
		ConfigOptions []acpConfigOption `json:"configOptions"`
	}
	if json.Unmarshal(env.Update, &hdr) != nil {
		return
	}
	switch hdr.Kind {
	case "config_option_update":
		if len(hdr.ConfigOptions) > 0 {
			d.mu.Lock()
			for _, opt := range hdr.ConfigOptions {
				if opt.ID == "thought_level" || opt.Category == "thought_level" {
					d.currentThought = opt.CurrentValue
					var opts []string
					for _, o := range opt.Options {
						opts = append(opts, strings.ToLower(o.Value))
					}
					d.thoughtOptions = opts
				}
			}
			d.mu.Unlock()
		}
		return
	case "session_info_update":
		if hdr.Title != "" && d.opts.Manager != nil && derefString(d.opts.Manager.GetSessionName()) == "" {
			_, _ = d.opts.Manager.AppendSessionInfo(hdr.Title)
		}
		return
	}

	d.activeTurnMu.Lock()
	ts := d.activeTurn
	d.activeTurnMu.Unlock()
	if ts != nil {
		ts.onUpdate(hdr.Kind, env.Update)
	}
}

func (d *Driver) handleServerRequest(ctx context.Context, method string, params json.RawMessage) (any, error) {
	if method != "session/request_permission" {
		return nil, &RPCError{Code: -32601, Message: "unsupported client method: " + method}
	}
	var req struct {
		ToolCall struct {
			Title string `json:"title"`
			Name  string `json:"name"`
		} `json:"toolCall"`
		Options []struct {
			OptionID string `json:"optionId"`
			Name     string `json:"name"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, &RPCError{Code: -32602, Message: "invalid permission request"}
	}
	if len(req.Options) == 0 {
		return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
	}
	title := cmp.Or(strings.TrimSpace(req.ToolCall.Title), strings.TrimSpace(req.ToolCall.Name), "Approve Antigravity action?")
	choices := make([]string, len(req.Options))
	for i, o := range req.Options {
		choices[i] = cmp.Or(strings.TrimSpace(o.Name), o.OptionID)
	}
	if d.opts.Ask == nil {
		return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
	}
	chosen, err := d.opts.Ask(ctx, title, choices)
	if err != nil || chosen == "" {
		return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
	}
	for i, label := range choices {
		if label == chosen || req.Options[i].OptionID == chosen {
			return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": req.Options[i].OptionID}}, nil
		}
	}
	return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
}

func (d *Driver) recordContext(used, window int64) {
	if d.opts.Manager == nil || used <= 0 {
		return
	}
	if window <= 0 {
		window = DefaultContextWindow
	}
	pct := (float64(used) / float64(window)) * 100
	if pct > 100 {
		pct = 100
	}
	_, _ = d.opts.Manager.AppendCustomEntry(customContextType, contextSnapshot{
		Tokens:        used,
		ContextWindow: window,
		Percent:       pct,
	})
}

func (d *Driver) saveBinding(sid, modelID string, msgCount int) {
	leafID := ""
	if d.opts.Manager != nil {
		leafID = derefString(d.opts.Manager.GetLeafID())
		_, _ = d.opts.Manager.AppendCustomEntry(customStateType, sessionBinding{
			SessionID:    sid,
			CWD:          d.cwd(),
			Model:        modelID,
			LeafID:       leafID,
			MessageCount: msgCount,
		})
	}
	d.mu.Lock()
	d.lastSyncedLeaf = leafID
	d.lastSyncedCount = msgCount
	d.mu.Unlock()
}

func (d *Driver) loadBinding() (sessionBinding, bool) {
	if d.opts.Manager == nil {
		return sessionBinding{}, false
	}
	for e := d.opts.Manager.GetLeafEntry(); e != nil; {
		if e.Type == "custom" && e.CustomType == customStateType && len(e.Data) > 0 {
			var bind sessionBinding
			if json.Unmarshal(e.Data, &bind) == nil && bind.SessionID != "" {
				return bind, true
			}
		}
		if e.ParentID == nil {
			break
		}
		e = d.opts.Manager.GetEntry(*e.ParentID)
	}
	return sessionBinding{}, false
}

func formatActionableError(err error) error {
	if err == nil {
		return nil
	}
	if IsAuthRequired(err) {
		return errors.New("antigravity sign-in required: run `agy acp --login`, or switch to a Gemini API key model (`google/gemini-4-neon`); your session was not modified")
	}
	return err
}

func buildErrorAssistantMessage(model ai.Model, err error) *ai.AssistantMessage {
	msg := err.Error()
	return &ai.AssistantMessage{
		Content:      ai.AssistantContent{&ai.TextContent{Text: msg}},
		API:          model.API,
		Provider:     model.Provider,
		Model:        model.ID,
		StopReason:   ai.StopReasonError,
		ErrorMessage: &msg,
		Timestamp:    time.Now().UnixMilli(),
	}
}

// --- Per-turn ACP stream translator ---

type liveToolState struct {
	call      *ai.ToolCall
	startedAt time.Time
	title     string
	done      bool
	isError   bool
	output    string
}

type turnStream struct {
	mu          sync.Mutex
	closed      bool
	model       ai.Model
	emit        func(engine.AgentEvent)
	activity    func(work.Record)
	startedMsg  bool
	msg         *ai.AssistantMessage
	textIdx     int
	thinkIdx    int
	tools       map[string]*liveToolState
	toolOrder   []string
	usedTokens  int64
	contextSize int64
}

func newTurnStream(model ai.Model, emit func(engine.AgentEvent), activity func(work.Record)) *turnStream {
	return &turnStream{
		model:       model,
		emit:        emit,
		activity:    activity,
		textIdx:     -1,
		thinkIdx:    -1,
		tools:       map[string]*liveToolState{},
		contextSize: cmp.Or(int64(model.ContextWindow), int64(DefaultContextWindow)),
		msg: &ai.AssistantMessage{
			API:        model.API,
			Provider:   model.Provider,
			Model:      model.ID,
			Content:    ai.AssistantContent{},
			StopReason: ai.StopReasonStop,
			Timestamp:  time.Now().UnixMilli(),
		},
	}
}

func (ts *turnStream) ensureMessageStartedLocked() {
	if ts.startedMsg {
		return
	}
	ts.startedMsg = true
	ts.emit(engine.MessageStartEvent{Message: ts.snapshotMsgLocked()})
}

func (ts *turnStream) snapshotMsgLocked() *ai.AssistantMessage {
	cp := *ts.msg
	cp.Content = append(ai.AssistantContent(nil), ts.msg.Content...)
	return &cp
}

func (ts *turnStream) onUpdate(kind string, raw json.RawMessage) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.closed {
		return
	}

	switch kind {
	case "usage_update":
		var u struct {
			Used int64 `json:"used"`
			Size int64 `json:"size"`
		}
		if json.Unmarshal(raw, &u) == nil {
			if u.Used > 0 {
				ts.usedTokens = u.Used
			}
			if u.Size > 0 {
				ts.contextSize = u.Size
			}
		}

	case "agent_thought_chunk":
		var c struct {
			Content struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if json.Unmarshal(raw, &c) != nil || c.Content.Text == "" {
			return
		}
		ts.ensureMessageStartedLocked()
		if ts.thinkIdx < 0 {
			ts.thinkIdx = len(ts.msg.Content)
			ts.msg.Content = append(ts.msg.Content, &ai.ThinkingContent{})
			snap := ts.snapshotMsgLocked()
			ts.emit(engine.MessageUpdateEvent{
				AssistantMessageEvent: ai.ThinkingStartEvent{ContentIndex: ts.thinkIdx, Partial: snap},
				Message:               snap,
			})
		}
		tb := ts.msg.Content[ts.thinkIdx].(*ai.ThinkingContent)
		tb.Thinking += c.Content.Text
		snap := ts.snapshotMsgLocked()
		ts.emit(engine.MessageUpdateEvent{
			AssistantMessageEvent: ai.ThinkingDeltaEvent{ContentIndex: ts.thinkIdx, Delta: c.Content.Text, Partial: snap},
			Message:               snap,
		})

	case "agent_message_chunk":
		var c struct {
			Content struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if json.Unmarshal(raw, &c) != nil || c.Content.Text == "" {
			return
		}
		ts.ensureMessageStartedLocked()
		if ts.textIdx < 0 {
			ts.textIdx = len(ts.msg.Content)
			ts.msg.Content = append(ts.msg.Content, &ai.TextContent{})
			snap := ts.snapshotMsgLocked()
			ts.emit(engine.MessageUpdateEvent{
				AssistantMessageEvent: ai.TextStartEvent{ContentIndex: ts.textIdx, Partial: snap},
				Message:               snap,
			})
		}
		tb := ts.msg.Content[ts.textIdx].(*ai.TextContent)
		tb.Text += c.Content.Text
		snap := ts.snapshotMsgLocked()
		ts.emit(engine.MessageUpdateEvent{
			AssistantMessageEvent: ai.TextDeltaEvent{ContentIndex: ts.textIdx, Delta: c.Content.Text, Partial: snap},
			Message:               snap,
		})

	case "tool_call", "tool_call_update":
		var tc struct {
			ToolCallID string          `json:"toolCallId"`
			Name       string          `json:"name"`
			Title      string          `json:"title"`
			Kind       string          `json:"kind"`
			Status     string          `json:"status"`
			Args       map[string]any  `json:"args"`
			RawInput   map[string]any  `json:"rawInput"`
			RawOutput  json.RawMessage `json:"rawOutput"`
		}
		if json.Unmarshal(raw, &tc) != nil || tc.ToolCallID == "" {
			return
		}
		st, exists := ts.tools[tc.ToolCallID]
		if !exists {
			name := normalizeToolName(tc.Name, tc.Kind)
			args := tc.Args
			if len(args) == 0 {
				args = tc.RawInput
			}
			if args == nil {
				args = map[string]any{}
			}
			if tc.Title != "" {
				if _, ok := args["command"]; !ok && name == "bash" {
					args["command"] = tc.Title
				}
			}
			call := &ai.ToolCall{
				ID:        tc.ToolCallID,
				Name:      name,
				Arguments: args,
			}
			st = &liveToolState{call: call, startedAt: time.Now(), title: cmp.Or(tc.Title, name)}
			ts.tools[tc.ToolCallID] = st
			ts.toolOrder = append(ts.toolOrder, tc.ToolCallID)
			ts.ensureMessageStartedLocked()
			ts.msg.Content = append(ts.msg.Content, call)
			ts.emit(engine.NewToolExecutionStartEvent(call))
			if ts.activity != nil {
				ts.activity(work.Record{ID: tc.ToolCallID, Kind: work.Process, Title: name + " · " + st.title, State: work.Running})
			}
		}

		status := strings.ToLower(tc.Status)
		if (status == "completed" || status == "failed" || status == "error" || status == "cancelled") && !st.done {
			st.done = true
			st.isError = status == "failed" || status == "error"
			st.output = extractToolOutput(tc.RawOutput)
			dur := time.Since(st.startedAt).Milliseconds()
			res := engine.AgentToolResult{
				Content: ai.ToolResultContent{&ai.TextContent{Text: st.output}},
			}
			ts.emit(engine.ToolExecutionEndEvent{
				ToolCallID: st.call.ID,
				ToolName:   st.call.Name,
				Result:     res,
				IsError:    st.isError,
				DurationMS: &dur,
			})
			if ts.activity != nil {
				actState := work.Completed
				if st.isError {
					actState = work.Failed
				}
				ts.activity(work.Record{ID: st.call.ID, Kind: work.Process, Title: st.call.Name + " · " + st.title, State: actState})
			}
		}
	}
}

func (ts *turnStream) closeActivities() {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.closed = true
	for _, id := range ts.toolOrder {
		if st := ts.tools[id]; st != nil && !st.done {
			st.done = true
			st.isError = true
			dur := time.Since(st.startedAt).Milliseconds()
			ts.emit(engine.ToolExecutionEndEvent{
				ToolCallID: st.call.ID,
				ToolName:   st.call.Name,
				Result: engine.AgentToolResult{
					Content: ai.ToolResultContent{&ai.TextContent{Text: st.output}},
				},
				IsError:    true,
				DurationMS: &dur,
			})
			if ts.activity != nil {
				ts.activity(work.Record{ID: st.call.ID, Kind: work.Process, Title: st.call.Name + " · " + st.title, State: work.Cancelled})
			}
		}
	}
}

func (ts *turnStream) finalize(
	stopReason string,
	usage *ai.Usage,
	history engine.AgentMessages,
	prompts engine.AgentMessages,
	recordCtx func(used, window int64),
	saveBind func(sid, modelID string, msgCount int),
	sid string,
	model ai.Model,
) engine.AgentMessages {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	switch stopReason {
	case "max_tokens":
		ts.msg.StopReason = ai.StopReasonLength
	case "aborted", "cancelled":
		ts.msg.StopReason = ai.StopReasonAborted
	default:
		ts.msg.StopReason = ai.StopReasonStop
	}
	if usage != nil {
		ts.msg.Usage = *usage
	}
	if !ts.startedMsg {
		ts.startedMsg = true
		ts.emit(engine.MessageStartEvent{Message: ts.snapshotMsgLocked()})
	}
	finalMsg := ts.snapshotMsgLocked()
	ts.emit(engine.MessageEndEvent{Message: finalMsg})

	out := engine.AgentMessages{finalMsg}
	for _, id := range ts.toolOrder {
		st := ts.tools[id]
		if st == nil {
			continue
		}
		tr := &ai.ToolResultMessage{
			ToolCallID: st.call.ID,
			ToolName:   st.call.Name,
			Content:    ai.ToolResultContent{&ai.TextContent{Text: st.output}},
			IsError:    st.isError,
			Timestamp:  time.Now().UnixMilli(),
		}
		ts.emit(engine.MessageStartEvent{Message: tr})
		ts.emit(engine.MessageEndEvent{Message: tr})
		out = append(out, tr)
	}

	// Persist accurate context telemetry (preferring ACP usage_update / prompt usage,
	// falling back to deterministic character estimation when omitted).
	used := ts.usedTokens
	if used == 0 && usage != nil && usage.TotalTokens > 0 {
		used = usage.TotalTokens
	}
	if used == 0 {
		used = estimateFallbackTokens(history, append(append(engine.AgentMessages(nil), prompts...), out...))
	}
	if recordCtx != nil && used > 0 {
		recordCtx(used, ts.contextSize)
	}
	if saveBind != nil && sid != "" {
		saveBind(sid, model.ID, len(history)+len(prompts)+len(out))
	}
	return out
}

func normalizeToolName(name, kind string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "run_command", "shell", "execute", "bash":
		return "bash"
	case "view_file", "read_file", "read":
		return "read"
	case "replace_file_content", "multi_replace_file_content", "edit_file", "edit":
		return "edit"
	case "write_to_file", "write_file", "write":
		return "write"
	case "grep_search", "grep":
		return "grep"
	case "find_by_name", "find":
		return "find"
	case "list_dir", "ls":
		return "ls"
	case "":
		return cmp.Or(strings.ToLower(kind), "tool")
	default:
		return name
	}
}

func extractToolOutput(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var obj struct {
		Output string `json:"output"`
		Text   string `json:"text"`
		Error  string `json:"error"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		if s := cmp.Or(obj.Output, obj.Text, obj.Error); s != "" {
			return s
		}
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}
