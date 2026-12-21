package main

import (
	"cmp"
	"iter"
	"maps"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// screen is a screen above Home and its conversations; the zero screen is them.
type screen struct {
	kind      string // general · mitosis · invite · join · providers · vendor · plugins
	peer, arg string // the machine it shows; a provider, a folder or a code
}

// picker is a choice list rising from the bottom: places, menus, confirmations all use it.
type picker struct {
	title    string
	options  []string
	hues     []int // optional per-option machine hue (>= 0 draws where square, -1 none)
	selected string
	pick     func(string)
	at       *ui.Element // the trigger it opens out of; none, a dialog
}

// renaming is a name to change, with the current one ready to edit: in its tab (row, the tab's
// id), else in a sheet.
type renaming struct {
	name, row string
	apply     func(string)
	took      bool // its field took the keys: losing them saves it
}

// pendingAttachment is a dropped or pasted file/image waiting to be sent with the next message.
type pendingAttachment struct {
	id        string
	name      string
	path      string     // resolved path on the target machine once attach completes
	thumb     *ui.Bitmap // optional thumbnail for image files
	uploading bool
}

// app is everything the window shows that the view does not say: where it is, each conversation's
// draft, the sheets open.
type app struct {
	o                 *Orb
	stack             []screen
	tab               string                         // the conversation shown, "" for Home
	allOpen           bool                           // Home shows every open conversation, not the first few
	target            [2]string                      // the machine and folder Home's next message starts in; none, this computer
	instant           bool                           // a key acted: the frame shows what it did at once, nothing a key does animates
	scale             float32                        // the window's zoom (⌘= ⌘- ⌘0), 0 for 1
	appearanceLoaded  bool                           // the first state supplied the window's preferences
	themeMode         string                         // auto, light or dark
	splitOpacity      *ui.Signal[float64]            // shared by retained split panes
	navMode           string                         // "" | "topbar" | "sidebar"
	sidebarSide       string                         // "" | "left" | "right"
	sidebarWidth      int                            // minSidebarWidth..maxSidebarWidth (0 = defaultSidebarWidth)
	sidebarHideRecent bool                           // true hides the Recent section in sidebar
	sidebarCollapsed  bool                           // collapsed to 42px vertical channel rail
	sidebarPeer       string                         // optional device filter inside sidebar
	sbHover           bool                           // the pointer is over the sidebar: its order holds
	sbHeld            []string                       // the sidebar's order as last shown, which holds while sbHolding
	sbKnown           map[string]bool                // the rows the sidebar listed already: only a new one fades in
	olderAt           int                            // how many entries Home held when older ones were last asked for; -1 for none
	tidied            map[string]bool                // rows archived here, out of the list before Home says so
	unarchive         *archivedRow                   // the row just archived, which `Archived · undo` brings back for 5 s
	restored          *archivedRow                   // the row just brought back, in its place until Home lists it again
	setBadge          func(n int)                    // shows n on the app's icon, none at zero; nil until the app runs
	badge             int                            // the count the icon shows, -1 before the first
	deleting          string                         // the row whose subtitle asks `Delete forever?`
	olderFound        foundOlder                     // what the view found over every conversation for the search panel
	clientSince       map[string]int64               // when each file or terminal tab opened, its place in the sidebar
	usageOpen         bool                           // the main pane shows Usage (活動限界)
	usageOpened       time.Time                      // when Usage last opened: its orbits draw in once per opening
	usageInstant      bool                           // Usage was opened often: it shows at once
	overviewSeen      bool                           // the roster opened once this session: later openings are instant
	overviewSel       int                            // the roster's selected row
	overviewQuery     string                         // what / typed to filter the roster
	overviewFiltering bool                           // the roster's filter has the keys
	later             map[string]string              // a tab's question put off with esc, by its ask's ID
	routeStop         int                            // the new conversation's route stop ⇥ is on
	routeKeyed        bool                           // ⇥ has moved through the route, so its stop shows as focused
	routeWhere        ui.Element                     // the route's device stop, which its picker opens from
	routeModel        ui.Element                     // and its model stop
	entering          style.Attr                     // how the tile being built shows what it switched to
	rev               *ui.Signal[int]                // bumped when state changes to re-run dynamic view
	veils             *ui.Signal[int]                // windows open over the app (Settings, a centred dialog); the app blurs under them
	sigs              map[string]*ui.Signal[string]  // cached text-input signals keyed by id
	drafts            map[string]string              // each conversation's draft, "" for Home's
	pillFly           map[string]*stepFly            // each tab's pill step and the one before, for its flight
	attachments       map[string][]pendingAttachment // per-tab pending attachments, "" for Home
	attachSeq         int                            // monotonic id for pendingAttachment
	focus             int                            // asked to focus the prompt box, each time it grows
	typed             string                         // printable text typed while unfocused, forwarded into the active prompt box
	lastSel           string                         // latest non-empty text selection in a turn or file editor
	lastSelTab        string                         // tab/pane ID that owns lastSel
	selSeen           bool                           // true if any selectable element had a selection this frame
	picker            *picker
	rename            *renaming
	root              *tile                 // the active workspace's tile tree (or Home leaf when a.home)
	active            *tile                 // the tile the keys act on; a.tab is its conversation
	workspaces        []*workspace          // Arc-style top-level tabs, each owning its own split tree
	activeWS          int                   // index into workspaces
	home              bool                  // true when showing Home (ORB) instead of a workspace
	wsSeq             int                   // monotonic id generator for workspaces
	wsTabEls          map[string]ui.Element // workspace tab elements for ScrollIntoView
	wsLastScrolledID  string                // last active workspace id scrolled into view
	building          *tile                 // the tile being built
	corner            bool                  // it reaches the window's top right, where the window's controls are
	left              bool                  // or its top left, where the traffic lights are
	narrow            bool                  // it is too narrow for its bar's details
	tight             bool                  // and for its gauges: a column among four or five
	barHover          bool                  // the pointer is on its bar, which shows its controls
	tools             bool                  // they are drawn: left of its readings, which then stay put
	dragging          bool                  // something is dragged: the tiles show where it would drop
	dragNow           bool                  // a source said so in this frame
	linger            int                   // frames the tiles keep taking a drop after the drag, which arrives after release
	morph             time.Time             // until when the tiles glide to new places
	zoomed            *tile                 // the tile shown alone, nil for the layout
	savedTiles        []byte                // the layout as last saved
	tileClock         *ui.Context
	cancelTileSave    func()
	model             string            // the conversation whose model sheet shows, next for a machine's default
	defaultOf         string            // that machine
	fresh             *Tab              // what a new conversation starts on: this computer's models and default, nil until read
	reading           map[string]*Tab   // in-flight default lookup per machine
	viewing           [2]string         // an image shown whole: its reference and conversation
	viewRefs          []string          // all image references in the conversation for gallery navigation
	viewLabels        []string          // display labels aligned with viewRefs
	viewIndex         int               // current index in viewRefs
	viewZoom          viewerZoom        // how far the image shown whole is zoomed and panned
	assetsOpen        map[string]bool   // per-tab open state of the in-conversation assets tray
	assetsFilter      string            // active filter in assets tray: all · media · files
	notice            string            // one line that fades: copied, or why something failed
	noticeSeq         int               // guards toast expiry timers against stomping newer notices
	noticeTTL         time.Duration     // optional override for toast auto-dismissal (0 = default 3s/4.5s)
	undo              func()            // what takes back what it says, while it shows
	shells            map[string]*shell // each conversation's terminal, while it lives
	defaults          map[string]*Tab   // what a new conversation on each machine starts on, as it last said

	expanded        map[string]bool                   // the actions open, by tab and key
	activityToggled map[string]int                    // per-tab disclosure revision of the live activity bar
	details         map[string]*actionDetail          // what an open action was given and returned
	procsOpen       map[string]bool                   // the process list as the pill last toggled it, by tab; absent shows it by itself
	procPrev        map[string][]liveProcess          // each tab's processes as last shown, to tell which just finished
	procEnded       map[string]map[string]liveProcess // each tab's finished processes that linger with 完了
	wasWorking      map[string]bool                   // each tab was working when its dock was last made
	newMsg          map[string]string                 // the message whose start the new message chip goes to, by tab
	newCount        map[string]int                    // how many new messages the chip stands for, by tab
	lastRow         map[string]string                 // each tab's last row as its dock last saw it, to tell what arrived
	sentTexts       map[string]map[string]bool        // what the person sent from here, by tab, not yet landed in its log
	transcripts     map[string]*transcriptList        // each shown conversation's log
	clock           func() time.Time                  // the window's clock, which a test's tester moves
	windowWidth     func() float32                    // the window's width, read reactively
	settingsNavOpen bool                              // a narrow Settings shows its nav, not a section's page
	pics            map[string]*ui.Bitmap             // pictures by reference and size
	svgs            map[string]*ui.SVG                // parsed vector SVGs by reference and size
	loading         map[string]bool                   // pictures asked for

	query            string                     // the model sheet's search
	modelProvider    string                     // selected provider filter inside modelSheet
	modelScroll      *ui.ScrollState            // persistent ScrollState for modelSheet list (never resets on updates/hover)
	modelAnchor      ui.Rect                    // frozen screen rect of the trigger when modelSheet opened (never jumps!)
	modelFilterRev   *ui.Signal[int]            // bumped on search/provider/reasoning changes inside persistent modelSheet
	modelPickSig     *ui.Signal[int]            // reactive keyboard highlight index (zero row teardown on move/hover!)
	overlayFilterRev *ui.Signal[int]            // bumped on search/nav inside persistent palette/launcher/explorer/shortcuts/picker
	scrolls          map[string]*ui.ScrollState // persistent ScrollState by key (Home, Overview, Settings, Palette, Launcher, Explorer, Shortcuts, Files)
	anchorCache      map[*ui.Element]ui.Rect    // last non-zero measured bounds per popover anchor
	accounts         []Account                  // the accounts of the machine the model sheet shows
	accountsOf       string                     // that machine
	providers        []Provider                 // the providers of the machine the model sheet shows
	providersOf      string                     // that machine
	dismissedBlue    map[string]bool            // tabs whose PATTERN BLUE banner was dismissed while acting
	hiddenPeers      map[string]bool            // peers hidden from the Home peer grid
	showHiddenPeers  bool                       // whether hidden peers are currently revealed in the Home peer grid
	onboardDismissed bool                       // user dismissed the centered Home onboarding card
	found            map[string][]Completion    // each conversation's @ completions
	foundFor         map[string]string          // the @ token they were asked for
	focused          int                        // the last focus request the prompt box took
	path             string                     // what filters the explorer, or a path typed into it
	dir              Dirs                       // the folder it shows
	dirOf            string                     // on that machine
	dirErr           string                     // why it could not list it
	exploring        string                     // the machine the explorer shows, "" closed
	palette          bool                       // Go to (⌘K) shows
	search           string                     // what it looks for
	pick             int                        // the line ↩ chooses
	showArchived     bool                       // Go to (⌘K): whether archived threads are shown
	archived         []Entry                    // Go to (⌘K): archived threads fetched via threads.archived
	archivedLoading  bool                       // Go to (⌘K): true while fetching archived threads
	listing          time.Time                  // until when a tab shown waits for the view to list it
	answered         string                     // the pairing claim answered, until the view drops it
	keyed            bool                       // what shows now was opened by a key, so it shows at once
	carded           bool                       // the start screen's title has wiped in, once a launch
	opening          string                     // the thread being opened, until its Orb answers
	overview         bool                       // live agent grid view (pinch out or ⌘G)
	overviewFilter   string
	dataRev          *ui.Signal[int] // bumped on background Mitosis updates without disturbing open overlays
	homeTile         *tile           // persistent tile backing Home inside the carousel rail
	wide             bool
	carouselOff      bool                       // disables the wide single-pane horizontal workspace carousel
	carouselScroll   *ui.ScrollState            // persistent native MyGo 1.0 ScrollSnap state for the carousel rail
	carouselCards    []ui.Element               // persistent card elements inside the native ScrollSnap rail
	carouselTargets  []float32                  // exact centered scrollX target for each workspace on the rail
	carouselPitch    float32                    // nominal cardW + gap for current carousel rail
	carouselTarget   int                        // >=0 while a programmatic ScrollIntoView glide is in flight (-1 when idle)
	carouselActiveWS *ui.Signal[int]            // reactive active workspace index (toggles side click-covers with zero card rebuild)
	carouselMountWS  *ui.Signal[int]            // deferred mount center (updates after glide lands -> zero mid-glide stutter)
	cardClickRev     map[string]int             // per-card click revision so clicking inside card i only refreshes card i
	chatClickRev     map[string]int             // per-chat click revision so clicking inside chat transcript refreshes only that transcript
	carouselNeighbor bool                       // true while building an unfocused neighbor workspace on the carousel rail
	carouselRoot     *tile                      // workspace root currently being rendered inside a carousel card
	chatScrolls      map[string]*ui.ScrollState // persistent per-tab transcript ScrollState (survives focus/workspace switches)
	keepPromptFocus  bool                       // preserves prompt focus across reactive a.rev rebuilds
	themeRefocus     bool                       // Settings' Theme key takes the focus back once the window redraws in the new theme
	promptEl         ui.Element                 // active conversation's TextArea element for post-rebuild focus restoration
	pinchScale       float32                    // live cumulative trackpad pinch scale (1.0 at rest)
	pinchAt          time.Time                  // timestamp of last trackpad InputZoom event
	pinchCool        time.Time                  // short cooldown after pinch commits so momentum doesn't re-trigger

	// Generalized file & standalone terminal tabs
	files       map[string]*filePaneState
	terms       map[string]*termPaneState
	termSeq     int
	recentFiles []recentFile
	draftSeq    int                     // numbers the drafts' tabs
	earlier     map[string]*earlierLoad // earlier messages asked for, by tab
	earlierRev  *ui.Signal[int]         // what the earlier messages controls follow
	carets      map[string]int          // where each file closed had its caret, which it reopens at

	// Go to and New tab share one dialog and one file browser.
	launcher         launcherState
	shortcutsOpen    bool // ? / ⌘/ keyboard shortcuts sheet
	shortcutsQuery   string
	shortcutsFocused bool

	// Picker keyboard selection index
	pickerPick int

	// Model sheet keyboard selection index
	modelPick int

	// Explorer file+folder list & keyboard selection
	dirFiles FSList
	dirPick  int

	// Inline message editing
	editingTab   string
	editingEntry string
	editingText  string
	editingFocus bool

	// Auto-update & manual update
	upd              updateState
	menuCheckUpdates *mygo.MenuItem
}

// cmd is the key that goes with the app's shortcuts: Command on macOS, Control elsewhere.
var cmd = func() ui.Modifiers {
	if runtime.GOOS == "darwin" {
		return ui.Super
	}
	return ui.Ctrl
}()

func (a *app) top() screen {
	if len(a.stack) == 0 {
		return screen{}
	}
	return a.stack[len(a.stack)-1]
}

func (a *app) push(s screen) { reread(); a.fresh = nil; a.stack = append(a.stack, s) }
func (a *app) back() {
	reread()
	a.fresh = nil
	a.stack = a.stack[:max(len(a.stack)-1, 0)]
	if len(a.stack) == 0 {
		a.focus++ // back in the tiles, the focused one's prompt box has the keys again
	}
}

// next is the model sheet of a machine's default: what a new conversation there starts on.
const next = "next"

// starts is what a new conversation on this computer starts on, read once Mitosis is up and again
// after another screen or conversation showed (Providers signs in; a conversation's model change
// becomes the default).
func (a *app) starts() *Tab {
	if a.fresh == nil && a.o.state.Up {
		a.readDefault(a.o.state.Self)
	}
	return a.fresh
}

// readDefault reads what a new conversation on a machine starts on: its models, the default and
// the default's reasoning. A machine that cannot say leaves the model to Providers, until the next read.
func (a *app) readDefault(peer string) {
	if peer == "" || a.reading[peer] != nil {
		return
	}
	if a.reading == nil {
		a.reading = map[string]*Tab{}
	}
	t := &Tab{Peer: peer, Where: device}
	a.reading[peer] = t
	then(a.o, func(r struct {
		Models, Levels    []string
		Default, Thinking string
	}, err error) {
		if a.reading[peer] != t {
			return
		}
		delete(a.reading, peer)
		t.Model, t.Models, t.Thinking, t.Levels, t.Loaded = r.Default, r.Models, r.Thinking, r.Levels, err == nil
		if peer == a.o.state.Self {
			a.fresh = t
		} else {
			t.Where = a.machineName(peer)
		}
		a.defaults[peer] = t
	}, "models", "machine", peer)
}

// nextOn is what a new conversation on a machine starts on, as it last said; until it says, a
// stand-in the model sheet fills.
func (a *app) nextOn(peer string) *Tab {
	if peer == a.o.state.Self {
		if t := a.starts(); t != nil {
			return t
		}
	}
	if t := a.defaults[peer]; t != nil {
		return t
	}
	t := &Tab{Peer: peer, Where: device}
	if peer != a.o.state.Self {
		t.Where = a.machineName(peer)
	}
	return t
}

// makeDefault makes a model, at a reasoning level ("" keeps the level), the default for new
// conversations on a machine.
func (a *app) makeDefault(peer, model, level string) {
	for _, t := range []*Tab{a.defaults[peer], a.fresh} {
		if t != nil && t.Peer == peer {
			t.Model, t.Thinking = model, cmp.Or(level, t.Thinking)
		}
	}
	then(a.o, func(_ struct{}, err error) {
		if err != nil {
			a.say(err.Error())
		}
		delete(a.reading, peer)
		a.readDefault(peer)
	}, "default", "machine", peer, "name", model, "level", level)
}

// show shows a conversation by its tab id, Home for "", closing any screen above them: in the
// workspace that has it, else as a new top-level workspace tab.
func (a *app) show(tab string) {
	a.showTab(tab, true)
}

func (a *app) showTab(tab string, focusPrompt bool) {
	a.overview = false
	a.stack, a.fresh = nil, nil
	a.listing = time.Now().Add(5 * time.Second)
	if tab == "" {
		a.showHome(focusPrompt)
		return
	}
	if i, t := a.workspaceOf(tab); i >= 0 {
		a.selectWorkspace(i, focusPrompt)
		a.activate(t)
		return
	}
	a.syncWorkspace()
	leaf := &tile{tab: tab, tabs: []string{tab}}
	ws := a.newWorkspace(leaf)
	a.workspaces = append(a.workspaces, ws)
	a.home = false
	a.activeWS = len(a.workspaces) - 1
	a.root = ws.root
	a.active = ws.active
	a.tab = a.active.tab
	a.zoomed = nil
	if focusPrompt {
		a.focus++
	}
}

// say shows a line for a moment.
func (a *app) say(s string) { a.offer(s, nil) }

// dismissNotice clears the current toast immediately and cancels any pending expiry timer.
func (a *app) dismissNotice() {
	a.noticeSeq++
	if a.notice == "" && a.undo == nil {
		return
	}
	a.notice, a.undo = "", nil
	a.bump()
}

// offer shows a line with what takes it back, and auto-dismisses cleanly with a UI bump.
func (a *app) offer(s string, undo func()) {
	a.noticeSeq++
	seq := a.noticeSeq
	a.notice, a.undo = s, undo
	a.bump()
	dur := a.noticeTTL
	if dur <= 0 {
		dur = 3 * time.Second
		if undo != nil {
			dur = 4500 * time.Millisecond
		}
	}
	time.AfterFunc(dur, func() {
		if a.o == nil || a.o.win == nil {
			return
		}
		a.o.win.Update(func() {
			if a.noticeSeq == seq && a.notice != "" {
				a.notice, a.undo = "", nil
				a.bump()
			}
		})
	})
}

func (a *app) view() {
	size := ui.Current().Size()
	a.windowWidth = func() float32 { return size.Get().Width }
	if a.rev == nil {
		a.rev = ui.NewSignal(0)
	}
	if a.dataRev == nil {
		a.dataRev = ui.NewSignal(0)
	}
	if a.veils == nil {
		a.veils = ui.NewSignal(0)
	}
	if a.o != nil && a.o.onUpdate == nil {
		a.o.onUpdate = a.bumpData
	}
	c := ui.Current()
	a.tileClock = c
	bindClickBridge(c, a.bumpCard)
	theme()
	a.splitOpacity = ui.NewSignal(0.0)
	o := a.o
	a.syncStateForFrame()

	// Persistent window root (never destroyed on a.rev or a.dataRev bumps): keeps the native
	// ScrollSnap carousel rail permanently mounted at 120Hz while Top Bar, panes, and overlays
	// update cleanly in their own isolated reactive scopes.
	rootBg := func() style.Color {
		_ = a.bothRev()
		if c.Theme().Dark {
			return dark.bg
		}
		return light.bg
	}
	root := ui.Column().Style(
		style.Width(style.Fill),
		style.Height(style.Fill),
		style.Background(rootBg),
		style.LineHeight(1.45),
		// Under a window's veil the app blurs, so the window is the clearest thing on screen.
		style.Blur(func() float32 {
			if a.veils.Get() > 0 {
				return 10
			}
			return 0
		}),
	).OnPinch(func(ev ui.Pinch) {
		a.onPinch(ev.Scale)
	}).ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputKeyDown && ev.Mods == cmd && !a.overlayOrEditOpen() &&
			ev.Code >= ui.CodeDigit1 && ev.Code <= ui.CodeDigit9 &&
			(ev.Key < ui.Key1 || ev.Key > ui.Key9) && ev.Key != ui.KeyQuote {
			a.showTabIndex(int(ev.Code - ui.CodeDigit1))
			a.bump()
			return
		}
		if ev.Kind == ui.InputText && ev.Text == "?" &&
			!c.FocusTakesText() &&
			!a.overview && a.picker == nil && !a.palette && !a.launcher.open && !a.shortcutsOpen &&
			a.exploring == "" && a.model == "" && a.rename == nil && a.viewing[0] == "" &&
			len(a.stack) == 0 && a.editingEntry == "" && !isClientTab(a.tab) &&
			(a.active == nil || (!a.active.shell && !a.active.boxAt.FocusWithin())) &&
			(a.tab == "" || o.tab(a.tab) == nil || o.tab(a.tab).Ask == nil) {
			a.shortcutsOpen = true
			a.shortcutsQuery = ""
			a.shortcutsFocused = false
			a.bump()
			return
		}
		if ev.Kind == ui.InputText && ev.Text != "" && ev.Text != " " &&
			!c.FocusTakesText() &&
			!a.overview && a.picker == nil && !a.palette && !a.launcher.open && !a.shortcutsOpen && a.exploring == "" && a.model == "" &&
			a.rename == nil && a.viewing[0] == "" && len(a.stack) == 0 && a.editingEntry == "" &&
			!isClientTab(a.tab) &&
			(a.active == nil || (!a.active.shell && !a.active.boxAt.FocusWithin())) &&
			(a.tab == "" || o.tab(a.tab) == nil || o.tab(a.tab).Ask == nil) {
			a.typed += ev.Text
			a.focus++
			a.bump()
		}
	})

	// Leaving a file or draft (another conversation or pane, Home) writes what was typed in it.
	ui.Watch(func() string { _ = a.bothRev(); return a.fileAtHand() }, func(now, before string) {
		if before != "" && before != now {
			a.leaveFile(before)
		}
	})

	root.Children(func() {
		// Global shortcuts + per-rev state housekeeping.
		ui.DynamicOn(a.bothRev, func(int) {
			a.syncStateForFrame()
			a.shortcuts()
			if len(a.stack) > 0 && a.picker == nil && a.rename == nil && a.model == "" {
				ui.Shortcut(0, ui.KeyEscape, func() { a.back(); a.bump() })
			}
		})

		type navShellKey struct {
			sidebar bool
			right   bool
		}
		renderStage := func() {
			// Main Stage: in carousel mode, stageKey excludes rev & activeWS so the native
			// ScrollSnap row stays permanently mounted for smooth 120Hz Metal scrolling & springs!
			ui.DynamicOn(func() stageKey {
				stageW := c.Size().Get().Width - a.sidebarRenderedWidth()
				return a.currentStageKey(stageW, c.Theme().Dark)
			}, func(k stageKey) {
				stageW := c.Size().Get().Width - a.sidebarRenderedWidth()
				if wide := stageW >= carouselMinWidth; wide != a.wide {
					a.wide = wide
					a.syncShownTabs()
				}
				switch k.mode {
				case "overview":
					defer beginClickScope(c, "overview")()
					a.carouselScroll = nil
					a.carouselCards = nil
					a.overviewScreen()
				case "usage":
					defer beginClickScope(c, "usage")()
					a.carouselScroll = nil
					a.carouselCards = nil
					a.usageScreen()
				case "carousel":
					a.renderNativeCarousel(float32(k.winW))
				default:
					defer beginClickScope(c, "plain")()
					a.carouselScroll = nil
					a.carouselCards = nil
					top := a.onScreen()
					if top != a.zoomed {
						a.zoomed = nil
					}
					ui.Column().Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)).Children(func() {
						a.layout(top, true, true)
					})
					a.building = nil
					a.saveTiles()
				}
			})
		}

		type barKey struct {
			rev  int
			dark bool
		}
		ui.DynamicOn(func() navShellKey {
			_ = a.bothRev()
			return navShellKey{sidebar: a.isSidebar(), right: a.sidebarSide == "right"}
		}, func(shell navShellKey) {
			if !shell.sidebar {
				ui.DynamicOn(func() barKey {
					return barKey{a.bothRev(), c.Theme().Dark}
				}, func(barKey) {
					defer beginClickScope(c, "topBar")()
					if !a.overview {
						a.topBar()
					}
				})
				renderStage()
				return
			}
			// The sidebar keeps its rows mounted across updates (they follow the view by
			// themselves); it is built again for a theme or the collapsed rail. Its width is bound.
			type sideKey struct {
				dark      bool
				collapsed bool
				rev       int
			}
			renderSidebar := func() {
				ui.DynamicOn(func() sideKey {
					k := sideKey{dark: c.Theme().Dark, collapsed: a.sidebarCollapsed}
					if a.sidebarCollapsed {
						k.rev = a.bothRev()
					} else {
						_ = a.rev.Get()
					}
					return k
				}, func(sideKey) {
					defer beginClickScope(c, "topBar")()
					a.sidebar()
				})
			}
			ui.Row().Key("sidebar-shell").Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0)).Children(func() {
				if !shell.right {
					renderSidebar()
				}
				ui.Column().Key("sidebar-stage").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(style.Fill), style.Background(style.LightDark(light.panel, dark.panel))).Children(renderStage)
				if shell.right {
					renderSidebar()
				}
			})
		})

		// Persistent overlays: each modal/popover mounts its DialogBase ONCE while open so typing,
		// scrolling, hovering, or background Mitosis updates NEVER tear down DialogBase, jump
		// anchors, reset scroll, or cancel clicks!
		ui.DynamicOn(func() bool {
			_ = a.bothRev()
			return len(a.stack) > 0
		}, func(open bool) {
			if !open {
				return
			}
			a.settingsModal()
		})

		type modelDialogKey struct {
			tab     string
			peer    string
			inStack bool
			dark    bool
		}
		ui.DynamicOn(func() modelDialogKey {
			_ = a.bothRev()
			if a.model == "" {
				return modelDialogKey{}
			}
			t := o.tab(a.model)
			if a.model == next {
				t = a.defaults[a.defaultOf]
			}
			if t == nil {
				return modelDialogKey{}
			}
			return modelDialogKey{tab: a.model, peer: t.Peer, inStack: len(a.stack) > 0, dark: c.Theme().Dark}
		}, func(k modelDialogKey) {
			if k.tab == "" {
				a.model, a.accountsOf, a.providersOf = "", "", ""
				return
			}
			defer beginClickScope(c, "modelSheet")()
			a.modelSheet()
		})

		type openDarkKey struct {
			open bool
			dark bool
		}
		ui.DynamicOn(func() openDarkKey {
			_ = a.bothRev()
			return openDarkKey{open: a.palette || a.launcher.open, dark: c.Theme().Dark}
		}, func(k openDarkKey) {
			if !k.open {
				return
			}
			defer beginClickScope(c, "launcher")()
			open := true
			a.searchWindow(&open, func() {
				ui.DynamicOn(func() bool {
					_ = a.rev.Get()
					return a.palette
				}, a.launcherSheet)
			}, a.closeLauncher)
		})

		ui.DynamicOn(func() openDarkKey {
			_ = a.bothRev()
			return openDarkKey{open: a.shortcutsOpen, dark: c.Theme().Dark}
		}, func(k openDarkKey) {
			if !k.open {
				return
			}
			defer beginClickScope(c, "shortcuts")()
			a.shortcutsSheet()
		})

		type pickerKey struct {
			pk   *picker
			dark bool
		}
		ui.DynamicOn(func() pickerKey {
			_ = a.bothRev()
			return pickerKey{pk: a.picker, dark: c.Theme().Dark}
		}, func(k pickerKey) {
			if k.pk == nil {
				return
			}
			defer beginClickScope(c, "picker")()
			a.pickerSheet()
		})

		type exploreKey struct {
			peer    string
			inStack bool
			dark    bool
		}
		ui.DynamicOn(func() exploreKey {
			_ = a.bothRev()
			return exploreKey{peer: a.exploring, inStack: len(a.stack) > 0, dark: c.Theme().Dark}
		}, func(k exploreKey) {
			if k.peer == "" {
				return
			}
			defer beginClickScope(c, "explorer")()
			a.explorer()
		})

		type renameKey struct {
			r    *renaming
			dark bool
		}
		ui.DynamicOn(func() renameKey {
			_ = a.bothRev()
			if a.rename == nil || a.rename.row != "" {
				return renameKey{}
			}
			return renameKey{r: a.rename, dark: c.Theme().Dark}
		}, func(k renameKey) {
			if k.r == nil {
				return
			}
			defer beginClickScope(c, "rename")()
			a.renameSheet()
		})

		// Successive questions can share an ID. Keep the dialog (and its text field)
		// mounted across unrelated updates, but replace it when the question changes.
		pending := ui.NewMemoFunc(a.pendingInterrupt, func(x, y *interruption) bool { return reflect.DeepEqual(x, y) })
		ui.DynamicOn(pending.Get, func(q *interruption) {
			if q == nil {
				return
			}
			if q.claimant != "" {
				a.pairRequest(Claim{Claimant: q.claimant})
				return
			}
			a.interruptFor(q.ask, q.where, q.title, func(v *string, ticked []string) { o.send("answer", "tab", q.tab, "value", v, "ticked", ticked) }, func() {
				if a.later == nil {
					a.later = map[string]string{}
				}
				a.later[q.tab] = q.ask.ID
			})
		})
		ui.Show(func() bool { _ = a.rev.Get(); return a.viewing[0] != "" }, a.viewer)
		ui.DynamicOn(a.rev.Get, func(int) {
			defer beginClickScope(c, "overlays")()
			a.toast()
		})
	})
}

func (a *app) bothRev() int {
	r := 0
	if a.rev != nil {
		r += a.rev.Get() * 1000003
	}
	if a.dataRev != nil {
		r += a.dataRev.Get()
	}
	return r
}

func (a *app) syncStateForFrame() {
	c := ui.Current()
	a.restoreAppearance(c)
	if a.instant {
		c.DisableAnimations()
		a.instant = false
	}
	o := a.o
	if o.state.Up {
		a.syncTabs()
		a.syncUpdateMenuItem()
		a.maybeAutoUpdate()
	}
	if o.state.Up && time.Now().After(a.listing) {
		for _, ids := range []iter.Seq[string]{maps.Keys(a.shells), maps.Keys(a.drafts)} {
			for id := range ids {
				if id != "" && id != a.tab && !isClientTab(id) && o.tab(id) == nil {
					a.forget(id)
				}
			}
		}
	}
	if a.dragNow {
		a.linger = 3
	} else if a.linger > 0 {
		a.linger--
	}
	a.dragging, a.dragNow = a.linger > 0, false
	a.syncShownTabs()
	a.selSeen = false
	a.settlePinch()
}

func (a *app) syncShownTabs() {
	if a.o == nil {
		return
	}
	if a.overview {
		// Use the latest tab metadata and retained previews without opening each thread.
		a.o.show(nil, 0)
		return
	}
	a.overviewFilter = ""
	var shown []string
	add := func(root *tile) {
		if root == nil {
			return
		}
		for _, t := range root.tiles(nil) {
			if !t.shell && t.tab != "" && !isClientTab(t.tab) && !slices.Contains(shown, t.tab) {
				shown = append(shown, t.tab)
			}
		}
	}
	if !a.home {
		add(a.onScreen())
	}
	active := len(shown)
	if a.wide && !a.carouselOff {
		center := a.carouselRailIndex() - 1
		for _, idx := range []int{center - 1, center + 1} {
			if idx >= 0 && idx < len(a.workspaces) {
				add(a.workspaces[idx].root)
			}
		}
	}
	a.o.show(shown, active)
}

// close closes a file or terminal tab: the panes showing it go, and what it held. Conversations
// are never closed (DECISIONS.md): a pane showing one goes with unsplit, and the view keeps it.
func (a *app) close(id string) {
	if !isClientTab(id) {
		return
	}
	for i := len(a.workspaces) - 1; i >= 0; i-- {
		if !a.home && i == a.activeWS {
			continue
		}
		ws := a.workspaces[i]
		for _, t := range ws.root.tiles(nil) {
			if t.tab == id {
				a.removeFromWorkspace(i, t)
				if i >= len(a.workspaces) || a.workspaces[i] != ws {
					break
				}
			}
		}
	}
	if a.root != nil {
		for _, t := range a.root.tiles(nil) {
			if t.tab == id {
				a.unsplit(t)
				if a.root == nil {
					break
				}
			}
		}
	}
	if a.active != nil {
		a.tab = a.active.tab
	}
	a.forget(id)
}

// forget drops what the app keeps for conversation id, its terminal included.
func (a *app) forget(id string) {
	if s := a.shells[id]; s != nil {
		s.close()
	}
	if st := a.files[id]; st != nil {
		if st.video != nil {
			st.video.Close()
		}
		// Closing a file leaves it: what was typed is written, and it reopens where its caret was.
		a.saveFilePane(id, false)
		if st.ed != nil && st.draft == nil {
			if a.carets == nil {
				a.carets = map[string]int{}
			}
			a.carets[id] = st.ed.Cursor()
		}
		delete(a.files, id)
	}
	delete(a.terms, id)
	delete(a.shells, id)
	delete(a.drafts, id)
	delete(a.found, id)
	delete(a.foundFor, id)
	prefix := id + "\x00"
	// Actions are keyed by the tab's id and the action's key.
	maps.DeleteFunc(a.expanded, func(key string, _ bool) bool { return strings.HasPrefix(key, prefix) })
	delete(a.activityToggled, id)
	maps.DeleteFunc(a.details, func(key string, _ *actionDetail) bool { return strings.HasPrefix(key, prefix) })
}

func (a *app) renameTab(t Tab) {
	a.rename = &renaming{name: t.Title, apply: func(name string) { a.o.send("rename", "tab", t.ID, "name", name) }}
}

func (a *app) renameThread(e Entry) {
	a.rename = &renaming{name: e.Title, apply: func(name string) { a.o.send("rename", "key", e.Key, "name", name) }}
}

// threadMenu is a thread's menu, as the phone's: rename it through the Orb that has it open, or
// delete one no Orb has open, which unlike closing cannot come back, so it asks first.
func (a *app) threadMenu(m *ui.Menu, e Entry) {
	m.Item("Rename…").OnClick(func() {
		a.closeLauncher()
		a.renameThread(e)
		a.bump()
	})
	a.tidyItems(m, e)
}

// tidyItems tidy the history: archive, and delete for good. Nothing closes a conversation.
func (a *app) tidyItems(m *ui.Menu, e Entry) {
	m.Item("Archive").OnClick(func() {
		a.o.send("archive", "key", e.Key, "archived", true)
		a.bump()
	})
	if e.Deletable {
		m.Item("Delete forever…").OnClick(func() {
			a.closeLauncher()
			a.picker = &picker{title: "delete “" + e.Title + "”? it cannot come back", options: []string{"delete forever", "keep it"}, pick: func(s string) {
				if s == "delete forever" {
					a.o.send("delete", "key", e.Key)
				}
			}}
			a.bump()
		})
	}
}

// send sends what the prompt box holds: the view runs commands and messages, and names what only
// the app does (a screen to open, text to copy).
func (a *app) send(t *Tab, text string) {
	a.sendFrom(t, nil, text)
}

// steerable is whether text sent during a run steers it: words for the model do, the default
// (owner, 2026-12-21); a command or shell line is sent, so its answer (a screen, a copy) comes back.
func steerable(text string) bool {
	return text != "" && !strings.HasPrefix(text, "/") && !strings.HasPrefix(text, "!")
}

// steer sends text into the run under way, to land after its current step.
func (a *app) steer(id, text string) {
	a.sentFrom(id)
	a.sentText(id, text)
	a.o.send("steer", "tab", id, "text", text)
}

// sentFrom readies a conversation's log for a message the person sent: the chip goes, and the
// log goes to its end, where the message lands, even when it was scrolled up.
func (a *app) sentFrom(id string) {
	delete(a.newMsg, id)
	delete(a.newCount, id)
	if l := a.transcripts[id]; l != nil && l.Valid() {
		l.ScrollToEnd()
	}
}

// sentText notes text the person sent into a conversation from here, so that when it lands in the
// log (a queued message, perhaps while scrolled up) it is not taken for one from elsewhere.
func (a *app) sentText(id, text string) {
	if a.sentTexts[id] == nil {
		a.sentTexts[id] = map[string]bool{}
	}
	a.sentTexts[id][strings.TrimSpace(text)] = true
}

func (a *app) sendFrom(t *Tab, pane *tile, text string) {
	id := ""
	if t != nil {
		id = t.ID
		a.sentFrom(id)
		a.sentText(id, text)
	}
	peer := a.o.state.Self
	method, args := "send", []any{"tab", id, "text", text}
	if t == nil && (a.target[1] != "" || a.target[0] != "" && a.target[0] != a.o.state.Self) && !strings.HasPrefix(text, "/") {
		peer = cmp.Or(a.target[0], peer)
		method, args = "start", []any{"machine", peer, "cwd", a.target[1], "text", text}
	}
	if pane != nil {
		pane.starting = peer
	}
	then(a.o, func(r struct{ Tab, Nav, Copy string }, err error) {
		if pane != nil {
			pane.starting = ""
		}
		if err != nil {
			a.say(err.Error())
			if pane != nil {
				if pane.draft != nil && pane.draft.Peek() == "" {
					pane.draft.Set(text)
				}
			} else if a.drafts[id] == "" {
				a.drafts[id] = text
				if sig := a.sigs["prompt:"+id]; sig != nil {
					sig.Set(text)
				}
			}
			return
		}
		if r.Tab != "" {
			if pane == nil {
				a.show(r.Tab)
			} else {
				a.fillSplit(pane, r.Tab)
			}
		}
		if r.Copy != "" {
			mygo.Clipboard.WriteText(r.Copy)
			a.say("copied the last answer")
		}
		peer := a.o.state.Self
		if t != nil {
			peer = t.Peer
		}
		switch r.Nav {
		case "model":
			a.chooseModel(t, true)
		case "home":
			a.show("")
		case "pair":
			a.push(screen{kind: "mitosis"})
		case "providers", "plugins", "mcp":
			a.push(screen{kind: r.Nav, peer: peer})
		}
	}, method, args...)
}

// open opens a Home row or a running Orb in its tab.
func (a *app) open(key string) {
	a.opening = key
	then(a.o, func(r struct{ Tab string }, err error) {
		if a.opening == key {
			a.opening = ""
		}
		a.opened(r.Tab, err)
	}, "open", "key", key)
}

// Home filters and the next message share a target. An empty machine shows all
// peers; an explicit self narrows the list without changing where messages go.
func (a *app) aimHome(machine, cwd string) {
	prev := cmp.Or(a.target[0], a.o.state.Self)
	a.target = [2]string{machine, cwd}
	peer := cmp.Or(machine, a.o.state.Self)
	if peer != "" && peer != prev {
		if len(a.attachments[""]) > 0 {
			delete(a.attachments, "")
			a.say("Device changed. Reattach files for this device.")
		}
		a.readDefault(peer)
	}
}

func (a *app) start(machine, cwd string) {
	a.aimHome(machine, cwd)
	if !a.home && a.active != nil && a.active.tab == "" && !a.active.shell {
		a.focus++
		return
	}
	a.show("")
}

func (a *app) opened(tab string, err error) {
	if err != nil {
		a.say(err.Error())
	} else if tab != "" {
		a.show(tab)
	}
}

// chooseWhere chooses where Home's next message starts a conversation: this computer, or a folder
// of a machine, whose explorer leads back here. Orbs already running are a thread away (⌘K), live.
func (a *app) chooseWhere() {
	a.keyed = false
	o := a.o
	options, hosts, hues := []string{device}, []string{}, []int{o.hue(o.state.Self)}
	for _, m := range o.home.Machines {
		if m.Launch {
			// Two machines of one name (one hostname, say) are told apart, so each choice is its own.
			name := m.Name
			if slices.ContainsFunc(o.home.Machines, func(x Machine) bool { return x.ID != m.ID && x.Name == m.Name }) {
				name += " · " + fingerprint(m.ID, 6)
			}
			options = append(options, "a folder on "+name+"  ›")
			hosts = append(hosts, m.ID)
			hues = append(hues, o.hue(m.ID))
		}
	}
	var at *ui.Element
	if a.active != nil {
		at = &a.active.whereAt
	}
	if a.home && a.routeWhere.Valid() {
		at = &a.routeWhere
	}
	a.picker = &picker{title: "start on", options: options, hues: hues, at: at, pick: func(s string) {
		if at := slices.Index(options, s); at == 0 {
			a.aimHome("", "")
		} else {
			a.explore(hosts[at-1])
		}
	}}
}

// chooseModel opens the model sheet of a conversation, or with no id of a machine's default (t
// nil: the machine Home's next message starts on), at once: models not read yet fill it as they come.
func (a *app) chooseModel(t *Tab, keyed bool) {
	a.keyed = keyed
	if t == nil {
		t = a.nextOn(cmp.Or(a.target[0], a.o.state.Self))
	}
	a.model, a.defaultOf = cmp.Or(t.ID, next), t.Peer
	a.query, a.modelProvider, a.modelPick = "", "", 0
	a.modelScroll = ui.NewScrollState()
	a.modelAnchor = ui.Rect{}
	anchor := ui.Element{}
	if a.active != nil {
		anchor = a.active.modelAt
	}
	if a.home && a.routeModel.Valid() {
		anchor = a.routeModel
	}
	if anchor.Valid() {
		if b := anchor.Bounds(); b.W > 0 || b.H > 0 {
			// Out of the composer's chip, the panel stands on the composer rather than over it.
			if box := a.active.boxAt; !a.home && box.Valid() && box.Bounds().H > 0 && box.Bounds().Y < b.Y {
				b.H += b.Y - box.Bounds().Y
				b.Y = box.Bounds().Y
			}
			a.modelAnchor = b
		}
	}
	if a.modelPickSig != nil {
		a.modelPickSig.Set(0)
	}
	if t.ID == "" {
		a.defaults[t.Peer] = t
	}
	// Asked as it opens: a conversation elsewhere may have changed it.
	a.readDefault(t.Peer)
	a.bump()
}

// chooseModelAt opens the model panel for t out of el, a key on a screen.
func (a *app) chooseModelAt(t *Tab, el ui.Element) {
	a.chooseModel(t, false)
	if el.Valid() {
		if b := el.Bounds(); b.W > 0 || b.H > 0 {
			a.modelAnchor = b
		}
	}
}

// closeTab (⌘W) closes a screen, else the focused pane when there are several, as a layout
// action: the conversation it showed stays, as the view keeps it. A lone pane stays, unless it
// shows a file or terminal tab, which closes, or a terminal in its conversation's place.
func (a *app) closeTab() {
	switch x := a.active; {
	case len(a.stack) > 0:
		a.back()
	case x == nil:
		return
	case !a.root.leaf() || x.shell:
		a.closePane()
	case isClientTab(x.tab):
		a.close(x.tab)
	}
}

// closePane (⇧⌘W) closes the focused pane when there are several; a terminal shown in its
// conversation's place gives the conversation back.
func (a *app) closePane() {
	if x := a.active; x != nil && a.root != nil && (!a.root.leaf() || x.shell) {
		a.unsplit(x)
	}
}

// menu is the macOS menu bar, as Ghostty's: the tile keys are its items, which macOS gives the
// keys to before the view. It has no Close Window, which would take ⌘W.
func (a *app) menu() *mygo.Menu {
	dispatch := func(f func()) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) {
			run := func() {
				a.instant = true
				f()
				a.bump()
			}
			if a.o != nil && a.o.win != nil {
				a.o.win.Update(run)
				return
			}
			run()
		}
	}
	do := func(f func()) func(*mygo.MenuItem, *mygo.Window) {
		return dispatch(func() {
			if a.palette || a.launcher.open {
				a.closeLauncher()
			}
			f()
		})
	}
	checkItem := &mygo.MenuItem{
		ID:    "check-updates",
		Label: "Check for Updates…",
		Click: do(a.checkForUpdatesInteractive),
	}
	a.menuCheckUpdates = checkItem
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Orb", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			checkItem,
			mygo.Separator(),
			{Label: "Settings…", Accelerator: "Cmd+,", Click: do(a.settings)},
			mygo.Separator(),
			{Role: mygo.RoleServices},
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Label: "File", Submenu: []*mygo.MenuItem{
			{Label: "New Tab…", Accelerator: "Cmd+T", Click: dispatch(a.openLauncher)},
			{Label: "New Session", Accelerator: "Cmd+N", Click: do(a.newSession)},
			{Label: "Close Pane", Accelerator: "Cmd+W", Click: do(a.closeTab)},
			{Label: "Close Tile", Accelerator: "Shift+Cmd+W", Click: do(a.closePane)},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: "View", Submenu: []*mygo.MenuItem{
			{Label: "Overview Grid", Accelerator: "Cmd+G", Click: do(func() { a.overview = !a.overview; a.pinchScale = 1 })},
			mygo.Separator(),
			{Label: "Split Right", Accelerator: "Cmd+D", Click: do(func() { a.split(a.active, "right", &tile{}) })},
			{Label: "Split Down", Accelerator: "Shift+Cmd+D", Click: do(func() { a.split(a.active, "bottom", &tile{}) })},
			{Label: "Detach Pane to Own Tab", Accelerator: "Shift+Cmd+U", Click: do(func() {
				if !a.home && a.activeWS >= 0 && a.active != nil {
					a.detachPane(a.activeWS, a.active)
				}
			})},
			{Label: "Separate Split Tabs", Click: do(func() {
				if !a.home && a.activeWS >= 0 {
					a.unsplitWorkspace(a.activeWS)
				}
			})},
			{Label: "Terminal", Accelerator: "Cmd+J", Click: do(func() {
				if a.tab != "" {
					a.terminalOf(a.tab)
				}
			})},
			// As Ghostty's splits; in the menu, where a text field cannot take them as word moves.
			{Label: "Previous Tile", Accelerator: "Alt+Cmd+Left", Click: do(func() { a.cycle(-1) })},
			{Label: "Next Tile", Accelerator: "Alt+Cmd+Right", Click: do(func() { a.cycle(1) })},
			{Label: "Even Out Tiles", Accelerator: "Ctrl+Cmd+=", Click: do(func() {
				if a.root != nil {
					a.root.even(true)
					a.reshape()
				}
			})},
			mygo.Separator(),
			{Label: "Zoom In", Accelerator: "Cmd+=", Click: do(func() { a.zoomBy(1) })},
			{Label: "Zoom Out", Accelerator: "Cmd+-", Click: do(func() { a.zoomBy(-1) })},
			{Label: "Actual Size", Accelerator: "Cmd+0", Click: do(func() { a.resetZoom() })},
			mygo.Separator(),
			{Label: "Models", Accelerator: "Ctrl+M", Click: do(func() { a.chooseModel(a.o.tab(a.tab), true) })},
			{Label: "Go to…", Accelerator: "Cmd+K", Click: dispatch(a.openPalette)},
		}},
		{Role: mygo.RoleWindowMenu},
	})
}

// quoteSelected formats selected text as a trimmed Markdown blockquote ready for the prompt box.
func quoteSelected(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	lines := strings.Split(trimmed, "\n")
	for i, line := range lines {
		if line == "" {
			lines[i] = ">"
		} else {
			lines[i] = "> " + line
		}
	}
	return strings.Join(lines, "\n") + "\n\n"
}

// shortcuts are the menu's keys, as the Mac app had them.
func (a *app) shortcuts() {
	o := a.o
	on := func(mods ui.Modifiers, key ui.Key, f func()) {
		ui.Shortcut(mods, key, func() { a.instant = true; f(); a.bump() })
	}
	// Off macOS they are Control's keys, which a shell in the terminal needs (Ctrl+W, Ctrl+L…):
	// there only those no shell takes stay, enough to leave it.
	on(ui.Ctrl, ui.KeyTab, func() { a.move(1) })
	on(ui.Ctrl|ui.Shift, ui.KeyTab, func() { a.move(-1) })
	on(cmd|ui.Shift, ui.KeyEnter, func() {
		if a.root != nil && !a.root.leaf() && a.active != nil {
			a.zoom(a.active)
		}
	})
	if a.active != nil && a.active.shell && a.active.at.FocusWithin() {
		if runtime.GOOS != "darwin" {
			return
		}
	} else {
		// ⌃M: Return to a shell, so not in one.
		on(ui.Ctrl, ui.KeyM, func() { a.chooseModel(o.tab(a.tab), true) })
		// TUI parity: Shift+Tab cycles reasoning level; Ctrl+O expands/collapses tool outputs.
		on(ui.Shift, ui.KeyTab, a.cycleReasoning)
		on(ui.Ctrl, ui.KeyO, a.toggleToolOutputs)
		// Shift+Left/Right (and Shift+Up/Down in sidebar mode) switch tabs smoothly.
		if (a.active == nil || !a.active.boxAt.FocusWithin()) && !a.overview && a.rename == nil && a.picker == nil && a.model == "" && len(a.stack) == 0 {
			ui.Shortcut(ui.Shift, ui.KeyLeft, func() { a.move(-1); a.bump() })
			ui.Shortcut(ui.Shift, ui.KeyRight, func() { a.move(1); a.bump() })
			if a.isSidebar() {
				ui.Shortcut(ui.Shift, ui.KeyUp, func() { a.move(-1); a.bump() })
				ui.Shortcut(ui.Shift, ui.KeyDown, func() { a.move(1); a.bump() })
			}
		}
		if a.isSidebar() && !a.overview && a.rename == nil && a.picker == nil && a.model == "" && len(a.stack) == 0 {
			ui.Shortcut(cmd|ui.Shift, ui.KeyUp, func() { a.move(-1); a.bump() })
			ui.Shortcut(cmd|ui.Shift, ui.KeyDown, func() { a.move(1); a.bump() })
		}
	}
	on(cmd, ui.KeyB, a.toggleSidebar)
	if runtime.GOOS == "darwin" {
		// ⌘O, as the nav says; off macOS Ctrl+O expands tool outputs, as in the TUI.
		on(cmd, ui.KeyO, a.toggleOverview)
	}
	on(cmd, ui.KeyG, func() {
		if len(o.state.Tabs) > 0 || a.overview {
			a.overview = !a.overview
			a.pinchScale = 1
		}
	})
	on(cmd, ui.KeyBackslash, func() { a.carouselOff = !a.carouselOff })
	on(ui.Alt, ui.KeyBackslash, func() { a.carouselOff = !a.carouselOff })
	// ⌘N in Files is a new file in the folder on screen; elsewhere a new conversation.
	on(cmd, ui.KeyN, func() {
		if !a.newDraftHere() {
			a.newSession()
		}
	})
	on(cmd, ui.KeyK, a.openPalette)
	on(cmd, ui.KeyP, a.openPalette)
	on(cmd|ui.Shift, ui.KeyP, a.openPalette)
	on(cmd, ui.KeyT, a.openLauncher)
	on(cmd, ui.KeyW, a.closeTab)
	on(cmd|ui.Shift, ui.KeyW, a.closePane)
	on(cmd, ui.KeyD, func() { a.split(a.active, "right", &tile{}) })
	on(cmd|ui.Shift, ui.KeyD, func() { a.split(a.active, "bottom", &tile{}) })
	on(cmd, ui.KeyBracketLeft, func() { a.cycle(-1) })
	on(cmd, ui.KeyBracketRight, func() { a.cycle(1) })
	on(cmd|ui.Ctrl, ui.KeyEqual, func() { a.root.even(true); a.reshape() })
	on(cmd, ui.KeyEqual, func() { a.zoomBy(1) })
	on(cmd|ui.Shift, ui.KeyEqual, func() { a.zoomBy(1) })
	on(cmd, ui.KeyMinus, func() { a.zoomBy(-1) })
	on(cmd, ui.Key0, func() { a.resetZoom() })
	on(cmd|ui.Ctrl, ui.KeyF, func() { a.o.win.ToggleFullScreen() })
	on(cmd, ui.KeyPeriod, func() {
		if a.tab != "" {
			o.send("abort", "tab", a.tab)
		}
	})
	on(cmd, ui.KeyJ, func() {
		if a.tab != "" {
			a.terminalOf(a.tab)
		}
	})
	on(cmd, ui.KeyL, func() {
		if a.lastSel != "" && (a.lastSelTab == "" || a.lastSelTab == a.tab) {
			if q := quoteSelected(a.lastSel); q != "" {
				a.typed += q
			}
			a.lastSel = ""
			a.lastSelTab = ""
		}
		a.focus++
	})
	on(cmd, ui.KeyR, func() {
		if t := o.tab(a.tab); t != nil {
			a.renameTab(*t)
		}
	})
	on(cmd|ui.Shift, ui.KeyM, func() { a.chooseModel(o.tab(a.tab), true) })
	on(cmd|ui.Shift, ui.KeyC, func() {
		if t := o.tab(a.tab); t != nil {
			a.send(t, "/copy")
		}
	})
	on(cmd, ui.KeyComma, a.settings)
	on(cmd, ui.KeySlash, func() {
		a.shortcutsOpen = !a.shortcutsOpen
		a.shortcutsQuery = ""
		a.shortcutsFocused = false
	})
	on(cmd|ui.Shift, ui.KeyBracketLeft, func() { a.move(-1) })
	on(cmd|ui.Shift, ui.KeyBracketRight, func() { a.move(1) })
	// ⌘1…⌘8 a tile's tabs, ⌘9 its last, as a browser's. On French AZERTY, physical Digit4
	// produces KeyQuote (') rather than KeyUnknown, so bind it directly alongside Key1..Key9.
	for i := range 9 {
		on(cmd, ui.Key1+ui.Key(i), func() { a.showTabIndex(i) })
	}
	on(cmd, ui.KeyQuote, func() { a.showTabIndex(3) })
}

func (a *app) showTabIndex(i int) {
	if i == 8 && len(a.workspaces) > 0 {
		a.selectWorkspace(len(a.workspaces)-1, true)
	} else if i >= 0 && i < len(a.workspaces) {
		a.selectWorkspace(i, true)
	}
}

// cycleReasoning steps through the active conversation's thinking levels (TUI Shift+Tab).
func (a *app) cycleReasoning() {
	t := a.o.tab(a.tab)
	if t == nil || len(t.Levels) < 2 {
		return
	}
	next := t.Levels[(slices.Index(t.Levels, t.Thinking)+1)%len(t.Levels)]
	a.o.send("thinking", "tab", t.ID, "name", next)
}

// toggleToolOutputs expands or collapses all tool runs in the active conversation (TUI Ctrl+O).
func (a *app) toggleToolOutputs() {
	if a.tab == "" {
		return
	}
	rows := a.o.rows[a.tab]
	anyOpen := false
	for _, r := range rows {
		if r.Kind == "run" && a.workOpen(a.tab, r) {
			anyOpen = true
			break
		}
	}
	expand := !anyOpen
	for _, r := range rows {
		if r.Kind != "run" {
			continue
		}
		a.expanded[a.tab+"\x00"+r.Key] = expand
		for _, x := range r.Actions {
			a.expanded[a.tab+"\x00"+x.Key] = expand
		}
	}
}

// Keep every step inside ClientPrefs.Normalize's persisted range.
func (a *app) zoomBy(step int) {
	steps := []float32{0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.6}
	at, exact := slices.BinarySearch(steps, cmp.Or(a.scale, 1))
	if !exact && step > 0 {
		at--
	}
	a.setZoom(steps[min(max(at+step, 0), len(steps)-1)])
}

func (a *app) resetZoom() { a.setZoom(1) }

// move switches to the next or previous top-level workspace tab (⇧⌘] ⇧⌘[ / Shift+Arrows).
func (a *app) move(by int) {
	if len(a.workspaces) == 0 {
		return
	}
	// Unified rail order matching mobile & web: [Home (0), ws[0] (1), ..., ws[N-1] (N)].
	cur := a.carouselRailIndex()
	next := min(max(cur+by, 0), len(a.workspaces))
	if next == cur {
		return
	}
	if next == 0 {
		a.showHome(false)
		return
	}
	a.selectWorkspace(next-1, false)
}

// keys names a shortcut as the platform writes it.
func keys(k string) string {
	if macKeys {
		return "⌘" + k
	}
	return "Ctrl+" + strings.ReplaceAll(k, "⇧", "Shift+")
}

type interruption struct {
	tab, where, title, claimant string
	ask                         Ask
}

func (a *app) pendingInterrupt() *interruption {
	_ = a.bothRev()
	o := a.o
	if !a.overview && !a.home {
		active := o.shown[:o.activeCount]
		var asking *Tab
		for _, id := range active {
			if t := o.tab(id); t != nil && t.Ask != nil && a.later[t.ID] != t.Ask.ID && (asking == nil || id == a.tab) {
				asking = t
			}
		}
		if asking != nil {
			where, _ := a.convWhere(asking)
			return &interruption{tab: asking.ID, where: where, title: asking.Title, ask: *asking.Ask}
		}
	}
	if cl := o.state.Claim; cl != nil && cl.Claimant != a.answered {
		return &interruption{claimant: cl.Claimant}
	}
	return nil
}

// bumpCard refreshes UI after a press() bridge click; if the click came from inside a carousel
// card or chat transcript, it also increments that local click revision so its DynamicOn re-evaluates.
func (a *app) bumpCard(scope string) {
	if wsID, ok := strings.CutPrefix(scope, "card:"); ok {
		if a.cardClickRev == nil {
			a.cardClickRev = map[string]int{}
		}
		a.cardClickRev[wsID]++
	} else if scope == "plain" {
		if a.cardClickRev == nil {
			a.cardClickRev = map[string]int{}
		}
		a.cardClickRev["plain"]++
	} else if tabID, ok := strings.CutPrefix(scope, "chat:"); ok {
		if a.chatClickRev == nil {
			a.chatClickRev = map[string]int{}
		}
		a.chatClickRev[tabID]++
	}
	a.bump()
}

// chatScrollFor returns the persistent ScrollState for conversation tabID so scroll position
// survives live streaming rebuilds and switching away to other workspaces.
func (a *app) chatScrollFor(tabID string) *ui.ScrollState {
	if a.chatScrolls == nil {
		a.chatScrolls = map[string]*ui.ScrollState{}
	}
	st := a.chatScrolls[tabID]
	if st == nil {
		st = ui.NewScrollState()
		a.chatScrolls[tabID] = st
	}
	return st
}

func (a *app) overlayOrEditOpen() bool {
	return a.editingEntry != "" || a.model != "" || a.palette || a.launcher.open || a.viewing[0] != "" ||
		a.shortcutsOpen || a.picker != nil || a.exploring != "" || a.rename != nil || len(a.stack) > 0
}

// bump triggers a re-evaluation of the dynamic view.
func (a *app) bump() {
	wasFocused := !a.overlayOrEditOpen() && a.active != nil && a.active.boxAt.FocusWithin()
	if wasFocused {
		a.keepPromptFocus = true
	}
	if a.rev != nil {
		a.rev.Set(a.rev.Get() + 1)
	}
	if wasFocused && !a.overlayOrEditOpen() && (a.active == nil || !a.active.boxAt.FocusWithin()) {
		a.promptEl.Focus(ui.FocusOptions{PreventScroll: true})
	}
}

// scrollFor returns a persistent ScrollState for key so scrolling never resets on reactive updates.
func (a *app) scrollFor(key string) *ui.ScrollState {
	if a.scrolls == nil {
		a.scrolls = map[string]*ui.ScrollState{}
	}
	st := a.scrolls[key]
	if st == nil {
		st = ui.NewScrollState()
		a.scrolls[key] = st
	}
	return st
}

// bumpOverlayFilter refreshes the inner list of persistent overlays (palette/launcher/explorer/shortcuts/picker)
// WITHOUT rebuilding their outer DialogBase or losing TextInput focus!
func (a *app) bumpOverlayFilter() {
	if a.overlayFilterRev == nil {
		a.overlayFilterRev = ui.NewSignal(0)
	}
	a.overlayFilterRev.Set(a.overlayFilterRev.Peek() + 1)
}

func (a *app) overlayRev() int {
	if a.overlayFilterRev == nil {
		a.overlayFilterRev = ui.NewSignal(0)
	}
	return a.overlayFilterRev.Get()
}

// bumpData updates live Mitosis state in Top Bar and panes WITHOUT disturbing any open modal or popover.
func (a *app) bumpData() {
	a.syncBadge()
	wasFocused := !a.overlayOrEditOpen() && a.active != nil && a.active.boxAt.FocusWithin()
	if wasFocused {
		a.keepPromptFocus = true
	}
	if a.dataRev != nil {
		a.dataRev.Set(a.dataRev.Get() + 1)
	}
	if wasFocused && !a.overlayOrEditOpen() && (a.active == nil || !a.active.boxAt.FocusWithin()) {
		a.promptEl.Focus(ui.FocusOptions{PreventScroll: true})
	}
}

// strSig returns a cached *ui.Signal[string] synchronized with *ptr.
func (a *app) strSig(key string, ptr *string) *ui.Signal[string] {
	if a.sigs == nil {
		a.sigs = map[string]*ui.Signal[string]{}
	}
	sig, ok := a.sigs[key]
	if !ok {
		sig = ui.NewSignal(*ptr)
		a.sigs[key] = sig
	} else if sig.Peek() != *ptr {
		sig.Set(*ptr)
	}
	return sig
}

// popover opens out of its trigger, which at is bound to: from 95% and transparent to whole in
// 200 ms, easing out, growing from the trigger's side; a press outside or Escape closes it. One a
// watchDialog binds an optional bool pointer to a DialogBase open signal, invoking onClose and bumping on dismiss.
func watchDialog(open *bool, onClose func()) *ui.Signal[bool] {
	c := ui.Current()
	init := true
	if open != nil {
		init = *open
	}
	sig := ui.NewSignal(init)
	ui.Watch(sig.Get, func(v, _ bool) {
		if open != nil {
			*open = v
		}
		if !v {
			if onClose != nil {
				onClose()
			}
			triggerClickBump(c)
		}
	})
	return sig
}

// kbList implements keyboard-first list navigation across every picker/palette/model/launcher/
// explorer/completion list in Orb Desktop:
//   - Arrow keys (Up/Down/Ctrl+N/Ctrl+P) take priority, lock out stationary mouse hover
//     (ptrLocked = true), update a reactive signal (zero rebuilds!), and auto-scroll the
//     selected row into view via ScrollIntoView(Align: Nearest).
//   - A mouse cursor parked over a row NEVER steals focus or renders a competing second
//     highlight while the user navigates with the keyboard.
//   - Pointer selection unlocks ONLY on a genuine physical pointer movement (>= 2px), and
//     updates the single highlight via signal with zero Go rebuilds or dropped clicks.
type kbList struct {
	pickPtr    *int
	pickSig    *ui.Signal[int]
	ptrLocked  *ui.Signal[bool]
	wrap       bool
	lastX      float32
	lastY      float32
	hasPtr     bool
	hoveredRow int
	rows       map[int]ui.Element
}

func newKBList(pickPtr *int, wrap bool) *kbList {
	init := 0
	if pickPtr != nil {
		init = *pickPtr
	}
	return &kbList{
		pickPtr:    pickPtr,
		pickSig:    ui.NewSignal(init),
		ptrLocked:  ui.NewSignal(true),
		wrap:       wrap,
		hoveredRow: -1,
		rows:       map[int]ui.Element{},
	}
}

func (k *kbList) resetRows() {
	clear(k.rows)
	k.hoveredRow = -1
}

func (k *kbList) set(i int) {
	if k.pickPtr != nil {
		*k.pickPtr = i
	}
	k.pickSig.Set(i)
}

func (k *kbList) clamp(n int) int {
	cur := 0
	if k.pickPtr != nil {
		cur = *k.pickPtr
	}
	cur = clampIndex(cur, n)
	k.set(cur)
	return cur
}

func (k *kbList) lockPointer() {
	k.ptrLocked.Set(true)
	k.hasPtr = false
}

func (k *kbList) move(delta, n int) {
	if n <= 0 {
		return
	}
	cur := 0
	if k.pickPtr != nil {
		cur = *k.pickPtr
	}
	var next int
	if k.wrap {
		next = (cur + delta + n) % n
		if next < 0 {
			next += n
		}
	} else {
		next = min(max(cur+delta, 0), n-1)
	}
	k.lockPointer()
	k.set(next)
	if el, ok := k.rows[next]; ok && el.Valid() {
		el.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
}

func (k *kbList) onPointerMove(x, y float32) {
	if !k.hasPtr {
		k.lastX, k.lastY, k.hasPtr = x, y, true
		return
	}
	dx := x - k.lastX
	dy := y - k.lastY
	if dx*dx+dy*dy >= 4 {
		k.lastX, k.lastY = x, y
		if k.ptrLocked.Peek() {
			k.ptrLocked.Set(false)
			if k.hoveredRow >= 0 {
				k.set(k.hoveredRow)
			}
		}
	}
}

func (k *kbList) bindRow(i int, row ui.Element, selectedBg style.Color) ui.Element {
	k.rows[i] = row
	row.Style(
		style.Cursor(style.CursorPointer),
		style.Background(func() style.Color {
			if k.pickSig.Get() == i {
				return selectedBg
			}
			return style.Transparent
		}),
	)
	row.OnHover(func(in bool) {
		if in {
			k.hoveredRow = i
			if !k.ptrLocked.Peek() {
				k.set(i)
			}
		} else if k.hoveredRow == i {
			k.hoveredRow = -1
		}
	})
	return row
}

// listNav unifies keyboard navigation (Up/Down/Ctrl+P/Ctrl+N), pointer-lock on keyboard move,
// and hover selection across keyboard-navigated list sheets.
type listNav struct {
	pick   *int
	n      int
	wrap   bool
	locked *bool
	lastX  *float32
	lastY  *float32
	bump   func()
}

func (ln listNav) move(delta int) {
	if ln.n <= 0 {
		return
	}
	if ln.wrap {
		*ln.pick = (*ln.pick + delta + ln.n) % ln.n
	} else {
		*ln.pick = min(max(*ln.pick+delta, 0), ln.n-1)
	}
	if ln.locked != nil {
		*ln.locked = true
	}
	ln.bump()
}

func (ln listNav) bindKeys() {
	ui.Shortcut(0, ui.KeyDown, func() { ln.move(1) })
	ui.Shortcut(0, ui.KeyUp, func() { ln.move(-1) })
	ui.Shortcut(ui.Ctrl, ui.KeyN, func() { ln.move(1) })
	ui.Shortcut(ui.Ctrl, ui.KeyP, func() { ln.move(-1) })
}

func (ln listNav) onPointerMove(x, y float32) {
	if ln.locked == nil || ln.lastX == nil || ln.lastY == nil {
		return
	}
	if x != *ln.lastX || y != *ln.lastY {
		*ln.lastX, *ln.lastY = x, y
		*ln.locked = false
	}
}

func (ln listNav) onHover(i int) func(bool) {
	return func(in bool) {
		if in && (ln.locked == nil || !*ln.locked) {
			// Native hover(row, pal.hover) already highlights the row on GPU; NEVER call
			// ln.bump() on pointer hover, or tearing down DialogBase cancels in-flight clicks!
			*ln.pick = i
		}
	}
}

// key opened shows at once, as anything a key does.
// popover opens a floating panel anchored to the screen rect of *at (above if *at sits in
// the lower half of the window, below otherwise). Anchoring by measured rect inside DialogBase
// keeps the popover rock-solid even when background Mitosis updates rebuild the pane underneath.
func (a *app) popover(at *ui.Element, open *bool, width float32, keyed bool, body func(), onClose ...func()) {
	var b ui.Rect
	if at != nil && at.Valid() {
		b = at.Bounds()
		if b.W > 0 || b.H > 0 {
			if a.anchorCache == nil {
				a.anchorCache = map[*ui.Element]ui.Rect{}
			}
			a.anchorCache[at] = b
		} else if cached, ok := a.anchorCache[at]; ok {
			b = cached
		}
	} else if at != nil {
		if cached, ok := a.anchorCache[at]; ok {
			b = cached
		} else {
			*open = false
			return
		}
	} else {
		*open = false
		return
	}
	popoverRect(b, open, width, keyed, body, onClose...)
}

// popoverRect opens a floating panel anchored to an explicit frozen screen rect b so background
// layout rebuilds of the trigger element can NEVER cause the popover to jump to (0,0) top-left.
func popoverRect(b ui.Rect, open *bool, width float32, keyed bool, body func(), onClose ...func()) {
	c := ui.Current()
	pal := p()
	sz := c.Size().Get()
	if b.W == 0 && b.H == 0 && b.X == 0 && b.Y == 0 {
		// Fallback gracefully near bottom-center if trigger bounds haven't been measured yet.
		b = ui.Rect{X: max((sz.Width-width)/2, 8), Y: max(sz.Height-80, 64), W: width, H: 28}
	}
	above := b.Y > sz.Height/2
	room := sz.Height - b.Y - b.H
	if above {
		room = b.Y
	}
	// A floating window keeps 24 to the window's edges.
	left := min(max(b.X, 24), max(sz.Width-width-24, 24))
	var closeFn func()
	if len(onClose) > 0 {
		closeFn = onClose[0]
	}
	openSig := watchDialog(open, closeFn)
	ui.DialogBase(openSig, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.Transparent))
		pos := style.Top(b.Y + b.H + 6)
		if above {
			pos = style.Bottom(sz.Height - b.Y + 6)
		}
		panel.Style(
			style.Direction(style.Vertical),
			style.Position(style.Absolute),
			style.Left(left),
			pos,
			style.Width(min(width, max(sz.Width-48, 1))),
			style.MaxHeight(max(room-24, 160)),
			style.Radius(bubbleR),
			style.Background(pal.float()),
			panelShadow,
			style.Overflow(style.Clip),
			sheetMotion(),
		)
		_ = keyed
		body()
	})
}

// veil counts a window open over the app while the dialog it is called in shows.
func (a *app) veil() {
	if a.veils == nil {
		return
	}
	a.veils.Set(a.veils.Peek() + 1)
	ui.OnCleanup(func() { a.veils.Set(a.veils.Peek() - 1) })
}

// searchWindow is the search panel's window (and the new tab launcher's) over the frosted veil, as
// Settings: 640 wide, at most 560 high, centred a fifth down the window.
func (a *app) searchWindow(open *bool, body func(), onClose func()) {
	size := ui.Current().Size()
	width := func() float32 { return min(640, size.Get().Width-48) }
	openSig := watchDialog(open, onClose)
	ui.DialogBase(openSig, func(backdrop, panel ui.Element) {
		a.veil()
		backdrop.Style(style.Background(style.LightDark(style.RGBA(231, 231, 229, 0.35), style.RGBA(0, 0, 0, 0.40))))
		panel.Style(
			style.Direction(style.Vertical), style.Position(style.Absolute),
			style.Top(func() style.Length { return style.Px(size.Get().Height / 5) }),
			style.Left(func() style.Length { return style.Px((size.Get().Width - width()) / 2) }),
			style.Width(func() style.Length { return style.Px(width()) }),
			style.MaxHeight(func() style.Length { return style.Px(min(560, size.Get().Height*4/5-24)) }),
			style.Radius(composerR), style.Background(style.LightDark(style.Hex("#EDEDEB"), style.Hex("#1C1D1B"))),
			windowShadow, style.Overflow(style.Clip), sheetMotion(),
		)
		body()
	})
}

// modal is a centered dialog over the dimmed, blurred window.
func (a *app) modal(open *bool, width float32, body func(), onClose ...func()) {
	pal := p()
	var closeFn func()
	if len(onClose) > 0 {
		closeFn = onClose[0]
	}
	openSig := watchDialog(open, closeFn)
	ui.DialogBase(openSig, func(backdrop, panel ui.Element) {
		a.veil()
		backdrop.Style(style.Background(style.LightDark(style.RGBA(0, 0, 0, 0.18), style.RGBA(0, 0, 0, 0.45))))
		panel.Style(
			style.Direction(style.Vertical),
			style.Width(width), style.MaxWidth(style.Percent(96)), style.MaxHeight(style.Percent(80)), style.Radius(composerR),
			style.Background(pal.float()), panelShadow, style.Overflow(style.Clip), sheetMotion(),
		)
		body()
	})
}

// menuRow is a choice in a popover or a dialog: its text, a note by it (the default), and a dot by
// the one chosen.
func menuRow(text, note string, chosen bool) ui.Element {
	pal := p()
	return hover(ui.Row().Style(style.Width(style.Fill), style.Padding(8, 12), style.Radius(rowR), style.Gap(10)), pal.onFloat()).Children(func() {
		w := 400
		if chosen {
			w = strong
		}
		ui.Text(text).Style(style.Grow(1), style.Basis(0), style.FontWeight(style.Weight(w)), style.SingleLine(true)).Tooltip(text)
		if note != "" {
			label(note).Style(style.TextColor(pal.meta))
		}
		if chosen {
			dot(pal.fg, 6, false, false)
		}
	})
}

func (a *app) pickerSheet() {
	pk, pal := a.picker, p()
	if pk == nil {
		return
	}
	open := true
	n := len(pk.options)
	if n > 0 {
		a.pickerPick = min(max(a.pickerPick, 0), n-1)
	} else {
		a.pickerPick = 0
	}
	kb := newKBList(&a.pickerPick, true)
	scroll := a.scrollFor("picker:" + pk.title)
	scroll.ScrollTo(0, 0)
	list := func() {
		ui.Shortcut(0, ui.KeyDown, func() { kb.move(1, n) })
		ui.Shortcut(0, ui.KeyUp, func() { kb.move(-1, n) })
		ui.Shortcut(ui.Ctrl, ui.KeyN, func() { kb.move(1, n) })
		ui.Shortcut(ui.Ctrl, ui.KeyP, func() { kb.move(-1, n) })
		ui.Shortcut(0, ui.KeyEnter, func() {
			if n > 0 {
				chosen := pk.options[clampIndex(a.pickerPick, n)]
				a.picker = nil
				pk.pick(chosen)
				a.bump()
			}
		})
		ui.Shortcut(0, ui.KeyEscape, func() { a.picker = nil; a.bump() })
		label(pk.title).Style(style.Padding(12, 16, 6))
		ui.ScrollView().TrackScroll(scroll).OnPointerMove(kb.onPointerMove).Style(style.Width(style.Fill), style.MaxHeight(420), style.Overflow(style.Scroll), style.Shrink(1), style.Padding(0, 4, 6)).Children(func() {
			kb.resetRows()
			for i, o := range pk.options {
				i, o := i, o
				hue := -1
				if i < len(pk.hues) {
					hue = pk.hues[i]
				}
				var row ui.Element
				if hue >= 0 {
					chosen := o == pk.selected
					row = ui.Row().Key(o).Style(style.Width(style.Fill), style.Padding(8, 12), style.Radius(8), style.Gap(10), style.Align(style.Center)).Children(func() {
						where(hue, false, false, pal.fg)
						w := 400
						if chosen {
							w = strong
						}
						ui.Text(o).Style(style.Grow(1), style.Basis(0), style.FontWeight(style.Weight(w)), style.SingleLine(true)).Tooltip(o)
						if chosen {
							dot(pal.fg, 6, false, false)
						}
					})
				} else {
					chosen := o == pk.selected
					row = ui.Row().Key(o).Style(style.Width(style.Fill), style.Padding(8, 12), style.Radius(8), style.Gap(10), style.Align(style.Center)).Children(func() {
						w := 400
						if chosen {
							w = strong
						}
						ui.Text(o).Style(style.Grow(1), style.Basis(0), style.FontWeight(style.Weight(w)), style.SingleLine(true)).Tooltip(o)
						if chosen {
							dot(pal.fg, 6, false, false)
						}
					})
				}
				kb.bindRow(i, row, pal.raised)
				onPress(row, func() {
					a.picker = nil
					pk.pick(o)
					a.bump()
				})
			}
		})
	}
	closePicker := func() { a.picker = nil }
	if pk.at != nil {
		a.popover(pk.at, &open, 340, a.keyed, list, closePicker)
	} else {
		a.modal(&open, 420, list, closePicker)
	}
	if !open {
		a.picker = nil
	}
}

// renameSheet is a name in a field; done saves it, outside or Escape leaves it.
func (a *app) renameSheet() {
	r, pal := a.rename, p()
	open := true
	a.modal(&open, 460, func() {
		label("rename").Style(style.Padding(18, margin, 0))
		ui.Row().Style(style.Padding(10, 12, 16, margin), style.Gap(8)).Children(func() {
			done := func() {
				if name := strings.TrimSpace(r.name); name != "" {
					r.apply(name)
				}
				a.rename = nil
				a.bump()
			}
			rSig := a.strSig("rename-sheet", &r.name)
			ui.TextInputBase(rSig).OnChange(func() { r.name = rSig.Get() }).OnSubmit(func() {
				done()
			}).Style(style.Grow(1), style.FontSize(17), style.FontWeight(style.Weight(medium))).AutoFocus()

			if btn("save", true, pal.fg, pal.bg) {
				done()
			}
		})
	}, func() { a.rename = nil })
	if !open {
		a.rename = nil
	}
}

// toast is one line at the bottom: it rises in and sinks out the same way, slower and softer than
// the rest, as a passing note.
func (a *app) toast() {
	pal := p()
	ui.Overlay(func() {
		ui.Column().Style(style.Attach(style.AnchorBottom, style.AnchorBottom), style.Bottom(96)).Children(func() {
			if a.notice == "" {
				return
			}
			ui.Row().Key("toast").Style(
				style.Padding(8, 12, 8, 14), style.Radius(rowR), style.Background(pal.fg), style.Gap(12), style.Align(style.Center),
				style.Enter(style.Y(16)), style.Exit(style.Y(16)),
				ui.Animate(&ui.Transition{Animation: passing, Pose: true, Opacity: true}),
			).
				Children(func() {
					ui.Text(a.notice).Style(style.FontSize(small), style.TextColor(pal.bg), style.MaxWidth(520), style.MaxLines(3))
					if a.undo != nil && press(ui.Text("undo").Style(style.FontSize(small), style.FontWeight(style.Weight(strong)), style.TextColor(pal.bg), style.Cursor(style.CursorPointer))) {
						fn := a.undo
						a.dismissNotice()
						fn()
					}
					if press(ui.Text("×").Style(style.FontSize(14), style.TextColor(pal.bg.Alpha(0.72)), style.Cursor(style.CursorPointer)).Tooltip("Dismiss")) {
						a.dismissNotice()
					}
				})
		})
	})
}

// screen draws a screen of the stack: a page of Settings, one opened from it, a folder.
// settingsContentSig tracks ONLY state relevant to Settings screens (explicit user bumps, OAuth
// login transitions, Mitosis peer/invite/join changes, updates) so background chat streaming
// ticks NEVER rebuild Settings forms or steal focus while typing API keys / MCP URLs / codes!
type settingsContentSig struct {
	compact    bool
	navOpen    bool
	dark       bool
	appearance bool
	loaded     bool
	rev        int
	rpcSeq     int
	loginSig   string
	inviteSig  string
	joining    string
	machines   int
	connected  int
	updStatus  string
	updErr     string
	updBusy    bool
	latest     string
}

func (a *app) settingsContentKey(c *ui.Context) settingsContentSig {
	rev := 0
	if a.rev != nil {
		rev = a.rev.Get()
	}
	if a.dataRev != nil {
		_ = a.dataRev.Get()
	}
	sz := c.Size().Get()
	compact := sz.Width < 720 || sz.Height < 430
	if a.top().kind == "appearance" {
		// Its controls follow live theme and zoom bindings. Keep the keyboard focus.
		return settingsContentSig{appearance: true, compact: compact, navOpen: a.settingsNavOpen, loaded: a.appearanceLoaded}
	}
	var loginSig, inviteSig, joining string
	var nMach, nConn int
	if a.o != nil {
		if l := a.o.state.Login; l != nil {
			var pMsg string
			if l.Prompt != nil {
				pMsg = l.Prompt.Kind + "|" + l.Prompt.Message
			}
			loginSig = strings.Join([]string{l.Machine, l.Provider, l.State, l.Code, l.URL, l.Detail, pMsg}, "|")
		}
		if inv := a.o.state.Invitation; inv != nil {
			inviteSig = inv.Code + "|" + inv.BrowserURL
		}
		joining = a.o.state.Joining
		nMach = len(a.o.home.Machines)
		for _, m := range a.o.home.Machines {
			if m.Connected {
				nConn++
			}
		}
	}
	return settingsContentSig{
		compact: compact,
		navOpen: a.settingsNavOpen,
		dark:    c.Theme().Dark,
		rev:     rev,
		rpcSeq: func() int {
			if a.o != nil {
				return a.o.rpcSeq
			}
			return 0
		}(),
		loginSig:  loginSig,
		inviteSig: inviteSig,
		joining:   joining,
		machines:  nMach,
		connected: nConn,
		updStatus: a.upd.status,
		updErr:    a.upd.err,
		updBusy:   a.upd.updating || a.upd.checking,
		latest:    a.latestKnownVersion(),
	}
}
