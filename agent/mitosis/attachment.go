// Package mitosis adapts an existing Orb runtime to Mitosis without owning its lifetime.
package mitosis

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/jpeg"
	"image/png"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	runtime "github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/agent/tools"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/internal/jsonwire"
	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/mitosis/protocol"
	"github.com/OrdalieTech/orb/plugins/persistent"
	"github.com/OrdalieTech/orb/plugins/usage"
)

// Host is the local non-owning attachment boundary shared by the SDK runtime
// and Orb's existing interactive host. It intentionally has no Dispose method.
type Host interface {
	Session() *runtime.AgentSession
	EnableControl() (*runtime.SessionControl, error)
	ObserveSessions(func(*runtime.AgentSession)) func()
	NewSession(context.Context, *extensions.NewSessionOptions) (extensions.SessionReplacementResult, error)
	SwitchSession(context.Context, string, *runtime.AgentSessionRuntimeSwitchOptions) (extensions.SessionReplacementResult, error)
	Fork(context.Context, string, *extensions.ForkOptions) (runtime.AgentSessionRuntimeForkResult, error)
}

type Options struct {
	Status func(*runtime.AgentSession) string
	// Usage is the plan limits of the session's provider account; nil when it reports none. A new
	// reading moves the pulse, so followers describe again. It is called often and must not block.
	Usage func(*runtime.AgentSession) *usage.Snapshot
	// Complete is what `@query` completes to in a message, as the TUI offers it.
	Complete    func(context.Context, *runtime.AgentSession, string) []Completion
	InstanceID  string
	Store       document.Document
	Authorize   func(mitosis.Request) bool
	LedgerQuota int
}

// updateEvery spaces the updates of the message streaming in that the stream carries.
const updateEvery = 50 * time.Millisecond

type frozen struct {
	complete bool // retain the last page for retries, but never block another reader on it
	first    int  // the index in the conversation of messages[0]
	messages []json.RawMessage
	partial  json.RawMessage
	cursor   string
	expires  time.Time
}
type Attachment struct {
	mu                       sync.Mutex
	host                     Host
	control                  *runtime.SessionControl
	options                  Options
	lifetime                 context.Context
	ledger                   *mitosis.Ledger
	generation               string
	closed                   bool
	closedCh                 chan struct{}
	inflight                 chan struct{}
	stopSessions, stopEvents func()
	stream                   *mitosis.Stream
	partial                  json.RawMessage
	updated                  time.Time // when the stream last carried the message streaming in
	messages                 []json.RawMessage
	messageBytes             int
	dropped                  int // the oldest messages the window let go
	exhausted                bool
	snapshots                map[string]frozen
	pictures                 map[string]picture // images the stream carried, by reference (see swapImages)
	pictureOrder             []string
	pictureBytes             int
	resizedCache             map[string]json.RawMessage
	resizedOrder             []string
	resizedBytes             int
	resizedFlights           map[string]*imageFlight
}

const (
	maxResizedImageCacheBytes   = 16 << 20
	maxResizedImageCacheEntries = 64
)

type imageFlight struct {
	done chan struct{}
	res  json.RawMessage
	err  error
}

type picture struct{ data, mime string }

func Attach(lifetime context.Context, host Host, options Options) (*Attachment, error) {
	if lifetime == nil || host == nil || !protocol.ValidID(options.InstanceID) || options.Authorize == nil {
		return nil, errors.New("attachment requires explicit runtime, lifetime, identity, storage, and authorization")
	}
	if options.LedgerQuota == 0 {
		options.LedgerQuota = protocol.MaxFrame
	}
	ledger, err := mitosis.OpenLedger(options.Store, options.LedgerQuota)
	if err != nil {
		return nil, err
	}
	control, err := host.EnableControl()
	if err != nil {
		return nil, err
	}
	a := &Attachment{host: host, control: control, options: options, lifetime: lifetime, ledger: ledger, closedCh: make(chan struct{}), inflight: make(chan struct{}, 64), snapshots: map[string]frozen{}, pictures: map[string]picture{}, resizedCache: map[string]json.RawMessage{}, resizedFlights: map[string]*imageFlight{}}
	a.stopSessions = host.ObserveSessions(a.bind)
	return a, nil
}
func (a *Attachment) bind(s *runtime.AgentSession) {
	a.mu.Lock()
	stop := a.stopEvents
	a.stopEvents = nil
	closed := a.closed
	a.mu.Unlock()
	if stop != nil {
		stop()
	}
	if closed {
		return
	}
	stopState := s.ObserveState(func(state engine.AgentState) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.stream = mitosis.NewStream(2048, 4<<20)
		a.messages = nil
		a.messageBytes = 0
		a.dropped = 0
		a.exhausted = false
		a.snapshots = map[string]frozen{}
		a.partial = nil
		if state.StreamingMessage != nil {
			a.partial, _ = jsonwire.Marshal(state.StreamingMessage)
			a.partial = a.swapImages(a.partial)
		}
		for _, m := range state.Messages {
			if engine.MessageRole(m) == "system" {
				continue
			}
			b, err := jsonwire.Marshal(m)
			if err != nil {
				a.exhausted = true
				continue
			}
			a.appendMessage(a.swapImages(b))
		}
	}, func(event engine.AgentEvent) {
		// An update repeats the whole message in its assistantMessageEvent; followers read the message.
		// Marshalled at every delta, a long reply would cost its length squared, here and on the
		// wire, so one goes out at most every updateEvery: the next delta, or the message's end,
		// brings what came between.
		// TurnEnd repeats messages and tool results already carried by message_end/tool_execution_end,
		// AgentEnd repeats the whole turn's messages, and system prompts are internal to the model.
		var b []byte
		var err error
		switch e := event.(type) {
		case engine.TurnEndEvent:
			return
		case engine.AgentEndEvent:
			b = []byte(`{"type":"agent_end"}`)
		case engine.MessageStartEvent:
			if engine.MessageRole(e.Message) == "system" {
				return
			}
			b, err = engine.MarshalAgentEvent(event)
		case engine.MessageEndEvent:
			if engine.MessageRole(e.Message) == "system" {
				return
			}
			b, err = engine.MarshalAgentEvent(event)
		case engine.MessageUpdateEvent:
			if engine.MessageRole(e.Message) == "system" {
				return
			}
			a.mu.Lock()
			soon := time.Since(a.updated) < updateEvery
			if !soon {
				a.updated = time.Now()
			}
			a.mu.Unlock()
			if soon {
				return
			}
			b, err = ai.Marshal(e.Message)
		default:
			b, err = engine.MarshalAgentEvent(event)
		}
		if err != nil {
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.closed {
			return
		}
		b = a.swapImages(b)
		switch event.(type) {
		case engine.MessageUpdateEvent:
			a.partial = b
			b = append(append([]byte(`{"type":"message_update","message":`), b...), '}')
		case engine.MessageStartEvent, engine.MessageEndEvent:
			var fields struct {
				Message json.RawMessage `json:"message"`
			}
			if err := json.Unmarshal(b, &fields); err != nil {
				return
			}
			if _, end := event.(engine.MessageEndEvent); end {
				a.partial = nil
				a.appendMessage(fields.Message)
			} else {
				a.partial = fields.Message
			}
		case engine.AgentEndEvent:
			a.partial = nil
		}
		if len(a.partial) > protocol.MaxFrame/4 {
			a.partial = nil
		}
		a.stream.Publish(b)
	})
	// Session events a follower draws (compaction, retries, a new name) ride the same stream;
	// the rest repeat engine events or change nothing on screen.
	stopSession := s.Subscribe(func(event any) {
		switch event.(type) {
		case runtime.CompactionStartEvent, runtime.CompactionEndEvent, runtime.AutoRetryStartEvent, runtime.AutoRetryEndEvent, runtime.SessionInfoChangedEvent:
		default:
			return
		}
		if b, err := runtime.MarshalSessionEvent(event); err == nil {
			a.mu.Lock()
			if !a.closed && a.stream != nil {
				a.stream.Publish(b)
			}
			a.mu.Unlock()
		}
	})
	stop = func() { stopState(); stopSession() }
	a.mu.Lock()
	closed = a.closed
	if !closed {
		a.stopEvents = stop
	}
	a.mu.Unlock()
	if closed {
		stop()
	}
}

// appendMessage keeps the conversation's newest messages within 8 MiB: a long one still opens at
// its end, and pages back only as far as the window reaches.
func (a *Attachment) appendMessage(b []byte) {
	a.messageBytes += len(b)
	a.messages = append(a.messages, append(json.RawMessage(nil), b...))
	for (a.messageBytes > 8<<20 || len(a.messages) > 16384) && len(a.messages) > 1 {
		a.messageBytes -= len(a.messages[0])
		a.messages = a.messages[1:]
		a.dropped++
	}
}

// swapImages shapes what the stream and snapshots carry: each image becomes a reference a client
// fetches at the size it shows (the image call), and long tool output keeps its ends, so neither
// grows with what a follower never shows. The last 32 MiB of images are kept; a.mu is held.
func (a *Attachment) swapImages(b []byte) []byte {
	large := len(b) > protocol.MaxFrame/4
	if len(b) <= 8<<10 && !bytes.Contains(b, []byte(`"type":"image"`)) {
		return b
	}
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.UseNumber()
	var v any
	if decoder.Decode(&v) != nil {
		return b
	}
	var tool bool // a tool's result or output, whose text is output too
	var swap func(any)
	swap = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			// Long tool output and arguments keep their ends, what a follower shows of them; what anyone
			// said stays whole unless its message would outgrow a page.
			for key, x := range v {
				text, ok := x.(string)
				switch {
				case !ok || key == "data":
				case len(text) > 8<<10 && (tool || key != "text" && key != "thinking"):
					v[key] = text[:1<<10] + "\n…\n" + text[len(text)-7<<10:]
				case large && len(text) > 32<<10:
					v[key] = text[:16<<10] + "\n…\n" + text[len(text)-16<<10:]
				}
			}
			if data, ok := v["data"].(string); ok && v["type"] == "image" && data != "" {
				sum := sha256.Sum256([]byte(data))
				ref := base64.RawURLEncoding.EncodeToString(sum[:16])
				if _, kept := a.pictures[ref]; !kept {
					mime, _ := v["mimeType"].(string)
					a.pictures[ref], a.pictureOrder, a.pictureBytes = picture{data, mime}, append(a.pictureOrder, ref), a.pictureBytes+len(data)
					for a.pictureBytes > 32<<20 && len(a.pictureOrder) > 1 {
						a.pictureBytes -= len(a.pictures[a.pictureOrder[0]].data)
						delete(a.pictures, a.pictureOrder[0])
						a.pictureOrder = a.pictureOrder[1:]
					}
				}
				delete(v, "data")
				v["ref"] = ref
				return
			}
			for _, x := range v {
				swap(x)
			}
		case []any:
			for _, x := range v {
				swap(x)
			}
		}
	}
	top, _ := v.(map[string]any)
	message, _ := top["message"].(map[string]any)
	kind, _ := top["type"].(string)
	tool = top["role"] == "toolResult" || message["role"] == "toolResult" || strings.HasPrefix(kind, "tool_execution_")
	swap(v)
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(v) != nil {
		return b
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
}

// image is one the stream carried, fitted within size pixels and half a frame, as base64.
func (a *Attachment) image(args json.RawMessage) (json.RawMessage, error) {
	var p struct {
		Ref  string `json:"ref"`
		Size int    `json:"size"`
	}
	if err := protocol.Decode(args, &p); err != nil {
		return nil, err
	}
	size := min(max(p.Size, 64), 4096)
	key := p.Ref + ":" + strconv.Itoa(size)

	a.mu.Lock()
	if cached, ok := a.resizedCache[key]; ok {
		a.mu.Unlock()
		return cached, nil
	}
	if flight, ok := a.resizedFlights[key]; ok {
		a.mu.Unlock()
		<-flight.done
		return flight.res, flight.err
	}
	pic, ok := a.pictures[p.Ref]
	if !ok {
		a.mu.Unlock()
		return nil, mitosis.Fail("not_found")
	}
	flight := &imageFlight{done: make(chan struct{})}
	a.resizedFlights[key] = flight
	a.mu.Unlock()

	var res json.RawMessage
	var err error
	raw, decErr := base64.StdEncoding.DecodeString(pic.data)
	if decErr != nil {
		err = mitosis.Fail("not_found")
	} else {
		fitted := tools.ResizeImage(raw, pic.mime, &tools.ImageResizeOptions{MaxWidth: size, MaxHeight: size, MaxBytes: protocol.MaxFrame / 2})
		if fitted == nil {
			err = mitosis.Fail("unavailable")
		} else {
			data, mime := compactThumbnailJPEG(fitted.Data, fitted.MimeType, size)
			res = mitosis.JSON(map[string]string{"data": data, "mime_type": mime})
		}
	}

	a.mu.Lock()
	delete(a.resizedFlights, key)
	if err == nil && !a.closed {
		if _, exists := a.resizedCache[key]; !exists {
			a.resizedCache[key] = res
			a.resizedOrder = append(a.resizedOrder, key)
			a.resizedBytes += len(res)
			for (a.resizedBytes > maxResizedImageCacheBytes || len(a.resizedOrder) > maxResizedImageCacheEntries) && len(a.resizedOrder) > 1 {
				oldest := a.resizedOrder[0]
				a.resizedBytes -= len(a.resizedCache[oldest])
				delete(a.resizedCache, oldest)
				a.resizedOrder = a.resizedOrder[1:]
			}
		}
	}
	a.mu.Unlock()

	flight.res, flight.err = res, err
	close(flight.done)
	return res, err
}

// compactThumbnailJPEG transcodes opaque PNG thumbnails (size <= 512) or large PNGs (> 64 KiB)
// to JPEG (quality 80) when the JPEG is smaller, cutting mobile bandwidth by 65-85%.
func compactThumbnailJPEG(dataB64, mime string, size int) (string, string) {
	if mime != "image/png" {
		return dataB64, mime
	}
	pngBytes, err := base64.StdEncoding.DecodeString(dataB64)
	if err != nil {
		return dataB64, mime
	}
	if size > 512 && len(pngBytes) <= 64*1024 {
		return dataB64, mime
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return dataB64, mime
	}
	type opaquer interface{ Opaque() bool }
	if op, ok := img.(opaquer); !ok || !op.Opaque() {
		return dataB64, mime
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		return dataB64, mime
	}
	if buf.Len() >= len(pngBytes) {
		return dataB64, mime
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), "image/jpeg"
}

func (a *Attachment) SetGeneration(generation string) error {
	if _, err := protocol.Counter(generation); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.generation = generation
	return nil
}
func (a *Attachment) Close() error {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return nil
	}
	a.closed = true
	a.resizedCache = nil
	a.resizedOrder = nil
	a.resizedBytes = 0
	close(a.closedCh)
	stopSessions, stopEvents := a.stopSessions, a.stopEvents
	a.mu.Unlock()
	if stopSessions != nil {
		stopSessions()
	}
	if stopEvents != nil {
		stopEvents()
	}
	return nil
}
func (a *Attachment) Invoke(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	a.mu.Lock()
	closed := a.closed
	a.mu.Unlock()
	if closed {
		return nil, mitosis.Fail("unavailable")
	}
	if method == "call" {
		var r mitosis.Request
		if err := protocol.Decode(params, &r); err != nil {
			return nil, err
		}
		return a.call(ctx, r)
	}
	var p struct {
		Principal mitosis.Principal `json:"principal"`
		Limit     int               `json:"page_limit,omitempty"`
		Params    struct {
			InstanceID  string `json:"instance_id"`
			OperationID string `json:"operation_id,omitempty"`
			Cursor      string `json:"cursor,omitempty"`
			SnapshotID  string `json:"snapshot_id,omitempty"`
			Offset      string `json:"offset,omitempty"`
			Wait        bool   `json:"wait,omitempty"`
			State       string `json:"state,omitempty"`
			Tail        int    `json:"tail,omitempty"`
			Past        int    `json:"past,omitempty"`
			Catalog     string `json:"catalog,omitempty"`
		} `json:"params"`
	}
	if err := protocol.Decode(params, &p); err != nil {
		return nil, err
	}
	if p.Params.InstanceID != a.options.InstanceID {
		return nil, mitosis.Fail("not_found")
	}
	// A receipt is the caller's own (the ledger is keyed by principal), so reading one takes no
	// inspection: a peer that may only switch sessions still learns where its switch led.
	r := mitosis.Request{Principal: p.Principal, Call: mitosis.Call{InstanceID: p.Params.InstanceID, Method: "inspect"}}
	if method != "operations.get" && !a.options.Authorize(r) {
		return nil, mitosis.Fail("not_found")
	}
	switch method {
	case "instances.describe":
		return a.inspect(p.Params.Catalog), nil
	case "operations.get":
		receipt, err := a.ledger.Get(p.Principal, p.Params.InstanceID, p.Params.OperationID)
		return mitosis.JSON(receipt), err
	case "events.subscribe":
		if p.Params.Past > 0 {
			return a.past(p.Params.Past, positivePage(p.Limit))
		}
		if p.Params.Wait && p.Params.Cursor != "" {
			return a.await(ctx, p.Params.Cursor, p.Params.State, positivePage(p.Limit))
		}
		return a.observe(p.Params.Cursor, p.Params.SnapshotID, p.Params.Offset, p.Params.Tail, p.Limit)
	case "events.unsubscribe":
		a.mu.Lock()
		delete(a.snapshots, p.Params.SnapshotID)
		a.mu.Unlock()
		return mitosis.JSON(struct{}{}), nil
	default:
		return nil, mitosis.Fail("not_found")
	}
}

// Descriptor is what instances.describe reports about the attached runtime.
type Descriptor struct {
	Status     string                `json:"status,omitempty"`
	Model      string                `json:"model,omitempty"`
	Provider   string                `json:"provider,omitempty"` // the model's: two providers may offer one name
	Thinking   string                `json:"thinking,omitempty"`
	Stats      *runtime.SessionStats `json:"stats,omitempty"`
	Usage      *usage.Snapshot       `json:"usage,omitempty"`
	Commands   []Command             `json:"commands,omitempty"`
	Catalog    string                `json:"catalog,omitempty"` // digest of models and commands, which a describe sending it omits
	Waits      bool                  `json:"waits"`             // events.subscribe takes wait: a follower long-polls
	State      string                `json:"state,omitempty"`   // the pulse this describes, read first: a follower waits for a change since
	Models     []mitosis.Model       `json:"models,omitempty"`
	Name       string                `json:"name,omitempty"`
	CWD        string                `json:"cwd,omitempty"`
	InstanceID string                `json:"instance_id"`
	Service    string                `json:"service"`
	Generation string                `json:"registration_generation"`
	Target     runtime.ControlTarget `json:"target"`
	Methods    []string              `json:"methods"`
	Input      *runtime.InputRequest `json:"input,omitempty"`
	Slots      []extensions.Slot     `json:"slots,omitempty"`
	EntryIDs   []string              `json:"entry_ids,omitempty"`
	Branches   map[string]BranchInfo `json:"branches,omitempty"`
}

// BranchInfo describes the sibling branches at a user message entry.
type BranchInfo struct {
	Index    int      `json:"index"`
	Siblings []string `json:"siblings"`
}

// Command is a slash command the instance runs: an extension's, a prompt template or a skill.
type Command struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Completion is one `@` completion: the text that replaces the token, and how to show it.
type Completion struct {
	Text   string `json:"text"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}

// methods are the calls an instance takes, before each principal's permissions filter them.
var methods = []string{"inspect", "prompt", "steer", "follow_up", "cancel", "session.list", "session.new", "session.switch", "session.fork", "session.edit", "session.branch", "input.reply", "session.model", "session.name", "session.compact", "shell", "complete", "image"}

// inspect describes the instance. Its models and commands, most of a descriptor and rarely
// changed, are left out when [known] is their digest: a client sends the one it holds.
func (a *Attachment) inspect(known string) json.RawMessage {
	a.mu.Lock()
	generation := a.generation
	a.mu.Unlock()
	d := Descriptor{InstanceID: a.options.InstanceID, Service: protocol.Service, Generation: generation, Methods: methods, Waits: true}
	if known != mitosis.RoutingCatalog {
		d.State = a.pulse()
	}
	d.Target = a.control.Target()
	session := a.host.Session()
	if session != nil {
		d.CWD = session.Manager().GetCWD()
		if title := session.Manager().GetSessionName(); title != nil {
			d.Name = *title
		}
		d.Input = session.PendingInput()
	}
	if known == mitosis.RoutingCatalog {
		return mitosis.JSON(struct {
			Target runtime.ControlTarget `json:"target"`
			Name   string                `json:"name,omitempty"`
			CWD    string                `json:"cwd,omitempty"`
			Input  bool                  `json:"input,omitempty"`
		}{d.Target, d.Name, d.CWD, d.Input != nil})
	}
	if session != nil {
		state := session.Agent().StateWithoutMessages()
		if state.Model != nil {
			d.Model, d.Provider = state.Model.Name, string(state.Model.Provider)
		}
		d.Thinking = string(state.ThinkingLevel)
		persistentOn := hasPersistentCommand(session)
		if persistentOn && persistent.IsSelected(session.Manager()) {
			d.Thinking = persistent.LevelName
		}
		stats := session.GetSessionStats()
		d.Stats = &stats
		if a.options.Usage != nil {
			d.Usage = a.options.Usage(session)
		}
		for _, c := range session.Commands() {
			d.Commands = append(d.Commands, Command{c.Name, c.Description})
		}
		for _, model := range session.ModelChoices() {
			row := mitosis.Model{ID: model.ID, Provider: string(model.Provider), Name: model.Name, Score: model.Score, Older: model.Older}
			for _, level := range ai.SupportedThinkingLevels(&model.Model) {
				row.Thinking = append(row.Thinking, string(level))
			}
			if persistentOn && len(row.Thinking) > 0 {
				row.Thinking = append(row.Thinking, persistent.LevelName)
			}
			d.Models = append(d.Models, row)
		}
		if a.options.Status != nil {
			if d.Status = a.options.Status(session); len(d.Status) > 1024 {
				d.Status = ""
			}
		}
		d.Slots = session.Slots()
		d.EntryIDs, d.Branches = branchMetadata(session.Manager())
		sum := sha256.Sum256(mitosis.JSON([]any{d.Models, d.Commands}))
		if d.Catalog = base64.RawURLEncoding.EncodeToString(sum[:12]); d.Catalog == known {
			d.Models, d.Commands = nil, nil
		}
	}
	return mitosis.JSON(d)
}
func (a *Attachment) call(ctx context.Context, r mitosis.Request) (json.RawMessage, error) {
	if err := mitosis.ValidateCall(r.Call); err != nil {
		return nil, err
	}
	if r.Call.InstanceID != a.options.InstanceID || !a.options.Authorize(r) {
		return nil, mitosis.Fail("not_found")
	}
	if r.Call.Method == "inspect" {
		var args struct{}
		if err := protocol.Decode(r.Call.Args, &args); err != nil {
			return nil, err
		}
		return a.inspect(""), nil
	}
	if r.Call.Method == "session.list" {
		return a.list(protocol.WithPageLimit(ctx, positivePage(r.PageLimit)), r.Call.Args)
	}
	if r.Call.Method == "image" {
		return a.image(r.Call.Args)
	}
	if r.Call.Method == "complete" {
		var args struct {
			Query string `json:"query"`
		}
		if err := protocol.Decode(r.Call.Args, &args); err != nil {
			return nil, err
		}
		s := a.host.Session()
		if s == nil || a.options.Complete == nil {
			return nil, mitosis.Fail("unavailable")
		}
		return mitosis.JSON(map[string]any{"items": append([]Completion{}, a.options.Complete(ctx, s, args.Query)...)}), nil
	}
	// Retained receipts are checked before routing/session fences. Their original
	// preconditions remain part of the semantic digest across reconnects.
	if _, err := a.ledger.Get(r.Principal, r.Call.InstanceID, r.Call.OperationID); err == nil {
		receipt, _, err := a.ledger.Accept(r)
		return mitosis.JSON(receipt), err
	}
	a.mu.Lock()
	current := a.generation
	a.mu.Unlock()
	if r.Generation != current || r.Call.Expected.Generation != current {
		return nil, mitosis.Fail("stale_target")
	}
	if err := a.validateArgs(r.Call); err != nil {
		return nil, err
	}
	select {
	case a.inflight <- struct{}{}:
	default:
		return nil, mitosis.Fail("resource_exhausted")
	}
	receipt, duplicate, err := a.ledger.Accept(r)
	if err != nil || duplicate {
		<-a.inflight
		return mitosis.JSON(receipt), err
	}
	go func() { defer func() { <-a.inflight }(); a.dispatch(r) }()
	return mitosis.JSON(receipt), nil
}

type textArgs struct {
	Text        string `json:"text"`
	ExecutionID string `json:"execution_id,omitempty"`
}
type inputArgs struct {
	ExecutionID string `json:"execution_id"`
	ID          string `json:"id"`
	Value       string `json:"value"`
}

type modelArgs struct {
	Model    string                 `json:"model"`
	Provider string                 `json:"provider"`
	Thinking *ai.ModelThinkingLevel `json:"thinking,omitempty"`
}
type switchArgs struct {
	SessionID string `json:"session_id"`
}
type forkArgs struct {
	EntryID string `json:"entry_id"`
}
type editArgs struct {
	EntryID string `json:"entry_id"`
	Text    string `json:"text"`
}
type branchArgs struct {
	EntryID string `json:"entry_id"`
}
type nameArgs struct {
	Name string `json:"name"`
}
type compactArgs struct {
	Instructions string `json:"instructions,omitempty"`
}
type shellArgs struct {
	Command string `json:"command"`
}

func (a *Attachment) validateArgs(c mitosis.Call) error {
	switch c.Method {
	case "session.model":
		var p modelArgs
		if err := protocol.Decode(c.Args, &p); err != nil {
			return err
		}
		if p.Model == "" || len(p.Model) > 256 || p.Provider == "" || len(p.Provider) > 128 || p.Thinking != nil && len(*p.Thinking) > 16 {
			return mitosis.Fail("invalid_params")
		}
	case "input.reply":
		var p inputArgs
		if err := protocol.Decode(c.Args, &p); err != nil {
			return err
		}
		if !protocol.ValidID(p.ExecutionID) || !protocol.ValidID(p.ID) || len(p.Value) > 64<<10 {
			return mitosis.Fail("invalid_params")
		}
	case "prompt":
		var p struct {
			Text *string `json:"text"`
		}
		if err := protocol.Decode(c.Args, &p); err != nil {
			return err
		}
		if p.Text == nil {
			return mitosis.Fail("invalid_params")
		}
		return nil
	case "steer", "follow_up":
		var p textArgs
		if err := protocol.Decode(c.Args, &p); err != nil {
			return err
		}
		if !protocol.ValidID(p.ExecutionID) {
			return mitosis.Fail("stale_target")
		}
	case "cancel":
		var p struct {
			ExecutionID string `json:"execution_id"`
		}
		if err := protocol.Decode(c.Args, &p); err != nil {
			return err
		}
		if !protocol.ValidID(p.ExecutionID) {
			return mitosis.Fail("stale_target")
		}
	case "session.new":
		var p struct{}
		return protocol.Decode(c.Args, &p)
	case "session.switch":
		var p switchArgs
		if err := protocol.Decode(c.Args, &p); err != nil {
			return err
		}
		if p.SessionID == "" || len(p.SessionID) > 128 {
			return mitosis.Fail("invalid_params")
		}
	case "session.fork":
		var p forkArgs
		if err := protocol.Decode(c.Args, &p); err != nil {
			return err
		}
		if p.EntryID == "" || len(p.EntryID) > 128 {
			return mitosis.Fail("invalid_params")
		}
	case "session.edit":
		var p editArgs
		if err := protocol.Decode(c.Args, &p); err != nil {
			return err
		}
		if p.EntryID == "" || len(p.EntryID) > 128 {
			return mitosis.Fail("invalid_params")
		}
	case "session.branch":
		var p branchArgs
		if err := protocol.Decode(c.Args, &p); err != nil {
			return err
		}
		if p.EntryID == "" || len(p.EntryID) > 128 {
			return mitosis.Fail("invalid_params")
		}
	case "session.name":
		var p nameArgs
		if err := protocol.Decode(c.Args, &p); err != nil {
			return err
		}
		if strings.TrimSpace(p.Name) == "" || len(p.Name) > 512 {
			return mitosis.Fail("invalid_params")
		}
	case "session.compact":
		var p compactArgs
		if err := protocol.Decode(c.Args, &p); err != nil {
			return err
		}
		if len(p.Instructions) > 64<<10 {
			return mitosis.Fail("invalid_params")
		}
	case "shell":
		var p shellArgs
		if err := protocol.Decode(c.Args, &p); err != nil {
			return err
		}
		if strings.TrimSpace(p.Command) == "" || len(p.Command) > 64<<10 {
			return mitosis.Fail("invalid_params")
		}
	}
	return nil
}
func (a *Attachment) dispatch(r mitosis.Request) {
	fail := func(err error) {
		var detail json.RawMessage
		if err != nil {
			if msg := strings.TrimSpace(err.Error()); msg != "" {
				detail = mitosis.JSON(map[string]string{"message": msg})
			}
		}
		_, _ = a.ledger.Set(r, "failed", detail, controlCode(err))
	}
	if !a.options.Authorize(r) {
		fail(mitosis.Fail("unauthorized"))
		return
	}
	a.mu.Lock()
	gen := a.generation
	a.mu.Unlock()
	if r.Generation != gen {
		fail(mitosis.Fail("stale_target"))
		return
	}
	target := runtime.ControlTarget{SessionID: r.Call.SessionID, Revision: r.Call.Expected.Revision}
	current := a.control.Target()
	if target.SessionID != current.SessionID || target.Revision != current.Revision {
		fail(mitosis.Fail("stale_target"))
		return
	}
	if _, err := a.ledger.Set(r, "running", nil, ""); err != nil {
		return
	}
	ctx := runtime.WithControlTarget(a.lifetime, target)
	var result any
	var err error
	switch r.Call.Method {
	case "session.model":
		var p modelArgs
		_ = json.Unmarshal(r.Call.Args, &p)
		s := a.host.Session()
		err = mitosis.Fail("not_found")
		if s != nil {
			for _, model := range s.AvailableModels() {
				if model.ID != p.Model || string(model.Provider) != p.Provider {
					continue
				}
				supported := ai.SupportedThinkingLevels(&model)
				if p.Thinking != nil && string(*p.Thinking) == persistent.LevelName {
					if !hasPersistentCommand(s) || len(supported) == 0 {
						err = mitosis.Fail("invalid_params")
						break
					}
					top := supported[len(supported)-1]
					if err = s.SetModelAndThinking(ctx, model, &top); err == nil {
						if runner := s.ExtensionRunner(); runner != nil {
							runner.ExecuteCommand(ctx, "persistent", "arm")
						}
					}
					break
				}
				if p.Thinking != nil && !slices.Contains(supported, *p.Thinking) {
					err = mitosis.Fail("invalid_params")
					break
				}
				if err = s.SetModelAndThinking(ctx, model, p.Thinking); err == nil && p.Thinking != nil && hasPersistentCommand(s) && persistent.IsSelected(s.Manager()) {
					if runner := s.ExtensionRunner(); runner != nil {
						runner.ExecuteCommand(ctx, "persistent", "disarm")
					}
				}
				break
			}
		}
	case "input.reply":
		var p inputArgs
		_ = json.Unmarshal(r.Call.Args, &p)
		target.ExecutionID = p.ExecutionID
		err = a.control.Execution(target, "input.reply", string(mitosis.JSON(struct {
			ID    string `json:"id"`
			Value string `json:"value"`
		}{p.ID, p.Value})))
	case "prompt":
		var p textArgs
		_ = json.Unmarshal(r.Call.Args, &p)
		s := a.host.Session()
		if s == nil {
			err = runtime.ErrSessionDisposed
		} else {
			err = s.PromptControlled(ctx, p.Text)
		}
	case "steer", "follow_up", "cancel":
		var p textArgs
		_ = json.Unmarshal(r.Call.Args, &p)
		target.ExecutionID = p.ExecutionID
		err = a.control.Execution(target, r.Call.Method, p.Text)
		// A message sent as its turn ended starts the next one, as one sent to an idle session does.
		if s := a.host.Session(); errors.Is(err, runtime.ErrControlStale) && r.Call.Method != "cancel" && a.control.Target().ExecutionID == "" && s != nil {
			err = s.PromptControlled(ctx, p.Text)
		}
	case "session.new":
		result, err = a.host.NewSession(ctx, nil)
	case "session.switch":
		var p switchArgs
		_ = json.Unmarshal(r.Call.Args, &p)
		path := ""
		s := a.host.Session()
		if s != nil {
			entries, listErr := storedSessions(ctx, s.Manager())
			if listErr != nil {
				fail(listErr)
				return
			}
			for _, entry := range entries {
				if entry.ID == p.SessionID {
					path = entry.Reference()
					break
				}
			}
		}
		if path == "" {
			err = mitosis.Fail("not_found")
		} else {
			result, err = a.host.SwitchSession(ctx, path, nil)
		}
	case "session.name":
		var p nameArgs
		_ = json.Unmarshal(r.Call.Args, &p)
		if s := a.host.Session(); s == nil {
			err = runtime.ErrSessionDisposed
		} else {
			err = s.SetSessionName(strings.TrimSpace(p.Name))
		}
	case "session.fork":
		var p forkArgs
		_ = json.Unmarshal(r.Call.Args, &p)
		result, err = a.host.Fork(ctx, p.EntryID, &extensions.ForkOptions{Position: extensions.ForkBefore})
	case "session.edit":
		var p editArgs
		_ = json.Unmarshal(r.Call.Args, &p)
		s := a.host.Session()
		if s == nil {
			err = runtime.ErrSessionDisposed
			break
		}
		entry := s.Manager().GetEntry(p.EntryID)
		if entry == nil {
			err = mitosis.Fail("not_found")
			break
		}
		if !isUserMessageEntry(*entry) {
			err = mitosis.Fail("invalid_params")
			break
		}
		oldLeaf := s.Manager().GetLeafID()
		if oldLeaf != nil && *oldLeaf == p.EntryID {
			if entry.ParentID == nil || *entry.ParentID == "" {
				s.Manager().ResetLeaf()
			} else {
				err = s.Manager().Branch(*entry.ParentID)
			}
			if err == nil {
				s.RefreshContext()
			}
		} else {
			_, err = s.NavigateTree(ctx, p.EntryID, runtime.NavigateTreeOptions{})
		}
		if err == nil {
			a.bind(s)
			promptCtx := runtime.WithControlTarget(a.lifetime, a.control.Target())
			err = s.PromptControlled(promptCtx, p.Text)
		}
	case "session.branch":
		var p branchArgs
		_ = json.Unmarshal(r.Call.Args, &p)
		s := a.host.Session()
		if s == nil {
			err = runtime.ErrSessionDisposed
			break
		}
		if s.Manager().GetEntry(p.EntryID) == nil {
			err = mitosis.Fail("not_found")
			break
		}
		leafID := latestLeafDescendant(s.Manager(), p.EntryID)
		leaf := s.Manager().GetEntry(leafID)
		if leaf != nil && isUserMessageEntry(*leaf) {
			err = s.Manager().Branch(leafID)
			if err == nil {
				s.RefreshContext()
			}
		} else {
			_, err = s.NavigateTree(ctx, leafID, runtime.NavigateTreeOptions{})
		}
		if err == nil {
			a.bind(s)
		}
	case "session.compact", "shell":
		s := a.host.Session()
		if s == nil {
			err = runtime.ErrSessionDisposed
			break
		}
		// The same calls RPC's compact and bash make: a command's output joins the conversation.
		var p struct {
			compactArgs
			shellArgs
		}
		_ = json.Unmarshal(r.Call.Args, &p)
		if r.Call.Method == "shell" {
			result, err = s.ExecuteUserBashWithID(ctx, p.Command, nil, nil)
		} else {
			result, err = s.Compact(ctx, p.Instructions)
		}
	default:
		err = mitosis.Fail("not_found")
	}
	if err != nil {
		fail(err)
		return
	}
	_, _ = a.ledger.Set(r, "succeeded", mitosis.JSON(result), "")
}
func controlCode(err error) string {
	if errors.Is(err, runtime.ErrControlStale) {
		return "stale_target"
	}
	if errors.Is(err, runtime.ErrControlBusy) {
		return "busy"
	}
	return mitosis.Code(err)
}
func (a *Attachment) list(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var p struct {
		Offset string `json:"offset,omitempty"`
	}
	if err := protocol.Decode(args, &p); err != nil {
		return nil, err
	}
	offset := uint64(0)
	var err error
	if p.Offset != "" {
		offset, err = protocol.Counter(p.Offset)
		if err != nil {
			return nil, err
		}
	}
	s := a.host.Session()
	if s == nil {
		return nil, mitosis.Fail("unavailable")
	}
	entries, err := storedSessions(ctx, s.Manager())
	if err != nil {
		return nil, err
	}
	if offset > uint64(len(entries)) {
		return nil, mitosis.Fail("cursor_expired")
	}
	type item struct {
		ID       string  `json:"session_id"`
		Name     *string `json:"name"`
		Modified int64   `json:"modified,omitempty"`
		Messages int     `json:"messages,omitempty"`
		First    string  `json:"first,omitempty"`
	}
	out := struct {
		Items  []item `json:"items"`
		Offset string `json:"offset,omitempty"`
	}{Items: []item{}}
	end := min(int(offset)+protocol.PageLimit(ctx), len(entries))
	for _, e := range entries[offset:end] {
		first, modified := []rune(e.FirstMessage), int64(0)
		if !e.Modified.IsZero() {
			modified = e.Modified.UnixMilli()
		}
		out.Items = append(out.Items, item{e.ID, e.Name, modified, e.MessageCount, string(first[:min(len(first), 160)])})
	}
	if end < len(entries) {
		out.Offset = strconv.Itoa(end)
	}
	return mitosis.JSON(out), nil
}

// observe pages a snapshot of the conversation, from offset or, for a new one, its last tail
// messages (all of them without one: a follower on a phone asks for the end and pages back),
// or replays the stream after cursor.
// compacted is what the conversation's latest compaction left out of the messages it goes on with.
func (a *Attachment) compacted() []session.SessionEntry {
	s := a.host.Session()
	if s == nil || s.Manager() == nil {
		return nil
	}
	return session.Compacted(s.Manager().GetBranch())
}

// past is a page of the compacted messages, the last ones before index end.
func (a *Attachment) past(end, limit int) (json.RawMessage, error) {
	entries := a.compacted()
	from, size := min(end, len(entries)), 0
	out := struct {
		Messages []json.RawMessage `json:"messages"`
		From     int               `json:"from"`
	}{Messages: []json.RawMessage{}}
	a.mu.Lock()
	defer a.mu.Unlock()
	for from > 0 && len(out.Messages) < limit {
		m := json.RawMessage(a.swapImages(session.ReaderMessage(entries[from-1])))
		if size += len(m); size > protocol.MaxFrame/2 && len(out.Messages) > 0 {
			break
		}
		out.Messages, from = append(out.Messages, m), from-1
	}
	slices.Reverse(out.Messages)
	out.From = from
	return mitosis.JSON(out), nil
}

func (a *Attachment) observe(cursor, id, offset string, tail int, limits ...int) (json.RawMessage, error) {
	limit := protocol.MaxPage
	if len(limits) > 0 {
		limit = positivePage(limits[0])
	}
	if cursor != "" {
		out, err := a.replay(cursor, limit)
		if err != nil {
			return nil, err
		}
		return mitosis.JSON(out), nil
	}
	past := 0
	if id == "" {
		past = len(a.compacted())
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stream == nil {
		return nil, mitosis.Fail("unavailable")
	}
	var oldest string
	for key, s := range a.snapshots {
		if time.Now().After(s.expires) {
			delete(a.snapshots, key)
		} else if s.complete && (oldest == "" || s.expires.Before(a.snapshots[oldest].expires)) {
			oldest = key
		}
	}
	snap, ok := a.snapshots[id]
	if id == "" {
		if a.exhausted || (len(a.snapshots) >= 4 && oldest == "") {
			return nil, mitosis.Fail("resource_exhausted")
		}
		id = protocol.NewID()
		snap = frozen{first: a.dropped, partial: append(json.RawMessage(nil), a.partial...), messages: append([]json.RawMessage(nil), a.messages...), cursor: a.stream.Cursor(), expires: time.Now().Add(time.Minute)}
	} else if !ok {
		return nil, mitosis.Fail("cursor_expired")
	}
	n := uint64(0)
	var err error
	if offset != "" {
		n, err = protocol.Counter(offset)
	} else if tail > 0 && tail < len(snap.messages) {
		n = uint64(snap.first + len(snap.messages) - tail)
	}
	end := uint64(snap.first + len(snap.messages))
	if err != nil || n > end {
		return nil, mitosis.Fail("cursor_expired")
	}
	n = max(n, uint64(snap.first)) // offsets count the whole conversation; the window starts later
	out := struct {
		SnapshotID string            `json:"snapshot_id"`
		Partial    json.RawMessage   `json:"partial,omitempty"`
		Messages   []json.RawMessage `json:"messages"`
		Cursor     string            `json:"cursor"`
		Offset     string            `json:"offset,omitempty"`
		From       uint64            `json:"from,omitempty"` // the index of the first message here
		Past       int               `json:"past,omitempty"` // how many messages a compaction left out before the first; past reads them
	}{SnapshotID: id, Past: past, Partial: snap.partial, Messages: []json.RawMessage{}, Cursor: snap.cursor, From: n}
	size := 0
	for n < end && len(out.Messages) < limit {
		m := snap.messages[int(n)-snap.first]
		if size+len(m) > protocol.MaxFrame/2 {
			break
		}
		out.Messages = append(out.Messages, m)
		size += len(m)
		n++
	}
	if n < end {
		if len(out.Messages) == 0 {
			return nil, mitosis.Fail("resource_exhausted")
		}
		out.Offset = strconv.FormatUint(n, 10)
	}
	if !ok && len(a.snapshots) >= 4 {
		delete(a.snapshots, oldest)
	}
	snap.complete = out.Offset == ""
	a.snapshots[id] = snap
	return mitosis.JSON(out), nil
}

// page is a stretch of the event stream after a cursor, with the instance's pulse: a digest of
// what its descriptor says changes (session, turn, pending input, name, model, reasoning).
type page struct {
	Events []mitosis.Event `json:"events"`
	Cursor string          `json:"cursor"`
	State  string          `json:"state"`
}

// replay reads the events after cursor, then the pulse: a page never says less than its events show.
func (a *Attachment) replay(cursor string, limit int) (page, error) {
	out, err := a.stretch(cursor, limit)
	out.State = a.pulse()
	return out, err
}

func (a *Attachment) stretch(cursor string, limit int) (page, error) {
	out := page{Events: []mitosis.Event{}, Cursor: cursor}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stream == nil {
		return out, mitosis.Fail("unavailable")
	}
	events, err := a.stream.Replay(cursor)
	if err != nil {
		return out, err
	}
	// Each update carries its whole message or tool output, so one a later event in this stretch
	// replaces is not sent: a follower that polls less often receives less, never older.
	type kind struct {
		Type string `json:"type"`
		Tool string `json:"toolCallId"`
	}
	skip := make([]bool, len(events))
	seenMsg := false
	var seenTool map[string]bool
	var k kind
	for i := len(events) - 1; i >= 0; i-- {
		k = kind{}
		_ = json.Unmarshal(events[i].Data, &k)
		switch k.Type {
		case "message_update":
			if seenMsg {
				skip[i] = true
			} else {
				seenMsg = true
			}
		case "message_end":
			seenMsg = true
		case "tool_execution_update":
			if seenTool[k.Tool] {
				skip[i] = true
			} else {
				if seenTool == nil {
					seenTool = map[string]bool{}
				}
				seenTool[k.Tool] = true
			}
		default:
			if strings.HasPrefix(k.Type, "tool_execution_") && k.Tool != "" {
				if seenTool == nil {
					seenTool = map[string]bool{}
				}
				seenTool[k.Tool] = true
			}
		}
	}
	size := 0
	for i, e := range events {
		if len(out.Events) >= limit || size+len(e.Data) > protocol.MaxFrame/2 {
			break
		}
		out.Cursor = e.Cursor
		if skip[i] {
			continue
		}
		out.Events = append(out.Events, e)
		size += len(e.Data)
	}
	if len(events) > 0 && len(out.Events) == 0 {
		return out, mitosis.Fail("cursor_expired")
	}
	return out, nil
}

// waitLimit keeps a long poll under the 20 s a peer gives any call.
const waitLimit = 15 * time.Second

// await answers once the stream has events after cursor, the pulse moved from state (a question
// asked, a turn begun, a rename), or waitLimit passed: a follower needs no timer of its own.
func (a *Attachment) await(ctx context.Context, cursor, state string, limit int) (json.RawMessage, error) {
	deadline := time.Now().Add(waitLimit)
	// Fallback ticker catches pulse changes that do not publish stream events (quota, slots, rename);
	// stream events still wake immediately via streamWait.
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		// Grab the stream wakeup channel before replaying so no Publish between Replay and select is missed.
		a.mu.Lock()
		closed, stream := a.closed, a.stream
		a.mu.Unlock()
		if closed {
			return nil, mitosis.Fail("unavailable")
		}
		var streamWait <-chan struct{}
		if stream != nil {
			streamWait = stream.Wait()
		}
		out, err := a.replay(cursor, limit)
		if err != nil || len(out.Events) > 0 || out.State != state || time.Now().After(deadline) {
			return mitosis.JSON(out), err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-a.closedCh:
			return nil, mitosis.Fail("unavailable")
		case <-streamWait:
		case <-tick.C:
		}
	}
}

func (a *Attachment) pulse() string {
	s := a.host.Session()
	if s == nil {
		return ""
	}
	// Without the transcript: a long poll reads the pulse ten times a second.
	t, state, input, name := a.control.Target(), s.Agent().StateWithoutMessages(), "", ""
	if in := s.PendingInput(); in != nil {
		input = in.ID
	}
	if n := s.Manager().GetSessionName(); n != nil {
		name = *n
	}
	model, limits := "", ""
	if state.Model != nil {
		model = string(state.Model.Provider) + "/" + state.Model.ID
	}
	if a.options.Usage != nil {
		if u := a.options.Usage(s); u != nil {
			limits = u.CheckedAt.String()
		}
	}
	leaf := ""
	if l := s.Manager().GetLeafID(); l != nil {
		leaf = *l
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{t.SessionID, t.Revision, t.ExecutionID, leaf, input, name, model, string(state.ThinkingLevel), limits, strconv.FormatUint(s.ModelRevision(), 10), string(mitosis.JSON(s.Slots()))}, "\x00")))
	return base64.RawURLEncoding.EncodeToString(sum[:12])
}

func hasPersistentCommand(s *runtime.AgentSession) bool {
	if s == nil {
		return false
	}
	for _, c := range s.Commands() {
		if c.Name == "persistent" {
			return true
		}
	}
	return false
}

// isUserMessageEntry reads the entry's decoded message, made once: reading the role from its JSON
// made every describe of a long thread O(its bytes).
func isUserMessageEntry(e session.SessionEntry) bool {
	if e.Type != "message" {
		return false
	}
	message, err := e.DecodedMessage()
	if err != nil {
		return jsonwire.MessageRole(e.Message) == "user"
	}
	_, user := message.(*ai.UserMessage)
	return user
}

func branchMetadata(mgr *session.SessionManager) ([]string, map[string]BranchInfo) {
	if mgr == nil {
		return nil, nil
	}
	all := mgr.GetEntries()
	byParent := map[string][]string{}
	for _, e := range all {
		if !isUserMessageEntry(e) {
			continue
		}
		pk := ""
		if e.ParentID != nil {
			pk = *e.ParentID
		}
		byParent[pk] = append(byParent[pk], e.ID)
	}
	branch := mgr.GetBranch()
	var entryIDs []string
	var branches map[string]BranchInfo
	for _, e := range branch {
		if !isUserMessageEntry(e) {
			continue
		}
		entryIDs = append(entryIDs, e.ID)
		pk := ""
		if e.ParentID != nil {
			pk = *e.ParentID
		}
		if sibs := byParent[pk]; len(sibs) > 1 {
			if branches == nil {
				branches = map[string]BranchInfo{}
			}
			branches[e.ID] = BranchInfo{
				Index:    slices.Index(sibs, e.ID) + 1,
				Siblings: sibs,
			}
		}
	}
	return entryIDs, branches
}

func latestLeafDescendant(mgr *session.SessionManager, startID string) string {
	entries := mgr.GetEntries()
	desc := map[string]bool{startID: true}
	latest := startID
	for _, e := range entries {
		if e.ParentID != nil && desc[*e.ParentID] {
			desc[e.ID] = true
			latest = e.ID
		}
	}
	return latest
}

func positivePage(n int) int {
	if n <= 0 {
		return protocol.MaxPage
	}
	return min(n, protocol.MaxPage)
}

func storedSessions(ctx context.Context, manager *session.SessionManager) ([]session.SessionInfo, error) {
	repo := manager.HarnessRepo()
	if repo == nil {
		return session.ListContext(ctx, manager.GetCWD(), manager.GetSessionDir(), nil)
	}
	if lister, ok := repo.(interface {
		ListInfo(context.Context, string, session.SessionListUpdateFunc) ([]session.SessionInfo, error)
	}); ok {
		return lister.ListInfo(ctx, manager.GetCWD(), nil)
	}
	rows, err := repo.List(ctx, harness.SessionListOptions{CWD: manager.GetCWD()})
	if err != nil {
		return nil, err
	}
	result := make([]session.SessionInfo, 0, len(rows))
	for _, row := range rows {
		result = append(result, session.SessionInfo{ID: row.ID, Path: row.Path, CWD: row.CWD})
	}
	return result, nil
}
