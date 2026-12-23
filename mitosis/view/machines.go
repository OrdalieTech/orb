package view

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/agent/exchange"
	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/mitosis/protocol"
)

// Machine is a device on Mitosis, this one first, as Home, the pickers and the Mitosis screen show it.
type Machine struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Self      bool      `json:"self,omitempty"`
	Connected bool      `json:"connected,omitempty"`
	Reading   bool      `json:"reading,omitempty"` // initial read or explicit refresh in flight
	Stale     bool      `json:"stale,omitempty"`   // last catalog read failed
	Version   string    `json:"version,omitempty"`
	Launch    bool      `json:"launch,omitempty"`   // it lets this app start Orb there
	Outdated  bool      `json:"outdated,omitempty"` // in this app's sync group, but its Orb predates group access
	Hue       int       `json:"hue,omitempty"`      // 1 to 8 for a peer (or pinned self), its own while hues last; 0 for default this machine
	Running   []Running `json:"running,omitempty"`
	Folders   []Folder  `json:"folders,omitempty"`
	// Plans is each provider's plan windows on this machine, as its conversations read them last:
	// what a composer shows for a model of that provider, never another provider's.
	Plans map[string]Usage `json:"plans,omitempty"`
	// Spend is what its conversations of the last 7 days cost, by provider: what a composer shows
	// for a provider without plan windows, one paid by API key.
	Spend *Spend `json:"spend,omitempty"`
}

// Spend is a machine's cost over a window, by provider, in US dollars: each message priced as its
// provider billed it, else at the catalog's list prices.
type Spend struct {
	Since     int64              `json:"since"` // ms
	At        int64              `json:"at"`    // ms, when it was read
	Providers map[string]float64 `json:"providers"`
}

// Running is a conversation an Orb runs on a machine, labelled for a picker; Instance is its
// session, the address a picker opens.
type Running struct {
	Instance string `json:"instance"`
	Label    string `json:"label"`
	Busy     bool   `json:"busy,omitempty"`
}

// Folder is where some of a machine's threads live, most recently worked in first.
type Folder struct {
	CWD      string `json:"cwd"`
	Threads  int    `json:"threads"`
	Modified int64  `json:"modified"`
	Live     bool   `json:"live,omitempty"`
}

// Entry is a row of Home: a thread, or an Orb whose thread is not stored yet, on some machine.
// Home lists them in one list, whatever machine they are on, by what a person sees happen: a
// working one by when its run began, the others by their latest activity (a message, a question,
// a finish). Steps streaming into a run never move it, so a list of busy agents holds still.
type Entry struct {
	Key       string `json:"key"`
	Title     string `json:"title"`
	Machine   string `json:"machine"`
	Where     string `json:"where"`         // the machine's name
	Hue       int    `json:"hue,omitempty"` // the machine's, as Machine.Hue
	CWD       string `json:"cwd,omitempty"`
	Folder    string `json:"folder,omitempty"`   // the last element of CWD
	Modified  int64  `json:"modified"`           // its latest activity, Unix ms; 0 when none is known
	State     string `json:"state"`              // asking · working · failed · done · idle (at rest, how its last run ended unknown)
	Since     int64  `json:"since,omitempty"`    // while working, when its run began, Unix ms; absent when unknown
	Detail    string `json:"detail,omitempty"`   // its question, its step, its error or its last answer's first line, as the view knows it
	Live      bool   `json:"live,omitempty"`     // a run is under way, asking or not
	Asks      bool   `json:"asks,omitempty"`     // a question waits for an answer
	Unread    int    `json:"unread,omitempty"`   // answers that finished out of sight since it last showed, loaded or not
	Tab       string `json:"tab,omitempty"`      // its tab's id, while the view keeps it loaded
	Unstored  bool   `json:"unstored,omitempty"` // its Orb has not stored the thread yet
	Deletable bool   `json:"deletable,omitempty"`
	// The conversation that started this one, read from its first message when another agent
	// sent it; absent for a conversation a person started.
	From *Origin `json:"from,omitempty"`
}

// Origin names the conversation that started another: its entry key when the sender gave its
// conversation, and who it is as the exchange says it ("MacBook Pro · Better-orb").
type Origin struct {
	Key string `json:"key,omitempty"`
	Who string `json:"who"`
}

// origin reads a thread's first message: an agent's envelope makes it a started conversation.
func origin(first string) *Origin {
	ex, ok := exchange.ParseIncoming(first)
	if !ok {
		return nil
	}
	o := &Origin{Who: ex.Who}
	if ex.Peer != "" && ex.Session != "" {
		o.Key = "t:" + ex.Peer + "|" + ex.Session
	}
	return o
}

// untitled names a thread its Orb has not named: the first line of what was asked (an agent's
// message without its envelope), else its folder.
func untitled(first, cwd string) string {
	if ex, ok := exchange.ParseIncoming(first); ok {
		first = ex.Text
	}
	return cmp.Or(headline(invocation(first), 200), path.Base(cwd))
}

type machine struct {
	id, host, version, state         string
	instances                        []instance // the conversations its Orbs run
	threads                          []thread
	threadsDigest                    string    // valid only for a complete, single-page catalog
	threadsAt                        time.Time // zero during a read queues one more pass
	loading, stale                   bool
	launch, fetching, read, loadDone bool      // read: its running Orbs were read; loadDone: host.sessions answered or refused
	member, outdated                 bool      // in this app's sync group; outdated: a member refusing it all the same
	retryAt                          time.Time // backoff for offline/unreachable machines on background refresh
	spend                            *Spend    // host.spend's last answer; nil before it, or from an Orb without it
	spendAt                          time.Time // when host.spend was last asked
	spending                         bool
}

type instance struct {
	title, cwd, session string
	busy, asks          bool
	// Seen from here, Unix ms: when it appeared after its machine was first read, when its state
	// last changed, and when it last began a run; 0 when not seen happening.
	seen, at, since int64
}

type thread struct {
	id, title, cwd string
	modified       int64
	messages       int     // as its machine counts them, every branch and compaction included
	from           *Origin // the conversation whose agent started it
}

func (a *App) machine(id string) *machine {
	for _, m := range a.machines {
		if m.id == id {
			return m
		}
	}
	return nil
}

// name is what a machine calls itself (host.sessions): peers have no names on the wire.
func (a *App) name(m *machine) string {
	if m.id == a.self {
		return a.o.Name
	}
	if n := a.names[m.id]; n != "" {
		return n
	}
	if m.host != "" && m.host != "localhost" {
		return m.host
	}
	return clip(m.id[strings.LastIndex(m.id, ":")+1:], 6)
}

// nameMachine names a peer on this machine, over what it calls itself; "" gives it back its own.
// Called with the lock held.
func (a *App) nameMachine(id, name string) {
	if a.names == nil {
		a.names = map[string]string{}
	}
	if name == "" {
		delete(a.names, id)
	} else {
		a.names[id] = name
	}
	if a.o.SaveNames != nil {
		a.o.SaveNames(mitosis.JSON(a.names))
	}
}

// HueCount is the number of distinct hardware channel hues assigned to machines.
const HueCount = 8

// hueMachine pins a machine's channel hue (1..HueCount); 0 or out of range restores auto assignment.
// Called with the lock held.
func (a *App) hueMachine(id string, hue int) {
	if a.hues == nil {
		a.hues = map[string]int{}
	}
	if hue < 1 || hue > HueCount {
		delete(a.hues, id)
	} else {
		a.hues[id] = hue
	}
	if a.o.SaveHues != nil {
		a.o.SaveHues(mitosis.JSON(a.hues))
	}
}

func (a *App) wakeMachines() {
	select {
	case a.refreshNow <- struct{}{}:
	default:
	}
}

// keepMachines reads the machines on Mitosis: often while the app shows, parked while hidden.
func (a *App) keepMachines() {
	for first := true; ; first = false {
		a.mu.Lock()
		vis := a.visible
		a.mu.Unlock()
		if vis || first {
			a.refresh(first)
		}
		a.mu.Lock()
		vis = a.visible
		if !vis {
			a.mu.Unlock()
			select {
			case <-a.ctx.Done():
				return
			case <-a.refreshNow:
			}
			continue
		}
		watchingTab := slices.ContainsFunc(a.tabs, func(t *tab) bool { return t.watched })
		wait := 5 * time.Second
		switch {
		case watchingTab:
			wait = 12 * time.Second
		case len(a.machines) < 2:
			wait = 4 * time.Second
		}
		a.mu.Unlock()
		select {
		case <-a.ctx.Done():
			return
		case <-a.refreshNow:
		case <-time.After(wait):
		}
	}
}

// refresh publishes the machines at once; their Orbs and threads follow as each answers, so a
// slow or unreachable one never holds the others up. Only a shown app reads them, and the first
// time: an app starting has Home ready as it shows.
func (a *App) refresh(first bool) {
	var s struct {
		PeerID  string               `json:"peer_id"`
		Peers   []string             `json:"peers"`
		States  map[string]string    `json:"peer_states"`
		Names   map[string]string    `json:"peer_names"`
		Group   string               `json:"group_id"`
		Scopes  map[string][]string  `json:"scopes"`
		Pending []mitosis.Invitation `json:"pending"`
	}
	ctx, cancel := context.WithTimeout(a.ctx, 25*time.Second)
	defer cancel()
	err := a.o.Call(ctx, "status", struct{}{}, &s)
	a.mu.Lock()
	defer a.mu.Unlock()
	defer a.flush()
	if a.up = err == nil; err != nil {
		return
	}
	a.self = s.PeerID
	var next []*machine
	for _, id := range append([]string{s.PeerID}, s.Peers...) {
		state := cmp.Or(s.States[id], "disconnected")
		if id == s.PeerID {
			state = "connected"
		}
		// A forgotten peer leaves this app's view.
		if state == "blocked" || slices.ContainsFunc(next, func(m *machine) bool { return m.id == id }) {
			continue
		}
		m := a.machine(id)
		if m == nil {
			m = &machine{id: id}
		}
		m.member = s.Group != "" && slices.Contains(s.Scopes[s.Group], id)
		if m.host == "" && s.Names[id] != "" {
			m.host = s.Names[id]
		}
		if state == "connected" {
			m.retryAt = time.Time{}
		}
		if state == "connected" && m.state != "connected" && id != s.PeerID {
			m.threadsAt, m.loadDone = time.Time{}, false
			for _, t := range a.tabs {
				if t.Peer == id && (t.watched || t.follows) && !t.Online {
					t.refresh()
				}
			}
		}
		m.state = state
		next = append(next, m)
	}
	a.machines = next
	a.claim = nil
	for _, inv := range s.Pending {
		if inv.Claimant != "" && inv.Status == "pending" {
			a.claim = &Claim{Invitation: inv.ID, Claimant: inv.Claimant}
			break
		}
	}
	// An invitation used or expired is no longer pending.
	if a.invitation != nil && !slices.ContainsFunc(s.Pending, func(inv mitosis.Invitation) bool {
		return inv.ID == a.invitation.id && inv.Status == "pending" && inv.Claimant == ""
	}) {
		a.invitation = nil
	}
	if !a.visible && !first {
		return
	}
	now := time.Now()
	for _, m := range a.machines {
		if !m.fetching && (m.state == "connected" || !now.Before(m.retryAt)) {
			m.fetching = true
			go a.fetch(m)
		}
		if m.state == "connected" && now.Sub(m.threadsAt) >= time.Minute {
			a.readCatalog(m)
		}
	}
}

// fetch reads the conversations a machine's Orbs run (agent.describe), and its name when a peer
// was not named yet.
func (a *App) fetch(m *machine) {
	ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
	defer cancel()
	peer, name := m.id, ""
	var found []instance
	var err error
	defer func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.machine(peer) == m {
			m.fetching = false
			if err == nil {
				wasUp := m.state == "connected"
				observe(m.instances, found, m.read, time.Now().UnixMilli())
				m.instances, m.read, m.retryAt = found, true, time.Time{}
				for key := range a.archived {
					if peer, session, _ := strings.Cut(key, "|"); peer == m.id && !a.holds(m, session) {
						delete(a.archived, key) // nothing holds it any more: the catalog alone speaks for it
					}
				}
				if len(found) > 0 || peer != a.self {
					m.state = "connected"
				}
				if m.host == "" {
					m.host = name
				}
				if !wasUp && peer != a.self {
					a.readCatalog(m)
				}
			} else if m.state != "connected" {
				m.retryAt = time.Now().Add(30 * time.Second)
			}
		}
		a.flush()
	}()
	cursor := ""
	for range 32 {
		var page struct {
			Items        []mitosis.Conversation
			Cursor, Name string
		}
		if err = a.remote(ctx, peer, "agent.describe", map[string]string{"cursor": cursor}, &page); err != nil {
			return
		}
		name = cmp.Or(page.Name, name)
		for _, c := range page.Items {
			found = append(found, instance{title: c.Title, cwd: c.CWD, session: c.SessionID, busy: c.State == "running", asks: c.State == "asking", since: c.Since})
		}
		if cursor = page.Cursor; cursor == "" {
			break
		}
	}
}

// observe dates what changed in a machine's conversations between two reads, read at now: one
// that appeared once the machine was read before, a state that changed, a run that began. A
// first read dates nothing, having seen nothing happen, except a run whose machine says when it
// began (found with since set): that is believed over what was seen, on any read.
func observe(was, found []instance, read bool, now int64) {
	for i := range found {
		f := &found[i]
		// A start from a machine whose clock runs ahead is no later than the read that saw it.
		told := min(f.since, now)
		f.since = 0
		if at := slices.IndexFunc(was, func(w instance) bool { return w.session == f.session }); at >= 0 {
			w := was[at]
			f.seen, f.at, f.since = w.seen, w.at, w.since
			if f.busy != w.busy || f.asks != w.asks {
				f.at = now
			}
			// A question belongs to the run that asks it.
			switch active := f.busy || f.asks; {
			case !active:
				f.since = 0
			case !w.busy && !w.asks:
				f.since = now
			}
		} else if read {
			f.seen = now
			if f.busy || f.asks {
				f.at, f.since = now, now
			}
		}
		if told > 0 && (f.busy || f.asks) {
			f.since, f.at = told, max(f.at, told)
		}
	}
}

// holds is whether one of m's Orbs or a tab here has session, which its catalog may not list. Until
// its Orbs are first read, any may.
func (a *App) holds(m *machine, session string) bool {
	return !m.read || a.threadTab(m.id, session) != nil || slices.ContainsFunc(m.instances, func(i instance) bool { return i.session == session })
}

// markArchived remembers that session is archived, not new, for as long as something holds it.
func (a *App) markArchived(m *machine, session string) {
	if !a.holds(m, session) {
		return
	}
	if a.archived == nil {
		a.archived = map[string]bool{}
	}
	a.archived[m.id+"|"+session] = true
}

// readCatalog runs under a.mu. An invalidation during pagination supersedes the whole read.
func (a *App) readCatalog(m *machine) {
	if m.loading {
		m.threadsAt = time.Time{}
		return
	}
	m.loading, m.threadsAt = true, time.Now()
	go a.loadThreads(m, m.threadsDigest)
}

func (a *App) loadThreads(m *machine, prevDigest string) {
	ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
	defer cancel()
	peer := m.id
	var found []thread
	var host, version, newDigest string
	var unchanged bool
	cursor := ""
	var err error
	for range 32 {
		params := map[string]string{"cursor": cursor}
		if cursor == "" && prevDigest != "" {
			params["digest"] = prevDigest
		}
		var page struct {
			Host, Version, Cursor, Digest string
			Unchanged                     bool
			Items                         []struct {
				ID       string `json:"session_id"`
				Name     string
				CWD      string
				First    string
				Modified int64
				Messages int
			}
		}
		if err = a.remote(ctx, peer, "host.sessions", params, &page); err != nil {
			break
		}
		// Every page gives the digest of the whole list; a list that changed while it was read has none.
		if cursor == "" {
			newDigest = page.Digest
		} else if page.Digest != newDigest {
			newDigest = ""
		}
		if unchanged = page.Unchanged; unchanged {
			break
		}
		host, version = page.Host, page.Version
		for _, it := range page.Items {
			title := it.Name
			if title == "" || title == "null" {
				title = untitled(it.First, it.CWD)
			}
			found = append(found, thread{id: it.ID, title: title, cwd: it.CWD, modified: it.Modified, messages: it.Messages, from: origin(it.First)})
		}
		if cursor = page.Cursor; cursor == "" {
			break
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.machine(peer) != m {
		return
	}
	m.loading = false
	if m.threadsAt.IsZero() && a.ctx.Err() == nil {
		if m.state == "connected" {
			a.readCatalog(m)
		}
		return
	}
	m.stale = false
	switch {
	case err == nil && unchanged:
		m.threadsDigest, m.launch, m.loadDone, m.outdated, m.retryAt = newDigest, true, true, false, time.Time{}
	case err == nil:
		// Archived or brought back from another device, what is held here follows.
		for _, th := range found {
			delete(a.archived, peer+"|"+th.id)
		}
		known := slices.Clone(m.threads)
		for _, t := range a.tabs {
			if t.Peer == peer && t.restored {
				known, t.restored = append(known, thread{id: t.session}), false
			}
		}
		for _, th := range known {
			if cursor == "" && !slices.ContainsFunc(found, func(f thread) bool { return f.id == th.id }) {
				a.markArchived(m, th.id)
			}
		}
		m.threads, m.threadsDigest, m.launch, m.version, m.loadDone, m.outdated, m.retryAt = found, newDigest, true, version, true, false, time.Time{}
		if peer != a.self {
			m.state = "connected"
			if host != "" {
				m.host = host
			}
		}
	case mitosis.Code(err) == "unauthorized", mitosis.Code(err) == "method_not_found":
		// A member of the group lets every other one in, unless its Orb predates that (0.25).
		m.threads, m.threadsDigest, m.launch, m.loadDone, m.outdated, m.retryAt = nil, "", false, true, m.member, time.Time{}
	default:
		m.stale, m.loadDone = true, true
		if m.state != "connected" {
			m.retryAt = time.Now().Add(30 * time.Second)
		}
	}
	if err == nil && a.visible && !m.spending && time.Since(m.spendAt) > spendEvery {
		m.spending, m.spendAt = true, time.Now()
		go a.loadSpend(m)
	}
	a.flush()
}

// spendEvery is how often a machine's spend is read while the app shows; the machine keeps it as long.
const spendEvery = 10 * time.Minute

// loadSpend reads what a machine's conversations of the last 7 days cost, by provider.
func (a *App) loadSpend(m *machine) {
	ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
	defer cancel()
	var s Spend
	err := a.remote(ctx, m.id, "host.spend", struct{}{}, &s)
	a.mu.Lock()
	defer a.mu.Unlock()
	m.spending = false
	if err != nil {
		return // an Orb without host.spend, or unreachable: asked again in ten minutes
	}
	if s.Providers == nil {
		s.Providers = map[string]float64{}
	}
	m.spend = &s
	a.flush()
}

// machinesState is the machines and Home as the app draws them.
func (a *App) machinesState() ([]Machine, []Entry) {
	machines, home := []Machine{}, []Entry{}
	hues := hues(a.machines, a.self, a.hues)
	for _, m := range a.machines {
		name := a.name(m)
		out := Machine{ID: m.id, Name: name, Self: m.id == a.self, Connected: m.state == "connected", Reading: m.loading && !m.loadDone, Stale: m.stale, Version: m.version, Launch: m.launch, Outdated: m.outdated, Hue: hues[m.id], Spend: m.spend}
		for _, t := range a.tabs {
			provider, _, ok := strings.Cut(t.Model, "/")
			if !ok || t.Usage == nil || len(t.Usage.Windows) == 0 || cmp.Or(t.Peer, a.self) != m.id {
				continue
			}
			if out.Plans == nil {
				out.Plans = map[string]Usage{}
			}
			if was, ok := out.Plans[provider]; !ok || t.Usage.At > was.At {
				out.Plans[provider] = *t.Usage
			}
		}
		for _, i := range m.instances {
			what := cmp.Or(a.tabTitle(m.id, i.session), i.title)
			for _, th := range m.threads {
				if what == "" && th.id == i.session {
					what = th.title
				}
			}
			label := strings.Join(slices.DeleteFunc([]string{name, base(i.cwd), cmp.Or(what, "new thread")}, func(s string) bool { return s == "" }), " · ")
			// Two Orbs may share a folder: the labels stay distinct.
			for slices.ContainsFunc(out.Running, func(r Running) bool { return r.Label == label }) {
				label += " ·"
			}
			out.Running = append(out.Running, Running{Instance: i.session, Label: label, Busy: i.busy})
		}
		for _, th := range m.threads {
			at := slices.IndexFunc(out.Folders, func(f Folder) bool { return f.CWD == th.cwd })
			if at < 0 {
				out.Folders, at = append(out.Folders, Folder{CWD: th.cwd}), len(out.Folders)
			}
			f := &out.Folders[at]
			f.Threads, f.Modified = f.Threads+1, max(f.Modified, th.modified)
			f.Live = f.Live || slices.ContainsFunc(m.instances, func(i instance) bool { return i.cwd == th.cwd && i.busy })
		}
		slices.SortStableFunc(out.Folders, func(x, y Folder) int { return cmp.Compare(y.Modified, x.Modified) })
		machines = append(machines, out)
		for k := range m.threads {
			th := &m.threads[k]
			at := slices.IndexFunc(m.instances, func(i instance) bool { return i.session == th.id })
			e := Entry{Key: "t:" + m.id + "|" + th.id, Title: th.title, CWD: th.cwd, Modified: th.modified, Deletable: m.id == a.self && at < 0, From: th.from}
			var i *instance
			if at >= 0 {
				i = &m.instances[at]
			}
			a.entry(&e, m, name, hues[m.id], th.id, i, th)
			home = append(home, e)
		}
		for at, i := range m.instances {
			if slices.ContainsFunc(m.threads, func(th thread) bool { return th.id == i.session }) {
				continue
			}
			// One archived from here is stored, not new: it stays off Home while its Orb holds it,
			// unless it asks.
			if !i.asks && a.archived[m.id+"|"+i.session] {
				continue
			}
			// Not stored yet, it has no message to date it: only appearing, or running, does.
			e := Entry{Key: "i:" + i.session, Title: cmp.Or(a.tabTitle(m.id, i.session), i.title, base(i.cwd), "new thread"), CWD: i.cwd, Modified: i.seen, Unstored: true}
			a.entry(&e, m, name, hues[m.id], i.session, &m.instances[at], nil)
			home = append(home, e)
		}
	}
	slices.SortStableFunc(home, func(x, y Entry) int {
		// Working rows lead, newest run first: they are active now, and their steps never make
		// them trade places. The rest follow by latest activity.
		if xw, yw := x.Since > 0, y.Since > 0; xw != yw {
			if xw {
				return -1
			}
			return 1
		}
		return cmp.Compare(y.placed(), x.placed())
	})
	return machines, home
}

// placed is when a row last moved in Home: when its run began while it works, else its latest
// activity.
func (e Entry) placed() int64 {
	if e.Since > 0 {
		return e.Since
	}
	return e.Modified
}

// entry fills in a row of Home from what its machine's Orb runs and, better, from its tab while
// it is loaded, or what the view kept of it once unloaded: where it is, how it stands, what it
// left unread and when it was last active. th is its stored thread, nil when not stored yet.
func (a *App) entry(e *Entry, m *machine, name string, hue int, session string, i *instance, th *thread) {
	e.Machine, e.Where, e.Hue, e.Folder, e.State = m.id, name, hue, base(e.CWD), "idle"
	if i != nil {
		e.Modified, e.Live, e.Asks, e.Since = max(e.Modified, i.at), i.busy, i.asks, i.since
		switch {
		case i.asks:
			e.State = "asking"
		case i.busy:
			e.State = "working"
		}
	}
	if t := a.threadTab(m.id, session); t != nil {
		e.Tab, e.Live, e.Asks, e.Unread = t.ID, t.Busy, t.Ask != nil, t.Unread
		e.State, e.Detail = t.standing()
		e.Modified, e.Since = max(e.Modified, t.tr.latest), cmp.Or(t.since(), e.Since)
	} else if u, ok := a.unloaded[m.id+"|"+session]; ok {
		e.Unread, e.Modified = u.unread, max(e.Modified, u.latest)
		if e.State == "idle" && u.state != "" && !u.newer(th) {
			e.State, e.Detail = u.state, u.detail
		}
	}
	if e.State != "working" {
		e.Since = 0
	}
}

// hues gives each machine a distinct hue from 1..HueCount: user-pinned hues are reserved first so
// auto-assigned peers never collide with them, and unpinned peers take their hashed hue or the
// next free one in id order so each keeps its color as others come and go.
func hues(machines []*machine, self string, custom map[string]int) map[string]int {
	const n = HueCount
	out, taken := map[string]int{}, map[int]bool{}
	ids := []string{}
	for _, m := range machines {
		if h := custom[m.id]; h >= 1 && h <= n {
			out[m.id], taken[h] = h, true
			continue
		}
		if m.id != self {
			ids = append(ids, m.id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		h := fnv.New32a()
		_, _ = h.Write([]byte(id))
		hue := 1 + int(h.Sum32()%n)
		for i := 0; i < n && taken[hue]; i++ {
			hue = hue%n + 1
		}
		out[id], taken[hue] = hue, true
	}
	return out
}

// base is a folder's last element, on any machine's paths ("C:\src\orb" is "orb").
func base(dir string) string {
	if dir == "" {
		return ""
	}
	return path.Base(strings.ReplaceAll(dir, `\`, "/"))
}

func (a *App) threadTab(peer, session string) *tab {
	for _, t := range a.tabs {
		if t.Peer == peer && t.session == session {
			return t
		}
	}
	return nil
}

// thread is a machine's stored thread, nil when the machine does not list it.
func (a *App) thread(peer, session string) *thread {
	if m := a.machine(peer); m != nil {
		for k := range m.threads {
			if m.threads[k].id == session {
				return &m.threads[k]
			}
		}
	}
	return nil
}

func (a *App) tabTitle(peer, session string) string {
	if t := a.threadTab(peer, session); t != nil {
		return t.Title
	}
	return ""
}

// launch starts Orb on a machine, in a folder (the home folder when none) on a new thread, and
// returns the thread as soon as its Orb is on Mitosis.
func (a *App) launch(peer, cwd string) (string, error) {
	var r struct {
		ID string `json:"session_id"`
	}
	ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
	defer cancel()
	err := a.launchError(a.remote(ctx, peer, "host.launch", map[string]string{"cwd": cmp.Or(cwd, "~")}, &r))
	return r.ID, err
}

// launchError says why a machine did not start Orb on a thread or in a folder.
func (a *App) launchError(err error) error {
	switch mitosis.Code(err) {
	case "":
		return nil
	case "unauthorized":
		return fmt.Errorf("this device does not let %s start Orb · on it, run  orb mitosis trust %s", a.o.Name, a.self)
	case "not_found":
		return errors.New("no such folder or thread there")
	case "not_a_peer":
		return errors.New("this device is no longer in a sync group with that machine, nor paired with it")
	case "resource_exhausted":
		return errors.New("every Orb that machine can start is in the middle of a turn · try again when one finishes")
	case "busy":
		return errors.New("the Orb that has this thread open there is too old to share it · restart that Orb to open it here")
	}
	return err
}

// open loads a row of Home or a picker ("t:<machine>|<thread>", "i:<thread>" for one an Orb runs)
// as the conversation seen last: its tab if loaded, the Orb that has it open, or the thread as its
// machine keeps it while an Orb starts on it (tab.step), so opening never waits for that Orb.
func (a *App) open(key string) (any, error) {
	kind, rest, _ := strings.Cut(key, ":")
	a.mu.Lock()
	var peer, session string
	running := false
	switch kind {
	case "i":
		session = rest
		for _, m := range a.machines {
			if slices.ContainsFunc(m.instances, func(i instance) bool { return i.session == rest }) {
				peer, running = m.id, true
			}
		}
	case "t":
		peer, session, _ = strings.Cut(rest, "|")
		if m := a.machine(peer); m != nil {
			running = slices.ContainsFunc(m.instances, func(i instance) bool { return i.session == session })
		}
	}
	m := a.machine(peer)
	t := a.threadTab(peer, session)
	if t == nil && m != nil && session != "" {
		t = a.load(m, session, running)
	}
	if t != nil {
		t.seen = time.Now()
		a.balance()
		a.flush()
	}
	a.mu.Unlock()
	if t == nil {
		return nil, errors.New("nothing to open there")
	}
	return map[string]string{"tab": t.ID}, nil
}

// load loads a conversation of m, one an Orb runs there or not, titled from the start, as start
// does, so it never shows its folder's name meanwhile. Called with the lock held.
func (a *App) load(m *machine, session string, running bool) *tab {
	t := a.newTab(m.id, a.name(m), session, running)
	for _, i := range m.instances {
		if i.session == session {
			t.Title, t.Busy = i.title, i.busy
		}
	}
	for _, th := range m.threads {
		if th.id == session && t.Title == "" {
			t.Title = th.title
		}
	}
	return t
}

// start starts Orb on a machine, in a folder, opens it in a tab and sends [text]
// once it is ready; Launching says how it goes.
func (a *App) start(peer, cwd, text string) (any, error) {
	a.mu.Lock()
	m := a.machine(peer)
	if m == nil {
		a.mu.Unlock()
		return nil, errors.New("no such machine")
	}
	where := a.name(m)
	a.launching = "starting Orb on " + where + "…"
	a.flush()
	a.mu.Unlock()
	session, err := a.launch(peer, cwd)
	a.mu.Lock()
	defer a.mu.Unlock()
	defer a.flush()
	if err != nil {
		a.launching = err.Error()
		return nil, err
	}
	a.launching = ""
	t := a.newTab(peer, where, session, true)
	t.seen = time.Now() // the app shows it next: it stays loaded until then
	// Titled from the start, so it never shows its folder's name while its Orb describes itself.
	t.Title = headline(text, 48)
	if text != "" {
		t.prompt(text)
	}
	a.balance()
	return map[string]string{"tab": t.ID}, nil
}

// sendHome is a message typed on Home: a command, or a new conversation on this machine.
func (a *App) sendHome(text string) (any, error) {
	name, arg, _ := strings.Cut(strings.TrimPrefix(text, "/"), " ")
	if strings.HasPrefix(text, "/") {
		if nav := navigation(name); nav != "" {
			return map[string]string{"nav": nav}, nil
		}
		if name == "new" {
			text = strings.TrimSpace(arg)
		}
	}
	a.mu.Lock()
	self := a.self
	a.mu.Unlock()
	return a.start(self, a.o.CWD, text)
}

// renameThread names a thread from Home through the Orb that has it open, its machine starting one
// if none does.
func (a *App) renameThread(key, name string) (any, error) {
	peer, session, _ := strings.Cut(strings.TrimPrefix(key, "t:"), "|")
	a.mu.Lock()
	if t := a.threadTab(peer, session); t != nil {
		t.rename(name)
		a.mu.Unlock()
		return nil, nil
	}
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
	defer cancel()
	call := mitosis.AgentCall{SessionID: session, Method: "session.name", OperationID: protocol.NewID(), Args: mitosis.JSON(map[string]string{"name": name})}
	if err := a.remote(ctx, peer, "agent.call", call, nil); err != nil {
		return nil, err
	}
	a.mu.Lock()
	if m := a.machine(peer); m != nil {
		a.readCatalog(m)
	}
	a.mu.Unlock()
	return nil, nil
}

// delete deletes one of this machine's stored threads, one no Orb has open.
func (a *App) delete(key string) (any, error) {
	_, session, _ := strings.Cut(key, "|")
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	if _, err := a.o.Run(ctx, "storage", "delete", session); err != nil {
		return nil, err
	}
	a.mu.Lock()
	if m := a.machine(a.self); m != nil {
		a.readCatalog(m)
	}
	a.mu.Unlock()
	return nil, nil
}

// homeDays is how far back Home lists conversations by itself; olderPage is how many more each
// "older" intent shows.
const (
	homeDays  = 30
	olderPage = 100
)

// homeWindow is what Home sends: every conversation active in the last 30 days, any older one that
// works, asks, has something unread or is open in a tab, any running Orb or one of unknown date,
// then the first `more` of the rest, in order. hidden counts the rest, which the app offers as "older conversations".
func homeWindow(entries []Entry, now time.Time, more int) (shown []Entry, hidden int) {
	since := now.AddDate(0, 0, -homeDays).UnixMilli()
	shown = make([]Entry, 0, len(entries))
	for _, e := range entries {
		switch {
		// No known date (an Orb running that has not done anything yet), or a running Orb not
		// stored yet: shown, it is present, whatever its age.
		case e.Modified == 0 || strings.HasPrefix(e.Key, "i:") || e.Modified >= since || e.Since > 0 || e.Asks || e.Live || e.Unread > 0 || e.Tab != "":
			shown = append(shown, e)
		case more > 0:
			shown, more = append(shown, e), more-1
		default:
			hidden++
		}
	}
	return shown, hidden
}

// search is up to n conversations, among all of them, whose title, folder, device or last line
// holds every word of text, so search reaches what Home no longer lists.
func search(entries []Entry, text string, n int) []Entry {
	words := strings.Fields(strings.ToLower(text))
	out := []Entry{}
	if len(words) == 0 {
		return out
	}
	for _, e := range entries {
		hay := strings.ToLower(e.Title + " " + e.Folder + " " + e.Where + " " + e.Detail)
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(hay, w) }) {
			if out = append(out, e); len(out) == n {
				break
			}
		}
	}
	return out
}
