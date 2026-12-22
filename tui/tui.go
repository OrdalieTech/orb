package tui

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/OrdalieTech/orb/internal/termcaps"
)

const (
	minRenderInterval   = 16 * time.Millisecond
	doubleClickInterval = 500 * time.Millisecond
	// selectionScrollInterval paces edge-drag auto-scroll ticks. Each tick
	// requests a render, so it stays a multiple of minRenderInterval and the
	// 16ms throttle coalesces ticks with streaming updates.
	selectionScrollInterval = 50 * time.Millisecond
	// selectionScrollMaxRows caps the per-tick scroll rate however far past
	// the viewport edge the pointer travels.
	selectionScrollMaxRows = 8
	segmentReset           = "\x1b[0m\x1b]8;;\x07"
	scrollbarThumb         = segmentReset + "\x1b[999C" + string(BandGutterBar)
	// BandGutterBar is the glyph chat bands paint in their gutter column and
	// the scrollbar paints as its thumb. Selection copies strip it as
	// presentation, so the renderers and selectionMarginWidth must agree on it.
	BandGutterBar     = '┃'
	scrollOnOutputOff = "\x1b[?1010l"
	scrollOnOutputOn  = "\x1b[?1010h"
	alternateScreenOn = "\x1b[?1049h\x1b[?1000h\x1b[?1002h\x1b[?1006h\x1b[?1004h"
	// 1003 is focus-scoped (syncMouseMotionLocked); the off sequence always
	// clears it so a crash cannot leave the terminal streaming motion.
	alternateScreenOff = "\x1b[?1004l\x1b[?1003l\x1b[?1006l\x1b[?1002l\x1b[?1000l\x1b[?1049l"
	mouseMotionOn      = "\x1b[?1003h"
	// Turning any-motion off must re-assert button-event tracking in the
	// same write: xterm-family terminals implement 1000/1002/1003 as ONE
	// mutually exclusive tracking mode, so a bare 1003l switches mouse
	// reporting off entirely — killing wheel, clicks, and the scrollbar for
	// the rest of the session — instead of falling back to 1002.
	mouseMotionOff = "\x1b[?1003l\x1b[?1002h"
	// Mode 1004 reports the terminal window gaining and losing focus.
	focusInReport  = "\x1b[I"
	focusOutReport = "\x1b[O"
)

type InputListenerResult struct {
	Consume bool
	Data    *string
}

type InputListener func(string) InputListenerResult

type inputListenerEntry struct {
	id       uint64
	listener InputListener
}

type mousePoint struct{ row, column int }

// mouseSelection anchors text selection in transcript CONTENT coordinates:
// row is the line index inside the viewport body (not a screen row), column
// the cell inside that body line. Scrolling under a held selection therefore
// never moves the anchored text.
type mouseSelection struct {
	anchor, focus, lastClick mousePoint
	active, moved            bool
	// screen: cells of the frame as drawn (dialogs, editor, footer), not transcript content; it
	// does not follow scrolling, as what it holds is only ever what is on screen.
	screen             bool
	unit, clicks       int
	unitStart, unitEnd mousePoint
	scrollbar          bool
	lastClickAt        time.Time
}

// selectionAutoScroll drives the edge-drag auto-scroll: while a selection
// drag holds the pointer at (or past) the viewport's top or bottom edge, a
// single owned timer scrolls the viewport and extends the selection until
// the pointer re-enters the body or the drag ends. All fields are guarded by
// renderMu; generation identifies the live timer so in-flight callbacks of a
// stopped one are no-ops.
type selectionAutoScroll struct {
	timer      *time.Timer
	generation uint64
	rows       int           // signed rows per tick: negative up, positive down, 0 idle
	column     int           // content column the extending focus keeps while scrolling
	interval   time.Duration // test seam; zero means selectionScrollInterval
}

// TUI owns focus and performs synchronized line-level differential rendering.
type TUI struct {
	Container
	terminal Terminal

	renderMu            sync.Mutex
	previousLines       []string
	previousWidth       int
	previousHeight      int
	cursorRow           int
	hardwareCursorRow   int
	maxLinesRendered    int
	previousViewportTop int
	fullRedraws         int
	previousImageIDs    []uint32
	heldPictures        map[uint32]int // the version of each picture the terminal holds
	frame               []string       // the last composited frame, before selection highlight
	clearOnShrink       bool
	showHardwareCursor  bool
	viewportBody        Component
	viewportChrome      Component
	viewportEnd         int
	viewportBodyLines   int
	viewportBodyHeight  int
	viewportBodyWidth   int
	viewportFollow      bool
	jumpButtonShown     bool
	selection           mouseSelection
	selectionScroll     selectionAutoScroll
	selectionHandler    func(string)
	selectionStyle      StyleFunc
	chromeTop           int
	chromeTrim          int
	mouseOverlays       []mouseOverlayBox
	mouseClick          mousePoint
	mouseClickAt        time.Time
	mouseClicks         int
	mouseCapture        MouseHandler
	mouseCaptureOrigin  mousePoint
	mousePress          MouseEvent // the press the capturing component took, in screen cells
	mouseHover          MouseHandler

	lifecycleMu        sync.RWMutex
	stopped            bool
	hasStarted         bool
	mouseViewport      bool
	crashRestoreCancel func()
	terminalBlurred    atomic.Bool

	focusMu             sync.RWMutex
	focused             Component
	mouseMotion         bool
	viewportMouseMotion bool
	listeners           []inputListenerEntry
	nextListener        uint64
	OnDebug             func()

	focusOrderCounter   uint64
	overlayStack        []*overlayStackEntry
	overlayFocusRestore overlayFocusRestoreState

	colorMu                                 sync.Mutex
	nextOsc11BackgroundQuery                uint64
	osc11BackgroundReplies                  uint64
	terminalBackgroundListeners             []terminalBackgroundListenerEntry
	nextTerminalBackgroundListener          uint64
	pendingOsc11BackgroundQueries           []*pendingOsc11BackgroundQuery
	terminalColorSchemeListeners            []terminalColorSchemeListenerEntry
	nextTerminalColorSchemeListener         uint64
	terminalColorSchemeNotificationsEnabled bool
	notificationMu                          sync.Mutex

	scheduleMu       sync.Mutex
	renderDispatchMu sync.Mutex
	renderRequested  bool
	renderTimer      *time.Timer
	renderGeneration uint64
	lastRender       time.Time
	afterRender      []func()
}

func NewTUI(terminal Terminal) *TUI {
	return &TUI{terminal: terminal, clearOnShrink: os.Getenv("ORB_CLEAR_ON_SHRINK") == "1", showHardwareCursor: os.Getenv("ORB_HARDWARE_CURSOR") == "1", stopped: true}
}

func (ui *TUI) setStopped(stopped bool) {
	ui.lifecycleMu.Lock()
	ui.stopped = stopped
	ui.lifecycleMu.Unlock()
}

func (ui *TUI) isStopped() bool {
	ui.lifecycleMu.RLock()
	defer ui.lifecycleMu.RUnlock()
	return ui.stopped
}

func (ui *TUI) Terminal() Terminal { return ui.terminal }
func (ui *TUI) FullRedraws() int {
	ui.renderMu.Lock()
	defer ui.renderMu.Unlock()
	return ui.fullRedraws
}
func (ui *TUI) ClearOnShrink() bool {
	ui.renderMu.Lock()
	defer ui.renderMu.Unlock()
	return ui.clearOnShrink
}
func (ui *TUI) SetClearOnShrink(enabled bool) {
	ui.renderMu.Lock()
	ui.clearOnShrink = enabled
	ui.renderMu.Unlock()
}
func (ui *TUI) ShowHardwareCursor() bool {
	ui.renderMu.Lock()
	defer ui.renderMu.Unlock()
	return ui.showHardwareCursor
}
func (ui *TUI) SetShowHardwareCursor(enabled bool) {
	ui.renderMu.Lock()
	ui.showHardwareCursor = enabled
	ui.renderMu.Unlock()
	if !enabled {
		ui.terminal.HideCursor()
	}
	ui.RequestRender()
}

// SetViewport keeps chrome pinned below a scrollable body. It is opt-in so
// embedders retain upstream's inline renderer unless they explicitly own the screen.
func (ui *TUI) SetViewport(body, chrome Component) {
	ui.renderMu.Lock()
	ui.viewportBody, ui.viewportChrome, ui.viewportFollow = body, chrome, true
	ui.renderMu.Unlock()
}

// SetViewportMouseMotion lets an interactive transcript receive hover reports.
func (ui *TUI) SetViewportMouseMotion(enabled bool) {
	ui.focusMu.Lock()
	ui.viewportMouseMotion = enabled
	ui.syncMouseMotionLocked()
	ui.focusMu.Unlock()
}

// ViewportBodyHeight is the body height computed for the frame currently being
// rendered. Components may read it from Render after SetViewport.
func (ui *TUI) ViewportBodyHeight() int { return ui.viewportBodyHeight }

func (ui *TUI) SetSelectionHandler(handler func(string)) {
	ui.renderMu.Lock()
	ui.selectionHandler = handler
	ui.renderMu.Unlock()
}

func (ui *TUI) copySelection(text string) {
	ui.renderMu.Lock()
	handler := ui.selectionHandler
	ui.renderMu.Unlock()
	if text != "" && handler != nil {
		handler(text)
	}
}

func (ui *TUI) SetSelectionStyle(style StyleFunc) {
	ui.renderMu.Lock()
	ui.selectionStyle = style
	ui.renderMu.Unlock()
}

func (ui *TUI) AddInputListener(listener InputListener) func() {
	ui.focusMu.Lock()
	ui.nextListener++
	id := ui.nextListener
	ui.listeners = append(ui.listeners, inputListenerEntry{id: id, listener: listener})
	ui.focusMu.Unlock()
	return func() {
		ui.focusMu.Lock()
		defer ui.focusMu.Unlock()
		for index, candidate := range ui.listeners {
			if candidate.id == id {
				ui.listeners = append(ui.listeners[:index], ui.listeners[index+1:]...)
				return
			}
		}
	}
}

// TerminalFocused reports whether the terminal window has focus, as the
// viewport's focus reports tell; a terminal that sends none stays focused.
func (ui *TUI) TerminalFocused() bool { return !ui.terminalBlurred.Load() }

// Attention reaches a user who left the terminal: a desktop notification
// where the terminal posts one, the bell elsewhere, nothing while focused.
func (ui *TUI) Attention(title, body string) {
	if ui.TerminalFocused() || ui.handedBack() {
		return
	}
	clean := func(text string) string {
		return strings.Map(func(r rune) rune {
			if r < 0x20 || r == 0x7f || r >= 0x80 && r < 0xa0 {
				return -1
			}
			return r
		}, text)
	}
	title, body = clean(title), clean(body)
	sequence := "\a"
	switch GetCapabilities().Notify {
	case termcaps.NotifyNone:
		return
	case termcaps.NotifyOSC9:
		sequence = "\x1b]9;" + title + ": " + body + "\x07"
	case termcaps.NotifyOSC99:
		sequence = "\x1b]99;i=orb:d=0;" + title + "\x1b\\\x1b]99;i=orb:p=body;" + body + "\x1b\\"
	case termcaps.NotifyOSC777:
		sequence = "\x1b]777;notify;" + strings.ReplaceAll(title, ";", ",") + ";" + body + "\x1b\\"
	}
	ui.terminal.Write(sequence)
}

func (ui *TUI) Start() error {
	ui.setStopped(false)
	ui.terminalBlurred.Store(false)
	ui.renderMu.Lock()
	viewport := ui.viewportBody != nil
	ui.renderMu.Unlock()
	if viewport {
		ui.terminal.Write(alternateScreenOn)
	}
	if err := ui.terminal.Start(ui.handleInput, ui.RequestRender); err != nil {
		if viewport {
			ui.terminal.Write(alternateScreenOff)
		}
		ui.setStopped(true)
		return err
	}
	ui.lifecycleMu.Lock()
	ui.hasStarted = true
	ui.mouseViewport = viewport
	ui.crashRestoreCancel = registerCrashRestore(func() {
		ui.setStopped(true)
		// stopTerminal ends in ProcessTerminal.Stop, which blocks on
		// terminal.mu and buffer.mu; the panicking goroutine may still hold
		// either (both are locked without defer), which would turn the crash
		// into a hang. Write the UI resets directly (no UI mutexes either)
		// and leave termios restore to the terminal's own crash restore,
		// calling Stop only for terminals without one.
		ui.terminal.Write(terminalColorSchemeNotificationsOff)
		ui.terminal.ShowCursor()
		ui.terminal.Write(scrollOnOutputOn)
		if viewport {
			ui.terminal.Write(alternateScreenOff)
		}
		if _, selfRestoring := ui.terminal.(interface{ crashRestoresSelf() }); !selfRestoring {
			_ = ui.terminal.Stop()
		}
	})
	ui.lifecycleMu.Unlock()
	// A restart (external editor, crash recovery) re-enters with a motion
	// component still focused; the off sequence cleared 1003, so re-assert it.
	ui.focusMu.RLock()
	motion := ui.mouseMotion
	ui.focusMu.RUnlock()
	if viewport && motion {
		ui.terminal.Write(mouseMotionOn)
	}
	// Keep terminal scrollback stationary while live output updates the active cursor.
	ui.terminal.Write(scrollOnOutputOff)
	ui.terminal.HideCursor()
	ui.notificationMu.Lock()
	ui.colorMu.Lock()
	notificationsEnabled := ui.terminalColorSchemeNotificationsEnabled
	ui.colorMu.Unlock()
	if notificationsEnabled {
		ui.terminal.Write(terminalColorSchemeNotificationsOn)
	}
	ui.notificationMu.Unlock()
	if GetCapabilities().Images != "" {
		ui.terminal.Write("\x1b[16t")
	}
	ui.RenderNow()
	return nil
}

func (ui *TUI) Stop() error {
	ui.setStopped(true)
	ui.lifecycleMu.Lock()
	crashRestoreCancel := ui.crashRestoreCancel
	ui.crashRestoreCancel = nil
	ui.lifecycleMu.Unlock()
	if crashRestoreCancel != nil {
		crashRestoreCancel()
	}
	ui.renderDispatchMu.Lock()
	ui.scheduleMu.Lock()
	ui.renderGeneration++
	if ui.renderTimer != nil {
		ui.renderTimer.Stop()
		ui.renderTimer = nil
	}
	ui.renderRequested = false
	ui.scheduleMu.Unlock()
	ui.renderDispatchMu.Unlock()
	ui.renderMu.Lock()
	ui.stopSelectionScrollLocked()
	ui.mouseCapture = nil
	lines, row, viewport := len(ui.previousLines), ui.hardwareCursorRow, ui.viewportBody != nil
	pixels := ui.dropPictures()
	ui.renderMu.Unlock()
	if pixels != "" {
		ui.terminal.Write(pixels)
	}
	if lines > 0 && !viewport {
		ui.terminal.Write(" ")
		if difference := lines - row; difference != 0 {
			ui.terminal.MoveBy(difference)
		}
		ui.terminal.Write("\r\n")
	}
	return ui.stopTerminal(viewport)
}

func (ui *TUI) stopTerminal(viewport bool) error {
	ui.notificationMu.Lock()
	ui.colorMu.Lock()
	notificationsEnabled := ui.terminalColorSchemeNotificationsEnabled
	ui.colorMu.Unlock()
	if notificationsEnabled {
		ui.terminal.Write(terminalColorSchemeNotificationsOff)
	}
	ui.notificationMu.Unlock()
	ui.terminal.ShowCursor()
	ui.terminal.Write(scrollOnOutputOn)
	if viewport {
		ui.terminal.Write(alternateScreenOff)
	}
	return ui.terminal.Stop()
}

func (ui *TUI) Invalidate() {
	ui.renderMu.Lock()
	ui.Container.Invalidate()
	ui.focusMu.RLock()
	overlays := append([]*overlayStackEntry(nil), ui.overlayStack...)
	ui.focusMu.RUnlock()
	for _, overlay := range overlays {
		invalidate(overlay.component)
	}
	ui.renderMu.Unlock()
	ui.RequestRender()
}

func (ui *TUI) RequestRender() {
	if ui.isStopped() {
		return
	}
	ui.scheduleMu.Lock()
	if ui.renderRequested {
		ui.scheduleMu.Unlock()
		return
	}
	ui.renderRequested = true
	ui.renderGeneration++
	generation := ui.renderGeneration
	delay := max(time.Duration(0), minRenderInterval-time.Since(ui.lastRender))
	ui.renderTimer = time.AfterFunc(delay, guarded(func() {
		ui.renderDispatchMu.Lock()
		defer ui.renderDispatchMu.Unlock()
		ui.scheduleMu.Lock()
		if generation != ui.renderGeneration || !ui.renderRequested {
			ui.scheduleMu.Unlock()
			return
		}
		ui.renderRequested, ui.renderTimer, ui.lastRender = false, nil, time.Now()
		ui.scheduleMu.Unlock()
		ui.RenderNow()
	}))
	ui.scheduleMu.Unlock()
}

func (ui *TUI) ForceRender() {
	ui.renderDispatchMu.Lock()
	defer ui.renderDispatchMu.Unlock()
	ui.scheduleMu.Lock()
	ui.renderGeneration++
	if ui.renderTimer != nil {
		ui.renderTimer.Stop()
		ui.renderTimer = nil
	}
	ui.renderRequested = false
	ui.lastRender = time.Now()
	ui.scheduleMu.Unlock()
	ui.renderMu.Lock()
	ui.previousLines, ui.previousWidth, ui.previousHeight = nil, -1, -1
	ui.cursorRow, ui.hardwareCursorRow, ui.maxLinesRendered, ui.previousViewportTop = 0, 0, 0, 0
	ui.renderMu.Unlock()
	ui.RenderNow()
}

func (ui *TUI) handleInput(data string) {
	// Any-motion tracking delivers mouse reports at pointer speed, and none of
	// the terminal-response parsers below can match one. Only the listener
	// chain legitimately observes raw mouse bytes (extensions register
	// listeners through OnTerminalInput), so the fast path yields when one is
	// registered.
	if IsMouseReport(data) && !ui.hasInputListeners() {
		ui.routeMouseInput(data)
		return
	}
	if ui.consumeOsc11BackgroundResponse(data) {
		return
	}
	if ui.consumeTerminalColorSchemeReport(data) {
		return
	}
	if data == focusInReport || data == focusOutReport {
		ui.terminalBlurred.Store(data == focusOutReport)
		return
	}
	ui.focusMu.RLock()
	entries := append([]inputListenerEntry(nil), ui.listeners...)
	ui.focusMu.RUnlock()
	for _, entry := range entries {
		result := entry.listener(data)
		if result.Consume {
			return
		}
		if result.Data != nil {
			data = *result.Data
		}
		if data == "" {
			return
		}
	}
	if height, width, ok := parseCellSizeResponse(data); ok {
		if height > 0 && width > 0 {
			SetCellDimensions(CellDimensions{WidthPx: width, HeightPx: height})
			ui.Invalidate()
		}
		return
	}
	if MatchesKey(data, "shift+ctrl+d") && ui.OnDebug != nil {
		ui.OnDebug()
		return
	}
	if IsMouseReport(data) {
		ui.routeMouseInput(data)
		return
	}
	if ui.handleViewportInput(data) {
		ui.RequestRender()
		return
	}
	ui.focusMu.Lock()
	if focusedOverlay := ui.overlayForComponentLocked(ui.focused); focusedOverlay != nil && !ui.isOverlayVisibleLocked(focusedOverlay) {
		if top := ui.topmostVisibleOverlayLocked(); top != nil {
			ui.setFocusLocked(top.component, overlayFocusRestoreClear)
		} else {
			ui.setFocusLocked(focusedOverlay.preFocus, overlayFocusRestorePreserve)
		}
	}
	if ui.overlayForComponentLocked(ui.focused) == nil {
		restoreState := ui.visibleOverlayFocusRestoreLocked()
		if restoreState.status == overlayFocusRestoreEligible {
			ui.setFocusLocked(restoreState.overlay.component, overlayFocusRestoreClear)
		} else if restoreState.status == overlayFocusRestoreBlocked && restoreState.blockedBy != ui.focused {
			if restoreState.resume.kind == overlayFocusResumeOverlay {
				ui.setFocusLocked(restoreState.overlay.component, overlayFocusRestoreClear)
			} else {
				ui.clearOverlayFocusRestoreLocked()
				ui.setFocusLocked(restoreState.resume.target, overlayFocusRestoreClear)
			}
		}
	}
	focused := ui.focused
	ui.focusMu.Unlock()
	handler, ok := focused.(InputHandler)
	if !ok {
		return
	}
	if IsKeyRelease(data) {
		if consumer, ok := focused.(KeyReleaseConsumer); !ok || !consumer.WantsKeyRelease() {
			return
		}
	}
	handler.HandleInput(KeyEvent{Raw: data, Key: ParseKey(data), Type: KeyEventTypeOf(data)})
	ui.RequestRender()
}

func (ui *TUI) hasInputListeners() bool {
	ui.focusMu.RLock()
	defer ui.focusMu.RUnlock()
	return len(ui.listeners) > 0
}

// routeMouseInput dispatches one mouse report and schedules a frame only when
// the report could have changed one.
func (ui *TUI) routeMouseInput(data string) {
	if ui.handleMouse(data) {
		ui.RequestRender()
	}
}

func (ui *TUI) handleViewportInput(data string) bool {
	// A visible overlay that holds focus keeps these keys: they would scroll
	// history it covers, and extension custom UI never sees them otherwise.
	ui.focusMu.RLock()
	deferToOverlay := ui.visibleOverlayForComponentLocked(ui.focused) != nil
	ui.focusMu.RUnlock()
	ui.renderMu.Lock()
	if ui.viewportBody == nil {
		ui.renderMu.Unlock()
		return false
	}
	consumed := true
	selected := ""
	step := max(1, ui.viewportBodyHeight)
	switch {
	// Escape clears selection before app-level cancellation, including after release.
	case MatchesKey(data, "escape") && (ui.selection.active || ui.selection.moved && !deferToOverlay):
		ui.clearSelectionLocked()
	case deferToOverlay:
		consumed = false
	case ui.selection.moved && (MatchesKey(data, "ctrl+c") || MatchesKey(data, "super+c")):
		selected = ui.selectedTextLocked()
	case MatchesKey(data, "ctrl+pageup"):
		ui.clearSelectionLocked()
		ui.scrollViewportLocked(-step)
	case MatchesKey(data, "ctrl+pagedown"):
		ui.clearSelectionLocked()
		ui.scrollViewportLocked(step)
	case MatchesKey(data, "ctrl+end"):
		ui.clearSelectionLocked()
		ui.viewportFollow = true
	default:
		if !IsKeyRelease(data) && ui.selection.moved {
			ui.clearSelectionLocked()
		}
		consumed = false
	}
	ui.renderMu.Unlock()
	if selected != "" {
		ui.copySelection(selected)
	}
	return consumed
}

// syncMouseMotionLocked keeps any-motion tracking scoped to hover-aware UI:
// 1003 floods reports. Callers hold focusMu; the terminal write is safe
// there because Write takes only the terminal's own leaf mutex.
func (ui *TUI) syncMouseMotionLocked() {
	wants := ui.viewportMouseMotion
	if handler, ok := ui.focused.(MouseMotionHandler); ok {
		wants = wants || handler.WantsMouseMotion()
	}
	if wants == ui.mouseMotion {
		return
	}
	ui.mouseMotion = wants
	ui.lifecycleMu.RLock()
	live := !ui.stopped && ui.mouseViewport
	ui.lifecycleMu.RUnlock()
	if !live {
		return
	}
	if wants {
		ui.terminal.Write(mouseMotionOn)
	} else {
		ui.terminal.Write(mouseMotionOff)
	}
}

// SyncMouseMotion re-evaluates the focused component's WantsMouseMotion
// answer. Components whose answer changes while they keep focus — the
// editor's autocomplete popup — call it on every transition; focus changes
// resync on their own.
func (ui *TUI) SyncMouseMotion() {
	ui.focusMu.Lock()
	ui.syncMouseMotionLocked()
	ui.focusMu.Unlock()
}

// handleMouse is the single mouse routing path, strictly position-based:
// the event goes to the component under the cursor (topmost overlay first,
// then chrome and transcript), and only if that
// component declines does it fall back to the TUI-owned viewport — wheel
// scroll, scrollbar, and text selection. Focus never receives mouse events;
// it only gates any-motion (?1003) tracking. So a wheel over the transcript
// scrolls the transcript no matter what holds focus, and a wheel over a
// selector steps that selector. Dispatch runs outside renderMu because
// handlers re-enter the TUI to change focus or swap the component they live
// in. The return reports whether the frame may have changed.
func (ui *TUI) handleMouse(data string) bool {
	event, ok := parseMouse(data)
	if !ok {
		// Reports parseMouse rejects (legacy X10, horizontal wheel) are
		// swallowed rather than leaked to the key path, and render as before.
		return true
	}
	ui.renderMu.Lock()
	if ui.mouseCapture != nil && (event.Type == MouseDrag || event.Type == MouseRelease) {
		handler, press, local := ui.mouseCapture, ui.mousePress, event
		local.Row -= ui.mouseCaptureOrigin.row
		local.Column -= ui.mouseCaptureOrigin.column
		local.Clicks = press.Clicks
		if event.Type == MouseRelease {
			ui.mouseCapture = nil
		}
		ui.renderMu.Unlock()
		// A press is a click only until the pointer leaves its cell: a drag the
		// component does not take selects text from the press, and its click never completes.
		switch {
		case event.Type == MouseRelease:
			return handler.HandleMouse(local)
		case event.Row == press.Row && event.Column == press.Column:
			return false
		case handler.HandleMouse(local) || ui.selectionHandler == nil:
			return true
		}
		ui.renderMu.Lock()
		ui.mouseCapture, ui.mouseClickAt = nil, time.Time{} // a drag is no click toward a double click
		ui.startSelectionLocked(press)
		ui.renderMu.Unlock()
		ui.handleViewportMouse(event)
		return true
	}
	if event.Type == MousePress {
		ui.mouseCapture = nil
	}
	// The pill sits over transcript rows, so it must win before component dispatch.
	if event.Type == MousePress && event.Button == 0 && !ui.selection.active && ui.jumpButtonHitLocked(event) {
		ui.clearSelectionLocked()
		ui.viewportFollow = true
		ui.renderMu.Unlock()
		return true
	}
	// Shift extends component text selections; Alt/Ctrl bypass clickable chrome.
	dispatch := !ui.selection.active && !ui.selection.scrollbar && !event.Alt && !event.Ctrl
	local := event
	var handler MouseHandler
	var previousHover MouseHandler
	if dispatch {
		if event.Type == MousePress {
			point := mousePoint{row: event.Row, column: event.Column}
			local.Clicks = 1
			if point == ui.mouseClick && time.Since(ui.mouseClickAt) <= doubleClickInterval {
				local.Clicks = ui.mouseClicks%3 + 1
			}
			ui.mouseClick, ui.mouseClickAt, ui.mouseClicks = point, time.Now(), local.Clicks
		}
		for index := len(ui.mouseOverlays) - 1; index >= 0; index-- {
			box := ui.mouseOverlays[index]
			if !box.modal {
				continue
			}
			if event.Row >= box.row && event.Row < box.row+box.height && event.Column >= box.col && event.Column < box.col+box.width {
				break
			}
			previousHover := ui.mouseHover
			ui.mouseHover = nil
			ui.renderMu.Unlock()
			if previousHover != nil {
				previousHover.HandleMouse(MouseEvent{Type: MouseMove, Row: -1})
			}
			// Use the dialog's cancellation path so pending results and focus are restored.
			if event.Type == MousePress && event.Button == 0 && local.Clicks == 1 {
				if input, ok := box.component.(InputHandler); ok {
					input.HandleInput(KeyEvent{Raw: "\x1b", Key: "escape", Type: KeyPress})
				}
			}
			return event.Type != MouseMove
		}
		handler, local, dispatch = ui.mouseTargetLocked(local)
	}
	if event.Type == MouseMove {
		previousHover = ui.mouseHover
		ui.mouseHover = nil
		if dispatch {
			ui.mouseHover = handler
		}
	}
	ui.renderMu.Unlock()
	changed := false
	if previousHover != nil && (handler == nil || !componentsEqual(previousHover.(Component), handler.(Component))) {
		changed = previousHover.HandleMouse(MouseEvent{Type: MouseMove, Row: -1})
	}
	if dispatch && handler.HandleMouse(local) {
		if event.Type == MousePress && event.Button == 0 {
			ui.renderMu.Lock()
			ui.clearSelectionLocked()
			ui.mouseCapture, ui.mousePress = handler, event
			ui.mousePress.Clicks = local.Clicks
			ui.mouseCaptureOrigin = mousePoint{row: event.Row - local.Row, column: event.Column - local.Column}
			ui.renderMu.Unlock()
		}
		return true
	}
	ui.handleViewportMouse(event)
	// The viewport fallback has no MouseMove case, so hover motion no
	// component consumed left the frame exactly as it was — and with ?1003 on
	// those reports arrive at pointer speed.
	return changed || event.Type != MouseMove
}

// mouseTargetLocked resolves the component under the cursor. Windowed
// transcript containers use their cached line index for long conversations.
func (ui *TUI) mouseTargetLocked(event MouseEvent) (MouseHandler, MouseEvent, bool) {
	// ponytail: only the alternate-screen viewport knows its screen origin, so
	// inline TUIs stay keyboard-only; query the cursor position on Start to
	// anchor them.
	if ui.viewportBody == nil {
		return nil, event, false
	}
	for index := len(ui.mouseOverlays) - 1; index >= 0; index-- {
		box := ui.mouseOverlays[index]
		if event.Row < box.row || event.Row >= box.row+box.height ||
			event.Column < box.col || event.Column >= box.col+box.width {
			continue
		}
		handler, row, ok := mouseTargetAt(box.component, box.width, event.Row-box.row)
		event.Row, event.Column = row, event.Column-box.col
		return handler, event, ok
	}
	if event.Row >= 0 && event.Row < ui.viewportBodyHeight {
		start, end := ui.viewportRangeLocked()
		if event.Row < end-start {
			handler, row, ok := mouseTargetAt(ui.viewportBody, max(1, ui.viewportBodyWidth), start+event.Row)
			event.Row = row
			return handler, event, ok
		}
	}
	if event.Row < ui.chromeTop {
		return nil, event, false
	}
	handler, row, ok := mouseTargetAt(ui.viewportChrome, max(1, ui.terminal.Columns()), event.Row-ui.chromeTop+ui.chromeTrim)
	event.Row = row
	return handler, event, ok
}

func (ui *TUI) handleViewportMouse(event MouseEvent) {
	ui.renderMu.Lock()
	if ui.viewportBody == nil {
		ui.renderMu.Unlock()
		return
	}
	var selected string
	var clickHandler MouseHandler
	var clickEvent MouseEvent
	switch {
	case event.Type == MouseRelease && ui.selection.scrollbar:
		ui.selection.scrollbar = false
	case event.Type == MouseDrag && ui.selection.scrollbar:
		ui.scrollViewportToLocked(event.Row)
	case event.Type == MouseRelease && ui.selection.active && ui.selection.screen:
		ui.extendScreenSelectionLocked(event)
		if ui.selection.moved {
			selected = ui.selectedTextLocked()
		}
		ui.selection.active = false
	case event.Type == MouseDrag && ui.selection.active && ui.selection.screen:
		ui.extendScreenSelectionLocked(event)
	case event.Type == MouseRelease && ui.selection.active:
		ui.stopSelectionScrollLocked()
		if point, ok := ui.bodyPointLocked(event.Column, event.Row, true); ok {
			ui.extendSelectionLocked(point)
		}
		if ui.selection.moved {
			selected = ui.selectedTextLocked()
		} else if (event.Button == 0 || event.Button == 3) && !event.Shift && !event.Alt && !event.Ctrl && ui.selection.clicks == 1 {
			if point, ok := ui.bodyPointLocked(event.Column, event.Row, false); ok && point == ui.selection.anchor {
				clickHandler, clickEvent, _ = ui.mouseTargetLocked(event)
			}
		}
		ui.selection.active = false
	case event.Type == MouseDrag && ui.selection.active:
		if point, ok := ui.bodyPointLocked(event.Column, event.Row, true); ok {
			ui.extendSelectionLocked(point)
		}
		ui.updateSelectionScrollLocked(event)
	case event.Type == MouseWheelUp || event.Type == MouseWheelDown:
		delta := 3
		if event.Type == MouseWheelUp {
			delta = -3
		}
		if ui.selection.active {
			// A wheel mid-drag scrolls explicitly: the edge timer yields, the
			// content-anchored selection stays put, and the focus keeps
			// tracking whatever content flows under the stationary pointer.
			ui.stopSelectionScrollLocked()
			ui.scrollViewportLocked(delta)
			if point, ok := ui.bodyPointLocked(event.Column, event.Row, true); ok {
				ui.extendSelectionLocked(point)
			}
		} else {
			ui.scrollViewportLocked(delta)
		}
	case event.Type == MousePress && event.Button == 0 && event.Column == ui.terminal.Columns()-1 && event.Row < ui.viewportBodyHeight && ui.viewportBodyLines > ui.viewportBodyHeight:
		ui.stopSelectionScrollLocked()
		ui.selection = mouseSelection{scrollbar: true}
		ui.scrollViewportToLocked(event.Row)
	case event.Type == MousePress && event.Button == 0 && ui.selectionHandler != nil:
		ui.startSelectionLocked(event)
	}
	handler := ui.selectionHandler
	ui.renderMu.Unlock()
	if clickHandler != nil {
		clickHandler.HandleMouse(clickEvent)
	}
	if selected != "" && handler != nil {
		handler(selected)
	}
}

// startSelectionLocked anchors a selection at a press: transcript content
// follows scrolling; anything else, a dialog over the transcript included,
// selects the cells as drawn.
func (ui *TUI) startSelectionLocked(event MouseEvent) {
	ui.stopSelectionScrollLocked()
	point, ok := ui.bodyPointLocked(event.Column, event.Row, false)
	if !ok || ui.modalAtLocked(event) {
		here := mousePoint{row: event.Row, column: event.Column}
		ui.selection = mouseSelection{anchor: here, focus: here, active: true, screen: true}
	} else {
		previous, now := ui.selection, time.Now()
		clicks := 1
		if point == previous.lastClick && now.Sub(previous.lastClickAt) <= doubleClickInterval {
			clicks = previous.clicks%3 + 1
		}
		ui.selection = mouseSelection{anchor: point, focus: point, active: true, lastClick: point, lastClickAt: now, clicks: clicks}
		if event.Shift && previous.moved {
			ui.selection.anchor = previous.anchor
			ui.extendSelectionLocked(point)
		} else if clicks > 1 {
			ui.selection.unit = clicks
			ui.selection.unitStart, ui.selection.unitEnd = ui.selectionUnitBoundsLocked(point)
			ui.extendSelectionLocked(point)
		}

		if ui.viewportFollow && ui.viewportBodyLines > ui.viewportBodyHeight {
			ui.viewportEnd, ui.viewportFollow = ui.viewportBodyLines, false
		}
	}
}

// viewportRangeLocked returns the half-open body content range [start, end)
// the viewport currently shows, from live scroll state rather than the last
// rendered frame.
func (ui *TUI) viewportRangeLocked() (start, end int) {
	end = ui.viewportEnd
	if ui.viewportFollow {
		end = ui.viewportBodyLines
	}
	end = max(0, min(end, ui.viewportBodyLines))
	return max(0, end-ui.viewportBodyHeight), end
}

// bodyPointLocked maps a screen cell to transcript content coordinates.
// clamp=false rejects positions outside the visible transcript (selection
// starts); clamp=true snaps strays — chrome rows, the scrollbar column —
// back onto the nearest transcript cell (drag, release, wheel extension).
func (ui *TUI) bodyPointLocked(column, row int, clamp bool) (mousePoint, bool) {
	if ui.viewportBody == nil || ui.viewportBodyHeight <= 0 {
		return mousePoint{}, false
	}
	start, end := ui.viewportRangeLocked()
	visible := end - start
	if visible <= 0 {
		return mousePoint{}, false
	}
	if !clamp && (row < 0 || row >= visible) {
		return mousePoint{}, false
	}
	row = max(0, min(row, visible-1))
	column = max(0, min(column, max(0, ui.viewportBodyWidth-1)))
	return mousePoint{row: start + row, column: column}, true
}

// modalAtLocked reports whether a dialog covers the pressed cell.
func (ui *TUI) modalAtLocked(event MouseEvent) bool {
	for _, box := range ui.mouseOverlays {
		if box.modal && event.Row >= box.row && event.Row < box.row+box.height && event.Column >= box.col && event.Column < box.col+box.width {
			return true
		}
	}
	return false
}

func (ui *TUI) extendScreenSelectionLocked(event MouseEvent) {
	focus := mousePoint{row: max(0, min(event.Row, len(ui.frame)-1)), column: max(0, event.Column)}
	ui.selection.focus = focus
	ui.selection.moved = ui.selection.moved || focus != ui.selection.anchor
}

func (ui *TUI) clearSelectionLocked() {
	ui.stopSelectionScrollLocked()
	ui.selection = mouseSelection{}
}

// updateSelectionScrollLocked re-evaluates the edge-drag zones on every drag
// report: the top and bottom visible body rows (and anything past them, into
// the chrome) drive auto-scroll in that direction, anywhere else stops it.
func (ui *TUI) updateSelectionScrollLocked(event MouseEvent) {
	if !ui.selection.active || ui.viewportBodyHeight <= 0 {
		ui.stopSelectionScrollLocked()
		return
	}
	rows := 0
	bottom := ui.viewportBodyHeight - 1
	switch {
	case event.Row <= 0:
		rows = -selectionScrollRate(-event.Row)
	case event.Row >= bottom:
		rows = selectionScrollRate(event.Row - bottom)
	default:
		ui.stopSelectionScrollLocked()
		return
	}
	ui.selectionScroll.rows = rows
	ui.selectionScroll.column = max(0, min(event.Column, max(0, ui.viewportBodyWidth-1)))
	if ui.selectionScroll.timer == nil {
		ui.armSelectionScrollLocked()
	}
}

// armSelectionScrollLocked schedules the next tick. One timer serves a whole
// drag — it is re-armed from the tick every 50ms — so subsequent arms Reset
// the timer the drag already owns instead of allocating a timer and a closure
// per tick. The generation therefore identifies the timer, not the tick.
func (ui *TUI) armSelectionScrollLocked() {
	interval := ui.selectionScroll.interval
	if interval <= 0 {
		interval = selectionScrollInterval
	}
	if ui.selectionScroll.timer != nil {
		ui.selectionScroll.timer.Reset(interval)
		return
	}
	ui.selectionScroll.generation++
	generation := ui.selectionScroll.generation
	ui.selectionScroll.timer = time.AfterFunc(interval, guarded(func() { ui.selectionScrollTick(generation) }))
}

func (ui *TUI) stopSelectionScrollLocked() {
	ui.selectionScroll.generation++
	if ui.selectionScroll.timer != nil {
		ui.selectionScroll.timer.Stop()
		ui.selectionScroll.timer = nil
	}
	ui.selectionScroll.rows = 0
}

// selectionScrollRate is the auto-scroll rate curve: one row per tick with
// the pointer resting on the edge row, one row faster for every row of
// overshoot past it, capped.
func selectionScrollRate(overshoot int) int {
	return min(1+max(0, overshoot), selectionScrollMaxRows)
}

// selectionScrollTick is the auto-scroll timer callback: scroll one rate step,
// pin the selection focus to the row that just scrolled into the edge, rearm.
// The generation check invalidates callbacks that raced a stop or a re-arm.
func (ui *TUI) selectionScrollTick(generation uint64) {
	ui.renderMu.Lock()
	scroll := &ui.selectionScroll
	if generation != scroll.generation || scroll.timer == nil {
		ui.renderMu.Unlock()
		return
	}
	if scroll.rows == 0 || !ui.selection.active {
		scroll.timer, scroll.rows = nil, 0
		ui.renderMu.Unlock()
		return
	}
	ui.scrollViewportLocked(scroll.rows)
	start, end := ui.viewportRangeLocked()
	if end > start {
		row := start
		if scroll.rows > 0 {
			row = end - 1
		}
		point := mousePoint{row: row, column: scroll.column}
		ui.extendSelectionLocked(point)
	}
	ui.armSelectionScrollLocked()
	ui.renderMu.Unlock()
	ui.RequestRender()
}

func (selection mouseSelection) bounds() (mousePoint, mousePoint) {
	start, end := selection.anchor, selection.focus
	if end.row < start.row || end.row == start.row && end.column < start.column {
		start, end = end, start
	}
	return start, end
}

// contentColumns is a row's content area: the innermost one a container
// bracketed on it, or the whole row.
func contentColumns(line string) (first, last int) {
	first, last = 0, VisibleWidth(line)
	if open := strings.LastIndex(line, contentStart); open >= 0 {
		first = VisibleWidth(line[:open])
		if close := strings.Index(line[open:], contentEnd); close >= 0 {
			last = VisibleWidth(line[:open+close])
		}
	}
	return first, last
}

// selectionColumns is the selected part of a row's content area.
func selectionColumns(line string, row int, start, end mousePoint) (int, int) {
	first, last := contentColumns(line)
	from, to := first, last
	if row == start.row {
		from = max(first, start.column)
	}
	if row == end.row {
		to = min(last, end.column+1)
	}
	return min(from, last), to
}

func selectionColumnStart(line string, column int) int {
	current := 0
	for pos := 0; pos < len(line) && current < column; {
		if _, next, ok := extractANSI(line, pos); ok {
			pos = next
			continue
		}
		end := pos
		for end < len(line) {
			if _, _, ok := extractANSI(line, end); ok {
				break
			}
			_, size := utf8.DecodeRuneInString(line[end:])
			end += size
		}
		found := false
		forEachGrapheme(line[pos:end], func(grapheme string) bool {
			width := graphemeWidth(grapheme)
			if current < column && column < current+width {
				column, found = current, true
				return false
			}
			current += width
			return current < column
		})
		if found {
			return column
		}
		pos = end
	}
	return column
}

func plainTerminalText(text string) string {
	text = NormalizeTerminalOutput(blankPictures(text))
	var result strings.Builder
	for pos := 0; pos < len(text); {
		if _, next, ok := extractANSI(text, pos); ok {
			pos = next
			continue
		}
		_, size := utf8.DecodeRuneInString(text[pos:])
		result.WriteString(text[pos : pos+size])
		pos += size
	}
	return result.String()
}

// selectedTextLocked extracts the selected transcript CONTENT: it re-renders
// the selected body line range (never the composed frame, so chrome and the
// scrollbar column can't leak in) and strips presentation decoration so the
// clipboard receives clean message text.
func (ui *TUI) selectedTextLocked() string {
	start, end := ui.selection.bounds()
	// A screen selection reads the cells as drawn, with the same wrap and content metadata.
	if ui.selection.screen {
		end.row = min(end.row, len(ui.frame)-1)
		if start.row > end.row {
			return ""
		}
		return selectedContent(ui.frame[start.row:end.row+1], start, end)
	}
	if ui.viewportBody == nil || ui.viewportBodyLines <= 0 {
		return ""
	}
	start.row = max(0, min(start.row, ui.viewportBodyLines-1))
	end.row = max(start.row, min(end.row, ui.viewportBodyLines-1))
	return selectedContent(componentLines(ui.viewportBody, ui.viewportBodyWidth, start.row, end.row+1), start, end)
}

// selectedContent is the clean text of selected rows, lines being rows
// start.row through end.row: soft wraps join as written, presentation drops.
func selectedContent(lines []string, start, end mousePoint) string {
	rows := make([]string, 0, len(lines))
	joins := make([]string, len(lines))
	firstFull := true
	for index, line := range lines {
		joins[index] = "\n"
		marker := strings.Index(line, softWrapMarker)
		if marker >= 0 {
			if stop := strings.IndexByte(line[marker+len(softWrapMarker):], '\a'); stop >= 0 {
				joins[index] = line[marker+len(softWrapMarker) : marker+len(softWrapMarker)+stop]
			}
		}
		row := start.row + index
		from, to := selectionColumns(line, row, start, end)
		if row == start.row {
			// A start in the row's margin starts at its content.
			first, last := contentColumns(line)
			if from <= first+selectionMarginWidth(plainTerminalText(SliceByColumn(line, first, last-first, false))) {
				from = first
			}
			firstFull = from == first
		}
		if index > 0 && marker >= 0 {
			from = max(from, VisibleWidth(line[:marker]))
		}
		from = selectionColumnStart(line, from)
		rows = append(rows, plainTerminalText(SliceByColumn(line, from, max(0, to-from), false)))
	}
	return joinSelectedContent(rows, firstFull, joins)
}

// selectionMarginWidth measures a line's presentation margin: the leading run
// of band gutter bars and padding spaces (every cell is width one).
func selectionMarginWidth(line string) int {
	margin := 0
	for _, r := range line {
		if r != ' ' && r != BandGutterBar {
			break
		}
		margin++
	}
	return margin
}

// joinSelectedContent turns raw selected cells into paste-clean content.
// Chat bands share one left edge (gutter cell plus box padding), so the
// narrowest margin across the fully-selected rows is presentation on every
// row: stripping exactly that much removes gutter bars and interior padding
// while deeper, content-owned indentation keeps its relative depth. Band
// padding rows collapse to single blank separators between messages.
// firstFull reports whether the first row was selected from column zero;
// a mid-line start contributes no margin and is never dedented.
func joinSelectedContent(rows []string, firstFull bool, joins []string) string {
	margin := -1
	for index, row := range rows {
		rows[index] = strings.TrimRight(row, " \t")
		if index > 0 && joins[index] != "\n" {
			rows[index] = strings.TrimLeft(rows[index], " \t")
			continue
		}
		if index == 0 && !firstFull {
			continue
		}
		if width := selectionMarginWidth(rows[index]); rows[index] != "" && (margin < 0 || width < margin) {
			margin = width
		}
	}
	var joined strings.Builder
	blankPending := false
	for index, row := range rows {
		if row == "" {
			if index+1 < len(rows) && joins[index+1] != "\n" {
				joins[index+1] = joins[index] + joins[index+1]
				continue
			}
			blankPending = joined.Len() > 0
			continue
		}
		if margin > 0 && (index == 0 && firstFull || index > 0 && joins[index] == "\n") {
			strip := min(margin, selectionMarginWidth(row))
			for ; strip > 0; strip-- {
				_, size := utf8.DecodeRuneInString(row)
				row = row[size:]
			}
		}
		if joined.Len() > 0 {
			if blankPending {
				joined.WriteString("\n\n")
			} else {
				joined.WriteString(joins[index])
			}
		}
		blankPending = false
		joined.WriteString(row)
	}
	return joined.String()
}

func (ui *TUI) extendSelectionLocked(point mousePoint) {
	if ui.selection.unit > 1 {
		start, end := ui.selectionUnitBoundsLocked(point)
		if point.row < ui.selection.unitStart.row || point.row == ui.selection.unitStart.row && point.column < ui.selection.unitStart.column {
			ui.selection.anchor, ui.selection.focus = ui.selection.unitEnd, start
		} else {
			ui.selection.anchor, ui.selection.focus = ui.selection.unitStart, end
		}
		ui.selection.moved = true
		return
	}
	ui.selection.focus = point
	ui.selection.moved = ui.selection.moved || point != ui.selection.anchor
}

// Only the clicked logical paragraph is read, including its offscreen soft wraps.
func (ui *TUI) selectionUnitBoundsLocked(point mousePoint) (mousePoint, mousePoint) {
	lineAt := func(row int) string {
		lines := componentLines(ui.viewportBody, ui.viewportBodyWidth, row, row+1)
		if len(lines) == 0 {
			return ""
		}
		return lines[0]
	}
	start, end := point.row, point.row+1
	for start > 0 && strings.Contains(lineAt(start), softWrapMarker) {
		start--
	}
	for end < ui.viewportBodyLines && strings.Contains(lineAt(end), softWrapMarker) {
		end++
	}
	lines := componentLines(ui.viewportBody, ui.viewportBodyWidth, start, end)
	if len(lines) == 0 {
		return point, point
	}
	if ui.selection.unit == 3 {
		return mousePoint{row: start}, mousePoint{row: end - 1, column: max(0, VisibleWidth(lines[len(lines)-1])-1)}
	}
	var text strings.Builder
	offsets, margins := make([]int, len(lines)), make([]int, len(lines))
	cursor, length := 0, 0
	for index, line := range lines {
		plain := strings.TrimRight(plainTerminalText(line), " ")
		margins[index] = selectionMarginWidth(plain)
		plain = runeSliceFrom(plain, margins[index])
		if marker := strings.Index(line, softWrapMarker); index > 0 && marker >= 0 {
			marker += len(softWrapMarker)
			if stop := strings.IndexByte(line[marker:], '\a'); stop >= 0 {
				separator := line[marker : marker+stop]
				text.WriteString(separator)
				length += runeLen(separator)
			}
		}
		offsets[index] = length
		if start+index == point.row {
			cursor = offsets[index] + runeIndexAtColumn(plain, max(0, point.column-margins[index]))
		}
		text.WriteString(plain)
		length += runeLen(plain)
	}
	value := text.String()
	from, to := wordBounds(value, cursor, wordSegments(value))
	position := func(offset int, inclusive bool) mousePoint {
		index := len(lines) - 1
		for index > 0 && (offset < offsets[index] || inclusive && offset == offsets[index]) {
			index--
		}
		part := runeSlice(value, offsets[index], max(offsets[index], offset))
		column := margins[index] + VisibleWidth(part)
		if inclusive {
			column = max(margins[index], column-1)
		}
		return mousePoint{row: start + index, column: column}
	}
	return position(from, false), position(to, true)
}

// ScrollToBottom reattaches live follow so the newest lines are visible again.
// Scrolling away detaches follow on purpose, which keeps streaming frames from
// moving viewed history; an explicit user action reattaches it, as ctrl+end does.
func (ui *TUI) ScrollToBottom() {
	ui.renderMu.Lock()
	ui.viewportFollow = true
	ui.renderMu.Unlock()
	ui.RequestRender()
}

func (ui *TUI) scrollViewportToLocked(row int) {
	scrollable := ui.viewportBodyLines - ui.viewportBodyHeight
	if scrollable <= 0 {
		return
	}
	row = max(0, min(row, ui.viewportBodyHeight-1))
	ui.viewportEnd = ui.viewportBodyHeight + row*scrollable/max(1, ui.viewportBodyHeight-1)
	ui.viewportFollow = ui.viewportEnd == ui.viewportBodyLines
}

func (ui *TUI) scrollViewportLocked(delta int) {
	end := ui.viewportEnd
	if ui.viewportFollow {
		end = ui.viewportBodyLines
	}
	end = max(min(ui.viewportBodyHeight, ui.viewportBodyLines), min(ui.viewportBodyLines, end+delta))
	ui.viewportEnd, ui.viewportFollow = end, end == ui.viewportBodyLines
}

func (ui *TUI) extractCursor(lines []string, height int) (row, column int, found bool) {
	viewportTop := max(0, len(lines)-height)
	for row = len(lines) - 1; row >= viewportTop; row-- {
		if marker := strings.Index(lines[row], CursorMarker); marker >= 0 {
			column = VisibleWidth(lines[row][:marker])
			lines[row] = lines[row][:marker] + lines[row][marker+len(CursorMarker):]
			return row, column, true
		}
	}
	return 0, 0, false
}

func applyLineResets(lines []string) []string {
	for index, line := range lines {
		if !IsImageLine(line) {
			for {
				start := strings.Index(line, "\x1b_orb:")
				if start < 0 {
					break
				}
				stop := strings.IndexByte(line[start:], '\a')
				if stop < 0 {
					break
				}
				line = line[:start] + line[start+stop+1:]
			}
			// The cursor marker is render metadata: extractCursor took the first one, the rest are stale.
			lines[index] = NormalizeTerminalOutput(strings.ReplaceAll(line, CursorMarker, "")) + segmentReset
		}
	}
	return lines
}

func parseCellSizeResponse(data string) (height, width int, ok bool) {
	if !strings.HasPrefix(data, "\x1b[6;") || !strings.HasSuffix(data, "t") {
		return 0, 0, false
	}
	parts := strings.Split(data[len("\x1b[6;"):len(data)-1], ";")
	if len(parts) != 2 {
		return 0, 0, false
	}
	height, heightErr := strconv.Atoi(parts[0])
	width, widthErr := strconv.Atoi(parts[1])
	return height, width, heightErr == nil && widthErr == nil
}

func collectKittyImageIDs(lines []string) []uint32 {
	ids := make([]uint32, 0)
	seen := make(map[uint32]struct{})
	for _, line := range lines {
		lineIDs, _ := parseKittyImageHeader(line)
		for _, id := range lineIDs {
			if _, exists := seen[id]; !exists {
				seen[id] = struct{}{}
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func kittyImageReservedRows(lines []string, index, maxIndex int) int {
	_, rows := parseKittyImageHeader(lines[index])
	if rows <= 1 {
		return 1
	}
	maxRows := min(rows, maxIndex-index+1, len(lines)-index)
	reserved := 1
	for reserved < maxRows {
		line := lines[index+reserved]
		if IsImageLine(line) || VisibleWidth(line) > 0 {
			break
		}
		reserved++
	}
	return reserved
}

func deleteKittyImages(ids []uint32) string {
	var output strings.Builder
	for _, id := range ids {
		output.WriteString(DeleteKittyImage(id))
	}
	return output.String()
}

func changedKittyImageIDs(lines []string, first, last int) []uint32 {
	ids := make([]uint32, 0)
	seen := make(map[uint32]struct{})
	last = min(last, len(lines)-1)
	for index := max(0, first); index <= last; index++ {
		lineIDs, _ := parseKittyImageHeader(lines[index])
		for _, id := range lineIDs {
			if _, exists := seen[id]; !exists {
				seen[id] = struct{}{}
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func expandChangedRangeForKittyImages(first, last int, previous, next []string) (int, int) {
	expandedFirst, expandedLast := first, last
	for _, lines := range [][]string{previous, next} {
		for index, line := range lines {
			ids, _ := parseKittyImageHeader(line)
			if len(ids) == 0 {
				continue
			}
			blockEnd := index + kittyImageReservedRows(lines, index, len(lines)-1) - 1
			if index >= first || index <= last && blockEnd >= first {
				expandedFirst = min(expandedFirst, index)
				expandedLast = max(expandedLast, blockEnd)
			}
		}
	}
	return expandedFirst, expandedLast
}

// AfterRender runs callback once a frame started after it is drawn.
func (ui *TUI) AfterRender(callback func()) {
	ui.scheduleMu.Lock()
	ui.afterRender = append(ui.afterRender, callback)
	ui.scheduleMu.Unlock()
	ui.RequestRender()
}

func (ui *TUI) RenderNow() {
	ui.scheduleMu.Lock()
	callbacks := ui.afterRender
	ui.afterRender = nil
	ui.scheduleMu.Unlock()
	defer func() {
		for _, callback := range callbacks {
			callback()
		}
	}()
	ui.renderMu.Lock()
	defer ui.renderMu.Unlock()
	if ui.isStopped() {
		return
	}
	width, height := max(1, ui.terminal.Columns()), max(1, ui.terminal.Rows())
	widthChanged := ui.previousWidth != 0 && ui.previousWidth != width
	heightChanged := ui.previousHeight != 0 && ui.previousHeight != height
	previousBufferLength := height
	if ui.previousHeight > 0 {
		previousBufferLength = ui.previousViewportTop + ui.previousHeight
	}
	previousViewportTop := ui.previousViewportTop
	if heightChanged {
		previousViewportTop = max(0, previousBufferLength-height)
	}
	viewportTop, hardwareCursorRow := previousViewportTop, ui.hardwareCursorRow
	lineDifference := func(target int) int { return (target - viewportTop) - (hardwareCursorRow - previousViewportTop) }
	newLines := ui.renderViewport(width, height)
	if ui.overlayCount() > 0 {
		newLines = ui.compositeOverlays(newLines, width, height)
	}
	// The terminal pass below strips metadata in place; selection reads it from the frame.
	ui.frame = slices.Clone(newLines)
	newLines = ui.renderSelection(newLines)
	cursorRow, cursorColumn, hasCursor := ui.extractCursor(newLines, height)
	newLines = applyLineResets(newLines)
	// Component overflow must not wrap terminal rows or terminate the session.
	for index, line := range newLines {
		if !IsImageLine(line) && VisibleWidth(line) > width {
			newLines[index] = TruncateToWidth(line, width, "", false) + segmentReset
		}
	}
	fullRender := func(clear bool) {
		ui.fullRedraws++
		if clear {
			ui.heldPictures = nil // clearing the screen frees them in some terminals
		}
		var output strings.Builder
		output.WriteString("\x1b[?2026h")
		if clear {
			output.WriteString(deleteKittyImages(ui.previousImageIDs))
			output.WriteString("\x1b[2J\x1b[H\x1b[3J")
		}
		output.WriteString(ui.sendPictures(newLines))
		for index := 0; index < len(newLines); index++ {
			if index > 0 {
				output.WriteString("\r\n")
			}
			line := newLines[index]
			reserved := 1
			if IsImageLine(line) {
				reserved = kittyImageReservedRows(newLines, index, len(newLines)-1)
			}
			if reserved > 1 && reserved <= height {
				output.WriteString(strings.Repeat("\r\n", reserved-1))
				fmt.Fprintf(&output, "\x1b[%dA", reserved-1)
				output.WriteString(line)
				fmt.Fprintf(&output, "\x1b[%dB", reserved-1)
				index += reserved - 1
				continue
			}
			output.WriteString(line)
		}
		output.WriteString("\x1b[?2026l")
		ui.terminal.Write(output.String())
		ui.cursorRow, ui.hardwareCursorRow = max(0, len(newLines)-1), max(0, len(newLines)-1)
		if clear {
			ui.maxLinesRendered = len(newLines)
		} else {
			ui.maxLinesRendered = max(ui.maxLinesRendered, len(newLines))
		}
		ui.previousViewportTop = max(0, max(height, len(newLines))-height)
		ui.positionCursor(cursorRow, cursorColumn, hasCursor, len(newLines))
		ui.previousLines, ui.previousWidth, ui.previousHeight = newLines, width, height
		ui.previousImageIDs = collectKittyImageIDs(newLines)
	}
	if len(ui.previousLines) == 0 && !widthChanged && !heightChanged {
		fullRender(false)
		return
	}
	if widthChanged || (heightChanged && os.Getenv("TERMUX_VERSION") == "") {
		fullRender(true)
		return
	}
	clearShrunkRows := ui.clearOnShrink && len(newLines) < ui.maxLinesRendered && ui.overlayCount() == 0
	settleRenderedHeight := func() {
		if clearShrunkRows {
			ui.maxLinesRendered = len(newLines)
		} else {
			ui.maxLinesRendered = max(ui.maxLinesRendered, len(newLines))
		}
	}

	firstChanged, lastChanged := -1, -1
	maxLines := max(len(newLines), len(ui.previousLines))
	for index := range maxLines {
		oldLine, newLine := "", ""
		if index < len(ui.previousLines) {
			oldLine = ui.previousLines[index]
		}
		if index < len(newLines) {
			newLine = newLines[index]
		}
		if oldLine != newLine {
			if firstChanged < 0 {
				firstChanged = index
			}
			lastChanged = index
		}
	}
	appended := len(newLines) > len(ui.previousLines)
	if appended {
		if firstChanged < 0 {
			firstChanged = len(ui.previousLines)
		}
		lastChanged = len(newLines) - 1
	}
	if firstChanged < 0 {
		// A drawing changes under the same cells.
		if pixels := ui.sendPictures(newLines); pixels != "" {
			ui.terminal.Write("\x1b[?2026h" + pixels + "\x1b[?2026l")
		}
		ui.positionCursor(cursorRow, cursorColumn, hasCursor, len(newLines))
		ui.previousViewportTop, ui.previousHeight = previousViewportTop, height
		settleRenderedHeight()
		return
	}
	firstChanged, lastChanged = expandChangedRangeForKittyImages(firstChanged, lastChanged, ui.previousLines, newLines)
	appendStart := appended && firstChanged == len(ui.previousLines) && firstChanged > 0
	if firstChanged >= len(newLines) {
		if len(ui.previousLines) > len(newLines) {
			target := max(0, len(newLines)-1)
			if target < previousViewportTop {
				fullRender(true)
				return
			}
			var output strings.Builder
			output.WriteString("\x1b[?2026h")
			output.WriteString(deleteKittyImages(changedKittyImageIDs(ui.previousLines, firstChanged, lastChanged)))
			writeVerticalMove(&output, lineDifference(target))
			output.WriteByte('\r')
			extra, offset := len(ui.previousLines)-len(newLines), 0
			if len(newLines) > 0 {
				offset = 1
			}
			if extra > height {
				fullRender(true)
				return
			}
			if extra > 0 && offset > 0 {
				fmt.Fprintf(&output, "\x1b[%dB", offset)
			}
			for index := range extra {
				output.WriteString("\r\x1b[2K")
				if index < extra-1 {
					output.WriteString("\x1b[1B")
				}
			}
			if moveBack := max(0, extra-1+offset); moveBack > 0 {
				fmt.Fprintf(&output, "\x1b[%dA", moveBack)
			}
			output.WriteString("\x1b[?2026l")
			ui.terminal.Write(output.String())
			ui.cursorRow, ui.hardwareCursorRow = target, target
		}
		ui.positionCursor(cursorRow, cursorColumn, hasCursor, len(newLines))
		ui.previousLines, ui.previousWidth, ui.previousHeight, ui.previousViewportTop = newLines, width, height, previousViewportTop
		ui.previousImageIDs = collectKittyImageIDs(newLines)
		settleRenderedHeight()
		return
	}
	if firstChanged < previousViewportTop {
		fullRender(true)
		return
	}
	var output strings.Builder
	output.WriteString("\x1b[?2026h")
	output.WriteString(ui.sendPictures(newLines))
	output.WriteString(deleteKittyImages(changedKittyImageIDs(ui.previousLines, firstChanged, lastChanged)))
	previousViewportBottom := previousViewportTop + height - 1
	moveTarget := firstChanged
	if appendStart {
		moveTarget--
	}
	if moveTarget > previousViewportBottom {
		currentScreen := max(0, min(height-1, hardwareCursorRow-previousViewportTop))
		if down := height - 1 - currentScreen; down > 0 {
			fmt.Fprintf(&output, "\x1b[%dB", down)
		}
		scroll := moveTarget - previousViewportBottom
		output.WriteString(strings.Repeat("\r\n", scroll))
		previousViewportTop += scroll
		viewportTop += scroll
		hardwareCursorRow = moveTarget
	}
	writeVerticalMove(&output, lineDifference(moveTarget))
	if appendStart {
		output.WriteString("\r\n")
	} else {
		output.WriteByte('\r')
	}
	renderEnd := min(lastChanged, len(newLines)-1)
	for index := firstChanged; index <= renderEnd; index++ {
		if index > firstChanged {
			output.WriteString("\r\n")
		}
		line := newLines[index]
		reserved := 1
		if IsImageLine(line) {
			reserved = kittyImageReservedRows(newLines, index, renderEnd)
		}
		if reserved > 1 {
			imageStartScreenRow := index - viewportTop
			if imageStartScreenRow < 0 || imageStartScreenRow+reserved > height {
				fullRender(true)
				return
			}
			output.WriteString("\x1b[2K")
			for range reserved - 1 {
				output.WriteString("\r\n\x1b[2K")
			}
			fmt.Fprintf(&output, "\x1b[%dA", reserved-1)
			output.WriteString(line)
			fmt.Fprintf(&output, "\x1b[%dB", reserved-1)
			index += reserved - 1
			continue
		}
		output.WriteString("\x1b[2K")
		output.WriteString(line)
	}
	finalCursorRow := renderEnd
	if len(ui.previousLines) > len(newLines) {
		if renderEnd < len(newLines)-1 {
			down := len(newLines) - 1 - renderEnd
			fmt.Fprintf(&output, "\x1b[%dB", down)
			finalCursorRow = len(newLines) - 1
		}
		extra := len(ui.previousLines) - len(newLines)
		for range extra {
			output.WriteString("\r\n\x1b[2K")
		}
		fmt.Fprintf(&output, "\x1b[%dA", extra)
	}
	output.WriteString("\x1b[?2026l")
	ui.terminal.Write(output.String())
	ui.cursorRow, ui.hardwareCursorRow = max(0, len(newLines)-1), finalCursorRow
	settleRenderedHeight()
	ui.previousViewportTop = max(previousViewportTop, finalCursorRow-height+1)
	ui.positionCursor(cursorRow, cursorColumn, hasCursor, len(newLines))
	ui.previousLines, ui.previousWidth, ui.previousHeight = newLines, width, height
	ui.previousImageIDs = collectKittyImageIDs(newLines)
}

func writeVerticalMove(output *strings.Builder, difference int) {
	if difference > 0 {
		fmt.Fprintf(output, "\x1b[%dB", difference)
	} else if difference < 0 {
		fmt.Fprintf(output, "\x1b[%dA", -difference)
	}
}

func (ui *TUI) renderViewport(width, height int) []string {
	ui.mouseOverlays = nil
	if ui.viewportBody == nil {
		return append([]string(nil), ui.Render(width)...)
	}
	chrome := ui.viewportChrome.Render(width)
	// Where the chrome landed on screen, so mouse events can be rebased onto
	// the component that drew the row.
	ui.chromeTrim = max(0, len(chrome)-height)
	chrome = chrome[ui.chromeTrim:]
	bodyHeight := height - len(chrome)
	ui.viewportBodyHeight = bodyHeight
	ui.chromeTop = bodyHeight
	bodyWidth := width
	if width > 1 {
		bodyWidth--
	}
	ui.viewportBodyWidth = bodyWidth
	body := buildLineLayout(ui.viewportBody, bodyWidth)
	bodyLines := body.total
	end := bodyLines
	if !ui.viewportFollow {
		end = min(ui.viewportEnd, bodyLines)
	}
	start := max(0, end-bodyHeight)
	body.refreshRange(bodyWidth, start, end, ui.viewportFollow)
	bodyLines = body.total
	ui.viewportBodyLines, ui.viewportBodyHeight = bodyLines, bodyHeight
	end = bodyLines
	if !ui.viewportFollow {
		end = min(ui.viewportEnd, bodyLines)
		ui.viewportEnd = end
	}
	start = max(0, end-bodyHeight)
	lines := make([]string, 0, height)
	lines = body.appendRange(lines, bodyWidth, start, end)
	lines = append(lines, make([]string, bodyHeight-len(lines))...)
	ui.jumpButtonShown = end < bodyLines && bodyHeight > 0 && bodyWidth > jumpButtonWidth+2
	if ui.jumpButtonShown {
		lines[bodyHeight-1] = compositeLineAt(lines[bodyHeight-1], "\x1b[2;7m"+jumpButtonLabel+"\x1b[22;27m", bodyWidth-jumpButtonWidth-1, jumpButtonWidth, bodyWidth)
	}
	if top, size := scrollbar(bodyLines, bodyHeight, end); width > 1 && size > 0 {
		// Rows a Kitty image covers stay blank: a thumb would make the renderer write them after the image,
		// which erases its cells in terminals that store images in cells (WezTerm, Orca; pi #11835).
		for row := 0; row < top+size; row++ {
			if IsImageLine(lines[row]) {
				row += kittyImageReservedRows(lines, row, bodyHeight-1) - 1
			} else if row >= top {
				lines[row] += scrollbarThumb
			}
		}
	}
	return append(lines, chrome...)
}

// Reverse video keeps the pill legible under any theme without a new theme color.
const jumpButtonLabel = " ↓ latest "

var jumpButtonWidth = VisibleWidth(jumpButtonLabel)

func (ui *TUI) jumpButtonHitLocked(event MouseEvent) bool {
	start := ui.viewportBodyWidth - jumpButtonWidth - 1
	if !ui.jumpButtonShown || event.Row != ui.viewportBodyHeight-1 || event.Column < start || event.Column >= start+jumpButtonWidth {
		return false
	}
	for _, box := range ui.mouseOverlays {
		if event.Row >= box.row && event.Row < box.row+box.height && event.Column >= box.col && event.Column < box.col+box.width {
			return false
		}
	}
	return true
}

func scrollbar(total, height, end int) (top, size int) {
	if height <= 0 || total <= height {
		return 0, 0
	}
	size = max(1, height*height/total)
	start := max(0, min(total-height, end-height))
	top = start * (height - size) / (total - height)
	return top, size
}

// renderSelection paints the content-anchored selection onto the frame: only
// the slice of the selection inside the visible body range is highlighted,
// mapped from content rows to screen rows, so chrome rows are never touched
// and scrolling moves the highlight with its text.
func (ui *TUI) renderSelection(lines []string) []string {
	if !ui.selection.moved {
		return lines
	}
	if ui.selection.screen {
		start, end := ui.selection.bounds()
		result := append([]string(nil), lines...)
		for row := start.row; row <= end.row && row < len(result); row++ {
			if from, to := highlightColumns(result[row], row, start, end); to > from && !IsImageLine(result[row]) {
				result[row] = highlightSelection(result[row], from, to, ui.selectionStyle)
			}
		}
		return result
	}
	start, end := ui.selection.bounds()
	viewStart, viewEnd := ui.viewportRangeLocked()
	first, last := max(start.row, viewStart), min(end.row, viewEnd-1)
	if first > last {
		return lines
	}
	result := append([]string(nil), lines...)
	for row := first; row <= last; row++ {
		screen := row - viewStart
		if screen < 0 || screen >= len(result) {
			continue
		}
		line := result[screen]
		hasThumb := strings.Contains(line, scrollbarThumb)
		line = strings.Replace(line, scrollbarThumb, "", 1)
		if from, to := highlightColumns(line, row, start, end); to > from && !IsImageLine(line) {
			line = highlightSelection(line, from, to, ui.selectionStyle)
		}
		if hasThumb {
			line += scrollbarThumb
		}
		result[screen] = line
	}
	return result
}

// highlightColumns is the part of a selected row its copy keeps: its content
// past the margin, before trailing blanks.
func highlightColumns(line string, row int, start, end mousePoint) (int, int) {
	from, to := selectionColumns(line, row, start, end)
	first, last := contentColumns(line)
	plain := plainTerminalText(SliceByColumn(line, first, last-first, false))
	return max(from, first+selectionMarginWidth(plain)), min(to, first+VisibleWidth(strings.TrimRight(plain, " \t")))
}

// Visit source cells once: slicing each segment independently duplicates wide
// graphemes and replays user-message OSC 133 controls in the trailing segment.
func highlightSelection(line string, from, to int, style StyleFunc) string {
	var output, selected strings.Builder
	tracker := &ansiTracker{}
	column, active := 0, false
	flush := func() {
		if !active {
			return
		}
		output.WriteString(segmentReset)
		if style != nil {
			output.WriteString(style(selected.String()))
		} else {
			output.WriteString("\x1b[7m")
			output.WriteString(selected.String())
		}
		output.WriteString(segmentReset)
		output.WriteString(tracker.active())
		active = false
	}
	for pos := 0; pos < len(line); {
		if column >= to {
			flush()
		}
		if code, next, ok := extractANSI(line, pos); ok {
			tracker.process(code)
			if !active {
				output.WriteString(code)
			} else if !strings.HasPrefix(code, "\x1b[") || !strings.HasSuffix(code, "m") {
				selected.WriteString(code)
			}
			pos = next
			continue
		}
		end := pos + 1
		for end < len(line) && line[end] != '\x1b' {
			end++
		}
		forEachGrapheme(line[pos:end], func(grapheme string) bool {
			width := graphemeWidth(grapheme)
			if column < to && column+width > from {
				active = true
				selected.WriteString(grapheme)
			} else {
				flush()
				output.WriteString(grapheme)
			}
			column += width
			return true
		})
		pos = end
	}
	flush()
	return output.String()
}

func (ui *TUI) positionCursor(row, column int, found bool, totalLines int) {
	if !found || totalLines <= 0 {
		ui.terminal.HideCursor()
		return
	}
	row, column = max(0, min(row, totalLines-1)), max(0, column)
	delta := row - ui.hardwareCursorRow
	if delta != 0 {
		ui.terminal.MoveBy(delta)
	}
	ui.terminal.Write(fmt.Sprintf("\x1b[%dG", column+1))
	ui.hardwareCursorRow = row
	if ui.showHardwareCursor {
		ui.terminal.ShowCursor()
	} else {
		ui.terminal.HideCursor()
	}
}
