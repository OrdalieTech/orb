// Package rpc is Orb's embedding protocol (DECISIONS.md P1, P10): upstream
// pi's strict-LF, bidirectional JSONL RPC mode served over any byte stream.
// Frames are a kernel surface and stay byte-compatible with upstream. The
// package is headless and reads no process state: hosts supply the streams
// and any termination source (signals, worker shutdown) through [Options].
package rpc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/extensions"
	sessionstore "github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/internal/jsonwire"
	"github.com/OrdalieTech/orb/internal/jstrim"
)

// SessionHost owns the session a server drives and performs the session
// replacements RPC commands request.
type SessionHost interface {
	Session() *agent.SessionRuntime
	NewSession(parentSession string) (cancelled bool, err error)
	SwitchSession(sessionPath string) (cancelled bool, err error)
	Fork(entryID string, atEntry bool) (text string, cancelled bool, err error)
	Dispose()
}

type rebindHost interface {
	SetRebindSession(func(*agent.SessionRuntime) error)
}

// Options wire a server to its host. Input and Output are required.
type Options struct {
	// Input carries command frames; its end shuts the server down.
	Input io.Reader
	// Output receives response, event and extension UI frames.
	Output io.Writer
	// Diagnostics receives transport and startup errors; nil discards them.
	Diagnostics io.Writer
	// Commands lists the slash commands get_commands reports.
	Commands func() []SlashCommand
	// Terminate delivers a host shutdown request (the CLI maps SIGTERM and
	// SIGHUP here) carrying the exit code Serve returns after disposing the
	// session and flushing Output.
	Terminate <-chan int
}

type server struct {
	ctx     context.Context
	cancel  context.CancelFunc
	host    SessionHost
	options Options
	output  *FrameWriter
	ui      *ExtensionUI
	mu      sync.Mutex
	unsub   func()
	// disposed is closed once dispose finishes; a second dispose waits on it.
	disposed chan struct{}
	// shutdownRequested is set by extension ctx.shutdown() and honored once
	// input is attached, no command is being handled and the session is idle.
	shutdownRequested bool
	inputReady        bool
	activeCommands    int
	promptMu          sync.Mutex
	prompting         bool
	promptSession     *agent.SessionRuntime
	promptPreflight   chan struct{}
	promptDone        chan struct{} // closed when the running prompt returns, or goes on with another run
	promptEnded       bool          // its run sent agent_end and is only returning
	// inputTail is closed once the last prompt, steer or follow_up read is
	// dispatched: queued, handled, refused, or its run has begun. Each waits
	// for the one read before it, so the session takes input in the order it
	// was sent, as upstream's single-threaded command loop does.
	inputTail <-chan struct{}
	// startingInput dispatches the input whose run is starting; that run's
	// agent_start calls it, so input sent behind it is queued into the run
	// instead of racing it to start one.
	startingInput func()
	// commandInput does so for the command under way when it asks the user something in a dialog.
	commandInput func()
}

// requestExtensionShutdown is the RPC shutdownHandler for extension
// ctx.shutdown(). An idle session has no command response or agent_settled
// left to check the request, so it is checked right away.
func (mode *server) requestExtensionShutdown() {
	mode.mu.Lock()
	mode.shutdownRequested = true
	mode.mu.Unlock()
	mode.checkShutdownRequested()
}

// checkShutdownRequested cancels the serve loop, which disposes, flushes
// stdout, and returns exit code 0 like upstream's shutdown(), once a shutdown
// was requested and nothing still needs the process. Each of those ending
// checks again.
func (mode *server) checkShutdownRequested() {
	mode.mu.Lock()
	ready := mode.shutdownRequested && mode.inputReady && mode.activeCommands == 0
	cancel := mode.cancel
	mode.mu.Unlock()
	if ready && cancel != nil && mode.host.Session().IsIdle() {
		cancel()
	}
}

// Serve runs upstream's strict-LF, bidirectional JSONL protocol until Input
// ends, the context is cancelled, or the host requests termination, and
// returns the process-style exit code upstream's RPC mode would exit with.
func Serve(ctx context.Context, host SessionHost, options Options) int {
	if options.Diagnostics == nil {
		options.Diagnostics = io.Discard
	}
	if host == nil || host.Session() == nil {
		_, _ = fmt.Fprintln(options.Diagnostics, "rpc mode: nil session host")
		return 1
	}
	if options.Input == nil || options.Output == nil {
		_, _ = fmt.Fprintln(options.Diagnostics, "rpc mode: Input and Output are required")
		return 1
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rpcContext, cancel := context.WithCancel(ctx)
	mode := &server{ctx: rpcContext, cancel: cancel, host: host, options: options, output: NewFrameWriter(options.Output)}
	mode.ui = newExtensionUI(mode.writeObject)
	mode.ui.asking = mode.commandAsks
	if rebindHost, ok := host.(rebindHost); ok {
		rebindHost.SetRebindSession(mode.bindReplacement)
	}
	executed := make(chan int, 1)
	go func() { executed <- mode.serve() }()
	select {
	case code := <-options.Terminate:
		mode.output.Abort()
		mode.dispose()
		return code
	case code := <-executed:
		return code
	}
}

func (mode *server) serve() int {
	if err := mode.bindReplacement(mode.host.Session()); err != nil {
		mode.dispose()
		_ = mode.output.Close()
		_, _ = fmt.Fprintln(mode.options.Diagnostics, err)
		return 1
	}

	lines := make(chan []byte)
	readErrors := make(chan error, 1)
	go ReadFrames(mode.options.Input, lines, readErrors)

	mode.mu.Lock()
	mode.inputReady = true
	mode.mu.Unlock()
	// A shutdown requested during startup, such as from session_start.
	mode.checkShutdownRequested()

	var commands sync.WaitGroup
	for {
		select {
		case line, open := <-lines:
			if !open {
				readErr := <-readErrors
				mode.dispose()
				commands.Wait()
				if readErr != nil {
					_ = mode.output.Close()
					_, _ = fmt.Fprintln(mode.options.Diagnostics, readErr)
					return 1
				}
				if err := mode.output.Close(); err != nil {
					_, _ = fmt.Fprintln(mode.options.Diagnostics, err)
					return 1
				}
				return 0
			}
			mode.handleLine(line, &commands)
		case <-mode.ctx.Done():
			mode.dispose()
			commands.Wait()
			if err := mode.output.Close(); err != nil {
				_, _ = fmt.Fprintln(mode.options.Diagnostics, err)
				return 1
			}
			return 0
		}
	}
}

func (mode *server) bindReplacement(session *agent.SessionRuntime) error {
	if session == nil {
		return errors.New("rpc mode: session replacement returned nil")
	}
	session.BindExtensionUI(newExtensionUIAdapter(mode.ui), extensions.ModeRPC)
	session.SetExtensionShutdownHandler(mode.requestExtensionShutdown)
	if err := session.BindExtensions(mode.ctx); err != nil {
		return err
	}
	mode.mu.Lock()
	defer mode.mu.Unlock()
	if mode.disposed != nil {
		return errors.New("rpc mode is disposed")
	}
	if mode.unsub != nil {
		mode.unsub()
	}
	mode.unsub = session.Subscribe(func(event any) {
		if _, ok := event.(engine.AgentStartEvent); ok {
			mode.mu.Lock()
			dispatched := mode.startingInput
			mode.startingInput = nil
			mode.mu.Unlock()
			if dispatched != nil {
				dispatched()
			}
			mode.promptGoesOn() // with another run, such as one an agent_settled handler asked for
		}
		// Marked before the client can hear it: a prompt sent on agent_end waits for the run to return.
		if end, ok := event.(agent.SessionAgentEndEvent); ok && !end.WillRetry {
			mode.promptMu.Lock()
			mode.promptEnded = mode.prompting
			mode.promptMu.Unlock()
		}
		mode.output.WriteEvent(event)
		// Extension shutdown requests are re-checked on agent_settled.
		if _, settled := event.(agent.AgentSettledEvent); settled {
			mode.checkShutdownRequested()
		}
	})
	return nil
}

func (mode *server) dispose() {
	mode.mu.Lock()
	if done := mode.disposed; done != nil {
		mode.mu.Unlock()
		<-done
		return
	}
	done := make(chan struct{})
	defer close(done)
	mode.disposed = done
	unsub := mode.unsub
	mode.unsub = nil
	cancel := mode.cancel
	mode.cancel = nil
	mode.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if unsub != nil {
		unsub()
	}
	mode.ui.close()
	mode.host.Dispose()
}

func (mode *server) writeObject(value any) error {
	var encoded []byte
	var err error
	if response, ok := value.(Response); ok {
		encoded, err = response.MarshalJSON()
	} else {
		encoded, err = ai.Marshal(value)
	}
	if err != nil {
		return err
	}
	mode.output.WriteFrame(encoded)
	return nil
}

func (mode *server) handleLine(line []byte, commands *sync.WaitGroup) {
	raw, command, decoded := decodeLine(line)
	if !decoded {
		raw = nil
		if err := json.Unmarshal(line, &raw); err != nil {
			_ = mode.writeObject(rpcError("", false, "parse", "Failed to parse command: "+javascriptParseError(line, err)))
			return
		}
	}
	typeRaw, hasType := raw["type"]
	typeName, err := rawString(typeRaw)
	// json.Unmarshal leaves the target untouched for JSON null, so route the
	// literal null explicitly alongside missing and non-string members.
	if err != nil || !hasType || string(typeRaw) == "null" {
		// Upstream dispatches untyped: a missing or non-string type member
		// reaches handleCommand's default and answers Unknown command with
		// the raw id/type values echoed.
		_ = mode.writeObject(rpcUnknownCommandResponse(raw))
		// Upstream checks after every handled command, including the unknown
		// default.
		mode.checkShutdownRequested()
		return
	}
	if typeName == "extension_ui_response" {
		var response ExtensionUIResponse
		if err := json.Unmarshal(line, &response); err == nil {
			mode.ui.HandleResponse(response)
		}
		return
	}
	if !decoded {
		command = Command{}
		if err := json.Unmarshal(line, &command); err != nil {
			idRaw, hasID := raw["id"]
			id, _ := rawString(idRaw)
			_ = mode.writeObject(rpcError(id, hasID, typeName, err.Error()))
			return
		}
	}
	_, command.HasID = raw["id"]
	session := mode.host.Session()
	var preflight <-chan struct{}
	// JS drains the replacement handler's promise continuation before the next
	// stdin event; keep that state barrier asynchronous so UI replies stay live.
	if command.Type == "get_state" {
		mode.promptMu.Lock()
		if mode.promptSession != session {
			preflight = mode.promptPreflight
		}
		mode.promptMu.Unlock()
	}
	var previousInput <-chan struct{}
	mode.mu.Lock()
	if command.Type == "prompt" || command.Type == "steer" || command.Type == "follow_up" {
		next := make(chan struct{})
		command.dispatched = sync.OnceFunc(func() { close(next) })
		previousInput, mode.inputTail = mode.inputTail, next
	}
	mode.activeCommands++
	mode.mu.Unlock()
	execute := func() {
		if preflight != nil {
			select {
			case <-preflight:
			case <-mode.ctx.Done():
			}
		}
		if previousInput != nil {
			select {
			case <-previousInput:
			case <-mode.ctx.Done():
			}
			// A new_session or switch_session may have finished while it waited its turn.
			session = mode.host.Session()
		}
		response := mode.handleCommand(session, command)
		if response != nil {
			_ = mode.writeObject(*response)
		}
		if command.dispatched != nil {
			command.dispatched()
		}
		mode.mu.Lock()
		mode.activeCommands--
		mode.mu.Unlock()
		mode.checkShutdownRequested()
	}
	if preflight != nil || rpcCommandIsAsync(command.Type) {
		commands.Add(1)
		go func() {
			defer commands.Done()
			execute()
		}()
	} else {
		execute()
	}
}

func rpcCommandIsAsync(command string) bool {
	switch command {
	case "prompt", "steer", "follow_up", "abort", "new_session", "set_model", "cycle_model", "get_available_models", "compact", "bash",
		"export_html", "switch_session", "fork", "clone":
		return true
	default:
		return false
	}
}

// handleCommand answers command. A prompt runs outside the frame answering
// the other commands: under js/wasm, every frame of a goroutine is unwound and
// re-entered each time it waits, as a prompt does throughout its run.
func (mode *server) handleCommand(session *agent.SessionRuntime, command Command) *Response {
	switch {
	case session == nil:
		response := rpcError(command.ID, command.HasID, command.Type, "Session is unavailable")
		return &response
	case command.Type == "prompt":
		return mode.prompt(session, command)
	}
	return mode.answer(session, command)
}

func (mode *server) answer(session *agent.SessionRuntime, command Command) *Response { //nolint:gocyclo,cyclop,funlen
	success, failure := command.success, command.failure

	switch command.Type {
	case "steer":
		var disposition agent.InputDisposition
		if err := session.PromptWithOptions(mode.ctx, command.Message, &agent.PromptOptions{
			Images: command.Images, StreamingBehavior: extensions.DeliverSteer, Source: extensions.InputRPC,
			PreflightResult: func(value agent.InputDisposition) { disposition = value; mode.inputDispatched(command, value) },
		}); err != nil {
			return failure(err)
		}
		return success(dispositionData{disposition})
	case "follow_up":
		var disposition agent.InputDisposition
		if err := session.PromptWithOptions(mode.ctx, command.Message, &agent.PromptOptions{
			Images: command.Images, StreamingBehavior: extensions.DeliverFollowUp, Source: extensions.InputRPC,
			PreflightResult: func(value agent.InputDisposition) { disposition = value; mode.inputDispatched(command, value) },
		}); err != nil {
			return failure(err)
		}
		return success(dispositionData{disposition})
	case "abort":
		session.Abort()
		_ = session.WaitForAborted(mode.ctx)
		return success()
	case "clear_queue":
		cleared := session.ClearQueue()
		return success(struct {
			Steering []string `json:"steering"`
			FollowUp []string `json:"followUp"`
		}{cleared.Steering, cleared.FollowUp})
	case "new_session":
		cancelled, err := mode.host.NewSession(command.ParentSession)
		if err != nil {
			return failure(err)
		}
		if !cancelled {
			if err := mode.bindReplacement(mode.host.Session()); err != nil {
				return failure(err)
			}
		}
		return success(struct {
			Cancelled bool `json:"cancelled"`
		}{cancelled})
	case "get_state":
		state := session.Agent().StateWithoutMessages()
		manager := session.Manager()
		name := manager.GetSessionName()
		result := SessionState{
			Model: state.Model, ThinkingLevel: state.ThinkingLevel, IsStreaming: state.IsStreaming,
			IsCompacting: session.IsCompacting(), SteeringMode: string(session.SteeringMode()),
			FollowUpMode: string(session.FollowUpMode()), SessionFile: manager.GetSessionFile(),
			SessionID: manager.GetSessionID(), AutoCompactionEnabled: session.AutoCompactionEnabled(),
			MessageCount: rpcMessageCount(session.Agent().Messages()), PendingMessageCount: session.PendingMessageCount(),
		}
		if name != nil {
			value := *name
			result.SessionName = &value
		}
		return success(result)
	case "get_messages":
		return success(struct {
			Messages engine.AgentMessages `json:"messages"`
		}{session.State().Messages})
	case "set_model":
		models := session.AvailableModels()
		index := slices.IndexFunc(models, func(model ai.Model) bool {
			return string(model.Provider) == command.Provider && model.ID == command.ModelID
		})
		if index < 0 {
			return failure(errors.New("Model not found: " + command.Provider + "/" + command.ModelID))
		}
		if err := session.SetModel(mode.ctx, models[index]); err != nil {
			return failure(err)
		}
		return success(models[index])
	case "cycle_model":
		result, err := session.CycleModel(mode.ctx)
		if err != nil {
			return failure(err)
		}
		return success(result)
	case "get_available_models":
		return success(struct {
			Models []ai.Model `json:"models"`
		}{session.AvailableModels()})
	case "set_thinking_level":
		if err := session.SetThinkingLevel(ai.ModelThinkingLevel(command.Level)); err != nil {
			return failure(err)
		}
		return success()
	case "cycle_thinking_level":
		level, err := session.CycleThinkingLevel()
		if err != nil {
			return failure(err)
		}
		if level == nil {
			return success(nil)
		}
		return success(struct {
			Level ai.ModelThinkingLevel `json:"level"`
		}{*level})
	case "get_available_thinking_levels":
		return success(ThinkingLevels{Levels: session.AvailableThinkingLevels()})
	case "set_steering_mode":
		session.SetSteeringMode(engine.QueueMode(command.Mode))
		return success()
	case "set_follow_up_mode":
		session.SetFollowUpMode(engine.QueueMode(command.Mode))
		return success()
	case "compact":
		result, err := session.Compact(mode.ctx, command.CustomInstructions)
		if err != nil {
			return failure(err)
		}
		return success(result)
	case "set_auto_compaction":
		enabled := true
		if command.Enabled != nil {
			enabled = *command.Enabled
		}
		session.SetAutoCompactionEnabled(enabled)
		return success()
	case "set_auto_retry":
		enabled := true
		if command.Enabled != nil {
			enabled = *command.Enabled
		}
		session.SetAutoRetryEnabled(enabled)
		return success()
	case "abort_retry":
		session.AbortRetry()
		return success()
	case "bash":
		var requestID *string
		if command.HasID {
			requestID = &command.ID
		}
		result, err := session.ExecuteUserBashWithID(mode.ctx, command.Command, command.ExcludeFromContext, requestID)
		if err != nil {
			return failure(err)
		}
		return success(result)
	case "abort_bash":
		session.AbortBash()
		return success()
	case "get_session_stats":
		return success(session.GetSessionStats())
	case "export_html":
		path, err := session.ExportHTML(command.OutputPath)
		if err != nil {
			return failure(err)
		}
		return success(struct {
			Path string `json:"path"`
		}{path})
	case "switch_session":
		cancelled, err := mode.host.SwitchSession(command.SessionPath)
		if err != nil {
			return failure(err)
		}
		if !cancelled {
			if err := mode.bindReplacement(mode.host.Session()); err != nil {
				return failure(err)
			}
		}
		return success(struct {
			Cancelled bool `json:"cancelled"`
		}{cancelled})
	case "fork":
		text, cancelled, err := mode.host.Fork(command.EntryID, false)
		if err != nil {
			return failure(err)
		}
		if !cancelled {
			if err := mode.bindReplacement(mode.host.Session()); err != nil {
				return failure(err)
			}
		}
		return success(struct {
			Text      string `json:"text"`
			Cancelled bool   `json:"cancelled"`
		}{text, cancelled})
	case "clone":
		leafID := session.Manager().GetLeafID()
		if leafID == nil {
			return failure(errors.New("Cannot clone session: no current entry selected")) //nolint:staticcheck // Upstream RPC error text.
		}
		_, cancelled, err := mode.host.Fork(*leafID, true)
		if err != nil {
			return failure(err)
		}
		if !cancelled {
			if err := mode.bindReplacement(mode.host.Session()); err != nil {
				return failure(err)
			}
		}
		return success(struct {
			Cancelled bool `json:"cancelled"`
		}{cancelled})
	case "get_fork_messages":
		return success(struct {
			Messages any `json:"messages"`
		}{session.GetUserMessagesForForking()})
	case "get_entries":
		entries := session.Manager().GetEntries()
		if command.Since != nil {
			index := slices.IndexFunc(entries, func(entry sessionstore.SessionEntry) bool { return entry.ID == *command.Since })
			if index < 0 {
				return failure(errors.New("Entry not found: " + *command.Since))
			}
			entries = entries[index+1:]
		}
		return success(struct {
			Entries any     `json:"entries"`
			LeafID  *string `json:"leafId"`
		}{entries, session.Manager().GetLeafID()})
	case "get_tree":
		tree := session.Manager().GetTree()
		if tree == nil {
			tree = []*sessionstore.SessionTreeNode{}
		}
		return success(struct {
			Tree   any     `json:"tree"`
			LeafID *string `json:"leafId"`
		}{tree, session.Manager().GetLeafID()})
	case "get_last_assistant_text":
		return success(struct {
			Text *string `json:"text,omitempty"`
		}{session.GetLastAssistantText()})
	case "set_session_name":
		name := strings.TrimFunc(command.Name, jstrim.IsSpace)
		if name == "" {
			return failure(errors.New("Session name cannot be empty")) //nolint:staticcheck // Wire error matches upstream.
		}
		if err := session.SetSessionName(name); err != nil {
			return failure(err)
		}
		return success()
	case "get_commands":
		commands := []SlashCommand{}
		if mode.options.Commands != nil {
			commands = mode.options.Commands()
			if commands == nil {
				commands = []SlashCommand{}
			}
		}
		return success(struct {
			Commands []SlashCommand `json:"commands"`
		}{commands})
	default:
		return failure(errors.New("Unknown command: " + command.Type))
	}
}

// prompt starts a run, or queues the message on the running one as its
// streaming behavior asks. A started run's response is written once its
// preflight settles, so prompt then returns none.
func (mode *server) prompt(session *agent.SessionRuntime, command Command) *Response {
	success, failure := command.success, command.failure
	// Upstream's prompt throws without a message; an empty one never reaches the model.
	if strings.TrimSpace(command.Message) == "" && len(command.Images) == 0 {
		return failure(errors.New("prompt requires a message"))
	}
	// A run past agent_end is only returning: wait for it, as JS drains it before reading the next
	// line, instead of refusing a prompt sent the moment the client saw the end.
	if err := mode.runReturned(); err != nil {
		return failure(err)
	}
	mode.promptMu.Lock()
	finishPreflight := func() {}
	if !session.IsStreaming() && !mode.prompting {
		mode.prompting, mode.promptEnded = true, false
		mode.promptSession = session
		preflight := make(chan struct{})
		mode.promptPreflight, mode.promptDone = preflight, make(chan struct{})
		finishPreflight = sync.OnceFunc(func() { close(preflight) })
		defer func() {
			finishPreflight()
			mode.promptMu.Lock()
			close(mode.promptDone)
			mode.prompting = false
			mode.promptSession = nil
			mode.promptPreflight, mode.promptDone = nil, nil
			mode.promptMu.Unlock()
		}()
	}
	mode.promptMu.Unlock()
	// Upstream dispatches extension commands before any model/API-key
	// validation, even during a run, and emits the authoritative response from
	// preflightResult so a handled command never needs a model.
	var once sync.Once
	respond := func(response *Response) {
		once.Do(func() { _ = mode.writeObject(*response) })
		finishPreflight()
	}
	name, isCommand := strings.CutPrefix(command.Message, "/")
	name, _, _ = strings.Cut(name, " ")
	if runner := session.ExtensionRunner(); isCommand && runner != nil && runner.Command(name) != nil {
		// The run its handler opens, which returns only with it, is one the client may steer or stop.
		mode.mu.Lock()
		mode.commandInput = command.dispatched
		mode.startingInput = func() {
			respond(success(dispositionData{agent.DispositionHandled}))
			command.dispatched()
		}
		mode.mu.Unlock()
	}
	err := session.PromptWithOptions(mode.ctx, command.Message, &agent.PromptOptions{
		Images:            command.Images,
		Source:            extensions.InputRPC,
		StreamingBehavior: extensions.DeliveryMode(command.StreamingBehavior),
		PreflightResult: func(disposition agent.InputDisposition) {
			respond(success(dispositionData{disposition}))
			mode.inputDispatched(command, disposition)
		},
	})
	if err != nil {
		respond(failure(err))
	}
	return nil
}

// runReturned waits for a prompt whose run sent agent_end to return, or to go on with another run.
func (mode *server) runReturned() error {
	for {
		mode.promptMu.Lock()
		done, ended := mode.promptDone, mode.prompting && mode.promptEnded
		mode.promptMu.Unlock()
		if !ended {
			return nil
		}
		select {
		case <-done:
		case <-mode.ctx.Done():
			return mode.ctx.Err()
		}
	}
}

// promptGoesOn says that the prompt whose run ended is not only returning: nothing waits for it.
func (mode *server) promptGoesOn() {
	mode.promptMu.Lock()
	defer mode.promptMu.Unlock()
	if mode.prompting && mode.promptEnded {
		mode.promptEnded = false
		close(mode.promptDone)
		mode.promptDone = make(chan struct{})
	}
}

// commandAsks lets the input after the command under way through as it opens a dialog.
func (mode *server) commandAsks() {
	mode.promptGoesOn()
	mode.mu.Lock()
	dispatched := mode.commandInput
	mode.commandInput = nil
	mode.mu.Unlock()
	if dispatched != nil {
		dispatched()
	}
}

// inputDispatched lets the input command after command through once a run
// command started is going (its agent_start); input that was queued or handled
// lets it through when its response is written.
func (mode *server) inputDispatched(command Command, disposition agent.InputDisposition) {
	if command.dispatched == nil || disposition != agent.DispositionStarted {
		return
	}
	mode.mu.Lock()
	mode.startingInput = command.dispatched
	mode.mu.Unlock()
}

func (command Command) success(data ...any) *Response {
	response := rpcSuccess(command.ID, command.HasID, command.Type)
	if len(data) > 0 {
		response.Data, response.HasData = data[0], true
	}
	return &response
}

func (command Command) failure(err error) *Response {
	response := rpcError(command.ID, command.HasID, command.Type, err.Error())
	return &response
}

func rpcMessageCount(messages engine.AgentMessages) int {
	count := len(messages)
	if count > 0 {
		if system, ok := messages[0].(*ai.SystemMessage); ok && ai.SystemMessageText(system) == "" {
			count--
		}
	}
	return count
}

func rpcSuccess(id string, hasID bool, command string) Response {
	return Response{ID: id, Type: "response", Command: command, Success: true, HasID: hasID}
}

func rpcError(id string, hasID bool, command, message string) Response {
	return Response{ID: id, Type: "response", Command: command, Error: message, HasID: hasID}
}

// rpcRawResponse echoes id/command JSON for the untyped dispatch path. Field
// order matches Response (id, type, command, success, error);
// JSON.stringify drops absent members, hence omitempty.
type rpcRawResponse struct {
	ID      json.RawMessage `json:"id,omitempty"`
	Type    string          `json:"type"`
	Command json.RawMessage `json:"command,omitempty"`
	Success bool            `json:"success"`
	Error   string          `json:"error"`
}

func rpcUnknownCommandResponse(raw rawRPCObject) rpcRawResponse {
	return rpcRawResponse{
		ID:      canonicalRawJSON(raw["id"]),
		Type:    "response",
		Command: canonicalRawJSON(raw["type"]),
		Success: false,
		Error:   "Unknown command: " + jsDisplayString(raw["type"]),
	}
}

// canonicalRawJSON re-serializes an echoed member the way JSON.stringify
// renders JSON.parse's value: JS number formatting (5.0 -> 5, -0 -> 0),
// insertion-ordered object keys, and no interior whitespace.
func canonicalRawJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	value, err := decodeOrderedJSONValue(decoder)
	if err != nil {
		return raw
	}
	encoded, err := jsonwire.Marshal(value)
	if err != nil {
		return raw
	}
	return encoded
}

func decodeOrderedJSONValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch typed := token.(type) {
	case json.Delim:
		switch typed {
		case '{':
			object := jsonwire.OrderedObject{}
			for decoder.More() {
				nameToken, err := decoder.Token()
				if err != nil {
					return nil, err
				}
				name, ok := nameToken.(string)
				if !ok {
					return nil, fmt.Errorf("unexpected object member name %v", nameToken)
				}
				value, err := decodeOrderedJSONValue(decoder)
				if err != nil {
					return nil, err
				}
				// JSON.parse keeps a duplicate key at its first position with
				// its last value, matching OrderedObject.Set.
				object.Set(name, value)
			}
			if _, err := decoder.Token(); err != nil {
				return nil, err
			}
			return object, nil
		case '[':
			values := []any{}
			for decoder.More() {
				value, err := decodeOrderedJSONValue(decoder)
				if err != nil {
					return nil, err
				}
				values = append(values, value)
			}
			if _, err := decoder.Token(); err != nil {
				return nil, err
			}
			return values, nil
		}
		return nil, fmt.Errorf("unexpected delimiter %v", typed)
	case json.Number:
		value, err := typed.Float64()
		if err != nil {
			// JSON.parse overflows to Infinity, which JSON.stringify
			// renders as null.
			if parsed, parseErr := strconv.ParseFloat(typed.String(), 64); parseErr != nil && math.IsInf(parsed, 0) {
				return nil, nil
			}
			return nil, err
		}
		return value, nil
	default:
		return token, nil
	}
}

// jsDisplayString renders a decoded JSON value the way a JS template literal
// does (String(value)); an absent member renders "undefined".
func jsDisplayString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "undefined"
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return string(raw)
	}
	return jsValueString(value)
}

func jsValueString(value any) string {
	switch typed := value.(type) {
	case nil:
		return "null"
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case string:
		return typed
	case float64:
		return jsNumberString(typed)
	case []any:
		parts := make([]string, len(typed))
		for index, element := range typed {
			if element == nil {
				continue // Array.prototype.join renders null empty.
			}
			parts[index] = jsValueString(element)
		}
		return strings.Join(parts, ",")
	default:
		return "[object Object]"
	}
}

func jsNumberString(value float64) string {
	if value == 0 {
		return "0" // String(-0) === "0"
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	text := string(encoded)
	// encoding/json zero-pads exponents (1e-07); Number#toString does not.
	if index := strings.IndexAny(text, "eE"); index >= 0 {
		return text[:index+2] + strings.TrimLeft(text[index+2:], "0")
	}
	return text
}

func rawString(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	if value, ok := jsonwire.Decode(raw); ok {
		if text, isString := value.(string); isString || value == nil {
			return text, nil
		}
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", err
	}
	return value, nil
}

// decodeLine reads a command line's members and command as json.Unmarshal
// does, for the lines that carry no more than an id, a type, a message and a
// streaming behavior, as strings or null: every turn's prompt. Other lines
// are left to encoding/json.
func decodeLine(line []byte) (rawRPCObject, Command, bool) {
	var command Command
	raw, ok := jsonwire.Members(line)
	for name, value := range raw {
		var target *string
		switch name {
		case "id":
			target = &command.ID
		case "type":
			target = &command.Type
		case "message":
			target = &command.Message
		case "streamingBehavior":
			target = &command.StreamingBehavior
		}
		decoded, valid := jsonwire.Decode(value)
		text, isString := decoded.(string)
		if ok = ok && target != nil && valid && (isString || decoded == nil); ok && isString {
			*target = text
		}
	}
	return raw, command, ok
}

// ReadFrames splits reader into LF-terminated frames the way upstream's
// strict JSONL reader does (one trailing CR stripped, final unterminated frame
// kept), sending copies to lines, then closes lines and reports the read
// error (nil at EOF) on readErrors.
func ReadFrames(reader io.Reader, lines chan<- []byte, readErrors chan<- error) {
	defer close(lines)
	buffer := bufio.NewReader(reader)
	for {
		line, err := buffer.ReadBytes('\n')
		if len(line) > 0 {
			line = bytes.TrimSuffix(line, []byte{'\n'})
			line = bytes.TrimSuffix(line, []byte{'\r'})
			lines <- append([]byte(nil), line...)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = nil
			}
			readErrors <- err
			return
		}
	}
}

func javascriptParseError(line []byte, parseError error) string {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		return "Unexpected end of JSON input"
	}
	message := parseError.Error()
	if strings.Contains(message, "unexpected end") {
		if len(trimmed) == 1 && trimmed[0] == '{' {
			position := len(line)
			return fmt.Sprintf("Expected property name or '}' in JSON at position %d (line 1 column %d)", position, position+1)
		}
		return "Unexpected end of JSON input"
	}
	var syntaxError *json.SyntaxError
	if errors.As(parseError, &syntaxError) && strings.HasPrefix(message, "invalid character ") {
		offset := int(syntaxError.Offset) - 1
		if offset >= 0 && offset < len(line) {
			invalid, _ := utf8.DecodeRune(line[offset:])
			return fmt.Sprintf("Unexpected token '%c', \"%s\" is not valid JSON", invalid, line)
		}
	}
	return message
}

// dispositionData is the response data of prompt, steer and follow_up.
type dispositionData struct {
	Disposition agent.InputDisposition `json:"disposition"`
}
