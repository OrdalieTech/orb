package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Orb is the app's side of `orb app`, the view every Orb app draws (mitosis/view): what it shows,
// kept as the view sends it, and the intents it sends back. Its fields are read and written on the
// main thread only.
type Orb struct {
	win         *mygo.Window
	state       State
	home        Home
	rows        map[string][]Row           // each followed conversation's rows, as the view last patched them
	rowRev      map[string]*ui.Signal[int] // only the mounted transcript and its Overview preview follow this signal
	alert       func(tab, title, text string)
	visible     bool
	suspended   bool // minimized or hidden, not just unfocused
	shown       []string
	activeCount int       // active panes precede inert previews in shown
	began       time.Time // when the app started
	running     string    // the orb `orb app` runs, once started

	mu       sync.Mutex // guards what the reader and the askers share
	in       *os.File
	asked    int
	replies  map[string]chan reply
	ready    chan struct{} // closed once win is set: what `orb app` says waits for it
	later    func(func())  // takes what update runs in place of the window, for tests
	rpcSeq   int           // incremented on main thread whenever an explicit RPC reply completes (then())
	onUpdate func()        // called on main thread after update runs fn, to bump reactive view
}

func (o *Orb) post(fn func()) {
	if o.later != nil {
		o.later(fn)
		return
	}
	o.win.Update(fn)
}

func (o *Orb) update(fn func()) {
	o.post(func() {
		fn()
		if o.onUpdate != nil {
			o.onUpdate()
		}
	})
}

func (o *Orb) rowRevision(id string) *ui.Signal[int] {
	if o.rowRev == nil {
		o.rowRev = make(map[string]*ui.Signal[int])
	}
	if o.rowRev[id] == nil {
		o.rowRev[id] = ui.NewSignal(0)
	}
	return o.rowRev[id]
}

type reply struct {
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
}

// MCPServer is an MCP server configured on a machine, as `do: "mcp"` returns it.
type MCPServer struct {
	Name        string   `json:"name"`
	Transport   string   `json:"transport"`
	Target      string   `json:"target"`
	URL         string   `json:"url,omitempty"`
	Command     string   `json:"command,omitempty"`
	Args        []string `json:"args,omitempty"`
	Enabled     bool     `json:"enabled"`
	OAuth       bool     `json:"oauth,omitempty"`
	SignedIn    bool     `json:"signed_in,omitempty"`
	Synced      bool     `json:"synced,omitempty"`
	Description string   `json:"description,omitempty"`
	Exposure    string   `json:"exposure,omitempty"`
	Headers     []string `json:"headers,omitempty"`
}

// device is what the view calls this machine.
const device = "this computer"

func newOrb(alert func(tab, title, text string)) *Orb {
	o := &Orb{alert: alert, rows: map[string][]Row{}, replies: map[string]chan reply{}, began: time.Now(), ready: make(chan struct{})}
	o.state.Summary = "starting Mitosis…"
	go o.run()
	return o
}

// open gives the Orb the window it draws in.
func (o *Orb) open(win *mygo.Window) {
	o.win = win
	close(o.ready)
}

// binary is $ORB, else the orb this app carries, else the one on PATH.
func binary() string {
	if p := os.Getenv("ORB"); p != "" {
		return p
	}
	name := "orb"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if dir, err := mygo.App.Path(mygo.PathResources); err == nil {
		if p := filepath.Join(dir, "bin", name); executable(p) {
			return p
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return name
}

func executable(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && (runtime.GOOS == "windows" || st.Mode()&0o111 != 0)
}

// run keeps `orb app` running for as long as the app lives; one that ends starts again, hears what
// this side shows, and sends everything again.
func (o *Orb) run() {
	wait := time.Second
	for {
		began := time.Now()
		err := o.serve()
		<-o.ready
		o.mu.Lock()
		o.in = nil
		for id, r := range o.replies {
			r <- reply{Error: "Orb restarted"}
			delete(o.replies, id)
		}
		o.mu.Unlock()
		// One that keeps failing is started less and less often, and says why.
		if time.Since(began) > 30*time.Second {
			wait = time.Second
		}
		o.update(func() { o.state.Up, o.state.Summary = false, "orb app ended: "+err.Error() })
		time.Sleep(wait)
		wait = min(wait*2, 30*time.Second)
	}
}

// tail keeps the end of what a process wrote, to say why it ended.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	t.b = t.b[max(len(t.b)-512, 0):]
	return len(p), nil
}

func (t *tail) last() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(string(t.b)), "\n")
	return lines[len(lines)-1]
}

func (o *Orb) serve() error {
	cmd := exec.Command(binary(), "app", "--name", device)
	cmd.Env = environment()
	cmd.Dir, _ = os.UserHomeDir()
	errs := &tail{}
	cmd.Stderr = errs
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	<-o.ready
	// On the main thread, so a `show` the view sends meanwhile cannot overtake this one.
	mygo.RunOnMain(func() {
		o.mu.Lock()
		o.in = in.(*os.File)
		o.mu.Unlock()
		o.send("hello", "budget", 4)
		o.send("visible", "on", o.visible)
		o.sendShown()
		o.running = cmd.Path
		o.win.Invalidate()
	})
	// A line is as long as what it carries: a whole conversation, after hello or earlier messages.
	lines := bufio.NewReaderSize(out, 64<<10)
	for {
		line, err := lines.ReadBytes('\n')
		if len(line) > 0 {
			o.heard(line)
		}
		if err != nil {
			break
		}
	}
	_ = cmd.Process.Kill()
	err = cmd.Wait()
	if why := errs.last(); why != "" {
		return errors.New(why)
	}
	if err == nil {
		err = errors.New("it stopped")
	}
	return err
}

func (o *Orb) heard(line []byte) {
	var m struct {
		T    string `json:"t"`
		ID   string `json:"id"`
		Tab  string `json:"tab"`
		At   int    `json:"at"`
		Rows []Row  `json:"rows"`
	}
	if json.Unmarshal(line, &m) != nil {
		return
	}
	switch m.T {
	case "reply":
		var r reply
		_ = json.Unmarshal(line, &r)
		o.mu.Lock()
		c := o.replies[m.ID]
		delete(o.replies, m.ID)
		o.mu.Unlock()
		if c != nil {
			c <- r
		}
	case "state":
		var s State
		_ = json.Unmarshal(line, &s)
		o.update(func() {
			o.state = s
			if len(o.rows)+len(o.rowRev) > 0 {
				open := make(map[string]bool, len(s.Tabs))
				for _, t := range s.Tabs {
					open[t.ID] = true
				}
				for id := range o.rows {
					if !open[id] {
						delete(o.rows, id)
					}
				}
				for id := range o.rowRev {
					if !open[id] {
						delete(o.rowRev, id)
					}
				}
			}
		})
	case "home":
		// Whole each time, and never decoded into what the window draws: the view leaves out what is false.
		var home Home
		_ = json.Unmarshal(line, &home)
		o.update(func() { o.home = home })
	case "rows":
		o.post(func() {
			rows := o.rows[m.Tab]
			rev := o.rowRevision(m.Tab)
			next := rev.Peek() + 1
			for i := range m.Rows {
				m.Rows[i].patch = next
			}
			at := min(max(0, m.At), len(rows))
			if at == 0 {
				o.rows[m.Tab] = m.Rows
			} else {
				if end := at + len(m.Rows); end < len(rows) {
					clear(rows[end:])
				}
				o.rows[m.Tab] = append(rows[:at], m.Rows...)
			}
			rev.Set(next)
		})
	case "alert":
		var a struct{ Tab, Title, Text string }
		_ = json.Unmarshal(line, &a)
		o.update(func() { o.alert(a.Tab, a.Title, a.Text) })
	}
}

// intent is an intent's fields, given as name, value pairs.
func intent(name string, args []any) map[string]any {
	m := map[string]any{"do": name}
	for i := 0; i+1 < len(args); i += 2 {
		m[args[i].(string)] = args[i+1]
	}
	return m
}

func (o *Orb) write(m map[string]any) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.in == nil {
		return errors.New("Orb is not running yet")
	}
	_, err = o.in.Write(append(b, '\n'))
	return err
}

// send asks the view something it does at once or on its own time; nothing comes back.
func (o *Orb) send(name string, args ...any) { _ = o.write(intent(name, args)) }

// ask asks the view something and waits for its reply; never on the main thread.
func (o *Orb) ask(name string, args ...any) (json.RawMessage, error) {
	return o.request(name, args...)()
}

// request sends an ask at once, in order with every intent sent before and after it, and returns
// the wait for its reply: an ask written from a goroutine of its own could land after a send that
// followed it (a queued message after the steer typed next).
func (o *Orb) request(name string, args ...any) func() (json.RawMessage, error) {
	o.mu.Lock()
	o.asked++
	id := strconv.Itoa(o.asked)
	c := make(chan reply, 1)
	o.replies[id] = c
	o.mu.Unlock()
	m := intent(name, args)
	m["id"] = id
	if err := o.write(m); err != nil {
		o.mu.Lock()
		delete(o.replies, id)
		o.mu.Unlock()
		return func() (json.RawMessage, error) { return nil, err }
	}
	return func() (json.RawMessage, error) {
		select {
		case r := <-c:
			if r.Error != "" {
				return nil, errors.New(r.Error)
			}
			return r.Result, nil
		case <-time.After(askLimit(name)):
			o.mu.Lock()
			delete(o.replies, id)
			o.mu.Unlock()
			return nil, errors.New("no answer")
		}
	}
}

// askLimit is how long an ask waits: the view's own limit for the slow ones (an update downloads
// for up to 5 minutes then restarts; a join waits for the other device's yes), 2 minutes otherwise.
func askLimit(name string) time.Duration {
	switch name {
	case "update":
		return 8 * time.Minute
	case "join":
		return 11 * time.Minute
	}
	return 2 * time.Minute
}

// then asks on a goroutine of its own and hands the reply, decoded into a T, to done on the main thread.
func then[T any](o *Orb, done func(T, error), name string, args ...any) {
	wait := o.request(name, args...)
	go func() {
		var v T
		raw, err := wait()
		if err == nil && len(raw) > 0 && string(raw) != "null" {
			err = json.Unmarshal(raw, &v)
		}
		o.update(func() {
			o.rpcSeq++
			done(v, err)
		})
	}()
}

func (o *Orb) setVisible(on bool) {
	if on != o.visible {
		o.visible = on
		o.send("visible", "on", on)
	}
	if on && o.suspended {
		o.suspended = false
		o.sendShown()
	}
}

func (o *Orb) suspend() {
	o.setVisible(false)
	if !o.suspended {
		o.suspended = true
		o.send("show")
	}
}

func (o *Orb) show(tabs []string, active int) {
	if active != o.activeCount || !slices.Equal(tabs, o.shown) {
		o.shown, o.activeCount = tabs, active
		o.sendShown()
	}
}

func (o *Orb) sendShown() {
	if !o.suspended {
		o.send("show", "tabs", o.shown[:o.activeCount], "preview", o.shown[o.activeCount:])
	}
}

func (o *Orb) tab(id string) *Tab {
	for i := range o.state.Tabs {
		if o.state.Tabs[i].ID == id {
			return &o.state.Tabs[i]
		}
	}
	return nil
}

func (o *Orb) machine(id string) *Machine {
	for i := range o.home.Machines {
		if o.home.Machines[i].ID == id {
			return &o.home.Machines[i]
		}
	}
	return nil
}

// hue is what a machine's sessions are told apart by: 0 for auto (ink on this computer), 1 to 8
// for a pinned or peer hue, as the view assigns them.
func (o *Orb) hue(peer string) int {
	if m := o.machine(peer); m != nil && m.Hue > 0 {
		return m.Hue
	}
	if peer == "" || peer == o.state.Self {
		return 0
	}
	return 1
}

// environment is the login shell's: an app opened from the Finder or a desktop launcher gets a bare
// PATH, and the Orbs this machine's Mitosis starts, when this app starts it, run with what the
// terminal has. Reading it takes the shell's startup (a third of a second or more), so `orb app`
// starts with the one the last launch read, kept private in the user's cache, while this launch
// reads it again for the next: a changed profile counts from the launch after.
var environment = sync.OnceValue(func() []string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return loginEnv("")
	}
	kept := filepath.Join(dir, "orb", "login-env")
	if b, err := os.ReadFile(kept); err == nil && len(b) > 0 {
		go loginEnv(kept)
		return strings.Split(string(b), "\x00")
	}
	return loginEnv(kept)
})

// loginEnv reads the login shell's environment, and keeps it at kept when it is not empty.
func loginEnv(kept string) []string {
	env := os.Environ()
	shell := os.Getenv("SHELL")
	if runtime.GOOS == "windows" || shell == "" {
		return env
	}
	cmd := exec.Command(shell, "-ilc", "printf '\\0\\0'; env -0")
	cmd.WaitDelay = time.Second
	done := time.AfterFunc(5*time.Second, func() { _ = cmd.Process.Kill() })
	out, err := cmd.Output()
	done.Stop()
	// What the shell's startup printed comes before the marker.
	_, vars, ok := strings.Cut(string(out), "\x00\x00")
	if err != nil || !ok {
		return env
	}
	vars = strings.TrimSuffix(vars, "\x00")
	if kept != "" && os.MkdirAll(filepath.Dir(kept), 0o700) == nil {
		_ = os.WriteFile(kept, []byte(vars), 0o600)
	}
	return strings.Split(vars, "\x00")
}
