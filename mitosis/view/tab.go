package view

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/OrdalieTech/orb/agent/session/exporthtml"
	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/mitosis/protocol"
)

// Tab is a conversation the view keeps loaded (keep), as an app draws its header, strip and prompt
// box; its conversation comes as rows.
type Tab struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	Peer          string    `json:"peer"`
	Where         string    `json:"where"` // the machine's name
	Remote        bool      `json:"remote,omitempty"`
	CWD           string    `json:"cwd,omitempty"`
	Busy          bool      `json:"busy,omitempty"`
	Since         int64     `json:"since,omitempty"`  // while a run is under way, when it began: Unix ms on its Orb's clock, absent when unknown
	Trace         *Trace    `json:"trace,omitempty"`  // its streamed output over the last ten minutes, absent without any
	Acting        bool      `json:"acting,omitempty"` // a peer's prompt is running in it, on this machine
	Online        bool      `json:"online"`
	Archived      bool      `json:"archived,omitempty"` // off Home, though still open here
	Asleep        bool      `json:"asleep,omitempty"`   // its Orb ended (or never started since a restart): a message wakes it
	Loaded        bool      `json:"loaded,omitempty"`   // an empty conversation is ready, not still coming
	Earlier       bool      `json:"earlier,omitempty"`
	Streaming     bool      `json:"streaming,omitempty"`
	Status        string    `json:"status,omitempty"`
	Sync          string    `json:"sync,omitempty"`  // progress independent of prompt and operation errors
	Model         string    `json:"model,omitempty"` // provider/id
	Thinking      string    `json:"thinking,omitempty"`
	Levels        []string  `json:"levels,omitempty"`  // reasoning levels the model takes, lowest first
	Context       float64   `json:"context,omitempty"` // share of the context window in use
	Tokens        int64     `json:"tokens,omitempty"`  // context tokens in use, or the total spent by an Orb that does not read its context
	ContextWindow int64     `json:"context_window,omitempty"`
	Cost          float64   `json:"cost,omitempty"`
	Usage         *Usage    `json:"usage,omitempty"`
	Ask           *Ask      `json:"ask,omitempty"`
	Slots         []Slot    `json:"slots,omitempty"`     // what its plugins show beside it: the task list, a status, the last notice
	Processes     []Process `json:"processes,omitempty"` // decomposed live child processes (each parallel subagent, bg job, tool, peer)
	// Waiting: the run has answered, but its turn stays open on work it started in the background
	// (a backend holds it until those tasks end). Apps say so instead of "working".
	Waiting bool `json:"waiting,omitempty"`
	// Queued is what was sent during the run and waits to land, oldest first: apps show it over
	// the composer, never as a note in the log.
	Queued   []Queued  `json:"queued,omitempty"`
	Unread   int       `json:"unread,omitempty"` // answers that finished out of sight since it was last shown
	Commands []Command `json:"commands,omitempty"`
	Models   []Model   `json:"models,omitempty"`
}

// Model is one a conversation can run on, best first within its provider.
type Model struct {
	ID    string  `json:"id"` // provider/model
	Name  string  `json:"name"`
	Score float64 `json:"score,omitempty"` // Artificial Analysis Intelligence Index, once measured
	Older bool    `json:"older,omitempty"` // listed only by a search or under "older models"
}

// Usage is the plan limits of a conversation's provider account, as its Orb last read them;
// windows that reset since are left out.
type Usage struct {
	Plan    string   `json:"plan,omitempty"`
	At      int64    `json:"at"` // milliseconds
	Windows []Window `json:"windows"`
}

type Window struct {
	Name   string  `json:"name"`
	Left   float64 `json:"left"`           // percent
	Resets int64   `json:"resets"`         // milliseconds; 0 when unknown
	Span   int64   `json:"span,omitempty"` // its length in milliseconds, when its name says it ("5h", "Opus 7d")
}

// span is how long a usage window lasts by its name's last word: "5h", "7d", "2h30m0s"; 0 for a
// name that does not say ("rolling", "month").
func span(name string) int64 {
	word := name[strings.LastIndex(name, " ")+1:]
	if days, ok := strings.CutSuffix(word, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil && n > 0 {
			return (time.Duration(n) * 24 * time.Hour).Milliseconds()
		}
		return 0
	}
	if d, err := time.ParseDuration(word); err == nil && d > 0 {
		return d.Milliseconds()
	}
	return 0
}

// Ask is a plugin stopping the world until someone answers: an approval, or one question of a
// series; Free takes any text, and Multi ticks several choices.
type Ask struct {
	ID      string   `json:"id"`
	Owner   string   `json:"owner"`
	Title   string   `json:"title"`
	Message string   `json:"message,omitempty"`
	Choices []string `json:"choices,omitempty"`
	Free    bool     `json:"free,omitempty"`
	Multi   bool     `json:"multi,omitempty"`
}

// Slot is a plugin's line or lines beside the conversation; Alarm is an error notice.
type Slot struct {
	Key   string   `json:"key"`
	Lines []string `json:"lines"`
	Alarm bool     `json:"alarm,omitempty"`
}

// Command is one entry of the slash palette; Now runs on tap, the rest take an argument.
type Command struct {
	Name string `json:"name"`
	Hint string `json:"hint,omitempty"`
	Now  bool   `json:"now,omitempty"`
}

// descriptor is what `conversation.describe` says of a conversation and the Orb running it.
type descriptor struct {
	Name, CWD, Model, Provider, Status, Catalog, State string
	Thinking                                           *string
	Waits                                              bool
	Generation                                         string `json:"registration_generation"`
	Target                                             struct {
		Session   string `json:"session_id"`
		Revision  string `json:"session_revision"`
		Execution string `json:"execution_id"`
	}
	Models []struct {
		ID, Provider, Name string
		Thinking           []string
		Score              float64
		Older              bool
	}
	Commands []struct{ Name, Description string }
	Stats    *struct {
		Cost   float64
		Tokens struct {
			Total int64 `json:"total"`
		} `json:"tokens"`
		ContextUsage *struct {
			Tokens        *int64  `json:"tokens"`
			ContextWindow int64   `json:"contextWindow"`
			Percent       float64 `json:"percent"`
		} `json:"contextUsage"`
		AssistantMessages int `json:"assistantMessages"`
	}
	Usage *struct {
		Plan    string
		Windows []struct {
			Name      string
			Remaining float64
			ResetsAt  time.Time `json:"resets_at"`
		}
		CheckedAt time.Time `json:"checked_at"`
	}
	Slots []Slot
	Input *struct {
		ID, Title    string
		Choices      []string
		Presentation *struct {
			Kind string
			Data struct{ Questions []question }
		}
	}
	EntryIDs []string              `json:"entry_ids,omitempty"`
	Branches map[string]branchInfo `json:"branches,omitempty"`
}

type question struct {
	ID, Question, Header string
	MultiSelect          bool `json:"multi_select"`
	Options              []struct{ Label string }
}

// tab follows a conversation on Mitosis, this machine's or a peer's, by its session, with the
// calls `orb mitosis view` makes and long polls. Its fields are guarded by the app's lock.
type tab struct {
	a                         *App
	Tab                              // what the app draws
	running                   bool   // an Orb was found running its thread
	restored                  bool   // open when the app last closed, so not new, until its machine's catalog is read
	named                     bool   // its Orb has a name for it, which no first message replaces
	session                   string // the thread, kept across the Orbs that serve it
	info                      descriptor
	cursor, pulse             string
	from                      int // the first message shown, once known: reloads keep the window, so rows keep their keys
	stale, gone, reopening    bool
	catchUp                   bool // Revision moved ahead of cursor: drain events non-blocking on next step
	threadRead                bool // its thread was read while no Orb ran it
	said                      int  // the answers its Orb counted, as last described
	wakes                     bool // on screen and among the last seen: it starts its Orb when none runs
	ended                     bool // a turn ended since the last flush, as the stream said
	inRun                     bool // the stream showed a run start and not yet its end
	watched, preview, follows bool
	seen                      time.Time // when it last showed, or open asked for it
	failed                    bool      // its last run failed out of sight and it has not shown since
	rested                    [2]string // reloaded, how it stood when unloaded, until its transcript is back
	asked                     string
	questions                 []question
	answers                   []any
	activityProcs             []Process // live records reported by plugins/activity via widget:activity slot
	queued, queuedFrom        string    // a message waiting for the Orb (a new or reopened thread) to hold another session
	nextTry                   time.Time
	tr                        transcript
	past                      past
	streamed                  output            // what its answers streamed, per sample period, since it was followed
	listed                    listing           // as Home last showed it
	rows                      []json.RawMessage // what the app last received
	drawn                     []*item           // the items those rows showed
	wake                      chan struct{}
	done                      chan struct{}
	cancelPoll                context.CancelFunc
}

// past is what a conversation's latest compaction left out of its context, read back from its Orb.
type past struct {
	of       string            // the summary that stands for them
	count    int               // how many there are
	messages []json.RawMessage // the last ones, read so far
	wanted   bool              // more are to be read on the next step
}

func (p *past) more() bool { return p.count > len(p.messages) }

// tail is how many messages a conversation opens with; earlier ones load on demand.
const tail = 80

const ended = "asleep · a message wakes it"

// newTab loads a conversation into the working set; one unloaded before gets back what it had.
func (a *App) newTab(peer, where, session string, running bool) *tab {
	t := &tab{a: a, Tab: Tab{ID: protocol.NewID(), Peer: peer, Where: where, Online: true}, running: running, session: session, from: -1, stale: true, wake: make(chan struct{}, 1), done: make(chan struct{})}
	if u, ok := a.unloaded[peer+"|"+session]; ok {
		t.ID, t.Unread, t.seen = u.id, u.unread, u.seen
		if !u.newer(a.thread(peer, session)) {
			t.rested = [2]string{u.state, u.detail}
		}
		delete(a.unloaded, peer+"|"+session)
	}
	a.tabs = append(a.tabs, t)
	go t.follow()
	return t
}

// underway is whether its Orb, as followed here, runs a turn or asks something, or a message
// from this side is on its way to it.
func (t *tab) underway() bool {
	return t.running && !t.gone && (t.Busy || t.inRun || t.Ask != nil) || t.queued != "" || t.reopening
}

func (t *tab) wakeUp() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// refresh forces an immediate lightweight freshness check: cancels any wedged or idle long-poll,
// clears reopen backoff, and wakes follow() with zero wait. Called with a.mu held.
func (t *tab) refresh() {
	t.stale = true
	t.nextTry = time.Time{}
	if t.running && !t.gone && t.Loaded {
		t.Sync = "checking…"
	}
	if !t.running || t.gone {
		t.threadRead = false
	}
	if t.cancelPoll != nil {
		t.cancelPoll()
		t.cancelPoll = nil
	}
	t.wakeUp()
}

// follow follows the Orb until the conversation is unloaded; no failure ends it, the next round
// tries again.
func (t *tab) follow() {
	for {
		// Unloading cancels its poll, which wakes it at once: it ends before asking again.
		select {
		case <-t.done:
			return
		default:
		}
		wait := t.step()
		select {
		case <-t.a.ctx.Done():
			return
		case <-t.done:
			return
		case <-t.wake:
		case <-time.After(wait):
		}
	}
}

func (t *tab) step() time.Duration {
	a := t.a
	a.mu.Lock()
	visible := a.visible
	reopen := (!t.running || t.gone) && t.wakes && time.Now().After(t.nextTry)
	nextTry := t.nextTry
	wakes := t.wakes
	idle := !t.running || t.gone
	busyOrWaiting := t.Busy || len(t.tr.sent) > 0
	live, waits := t.watched || t.follows || busyOrWaiting, t.info.Waits
	describe, fresh := t.stale || !waits || !live, t.cursor == ""
	session := t.session
	unread := idle && live && !t.threadRead && session != ""
	past := !idle && t.past.wanted && t.cursor != ""
	a.mu.Unlock()
	// A tab whose Orb is not running (restored, or ended there) shows its thread as it was, and
	// starts one once shown. When neither reading nor reopening, park cleanly until woken.
	if idle {
		if unread {
			t.readThread(session, reopen)
		}
		if reopen {
			t.reopen("")
		}
		if wakes && !nextTry.IsZero() {
			if d := time.Until(nextTry); d > 0 {
				return min(d, 30*time.Second)
			}
			return time.Second
		}
		if wakes {
			return 2 * time.Second
		}
		return 10 * time.Minute
	}
	// Park idle, unwatched, unfollowed tabs while hidden so zero background network polls run;
	// an active turn keeps observing so unread counts and system alerts still fire on completion.
	if !live && !visible {
		return 10 * time.Minute
	}
	if past {
		t.readPast()
		return 0
	}
	// A conversation not streamed yet asks for its messages along with its description: one round
	// trip to its machine, not two.
	var loading chan bool
	if describe && live && fresh {
		loading = make(chan bool, 1)
		go func() { loading <- t.snapshot() }()
	}
	described := !describe || t.describe()
	loaded := loading != nil && <-loading
	if !described {
		return 2 * time.Second
	}
	a.mu.Lock()
	if loaded && t.cursor != "" {
		// Read in either order: the messages end where the entry ids do.
		t.tr.userBase, t.drawn = max(len(t.tr.entryIDs)-t.tr.users, 0), nil
		a.flushWith(false)
	}
	live, waits = t.watched || t.follows || t.Busy || len(t.tr.sent) > 0, t.info.Waits
	cursor := t.cursor
	a.mu.Unlock()
	if !live {
		return 20 * time.Second
	}
	streamed := loaded
	switch {
	case loading != nil:
	case cursor == "":
		streamed = t.snapshot()
	default:
		streamed = t.events(waits)
	}
	// An Orb that describes the conversation but does not stream it (its snapshots all taken,
	// say) is asked again after a pause, as one that does not describe it is.
	if !streamed {
		return 2 * time.Second
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	// Off screen, a turn's events gather between polls instead of waking the app per token.
	case waits && !t.watched && t.Busy:
		return 1500 * time.Millisecond
	case waits:
		return 0
	case t.Busy:
		return 350 * time.Millisecond
	}
	return 900 * time.Millisecond
}

func (t *tab) remote(method string, params, result any) error {
	ctx, cancel := context.WithTimeout(t.a.ctx, 30*time.Second)
	defer cancel()
	return t.a.remote(ctx, t.Peer, method, params, result)
}

func (t *tab) describe() bool {
	a := t.a
	a.mu.Lock()
	t.stale = false
	session := t.session
	params := map[string]string{"session_id": session}
	// Its models and commands come only when they changed since the digest this side holds; an Orb
	// that never gave one (before 0.19) takes no such parameter.
	if t.info.Catalog != "" {
		params["catalog"] = t.info.Catalog
	}
	a.mu.Unlock()
	var d descriptor
	err := t.remote("conversation.describe", params, &d)
	a.mu.Lock()
	defer a.mu.Unlock()
	defer t.flush()
	if t.session != session {
		return false
	}
	if err != nil {
		t.Online, t.stale, t.Sync = false, true, ""
		// Unreachable is a network matter; not found means the Orb itself ended over there.
		t.gone = mitosis.Code(err) == "not_found" && t.info.Target.Session != ""
		t.Status = map[bool]string{true: ended, false: "offline · read-only · reconnecting"}[t.gone || t.Peer == a.self]
		if mitosis.Code(err) == "not_a_peer" {
			t.Status = a.launchError(err).Error()
		}
		return false
	}
	prevGen, prevRev := t.info.Generation, t.info.Target.Revision
	if d.Target.Session != t.session {
		t.cursor, t.from, t.Loaded, t.streamed, t.inRun = "", -1, false, output{}, false
		t.tr.clear()
	} else if prevGen != "" && d.Generation != "" && d.Generation != prevGen {
		// The remote Orb restarted on the same session: re-snapshot cleanly so no messages are missed.
		t.cursor = ""
	} else if prevRev != "" && d.Target.Revision != "" && d.Target.Revision != prevRev && t.cursor != "" {
		// Another peer advanced this session: drain missed events non-blocking on the next step.
		t.catchUp = true
	}
	if t.catchUp || t.cursor == "" && t.Loaded {
		t.Sync = "catching up…"
	} else if t.Sync == "checking…" {
		t.Sync = ""
	}
	if d.Catalog == t.info.Catalog && d.Models == nil {
		d.Models, d.Commands = t.info.Models, t.info.Commands
	}
	same := d.Target.Session == t.info.Target.Session
	t.info, t.Online, t.gone = d, true, false
	// A sleeping thread's host.read can precede its first descriptor.
	if len(t.tr.entryIDs) == 0 && len(d.EntryIDs) > 0 && t.from > 0 {
		t.tr.userBase = max(len(d.EntryIDs)-t.tr.users, 0)
	}
	// Branch controls and entry IDs can change without a message event.
	if !slices.Equal(t.tr.entryIDs, d.EntryIDs) || !maps.EqualFunc(t.tr.branches, d.Branches, func(x, y branchInfo) bool {
		return x.Index == y.Index && slices.Equal(x.Siblings, y.Siblings)
	}) {
		t.drawn = nil
	}
	t.tr.entryIDs, t.tr.branches = d.EntryIDs, d.Branches
	// The next long poll waits for a change since what this describes, not since the last page:
	// a turn begun and ended in between would otherwise leave the tab working.
	t.pulse = cmp.Or(d.State, t.pulse)
	if strings.HasPrefix(t.Status, "offline") || strings.HasPrefix(t.Status, "ended") || t.Status == "reconnecting" {
		t.Status = ""
	}
	t.session, t.CWD = d.Target.Session, d.CWD
	t.Title, t.named = cmp.Or(d.Name, t.firstLine(), t.Title, path.Base(d.CWD)), d.Name != ""
	// The Orb names its model by display name and provider (an older one, the name alone); its
	// catalog maps that to an id and the levels it takes.
	t.Model, t.Levels, t.Models = d.Model, nil, nil
	known := false
	for _, m := range d.Models {
		t.Models = append(t.Models, Model{ID: m.Provider + "/" + m.ID, Name: cmp.Or(m.Name, m.ID), Score: m.Score, Older: m.Older})
		if !known && m.Name == d.Model && (d.Provider == "" || m.Provider == d.Provider) {
			t.Model, t.Levels, known = m.Provider+"/"+m.ID, m.Thinking, true
		}
	}
	if d.Thinking != nil {
		t.Thinking = *d.Thinking // an Orb before 0.15 keeps it to itself: the last choice stands
	}
	t.Busy = d.Target.Execution != "" || strings.Contains(strings.ToLower(d.Status), "stream")
	// Followed, the stream says when a turn ends; unfollowed (the app out of sight), a describe
	// finding new answers at rest does. Answers count at rest only: one counted mid-turn would
	// be old by the describe that finds the turn over.
	said := t.said
	if d.Stats != nil && !t.Busy {
		t.said = d.Stats.AssistantMessages
	}
	t.ended = t.ended || same && t.said > said && !t.watched && !t.follows
	t.Cost, t.Context, t.Tokens, t.ContextWindow = 0, 0, 0, 0
	if d.Stats != nil {
		t.Cost = d.Stats.Cost
		t.Tokens = d.Stats.Tokens.Total
		// An Orb that reads its context says how full it is, or nothing until its next answer after
		// a compaction; the total it spent is not that, beside a window.
		if u := d.Stats.ContextUsage; u != nil {
			t.Context, t.ContextWindow, t.Tokens = u.Percent/100, u.ContextWindow, 0
			if u.Tokens != nil && *u.Tokens > 0 {
				t.Tokens = *u.Tokens
			}
		}
	}
	t.Usage = nil
	if u := d.Usage; u != nil {
		t.Usage = &Usage{Plan: u.Plan, At: u.CheckedAt.UnixMilli(), Windows: []Window{}}
		for _, w := range u.Windows {
			if w.ResetsAt.IsZero() || w.ResetsAt.After(time.Now()) {
				t.Usage.Windows = append(t.Usage.Windows, Window{w.Name, w.Remaining, max(0, w.ResetsAt.UnixMilli()), span(w.Name)})
			}
		}
	}
	// Extract structured plugin activity records (subagents, background jobs) into Tab.Processes,
	// and drop terminal-only marks (e.g. mitosis "○") from visible Slots.
	t.activityProcs, d.Slots = extractActivityProcesses(d.Slots)
	t.Slots = slices.DeleteFunc(d.Slots, dropAppSlot)
	t.Commands = nil
	for _, c := range d.Commands {
		t.Commands = append(t.Commands, Command{Name: c.Name, Hint: c.Description})
	}
	switch in := d.Input; {
	case in == nil:
		t.asked, t.questions, t.Ask = "", nil, nil
	case in.ID != t.asked:
		t.asked, t.questions, t.answers = in.ID, nil, nil
		if p := in.Presentation; p != nil && p.Kind == "questions" && len(p.Data.Questions) > 0 {
			t.questions = p.Data.Questions
			t.Ask = t.question()
		} else {
			owner := "questions"
			if p := in.Presentation; p != nil && p.Kind == "approval" { // the permissions plugin's
				owner = "permissions"
			}
			t.Ask = &Ask{ID: in.ID, Owner: owner, Title: in.Title, Choices: in.Choices, Free: len(in.Choices) == 0}
		}
	}
	if t.queued != "" && t.session != "" && t.session != t.queuedFrom {
		text := t.queued
		t.queued = ""
		t.Status = "sending…"
		go t.call("prompt", map[string]string{"text": t.invoking(text)})
	}
	return true
}

// firstLine is the conversation's first message as a title, when the loaded window starts at the
// beginning: a page further on would rename it after whatever message it opens with.
func (t *tab) firstLine() string {
	if t.Earlier {
		return ""
	}
	return firstUserLine(&t.tr)
}

func firstUserLine(t *transcript) string {
	for _, it := range t.items {
		if it.kind == "y" || it.kind == "p" {
			return headline(it.text, 48)
		}
	}
	return ""
}

// question is the next of a questions plugin's series: the app walks them and the plugin
// validates the one JSON result (plugins/questions).
func (t *tab) question() *Ask {
	q := t.questions[len(t.answers)]
	ask := &Ask{ID: t.asked, Owner: "questions", Title: q.Question, Message: q.Header, Free: true, Multi: q.MultiSelect}
	if len(t.questions) > 1 {
		ask.Message = strings.TrimSpace(fmt.Sprintf("%s  %d / %d", ask.Message, len(t.answers)+1, len(t.questions)))
	}
	for _, o := range q.Options {
		ask.Choices = append(ask.Choices, o.Label)
	}
	return ask
}

// snapshot reads the conversation from the first message shown — its last [tail] when it opens,
// all of it on an Orb that cannot start there — then swaps it in at once: never half loaded. It
// reports whether the Orb streams it, or only needs asking again (its cursor expired).
func (t *tab) snapshot() bool {
	a := t.a
	a.mu.Lock()
	session, asked, waits := t.session, t.from, t.info.Waits || t.info.Target.Session == ""
	a.mu.Unlock()
	offset := ""
	if asked > 0 {
		offset = fmt.Sprint(asked)
	}
	var snap, cursor string
	var messages []json.RawMessage
	var partial json.RawMessage
	from, count := -1, 0
	defer func() {
		if snap != "" && offset != "" {
			_ = t.remote("events.unsubscribe", map[string]string{"session_id": session, "snapshot_id": snap}, nil)
		}
	}()
	// The retained 16,384-message window needs 128 full pages, more for large messages.
	for range 256 {
		params := map[string]any{"session_id": session, "snapshot_id": snap, "offset": offset}
		if snap == "" && asked < 0 && waits {
			params["tail"] = tail
		}
		var r struct {
			SnapshotID string            `json:"snapshot_id"`
			Messages   []json.RawMessage `json:"messages"`
			Partial    json.RawMessage   `json:"partial"`
			Cursor     string            `json:"cursor"`
			Offset     string            `json:"offset"`
			From       int               `json:"from"`
			Past       int               `json:"past"`
		}
		if err := t.remote("events.subscribe", params, &r); err != nil {
			a.mu.Lock()
			if t.session != session {
				a.mu.Unlock()
				return true
			}
			t.from, t.stale = -1, true // a compacted conversation may be shorter now
			if t.Online {
				t.Sync = "sync interrupted · retrying"
			}
			a.flush()
			a.mu.Unlock()
			return mitosis.Code(err) == "cursor_expired"
		}
		if snap == "" {
			from, count = r.From, r.Past
		}
		if r.Offset != "" && (r.Offset == offset || len(r.Messages) == 0) {
			snap, offset = r.SnapshotID, r.Offset
			break
		}
		messages, snap, offset, partial, cursor = append(messages, r.Messages...), r.SnapshotID, r.Offset, r.Partial, r.Cursor
		if offset == "" {
			break
		}
	}
	if offset != "" {
		// Never keep replaying an oversized or stalled history window. Recover from the tail.
		a.mu.Lock()
		if t.session == session {
			t.from, t.Sync = -1, "sync interrupted · retrying"
			a.flush()
		}
		a.mu.Unlock()
		return false
	}
	// What a compaction left out goes over the messages once the first of them shows.
	var older past
	if from == 0 && count > 0 && len(messages) > 0 {
		a.mu.Lock()
		older = t.past
		onScreen := t.Loaded
		a.mu.Unlock()
		if of := string(messages[0]); older.of != of || older.count != count {
			older = past{of: of, count: count, wanted: len(messages) < tail}
			// Compacted while it shows: its messages stay, in one swap.
			if older.wanted && onScreen {
				older.messages, _ = t.pastPage(session, count)
				older.wanted = false
			}
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	defer a.flush()
	if t.session != session || t.from != asked {
		return true
	}
	// Guard against wiping an already-loaded transcript when an offset from a prior
	// host.read or pre-compaction window lands past the end of the reopened session:
	// reset to tail and let the next step fetch cleanly without blanking the UI.
	if len(messages) == 0 && partial == nil && asked > 0 && len(t.tr.items) > 0 {
		t.from, t.cursor, t.Sync = -1, "", "catching up…"
		return true
	}
	t.Sync = ""
	t.from, t.Earlier, t.inRun = from, from > 0 && (asked < 0 || from <= asked), false
	t.tr.clear()
	t.tr.load(messages, from)
	if older.count > 0 {
		t.past, t.Earlier = older, older.more()
		t.tr.before(older.messages)
	}
	if partial != nil {
		t.Busy = true
		t.tr.apply(json.RawMessage(`{"type":"message_update","message":` + string(partial) + `}`))
	}
	t.cursor, t.Loaded, t.catchUp, t.rested = cursor, true, false, [2]string{}
	return true
}

func (t *tab) pastPage(session string, end int) ([]json.RawMessage, error) {
	var r struct {
		Messages []json.RawMessage `json:"messages"`
	}
	err := t.remote("events.subscribe", map[string]any{"session_id": session, "past": end}, &r)
	return r.Messages, err
}

// readPast reads a page more of what the compaction left out, over what already shows.
func (t *tab) readPast() {
	a := t.a
	a.mu.Lock()
	session, of, end := t.session, t.past.of, t.past.count-len(t.past.messages)
	t.past.wanted = false
	a.mu.Unlock()
	page, err := t.pastPage(session, end)
	a.mu.Lock()
	defer a.mu.Unlock()
	defer a.flush()
	t.Sync = ""
	if t.session != session || t.past.of != of || t.from != 0 || t.cursor == "" {
		return
	}
	if err != nil {
		t.past.count, t.Earlier = len(t.past.messages), false // the next snapshot says again how many there are
		return
	}
	t.past.messages = append(page, t.past.messages...)
	t.Earlier = t.past.more()
	t.tr.before(t.past.messages)
}

// readThread reads the thread's last messages from its machine, which keeps them (host.read);
// one about to wake is not said asleep.
func (t *tab) readThread(session string, waking bool) {
	var r struct {
		Messages []json.RawMessage `json:"messages"`
		From     int               `json:"from"`
	}
	err := t.remote("host.read", map[string]any{"session_id": session, "tail": tail}, &r)
	a := t.a
	a.mu.Lock()
	defer a.mu.Unlock()
	if t.session != session {
		return
	}
	t.threadRead = true
	if err == nil && (!t.running || t.gone) {
		if len(t.tr.items) == 0 || (len(r.Messages) > 0 && (r.From+len(r.Messages) > max(t.from, 0)+len(t.tr.items)-t.tr.past || r.From != t.from)) {
			t.tr.clear()
			t.tr.load(r.Messages, r.From)
			t.from = r.From
		}
		t.Loaded, t.rested = true, [2]string{}
		if !waking {
			t.Status = ended
		}
		a.flush()
	}
}

// events applies the events since the cursor and reports, as snapshot does, whether they came.
func (t *tab) events(waits bool) bool {
	a := t.a
	a.mu.Lock()
	session, cursor, catchUp := t.session, t.cursor, t.catchUp
	params := map[string]any{"session_id": session, "cursor": cursor}
	if waits && !catchUp && t.Sync == "" {
		params["wait"], params["state"] = true, t.pulse
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	t.cancelPoll = cancel
	a.mu.Unlock()
	defer cancel()
	var r struct {
		Events []struct{ Data json.RawMessage } `json:"events"`
		Cursor string                           `json:"cursor"`
		State  string                           `json:"state"`
	}
	err := a.remote(ctx, t.Peer, "events.subscribe", params, &r)
	a.mu.Lock()
	defer a.mu.Unlock()
	defer t.flush()
	t.cancelPoll = nil
	if session != t.session || cursor != t.cursor {
		return true
	}
	if err != nil {
		// Deliberate cancellation (from refresh/resume/earlier) loops immediately with 0ms wait.
		if errors.Is(ctx.Err(), context.Canceled) && a.ctx.Err() == nil {
			t.stale = true
			return true
		}
		code := mitosis.Code(err)
		t.Sync = "sync interrupted · retrying"
		if code == "cursor_expired" || code == "invalid_params" {
			t.cursor, t.Sync = "", "catching up…"
		}
		t.stale = true
		return code == "cursor_expired"
	}
	t.catchUp = false
	if catchUp && len(r.Events) == 0 {
		// Revision advanced elsewhere yet cursor returned no stream events: force a clean snapshot.
		t.cursor = ""
		return true
	}
	t.Sync = ""
	out := t.tr.out
	if len(r.Events) > 0 && t.Status == "sending…" {
		t.Status = ""
	}
	for _, e := range r.Events {
		var info struct {
			Type, Name, ErrorMessage string
			Aborted                  bool
		}
		if json.Unmarshal(e.Data, &info) == nil {
			switch info.Type {
			case "session_info_changed":
				if info.Name != "" {
					t.Title = info.Name
				}
			case "agent_start", "turn_start", "message_start", "message_update", "tool_execution_start", "tool_execution_update", "auto_retry_start", "compaction_start":
				t.Busy = true
				t.inRun = t.inRun || info.Type == "agent_start"
			case "compaction_end":
				if info.ErrorMessage == "" && !info.Aborted {
					t.from = -1 // it goes on with fewer messages, counted anew
				}
			case "agent_end":
				t.Busy, t.inRun = false, false
				t.ended = true
			}
		}
		t.tr.apply(e.Data)
	}
	t.cursor = cmp.Or(r.Cursor, t.cursor)
	if r.State != t.pulse {
		t.pulse, t.stale = r.State, true
	}
	// What streamed counts in the period it arrived in: events carry no time of their own.
	n := max(t.tr.out-out, 0)
	t.streamed.add(time.Now(), n)
	if n > 0 {
		a.tick()
	}
	return true
}

// listing is what Home shows of the conversation: the rows' order and faces change only when it
// does.
type listing struct {
	session, title, state, detail string
	latest, since                 int64
	busy                          bool
}

// flush sends what changed. Home holds every row, so a run's steps wait for one another there; how
// the conversation stands never does. Called with the lock held.
func (t *tab) flush() {
	a, is, step := t.a, t.listing(), t.listed
	step.detail, step.latest = is.detail, is.latest
	stepped := is != t.listed && is == step && is.state == "working" && !t.ended
	if stepped && !a.homeDue {
		a.homeDue = true
		time.AfterFunc(homePause, func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.homeDue = false; a.ctx.Err() == nil {
				a.flush()
			}
		})
	}
	a.flushWith(t.ended || is != t.listed && !stepped)
}

// homePause is how long Home gathers the steps of runs under way.
const homePause = 500 * time.Millisecond

func (t *tab) listing() listing {
	state, detail := t.standing()
	return listing{t.session, t.Title, state, detail, t.tr.latest, t.since(), t.Busy}
}

// standing is how the conversation stands, as a list shows it: asking with its question, working
// on a step, or at rest (failed, done or idle) after its last run.
func (t *tab) standing() (state, detail string) {
	switch {
	case t.Ask != nil:
		return "asking", t.Ask.Title
	case t.working():
		return "working", t.tr.step()
	case t.rested[0] != "":
		return t.rested[0], t.rested[1]
	}
	return t.tr.rest()
}

// working is whether a run is under way as the transcript drawn with it shows: a describe can say
// a run ended before the stream brings its answer.
func (t *tab) working() bool {
	return t.Busy || t.inRun && t.running && !t.gone
}

// since is when the run under way began, 0 at rest or when the transcript does not say.
func (t *tab) since() int64 {
	if !t.working() || !t.tr.going {
		return 0
	}
	return t.tr.since
}

// Queued is a message sent while a run was under way: a steer lands after the current step, a
// follow-up once the run ends.
type Queued struct {
	Text  string `json:"text"`
	Steer bool   `json:"steer,omitempty"`
}

// call runs a method on the Orb's session; its error, if any, becomes the tab's status. Not
// found is an Orb that ended over there (its machine retires those it started when their
// plugins change) before this side noticed. A call leaving the Orb on another session (a new or
// switched one) moves the tab there.
func (t *tab) call(method string, args any) {
	t.callOnce(method, args, false)
}

func (t *tab) callOnce(method string, args any, retried bool) {
	a := t.a
	a.mu.Lock()
	if t.info.Target.Session == "" {
		a.mu.Unlock()
		return
	}
	session := t.session
	startItems := len(t.tr.items)
	call := mitosis.AgentCall{SessionID: session, Method: method, OperationID: protocol.NewID(),
		Expected: mitosis.Expected{Generation: t.info.Generation, Revision: t.info.Target.Revision}, Args: mitosis.JSON(args)}
	a.mu.Unlock()
	var r struct {
		SessionID   string `json:"session_id"`
		OperationID string `json:"operation_id"`
		Status      string `json:"status"`
	}
	err := t.remote("agent.call", call, &r)
	if err != nil && !retried && mitosis.Code(err) == "stale_target" && method != "cancel" && method != "input.reply" {
		if t.describe() {
			t.callOnce(method, args, true)
			return
		}
	}
	a.mu.Lock()
	switch {
	case t.session != session:
		a.mu.Unlock()
		return
	case err != nil:
		t.Status = err.Error()
		if mitosis.Code(err) == "not_a_peer" {
			t.Status = a.launchError(err).Error()
		}
		if mitosis.Code(err) == "not_found" {
			t.gone, t.Status = true, ended
		}
		a.flush()
		a.mu.Unlock()
		return
	case r.SessionID != "" && r.SessionID != t.session:
		// The old session can disappear before session.new returns. Its failed
		// reopen and backoff say nothing about the runtime holding the new one.
		t.running, t.gone, t.threadRead, t.nextTry, t.Status = true, false, false, time.Time{}, ""
		t.session, t.cursor, t.from, t.Loaded, t.stale, t.streamed, t.inRun = r.SessionID, "", -1, false, true, output{}, false
		t.tr.clear()
		if t.cancelPoll != nil {
			t.cancelPoll()
		}
		t.wakeUp()
		a.flush()
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()
	// Async calls (prompt, steer, follow_up, session.model, etc.) return "accepted" before
	// preflight or dispatch runs; watch the receipt briefly so failures never leave the tab silent.
	if r.OperationID != "" && (r.Status == "accepted" || r.Status == "running") {
		go t.watchOp(method, args, cmp.Or(r.SessionID, session), r.OperationID, startItems, retried)
	}
}

func (t *tab) watchOp(method string, args any, session, opID string, startItems int, retried bool) {
	a := t.a
	waits := []time.Duration{120 * time.Millisecond, 200 * time.Millisecond, 350 * time.Millisecond, 600 * time.Millisecond, time.Second}
	deadline := time.Now().Add(15 * time.Second)
	for i := 0; time.Now().Before(deadline); i++ {
		wait := waits[min(i, len(waits)-1)]
		select {
		case <-a.ctx.Done():
			return
		case <-t.done:
			return
		case <-time.After(wait):
		}
		a.mu.Lock()
		sameSession := t.session == session
		progressed := len(t.tr.items) > startItems
		a.mu.Unlock()
		if !sameSession {
			return
		}
		// Once a prompt actually appends to the transcript (past PromptPreflight), engine events report any later errors.
		if method == "prompt" && progressed {
			return
		}
		var op struct {
			Status string          `json:"status"`
			Error  string          `json:"error"`
			Result json.RawMessage `json:"result"`
		}
		err := t.remote("operations.get", map[string]string{"session_id": session, "operation_id": opID}, &op)
		if err != nil {
			if code := mitosis.Code(err); code == "not_found" || code == "method_not_found" || code == "unauthorized" {
				return
			}
			continue
		}
		switch op.Status {
		case "accepted", "running":
			continue
		case "failed":
			if op.Error == "stale_target" && !retried && method != "cancel" && method != "input.reply" {
				if t.describe() {
					t.callOnce(method, args, true)
					return
				}
			}
			var detail struct {
				Message string `json:"message"`
			}
			_ = json.Unmarshal(op.Result, &detail)
			msg := strings.TrimSpace(detail.Message)
			if msg == "" {
				msg = opErrorMessage(method, op.Error)
			}
			a.mu.Lock()
			if t.session == session {
				t.Status = msg
				a.flush()
			}
			a.mu.Unlock()
			return
		default:
			a.mu.Lock()
			if t.session == session && t.Status == "sending…" {
				t.Status = ""
				a.flush()
			}
			a.mu.Unlock()
			return
		}
	}
}

func opErrorMessage(method, code string) string {
	switch code {
	case "busy":
		return "a turn is already running"
	case "stale_target":
		return "session changed — send again"
	case "unauthorized":
		return "this device does not allow that action"
	case "not_found":
		return "not found on that device"
	case "invalid_params":
		return "invalid request"
	}
	if method == "prompt" || method == "steer" || method == "follow_up" {
		return "could not send message — check model and provider credentials"
	}
	return fmt.Sprintf("%s failed (%s)", method, cmp.Or(code, "unavailable"))
}

// read is a read-only call on the Orb, answered at once.
func (t *tab) read(method string, args, result any) error {
	t.a.mu.Lock()
	session := t.session
	t.a.mu.Unlock()
	return t.remote("agent.call", mitosis.AgentCall{SessionID: session, Method: method, Args: mitosis.JSON(args)}, result)
}

func (t *tab) execution(args map[string]any) map[string]any {
	args["execution_id"] = t.info.Target.Execution
	return args
}

// invoking puts a skill invoked anywhere in a message before it, as the TUI does.
func (t *tab) invoking(text string) string {
	return exporthtml.SkillSubmission(text, func(name string) bool {
		return slices.ContainsFunc(t.Commands, func(c Command) bool { return c.Name == "skill:"+name })
	})
}

// prompt sends a message; while a turn runs it queues after it. Called with the lock held.
func (t *tab) prompt(text string) {
	t.tr.sent = append(t.tr.sent, text)
	t.wakeUp()
	switch {
	case t.gone || !t.running:
		go t.reopen(text)
	case t.info.Target.Session == "":
		t.queued, t.queuedFrom = text, ""
	case t.Busy:
		t.tr.waiting(text, false)
		args := t.execution(map[string]any{"text": t.invoking(text)})
		go t.call("follow_up", args)
	default:
		t.Status = "sending…"
		args := map[string]string{"text": t.invoking(text)}
		go func() {
			t.call("prompt", args)
			t.a.mu.Lock()
			gone := t.gone
			t.a.mu.Unlock()
			if gone {
				t.reopen(text)
			}
		}()
	}
}

// reopen follows the Orb that has the thread open over there (a restored tab's, or another since
// this one's ended), or has its machine start Orb on it: a machine may not let this app start one.
func (t *tab) reopen(text string) {
	a := t.a
	a.mu.Lock()
	if text != "" {
		t.queued, t.queuedFrom = text, ""
	}
	// Being reopened, or its machine not read yet (just after a restart): the next step tries again.
	m := a.machine(t.Peer)
	if t.reopening || m == nil || text == "" && t.running && !t.gone {
		a.mu.Unlock()
		return
	}
	t.reopening, t.Status = true, "opening the thread…"
	session := t.session
	a.flush()
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
	err := a.launchError(a.remote(ctx, t.Peer, "agent.call", mitosis.AgentCall{SessionID: session, Method: "inspect"}, nil))
	cancel()
	a.mu.Lock()
	defer a.mu.Unlock()
	t.reopening = false
	if t.session != session {
		return
	}
	t.Status = ""
	if err != nil {
		t.Status, t.nextTry = err.Error(), time.Now().Add(30*time.Second)
	} else {
		// Keep existing cached rows visible while re-subscribing from tail on the woke Orb.
		t.running, t.gone, t.cursor, t.from, t.stale = true, false, "", -1, true
		t.wakeUp()
	}
	a.flush()
}

// answer replies to the open interrupt with a choice or a line, and with Multi the choices
// ticked; nil dismisses it.
func (t *tab) answer(value *string, ticked ...string) {
	ask := t.Ask
	if ask == nil {
		return
	}
	t.Ask = nil
	reply := ""
	switch {
	case t.questions == nil && value != nil:
		reply = *value
	case t.questions != nil && value == nil:
		reply = `{"cancelled":true}`
	case t.questions != nil:
		q := t.questions[len(t.answers)]
		answer, selected := map[string]any{"id": q.ID}, []string{}
		for _, v := range append(ticked, *value) {
			if slices.ContainsFunc(q.Options, func(o struct{ Label string }) bool { return o.Label == v }) {
				selected = append(selected, v)
			} else if v != "" {
				answer["custom"] = v
			}
		}
		answer["selected"] = selected
		if t.answers = append(t.answers, answer); len(t.answers) < len(t.questions) {
			t.Ask = t.question()
			return
		}
		reply = string(mitosis.JSON(map[string]any{"answers": t.answers}))
	}
	args := t.execution(map[string]any{"id": ask.ID, "value": reply})
	go t.call("input.reply", args)
}

// useModel switches the model; the Orb picks and clamps the target model's thinking level, so
// switching away from a model with an exclusive level (e.g. max) is never rejected.
func (t *tab) useModel(id string) {
	provider, model, _ := strings.Cut(id, "/")
	go t.call("session.model", map[string]any{"provider": provider, "model": model})
}

func (t *tab) useThinking(level string) {
	t.Thinking = level
	if strings.Contains(t.Model, "/") {
		provider, model, _ := strings.Cut(t.Model, "/")
		go t.call("session.model", map[string]any{"provider": provider, "model": model, "thinking": level})
	}
}

// described waits a few seconds for the Orb to describe its session: it takes calls once it has,
// so a call right after a launch waits for that. Called without the lock.
func (t *tab) described() bool {
	for range 40 {
		t.a.mu.Lock()
		ready := t.info.Target.Session != ""
		t.a.mu.Unlock()
		if ready {
			return true
		}
		time.Sleep(250 * time.Millisecond)
	}
	return false
}

// rename names the conversation.
func (t *tab) rename(name string) {
	t.Title = name
	go func() {
		if t.described() {
			t.call("session.name", map[string]string{"name": name})
		}
	}()
}

// earlier shows a hundred more of the older messages, on past the last compaction.
func (t *tab) earlier() {
	t.Sync = "loading earlier messages…"
	if t.from == 0 && t.past.more() {
		t.past.wanted = true
	} else {
		t.from, t.cursor = max(0, t.from-100), ""
	}
	if t.cancelPoll != nil {
		t.cancelPoll()
	}
	t.wakeUp()
}

// render sends the app what changed in the conversation: the rows from the first that differs.
// Rows showing only items unchanged since the last render keep their encoding, so a streamed
// token costs the rows of its message, not the conversation's. Called with the lock held, for
// tabs a screen shows or that follow off screen.
func (t *tab) render() {
	items := t.tr.items
	from := 0
	for from < len(items) && from < len(t.drawn) && items[from] == t.drawn[from] && items[from].face() == items[from].drawn {
		from++
	}
	if from == len(items) && from == len(t.drawn) && (from > 0 || len(t.rows) == 0) {
		return
	}
	rows, last := t.tr.rows()
	k := 0
	for k < len(rows) && k < len(t.rows) && last[k] < from {
		k++
	}
	tail := make([]json.RawMessage, 0, len(rows)-k)
	for _, r := range rows[k:] {
		tail = append(tail, mitosis.JSON(r))
	}
	at := 0
	for at < len(tail) && k+at < len(t.rows) && string(tail[at]) == string(t.rows[k+at]) {
		at++
	}
	unchanged := at == len(tail) && k+at == len(t.rows)
	t.rows = append(t.rows[:k], tail...)
	for _, it := range items[from:] {
		it.drawn = it.face()
	}
	t.drawn = append(t.drawn[:0], items...)
	if !unchanged {
		t.a.o.Emit(map[string]any{"t": "rows", "tab": t.ID, "at": k + at, "rows": tail[at:]})
	}
}

var slotANSI = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// dropAppSlot filters out terminal-only status marks (such as mitosis's lone "○"/"●"
// footer dot and provider-usage quota already rendered in the strip) so apps never
// display stray glyphs above the prompt box.
func dropAppSlot(s Slot) bool {
	if s.Key == "status:provider-usage" || s.Key == "status:mitosis" {
		return true
	}
	plain := slotANSI.ReplaceAllString(strings.Join(s.Lines, ""), "")
	return !strings.ContainsFunc(plain, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
}
