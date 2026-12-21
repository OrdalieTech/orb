package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// testOrb is an Orb no `orb app` runs behind: what it asks fails at once, and its state is the
// test's. What the window would run on the main thread waits in o.later's queue for drain.
func testOrb(s State, h Home, rows map[string][]Row) *Orb {
	if rows == nil {
		rows = map[string][]Row{}
	}
	o := &Orb{state: s, home: h, rows: rows, replies: map[string]chan reply{}, ready: make(chan struct{}), began: time.Now().Add(-time.Minute)}
	close(o.ready)
	q := make(chan func(), 4096)
	o.later = func(fn func()) { q <- fn }
	queues.Store(o, q)
	return o
}

var queues sync.Map // each test Orb's queue of what the main thread runs

// drain runs what waits for the main thread, as the window would between frames.
func drain(o *Orb) (ran bool) {
	q, _ := queues.Load(o)
	for {
		select {
		case fn := <-q.(chan func()):
			fn()
			ran = true
		default:
			return ran
		}
	}
}

// fakeView answers what o asks as `orb app` would, with answer (on its own goroutine).
func fakeView(t *testing.T, o *Orb, answer func(in map[string]any) (any, error)) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	o.in = w
	t.Cleanup(func() { _ = w.Close() })
	go func() {
		defer r.Close()
		lines := bufio.NewScanner(r)
		for lines.Scan() {
			var in map[string]any
			if json.Unmarshal(lines.Bytes(), &in) != nil {
				continue
			}
			id, _ := in["id"].(string)
			if id == "" {
				continue
			}
			result, err := answer(in)
			m := map[string]any{"t": "reply", "id": id, "result": result}
			if err != nil {
				m["error"] = err.Error()
			}
			b, _ := json.Marshal(m)
			o.heard(b)
		}
	}()
}

// until draws the app, running what its asks bring back, until ok holds.
func until(t *testing.T, tt *ui.Tester, o *Orb, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); {
		if time.Now().After(end) {
			t.Fatalf("never %s", what)
		}
		if !drain(o) {
			time.Sleep(5 * time.Millisecond)
		}
		tt.Frame()
	}
}

// testApp is the app as main makes it, over o, its layout a lone tile and its files in a temporary
// folder. Its navigation is the top bar the layout and tab tests drive; the sidebar, the default
// layout, has tests of its own.
func testApp(t *testing.T, o *Orb) *app {
	t.Helper()
	mygo.App.SetPath(mygo.PathUserData, t.TempDir())
	providerPages, vendorPages, pluginPages, mcpPages = map[string]*providerPage{}, map[string]*vendorPage{}, map[string]*pluginPage{}, map[string]*mcpPage{}
	pairing.code, pairing.from, pairing.read, pairing.inviter, pairing.expires = "", "", "", "", 0
	pairing.editing, pairing.err, pairing.paired, pairing.inviting, pairing.invited = false, "", time.Time{}, false, false
	pairing.updating, pairing.spreadLoaded, pairing.spreadLoading, pairing.spread = nil, false, false, SpreadInfo{}
	pairing.sshTarget, pairing.sshBusy, pairing.sshStatus, pairing.sshErr = "", false, "", ""
	a := newApp()
	a.root = &tile{}
	a.active = a.root
	a.o = o
	a.navMode = "topbar"
	return a
}

// frames draws the app a few times over a second of the tester's clock, what its asks brought
// back (refusals, here) run in between.
func frames(tt *ui.Tester, o *Orb) {
	tt.Frame()
	for range 2 {
		drain(o)
		tt.Advance(500 * time.Millisecond)
	}
}

const self = "orb:SELFSELFSELFSELF"

var long = strings.Repeat("a-very-long-name-", 12)

func machines(n int) []Machine {
	ms := []Machine{{ID: self, Name: "lab", Self: true, Connected: true, Launch: true, Version: "0.30.0", Folders: []Folder{{CWD: "/home/me/orb", Threads: 3}}}}
	for i := range n {
		ms = append(ms, Machine{ID: fmt.Sprintf("orb:PEER%03d", i), Name: fmt.Sprintf("peer %d", i), Connected: i%2 == 0, Launch: i%3 == 0, Version: "0.29.0", Hue: i + 1,
			Running: []Running{{Instance: fmt.Sprintf("in%d", i), Busy: i%2 == 0}}})
	}
	return ms
}

func TestScreensRenderAdversarialState(t *testing.T) {
	now := time.Now()
	manyTabs := func(n int) []Tab {
		var tabs []Tab
		for i := range n {
			tabs = append(tabs, Tab{ID: fmt.Sprintf("t%d", i), Title: fmt.Sprintf("tab %d %s", i, map[bool]string{true: long}[i%7 == 0]), Peer: self, Where: device,
				CWD: "/home/me/" + strings.Repeat("deep/", 40), Loaded: i%2 == 0, Busy: i%3 == 0, Streaming: i%5 == 0, Asleep: i%4 == 0, Unread: i * 37})
		}
		return tabs
	}
	transcript := []Row{
		{Key: "1", Kind: "you", Text: "hello @file.go #tag /skill:x"},
		{Key: "2", Kind: "run", Live: true, Say: spoken("2 reads"), Actions: []Action{{Key: "a", Verb: "read", Did: "read", Live: true}, {Key: "b", Verb: "bash", Did: "ran", Target: long, Failed: true}}},
		{Key: "3", Kind: "md", Block: &Block{Type: "table", Rows: [][][]Span{{{{Text: "a"}}, {{Text: "b"}}}, {{{Text: long}}}, {}}}},
		{Key: "4", Kind: "md", Block: &Block{Type: "quote", Blocks: []Block{{Type: "code", Text: "x\ty"}, {Type: "li", Mark: "·"}}}},
		{Key: "5", Kind: "peer", Exchange: &Exchange{Scope: "subagent", Who: "scout", Live: true, Steps: "a\nb"}},
		{Key: "6", Kind: "peer", Exchange: &Exchange{Scope: "peer", Peer: "orb:GONE", Session: "s", Failed: true}},
		{Key: "7", Kind: "note", Text: "\x1b[31m" + long, Alarm: true},
		{Key: "8", Kind: "md"},
		{Key: "9", Kind: "run"},
		{Key: "10", Kind: "peer"},
	}
	cases := []struct {
		name  string
		state State
		home  Home
		rows  map[string][]Row
		setup func(a *app)
	}{
		{name: "starting, nothing known"},
		{name: "ended", state: State{Summary: "orb app ended: exit status 1"}},
		{name: "up, no machines", state: State{Self: self, Up: true}},
		{name: "up, many machines", state: State{Self: self, Up: true, Latest: "0.31.0"}, home: Home{Machines: machines(30)}},
		{name: "duplicate machine names", state: State{Self: self, Up: true}, home: Home{Machines: append(machines(2), Machine{ID: "orb:DUP", Name: "peer 0", Launch: true})},
			setup: func(a *app) { a.chooseWhere() }},
		{name: "many tabs", state: State{Self: self, Up: true, Tabs: manyTabs(60)}, home: Home{Machines: machines(3)}, setup: func(a *app) { a.syncTabs() }},
		{name: "overview", state: State{Self: self, Up: true, Tabs: manyTabs(25)}, rows: map[string][]Row{"t1": transcript}, setup: func(a *app) { a.overview = true }},
		{name: "transcript", state: State{Self: self, Up: true, Tabs: []Tab{{ID: "x", Peer: self, Loaded: true, Busy: true, Streaming: true, Earlier: true,
			Context: 0.93, Cost: 12.5, Usage: &Usage{Windows: []Window{{Name: "5h", Left: 3, Resets: now.Add(time.Hour).UnixMilli()}, {Name: "7d", Left: 50}}},
			Slots: []Slot{{Key: "s", Lines: []string{"\x1b[0m"}}, {Key: "t", Lines: []string{"task 1"}, Alarm: true}}}}},
			rows: map[string][]Row{"x": transcript}, setup: func(a *app) { a.show("x"); a.toggleToolOutputs() }},
		{name: "empty transcript, not loaded", state: State{Self: self, Up: true, Tabs: []Tab{{ID: "x", Peer: self}}}, setup: func(a *app) { a.show("x") }},
		{name: "empty transcript, asleep", state: State{Self: self, Up: true, Tabs: []Tab{{ID: "x", Peer: self, Loaded: true, Asleep: true}}}, setup: func(a *app) { a.show("x") }},
		{name: "tab of a vanished peer", state: State{Self: self, Up: true, Tabs: []Tab{{ID: "x", Peer: "orb:GONE", Remote: true, Where: "gone", Loaded: true}}}, setup: func(a *app) { a.show("x") }},
		{name: "ask", state: State{Self: self, Up: true, Tabs: []Tab{{ID: "x", Peer: self, Ask: &Ask{ID: "q", Owner: "permissions", Title: "run?\n" + long, Choices: []string{"y approve", "n deny", "allow", "x"}, Free: true}}}},
			setup: func(a *app) { a.show("x") }},
		{name: "pair request", state: State{Self: self, Up: true, Claim: &Claim{Claimant: "orb:CLAIMANT"}}},
		{name: "palette", state: State{Self: self, Up: true, Tabs: manyTabs(5)}, home: Home{Machines: machines(4), Entries: []Entry{{Key: "k1", Title: long, Machine: "orb:PEER000"}, {Key: "k2", Machine: "orb:GONE"}}},
			setup: func(a *app) { a.openPalette(); a.showArchived = true; a.archived = []Entry{{Key: "z"}} }},
		{name: "model sheet, no models", state: State{Self: self, Up: true, Tabs: []Tab{{ID: "x", Peer: self, Loaded: true}}}, setup: func(a *app) { a.show("x"); a.chooseModel(a.o.tab("x"), true) }},
		{name: "model sheet, default", state: State{Self: self, Up: true}, setup: func(a *app) {
			a.fresh = &Tab{Peer: self, Models: []string{"a/b", "c/d", "nos"}, Levels: []string{"off"}, Loaded: true}
			a.chooseModel(nil, true)
		}},
		{name: "explorer on a vanished peer", state: State{Self: self, Up: true}, setup: func(a *app) { a.explore("orb:GONE") }},
		{name: "explorer", state: State{Self: self, Up: true}, home: Home{Machines: machines(1)}, setup: func(a *app) {
			a.explore(self)
			a.dirOf, a.dir = self, Dirs{Path: "/home/me/" + strings.Repeat("x/", 20), Parent: "/home/me"}
		}},
	}
	settings := []screen{
		{kind: "general", peer: self}, {kind: "providers", peer: self}, {kind: "providers", peer: "orb:GONE"}, {kind: "vendor", peer: self, arg: "anthropic"},
		{kind: "vendor", peer: "orb:GONE", arg: "x"}, {kind: "plugins", peer: self}, {kind: "plugins", peer: "orb:GONE"}, {kind: "mcp", peer: self}, {kind: "mcp", peer: "orb:GONE"},
		{kind: "mcp"}, {kind: "mitosis"}, {kind: "invite"}, {kind: "join"}, {kind: "join", arg: "garbage"}, {kind: "join", arg: "orb-mitosis:v1:expired"},
	}
	for _, s := range settings {
		cases = append(cases, struct {
			name  string
			state State
			home  Home
			rows  map[string][]Row
			setup func(a *app)
		}{name: "settings " + s.kind + " " + s.peer + " " + s.arg, state: State{Self: self, Up: true, Invitation: &Invitation{Code: "orb-mitosis:v1:" + long, Expires: now.Add(-time.Minute).Unix()}}, home: Home{Machines: machines(3)},
			setup: func(a *app) { a.stack = []screen{s} }})
	}
	// MCP: an empty and a huge list, every state of a server, and a sign-in in each state.
	var servers []MCPServer
	for i := range 80 {
		servers = append(servers, MCPServer{Name: fmt.Sprintf("srv%d%s", i, map[bool]string{true: long}[i%40 == 0]), Transport: []string{"http", "stdio", ""}[i%3],
			Target: map[bool]string{true: "https://" + long + ".example/mcp"}[i%4 == 0], Enabled: i%5 != 0, OAuth: i%2 == 0, SignedIn: i%4 == 0, Synced: i%3 == 0})
	}
	type mcpCase struct {
		peer, flow string
		list       []MCPServer
		prompt     *Prompt
	}
	mcps := []mcpCase{{self, "", nil, nil}, {self, "", servers, nil}, {"orb:GONE", "", servers, nil}, {"orb:PEER000", "browser", servers[:3], &Prompt{Kind: "manual_code"}}, {"orb:GONE", "failed", nil, nil}}
	for _, flow := range []string{"starting", "browser", "code", "asking", "done", "failed", "unknown"} {
		for _, pr := range []*Prompt{nil, {Kind: "manual_code", Message: "paste", Placeholder: "code"}, {Kind: "secret"}, {Kind: "text", Message: "pick", Options: []Option{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}}}} {
			if pr == nil || flow == "browser" || flow == "asking" {
				mcps = append(mcps, mcpCase{self, flow, servers[:3], pr})
			}
			if pr == nil {
				mcps = append(mcps, mcpCase{self, flow, nil, nil}) // a provider's sign-in screen, below
			}
		}
	}
	for _, m := range mcps {
		peer, flow, list, pr := m.peer, m.flow, m.list, m.prompt
		cases = append(cases, struct {
			name  string
			state State
			home  Home
			rows  map[string][]Row
			setup func(a *app)
		}{name: fmt.Sprintf("mcp %s %v servers login %q %v", peer, list != nil, flow, pr != nil), home: Home{Machines: machines(2)},
			state: State{Self: self, Up: true, Login: map[bool]*Login{true: {Machine: peer, Provider: "mcp:srv0", State: flow, URL: "https://x/" + long, Code: "ABCD-EFGH", Detail: long, Prompt: pr}}[flow != ""]},
			setup: func(a *app) {
				a.stack = []screen{{kind: "mcp", peer: peer}}
				// What the page opened in the browser and put on the clipboard, which off the main thread would wait for it.
				opened := map[string]string{"browser": "https://x/" + long, "code": "ABCD-EFGH" + "https://x/" + long}[flow]
				*a.mcpPage(peer) = mcpPage{loaded: true, servers: list, errors: []string{"bad config", long}, adding: len(list) == 0, local: flow == "code", note: map[bool]string{true: long}[flow == "failed"], loginVP: vendorPage{opened: opened}}
				vendorPages[peer+"/mcp:srv0"] = &vendorPage{opened: opened}
				// A provider's sign-in screen takes the same flows.
				if flow != "" && peer == self && list == nil {
					a.stack = append(a.stack, screen{kind: "vendor", peer: peer, arg: "mcp:srv0"})
				}
			}})
	}
	// Providers with accounts, plugins with choices, Spread with its hosts, devices updating.
	cases = append(cases, []struct {
		name  string
		state State
		home  Home
		rows  map[string][]Row
		setup func(a *app)
	}{
		{name: "providers full", state: State{Self: self, Up: true}, setup: func(a *app) {
			a.stack = []screen{{kind: "providers", peer: self}}
			*a.providerPage(self) = providerPage{loaded: true, switching: "anthropic/2", note: "x", providers: []Provider{{ID: "anthropic", Name: "Anthropic", Ready: true, Models: 1, Methods: []Method{{Auth: "oauth", Account: true}}},
				{ID: "openai", Name: "OpenAI", Methods: []Method{{Auth: "api_key"}}}, {ID: "x", Name: long, Methods: []Method{{Account: true}}}},
				accounts: []Account{{Provider: "anthropic", ProviderName: "Anthropic (Claude)", ID: "1", Name: "me", Active: true, Plan: "max", Windows: []Window{{Name: "5h", Left: 4, Resets: now.Add(time.Hour).UnixMilli()}, {Name: "7d", Left: 140, Resets: now.Add(-time.Hour).UnixMilli()}}},
					{Provider: "anthropic", ID: "2", Name: long, Plan: "é"}}}
			a.defaults[self] = &Tab{Peer: self, Model: "anthropic/opus", Models: []string{"anthropic/opus"}, Thinking: "high", Loaded: true}
		}},
		{name: "vendor ready", state: State{Self: self, Up: true}, setup: func(a *app) {
			a.stack = []screen{{kind: "providers", peer: self}, {kind: "vendor", peer: self, arg: "anthropic"}}
			*a.providerPage(self) = providerPage{loaded: true, providers: []Provider{{ID: "anthropic", Name: "Anthropic", Ready: true, Status: "oauth", Methods: []Method{{Auth: "oauth", Account: true}, {Auth: "api_key"}}}}}
		}},
		{name: "plugins full", state: State{Self: self, Up: true}, setup: func(a *app) {
			a.stack = []screen{{kind: "plugins", peer: self}}
			pluginPages[self] = &pluginPage{loaded: true, note: "x", list: []Plugin{{Name: "a", On: true, About: long, Choices: []Choice{{Key: "k", Values: []string{"1", "2"}, Value: "2"}, {Key: "j"}}}, {Name: "b"}}}
		}},
		{name: "invite with spread", state: State{Self: self, Up: true, Latest: "0.31.0", Invitation: &Invitation{Code: "orb-mitosis:v1:abc", Expires: now.Add(time.Hour).Unix()}}, setup: func(a *app) {
			a.stack = []screen{{kind: "mitosis"}, {kind: "invite"}}
			pairing.invited, pairing.spreadLoaded, pairing.sshBusy, pairing.sshStatus, pairing.sshErr = true, true, true, long, long
			pairing.spread = SpreadInfo{SSHHosts: []SSHHost{{Alias: "box", Port: 2222}, {Alias: "u", User: "me"}, {Alias: long, Hostname: "h"}}, Clients: []DetectedClient{{ID: "claude", Found: true}, {ID: "x"}}}
		}},
		{name: "join claiming", state: State{Self: self, Up: true, Joining: "claiming"}, setup: func(a *app) { a.stack = []screen{{kind: "join", arg: "c"}} }},
		{name: "join waiting", state: State{Self: self, Up: true, Joining: "waiting"}, setup: func(a *app) { a.stack = []screen{{kind: "join", arg: "c"}} }},
		{name: "join paired", state: State{Self: self, Up: true, Joining: "paired"}, setup: func(a *app) { a.stack = []screen{{kind: "join", arg: "c"}} }},
		{name: "join valid code", state: State{Self: self, Up: true}, setup: func(a *app) {
			a.stack = []screen{{kind: "join", arg: "c"}}
			pairing.from, pairing.code, pairing.read, pairing.inviter, pairing.expires = "c", "c", "c", "orb:INVITER", now.Add(-time.Second).Unix()
		}},
		{name: "devices updating", state: State{Self: self, Up: true, Latest: "0.31.0"}, home: Home{Machines: machines(4)}, setup: func(a *app) {
			a.stack = []screen{{kind: "mitosis"}}
			pairing.updating = map[string]string{"orb:PEER000": "updating to 0.31.0…", "orb:PEER002": "updated · Mitosis restarting"}
		}},
	}...)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("panic: %v", r)
				}
			}()
			a := testApp(t, testOrb(tc.state, tc.home, tc.rows))
			if tc.setup != nil {
				tc.setup(a)
			}
			tt := ui.NewTester(a.view, 1080, 760)
			frames(tt, a.o)
			tt.Resize(320, 400)
			tt.SetDark(true)
			frames(tt, a.o)
		})
	}
}

// Spread lists the SSH hosts of ~/.ssh/config, a Port among them: the host sends it as a number.
func TestSpreadHostsWithAPort(t *testing.T) {
	const reply = `{"machine":"m","ssh_hosts":[{"alias":"box","hostname":"10.0.0.2","port":2222},{"alias":"plain"}],"clients":[{"id":"claude","name":"Claude Code","found":true}]}`
	var info SpreadInfo
	if err := json.Unmarshal([]byte(reply), &info); err != nil {
		t.Fatalf("spread.info reply: %v", err)
	}
	a := testApp(t, testOrb(State{Self: self, Up: true, Invitation: &Invitation{Code: "orb-mitosis:v1:x", Expires: time.Now().Add(time.Hour).Unix()}}, Home{}, nil))
	pairing.invited, pairing.spreadLoaded, pairing.spread = true, true, info
	a.stack = []screen{{kind: "invite"}}
	tt := ui.NewTester(a.view, 1080, 760)
	if !tt.HasText("box") || !tt.HasText("hand to Claude Code") {
		t.Fatalf("Spread shows %q", tt.Texts())
	}
}

// Home aimed at another machine shows, and changes, that machine's default model: the one its
// next conversation starts on.
func TestHomeModelIsTheTargetMachines(t *testing.T) {
	const peer = "orb:PEER000"
	a := testApp(t, testOrb(State{Self: self, Up: true}, Home{Machines: machines(1)}, nil))
	a.fresh = &Tab{Peer: self, Where: device, Model: "local/lab-model", Models: []string{"local/lab-model"}, Loaded: true}
	a.defaults[self] = a.fresh
	a.defaults[peer] = &Tab{Peer: peer, Where: "peer 0", Model: "remote/there-model", Models: []string{"remote/there-model"}, Loaded: true}
	a.target = [2]string{peer, ""} // as aimHome leaves it
	tt := ui.NewTester(a.view, 1080, 760)
	if !tt.HasText("there-model") || tt.HasText("lab-model") {
		t.Fatalf("Home aimed at %s shows %q", peer, tt.Texts())
	}
	a.chooseModel(nil, true)
	if a.model != next || a.defaultOf != peer {
		t.Fatalf("model sheet for %q on %q, want the default on %s", a.model, a.defaultOf, peer)
	}
	// Settings' General is this computer's.
	a.model = ""
	a.chooseModel(a.nextOn(self), false)
	if a.defaultOf != self {
		t.Fatalf("General's default model sheet is %q's", a.defaultOf)
	}
}

// The folder explorer opened on a machine never shows the folders it last listed on another, nor
// offers to start there in one of them.
func TestExplorerShowsOnlyItsMachinesFolders(t *testing.T) {
	const peer = "orb:PEER000"
	ms := machines(1)
	ms[1].Launch = true
	a := testApp(t, testOrb(State{Self: self, Up: true}, Home{Machines: ms}, nil))
	a.dirOf, a.dir = self, Dirs{Path: "/home/me/lab-only", Parent: "/home/me", Dirs: []struct {
		Name string `json:"name"`
		Git  bool   `json:"git"`
	}{{Name: "only-on-lab"}}}
	a.aimHome(peer, "") // the new conversation's route on the peer: its folder stop explores it
	tt := ui.NewTester(a.view, 1080, 760)
	if err := tt.Click("folder"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.exploring != peer {
		t.Fatalf("exploring %q, want %s", a.exploring, peer)
	}
	if tt.HasText("only-on-lab") || tt.HasText("use this folder") || a.dir.Path != "" {
		t.Fatalf("the explorer on %s shows %q (dir %q)", peer, tt.Texts(), a.dir.Path)
	}
}

// The slash palette lists a command once when the Orb has one of the app's names (/mcp, /plugins).
func TestSlashPaletteListsEachCommandOnce(t *testing.T) {
	st := State{Self: self, Up: true, Commands: []Command{{Name: "model", Now: true}, {Name: "plugins", Now: true}, {Name: "mcp", Now: true}},
		Tabs: []Tab{{ID: "x", Peer: self, Loaded: true, Commands: []Command{{Name: "plugins"}, {Name: "mitosis"}, {Name: "mcp"}, {Name: "skill:orb"}}}}}
	a := testApp(t, testOrb(st, Home{}, nil))
	a.show("x")
	a.drafts["x"] = "/m"
	tt := ui.NewTester(a.view, 1080, 760)
	n := 0
	for _, s := range tt.Texts() {
		if s == "/mcp" {
			n++
		}
	}
	if n != 1 || !tt.HasText("/mitosis") || !tt.HasText("/model") {
		t.Fatalf("/mcp listed %d times in %q", n, tt.Texts())
	}
}

// Two machines of one name are two choices of where to start, each its own.
func TestStartOnTellsSameNamedMachinesApart(t *testing.T) {
	ms := []Machine{{ID: self, Name: "lab", Self: true, Connected: true}, {ID: "orb:AAAAAAAA", Name: "box", Connected: true, Launch: true}, {ID: "orb:BBBBBBBB", Name: "box", Connected: true, Launch: true}}
	a := testApp(t, testOrb(State{Self: self, Up: true}, Home{Machines: ms}, nil))
	tt := ui.NewTester(a.view, 1080, 760)
	a.chooseWhere()
	tt.Frame()
	pk := a.picker
	if pk == nil || len(pk.options) != 3 || pk.options[1] == pk.options[2] {
		t.Fatalf("start on %+v", pk)
	}
	pk.pick(pk.options[2])
	if a.exploring != "orb:BBBBBBBB" {
		t.Fatalf("chose the second box, explores %q", a.exploring)
	}
}

// The model sheet reads its machine's accounts each time it opens: their quotas move, and a new
// one signed in from Providers shows.
func TestModelSheetReadsAccountsAsItOpens(t *testing.T) {
	st := State{Self: self, Up: true, Tabs: []Tab{{ID: "x", Peer: self, Loaded: true, Model: "anthropic/opus", Models: []string{"anthropic/opus"}}}}
	o := testOrb(st, Home{Machines: machines(0)}, nil)
	var mu sync.Mutex
	accounts := []Account{{Provider: "anthropic", ID: "1", Name: "first", Active: true}}
	fakeView(t, o, func(in map[string]any) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		if in["do"] == "accounts" {
			return accounts, nil
		}
		return nil, nil
	})
	a := testApp(t, o)
	a.show("x")
	tt := ui.NewTester(a.view, 1080, 760)
	a.chooseModel(o.tab("x"), true)
	until(t, tt, o, "read the accounts", func() bool { return len(a.accounts) == 1 })
	a.model = ""
	a.bump()
	tt.Frame()
	mu.Lock()
	accounts = append(accounts, Account{Provider: "anthropic", ID: "2", Name: "second"})
	mu.Unlock()
	a.chooseModel(o.tab("x"), true)
	a.bump()
	until(t, tt, o, "read the accounts again", func() bool { return len(a.accounts) == 2 })
	tt.Frame()
	// The footer says the account in use; with a second one there, it opens a menu of both.
	if !tt.HasText("first") || !tt.HasText("Account") {
		t.Fatalf("the sheet shows %q", tt.Texts())
	}
}

// A machine that cannot list its MCP servers or plugins (gone, refusing, too old) says so, never
// that it has none or that it is still reading.
func TestSettingsOfAMachineThatCannotSay(t *testing.T) {
	const gone = "orb:GONE"
	o := testOrb(State{Self: self, Up: true}, Home{Machines: machines(0)}, nil)
	fakeView(t, o, func(map[string]any) (any, error) { return nil, fmt.Errorf("not_a_peer") })
	a := testApp(t, o)
	tt := ui.NewTester(a.view, 1080, 760)
	a.stack = []screen{{kind: "mcp", peer: gone}}
	until(t, tt, o, "say why MCP is empty", func() bool { return tt.HasText("not_a_peer") })
	if tt.HasText("No MCP servers configured") || tt.HasText("no servers") {
		t.Fatalf("MCP of a machine that could not list them: %q", tt.Texts())
	}
	a.stack = []screen{{kind: "plugins", peer: gone}}
	until(t, tt, o, "say why Plugins is empty", func() bool { return tt.HasText("not_a_peer") })
	if tt.HasText("reading") {
		t.Fatalf("Plugins of a machine that could not list them: %q", tt.Texts())
	}
}

func TestUserMessageLinksAndTrailingPunctuation(t *testing.T) {
	u, trail := trimURLTrailing("https://example.com/path?a=1).")
	if u != "https://example.com/path?a=1" || trail != ")." {
		t.Fatalf("trimURLTrailing = (%q, %q)", u, trail)
	}
	rows := map[string][]Row{
		"x": {
			{Key: "1", Kind: "you", Text: "check https://example.com/docs, and @file/https://not-a-link"},
		},
	}
	st := State{Self: self, Up: true, Tabs: []Tab{{ID: "x", Peer: self, Loaded: true}}}
	o := testOrb(st, Home{Machines: machines(0)}, rows)
	a := testApp(t, o)
	a.show("x")
	tt := ui.NewTester(a.view, 1080, 760)
	tt.Frame()
	if !tt.HasText("https://example.com/docs") {
		t.Fatalf("expected user message URL to render, got %q", tt.Texts())
	}
}

func TestImageGalleryViewerAndNavigation(t *testing.T) {
	rows := map[string][]Row{
		"x": {
			{Key: "1", Kind: "you", Images: []string{"img1", "img2"}},
			{Key: "2", Kind: "run", Images: []string{"img3"}},
		},
	}
	all := conversationImages(rows["x"])
	if len(all) != 3 || all[0] != "img1" || all[1] != "img2" || all[2] != "img3" {
		t.Fatalf("conversationImages = %v", all)
	}
	st := State{Self: self, Up: true, Tabs: []Tab{{ID: "x", Peer: self, Loaded: true}}}
	o := testOrb(st, Home{Machines: machines(0)}, rows)
	a := testApp(t, o)
	a.show("x")
	a.viewing = [2]string{"img2", "x"}
	a.viewRefs = all
	a.viewIndex = 1
	tt := ui.NewTester(a.view, 1080, 760)
	tt.Frame()
	if !tt.HasText("2 / 3") {
		t.Fatalf("expected gallery counter '2 / 3', got %q", tt.Texts())
	}
	// Prefetch should have been requested for neighbours img1 and img3 at 2048px.
	if !a.loading["img1:2048"] || !a.loading["img3:2048"] {
		t.Fatalf("expected neighbours prefetched, loading = %v", a.loading)
	}
	for _, step := range []struct {
		key   ui.Key
		index int
	}{{ui.KeyRight, 2}, {ui.KeyRight, 2}, {ui.KeyLeft, 1}, {ui.KeyLeft, 0}, {ui.KeyLeft, 0}, {ui.KeyRight, 1}} {
		if a.promptEl.FocusWithin() {
			t.Fatal("composer took focus from image viewer")
		}
		tt.Key(0, step.key)
		tt.Frame()
		if a.viewing[0] != all[step.index] || !tt.HasText(fmt.Sprintf("%d / 3", step.index+1)) || a.tab != "x" {
			t.Fatalf("key %v: gallery %v, want %s, shown %q", step.key, a.viewing, all[step.index], tt.Texts())
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.viewing[0] != "" || tt.HasText("2 / 3") {
		t.Fatal("Escape left the gallery open")
	}
	if err := tt.Focus("Message, or / for commands"); err != nil {
		t.Fatal(err)
	}
	tt.Type("abcd")
	tt.Key(0, ui.KeyLeft)
	if err := tt.Click("Open image 2"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyRight)
	if !tt.HasText("3 / 3") {
		t.Fatal("thumbnail did not open a navigable gallery")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Type("!")
	if got := a.drafts["x"]; got != "abc!d" {
		t.Fatalf("gallery stole the caret or focus: %q", got)
	}
	if err := tt.Focus("Open image 1"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyRight)
	if !tt.HasText("2 / 3") {
		t.Fatal("Enter didn't open a navigable gallery")
	}
	tt.Key(0, ui.KeyEscape)
	if !tt.Focused("Open image 1") {
		t.Fatal("Escape didn't restore keyboard focus to the thumbnail")
	}
}

func TestGalleryOnlyKeepsCurrentAndAdjacentFullImages(t *testing.T) {
	a := app{viewRefs: []string{"one", "two", "three", "four"}, viewIndex: 1, viewing: [2]string{"two", "thread"}, pics: map[string]*ui.Bitmap{"four:384": nil}}
	for _, ref := range a.viewRefs {
		a.pics[ref+":2048"] = nil
	}
	a.trimGallery()
	if _, ok := a.pics["four:2048"]; ok || len(a.pics) != 4 {
		t.Fatalf("gallery contents %v", a.pics)
	}
	a.viewing = [2]string{}
	a.trimGallery()
	if _, ok := a.pics["four:384"]; !ok || len(a.pics) != 1 {
		t.Fatalf("closed gallery contents %v", a.pics)
	}
}

// The viewer zooms about a point, the image's point under it staying put, from fit to 8×; zoomed,
// it never pans past the image's edges, and an image smaller than the viewport on an axis stays
// centred on it.
func TestViewerZoomsAboutAPointWithinTheImagesEdges(t *testing.T) {
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-3 }
	// A 2:1 image in a 1000×800 viewport fits 1000×500, centred 150 down.
	fw, fh := fitSize(1000, 800, 2000, 1000)
	if fw != 1000 || fh != 500 {
		t.Fatalf("fit %v×%v", fw, fh)
	}
	fit := clampView(zoomView{}, 1000, 800, fw, fh)
	if fit != (zoomView{z: 1, x: 0, y: 150}) {
		t.Fatalf("fit view %+v", fit)
	}
	// 2.5× about (600, 400): the image point under it, (600, 250) of the fitted image, stays there.
	v := zoomAbout(fit, 2.5, 600, 400, 1000, 800, fw, fh)
	if !near(v.z, 2.5) || !near((600-v.x)/v.z, 600) || !near((400-v.y)/v.z, 250) {
		t.Fatalf("2.5× about (600, 400): %+v", v)
	}
	// Never past 8, never under fit; back to fit centres again.
	if v := zoomAbout(v, 50, 10, 10, 1000, 800, fw, fh); v.z != maxZoom {
		t.Fatalf("zoom past 8: %+v", v)
	}
	if v := zoomAbout(v, 0.2, 10, 10, 1000, 800, fw, fh); v != fit {
		t.Fatalf("zoom under fit: %+v", v)
	}
	// About a corner, the edges hold: zoomed 2× about (0, 0) the image's top left stays at the
	// viewport's, the vertical centring it had being past its edge.
	if v := zoomAbout(fit, 2, 0, 0, 1000, 800, fw, fh); v.x != 0 || v.y != 0 {
		t.Fatalf("2× about the top left: %+v", v)
	}
	// Panned far, it stops at the image's edges: 2000×1000 in 1000×800 pans x in [-1000, 0], y in [-200, 0].
	for _, c := range []struct{ in, want zoomView }{
		{zoomView{2, 400, 400}, zoomView{2, 0, 0}},
		{zoomView{2, -5000, -5000}, zoomView{2, -1000, -200}},
		{zoomView{2, -300, -100}, zoomView{2, -300, -100}},
	} {
		if got := clampView(c.in, 1000, 800, fw, fh); got != c.want {
			t.Errorf("clamp %+v = %+v, want %+v", c.in, got, c.want)
		}
	}
	// 1.2× is still narrower than the viewport vertically (600 < 800): it stays centred that way.
	// Near, not equal: arm64 fuses the multiply-add and lands a hair off 100.
	if v := clampView(zoomView{1.2, -100, -300}, 1000, 800, fw, fh); !near(v.y, 100) || !near(v.x, -100) {
		t.Fatalf("1.2× keeps the vertical centre: %+v", v)
	}
}

// In the viewer a double click zooms to 2.5× there and back to fit, + and - step by 1.5× and 0
// fits; a click on the image keeps it open, one on the veil closes it.
func TestViewerZoomKeysAndClicks(t *testing.T) {
	st := State{Self: self, Up: true, Tabs: []Tab{{ID: "x", Peer: self, Loaded: true}}}
	o := testOrb(st, Home{Machines: machines(0)}, map[string][]Row{"x": {{Key: "1", Kind: "you", Images: []string{"img"}}}})
	a := testApp(t, o)
	a.show("x")
	a.pics["img:2048"] = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 400, 200)))
	a.viewing, a.viewRefs = [2]string{"img", "x"}, []string{"img"}
	tt := ui.NewTesterWith(a.view, 1080, 760, ui.TesterOptions{ReduceMotion: true})
	frames(tt, o)
	z := &a.viewZoom
	if z.fw == 0 || z.target().z != 1 {
		t.Fatalf("the image is not drawn fitted: %+v", *z)
	}
	mid := ui.Point{X: 24 + z.vw/2, Y: 24 + z.vh/2}
	tt.ClickCount(mid, 1)
	tt.ClickCount(mid, 2)
	tt.Frame()
	if a.viewing[0] == "" || z.target().z != 2.5 {
		t.Fatalf("a double click on the image: open %v, zoom %+v", a.viewing[0] != "", z.target())
	}
	tt.ClickCount(mid, 1)
	tt.ClickCount(mid, 2)
	tt.Frame()
	if z.target().z != 1 {
		t.Fatalf("a second double click did not fit: %+v", z.target())
	}
	tt.Key(ui.Shift, ui.KeyEqual)
	tt.Key(0, ui.KeyEqual)
	if math.Abs(float64(z.target().z-2.25)) > 1e-4 {
		t.Fatalf("+ twice: %v, want 2.25", z.target().z)
	}
	tt.Key(0, ui.KeyMinus)
	if math.Abs(float64(z.target().z-1.5)) > 1e-4 {
		t.Fatalf("- once: %v, want 1.5", z.target().z)
	}
	tt.Key(0, ui.Key0)
	if z.target().z != 1 {
		t.Fatalf("0 did not fit: %v", z.target().z)
	}
	tt.ClickCount(ui.Point{X: 40, Y: 40}, 1) // the veil, outside the image
	tt.Frame()
	if a.viewing[0] != "" {
		t.Fatal("a click on the veil left the viewer open")
	}
}

func TestPendingAttachmentsComposeAndRemove(t *testing.T) {
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"shot.png", true},
		{"photo.JPG", true},
		{"pic.jpeg", true},
		{"anim.webp", true},
		{"loop.gif", true},
		{"notes.txt", false},
		{"main.go", false},
	} {
		if got := isImageFile(tc.name); got != tc.want {
			t.Fatalf("isImageFile(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}

	st := State{Self: self, Up: true, Tabs: []Tab{{ID: "x", Peer: self, Loaded: true}}}
	a := testApp(t, testOrb(st, Home{Machines: machines(0)}, nil))
	a.show("x")
	a.attachments = map[string][]pendingAttachment{
		"x": {
			{id: "a1", name: "screen shot.png", path: "/tmp/screen shot.png"},
			{id: "a2", name: "log.txt", path: "/tmp/log.txt"},
			{id: "a3", name: "uploading.png", uploading: true},
		},
	}

	// Chips render in the prompt box.
	tt := ui.NewTester(a.view, 1080, 760)
	tt.Frame()
	if !tt.HasText("screen shot.png") || !tt.HasText("log.txt") || !tt.HasText("uploading.png") {
		t.Fatalf("expected attachment chips to render, got %q", tt.Texts())
	}

	// Removing one chip leaves the others.
	a.removeAttachment("x", "a2")
	if len(a.attachments["x"]) != 2 {
		t.Fatalf("after removeAttachment got %d attachments, want 2", len(a.attachments["x"]))
	}

	// Composing with text prepends ready @citations and keeps still-uploading chips.
	msg := a.composeMessage("x", "check this out")
	if want := `@"/tmp/screen shot.png" check this out`; msg != want {
		t.Fatalf("composeMessage = %q, want %q", msg, want)
	}
	if len(a.attachments["x"]) != 1 || a.attachments["x"][0].id != "a3" {
		t.Fatalf("expected uploading chip a3 to remain, got %+v", a.attachments["x"])
	}

	// Empty-text send with a ready attachment produces just the @citation and clears attachments.
	a.finishAttachment("x", "a3", "/tmp/uploading.png")
	if len(a.readyAttachments("x")) != 1 {
		t.Fatalf("expected 1 ready attachment")
	}
	only := a.composeMessage("x", "   ")
	if want := "@/tmp/uploading.png"; only != want {
		t.Fatalf("empty-text composeMessage = %q, want %q", only, want)
	}
	if len(a.attachments["x"]) != 0 {
		t.Fatalf("expected attachments cleared after send, got %+v", a.attachments["x"])
	}
}

func TestModelSelectorNoDuplicateInUse(t *testing.T) {
	tab := Tab{
		ID:       "x",
		Peer:     self,
		Where:    device,
		Loaded:   true,
		Model:    "anthropic/claude-sonnet-4",
		Thinking: "medium",
		Levels:   []string{"off", "low", "medium", "high"},
		Models:   []string{"anthropic/claude-sonnet-4", "anthropic/claude-opus-4", "openai/gpt-5"},
	}
	st := State{Self: self, Up: true, Tabs: []Tab{tab}}
	a := testApp(t, testOrb(st, Home{Machines: machines(0)}, nil))
	a.show("x")
	a.chooseModel(a.o.tab("x"), true)

	tt := ui.NewTester(a.view, 1080, 760)
	tt.Frame()
	texts := tt.Texts()
	if !tt.HasText("providers ›") || !tt.HasText("anthropic") || !tt.HasText("openai") || !tt.HasText("reasoning") || !tt.HasText("medium") {
		t.Fatalf("model sheet missing expected UI elements, got %q", texts)
	}
	// claude-sonnet-4 appears in the prompt bar + sheet header + once in the list (not twice in the list).
	count := 0
	for _, s := range texts {
		if s == "claude-sonnet-4" {
			count++
		}
	}
	if count > 3 {
		t.Fatalf("claude-sonnet-4 appeared %d times (expected <= 3: prompt bar, header, single list row), texts=%q", count, texts)
	}
}

func TestUserBubbleWrapsLongUnbrokenQuotedURLWithinColumn(t *testing.T) {
	longURL := "https://folio.ordalie.com/?kind=company&country_code=FR&status=active&department=75&date_of_creation_min=2026-11-15"
	msg := `Trying to run something like that "` + longURL + `" with minimum capital of 1000`
	matches := tokenPattern.FindAllStringSubmatchIndex(msg, -1)
	if len(matches) != 1 {
		t.Fatalf("quoted URL not matched by tokenPattern: matches=%v", matches)
	}
	s, e := matches[0][4], matches[0][5]
	if got, _ := trimURLTrailing(msg[s:e]); got != longURL {
		t.Fatalf("parsed URL = %q, want %q", got, longURL)
	}

	tab := Tab{ID: "x", Peer: self, Where: device, Loaded: true}
	st := State{Self: self, Up: true, Tabs: []Tab{tab}}
	rows := map[string][]Row{
		"x": {{Key: "r1", Kind: "you", Text: msg}},
	}
	a := testApp(t, testOrb(st, Home{Machines: machines(0)}, rows))
	a.show("x")
	tt := ui.NewTester(a.view, 1080, 760)
	tt.Frame()
	if !tt.HasText(longURL) {
		t.Fatalf("quoted URL did not render as a link element; texts=%q", tt.Texts())
	}
	info, ok := tt.AccessNamed(longURL)
	if !ok {
		t.Fatalf("missing access node for link %q", longURL)
	}
	// Reading column is 720px centered inside 1080px (left edge 180px, right edge 900px) with 48px left padding.
	if info.Bounds.X < 180 || info.Bounds.X+info.Bounds.W > 901 || info.Bounds.W > column {
		t.Fatalf("link bounds %+v overflowed reading column [180..900] (max width %d)", info.Bounds, column)
	}
}

func TestCmdQuoteSelectsFourthTabForFrenchAZERTY(t *testing.T) {
	tabs := []Tab{
		{ID: "t1", Title: "One", Peer: self, Where: device, Loaded: true},
		{ID: "t2", Title: "Two", Peer: self, Where: device, Loaded: true},
		{ID: "t3", Title: "Three", Peer: self, Where: device, Loaded: true},
		{ID: "t4", Title: "Four", Peer: self, Where: device, Loaded: true},
	}
	a := testApp(t, testOrb(State{Self: self, Up: true, Tabs: tabs}, Home{Machines: machines(0)}, nil))
	a.show("t1")
	tt := ui.NewTester(a.view, 1080, 760)
	tt.Frame()
	// French AZERTY top-row digit 4 reports KeyQuote (') with Cmd.
	tt.Key(cmd, ui.KeyQuote)
	tt.Frame()
	if a.tab != "t4" {
		t.Fatalf("tab after cmd+KeyQuote = %q, want t4", a.tab)
	}
	// Standard Cmd+2 switches back to t2.
	tt.Key(cmd, ui.Key2)
	tt.Frame()
	if a.tab != "t2" {
		t.Fatalf("tab after cmd+Key2 = %q, want t2", a.tab)
	}
}

func TestPromptBoxKeepsFocusWhenToolsAndStatusUpdate(t *testing.T) {
	tab := Tab{ID: "x", Peer: self, Where: device, Loaded: true, Busy: true}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{Machines: machines(0)}, map[string][]Row{
		"x": {{Key: "r1", Kind: "you", Text: "run tests"}},
	})
	a := testApp(t, o)
	a.show("x")
	a.focus++
	tt := ui.NewTester(a.view, 1080, 760)
	tt.Frame()
	tt.Type("hello")
	tt.Frame()
	if a.drafts["x"] != "hello" {
		t.Fatalf("initial draft = %q, want hello", a.drafts["x"])
	}

	// Simulate live loop updates: status text appears, then a running tool (LiveActivityBar appears),
	// then the tool completes (LiveActivityBar disappears). PromptBox must keep focus throughout
	// (checked strictly: a.focus must not re-fire via type-to-focus, and leading space must land!).
	focusBefore := a.focus
	o.state.Tabs[0].Status = "running tool…"
	o.rows["x"] = append(o.rows["x"], Row{
		Key: "r2", Kind: "run", Live: true, Say: spoken("running bash"),
		Actions: []Action{{Key: "a1", Verb: "bash", Did: "ran", Target: "go test ./...", Live: true}},
	})
	tt.Frame()
	tt.Type(" world")
	tt.Frame()
	if a.focus != focusBefore || a.drafts["x"] != "hello world" {
		t.Fatalf("prompt box lost focus when live tool appeared: focus=%d (want %d), draft=%q", a.focus, focusBefore, a.drafts["x"])
	}

	// Tool ends and status clears.
	o.state.Tabs[0].Status = ""
	o.rows["x"][1].Live = false
	o.rows["x"][1].Actions[0].Live = false
	tt.Frame()
	tt.Type(" !")
	tt.Frame()
	if a.focus != focusBefore || a.drafts["x"] != "hello world !" {
		t.Fatalf("prompt box lost focus when live tool ended: focus=%d (want %d), draft=%q", a.focus, focusBefore, a.drafts["x"])
	}
}

func TestShortcutsSheetOpensAndFilters(t *testing.T) {
	a := testApp(t, testOrb(State{Self: self, Up: true}, Home{Machines: machines(0)}, nil))
	tt := ui.NewTester(a.view, 1080, 760)
	tt.Frame()
	tt.Key(cmd, ui.KeySlash)
	tt.Frame()
	if !a.shortcutsOpen {
		t.Fatal("cmd+/ did not open shortcuts sheet")
	}
	if !tt.HasText("Workspace & tabs") || !tt.HasText("Quote selected text (or focus prompt)") {
		t.Fatalf("shortcuts sheet missing expected entries: %q", tt.Texts())
	}
	a.shortcutsQuery = "AZERTY"
	a.bump()
	tt.Frame()
	if !tt.HasText("Jump to tab 1–8 or last tab (⌘' for 4 on AZERTY)") || tt.HasText("Write the open file now") {
		t.Fatalf("shortcuts filter failed: %q", tt.Texts())
	}
}

// Conversations are never opened, closed or moved by the app: one started on another device
// shows up as the view loads it, in the view's order, with the unread count it keeps; ⌘W leaves
// a lone conversation pane where it is.
func TestConversationsFollowTheViewWithoutOpenCloseOrMove(t *testing.T) {
	tab := func(id, title string) Tab { return Tab{ID: id, Title: title, Peer: self, Loaded: true} }
	entry := func(key, title, tab string, unread int) Entry {
		return Entry{Key: key, Title: title, Machine: self, State: "done", Modified: time.Now().UnixMilli(), Tab: tab, Unread: unread}
	}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab("t1", "One"), tab("t2", "Two")}},
		Home{Machines: machines(1), Entries: []Entry{entry("k1", "One", "t1", 0), entry("k2", "Two", "t2", 0), entry("k3", "Three, unloaded", "", 2)}}, nil)
	sent := wireCapture(t, o, func(map[string]any) (any, error) { return nil, nil })
	a := testApp(t, o)
	a.navMode = "sidebar"
	tt := ui.NewTester(a.view, 1280, 820)
	a.show("t1")
	frames(tt, o)

	peer := "orb:PEER000"
	o.state.Tabs = append([]Tab{{ID: "far", Title: "Started on the phone", Peer: peer, Remote: true, Where: "peer 0", Busy: true, Loaded: true}}, o.state.Tabs...)
	o.home.Entries = append([]Entry{{Key: "kfar", Title: "Started on the phone", Machine: peer, State: "working", Live: true, Tab: "far"}}, o.home.Entries...)
	a.bumpData()
	frames(tt, o)
	if i, x := a.workspaceOf("far"); x == nil || i != 0 {
		t.Fatalf("a conversation started elsewhere is not first among the workspaces: %d", i)
	}
	if !tt.HasText("Started on the phone") {
		t.Fatalf("the sidebar does not list it: %q", tt.Texts())
	}
	items := a.sbItems()
	if i := slices.IndexFunc(items, func(it sbItem) bool { return it.key == "k3" }); i < 0 || items[i].unread != 2 {
		t.Fatal("an unloaded history row lost its unread count")
	}

	tt.Key(cmd, ui.KeyW)
	frames(tt, o)
	if _, x := a.workspaceOf("t1"); x == nil || a.tab != "t1" {
		t.Fatalf("⌘W closed a lone conversation pane: shown %q", a.tab)
	}
	a.place(a.active, "right", "t2", false)
	a.bump()
	frames(tt, o)
	tt.Key(cmd, ui.KeyW)
	frames(tt, o)
	if !a.root.leaf() {
		t.Fatal("⌘W left a split of two panes")
	}
	frames(tt, o)
	if _, x := a.workspaceOf("t2"); x == nil {
		t.Fatal("closing its pane let go of a conversation the view keeps")
	}
	time.Sleep(20 * time.Millisecond)
	if sent(func(m map[string]any) bool { return m["do"] == "open" || m["do"] == "close" || m["do"] == "move" }) {
		t.Fatal("the app sent open, close or move for conversations the view keeps")
	}
}

func TestCollectTabActivityDecomposedProcesses(t *testing.T) {
	tab := &Tab{
		ID:   "t-proc",
		Busy: true,
		Processes: []Process{
			{ID: "p1", Kind: "subagent", Verb: "scout", Target: "inspect Ghostty", Detail: "reading SurfaceView.swift", State: "running"},
			{ID: "p2", Kind: "subagent", Verb: "scout", Target: "inspect Desktop", Detail: "reading chat.go", State: "running"},
			{ID: "p3", Kind: "job", Verb: "bash", Target: "go test ./...", Detail: "running", State: "running"},
		},
	}
	snap := collectTabActivity(tab, nil)
	if len(snap.Processes) != 3 {
		t.Fatalf("len(Processes) = %d, want 3", len(snap.Processes))
	}
	if snap.Processes[0].Target != "inspect Ghostty" || snap.Processes[1].Target != "inspect Desktop" || snap.Processes[2].Kind != "job" {
		t.Fatalf("unexpected decomposed processes: %+v", snap.Processes)
	}
	// No step of the turn's own runs: the pill thinks and counts the three beside it, never "2
	// scouts".
	if got := pillOf(tab, snap); got.text != "thinking" || got.more != 3 || got.current != "" {
		t.Fatalf("pill %+v, want thinking +3", got)
	}
}

func TestConversationPromptFooterContextAndTerminal(t *testing.T) {
	tab := Tab{
		ID:            "t-ctx",
		Title:         "Polish",
		Peer:          self,
		Where:         device,
		Loaded:        true,
		Context:       0.84,
		Tokens:        168000,
		ContextWindow: 200000,
		Cost:          0.42,
		Usage: &Usage{
			Plan: "pro",
			Windows: []Window{
				{Name: "5h", Left: 25},
				{Name: "7d", Left: 70},
			},
		},
	}
	a := testApp(t, testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{Machines: machines(0)}, nil))
	a.show("t-ctx")
	tt := ui.NewTester(a.view, 1080, 760)
	tt.Frame()

	if !tt.HasText("84%") {
		t.Fatalf("expected context percentage in prompt footer, got texts=%q", tt.Texts())
	}
	// The plan's orbits show the shortest window's used share: 75% of the 5-hour window.
	if !tt.HasText("75%") {
		t.Fatalf("expected the plan's used share in prompt footer, got texts=%q", tt.Texts())
	}
}

func TestShortcutsSheetUsesStateActions(t *testing.T) {
	actions := []ActionSpec{
		{
			ID:        "custom.ghostty",
			Group:     "Ghostty Polish",
			Title:     "Single-source-of-truth action",
			KeysMac:   []string{"⌘", "G"},
			KeysOther: []string{"Ctrl", "G"},
		},
	}
	a := testApp(t, testOrb(State{Self: self, Up: true, Actions: actions}, Home{Machines: machines(0)}, nil))
	tt := ui.NewTester(a.view, 1080, 760)
	tt.Frame()
	a.shortcutsOpen = true
	a.bump()
	tt.Frame()
	if !tt.HasText("Ghostty Polish") || !tt.HasText("Single-source-of-truth action") {
		t.Fatalf("shortcutsSheet did not render State.Actions: %q", tt.Texts())
	}
}

func TestUsageListsEveryAccountTheConversationsFirst(t *testing.T) {
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "x", Peer: self, Loaded: true, Model: "anthropic/claude-opus-5-5",
		Usage: &Usage{Plan: "max", Windows: []Window{{Name: "5h", Left: 42}}}}}}, Home{Machines: machines(2)}, nil)
	a := testApp(t, o)
	*a.providerPage(self) = providerPage{loaded: true, accounts: demoAccounts(), read: time.Now().UnixMilli()}
	cur, others, summary := a.usageAccounts(o.tab("x"))
	if cur == nil || cur.provider != "Anthropic" || cur.plan != "Max" || cur.name != "alex@acme.dev" || windowUsed(cur.windows[0]) != 58 {
		t.Fatalf("the conversation's account: %+v", cur)
	}
	if len(others) != 4 || others[0].name != "alex@personal.dev" || others[1].provider != "OpenAI Codex" {
		t.Fatalf("the other accounts: %+v", others)
	}
	// An account with no window read says so on its row.
	if others[3].provider != "Mistral" || len(others[3].windows) != 0 || others[3].note != "no limits reported" {
		t.Fatalf("the account without windows: %+v", others[3])
	}
	if summary != "5 accounts on 4 providers · read just now" {
		t.Fatalf("summary %q", summary)
	}
	// Machines is part of Mitosis now: no section of its own, its devices counted on Mitosis.
	if slices.ContainsFunc(settingsSections, func(x settingsSection) bool { return x.kind == "machines" }) {
		t.Fatal("Settings still has a Machines section")
	}
	if n, _ := a.navCount("mitosis"); n != "3 devices" {
		t.Fatalf("Mitosis counts %q", n)
	}
	a.stack = []screen{{kind: "mitosis", peer: self}}
	tt := ui.NewTester(a.view, 1280, 1400)
	frames(tt, o)
	for _, want := range []string{"devices · ", "this computer · orb", "sync", "pair a device", "Shared files", "browse ›"} {
		if !tt.HasText(want) {
			t.Fatalf("Mitosis lacks %q: %q", want, tt.Texts())
		}
	}
}
