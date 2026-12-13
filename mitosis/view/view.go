// Package view is the client every Orb app draws. It follows the conversations open on Mitosis,
// this machine's and its peers', folds their events into rows ready to draw, and does what the
// app asks; an app only renders and sends intents, so every app behaves the same.
//
// The wire is JSON. Intents come in as {"do": …} (with an "id" when they expect a reply). The
// app gets {"t":"state"} when what it draws outside conversations changes, {"t":"rows"} with the
// rows of a conversation from the first that changed, {"t":"home"} with the machines and their
// threads (larger, changing less often), {"t":"reply"} to an intent with an id, and {"t":"alert"}
// for what happened out of its sight.
package view

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/OrdalieTech/orb/mitosis"
)

// Options are what the host gives the view; the view itself touches no file, process or network.
type Options struct {
	// Call reaches this machine's Mitosis owner API, the calls `orb mitosis pipe` takes.
	Call func(ctx context.Context, method string, params, result any) error
	// Run runs this machine's orb CLI and returns what it printed.
	Run func(ctx context.Context, args ...string) (string, error)
	// Tabs is what SaveTabs last kept, so the tabs come back when the app starts again.
	Tabs     []byte
	SaveTabs func([]byte)
	// Names is what SaveNames last kept: the names given to machines here, over their own.
	Names     []byte
	SaveNames func([]byte)
	// Hues is what SaveHues last kept: explicit machine channel hues (1..8), by peer id.
	Hues     []byte
	SaveHues func([]byte)
	// Prefs is what SavePrefs last kept: flat portable UI preferences (theme, font scale, auto-update, split dim).
	Prefs     []byte
	SavePrefs func([]byte)
	// ReadFile reads a file of this device, one a message cites, to copy it to another machine.
	ReadFile func(path string) ([]byte, error)
	// WriteFile stores an inline-attached file on this host (for hosts without disk paths, like a browser tab)
	// and returns the path to cite in a prompt.
	WriteFile func(name string, data []byte) (string, error)
	// FetchCode fetches the invitation a short code (XXXX-XXXX-XXXX, as `orb mitosis` prints it)
	// offers; short is false for text that is not one. Without it, only full invitations are read.
	FetchCode func(ctx context.Context, text string) (invitation string, short bool, err error)
	// Latest is the newest Orb release, "" when unknown.
	Latest func(ctx context.Context) string
	// Name is what this machine is called in the app ("this phone"); CWD is where a new
	// conversation here starts.
	Name, CWD string
	// Emit sends one message to the app; it is called with the view's lock held, never concurrently.
	Emit func(any)
}

// State is everything an app draws outside conversations.
type State struct {
	Self       string       `json:"self"`
	Up         bool         `json:"up"`
	Tabs       []Tab        `json:"tabs"`
	Claim      *Claim       `json:"claim,omitempty"`
	Invitation *Invitation  `json:"invitation,omitempty"`
	Joining    string       `json:"joining,omitempty"`   // claiming · waiting (for the inviter's yes) · paired
	Launching  string       `json:"launching,omitempty"` // starting Orb on a machine, or why that failed
	Login      *Login       `json:"login,omitempty"`
	Acting     bool         `json:"acting,omitempty"` // a peer's prompt is running on this machine
	Summary    string       `json:"summary"`          // one line for a status bar or notification
	Latest     string       `json:"latest,omitempty"`
	Commands   []Command    `json:"commands"` // the app's own slash commands, before each Orb's
	Actions    []ActionSpec `json:"actions"`  // canonical client actions & shortcuts (single source of truth)
	Prefs      ClientPrefs  `json:"prefs"`    // flat portable UI preferences
}

// builtins are the app's commands, named like the TUI's.
var builtins = []Command{
	{Name: "new", Hint: "fresh session · optional first message"}, {Name: "compact", Hint: "summarize to free context · optional focus"},
	{Name: "name", Hint: "name this session"}, {Name: "model", Hint: "model and reasoning", Now: true}, {Name: "copy", Hint: "copy the last answer", Now: true},
	{Name: "sessions", Hint: "all sessions", Now: true}, {Name: "pair", Hint: "Mitosis: scan or share a code", Now: true},
	{Name: "login", Hint: "providers and accounts", Now: true}, {Name: "plugins", Hint: "turn plugins on and off", Now: true},
	{Name: "mcp", Hint: "manage MCP servers", Now: true},
}

type App struct {
	o          Options
	ctx        context.Context
	mu         sync.Mutex
	self       string
	up         bool
	machines   []*machine
	tabs       []*tab
	visible    bool
	budget     int
	claim      *Claim
	invitation *Invitation
	joining    string
	joins      int       // joins begun or cancelled: a join's state is the last one's
	fetched    [2]string // the last short code fetched, and the invitation it offered
	launching  string
	login      *signIn
	latest     string
	sent, home []byte            // the last state and home the app received
	names      map[string]string // machines named here, by peer id
	hues       map[string]int    // explicit machine channel hues (1..8), by peer id
	prefs      ClientPrefs       // flat portable UI preferences
	saved      []byte            // the tabs last kept
	asked      map[*tab]bool     // whether each tab had a question pending at the last flush
	refreshNow chan struct{}
}

// New starts the view: it brings back the saved tabs and keeps machines and threads current.
func New(ctx context.Context, o Options) *App {
	a := &App{o: o, ctx: ctx, budget: 4, asked: map[*tab]bool{}, refreshNow: make(chan struct{}, 1)}
	var saved []struct{ ID, Peer, Session, Title, Where string }
	_ = json.Unmarshal(o.Tabs, &saved)
	_ = json.Unmarshal(o.Names, &a.names)
	_ = json.Unmarshal(o.Hues, &a.hues)
	if len(o.Prefs) > 0 {
		_ = json.Unmarshal(o.Prefs, &a.prefs)
		a.prefs = a.prefs.Normalize()
	}
	a.mu.Lock()
	for _, s := range saved {
		t := a.newTab(s.Peer, s.Where, s.Session, false)
		t.ID, t.Title = cmp.Or(s.ID, t.ID), s.Title
	}
	a.mu.Unlock()
	go a.keepMachines()
	go func() {
		for o.Latest != nil {
			latest := o.Latest(ctx)
			if latest != "" {
				a.mu.Lock()
				a.latest = latest
				a.flush()
				a.mu.Unlock()
			}
			wait := 30 * time.Minute
			if latest == "" {
				// Retry quickly when startup ran offline or GitHub was briefly unreachable.
				wait = 2 * time.Minute
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
	}()
	return a
}

func (a *App) remote(ctx context.Context, peer, method string, params, result any) error {
	return a.o.Call(ctx, "remote", map[string]any{"peer_id": peer, "method": method, "params": params}, result)
}

// intent is one thing an app asks; each "do" reads only the fields it needs.
type intent struct {
	ID          string            `json:"id"`
	Do          string            `json:"do"`
	Tab         string            `json:"tab"`
	Key         string            `json:"key"`
	Machine     string            `json:"machine"`
	CWD         string            `json:"cwd"`
	Text        string            `json:"text"`
	Value       *string           `json:"value"`
	Ticked      []string          `json:"ticked"`
	Name        string            `json:"name"`
	Ref         string            `json:"ref"`
	Px          int               `json:"px"`
	On          *bool             `json:"on"`
	Tabs        []string          `json:"tabs"`
	Preview     []string          `json:"preview"`
	Budget      int               `json:"budget"`
	To          int               `json:"to"`
	Hue         int               `json:"hue"`
	Prefs       *ClientPrefsPatch `json:"prefs,omitempty"`
	Provider    string            `json:"provider"`
	Account     string            `json:"account"`
	Auth        string            `json:"auth"`
	Level       string            `json:"level"`
	Path        string            `json:"path"`
	Data        []byte            `json:"data"`
	Target      string            `json:"target"`
	Code        string            `json:"code"`
	Archived    *bool             `json:"archived,omitempty"`
	SessionID   string            `json:"session_id,omitempty"`
	URL         string            `json:"url,omitempty"`
	Command     string            `json:"command,omitempty"`
	Args        []string          `json:"args,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Token       string            `json:"token,omitempty"`
	Description string            `json:"description,omitempty"`
	Exposure    string            `json:"exposure,omitempty"`
	EntryID     string            `json:"entry_id,omitempty"`
	Content     string            `json:"content,omitempty"`
	Binary      bool              `json:"binary,omitempty"`
	ModTime     int64             `json:"mod_time,omitempty"`
	Query       string            `json:"query,omitempty"`
	Limit       int               `json:"limit,omitempty"`
	Browser     bool              `json:"browser,omitempty"`
	TerminalID  string            `json:"terminal_id,omitempty"`
	Cols        uint16            `json:"cols,omitempty"`
	Rows        uint16            `json:"rows,omitempty"`
	Offset      int64             `json:"offset,omitempty"`
}

// Do runs one intent. Those that wait on a machine run on their own; the rest apply at once and
// in order, so two messages sent one after the other arrive in that order.
func (a *App) Do(line []byte) {
	var in intent
	if err := json.Unmarshal(line, &in); err != nil {
		// One with an id is answered all the same: the app waits for its reply.
		var asked struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(line, &asked) == nil && asked.ID != "" {
			a.mu.Lock()
			a.o.Emit(map[string]any{"t": "reply", "id": asked.ID, "error": "invalid intent: " + err.Error()})
			a.mu.Unlock()
		}
		return
	}
	reply := func(result any, err error) {
		if in.ID == "" {
			return
		}
		m := map[string]any{"t": "reply", "id": in.ID}
		if err != nil {
			m["error"] = err.Error()
		} else if result != nil {
			m["result"] = result
		}
		a.mu.Lock()
		a.o.Emit(m)
		a.mu.Unlock()
	}
	if slow := a.slow(in); slow != nil {
		go func() { reply(slow()) }()
		return
	}
	a.mu.Lock()
	result, err := a.now(in)
	a.flush()
	a.mu.Unlock()
	reply(result, err)
}

var errNoTab = errors.New("no such tab")

func (a *App) tab(id string) *tab {
	for _, t := range a.tabs {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// now runs an intent that only changes what the view holds, with the lock held.
func (a *App) now(in intent) (any, error) {
	if in.Do == "rename" && in.Machine != "" {
		a.nameMachine(in.Machine, strings.TrimSpace(in.Name))
		return nil, nil
	}
	if in.Do == "hue" && in.Machine != "" {
		a.hueMachine(in.Machine, in.Hue)
		return nil, nil
	}
	if in.Do == "prefs.set" && in.Prefs != nil {
		a.prefs = a.prefs.Merge(*in.Prefs)
		if a.o.SavePrefs != nil {
			a.o.SavePrefs(mitosis.JSON(a.prefs))
		}
		return a.prefs, nil
	}
	t := a.tab(in.Tab)
	switch in.Do {
	case "hello":
		// A fresh app has nothing drawn: everything is sent again.
		a.budget, a.sent, a.home = cmp.Or(in.Budget, a.budget), nil, nil
		for _, t := range a.tabs {
			t.rows, t.drawn = nil, nil
		}
		return nil, nil
	case "visible":
		wasVisible := a.visible
		a.visible = in.On != nil && *in.On
		for _, t := range a.tabs {
			if a.visible && t.watched {
				t.Unread = 0
			}
			if a.visible && !wasVisible {
				if t.watched {
					t.refresh()
				} else if t.follows {
					t.wakeUp()
				}
			}
		}
		a.balance()
		if a.visible && !wasVisible {
			a.wakeMachines()
			if a.o.Call != nil {
				go func() {
					ctx, cancel := context.WithTimeout(a.ctx, 3*time.Second)
					defer cancel()
					_ = a.o.Call(ctx, "probe", struct{}{}, nil)
				}()
			}
		}
		return nil, nil
	case "show":
		// A peeking neighbor may follow, but only opening it reads or wakes it.
		for _, t := range a.tabs {
			shown := slices.Contains(in.Tabs, t.ID)
			t.preview = !shown && slices.Contains(in.Preview, t.ID)
			if shown && !t.watched {
				t.seen, t.Unread = time.Now(), 0
				if !t.follows || !t.running || t.gone || !t.Online {
					t.refresh()
				} else {
					t.wakeUp() // end the background throttle without cancelling a live poll
				}
			}
			t.watched = shown
		}
		a.balance()
		return nil, nil
	case "threads.sync":
		if m := a.machine(in.Machine); m != nil {
			m.loadDone, m.stale, m.threadsDigest = false, false, ""
			a.readCatalog(m)
		}
		return nil, nil
	case "tab.sync":
		if t != nil {
			t.refresh()
		} else {
			for _, x := range a.tabs {
				if x.watched {
					x.refresh()
				}
			}
		}
		return nil, nil
	case "close":
		if t != nil {
			if t.cancelPoll != nil {
				t.cancelPoll()
				t.cancelPoll = nil
			}
			a.tabs = slices.DeleteFunc(a.tabs, func(x *tab) bool { return x == t })
			delete(a.asked, t)
			close(t.done)
		}
		return nil, nil
	case "login.answer":
		a.login.answer(in.Text)
		return nil, nil
	case "login.cancel":
		a.login.cancel()
		a.login = nil
		return nil, nil
	case "join.cancel":
		a.joining, a.joins = "", a.joins+1
		return nil, nil
	}
	if t == nil {
		return nil, errNoTab
	}
	switch in.Do {
	case "send":
		return a.send(t, in.Text)
	case "steer":
		t.tr.sent = append(t.tr.sent, in.Text)
		t.tr.waiting(true)
		args := t.execution(map[string]any{"text": t.invoking(in.Text)})
		go t.call("steer", args)
	case "abort":
		if t.info.Target.Execution == "" {
			return nil, nil // no run to stop: the Orb would answer stale_target
		}
		args := t.execution(map[string]any{})
		go t.call("cancel", args)
	case "answer":
		t.answer(in.Value, in.Ticked...)
	case "model":
		t.useModel(in.Name)
	case "thinking":
		t.useThinking(in.Name)
	case "rename":
		t.rename(in.Name)
	case "earlier":
		t.earlier()
	case "move":
		// A tab dragged to another place among them; the order is kept with them.
		a.tabs = slices.DeleteFunc(a.tabs, func(x *tab) bool { return x == t })
		a.tabs = slices.Insert(a.tabs, min(max(in.To, 0), len(a.tabs)), t)
	case "detail":
		return t.tr.detail(in.Key), nil
	default:
		return nil, fmt.Errorf("unknown intent %q", in.Do)
	}
	return nil, nil
}

// send runs a slash command or `!command` the app knows, as the TUI does, or sends the text to
// the Orb. What only the app can do (open a sheet, copy) comes back as {nav} or {copy}.
func (a *App) send(t *tab, text string) (any, error) {
	if command, ok := strings.CutPrefix(text, "!"); ok && strings.TrimSpace(command) != "" {
		t.tr.shell(strings.TrimSpace(command))
		go t.call("shell", map[string]string{"command": strings.TrimSpace(command)})
		return nil, nil
	}
	name, arg, _ := strings.Cut(strings.TrimPrefix(text, "/"), " ")
	arg = strings.TrimSpace(arg)
	if strings.HasPrefix(text, "/") {
		switch name {
		case "new":
			// The message waits for the new session, so the one it replaces must be known first.
			go func() {
				if !t.described() {
					return
				}
				a.mu.Lock()
				if arg != "" {
					t.queued, t.queuedFrom = arg, t.session
					t.tr.sent = append(t.tr.sent, arg)
				}
				a.mu.Unlock()
				t.call("session.new", map[string]any{})
			}()
			return nil, nil
		case "compact":
			args := map[string]string{}
			if arg != "" {
				args["instructions"] = arg
			}
			go t.call("session.compact", args)
			return nil, nil
		case "name":
			if arg != "" {
				t.rename(arg)
				return nil, nil
			}
		case "copy":
			return map[string]string{"copy": t.tr.lastText()}, nil
		}
		if nav := navigation(name); nav != "" {
			return map[string]string{"nav": nav}, nil
		}
	}
	t.prompt(text)
	return nil, nil
}

// navigation is the screen a command opens, "" for one the Orb runs.
func navigation(command string) string {
	switch command {
	case "model":
		return "model"
	case "sessions", "resume":
		return "home"
	case "mitosis", "pair":
		return "pair"
	case "login", "providers", "accounts":
		return "providers"
	case "plugins":
		return "plugins"
	case "mcp":
		return "mcp"
	}
	return ""
}

// balance keeps the conversations seen last streaming off screen while the app shows, as many as
// the app said it can hold, so a swipe finds them current.
func (a *App) balance() {
	order := slices.Clone(a.tabs)
	slices.SortStableFunc(order, func(x, y *tab) int {
		if x.watched != y.watched {
			if x.watched {
				return -1
			}
			return 1
		}
		if x.preview != y.preview {
			if x.preview {
				return -1
			}
			return 1
		}
		return y.seen.Compare(x.seen)
	})
	woken := 0
	for i, t := range order {
		if follows := a.visible && i < a.budget; follows != t.follows {
			t.follows = follows
			t.wakeUp()
		}
		if !t.follows && !t.watched && t.cancelPoll != nil {
			t.cancelPoll()
			t.cancelPoll = nil
		}
		// Only the conversations on screen seen last start an Orb by themselves while the app is visible.
		t.wakes = a.visible && t.watched && woken < wakeable
		if t.wakes {
			woken++
		}
	}
}

// wakeable is how many conversations on screen start their Orb when it is not running; the others
// wait for a message.
const wakeable = 6

// flush sends the app what changed: its state, the rows of the conversations it follows, and
// alerts for what happened out of its sight. Called with the lock held.
func (a *App) flush() {
	a.flushWith(true)
}

func (a *App) flushWith(rebuildHome bool) {
	a.alert() // first: an answer it counts unread goes out with this state
	if rebuildHome || a.home == nil {
		machines, entries := a.machinesState()
		if b := mitosis.JSON(map[string]any{"t": "home", "machines": machines, "entries": entries}); !bytes.Equal(b, a.home) {
			a.home = b
			a.o.Emit(json.RawMessage(b))
		}
	}
	if b := mitosis.JSON(struct {
		T string `json:"t"`
		State
	}{"state", a.state()}); !bytes.Equal(b, a.sent) {
		a.sent = b
		a.o.Emit(json.RawMessage(b))
	}
	if a.visible {
		for _, t := range a.tabs {
			if t.watched || t.follows {
				t.render()
			}
		}
	}
	a.save()
}

func (a *App) state() State {
	s := State{Self: a.self, Up: a.up, Claim: a.claim, Invitation: a.invitation, Joining: a.joining, Launching: a.launching, Latest: a.latest, Commands: builtins, Actions: DefaultActions(), Prefs: a.prefs}
	if a.login != nil {
		l := a.login.state
		s.Login = &l
	}
	var asking, working *tab
	busy := 0
	for _, t := range a.tabs {
		if m := a.machine(t.Peer); m != nil {
			t.Where = a.name(m) // as named here, or as it calls itself once it said so
		}
		n := len(t.tr.items)
		t.Streaming = n > 0 && t.tr.items[n-1].kind == "s" && t.tr.items[n-1].live
		t.Remote = t.Peer != a.self
		t.Asleep = t.gone || !t.running
		you := lastYou(&t.tr)
		t.Acting = !t.Remote && t.Busy && you != nil && you.via != ""
		t.Processes = buildTabProcesses(t.activityProcs, &t.tr)
		s.Acting = s.Acting || t.Acting
		s.Tabs = append(s.Tabs, t.Tab)
		if t.Ask != nil && asking == nil {
			asking = t
		}
		if t.Busy && working == nil {
			working = t
		}
		if t.Busy {
			busy++
		}
	}
	peers := 0
	for _, m := range a.machines {
		if m.id != a.self && m.state == "connected" {
			peers++
		}
	}
	switch {
	case asking != nil:
		s.Summary = "needs you · " + clip(asking.Ask.Title, 48)
	case s.Acting:
		s.Summary = "a peer is acting here"
	case working != nil:
		s.Summary = "working · " + working.Title
		if busy > 1 {
			s.Summary = fmt.Sprintf("%d working · %s and more", busy, working.Title)
		}
	default:
		s.Summary = fmt.Sprintf("ready · %d peer%s", peers, map[bool]string{true: "", false: "s"}[peers == 1])
	}
	return s
}

func lastYou(t *transcript) *item {
	for i := len(t.items) - 1; i >= 0; i-- {
		if t.items[i].kind == "y" || t.items[i].kind == "p" {
			return t.items[i]
		}
	}
	return nil
}

// alert tells the app once when a conversation it does not show finishes a turn or asks something;
// an answer finished out of sight counts as unread until the tab shows.
func (a *App) alert() {
	for _, t := range a.tabs {
		asks := t.Ask != nil
		was, known := a.asked[t]
		a.asked[t] = asks
		ended := t.ended
		t.ended = false
		if ended {
			if m := a.machine(t.Peer); m != nil {
				m.threadsAt = time.Time{}
				if !m.loading && a.visible && m.state == "connected" {
					a.readCatalog(m)
				}
			}
		}
		if a.visible && t.watched {
			continue
		}
		text := ""
		switch {
		case known && asks && !was:
			text = "Needs you · " + firstLine(t.Ask.Title, 160)
		case ended:
			// A notification is plain text: a heading's marks or a bold's stars would show as typed.
			text = cmp.Or(strings.ReplaceAll(strings.TrimLeft(firstLine(strings.TrimSpace(t.tr.lastText()), 160), "#> "), "**", ""), "Finished")
			t.Unread++
		default:
			continue
		}
		// While the app shows, its own marks say it (the unread count, the interrupt); the
		// system's notifications are for when it does not.
		if a.visible {
			continue
		}
		a.o.Emit(map[string]string{"t": "alert", "tab": t.ID, "title": cmp.Or(t.Title, "Orb") + " · " + t.Where, "text": text})
	}
}

// save keeps the tabs to bring back; a conversation that loaded empty is not stored yet, so there
// would be nothing to reopen.
func (a *App) save() {
	if a.o.SaveTabs == nil {
		return
	}
	type saved struct{ ID, Peer, Session, Title, Where string }
	kept := []saved{}
	for _, t := range a.tabs {
		if t.session != "" && (!t.Loaded || len(t.tr.items) > 0) {
			kept = append(kept, saved{t.ID, t.Peer, t.session, t.Title, t.Where})
		}
	}
	if b := mitosis.JSON(kept); !bytes.Equal(b, a.saved) {
		a.saved = b
		a.o.SaveTabs(b)
	}
}
