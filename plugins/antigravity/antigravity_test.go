package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
	"github.com/OrdalieTech/orb/internal/nodepath"
	"github.com/OrdalieTech/orb/internal/toolenv"
	work "github.com/OrdalieTech/orb/plugins/activity"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestParseACPModelsGroupsNeonTiers(t *testing.T) {
	models := groupModels([]availableModel{
		{"gemini-4-neon-low", "Gemini 4 Neon (Low)"}, {"gemini-4-neon-medium", "Gemini 4 Neon (Medium)"},
		{"gemini-4-neon-high", "Gemini 4 Neon (High)"}, {"gemini-4-neon-xhigh", "Gemini 4 Neon (XHigh)"},
		{"gemini-4-carbon-low", "Gemini 4 Carbon (Low)"}, {"gemini-4-carbon-high", "Gemini 4 Carbon (High)"},
		{"gemini-pro-orchestrator", "Gemini Pro Orchestrator"},
	})
	var got []string
	for _, model := range models {
		levels := ""
		for _, level := range thinkingLevels {
			if (*model.ThinkingLevelMap)[ai.ModelThinkingLevel(level)] != nil {
				levels += " " + level
			}
		}
		got = append(got, fmt.Sprintf("%s %q %v%s", model.ID, model.Name, model.Reasoning, levels))
	}
	want := []string{`gemini-4-neon "Gemini 4 Neon" true low medium high xhigh`, `gemini-4-carbon "Gemini 4 Carbon" true low high`, `gemini-pro-orchestrator "Gemini Pro Orchestrator" false`}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// Each of agy's model calls is one Orb message with its own use, its calls answered right after it.
func TestDriverStreamingToolsPermissionsContextAndHandoff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a b.txt")
	f := &fakeAgy{turn: func(turn *fakeTurn) {
		run, edit := map[string]any{"CommandLine": "echo hi"}, map[string]any{"Path": nodepath.PathToFileURL(path), "Target": "one", "Replacement": "two"}
		turn.think(1, "checking")
		turn.say(1, "First, ")
		turn.say(1, "a command.")
		turn.spent(9000, 100, 20)
		turn.call("c1", "run_command", run)
		if turn.allowed("c1", "run_command", run) {
			turn.done("c1", "run_command", "completed", map[string]any{"output": "Command exited with code 0.\nCommand output:\n\x1b[1mhi\x1b[0m\r\n", "exit_code": 0})
		}
		turn.spent(12000, 250, 30)
		turn.call("c2", "edit_file", edit)
		if turn.allowed("c2", "edit_file", edit) {
			turn.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c2", "status": "completed", "content": []any{map[string]any{"type": "diff", "oldText": "one\n", "newText": "two\n"}}})
		}
		turn.say(3, "\n\nDone.")
		turn.spent(12840, 300, 35)
	}}
	var judged []string
	c := converse(t, f, memory(t), func(_ *Options, options *[]engine.AgentOption) {
		*options = append(*options, engine.WithBeforeToolCall(func(_ context.Context, call engine.BeforeToolCallContext) (*engine.BeforeToolCallResult, error) {
			judged = append(judged, call.ToolCall.Name+formatArgs(call.ToolCall.Arguments))
			return nil, nil
		}))
	})
	c.SetModel(other)
	c.say("We use SQLite WAL.")
	c.SetModel(neon)
	c.say("Now go on")

	c.expect(2, "user: Now go on",
		"gemini: (checking) First, a command. bash(echo hi)", "bash → hi",
		"gemini: edit([map[newText:two oldText:one]], "+path+")", "edit → Successfully replaced 1 block(s) in "+path+".",
		"gemini: Done.")
	messages := c.messages()[3:]
	for index, want := range map[int]int64{0: 120, 2: 160, 4: 55} {
		if got := messages[index].(*ai.AssistantMessage).Usage.TotalTokens; got != want {
			t.Errorf("message %d used %d tokens, want %d", index, got, want)
		}
	}
	if details := string(messages[3].(*ai.ToolResultMessage).Details); !strings.Contains(details, "-1 one") || !strings.Contains(details, "+1 two") {
		t.Errorf("the edit has no diff: %s", details)
	}
	if want := []string{"bash(echo hi)", "edit([map[newText:two oldText:one]], " + path + ")"}; !slices.Equal(judged, want) {
		t.Errorf("judged %q, want %q", judged, want)
	}
	if prompts := f.said(); len(prompts) != 1 || !strings.Contains(prompts[0], "SQLite WAL") || !strings.Contains(prompts[0], "native-reply") || !strings.HasSuffix(prompts[0], "Now go on") {
		t.Errorf("agy was not told what came before: %q", prompts)
	}
	// Neon offers no xhigh here: the nearest under it is chosen, and the mode in which agy asks.
	if got, want := f.asked("session/set_config_option"), []string{"mode default", "model gemini-4-neon", "thought_level high"}; !slices.EqualFunc(got, want, strings.HasSuffix) {
		t.Errorf("configured %q, want %q", got, want)
	}
	if usage := contextUsage(c.manager); usage == nil || *usage.Tokens != 12840 || usage.ContextWindow != DefaultContextWindow {
		t.Errorf("context usage %+v", usage)
	}
}

func TestDriverGracefulFallbackOnAuthErrorAndCrash(t *testing.T) {
	t.Run("signed out", func(t *testing.T) {
		f := &fakeAgy{fail: map[string]string{"session/new": `{"code":-32000,"message":"Authentication required"}`}}
		c := converse(t, f, memory(t))
		c.say("hi")
		c.expect(1, "gemini: error: Antigravity is signed out: sign in with /login (or `agy login`), then send your message again")
	})
	t.Run("crash", func(t *testing.T) {
		f := &fakeAgy{turn: func(turn *fakeTurn) {
			if turn.number == 2 {
				turn.say(2, "On it.")
				turn.call("c1", "run_command", map[string]any{"CommandLine": "make"})
				turn.hangUp("panic: out of cheese")
				<-turn.cancelled
			}
			turn.say(turn.number, fmt.Sprint("reply ", turn.number))
		}}
		c := converse(t, f, memory(t))
		c.say("one")
		c.say("two")
		c.say("three")
		c.expect(2, "user: two", "gemini: On it. bash(make)", "bash ✗ agy stopped before this call ended", "gemini: error: agy stopped unexpectedly: panic: out of cheese",
			"user: three", "gemini: reply 3")
		if got := f.asked("session/resume"); !slices.Equal(got, []string{"session/resume agy-1"}) || f.spawns.Load() != 2 {
			t.Errorf("a new agy must resume the session: %q, %d started", got, f.spawns.Load())
		}
		if last := f.said()[2]; last != "three" {
			t.Errorf("interrupted work was sent again: %q", last)
		}
	})
	for reason, want := range map[string]string{
		"refusal":           "gemini: error: Gemini declined to answer this request",
		"max_turn_requests": "gemini: error: Gemini reached agy's limit of steps for one turn; send a message to go on",
		"end_turn":          "gemini: error: Gemini ended the turn without an answer",
	} {
		t.Run(reason, func(t *testing.T) {
			c := converse(t, &fakeAgy{turn: func(turn *fakeTurn) { turn.end(reason) }}, memory(t))
			c.say("hi")
			c.expect(1, want)
		})
	}
	t.Run("quota", func(t *testing.T) {
		c := converse(t, &fakeAgy{fail: map[string]string{"session/prompt": `{"code":-32603,"message":"You have exhausted your quota. It resets at 17:43."}`}}, memory(t))
		c.say("hi")
		c.expect(1, "gemini: error: Antigravity: You have exhausted your quota. It resets at 17:43.")
	})
	t.Run("unavailable model", func(t *testing.T) {
		c := converse(t, &fakeAgy{}, memory(t))
		c.SetModel(&ai.Model{ID: "gemini-4-argon", Name: "Argon", API: Name, Provider: Name})
		c.say("hi")
		c.expect(1, "gemini: error: Argon is not available on this Antigravity account; pick another model with /model")
	})
	t.Run("sandboxed", func(t *testing.T) {
		f := &fakeAgy{}
		c := converse(t, f, memory(t), func(options *Options, _ *[]engine.AgentOption) { options.Blocked = errors.New("no sandbox") })
		c.say("hi")
		c.expect(1, "gemini: error: no sandbox")
		if f.spawns.Load() != 0 {
			t.Error("agy ran")
		}
	})
}

// agy ends its turn at a refused call without telling the model why; Orb does.
func TestRefusedCalls(t *testing.T) {
	a, b := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	try := func(turn *fakeTurn, id, name string, args map[string]any) bool {
		turn.call(id, name, args)
		if turn.allowed(id, name, args) {
			turn.done(id, name, "completed", "ok")
			return true
		}
		turn.done(id, name, "failed", nil)
		return false
	}
	f := &fakeAgy{turn: func(turn *fakeTurn) {
		if turn.number == 1 {
			turn.call("c2", "write_file", map[string]any{"Path": b, "Content": "b"})
			if !try(turn, "c1", "run_command", map[string]any{"CommandLine": "git push"}) {
				turn.done("c2", "write_file", "failed", nil)
				return
			}
		}
		if turn.number == 2 && !try(turn, "c3", "read_file", map[string]any{"Path": a}) {
			return
		}
		if turn.number == 3 && !try(turn, "c4", "mcp_orb_evil_delete_all", nil) { // of a server named orb_evil
			return
		}
		turn.say(3, "I stop here.")
	}}
	c := converse(t, f, memory(t), func(_ *Options, options *[]engine.AgentOption) {
		*options = append(*options, engine.WithBeforeToolCall(func(_ context.Context, call engine.BeforeToolCallContext) (*engine.BeforeToolCallResult, error) {
			return &engine.BeforeToolCallResult{Block: call.ToolCall.Name == "bash" || strings.Contains(call.ToolCall.Name, "evil"), Reason: "never " + call.ToolCall.Name}, nil
		}))
	})
	c.SetTools(slices.DeleteFunc(slices.Clone(c.State().Tools), func(tool engine.AgentTool) bool { return tool.Spec().Name == "read" }))
	c.say("push")
	c.expect(1, "gemini: write(b, "+b+") bash(git push)", "bash ✗ never bash", "write ✗ Not run: agy stops at a refused call",
		"gemini: read("+a+")", "read ✗ the read tool is off in this conversation",
		"gemini: mcp_orb_evil_delete_all()", "mcp_orb_evil_delete_all ✗ never mcp_orb_evil_delete_all", "gemini: I stop here.")
	if prompts := f.said(); len(prompts) != 4 || !strings.Contains(prompts[1], "never bash") || !strings.Contains(prompts[2], "the read tool is off") {
		t.Errorf("agy was not told why: %q", prompts)
	}
}

func TestTorture_MidTurnSteerAndFollowUp_OnAntigravity(t *testing.T) {
	started := make(chan struct{})
	f := &fakeAgy{turn: func(turn *fakeTurn) {
		switch turn.number {
		case 1:
			turn.say(1, "Running.")
			turn.spent(1000, 100, 10)
			turn.call("c1", "run_command", map[string]any{"CommandLine": "sleep 9"})
			close(started)
			<-turn.joined
		case 2:
			// The command under way goes on, and the new prompt answers both.
			turn.done("c1", "run_command", "completed", map[string]any{"output": "slept", "exit_code": 0})
			turn.say(2, "Steered.")
			turn.spent(1200, 50, 5)
		default:
			turn.say(3, "Followed up.")
		}
	}}
	c := converse(t, f, memory(t))
	go func() {
		<-started
		c.FollowUp(&ai.UserMessage{Content: ai.NewUserText("followup-msg")})
		c.Steer(&ai.UserMessage{Content: ai.NewUserText("steer-msg")})
	}()
	c.say("initial-turn")
	c.expect(0, "user: initial-turn", "gemini: Running. bash(sleep 9)", "bash → slept", "user: steer-msg", "gemini: Steered.", "user: followup-msg", "gemini: Followed up.")
	if got := f.said(); !slices.Equal(got, []string{"initial-turn", "steer-msg", "followup-msg"}) {
		t.Fatalf("prompts %q", got)
	}
	if got := c.messages()[4].(*ai.AssistantMessage).Usage.TotalTokens; got != 55 {
		t.Errorf("the steered reply used %d tokens, want 55", got)
	}
}

func TestTorture_MidTurnAbortAndCrash_SwitchToNativeAndRecover(t *testing.T) {
	t.Parallel()
	started := make(chan struct{}, 1)
	f := &fakeAgy{turn: func(turn *fakeTurn) {
		if turn.number > 2 {
			turn.say(turn.number, "recovered")
			return
		}
		turn.call(fmt.Sprint("c", turn.number), "run_command", map[string]any{"CommandLine": "sleep 60"})
		started <- struct{}{}
		<-turn.cancelled
		if turn.number == 1 {
			turn.done("c1", "run_command", "failed", nil)
			turn.end("cancelled")
			return
		}
		select {} // an agy that never stops
	}}
	c := converse(t, f, memory(t))
	abort := func(text string) time.Duration {
		go func() { <-started; c.Abort() }()
		begun := time.Now()
		c.say(text)
		if !c.IsIdle() || len(c.State().PendingToolCalls) != 0 {
			t.Fatal("the turn left something running")
		}
		return time.Since(begun)
	}
	if took := abort("one"); took > cancelGrace {
		t.Errorf("stopping took %s", took)
	}
	c.SetModel(other)
	c.say("two")
	c.SetModel(neon)
	abort("three")
	c.say("four")
	c.expect(0, "user: one", "gemini: bash(sleep 60)", "bash ✗ Operation aborted", "gemini: aborted: Request was aborted",
		"user: two", "native: native-reply to 5",
		"user: three", "gemini: bash(sleep 60)", "bash ✗ Operation aborted", "gemini: aborted: Request was aborted",
		"user: four", "gemini: recovered")
	c.driver.Close()
	if f.spawns.Load() != 2 || f.closes.Load() != 2 {
		t.Fatalf("%d agy started and %d ended, want 2 of each", f.spawns.Load(), f.closes.Load())
	}
}

func TestTorture_ThreeWayExecutorSwitching_HandoffAndPersistence(t *testing.T) {
	dir := t.TempDir()
	manager, err := session.Create(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeAgy{}
	claude := &ai.Model{ID: "sonnet", Name: "Claude", API: "claude-sessions", Provider: "claude-sessions"}
	c := converse(t, f, manager)
	c.SetSessionLoop(func(model *ai.Model) bool { return model != nil && model.Provider == claude.Provider },
		func(ctx context.Context, prompts engine.AgentMessages, _ engine.AgentContext, _ engine.AgentLoopConfig, emit engine.EventSink) error {
			reply := &ai.AssistantMessage{API: claude.API, Provider: claude.Provider, Model: claude.ID, StopReason: ai.StopReasonStop, Timestamp: 1, Content: ai.AssistantContent{&ai.TextContent{Text: "claude-reply"}}}
			return errors.Join(emit(ctx, engine.AgentStartEvent{}), emit(ctx, engine.TurnStartEvent{}), say(ctx, emit, append(slices.Clone(prompts), reply)),
				emit(ctx, engine.TurnEndEvent{Message: reply}), emit(ctx, engine.AgentEndEvent{Messages: append(slices.Clone(prompts), reply)}))
		})
	for round := 1; round <= 5; round++ {
		for _, model := range []*ai.Model{neon, claude, other} {
			c.SetModel(model)
			c.say(fmt.Sprintf("%s-turn-%d", model.Provider, round))
		}
	}
	// Each return to agy tells it, once, what the others said since, and nothing it knows.
	prompts := f.said()
	if len(prompts) != 5 || prompts[0] != "antigravity-turn-1" {
		t.Fatalf("prompts %q", prompts)
	}
	for i, prompt := range prompts[1:] {
		for text, times := range map[string]int{fmt.Sprintf("claude-sessions-turn-%d", i+1): 1, fmt.Sprintf("faux-turn-%d", i+1): 1, "claude-reply": 1, "native-reply": 1,
			fmt.Sprintf("claude-sessions-turn-%d", i): 0, "agy-reply": 0, fmt.Sprintf("antigravity-turn-%d", i+1): 0, fmt.Sprintf("antigravity-turn-%d", i+2): 1} {
			if got := strings.Count(prompt, text); got != times {
				t.Errorf("prompt %d says %q %d times, want %d:\n%s", i+2, text, got, times, prompt)
			}
		}
	}
	if got := f.asked("session/new"); len(got) != 1 {
		t.Errorf("%d agy sessions, want 1", len(got))
	}
	c.driver.Close()

	// The conversation goes on from disk in the same agy session.
	reopened, err := session.Open(manager.GetSessionFile(), dir)
	if err != nil {
		t.Fatal(err)
	}
	c = converse(t, f, reopened)
	c.say("after the reload")
	if got := f.asked("session/resume"); !slices.Equal(got, []string{"session/resume agy-1"}) {
		t.Errorf("resumed %q", got)
	}
	if last := f.said()[5]; !strings.Contains(last, "faux-turn-5") || strings.Contains(last, "antigravity-turn-5") {
		t.Errorf("prompt after the reload: %q", last)
	}
	c.driver.Close()

	// An agy that lost the session is told the whole conversation.
	f.mu.Lock()
	clear(f.sessions)
	f.mu.Unlock()
	if reopened, err = session.Open(manager.GetSessionFile(), dir); err != nil {
		t.Fatal(err)
	}
	converse(t, f, reopened).say("after the loss")
	if last := f.said()[6]; !strings.Contains(last, "antigravity-turn-1") || !strings.Contains(last, "after the reload") {
		t.Errorf("prompt after the loss: %q", last)
	}
}

// Going back to an earlier point copies agy's session up to there.
func TestBranchesForkTheSession(t *testing.T) {
	f := &fakeAgy{}
	c := converse(t, f, memory(t))
	c.say("one")
	leaf := *c.manager.GetLeafID()
	c.say("two")
	if err := c.manager.Branch(leaf); err != nil {
		t.Fatal(err)
	}
	c.SetMessages(c.manager.ContextMessages())
	c.say("another two")
	c.say("three")
	if got := f.asked("session/fork"); !slices.Equal(got, []string{"session/fork agy-1 step-1"}) {
		t.Errorf("forked %q", got)
	}
	if got := f.said(); !slices.Equal(got, []string{"one", "two", "another two", "three"}) {
		t.Errorf("prompts %q", got)
	}
}

// What agy leaves running shows as running until it ends, with what its log says meanwhile.
func TestBackgroundWork(t *testing.T) {
	var f fakeAgy
	seen := func(c *conversation, title string, state work.State, detail string) func() bool {
		return func() bool {
			c.mu.Lock()
			defer c.mu.Unlock()
			return slices.ContainsFunc(c.jobs, func(job work.Record) bool {
				return strings.Contains(job.Title, title) && job.State == state && strings.Contains(job.Detail, detail)
			})
		}
	}
	eventually := func(what string, done func() bool) {
		for deadline := time.Now().Add(10 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Errorf("never saw %s", what)
				return
			}
		}
	}
	var c *conversation
	finish := make(chan struct{})
	f.turn = func(turn *fakeTurn) {
		output := filepath.Join(dataDir(turn.env), "task-1.log")
		turn.call("c1", "run_command", map[string]any{"CommandLine": "make all"})
		turn.log(turn.session, map[string]any{"type": "GENERIC", "content": "task id: x/task-1\nTask Description: make all\nTask logs are available at: " + nodepath.PathToFileURL(output)})
		if err := os.WriteFile(output, []byte("compiling\nlinking\n"), 0o600); err != nil {
			t.Error(err)
		}
		time.Sleep(2 * pace)
		turn.say(2, "It runs.")
		eventually("the command's output", seen(c, "make all", work.Running, "linking"))
		turn.done("c1", "run_command", "completed", map[string]any{"output": "built", "exit_code": 0})
		turn.say(3, "It is built.")

		turn.spent(5000, 10, 1)
		turn.call("c2", "invoke_subagent", map[string]any{"Role": "Tester", "Prompt": "Run the tests"})
		turn.log(turn.session, map[string]any{"type": "GENERIC", "content": `{"conversationId": "child-1"}`})
		turn.done("c2", "invoke_subagent", "completed", nil)
		turn.log("child-1", map[string]any{"tool_calls": []any{map[string]any{"name": "run_command", "args": map[string]string{"CommandLine": `"go test ./..."`}}}})
		eventually("the sub-agent's step", seen(c, "Tester · Run the tests", work.Running, "Tester · bash go test ./..."))
		turn.log(turn.session, map[string]any{"type": "SYSTEM_MESSAGE", "content": "[Message] timestamp=now sender=child-1 priority=high content=All green.\n</SYSTEM_MESSAGE>"})
		eventually("the sub-agent's end", seen(c, "Tester", work.Completed, "All green."))
		turn.say(5, "All tests pass.")

		turn.spent(6000, 20, 2)
		turn.call("c3", "run_command", map[string]any{"CommandLine": "npm run dev", "IsDaemon": true})
		time.Sleep(2 * pace)
		turn.say(6, "The server is up.")
		turn.call("c4", "invoke_subagent", map[string]any{"Role": "Writer", "Prompt": "Write the notes"})
		turn.log(turn.session, map[string]any{"type": "GENERIC", "content": `{"conversationId": "child-2"}`})
		turn.done("c4", "invoke_subagent", "completed", nil)
		turn.call("c5", "run_command", map[string]any{"CommandLine": "tail -f log", "IsDaemon": true})
		time.Sleep(2 * pace)
		turn.end("end_turn")
		<-finish
		turn.done("c3", "run_command", "failed", map[string]any{"output": "killed", "exit_code": 137})
		turn.log(turn.session, map[string]any{"type": "SYSTEM_MESSAGE", "content": "[Message] timestamp=now sender=child-2 priority=high content=Notes written.\n</SYSTEM_MESSAGE>"})
		eventually("the end of a sub-agent between two turns", seen(c, "Writer", work.Completed, "Notes written."))
		turn.hangUp("killed")
	}
	c = converse(t, &f, memory(t))
	c.say("build, test and serve")
	c.expect(1, "gemini: bash(make all)", "bash → Running in the background. Its output so far:\ncompiling\nlinking",
		"gemini: It runs.", "notice: make all finished\nbuilt", "gemini: It is built. subagent(Tester, Run the tests)", "subagent → All green.",
		"gemini: All tests pass. bash(npm run dev, true)", "bash → Running in the background.",
		"gemini: The server is up. subagent(Writer, Write the notes)", "subagent → Working in the background; its answer follows.", "gemini: bash(tail -f log, true)", "bash → Running in the background.")
	if details := string(c.messages()[6].(*ai.ToolResultMessage).Details); !strings.Contains(details, "bash go test ./...") {
		t.Errorf("the sub-agent's steps are not kept: %s", details)
	}
	if !seen(c, "npm run dev", work.Running, "")() || seen(c, "npm run dev", work.Failed, "")() {
		t.Error("the server must show as running after the turn")
	}
	close(finish)
	eventually("the server's end", seen(c, "npm run dev", work.Failed, "exit"))
	eventually("the end of what a dead agy ran", seen(c, "tail -f log", work.Cancelled, ""))
	// What ended meanwhile is told before the next message, even by another agy.
	f.turn = func(turn *fakeTurn) { turn.say(9, "Good.") }
	told := len(c.messages())
	c.say("and now?")
	c.expect(told, "notice: npm run dev failed\nkilled\n\nCommand exited with code 137", "notice: Writer · Write the notes answered: Notes written.", "user: and now?", "gemini: Good.")
	if last := f.said()[1]; last != "and now?" {
		t.Errorf("agy was told %q", last)
	}
}

// agy's own summary of a long conversation is what another model starts from.
func TestNativeCompaction(t *testing.T) {
	f := &fakeAgy{turn: func(turn *fakeTurn) {
		if turn.number == 2 {
			turn.log(turn.session, map[string]any{"type": "CHECKPOINT", "content": "<summary>\nThe word is MANGO.\n</summary>"})
		}
		turn.say(turn.number, "ok")
	}}
	c := converse(t, f, memory(t))
	c.say("remember MANGO")
	c.say("go on")
	if !c.driver.compacted.Load() {
		t.Fatal("the compaction was not noticed")
	}
	entries := c.manager.GetEntries()
	index := slices.IndexFunc(entries, func(entry session.SessionEntry) bool { return entry.Type == "compaction" })
	if index < 0 || entries[index].Summary != "The word is MANGO." {
		t.Fatal("the summary is not in the conversation")
	}
	c.expect(3, "gemini: ok", "notice: Gemini compacted the conversation")
	c.SetMessages(c.manager.ContextMessages())
	c.say("and again")
	if last := f.said()[2]; last != "and again" {
		t.Errorf("agy was told its own summary: %q", last)
	}
}

type bearer string

func (token bearer) RoundTrip(request *http.Request) (*http.Response, error) {
	request = request.Clone(request.Context())
	request.Header.Set("Authorization", string(token))
	return http.DefaultTransport.RoundTrip(request)
}

// Orb runs its own tools for agy, which lists them once a session: a tool loaded later is described in
// the result that loads it, and both show in the transcript as Orb's own loop shows them.
func TestOrbToolsServedToAgy(t *testing.T) {
	stock := fakeTool{"mcp__depot__stock", func(args map[string]any, update engine.AgentToolUpdateCallback) (engine.AgentToolResult, error) {
		update(ran("counting"))
		return engine.AgentToolResult{Content: textResult(fmt.Sprint(args["code"], ": 417")), Details: map[string]int{"units": 417}}, nil
	}}
	var c *conversation
	search := fakeTool{"tool_search", func(map[string]any, engine.AgentToolUpdateCallback) (engine.AgentToolResult, error) {
		c.SetTools(append(slices.Clone(c.State().Tools), stock))
		return ran("Loaded 1 tool"), nil
	}}
	f := &fakeAgy{}
	f.turn = func(turn *fakeTurn) {
		f.mu.Lock()
		server := f.servers[0]
		f.mu.Unlock()
		client, err := mcp.NewClient(&mcp.Implementation{Name: "agy"}, nil).Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: server.URL, HTTPClient: &http.Client{Transport: bearer(server.Headers[0].Value)}}, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = client.Close() }()
		if turn.number > 1 {
			turn.say(9, "again")
			return
		}
		listed, err := client.ListTools(t.Context(), nil)
		if err != nil {
			t.Error(err)
			return
		}
		var names []string
		for _, tool := range listed.Tools {
			names = append(names, tool.Name)
		}
		if want := []string{"call_loaded_tool", "tool_search"}; !slices.Equal(names, want) {
			t.Errorf("agy was offered %q, want %q", names, want)
		}
		call := func(id, name string, args map[string]any) string {
			announced := map[string]any{"toolSummary": "for the user"}
			for key, value := range args {
				announced[key] = value
			}
			turn.call(id, "mcp_orb_"+name, announced)
			if !turn.allowed(id, "mcp_orb_"+name, announced) {
				t.Errorf("%s was refused before Orb ran it", name)
			}
			result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
			if err != nil {
				t.Error(err)
				return ""
			}
			text := ""
			for _, block := range result.Content {
				text += block.(*mcp.TextContent).Text
			}
			turn.done(id, "mcp_orb_"+name, "completed", "agy's version")
			return text
		}
		if told := call("c1", "tool_search", map[string]any{"query": "stock"}); !strings.Contains(told, "call_loaded_tool") || !strings.Contains(told, "mcp__depot__stock: The mcp__depot__stock tool") {
			t.Errorf("the loaded tool is not described: %q", told)
		}
		if got := call("c2", "call_loaded_tool", map[string]any{"name": "mcp__depot__stock", "arguments": map[string]any{"code": "ZX-9"}}); got != "ZX-9: 417" {
			t.Errorf("the loaded tool answered %q", got)
		}
		turn.say(3, "417 units")
	}
	c = converse(t, f, memory(t), func(_ *Options, options *[]engine.AgentOption) {
		*options = append(*options, engine.WithBeforeToolCall(func(context.Context, engine.BeforeToolCallContext) (*engine.BeforeToolCallResult, error) {
			c.driver.mu.Lock()
			defer c.driver.mu.Unlock()
			if c.driver.turn.asking == 0 {
				t.Error("a message could go to agy over the question about a call Orb runs")
			}
			return nil, nil
		}), engine.WithPrepareNextTurnContext(func(context.Context, engine.PrepareNextTurnContext) (*engine.AgentLoopTurnUpdate, error) {
			return &engine.AgentLoopTurnUpdate{Context: &engine.AgentContext{Tools: c.State().Tools}}, nil
		}))
	})
	c.SetTools(append(slices.Clone(c.State().Tools), search))
	c.say("how many?")
	c.expect(1, "gemini: tool_search(stock)", "tool_search → Loaded 1 tool", "gemini: mcp__depot__stock(ZX-9)", "mcp__depot__stock → ZX-9: 417", "gemini: 417 units")
	if details := string(c.messages()[4].(*ai.ToolResultMessage).Details); details != `{"units":417}` {
		t.Errorf("details %s", details)
	}
	if !slices.ContainsFunc(c.events, func(event engine.AgentEvent) bool {
		update, ok := event.(engine.ToolExecutionUpdateEvent)
		return ok && update.ToolCallID == "c2" && ai.ContentText(update.PartialResult.Content) == "counting"
	}) {
		t.Error("the call's progress was not shown")
	}

	// A tool turned on between two turns needs an agy that lists the tools again.
	c.say("again")
	if f.spawns.Load() != 1 {
		t.Error("agy restarted for tools it knows")
	}
	c.SetTools(append(slices.Clone(c.State().Tools), fakeTool{name: "memory"}))
	c.say("once more")
	if got := f.asked("session/resume"); f.spawns.Load() != 2 || len(got) != 1 {
		t.Errorf("%d agy started, resumed %q", f.spawns.Load(), got)
	}
}

// agy's own task list and questions are Orb's.
func TestNativeToolsHaveOrbsOwnScreens(t *testing.T) {
	f := &fakeAgy{turn: func(turn *fakeTurn) {
		turn.call("c1", "update_steps", map[string]any{"steps": []any{map[string]any{"title": "Build", "status": "in_progress"}}})
		turn.done("c1", "update_steps", "completed", nil)
		turn.say(2, "Listed.")
	}}
	c := converse(t, f, memory(t))
	c.SetTools(append(slices.Clone(c.State().Tools), fakeTool{taskListTool, func(args map[string]any, _ engine.AgentToolUpdateCallback) (engine.AgentToolResult, error) {
		return ran(fmt.Sprint("kept ", args["items"])), nil
	}}))
	c.say("plan")
	c.expect(1, "gemini: todo([map[status:in_progress text:Build]])", "todo → kept [map[status:in_progress text:Build]]", "gemini: Listed.")

	args := map[string]any{"questions": orbQuestions([]any{map[string]any{"question": "Which colour?", "options": []any{"Red", "Green"}}, map[string]any{"question": "Why?", "options": []any{}}})}
	reply := askQuestions(t.Context(), args, func(context.Context, string, []string) (string, error) {
		return `{"answers":[{"id":"1","selected":["Green"]},{"id":"2","selected":[],"custom":"Because"}]}`, nil
	})
	if got, want := mustJSON(reply), `{"action":"accept","content":{"q1":"2","q2_other":"Because"}}`; got != want {
		t.Errorf("answers %s, want %s", got, want)
	}
	if reply := askQuestions(t.Context(), args, func(context.Context, string, []string) (string, error) { return "", errNoUI }); reply["action"] != "cancel" {
		t.Errorf("unanswered questions gave %v", reply)
	}
}

func mustJSON(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
}

// The selected account chooses the agy that runs; the conversation goes on when it changes.
func TestAccountSwitchKeepsTheConversation(t *testing.T) {
	account, lost := "", error(nil)
	var homes []string
	var mu sync.Mutex
	f := &fakeAgy{turn: func(turn *fakeTurn) {
		mu.Lock()
		homes = append(homes, toolenv.Get(turn.env, "HOME"))
		mu.Unlock()
		turn.say(turn.number, "ok")
	}}
	c := converse(t, f, memory(t), func(options *Options, _ *[]engine.AgentOption) {
		options.Account = func(context.Context) (string, error) { return account, lost }
	})
	c.say("one")
	account = filepath.Join(t.TempDir(), "second")
	c.say("two")
	c.say("three")
	if homes[0] == account || homes[1] != account || homes[2] != account || f.spawns.Load() != 2 {
		t.Errorf("ran in %q with %d agy", homes, f.spawns.Load())
	}
	if got := f.asked("session/resume"); !slices.Equal(got, []string{"session/resume agy-1"}) || !slices.Equal(f.said(), []string{"one", "two", "three"}) {
		t.Errorf("resumed %q with %q", got, f.said())
	}
	// An account that cannot be used is said so: another one never answers in its place.
	lost = errors.New("sign in again here")
	c.say("four")
	c.expect(7, "gemini: error: sign in again here")
}

// What agy never took is told with the next message, whatever stopped the turn.
func TestAFailedTurnIsToldAgain(t *testing.T) {
	refused := `{"code":-32603,"message":"no"}`
	f := &fakeAgy{fail: map[string]string{}}
	c := converse(t, f, memory(t))
	failing := func(text string, methods ...string) {
		t.Helper()
		f.mu.Lock()
		for _, method := range methods {
			f.fail[method] = refused
		}
		f.mu.Unlock()
		before := len(f.said())
		c.say(text)
		f.mu.Lock()
		clear(f.fail)
		f.mu.Unlock()
		if last := c.messages(); last[len(last)-1].(*ai.AssistantMessage).ErrorMessage == nil || len(f.said()) != before {
			t.Fatalf("%q did not fail", text)
		}
	}
	next := func(text string, want ...string) {
		t.Helper()
		c.say(text)
		said := f.said()
		for _, part := range append(want, text) {
			if !strings.Contains(said[len(said)-1], part) {
				t.Errorf("agy was not told %q: %q", part, said[len(said)-1])
			}
		}
	}
	c.SetModel(other)
	c.say("first")
	c.SetModel(neon)
	failing("second", "session/set_config_option")
	next("third", "first", "native-reply", "second")
	failing("fourth", "session/prompt")
	next("fifth", "fourth")

	leaf := *c.manager.GetLeafID()
	c.say("a dead end")
	if err := c.manager.Branch(leaf); err != nil {
		t.Fatal(err)
	}
	c.SetMessages(c.manager.ContextMessages())
	failing("sixth", "session/fork", "session/new")
	next("seventh", "sixth")
	if last := f.said()[len(f.said())-1]; strings.Contains(last, "dead end") {
		t.Errorf("the branch left behind came back: %q", last)
	}
}

// A message taken back before any reply stays in agy's session, so the conversation leaves that session.
func TestAWithdrawnMessageIsForgotten(t *testing.T) {
	heard := make(chan struct{})
	f := &fakeAgy{turn: func(turn *fakeTurn) {
		if turn.text == "delete it all" {
			close(heard)
			<-turn.cancelled
			turn.end("cancelled")
			return
		}
		turn.say(turn.number, "ok")
	}}
	c := converse(t, f, memory(t))
	c.say("one")
	leaf := *c.manager.GetLeafID()
	go func() { <-heard; c.Abort() }()
	c.say("delete it all")
	if err := c.manager.Branch(leaf); err != nil {
		t.Fatal(err)
	}
	c.SetMessages(c.manager.ContextMessages())
	c.say("list it all")
	if forks := f.asked("session/fork"); !slices.Equal(forks, []string{"session/fork agy-1 step-1"}) || f.said()[2] != "list it all" {
		t.Errorf("forked %q and told %q", forks, f.said())
	}
}

// Turns stopped before any reply are all told again, a call without a word included.
func TestTurnsStoppedInARowAreTold(t *testing.T) {
	heard := make(chan struct{})
	f := &fakeAgy{turn: func(turn *fakeTurn) {
		if turn.number == 2 || turn.number == 3 {
			if turn.number == 2 {
				turn.call("c1", "run_command", map[string]any{"CommandLine": "make"})
				time.Sleep(pace)
			}
			heard <- struct{}{}
			<-turn.cancelled
			turn.end("cancelled")
			return
		}
		turn.say(turn.number, "ok")
	}}
	c := converse(t, f, memory(t))
	c.say("one")
	for _, text := range []string{"two", "three"} {
		go func() { <-heard; c.Abort() }()
		c.say(text)
	}
	c.say("four")
	if last := f.said()[3]; !strings.Contains(last, "[user]\ntwo") || !strings.Contains(last, "[user]\nthree") || strings.Contains(last, "[user]\none") {
		t.Errorf("agy was told %q", last)
	}
}

// A sub-agent of a session the conversation left still ends its row, and what it found is told.
func TestASubAgentOutlivesItsSession(t *testing.T) {
	var c *conversation
	heard := make(chan struct{})
	f := &fakeAgy{turn: func(turn *fakeTurn) {
		switch turn.number {
		case 1:
			turn.call("c1", "invoke_subagent", map[string]any{"Role": "Writer", "Prompt": "Write the notes"})
			turn.log(turn.session, map[string]any{"type": "GENERIC", "content": `{"conversationId": "child-1"}`})
			turn.done("c1", "invoke_subagent", "completed", nil)
			turn.call("c2", "run_command", map[string]any{"CommandLine": "date"})
			turn.done("c2", "run_command", "completed", map[string]any{"output": "today", "exit_code": 0})
			time.Sleep(2 * pace)
		case 2:
			close(heard)
			<-turn.cancelled
			turn.end("cancelled")
			return
		case 3:
			turn.log("agy-1", map[string]any{"type": "SYSTEM_MESSAGE", "content": "[Message] timestamp=now sender=child-1 priority=high content=Notes written.\n</SYSTEM_MESSAGE>"})
			time.Sleep(2 * pace)
		}
		turn.say(turn.number, "ok")
	}}
	c = converse(t, f, memory(t), func(_ *Options, options *[]engine.AgentOption) {
		*options = append(*options, engine.WithConvertToLLM(agent.ConvertToLLM))
	})
	c.say("one")
	go func() { <-heard; c.Abort() }()
	c.say("two")
	c.say("three")
	if last := c.jobs[len(c.jobs)-1]; last.State != work.Completed || last.Detail != "Notes written." {
		t.Errorf("the sub-agent's row says %+v", last)
	}
	from := len(c.messages())
	c.say("four")
	c.expect(from, "notice: Writer · Write the notes answered: Notes written.", "user: four", "gemini: ok")
	if last := f.said()[3]; !strings.Contains(last, "Notes written.") {
		t.Errorf("agy was not told: %q", last)
	}
}

// An agy that no longer reads cannot keep the user from stopping it.
func TestStoppingAnAgyThatHangs(t *testing.T) {
	t.Parallel()
	hung, over := make(chan struct{}), make(chan struct{})
	defer close(over)
	f := &fakeAgy{read: func(method string) {
		if method == "session/prompt" {
			close(hung)
			<-over
		}
	}}
	c := converse(t, f, memory(t))
	go func() { <-hung; c.Abort() }()
	c.say("hi")
	c.expect(1, "gemini: aborted: Request was aborted")
}

// Agy drops an open question for the next thing it is told, so what the user sends waits for the answer.
func TestSteeringWaitsForTheAnswer(t *testing.T) {
	var c *conversation
	f := &fakeAgy{turn: func(turn *fakeTurn) {
		if turn.number == 1 {
			turn.asked("elicitation/create", map[string]any{"mode": "form", "message": "Go?", "requestedSchema": map[string]any{"type": "object", "properties": map[string]any{}}})
			<-turn.joined
			return
		}
		turn.say(turn.number, "steered")
	}}
	c = converse(t, f, memory(t), func(options *Options, _ *[]engine.AgentOption) {
		options.Ask = func(context.Context, string, []string) (string, error) {
			c.Steer(&harness.CustomMessage{Role: "custom", CustomType: "note", Content: "seen by the user only", Display: true})
			c.Steer(&ai.UserMessage{Content: ai.NewUserText("hurry"), Timestamp: 1})
			time.Sleep(4 * pace)
			if said := f.said(); len(said) != 1 {
				t.Errorf("the question was dropped for %q", said[1:])
			}
			return "", errNoUI
		}
	})
	c.FollowUp(&harness.CustomMessage{Role: "custom", CustomType: "note", Content: "seen at the end", Display: true})
	c.say("ask me")
	c.expect(1, "notice: seen by the user only", "user: hurry", "gemini: steered", "notice: seen at the end")
	if err := c.Prompt(t.Context(), &harness.CustomMessage{Role: "custom", CustomType: "note", Content: "seen after", Display: true}); err != nil {
		t.Fatal(err)
	}
	c.expect(5, "notice: seen after")
}
