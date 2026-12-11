package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/modes"
	modetheme "github.com/OrdalieTech/orb/agent/modes/theme"
	"github.com/OrdalieTech/orb/platforms/native"
	"github.com/OrdalieTech/orb/platforms/native/mitosis/daemon"
	"github.com/OrdalieTech/orb/platforms/native/sqlite"

	"github.com/OrdalieTech/orb/agent"
	attach "github.com/OrdalieTech/orb/agent/mitosis"
	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/mitosis/protocol"
	"github.com/OrdalieTech/orb/plugins/questions"
	"github.com/OrdalieTech/orb/plugins/questions/panel"
	"github.com/OrdalieTech/orb/tui"
	"golang.org/x/term"
)

// remoteTranscript draws a held or remote conversation using Orb's standard themed TUI
// components (Markdown, user prompt box, muted tool lines) rather than raw text dumps.
type remoteTranscript struct {
	mu      sync.Mutex
	plain   tui.Text
	useRich bool
	items   []remoteItem
	partial []remoteItem
}

type remoteItem struct {
	kind string // "user", "assistant", "toolCall", "toolResult"
	name string
	text string
	comp tui.Component
}

func (v *remoteTranscript) set(s string) {
	v.mu.Lock()
	v.useRich = false
	v.items = nil
	v.partial = nil
	v.plain.SetText(peerText(s, true))
	v.mu.Unlock()
}

func (v *remoteTranscript) setRich(items []remoteItem, partial []remoteItem) {
	v.mu.Lock()
	v.useRich = true
	v.items = append(v.items[:0], items...)
	v.partial = append(v.partial[:0], partial...)
	v.mu.Unlock()
}

func (v *remoteTranscript) Invalidate() {
	v.mu.Lock()
	v.plain.Invalidate()
	for i := range v.items {
		if inv, ok := v.items[i].comp.(interface{ Invalidate() }); ok {
			inv.Invalidate()
		}
	}
	for i := range v.partial {
		if inv, ok := v.partial[i].comp.(interface{ Invalidate() }); ok {
			inv.Invalidate()
		}
	}
	v.mu.Unlock()
}

func (v *remoteTranscript) Render(width int) []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.useRich {
		return v.plain.Render(width)
	}
	mdTheme := modetheme.MarkdownTheme()
	var lines []string
	renderItem := func(it *remoteItem) {
		if it.comp == nil {
			switch it.kind {
			case "user":
				it.comp = modes.NewUserMessageComponent(peerText(it.text, true), mdTheme, 0, nil)
			case "assistant":
				it.comp = tui.NewMarkdown(peerText(it.text, true), 1, 0, mdTheme, nil, nil)
			case "toolCall":
				it.comp = tui.NewText(
					modetheme.FG("toolTitle", "→ "+peerText(it.name, false))+" "+
						modetheme.FG("muted", peerText(it.text, false)),
					1, 0, nil,
				)
			case "toolResult":
				it.comp = tui.NewText(
					modetheme.FG("muted", "← "+peerText(it.name, false)+": "+peerText(it.text, false)),
					1, 0, nil,
				)
			default:
				it.comp = tui.NewText(peerText(it.text, true), 1, 0, nil)
			}
		}
		rendered := it.comp.Render(width)
		if len(rendered) > 0 {
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, rendered...)
		}
	}
	for i := range v.items {
		renderItem(&v.items[i])
	}
	for i := range v.partial {
		renderItem(&v.partial[i])
	}
	return lines
}

// peerText is text a peer sent, safe to draw: no escape sequences (a peer could otherwise write
// the clipboard or forge links) and no control characters; lines only when a transcript keeps them.
func peerText(s string, lines bool) string {
	return strings.Map(func(r rune) rune {
		switch {
		case lines && (r == '\n' || r == '\t'):
			return r
		case r == '\n' || r == '\t':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, tui.StripANSI(s))
}

func remoteItems(raw json.RawMessage) []remoteItem {
	var m struct {
		Role     string          `json:"role"`
		ToolName string          `json:"toolName"`
		Content  json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &m) != nil || m.Role == "system" {
		return nil
	}
	line := func(s string, n int) string {
		return tui.TruncateToWidth(strings.Join(strings.Fields(s), " "), n, "…", false)
	}
	var content []struct {
		Type      string          `json:"type"`
		Text      string          `json:"text"`
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if json.Unmarshal(m.Content, &content) != nil {
		var text string
		if json.Unmarshal(m.Content, &text) != nil || strings.TrimSpace(text) == "" {
			return nil
		}
		kind := m.Role
		if kind != "user" && kind != "assistant" {
			kind = "assistant"
		}
		return []remoteItem{{kind: kind, text: text}}
	}
	if m.Role == "toolResult" {
		var text strings.Builder
		for _, block := range content {
			if block.Type == "text" {
				text.WriteString(block.Text)
			}
		}
		if text.Len() == 0 {
			return nil
		}
		return []remoteItem{{kind: "toolResult", name: cmp.Or(m.ToolName, "tool"), text: line(text.String(), 160)}}
	}
	var items []remoteItem
	var text strings.Builder
	flushText := func() {
		s := strings.TrimSpace(text.String())
		text.Reset()
		if s == "" {
			return
		}
		kind := m.Role
		if kind != "user" && kind != "assistant" {
			kind = "assistant"
		}
		items = append(items, remoteItem{kind: kind, text: s})
	}
	for _, block := range content {
		switch block.Type {
		case "text":
			text.WriteString(block.Text)
		case "toolCall":
			flushText()
			items = append(items, remoteItem{kind: "toolCall", name: cmp.Or(block.Name, "tool"), text: line(string(block.Arguments), 160)})
		}
	}
	flushText()
	return items
}

func remoteItemsSize(items []remoteItem) int {
	n := 0
	for _, it := range items {
		n += len(it.name) + len(it.text)
	}
	return n
}

type remoteRequest struct{ text, inputID string }

type remoteConversation struct {
	promptMu     sync.Mutex
	prompt       *panel.Panel
	promptID     string
	body, status *remoteTranscript
	input        *tui.Input
	cancel       context.CancelFunc
	height       func() int
	offset       int
	controlsTop  int
	invalidate   func()
}

func (v *remoteConversation) Render(width int) []string {
	lines := v.body.Render(width)
	controls := remoteControls{v}.Render(width)
	available := max(1, v.height()-len(controls))
	if len(lines) > available {
		v.offset = min(v.offset, len(lines)-available)
		end := len(lines) - v.offset
		lines = lines[max(0, end-available):end]
	}
	v.controlsTop = len(lines)
	return append(lines, controls...)
}

type remoteControls struct{ v *remoteConversation }

func (v *remoteConversation) currentPrompt() *panel.Panel {
	v.promptMu.Lock()
	defer v.promptMu.Unlock()
	return v.prompt
}

func (c remoteControls) Render(width int) []string {
	if prompt := c.v.currentPrompt(); prompt != nil {
		return prompt.Render(width)
	}
	rule := modetheme.FG("borderMuted", strings.Repeat("─", max(1, width)))
	statusLines := c.v.status.Render(width)
	for i, l := range statusLines {
		statusLines[i] = modetheme.FG("dim", l)
	}
	lines := make([]string, 0, 1+len(statusLines)+2)
	lines = append(lines, rule)
	lines = append(lines, c.v.input.Render(width)...)
	lines = append(lines, statusLines...)
	return lines
}
func (v *remoteConversation) HandleInput(key tui.KeyEvent) {
	if tui.MatchesKey(key.Raw, "pageup") {
		v.offset += max(1, v.height()-5)
		v.invalidate()
		return
	}
	if tui.MatchesKey(key.Raw, "pagedown") {
		v.offset = max(0, v.offset-max(1, v.height()-5))
		v.invalidate()
		return
	}
	if prompt := v.currentPrompt(); prompt != nil {
		prompt.HandleInput(key)
		return
	}
	v.input.HandleInput(key)
}
func (c remoteControls) WantsMouseMotion() bool { return true }
func (c remoteControls) HandleMouse(event tui.MouseEvent) bool {
	if prompt := c.v.currentPrompt(); prompt != nil {
		return prompt.HandleMouse(event)
	}
	return false
}
func (v *remoteConversation) WantsMouseMotion() bool { return true }
func (v *remoteConversation) HandleMouse(event tui.MouseEvent) bool {
	if event.Row >= v.controlsTop {
		event.Row -= v.controlsTop
		return (remoteControls{v}).HandleMouse(event)
	}
	switch event.Type {
	case tui.MouseWheelUp:
		v.offset += 3
	case tui.MouseWheelDown:
		v.offset = max(0, v.offset-3)
	default:
		return false
	}
	v.invalidate()
	return true
}
func (v *remoteConversation) SetFocused(f bool) {
	if prompt := v.currentPrompt(); prompt != nil {
		prompt.SetFocused(f)
	} else {
		v.input.SetFocused(f)
	}
}
func (v *remoteConversation) Dispose() { v.cancel() }

// remoteLink is what a remote view follows: a peer's conversation, through this machine's
// Mitosis, or with held the conversation another Orb on this machine holds open.
type remoteLink struct {
	profile, peer, session string
	held                   *native.State
}

// heldRemote calls the Orb that holds conversation id open (holdOpen) as a remote view calls a
// peer, its calls put as that Orb's attachment takes them; once that Orb has let the conversation
// go, it calls released. close ends its connection.
func heldRemote(ctx context.Context, state *native.State, id string, released func()) (remote func(string, any, any) error, close func()) {
	var c *protocol.Conn
	owner := mitosis.Principal{PeerID: "local", Subject: mitosis.Subject{Kind: "controller"}}
	instance := heldInstance(id)
	released = sync.OnceFunc(released)
	remote = func(method string, p any, result any) error {
		if c != nil {
			select {
			case <-c.Done():
				c = nil
			default:
			}
		}
		if c == nil {
			if !state.Held(id) {
				released()
				return mitosis.Fail("unavailable")
			}
			var err error
			if c, err = state.Holder(ctx, id); err != nil {
				return err
			}
		}
		callCtx, stop := context.WithTimeout(ctx, 20*time.Second)
		defer stop()
		if call, ok := p.(mitosis.AgentCall); ok {
			r := mitosis.Request{Principal: owner, Generation: call.Expected.Generation, Call: mitosis.Call{InstanceID: instance, Service: protocol.Service, Method: call.Method, SessionID: call.SessionID, Expected: call.Expected, OperationID: call.OperationID, Args: call.Args}}
			return c.Call(callCtx, "call", r, result)
		}
		params := maps.Clone(p.(map[string]string))
		delete(params, "session_id")
		params["instance_id"] = instance
		if method == "conversation.describe" {
			method = "instances.describe"
		}
		return c.Call(callCtx, method, map[string]any{"principal": owner, "params": params}, result)
	}
	return remote, func() {
		if c != nil {
			_ = c.Close()
		}
	}
}

func newRemoteConversation(parent context.Context, link remoteLink, invalidate func(), height func() int, done func(), theme extensions.Theme, initial ...sqlite.ForeignSession) *remoteConversation {
	profile, peer, session := link.profile, link.peer, link.session
	ctx, cancel := context.WithCancel(parent)
	v := &remoteConversation{body: &remoteTranscript{}, status: &remoteTranscript{}, input: tui.NewInput(), cancel: cancel, height: height, invalidate: invalidate}
	requests := make(chan remoteRequest, 1)
	v.status.set("Connecting · Esc closes view")
	v.input.OnSubmit = func(text string) {
		select {
		case requests <- remoteRequest{text: text}:
			v.input.SetValue("")
		default:
			v.status.set("A command is still pending.")
		}
		invalidate()
	}
	v.input.OnEscape = func() { cancel(); done() }
	showInput := func(input *agent.InputRequest) {
		v.promptMu.Lock()
		defer v.promptMu.Unlock()
		if input == nil || input.Presentation == nil || input.Presentation.Kind != questions.Kind {
			v.prompt, v.promptID = nil, ""
			return
		}
		if input.ID == v.promptID {
			return
		}
		var request questions.Request
		if json.Unmarshal(input.Presentation.Data, &request) != nil || request.Validate() != nil {
			return
		}
		v.promptID = input.ID
		id := input.ID
		v.prompt = panel.New(request, theme, height, invalidate, func(result questions.Result) {
			encoded, _ := json.Marshal(result)
			go func() {
				select {
				case requests <- remoteRequest{text: "/reply " + string(encoded), inputID: id}:
				case <-ctx.Done():
				}
			}()
		})
	}
	if link.held != nil {
		// Once its holder lets the conversation go, the view closes and the caller opens it here.
		remote, closeRemote := heldRemote(ctx, link.held, session, func() { cancel(); done() })
		go func() {
			defer closeRemote()
			runRemoteConversation(ctx, session, remote, requests, v.body, v.status, invalidate, nil, "", session, showInput)
		}()
		return v
	}
	go func() {
		var admin *protocol.Conn
		defer func() {
			if admin != nil {
				_ = admin.Close()
			}
		}()
		remote := func(method string, p any, result any) error {
			callCtx, stop := context.WithTimeout(ctx, 20*time.Second)
			defer stop()
			if admin != nil {
				select {
				case <-admin.Done():
					admin = nil
				default:
				}
			}
			var err error
			if admin == nil {
				admin, err = mitosisAdmin(callCtx, profile)
				if err != nil {
					return err
				}
			}
			return admin.Call(callCtx, "remote", map[string]any{"peer_id": peer, "method": method, "params": p}, result)
		}
		cache, closeCache, cacheErr := daemon.Cache(ctx, stateFromContext(ctx), profile)
		if cacheErr == nil {
			defer closeCache()
		}
		var saved *sqlite.ForeignSession
		if len(initial) > 0 {
			saved = &initial[0]
		} else if cache != nil {
			rows, err := cache.List(ctx, peer)
			if err == nil {
				for _, row := range rows {
					if row.Instance == session {
						saved = &row
						break
					}
				}
			}
		}
		if saved != nil {
			v.body.set(cachedTranscript(*saved))
			v.status.set("Cached preview · stale · read-only · reconnecting")
			invalidate()
		}
		expected := ""
		if len(initial) > 0 {
			expected = initial[0].ID
		}
		runRemoteConversation(ctx, session, remote, requests, v.body, v.status, invalidate, cache, peer, expected, showInput)
	}()
	return v
}

func openMitosisView(ctx context.Context, ui extensions.UI, link remoteLink, initial ...sqlite.ForeignSession) error {
	_, _, err := ui.Custom(ctx, func(host extensions.UIHost, theme extensions.Theme, _ extensions.Keybindings, done extensions.CustomDone) (extensions.Component, error) {
		return newRemoteConversation(ctx, link, host.Invalidate, host.Height, func() { done(nil) }, theme, initial...), nil
	}, nil)
	return err
}

func runMitosisView(parent context.Context, link remoteLink, streams cliStreams) int {
	if !streams.StdinTTY || !streams.StdoutTTY {
		return reportCLIError(streams.Stderr, fmt.Errorf("remote view requires a terminal; use orb mitosis remote for scripted calls"))
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	if agentDir, err := config.GetAgentDir(); err == nil {
		if settings, err := config.NewSettingsManager("", config.WithAgentDir(agentDir), config.WithProjectTrusted(false)); err == nil {
			reg := modetheme.Load(modetheme.LoadOptions{AgentDir: agentDir})
			modetheme.Initialize(reg, settings.GetTheme(), modetheme.TerminalThemeUnknown, nil)
		}
	}
	ui := tui.NewTUI(tui.NewProcessTerminal())
	v := newRemoteConversation(ctx, link, ui.RequestRender, func() int { return ui.Terminal().Rows() }, cancel, extensions.NewNoopUI().Theme())
	defer v.Dispose()
	chrome := &tui.Container{}
	chrome.AddChild(remoteControls{v})
	ui.SetViewport(v.body, chrome)
	ui.SetFocus(v)
	ui.AddInputListener(func(data string) tui.InputListenerResult {
		if data == "\x03" {
			cancel()
			return tui.InputListenerResult{Consume: true}
		}
		return tui.InputListenerResult{}
	})
	if err := ui.Start(); err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	defer func() { _ = ui.Stop() }()
	<-ctx.Done()
	return 0
}

// runMitosisShell opens a terminal on a paired machine (host.terminal.*) and joins this one to it:
// keys go there as they are typed, its output comes back by long polls, and a change of this
// terminal's size follows. It ends when the remote shell does.
func runMitosisShell(parent context.Context, profile, peer, cwd string, streams cliStreams) int {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return reportCLIError(streams.Stderr, errors.New("orb mitosis shell requires a terminal"))
	}
	admin, err := mitosisAdmin(parent, profile)
	if err != nil {
		return reportCLIError(streams.Stderr, errors.New("mitosis unavailable; run orb mitosis start"))
	}
	defer func() { _ = admin.Close() }()
	if peer, err = peerArg(parent, admin, peer); err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	call := func(method string, params, result any) error {
		return admin.Call(ctx, "remote", map[string]any{"peer_id": peer, "method": method, "params": params}, result)
	}
	cols, rows, _ := term.GetSize(fd)
	var opened struct {
		ID string `json:"terminal_id"`
	}
	if err = call("host.terminal.open", map[string]any{"cwd": cwd, "cols": cols, "rows": rows}, &opened); err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	defer func() {
		_ = admin.Call(context.Background(), "remote", map[string]any{"peer_id": peer, "method": "host.terminal.close", "params": map[string]string{"terminal_id": opened.ID}}, nil)
	}()
	if old, err := term.MakeRaw(fd); err == nil {
		defer func() { _ = term.Restore(fd, old) }()
	}
	go func() { // keys, in order: each write waits for the one before
		buf := make([]byte, 4096)
		for {
			n, err := os.Stdin.Read(buf)
			if n > 0 && call("host.terminal.write", map[string]any{"terminal_id": opened.ID, "data": buf[:n]}, nil) != nil || err != nil {
				cancel()
				return
			}
		}
	}()
	go func() { // a resized window, checked twice a second: no signal to wait for on every system
		for ctx.Err() == nil {
			time.Sleep(500 * time.Millisecond)
			if c, r, err := term.GetSize(fd); err == nil && (c != cols || r != rows) {
				cols, rows = c, r
				_ = call("host.terminal.resize", map[string]any{"terminal_id": opened.ID, "cols": c, "rows": r}, nil)
			}
		}
	}()
	var out struct {
		Data   []byte `json:"data"`
		Offset int64  `json:"offset"`
		Done   bool   `json:"done"`
	}
	for !out.Done {
		out.Data = nil // a read that timed out carries none
		if err = call("host.terminal.read", map[string]any{"terminal_id": opened.ID, "offset": out.Offset}, &out); err != nil {
			if ctx.Err() != nil {
				return 0
			}
			return reportCLIError(streams.Stderr, err)
		}
		_, _ = streams.Stdout.Write(out.Data)
	}
	return 0
}

// runRemoteConversation follows a conversation by its session; a call that leaves its Orb on
// another (a new, switched or forked one) moves the view there.
func runRemoteConversation(ctx context.Context, session string, remote func(string, any, any) error, requests <-chan remoteRequest, body, status *remoteTranscript, invalidate func(), cache *sqlite.Foreign, peer, expected string, showInput ...func(*agent.InputRequest)) {
	updateInput := func(input *agent.InputRequest) {
		if len(showInput) > 0 {
			showInput[0](input)
		}
	}
	var info attach.Descriptor
	var err error
	cursor := ""
	var partial []remoteItem
	var items []remoteItem
	transcriptBytes := 0
	pending := ""
	notice := ""
	var threads []string // the last /sessions list, so /switch can take its numbers
	connected := false
	revoked := false
	var preview sqlite.ForeignSession
	var ticket int64
	deny := func(err error) bool {
		if mitosis.Code(err) != "unauthorized" {
			return false
		}
		connected = false
		updateInput(nil)
		body.set("")
		items = nil
		partial = nil
		transcriptBytes = 0
		cursor = ""
		message := "Access revoked · cached preview removed"
		if cache != nil && !revoked {
			if e := cache.Forget(ctx, peer); e != nil {
				message = "Access revoked · cache removal failed: " + e.Error()
			} else {
				revoked = true
			}
		}
		status.set(message)
		invalidate()
		return true
	}
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case request := <-requests:
			text := request.text
			notice = ""
			if !connected {
				status.set("Read-only · waiting for the remote session")
				invalidate()
				continue
			}
			if text == "/models" {
				var lines []string
				for _, model := range info.Models {
					lines = append(lines, model.Provider+"/"+model.ID+" · "+model.Name+" · effort: "+strings.Join(model.Thinking, ", "))
				}
				notice = strings.Join(lines, "\n") + "\n/model <provider/id> [effort]"
				status.set(notice)
				invalidate()
				continue
			}
			if text == "/sessions" {
				var result struct {
					Items []struct {
						ID       string  `json:"session_id"`
						Name     *string `json:"name"`
						First    string  `json:"first"`
						Modified int64   `json:"modified"`
					} `json:"items"`
				}
				err = remote("agent.call", mitosis.AgentCall{SessionID: session, Method: "session.list", Args: mitosis.JSON(struct{}{})}, &result)
				if err != nil {
					status.set(err.Error())
				} else {
					threads = threads[:0]
					lines := []string{}
					for i, item := range result.Items {
						threads = append(threads, item.ID)
						title := cmp.Or(strings.Join(strings.Fields(item.First), " "), item.ID)
						if item.Name != nil && *item.Name != "" {
							title = *item.Name
						}
						if item.Modified > 0 {
							title += " · " + time.UnixMilli(item.Modified).Format("Jan 2 15:04")
						}
						lines = append(lines, fmt.Sprintf("%d. %s", i+1, tui.TruncateToWidth(title, 90, "…", false)))
					}
					status.set(strings.Join(lines, "\n") + "\n/switch <number> opens a thread · /new starts one")
				}
				invalidate()
				continue
			}
			method := "prompt"
			arguments := map[string]string{"text": text}
			if info.Target.ExecutionID != "" { // sent during a turn, it waits for the turn as the TUI's queue does
				method, arguments["execution_id"] = "follow_up", info.Target.ExecutionID
			}
			switch {
			case strings.HasPrefix(text, "/model "):
				parts := strings.Fields(strings.TrimPrefix(text, "/model "))
				if len(parts) < 1 || len(parts) > 2 {
					status.set("Use /model <provider/id> [effort]")
					invalidate()
					continue
				}
				provider, id, ok := strings.Cut(parts[0], "/")
				if !ok {
					status.set("Use /models to choose a model.")
					invalidate()
					continue
				}
				method = "session.model"
				arguments = map[string]string{"provider": provider, "model": id}
				if len(parts) == 2 {
					arguments["thinking"] = parts[1]
				}
			case strings.HasPrefix(text, "/reply "):
				if info.Input == nil || (request.inputID != "" && request.inputID != info.Input.ID) {
					status.set("No question is waiting for a reply.")
					invalidate()
					continue
				}
				method = "input.reply"
				arguments = map[string]string{"execution_id": info.Target.ExecutionID, "id": info.Input.ID, "value": strings.TrimPrefix(text, "/reply ")}
			case text == "/new":
				method = "session.new"
				arguments = map[string]string{}
			case text == "/cancel":
				method = "cancel"
				arguments = map[string]string{"execution_id": info.Target.ExecutionID}
			case strings.HasPrefix(text, "/steer "):
				method = "steer"
				arguments = map[string]string{"execution_id": info.Target.ExecutionID, "text": strings.TrimPrefix(text, "/steer ")}
			case strings.HasPrefix(text, "/follow "):
				method = "follow_up"
				arguments = map[string]string{"execution_id": info.Target.ExecutionID, "text": strings.TrimPrefix(text, "/follow ")}
			case strings.HasPrefix(text, "/switch "):
				method = "session.switch"
				id := strings.TrimSpace(strings.TrimPrefix(text, "/switch "))
				if n, err := strconv.Atoi(id); err == nil && n >= 1 && n <= len(threads) {
					id = threads[n-1]
				}
				arguments = map[string]string{"session_id": id}
			case strings.HasPrefix(text, "/fork "):
				method = "session.fork"
				arguments = map[string]string{"entry_id": strings.TrimPrefix(text, "/fork ")}
			}
			if !slices.Contains(info.Methods, method) {
				status.set("This control is not permitted.")
				invalidate()
				continue
			}
			call := mitosis.AgentCall{SessionID: session, Method: method, Expected: mitosis.Expected{Generation: info.Generation, Revision: info.Target.Revision}, OperationID: protocol.NewID(), Args: mitosis.JSON(arguments)}
			var receipt mitosis.Receipt
			if err = remote("agent.call", call, &receipt); err != nil {
				if request.inputID != "" {
					updateInput(nil)
				}
				if !deny(err) {
					status.set(err.Error() + " · operation " + call.OperationID)
				}
			} else {
				pending = receipt.OperationID
				status.set(receipt.Status + " · " + pending)
				if receipt.SessionID != "" && receipt.SessionID != session {
					session, expected = receipt.SessionID, ""
				}
			}
			invalidate()
		case <-tick.C:
			previous := info.Target.SessionID
			var next attach.Descriptor
			if err = remote("conversation.describe", map[string]string{"session_id": session}, &next); err != nil {
				connected = false
				updateInput(nil)
				if !deny(err) {
					status.set("Offline · cached content is stale · read-only · reconnecting")
				}
				invalidate()
				continue
			}
			info = next
			if expected != "" && expected != info.Target.SessionID {
				connected = false
				updateInput(nil)
				status.set("Cached preview · read-only · this session is no longer active remotely")
				invalidate()
				continue
			}
			connected = false
			if previous != info.Target.SessionID {
				cursor = ""
				items = nil
				transcriptBytes = 0
				partial = nil
			}
			if pending != "" {
				var receipt mitosis.Receipt
				if remote("operations.get", map[string]string{"session_id": session, "operation_id": pending}, &receipt) == nil {
					status.set(strings.Join(slices.DeleteFunc([]string{receipt.Status, receipt.Error, "Esc closes"}, func(part string) bool { return part == "" }), " · "))
				}
			}
			cacheDirty := cursor == ""
			if cursor == "" {
				if cache != nil {
					ticket, err = cache.Begin(ctx, peer)
					_ = err
				}
				snapshot, offset := "", ""
				preview = sqlite.ForeignSession{Peer: peer, Namespace: protocol.Service, ID: info.Target.SessionID, Instance: session, Name: info.Name, CWD: info.CWD}
				items = nil
				transcriptBytes = 0
				for pages := 0; ; pages++ {
					if pages >= 128 {
						err = mitosis.Fail("resource_exhausted")
						break
					}
					var page struct {
						Partial    json.RawMessage   `json:"partial"`
						SnapshotID string            `json:"snapshot_id"`
						Messages   []json.RawMessage `json:"messages"`
						Cursor     string            `json:"cursor"`
						Offset     string            `json:"offset"`
					}
					err = remote("events.subscribe", map[string]string{"session_id": session, "snapshot_id": snapshot, "offset": offset}, &page)
					if err != nil {
						break
					}
					for _, m := range page.Messages {
						added := remoteItems(m)
						items = append(items, added...)
						transcriptBytes += remoteItemsSize(added)
						preview.AddMessage(m)
					}
					if transcriptBytes > 8<<20 || page.Offset != "" && page.Offset == offset {
						err = mitosis.Fail("resource_exhausted")
						break
					}
					partial = remoteItems(page.Partial)
					snapshot, offset = page.SnapshotID, page.Offset
					if offset == "" {
						cursor = page.Cursor
						_ = remote("events.unsubscribe", map[string]string{"session_id": session, "snapshot_id": snapshot}, nil)
						break
					}
				}
			} else {
				var page struct {
					Events []mitosis.Event `json:"events"`
					Cursor string          `json:"cursor"`
				}
				err = remote("events.subscribe", map[string]string{"session_id": session, "cursor": cursor}, &page)
				if err != nil {
					cursor = ""
				} else {
					for _, e := range page.Events {
						var event struct {
							Type    string          `json:"type"`
							Message json.RawMessage `json:"message"`
						}
						if json.Unmarshal(e.Data, &event) == nil {
							switch event.Type {
							case "message_start", "message_update":
								partial = remoteItems(event.Message)
							case "message_end":
								partial = nil
								added := remoteItems(event.Message)
								items = append(items, added...)
								transcriptBytes += remoteItemsSize(added)
								preview.AddMessage(event.Message)
								cacheDirty = true
							case "agent_end":
								partial = nil
							}
						}
					}
					cursor = page.Cursor
				}
			}
			if err != nil {
				updateInput(nil)
				cursor = ""
				if !deny(err) {
					status.set("Remote data unavailable · read-only · retrying")
					invalidate()
				}
				continue
			}
			// A session transition during snapshot paging must never label the
			// new conversation with the previous session's identity.
			var current attach.Descriptor
			if err = remote("conversation.describe", map[string]string{"session_id": session}, &current); err != nil || current.Target.SessionID != info.Target.SessionID || current.Target.Revision != info.Target.Revision || current.Generation != info.Generation {
				cursor = ""
				updateInput(nil)
				if !deny(err) {
					status.set("Session changed or disconnected · refreshing")
				}
				invalidate()
				continue
			}
			connected = true
			revoked = false
			cacheDirty = cacheDirty || preview.Name != current.Name || preview.CWD != current.CWD
			preview.Name = current.Name
			preview.CWD = current.CWD
			if cache != nil && ticket > 0 && cacheDirty {
				if err := cache.Put(ctx, ticket, preview); errors.Is(err, sqlite.ErrForeignSuperseded) {
					cursor = ""
				}
			}
			if transcriptBytes > 8<<20 {
				cursor = ""
				items = nil
				transcriptBytes = 0
			}
			body.setRich(items, partial)
			if pending == "" {
				state := "idle"
				if info.Target.ExecutionID != "" {
					state = "working"
				}
				parts := slices.DeleteFunc([]string{info.Model, state, info.Status, "Esc closes"}, func(s string) bool { return strings.TrimSpace(s) == "" })
				status.set(strings.Join(parts, " · "))
			}
			if notice != "" {
				status.set(notice)
			}
			if slices.Contains(info.Methods, "input.reply") {
				updateInput(info.Input)
			} else {
				updateInput(nil)
			}
			if info.Input != nil {
				status.set(info.Input.Title + "\nReply with /reply " + strings.Join(info.Input.Choices, " | ") + " · /cancel stops execution")
			}
			invalidate()
		}
	}
}

func cachedTranscript(s sqlite.ForeignSession) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Cached preview · %s · %s\nLast refreshed %s\n\n", s.Peer, s.ID, s.RefreshedAt.Format(time.RFC3339))
	for _, m := range s.Messages {
		fmt.Fprintf(&b, "%s: %s\n\n", m.Role, m.Text)
	}
	return b.String()
}
