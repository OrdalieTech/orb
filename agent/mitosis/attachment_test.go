package mitosis

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"regexp"
	goruntime "runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/internal/document"

	runtime "github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai/providers/faux"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/mitosis/protocol"
	"github.com/OrdalieTech/orb/plugins/persistent"
	"github.com/OrdalieTech/orb/plugins/usage"
)

// attached is a faux-model runtime with an attachment at generation 1.
func attached(t *testing.T, steps ...faux.ResponseStep) (*Attachment, *runtime.AgentSessionRuntime) {
	t.Helper()
	return attachedWith(t, Options{}, steps...)
}

func attachedWith(t *testing.T, options Options, steps ...faux.ResponseStep) (*Attachment, *runtime.AgentSessionRuntime) {
	t.Helper()
	ctx := t.Context()
	cwd := t.TempDir()
	manager, _ := session.InMemory(cwd)
	provider := faux.New(faux.Options{})
	provider.SetResponses(steps)
	skills := []runtime.Skill{{Name: "review", Description: "Review a change", Content: "Read the diff.", FilePath: "/virtual/SKILL.md"}}
	host, err := runtime.NewAgentSessionRuntime(ctx, runtime.AgentSessionOptions{CWD: cwd, AgentDir: t.TempDir(), SessionManager: manager, Model: provider.GetModel(), StreamFn: provider.StreamSimple, Resources: &runtime.Resources{Skills: skills}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { host.Dispose(context.Background()) })
	options.InstanceID, options.Store, options.Authorize = protocol.NewID(), &document.Memory{}, func(mitosis.Request) bool { return true }
	a, err := Attach(ctx, host, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	if err = a.SetGeneration("1"); err != nil {
		t.Fatal(err)
	}
	return a, host
}

var peer = mitosis.Principal{PeerID: "peer", Subject: mitosis.Subject{Kind: "controller"}}

// request is a call on the attached instance's current session.
func request(a *Attachment, method string, args any) mitosis.Request {
	target := a.control.Target()
	return mitosis.Request{Principal: peer, Generation: "1", Call: mitosis.Call{InstanceID: a.options.InstanceID, Service: protocol.Service, Method: method, SessionID: target.SessionID, Expected: mitosis.Expected{Generation: "1", Revision: target.Revision}, OperationID: protocol.NewID(), Args: mitosis.JSON(args)}}
}

// settle waits for a call's receipt to leave accepted and running.
func settle(t *testing.T, a *Attachment, r mitosis.Request) mitosis.Receipt {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		receipt, err := a.ledger.Get(r.Principal, r.Call.InstanceID, r.Call.OperationID)
		if err != nil {
			t.Fatal(err)
		}
		if receipt.Status != "accepted" && receipt.Status != "running" || time.Now().After(deadline) {
			return receipt
		}
	}
}

// call sends a call and waits for its outcome; a call refused up front reports its error code.
func call(t *testing.T, a *Attachment, method string, args any) (mitosis.Receipt, string) {
	t.Helper()
	r := request(a, method, args)
	if _, err := a.Invoke(t.Context(), "call", mitosis.JSON(r)); err != nil {
		return mitosis.Receipt{}, mitosis.Code(err)
	}
	return settle(t, a, r), ""
}

func TestCloseAttachmentKeepsRuntime(t *testing.T) {
	a, host := attached(t)
	_ = a.Close()
	if _, err := host.NewSession(context.Background(), nil); err != nil {
		t.Fatal("attachment disposed runtime", err)
	}
}

func TestAcceptedWorkOutlivesConnectionAndAttachment(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	a, host := attached(t, faux.Factory(func(context.Context, ai.Context, *ai.StreamOptions, faux.State, *ai.Model) (*ai.AssistantMessage, error) {
		close(started)
		<-release
		return faux.AssistantMessage("finished independently"), nil
	}))
	r := request(a, "prompt", map[string]string{"text": "work"})
	connection, disconnect := context.WithCancel(t.Context())
	raw, err := a.Invoke(connection, "call", mitosis.JSON(r))
	var receipt mitosis.Receipt
	if err != nil || json.Unmarshal(raw, &receipt) != nil || receipt.Status != "accepted" {
		t.Fatal(receipt, err)
	}
	<-started
	disconnect()
	_ = a.Close()
	close(release)
	if receipt = settle(t, a, r); receipt.Status != "succeeded" {
		t.Fatal(receipt)
	}
	if _, err = host.NewSession(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestCompletedPagesDoNotExhaustSnapshotSlots(t *testing.T) {
	a, _ := attached(t)
	a.mu.Lock()
	for range 3 {
		a.appendMessage(json.RawMessage(`{"role":"user","content":"hello"}`))
	}
	a.mu.Unlock()
	page := func(id, offset string, limit int) (string, string) {
		t.Helper()
		raw, err := a.observe("", id, offset, 0, limit)
		var p struct {
			ID     string `json:"snapshot_id"`
			Offset string `json:"offset"`
		}
		if err != nil || json.Unmarshal(raw, &p) != nil || p.ID == "" {
			t.Fatalf("page: %v %s", err, raw)
		}
		return p.ID, p.Offset
	}
	id, next := page("", "", 1)
	if next == "" {
		t.Fatal("expected multiple pages")
	}
	for range 8 {
		page("", "", 10)
	}
	if _, offset := page(id, next, 10); offset != "" {
		t.Fatal("lost in-progress snapshot")
	}
	for range 4 {
		page("", "", 1)
	}
	if _, err := a.observe("", "", "", 0, 1); mitosis.Code(err) != "resource_exhausted" {
		t.Fatalf("active snapshot limit: %v", err)
	}
}

func TestSnapshotExpiresWhenLocalTranscriptResets(t *testing.T) {
	a, host := attached(t)
	raw, err := a.observe("", "", "", 0)
	var snapshot struct {
		ID     string `json:"snapshot_id"`
		Cursor string `json:"cursor"`
	}
	if err != nil || json.Unmarshal(raw, &snapshot) != nil {
		t.Fatal(err)
	}
	host.Session().Agent().SetMessages(nil)
	if _, err = a.observe(snapshot.Cursor, "", "", 0); mitosis.Code(err) != "cursor_expired" {
		t.Fatal(err)
	}
	if _, err = a.observe("", snapshot.ID, "", 0); mitosis.Code(err) != "cursor_expired" {
		t.Fatal(err)
	}
}

func TestAPeerRenamesTheSession(t *testing.T) {
	a, host := attached(t)
	if receipt, _ := call(t, a, "session.name", map[string]string{"name": "  Pairing race  "}); receipt.Status != "succeeded" {
		t.Fatal(receipt)
	}
	if name := host.Session().Manager().GetSessionName(); name == nil || *name != "Pairing race" {
		t.Fatalf("name = %v", name)
	}
	if _, code := call(t, a, "session.name", map[string]string{"name": "   "}); code != "invalid_params" {
		t.Fatal("blank name accepted:", code)
	}
}

// A follower sends during a turn as a follow-up; one that leaves as the turn ends, naming the
// execution that just finished, starts the next turn instead of failing stale.
func TestAFollowUpSentAsItsTurnEndsStartsTheNext(t *testing.T) {
	a, host := attached(t, faux.AssistantMessage("first"), faux.AssistantMessage("second"))
	if receipt, _ := call(t, a, "prompt", map[string]string{"text": "one"}); receipt.Status != "succeeded" {
		t.Fatal(receipt)
	}
	if receipt, _ := call(t, a, "follow_up", map[string]string{"text": "two", "execution_id": protocol.NewID()}); receipt.Status != "succeeded" {
		t.Fatal(receipt)
	}
	if messages, _ := json.Marshal(host.Session().State().Messages); !strings.Contains(string(messages), `"two"`) || !strings.Contains(string(messages), `"second"`) {
		t.Fatalf("messages = %s", messages)
	}
}

// A follower attaching during a turn (another Orb opening the conversation) finds it running and
// queues into it; once the turn settles, the conversation is idle with the message answered.
func TestAFollowerAttachingDuringATurnJoinsIt(t *testing.T) {
	ctx := t.Context()
	manager, _ := session.InMemory(t.TempDir())
	started, release := make(chan struct{}), make(chan struct{})
	provider := faux.New(faux.Options{})
	provider.SetResponses([]faux.ResponseStep{faux.Factory(func(context.Context, ai.Context, *ai.StreamOptions, faux.State, *ai.Model) (*ai.AssistantMessage, error) {
		close(started)
		<-release
		return faux.AssistantMessage("first"), nil
	}), faux.AssistantMessage("joined")})
	host, err := runtime.NewAgentSessionRuntime(ctx, runtime.AgentSessionOptions{CWD: t.TempDir(), AgentDir: t.TempDir(), SessionManager: manager, Model: provider.GetModel(), StreamFn: provider.StreamSimple})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { host.Dispose(context.Background()) })
	go func() { _ = host.Session().Prompt(ctx, "one") }()
	<-started
	a, err := Attach(ctx, host, Options{InstanceID: protocol.NewID(), Store: &document.Memory{}, Authorize: func(mitosis.Request) bool { return true }})
	if err != nil {
		t.Fatal("attaching during a turn:", err)
	}
	t.Cleanup(func() { _ = a.Close() })
	_ = a.SetGeneration("1")
	execution := a.control.Target().ExecutionID
	if execution == "" {
		t.Fatal("the running turn is not one a follower can join")
	}
	r := request(a, "follow_up", map[string]string{"text": "two", "execution_id": execution})
	if _, err := a.Invoke(ctx, "call", mitosis.JSON(r)); err != nil {
		t.Fatal(err)
	}
	if receipt := settle(t, a, r); receipt.Status != "succeeded" {
		t.Fatal(receipt)
	}
	close(release)
	for deadline := time.Now().Add(5 * time.Second); !host.Session().IsIdle() || a.control.Target().ExecutionID != ""; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the turn never settled for its follower")
		}
	}
	if messages, _ := json.Marshal(host.Session().State().Messages); !strings.Contains(string(messages), `"joined"`) {
		t.Fatalf("messages = %s", messages)
	}
}

// A follower long-polls: the call waits while nothing happens, and answers at once when the
// conversation changes, with the stream's events and the instance's new pulse.
func TestAFollowerWaitsForTheConversationToChange(t *testing.T) {
	a, host := attached(t)
	raw, _ := a.observe("", "", "", 0)
	var first struct {
		Cursor string `json:"cursor"`
	}
	_ = json.Unmarshal(raw, &first)
	start, _ := a.replay(first.Cursor, protocol.MaxPage)
	go func() {
		time.Sleep(300 * time.Millisecond)
		_ = host.Session().SetSessionName("renamed")
	}()
	began := time.Now()
	raw, err := a.Invoke(t.Context(), "events.subscribe", mitosis.JSON(map[string]any{"principal": peer, "params": map[string]any{"instance_id": a.options.InstanceID, "cursor": first.Cursor, "wait": true, "state": start.State}}))
	var got page
	if err != nil || json.Unmarshal(raw, &got) != nil {
		t.Fatal(err)
	}
	if waited := time.Since(began); waited < 200*time.Millisecond || waited > 5*time.Second {
		t.Fatalf("answered after %v", waited)
	}
	// The session stores the name before it says so: the event comes in this page or the next.
	if len(got.Events) == 0 {
		raw, _ = a.await(t.Context(), got.Cursor, got.State, protocol.MaxPage)
		var next page
		_ = json.Unmarshal(raw, &next)
		got.Events = next.Events
	}
	if got.State == start.State || len(got.Events) != 1 || !strings.Contains(string(got.Events[0].Data), `"session_info_changed"`) {
		t.Fatalf("after a rename: %+v", got)
	}
}

// A new plan-limit reading moves the pulse: a waiting follower answers, and describes it.
func TestAFollowerSeesANewUsageReading(t *testing.T) {
	var reading atomic.Pointer[usage.Snapshot]
	a, _ := attachedWith(t, Options{Usage: func(*runtime.AgentSession) *usage.Snapshot { return reading.Load() }})
	raw, _ := a.observe("", "", "", 0)
	var first struct {
		Cursor string `json:"cursor"`
	}
	_ = json.Unmarshal(raw, &first)
	start, _ := a.replay(first.Cursor, protocol.MaxPage)
	go func() {
		time.Sleep(300 * time.Millisecond)
		reading.Store(&usage.Snapshot{Windows: []usage.Window{{Name: "5h", Remaining: 62}}, CheckedAt: time.Now()})
	}()
	raw, err := a.Invoke(t.Context(), "events.subscribe", mitosis.JSON(map[string]any{"principal": peer, "params": map[string]any{"instance_id": a.options.InstanceID, "cursor": first.Cursor, "wait": true, "state": start.State}}))
	var got page
	if err != nil || json.Unmarshal(raw, &got) != nil || got.State == start.State {
		t.Fatalf("follower kept waiting: %s %v", raw, err)
	}
	var d Descriptor
	if json.Unmarshal(a.inspect(""), &d) != nil || d.Usage == nil || d.Usage.Windows[0].Remaining != 62 {
		t.Fatalf("descriptor = %+v", d)
	}
}

// An image travels by reference: the snapshot names it, and a follower fetches it at the size it
// shows, fitted by the Orb, so neither the stream nor any frame carries the original.
func TestAFollowerFetchesAnImageAtTheSizeItShows(t *testing.T) {
	a, host := attached(t, faux.AssistantMessage("a gradient"))
	var original bytes.Buffer
	_ = png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 800, 400)))
	data := base64.StdEncoding.EncodeToString(original.Bytes())
	if err := host.Session().Prompt(t.Context(), "look", &ai.ImageContent{Data: data, MimeType: "image/png"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := a.observe("", "", "", 0)
	ref := regexp.MustCompile(`"ref":"([\w-]+)"`).FindSubmatch(raw)
	if ref == nil || bytes.Contains(raw, []byte(data)) {
		t.Fatalf("snapshot = %s", raw)
	}
	out, err := a.Invoke(t.Context(), "call", mitosis.JSON(request(a, "image", map[string]any{"ref": string(ref[1]), "size": 200})))
	var got struct {
		Data string `json:"data"`
	}
	if err != nil || json.Unmarshal(out, &got) != nil {
		t.Fatal(out, err)
	}
	decoded, _ := base64.StdEncoding.DecodeString(got.Data)
	if config, _, err := image.DecodeConfig(bytes.NewReader(decoded)); err != nil || config.Width != 200 || config.Height != 100 {
		t.Fatalf("fitted = %+v %v", config, err)
	}
	if _, code := call(t, a, "image", map[string]any{"ref": "gone", "size": 200}); code != "not_found" {
		t.Fatal("unknown image:", code)
	}
}

// A conversation larger than the window, with one output far larger than a page, still opens at
// its end: the oldest messages fall out of the window and the giant one keeps the ends of its text.
func TestAFollowerOpensAConversationLargerThanTheWindow(t *testing.T) {
	a, _ := attached(t)
	a.mu.Lock()
	for i := range 50 {
		role, text := "user", strings.Repeat("x", 200<<10)
		if i == 49 {
			role, text = "toolResult", strings.Repeat("y", 3<<20)
		}
		b, _ := json.Marshal(map[string]any{"role": role, "content": []map[string]string{{"type": "text", "text": text}}})
		a.appendMessage(a.swapImages(b))
	}
	a.mu.Unlock()
	var pages []json.RawMessage
	id, offset, from := "", "", -1
	for range 10 {
		raw, err := a.observe("", id, offset, 5)
		var got struct {
			ID       string            `json:"snapshot_id"`
			Messages []json.RawMessage `json:"messages"`
			From     int               `json:"from"`
			Offset   string            `json:"offset"`
		}
		if err != nil || json.Unmarshal(raw, &got) != nil || len(got.Messages) == 0 {
			t.Fatalf("page after %d: %v", len(pages), err)
		}
		if from < 0 {
			from = got.From
		}
		pages, id, offset = append(pages, got.Messages...), got.ID, got.Offset
		if offset == "" {
			break
		}
	}
	if last := pages[len(pages)-1]; from != 45 || len(pages) != 5 || len(last) > 16<<10 || !bytes.Contains(last, []byte("y\\n…\\ny")) {
		t.Fatalf("from %d, %d messages, last %d bytes", from, len(pages), len(last))
	}
	// Paging back from the start reaches where the window begins, past the messages it let go.
	raw, _ := a.observe("", "", "0", 0)
	var start struct {
		From int `json:"from"`
	}
	if json.Unmarshal(raw, &start) != nil || start.From == 0 || start.From >= 45 {
		t.Fatalf("window starts at %d", start.From)
	}
}

// A describe that sends the catalog digest it holds gets the descriptor without models and commands.
func TestRoutingDoesNotInspectTheTranscript(t *testing.T) {
	a, host := attached(t)
	if _, err := host.Session().Manager().AppendMessage(json.RawMessage(`{"role":"user","content":"hello"}`)); err != nil {
		t.Fatal(err)
	}
	var full, route map[string]json.RawMessage
	if json.Unmarshal(a.inspect(""), &full) != nil || json.Unmarshal(a.inspect(mitosis.RoutingCatalog), &route) != nil {
		t.Fatal("bad descriptor")
	}
	if !bytes.Equal(full["target"], route["target"]) || !bytes.Equal(full["cwd"], route["cwd"]) || len(full["entry_ids"]) == 0 || len(route) != 2 {
		t.Fatalf("unexpected routing descriptor: %s", mitosis.JSON(route))
	}
}

func TestADescribeLeavesOutTheCatalogItHolds(t *testing.T) {
	a, _ := attached(t)
	var full, brief map[string]json.RawMessage
	_ = json.Unmarshal(a.inspect(""), &full)
	var catalog string
	_ = json.Unmarshal(full["catalog"], &catalog)
	_ = json.Unmarshal(a.inspect(catalog), &brief)
	if catalog == "" || full["commands"] == nil || brief["models"] != nil || brief["commands"] != nil || string(brief["catalog"]) != string(full["catalog"]) {
		t.Fatalf("full %d bytes, brief %v", len(a.inspect("")), brief)
	}
}

// A follower that polls after a streamed turn receives the finished message, not every update
// it replaced, and no update repeats its message; the stream carried the message streaming in
// every updateEvery, not at each of its ~750 deltas.
func TestAFollowerGetsTheLatestOfWhatStreamed(t *testing.T) {
	a, host := attachedWith(t, Options{}, faux.AssistantMessage(strings.Repeat("streamed words ", 200)))
	raw, _ := a.observe("", "", "", 0)
	var first struct {
		Cursor string `json:"cursor"`
	}
	_ = json.Unmarshal(raw, &first)
	if err := host.Session().Prompt(t.Context(), "talk"); err != nil {
		t.Fatal(err)
	}
	all, _ := a.stream.Replay(first.Cursor)
	got, err := a.replay(first.Cursor, protocol.MaxPage)
	if err != nil {
		t.Fatal(err)
	}
	updates := 0
	for _, e := range all {
		if bytes.Contains(e.Data, []byte(`"message_update"`)) {
			updates++
			if bytes.Contains(e.Data, []byte("assistantMessageEvent")) {
				t.Fatal("an update repeats its message")
			}
		}
	}
	for _, e := range got.Events {
		if bytes.Contains(e.Data, []byte(`"message_update"`)) {
			t.Fatalf("sent a replaced update (%d of %d events)", len(got.Events), len(all))
		}
	}
	if updates < 1 || updates > 20 || !bytes.Contains(got.Events[len(got.Events)-1].Data, []byte("agent_end")) {
		t.Fatalf("%d updates streamed, page ends %s", updates, got.Events[len(got.Events)-1].Data)
	}
}

// A controller compacts and runs a shell command as RPC's compact and bash would; the command
// and its output join the conversation, and the descriptor offers both with the instance's
// commands, reasoning and usage.
func TestAControllerRunsAShellCommandInTheConversation(t *testing.T) {
	a, host := attached(t)
	var d Descriptor
	if json.Unmarshal(a.inspect(""), &d) != nil || !d.Waits || d.Stats == nil || d.Thinking == "" || !strings.Contains(strings.Join(d.Methods, " "), "session.compact shell") {
		t.Fatalf("descriptor = %+v", d)
	}
	if goruntime.GOOS == "js" || goruntime.GOOS == "wasip1" {
		t.Skip("no processes to run a shell in")
	}
	if receipt, _ := call(t, a, "shell", map[string]string{"command": "echo from-the-phone"}); receipt.Status != "succeeded" || !strings.Contains(string(receipt.Result), "from-the-phone") {
		t.Fatal(receipt)
	}
	messages, _ := json.Marshal(host.Session().State().Messages)
	if !strings.Contains(string(messages), `"bashExecution"`) {
		t.Fatalf("messages = %s", messages)
	}
	if _, code := call(t, a, "shell", map[string]string{"command": " "}); code != "invalid_params" {
		t.Fatal("blank command accepted:", code)
	}
}

// A follower on a phone opens a long conversation at its end: the snapshot starts at the last
// tail messages and says where, so it can keep that window on a reload and page back from it.
func TestAFollowerOpensALongConversationAtItsEnd(t *testing.T) {
	a, host := attached(t)
	var messages engine.AgentMessages
	for i := range 10 {
		messages = append(messages, &ai.UserMessage{Content: ai.NewUserText(fmt.Sprint("message ", i)), Timestamp: int64(i + 1)})
	}
	host.Session().Agent().SetMessages(messages)
	read := func(offset string, tail int) (got struct {
		Messages []json.RawMessage `json:"messages"`
		From     int               `json:"from"`
	}) {
		raw, err := a.observe("", "", offset, tail)
		if err != nil || json.Unmarshal(raw, &got) != nil {
			t.Fatal(err)
		}
		return got
	}
	if end := read("", 3); end.From != 7 || len(end.Messages) != 3 || !strings.Contains(string(end.Messages[0]), "message 7") {
		t.Fatalf("tail: from %d, %d messages", end.From, len(end.Messages))
	}
	if again := read("7", 0); again.From != 7 || len(again.Messages) != 3 {
		t.Fatalf("same window: from %d, %d messages", again.From, len(again.Messages))
	}
	if all := read("", 0); all.From != 0 || len(all.Messages) != 10 {
		t.Fatalf("whole: from %d, %d messages", all.From, len(all.Messages))
	}
}

func TestResizedImageCacheAndDeduplication(t *testing.T) {
	a, host := attached(t, faux.AssistantMessage("cached"))
	var original bytes.Buffer
	_ = png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 400, 200)))
	data := base64.StdEncoding.EncodeToString(original.Bytes())
	if err := host.Session().Prompt(t.Context(), "look", &ai.ImageContent{Data: data, MimeType: "image/png"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := a.observe("", "", "", 0)
	ref := regexp.MustCompile(`"ref":"([\w-]+)"`).FindSubmatch(raw)
	if ref == nil {
		t.Fatalf("no ref in snapshot: %s", raw)
	}
	args := mitosis.JSON(map[string]any{"ref": string(ref[1]), "size": 200})

	// Concurrent requests for the same (ref, size) deduplicate via in-flight map and populate cache.
	const workers = 6
	results := make([]json.RawMessage, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := range workers {
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = a.image(args)
		}(i)
	}
	wg.Wait()
	for i := range workers {
		if errs[i] != nil {
			t.Fatalf("worker %d: %v", i, errs[i])
		}
		if !bytes.Equal(results[i], results[0]) {
			t.Fatalf("worker %d mismatch", i)
		}
	}

	// Verify cache entry exists and subsequent call hits cache even if source picture is removed.
	key := string(ref[1]) + ":200"
	a.mu.Lock()
	_, cached := a.resizedCache[key]
	delete(a.pictures, string(ref[1]))
	a.mu.Unlock()
	if !cached {
		t.Fatalf("expected cache entry for %s", key)
	}
	hit, err := a.image(args)
	if err != nil || !bytes.Equal(hit, results[0]) {
		t.Fatalf("cache hit failed: %v", err)
	}

	// Close clears the cache.
	_ = a.Close()
	a.mu.Lock()
	cacheLen := len(a.resizedCache)
	cacheBytes := a.resizedBytes
	a.mu.Unlock()
	if cacheLen != 0 || cacheBytes != 0 {
		t.Fatalf("Close did not clear cache: len=%d bytes=%d", cacheLen, cacheBytes)
	}
}

func TestSessionEditAndBranchRotation(t *testing.T) {
	a, host := attached(t,
		faux.AssistantMessage("reply-1"),
		faux.AssistantMessage("reply-2a"),
		faux.AssistantMessage("reply-2b"),
		faux.AssistantMessage("reply-root-2"),
	)
	callAndSettle := func(method string, args any) {
		t.Helper()
		r := request(a, method, args)
		if _, err := a.call(t.Context(), r); err != nil {
			t.Fatalf("%s call: %v", method, err)
		}
		receipt := settle(t, a, r)
		if receipt.Status != "succeeded" {
			t.Fatalf("%s failed: status=%s error=%s detail=%s", method, receipt.Status, receipt.Error, receipt.Result)
		}
	}
	inspectDesc := func() Descriptor {
		t.Helper()
		var d Descriptor
		if err := json.Unmarshal(a.inspect(""), &d); err != nil {
			t.Fatal(err)
		}
		return d
	}

	// Turn 1 and Turn 2a.
	callAndSettle("prompt", map[string]any{"text": "hello-1"})
	callAndSettle("prompt", map[string]any{"text": "hello-2a"})

	d := inspectDesc()
	if len(d.EntryIDs) != 2 {
		t.Fatalf("expected 2 user entry IDs, got %v", d.EntryIDs)
	}
	u1, u2a := d.EntryIDs[0], d.EntryIDs[1]
	if len(d.Branches) != 0 {
		t.Fatalf("expected no branches before edit, got %v", d.Branches)
	}

	// Edit Turn 2a -> creates sibling Turn 2b while preserving Turn 2a.
	callAndSettle("session.edit", map[string]any{"entry_id": u2a, "text": "hello-2b"})
	d = inspectDesc()
	if len(d.EntryIDs) != 2 || d.EntryIDs[0] != u1 {
		t.Fatalf("unexpected entry IDs after edit: %v", d.EntryIDs)
	}
	u2b := d.EntryIDs[1]
	if u2b == u2a {
		t.Fatalf("expected new entry ID for edited message")
	}
	bi, ok := d.Branches[u2b]
	if !ok || bi.Index != 2 || len(bi.Siblings) != 2 || bi.Siblings[0] != u2a || bi.Siblings[1] != u2b {
		t.Fatalf("unexpected branch info after edit: %+v", d.Branches)
	}

	// Rotate back to branch 1 (u2a): restores full continuation including reply-2a.
	callAndSettle("session.branch", map[string]any{"entry_id": u2a})
	d = inspectDesc()
	if len(d.EntryIDs) != 2 || d.EntryIDs[1] != u2a {
		t.Fatalf("expected branch 1 active, got %v", d.EntryIDs)
	}
	if bi := d.Branches[u2a]; bi.Index != 1 || len(bi.Siblings) != 2 {
		t.Fatalf("unexpected branch info on branch 1: %+v", bi)
	}
	msgs := host.Session().Agent().State().Messages
	rawMsgs, _ := json.Marshal(msgs)
	if !strings.Contains(string(rawMsgs), "reply-2a") || strings.Contains(string(rawMsgs), "reply-2b") {
		t.Fatalf("branch 1 did not restore full continuation: %s", rawMsgs)
	}

	// Edit the very first (root) user message u1 -> creates a second root branch cleanly.
	callAndSettle("session.edit", map[string]any{"entry_id": u1, "text": "hello-root-2"})
	d = inspectDesc()
	if len(d.EntryIDs) != 1 || d.EntryIDs[0] == u1 {
		t.Fatalf("expected single new root user entry, got %v", d.EntryIDs)
	}
	u1b := d.EntryIDs[0]
	if bi := d.Branches[u1b]; bi.Index != 2 || len(bi.Siblings) != 2 || bi.Siblings[0] != u1 || bi.Siblings[1] != u1b {
		t.Fatalf("unexpected root branch info: %+v", d.Branches)
	}
	msgs = host.Session().Agent().State().Messages
	rawMsgs, _ = json.Marshal(msgs)
	if !strings.Contains(string(rawMsgs), "reply-root-2") || strings.Contains(string(rawMsgs), "reply-1") {
		t.Fatalf("root edit did not start clean root branch: %s", rawMsgs)
	}
}

// What compactions left out is still served, a page at a time from its end, as it was said; the
// messages the conversation goes on with stay in its snapshot alone.
func TestAFollowerReadsBeforeACompaction(t *testing.T) {
	a, host := attached(t)
	b, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	enrolled, token, err := b.Enroll("test")
	if err != nil {
		t.Fatal(err)
	}
	a.options.InstanceID = enrolled.ID
	generation, err := b.Attach(enrolled.ID, token, protocol.NewID(), mitosis.NewLocal(a.Invoke))
	if err != nil {
		t.Fatal(err)
	}
	if err = a.SetGeneration(generation); err != nil {
		t.Fatal(err)
	}
	m := host.Session().Manager()
	say := func(text string) string {
		id, err := m.AppendMessage(&ai.UserMessage{Content: ai.NewUserText(text), Timestamp: 1})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	compact := func(kept string) {
		if _, err := m.AppendCompaction("sum", kept, 1000); err != nil {
			t.Fatal(err)
		}
		host.Session().RefreshContext()
		a.bind(host.Session())
	}
	say("one")
	kept := say("two")
	compact(kept)
	say("three")
	last := say("four")
	compact(last)
	read := func(params map[string]any) (got struct {
		Messages []json.RawMessage `json:"messages"`
		From     int               `json:"from"`
		Past     int               `json:"past"`
	}, all string) {
		params["session_id"] = m.GetSessionID()
		raw, err := b.Handle(t.Context(), b.PeerID(), "events.subscribe", mitosis.JSON(params))
		if err != nil || json.Unmarshal(raw, &got) != nil {
			t.Fatalf("%v %s", err, raw)
		}
		for _, raw := range got.Messages {
			for _, word := range []string{"compactionSummary", "one", "two", "three", "four"} {
				if strings.Contains(string(raw), word) {
					all += word + " "
				}
			}
		}
		return got, all
	}
	if now, all := read(map[string]any{}); all != "compactionSummary four " || now.Past != 4 {
		t.Fatalf("snapshot: %q, %d before it", all, now.Past)
	}
	if page, all := read(map[string]any{"past": 4}); all != "one two compactionSummary three " || page.From != 0 {
		t.Fatalf("before it: %q from %d", all, page.From)
	}
	if page, all := read(map[string]any{"past": 2}); all != "one two " || page.From != 0 {
		t.Fatalf("the first ones: %q from %d", all, page.From)
	}
}

func TestPersistentVirtualReasoningLevelInMitosis(t *testing.T) {
	ctx := t.Context()
	cwd := t.TempDir()
	manager, _ := session.InMemory(cwd)
	thinkName := "Think Model"
	provider := faux.New(faux.Options{
		Models: []faux.ModelDefinition{{ID: "think-model", Name: &thinkName, Reasoning: true}},
	})
	agentDir := t.TempDir()
	model := provider.GetModel()
	registry, err := config.NewModelRegistry(agentDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterProviderConfig(string(model.Provider), extensions.ProviderConfig{
		APIKey:  "test-key",
		BaseURL: "https://faux.invalid/v1",
		API:     model.API,
		Models: []extensions.ProviderModelConfig{{
			ID:        model.ID,
			Name:      model.Name,
			Reasoning: true,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry(cwd)
	if err := reg.Register("builtin:persistent", persistent.Extension(provider.StreamSimple, nil)); err != nil {
		t.Fatal(err)
	}
	host, err := runtime.NewAgentSessionRuntime(ctx, runtime.AgentSessionOptions{
		CWD:               cwd,
		AgentDir:          agentDir,
		SessionManager:    manager,
		ModelRegistry:     registry,
		Model:             model,
		StreamFn:          provider.StreamSimple,
		ExtensionRegistry: reg,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { host.Dispose(context.Background()) })
	a, err := Attach(ctx, host, Options{
		InstanceID: protocol.NewID(),
		Store:      &document.Memory{},
		Authorize:  func(mitosis.Request) bool { return true },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	if err := a.SetGeneration("1"); err != nil {
		t.Fatal(err)
	}

	inspect := func() Descriptor {
		var d Descriptor
		if err := json.Unmarshal(a.inspect(""), &d); err != nil {
			t.Fatal(err)
		}
		return d
	}

	d := inspect()
	if len(d.Models) == 0 || !slices.Contains(d.Models[0].Thinking, persistent.LevelName) {
		t.Fatalf("expected persistent in model thinking levels, got %+v", d.Models)
	}
	receipt, code := call(t, a, "session.model", map[string]any{
		"provider": string(model.Provider),
		"model":    model.ID,
		"thinking": persistent.LevelName,
	})
	if code != "" || receipt.Status != "succeeded" {
		t.Fatalf("session.model persistent failed: code=%q receipt=%+v", code, receipt)
	}

	d = inspect()
	if d.Thinking != persistent.LevelName {
		t.Fatalf("descriptor thinking = %q, want %q", d.Thinking, persistent.LevelName)
	}
	// Verify pi-compat kernel thinking level is a real valid level, never "persistent".
	realLevel := host.Session().Agent().StateWithoutMessages().ThinkingLevel
	if string(realLevel) == persistent.LevelName || !slices.Contains(ai.SupportedThinkingLevels(model), realLevel) {
		t.Fatalf("real underlying thinking level = %q, want valid pi level", realLevel)
	}

	// Switching back to a standard level disarms persistent mode cleanly.
	receipt, code = call(t, a, "session.model", map[string]any{
		"provider": string(model.Provider),
		"model":    model.ID,
		"thinking": "low",
	})
	if code != "" || receipt.Status != "succeeded" {
		t.Fatalf("session.model low failed: code=%q receipt=%+v", code, receipt)
	}
	d = inspect()
	if d.Thinking != "low" {
		t.Fatalf("descriptor thinking after switch = %q, want low", d.Thinking)
	}
	if persistent.IsSelected(host.Session().Manager()) {
		t.Fatal("expected persistent mode to be disarmed after switching back to low")
	}
}
