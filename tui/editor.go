package tui

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// Paste markers like "[paste #1 +123 lines]" or "[paste #2 1234 chars]".
var (
	pasteMarkerRegex  = regexp.MustCompile(`\[paste #(\d+)( (\+\d+ lines|\d+ chars))?\]`)
	pasteMarkerSingle = regexp.MustCompile(`^\[paste #(\d+)( (\+\d+ lines|\d+ chars))?\]$`)
	imageMarkerRegex  = regexp.MustCompile(`\[Image #\d+\]`)
	imageMarkerSingle = regexp.MustCompile(`^\[Image #\d+\]$`)
)

// isAtomicMarker reports whether a segment is a paste or image marker.
func isAtomicMarker(value string) bool {
	return len(value) >= 10 && (pasteMarkerSingle.MatchString(value) || imageMarkerSingle.MatchString(value))
}

// atomicSpan is a half-open rune range merged into one editing unit.
type atomicSpan struct{ start, end int }

// markerSpans finds the paste and image markers that editing and wrapping
// treat as atomic. Paste markers only count while their IDs are in validIDs.
func markerSpans(text string, validIDs map[int]bool) []atomicSpan {
	hasPastes := len(validIDs) > 0 && strings.Contains(text, "[paste #")
	hasImages := strings.Contains(text, "[Image #")
	if !hasPastes && !hasImages {
		return nil
	}
	var markers []atomicSpan
	if hasPastes {
		for _, match := range pasteMarkerRegex.FindAllStringSubmatchIndex(text, -1) {
			id, _ := strconv.Atoi(text[match[2]:match[3]])
			if !validIDs[id] {
				continue
			}
			start := utf8.RuneCountInString(text[:match[0]])
			markers = append(markers, atomicSpan{start: start, end: start + utf8.RuneCountInString(text[match[0]:match[1]])})
		}
	}
	if hasImages {
		for _, match := range imageMarkerRegex.FindAllStringIndex(text, -1) {
			start := utf8.RuneCountInString(text[:match[0]])
			markers = append(markers, atomicSpan{start: start, end: start + utf8.RuneCountInString(text[match[0]:match[1]])})
		}
	}
	return markers
}

func mergeAtomicSpans(text string, base func(string) []segment, markers []atomicSpan) []segment {
	if len(markers) == 0 {
		return base(text)
	}
	slices.SortFunc(markers, func(a, b atomicSpan) int { return a.start - b.start })

	baseSegments := base(text)
	result := make([]segment, 0, len(baseSegments))
	markerIdx := 0
	for _, seg := range baseSegments {
		for markerIdx < len(markers) && markers[markerIdx].end <= seg.index {
			markerIdx++
		}
		if markerIdx < len(markers) {
			marker := markers[markerIdx]
			if seg.index >= marker.start && seg.index < marker.end {
				if seg.index == marker.start {
					result = append(result, segment{text: runeSlice(text, marker.start, marker.end), index: marker.start, wordLike: true})
				}
				continue
			}
		}
		result = append(result, seg)
	}
	return result
}

// textChunk is one word-wrapped piece of a line; indices are rune offsets
// into the original line.
type textChunk struct {
	text       string
	startIndex int
	endIndex   int
}

// TextChunk is one upstream-compatible UTF-16-indexed wrapped segment.
type TextChunk struct {
	Text       string
	StartIndex int
	EndIndex   int
}

func isCJKBreakGrapheme(value string) bool {
	return strings.ContainsFunc(value, func(r rune) bool {
		low, high := 0, len(cjkBreakRanges)
		for low < high {
			middle := low + (high-low)/2
			candidate := cjkBreakRanges[middle]
			switch {
			case r < candidate[0]:
				high = middle
			case r > candidate[1]:
				low = middle + 1
			default:
				return true
			}
		}
		return false
	})
}

// Ranges match upstream's union of the Han, Hiragana, Katakana, Hangul, and
// Bopomofo Script_Extensions Unicode properties at the pinned Node runtime.
var cjkBreakRanges = [][2]rune{
	{0x00B7, 0x00B7}, {0x02C7, 0x02C7}, {0x02C9, 0x02CB}, {0x02D9, 0x02D9},
	{0x02EA, 0x02EB}, {0x0305, 0x0305}, {0x0323, 0x0323}, {0x1100, 0x11FF},
	{0x2E80, 0x2E99}, {0x2E9B, 0x2EF3}, {0x2F00, 0x2FD5}, {0x2FF0, 0x2FFF},
	{0x3001, 0x3003}, {0x3005, 0x3011}, {0x3013, 0x301F}, {0x3021, 0x3035},
	{0x3037, 0x303F}, {0x3041, 0x3096}, {0x3099, 0x30FF}, {0x3105, 0x312F},
	{0x3131, 0x318E}, {0x3190, 0x31E5}, {0x31EF, 0x321E}, {0x3220, 0x3247},
	{0x3260, 0x327E}, {0x3280, 0x32B0}, {0x32C0, 0x32CB}, {0x32D0, 0x3370},
	{0x337B, 0x337F}, {0x33E0, 0x33FE}, {0x3400, 0x4DBF}, {0x4E00, 0x9FFF},
	{0xA700, 0xA707}, {0xA960, 0xA97C}, {0xAC00, 0xD7A3}, {0xD7B0, 0xD7C6},
	{0xD7CB, 0xD7FB}, {0xF900, 0xFA6D}, {0xFA70, 0xFAD9}, {0xFE45, 0xFE46},
	{0xFF61, 0xFFBE}, {0xFFC2, 0xFFC7}, {0xFFCA, 0xFFCF}, {0xFFD2, 0xFFD7},
	{0xFFDA, 0xFFDC}, {0x16FE2, 0x16FE3}, {0x16FF0, 0x16FF6}, {0x1AFF0, 0x1AFF3},
	{0x1AFF5, 0x1AFFB}, {0x1AFFD, 0x1AFFE}, {0x1B000, 0x1B122}, {0x1B132, 0x1B132},
	{0x1B150, 0x1B152}, {0x1B155, 0x1B155}, {0x1B164, 0x1B167}, {0x1D360, 0x1D371},
	{0x1F200, 0x1F200}, {0x1F250, 0x1F251}, {0x20000, 0x2A6DF}, {0x2A700, 0x2B81D},
	{0x2B820, 0x2CEAD}, {0x2CEB0, 0x2EBE0}, {0x2EBF0, 0x2EE5D}, {0x2F800, 0x2FA1D},
	{0x30000, 0x3134A}, {0x31350, 0x33479},
}

// wordWrapLine splits a line into word-wrapped chunks, wrapping at word
// boundaries when possible and at character level for oversized words.
func wordWrapLine(line string, maxWidth int, preSegmented []segment) []textChunk {
	if line == "" || maxWidth <= 0 {
		return []textChunk{{}}
	}
	if VisibleWidth(line) <= maxWidth {
		return []textChunk{{text: line, startIndex: 0, endIndex: runeLen(line)}}
	}

	segments := preSegmented
	if segments == nil {
		segments = graphemeSegments(line)
	}

	var chunks []textChunk
	currentWidth := 0
	chunkStart := 0

	// Wrap opportunity: the rune position after the last whitespace before a
	// non-whitespace grapheme, i.e. where a line break is allowed.
	wrapOppIndex := -1
	wrapOppWidth := 0

	for i := 0; i < len(segments); i++ {
		seg := segments[i]
		grapheme := seg.text
		gWidth := VisibleWidth(grapheme)
		charIndex := seg.index
		isWs := !isAtomicMarker(grapheme) && isWhitespaceChar(grapheme)

		if currentWidth+gWidth > maxWidth {
			if wrapOppIndex >= 0 && currentWidth-wrapOppWidth+gWidth <= maxWidth {
				chunks = append(chunks, textChunk{text: runeSlice(line, chunkStart, wrapOppIndex), startIndex: chunkStart, endIndex: wrapOppIndex})
				chunkStart = wrapOppIndex
				currentWidth -= wrapOppWidth
			} else if chunkStart < charIndex {
				chunks = append(chunks, textChunk{text: runeSlice(line, chunkStart, charIndex), startIndex: chunkStart, endIndex: charIndex})
				chunkStart = charIndex
				currentWidth = 0
			}
			wrapOppIndex = -1
		}

		if gWidth > maxWidth {
			// Single atomic segment wider than maxWidth (e.g. paste marker in
			// a narrow terminal): re-wrap at grapheme granularity; the split
			// is purely visual.
			subChunks := wordWrapLine(grapheme, maxWidth, nil)
			for j := 0; j < len(subChunks)-1; j++ {
				sc := subChunks[j]
				chunks = append(chunks, textChunk{text: sc.text, startIndex: charIndex + sc.startIndex, endIndex: charIndex + sc.endIndex})
			}
			last := subChunks[len(subChunks)-1]
			chunkStart = charIndex + last.startIndex
			currentWidth = VisibleWidth(last.text)
			wrapOppIndex = -1
			continue
		}

		currentWidth += gWidth

		var next *segment
		if i+1 < len(segments) {
			next = &segments[i+1]
		}
		if isWs && next != nil && (isAtomicMarker(next.text) || !isWhitespaceChar(next.text)) {
			wrapOppIndex = next.index
			wrapOppWidth = currentWidth
		} else if !isWs && next != nil && !isWhitespaceChar(next.text) {
			isCJK := !isAtomicMarker(grapheme) && isCJKBreakGrapheme(grapheme)
			nextIsCJK := !isAtomicMarker(next.text) && isCJKBreakGrapheme(next.text)
			if isCJK || nextIsCJK {
				wrapOppIndex = next.index
				wrapOppWidth = currentWidth
			}
		}
	}

	chunks = append(chunks, textChunk{text: runeSliceFrom(line, chunkStart), startIndex: chunkStart, endIndex: runeLen(line)})
	return chunks
}

// WordWrapLine exposes upstream's default word-wrapping helper.
func WordWrapLine(line string, maxWidth int) []TextChunk {
	chunks := wordWrapLine(line, maxWidth, nil)
	result := make([]TextChunk, len(chunks))
	for index, chunk := range chunks {
		result[index] = TextChunk{
			Text:       chunk.text,
			StartIndex: utf16Length(runeSlice(line, 0, chunk.startIndex)),
			EndIndex:   utf16Length(runeSlice(line, 0, chunk.endIndex)),
		}
	}
	return result
}

type editorState struct {
	lines      []string
	cursorLine int
	cursorCol  int // rune index
}

type editorSnapshot struct {
	state        editorState
	pastes       map[int]string
	pasteCounter int
}

func (state editorState) clone() editorState {
	return editorState{lines: append([]string(nil), state.lines...), cursorLine: state.cursorLine, cursorCol: state.cursorCol}
}

type layoutLine struct {
	logicalLine, startCol int
	text                  string
	hasCursor             bool
	cursorPos             int
}

type visualLine struct {
	logicalLine int
	startCol    int
	length      int
}

type EditorTheme struct {
	Selection   StyleFunc
	BorderColor StyleFunc
	SelectList  SelectListTheme
}

var slashCommandSelectListLayout = SelectListLayoutOptions{MinPrimaryColumnWidth: 12, MaxPrimaryColumnWidth: 32}

const attachmentAutocompleteDebounce = 20 * time.Millisecond

var defaultAutocompleteTriggerCharacters = []string{"@", "#"}

func matchesAutocompleteTrigger(text string, triggerCharacters []string) bool {
	runes := []rune(text)
	if quoted := strings.LastIndex(text, `@"`); quoted >= 0 {
		start := runeLen(text[:quoted])
		if isAutocompleteBoundary(runes, start) && !strings.ContainsRune(text[quoted+2:], '"') {
			return slices.Contains(triggerCharacters, "@")
		}
	}
	start := 0
	for index := len(runes) - 1; index >= 0; index-- {
		if isAutocompleteSeparator(runes[index]) {
			start = index + 1
			break
		}
	}
	return start < len(runes) && slices.Contains(triggerCharacters, string(runes[start]))
}

const (
	segmentModeWord     = "word"
	segmentModeGrapheme = "grapheme"
)

// Editor is the multi-line text editor: undo, kill ring, word navigation,
// paste collapse, prompt history, autocomplete.
type Editor struct {
	mu    sync.Mutex
	state editorState
	// Editor endpoints are half-open rune offsets, unlike inclusive transcript cells.
	selection mouseSelection
	focused   bool
	ui        *TUI
	theme     EditorTheme

	paddingX     int
	lastWidth    int
	scrollOffset int

	// Where the last render put the text rows, for mouse hit-testing.
	renderPaddingX int
	renderVisible  int

	borderColor StyleFunc

	autocompleteProvider          AutocompleteProvider
	autocompleteTriggerCharacters []string
	autocompleteList              *SelectList
	autocompleteState             string // "", "regular", "force"
	autocompletePrefix            string
	autocompleteMaxVisible        int
	autocompleteCancel            context.CancelFunc
	autocompleteDebounceTimer     *time.Timer
	autocompleteStartToken        int
	autocompleteRequestID         int
	autocompleteBusy              int
	autocompleteIdle              *sync.Cond
	autocompleteRunMu             sync.Mutex

	pastes       map[int]string
	pasteCounter int
	pasteBuffer  string
	isInPaste    bool

	displayTokens func(line string) []DisplayToken

	history      []string
	historyIndex int // -1 = not browsing
	historyDraft *editorState

	killRing   killRing
	lastAction string // "kill" | "yank" | "type-word" | ""

	jumpMode string // "", "forward", "backward"

	preferredVisualCol   int // -1 = unset (sticky column)
	snappedFromCursorCol int // -1 = unset (pre-snap position on atomic segments)

	undoStack undoStack[editorSnapshot]
	wraps     map[wrapKey]wrapEntry

	pending []func()

	OnSubmit      func(string)
	OnChange      func(string)
	OnPaste       func(string) bool // Return true to consume a bracketed paste before text insertion.
	DisableSubmit bool

	// InputInterceptor is called before default key handling. Return true to
	// consume the event and suppress further processing.
	InputInterceptor func(KeyEvent) bool
}

func NewEditor(ui *TUI, theme EditorTheme) *Editor {
	borderColor := theme.BorderColor
	if borderColor == nil {
		borderColor = func(value string) string { return value }
	}
	editor := &Editor{
		state:                         editorState{lines: []string{""}},
		ui:                            ui,
		theme:                         theme,
		lastWidth:                     80,
		borderColor:                   borderColor,
		autocompleteTriggerCharacters: append([]string(nil), defaultAutocompleteTriggerCharacters...),
		autocompleteMaxVisible:        5,
		pastes:                        map[int]string{},
		historyIndex:                  -1,
		preferredVisualCol:            -1,
		snappedFromCursorCol:          -1,
	}
	editor.autocompleteIdle = sync.NewCond(&editor.mu)
	return editor
}

func (editor *Editor) SetFocused(focused bool) {
	editor.mu.Lock()
	editor.focused = focused
	editor.mu.Unlock()
}

func (editor *Editor) SetBorderColor(color StyleFunc) {
	editor.mu.Lock()
	if color == nil {
		color = func(value string) string { return value }
	}
	editor.borderColor = color
	editor.mu.Unlock()
}

func (editor *Editor) GetBorderColor() StyleFunc {
	editor.mu.Lock()
	defer editor.mu.Unlock()
	return editor.borderColor
}

// validPasteIDs is the set of currently valid paste IDs for marker-aware
// segmentation.
func (editor *Editor) validPasteIDs() map[int]bool {
	ids := make(map[int]bool, len(editor.pastes))
	for id := range editor.pastes {
		ids[id] = true
	}
	return ids
}

// createScrollBorder mirrors upstream editor.ts createScrollBorder: on narrow
// terminals the indicator is sliced by column with a width-bounded ellipsis
// instead of overflowing (upstream #6962).
func createScrollBorder(direction string, hiddenLineCount, width int) string {
	availableWidth := max(0, width)
	indicator := fmt.Sprintf("─── %s %d more ", direction, hiddenLineCount)
	remaining := availableWidth - VisibleWidth(indicator)
	if remaining >= 0 {
		return indicator + strings.Repeat("─", remaining)
	}
	ellipsis := "..."[:min(3, availableWidth)]
	indicatorWidth := availableWidth - VisibleWidth(ellipsis)
	return SliceByColumn(indicator, 0, indicatorWidth, true) + ellipsis
}

func (editor *Editor) segment(text, mode string) []segment {
	return editor.lineSegments(text, 0, runeLen(text), mode)
}

// lineSegments segments line[from:to]. Display tokens are found on the whole
// logical line, so a prefix or suffix cut at the cursor never fakes a token
// boundary; paste and image markers are self-delimiting and scan the slice.
func (editor *Editor) lineSegments(line string, from, to int, mode string) []segment {
	base := graphemeSegments
	if mode == segmentModeWord {
		base = wordSegments
	}
	text := runeSlice(line, from, to)
	spans := markerSpans(text, editor.validPasteIDs())
	for _, token := range editor.lineTokens(line, from, to) {
		spans = append(spans, atomicSpan{start: token.Start, end: token.End})
	}
	return mergeAtomicSpans(text, base, spans)
}

// DisplayToken is a run of editor text drawn as Display. The text keeps the
// run verbatim (GetText, submit and history see it unchanged); editing,
// cursor movement and wrapping treat it as one unit.
type DisplayToken struct {
	Start, End int // rune offsets into the scanned line
	Display    string
}

// SetDisplayTokens installs the scanner that finds display tokens in a logical
// line. Tokens must not contain whitespace and must not overlap; nil removes it.
func (editor *Editor) SetDisplayTokens(scan func(line string) []DisplayToken) {
	editor.mu.Lock()
	editor.displayTokens, editor.wraps = scan, nil
	editor.mu.Unlock()
	if editor.ui != nil {
		editor.ui.RequestRender()
	}
}

// lineTokens returns the tokens of line lying wholly inside [from, to),
// offset to that range.
func (editor *Editor) lineTokens(line string, from, to int) []DisplayToken {
	if editor.displayTokens == nil || line == "" {
		return nil
	}
	var tokens []DisplayToken
	for _, token := range editor.displayTokens(line) {
		if token.Start >= from && token.End <= to && token.End > token.Start {
			tokens = append(tokens, DisplayToken{Start: token.Start - from, End: token.End - from, Display: token.Display})
		}
	}
	return tokens
}

// isAtomicText reports whether a segment is a marker or a whole display token.
func (editor *Editor) isAtomicText(value string) bool {
	if isAtomicMarker(value) {
		return true
	}
	tokens := editor.lineTokens(value, 0, runeLen(value))
	return len(tokens) == 1 && tokens[0].Start == 0 && tokens[0].End == runeLen(value)
}

func (editor *Editor) GetPaddingX() int {
	editor.mu.Lock()
	defer editor.mu.Unlock()
	return editor.paddingX
}

func (editor *Editor) SetPaddingX(padding int) {
	editor.mu.Lock()
	padding = max(0, padding)
	changed := editor.paddingX != padding
	editor.paddingX = padding
	editor.mu.Unlock()
	if changed {
		editor.ui.RequestRender()
	}
}

func (editor *Editor) GetAutocompleteMaxVisible() int {
	editor.mu.Lock()
	defer editor.mu.Unlock()
	return editor.autocompleteMaxVisible
}

func (editor *Editor) SetAutocompleteMaxVisible(maxVisible int) {
	editor.mu.Lock()
	maxVisible = max(3, min(20, maxVisible))
	changed := editor.autocompleteMaxVisible != maxVisible
	editor.autocompleteMaxVisible = maxVisible
	editor.mu.Unlock()
	if changed {
		editor.ui.RequestRender()
	}
}

func (editor *Editor) SetAutocompleteProvider(provider AutocompleteProvider) {
	extra := []string(nil)
	if triggers, ok := provider.(TriggerCharacterProvider); ok {
		extra = triggers.TriggerCharacters()
	}
	editor.mu.Lock()
	editor.cancelAutocomplete()
	editor.autocompleteProvider = provider
	editor.setAutocompleteTriggerCharacters(extra)
	pending := editor.pending
	editor.pending = nil
	editor.mu.Unlock()
	for _, callback := range pending {
		callback()
	}
}

// AddToHistory records a prompt for up/down navigation, moving any existing
// entry to the most recent position and keeping at most 100 entries.
func (editor *Editor) AddToHistory(text string) {
	editor.mu.Lock()
	defer editor.mu.Unlock()
	trimmed := trimWhitespace(text)
	if trimmed == "" {
		return
	}
	if existing := slices.Index(editor.history, trimmed); existing >= 0 {
		editor.history = slices.Delete(editor.history, existing, existing+1)
	}
	editor.history = append([]string{trimmed}, editor.history...)
	if len(editor.history) > 100 {
		editor.history = editor.history[:100]
	}
}

func (editor *Editor) line(index int) string {
	if index < 0 || index >= len(editor.state.lines) {
		return ""
	}
	return editor.state.lines[index]
}

func (editor *Editor) currentLine() string { return editor.line(editor.state.cursorLine) }

func (editor *Editor) isEditorEmpty() bool {
	return len(editor.state.lines) == 1 && editor.state.lines[0] == ""
}

func (editor *Editor) isOnFirstVisualLine() bool {
	visualLines := editor.buildVisualLineMap(editor.lastWidth)
	return editor.findCurrentVisualLine(visualLines) == 0
}

func (editor *Editor) isOnLastVisualLine() bool {
	visualLines := editor.buildVisualLineMap(editor.lastWidth)
	return editor.findCurrentVisualLine(visualLines) == len(visualLines)-1
}

func (editor *Editor) navigateHistory(direction int) {
	editor.selection = mouseSelection{}
	editor.lastAction = ""
	if len(editor.history) == 0 {
		return
	}
	newIndex := editor.historyIndex - direction // Up(-1) increases, Down(1) decreases
	if newIndex < -1 || newIndex >= len(editor.history) {
		return
	}
	if editor.historyIndex == -1 && newIndex >= 0 {
		editor.pushUndoSnapshot()
		draft := editor.state.clone()
		editor.historyDraft = &draft
	}
	editor.historyIndex = newIndex
	if editor.historyIndex == -1 {
		draft := editor.historyDraft
		editor.historyDraft = nil
		if draft != nil {
			editor.state = *draft
			editor.preferredVisualCol = -1
			editor.snappedFromCursorCol = -1
			editor.scrollOffset = 0
			editor.emitChange()
		} else {
			editor.setTextInternal("", "end")
		}
	} else {
		placement := "end"
		if direction == -1 {
			placement = "start"
		}
		editor.setTextInternal(editor.history[editor.historyIndex], placement)
	}
}

func (editor *Editor) exitHistoryBrowsing() {
	editor.historyIndex = -1
	editor.historyDraft = nil
}

// setTextInternal sets text without resetting history state (used by
// navigateHistory).
func (editor *Editor) setTextInternal(text, cursorPlacement string) {
	editor.selection = mouseSelection{}
	lines := strings.Split(text, "\n")
	editor.state.lines = lines
	if cursorPlacement == "start" {
		editor.state.cursorLine = 0
		editor.setCursorCol(0)
	} else {
		editor.state.cursorLine = len(editor.state.lines) - 1
		editor.setCursorCol(runeLen(editor.currentLine()))
	}
	editor.scrollOffset = 0
	editor.emitChange()
}

func (editor *Editor) Invalidate() {}

func (editor *Editor) renderLayoutMetrics(width int) (paddingX, contentWidth, layoutWidth, maxVisibleLines int) {
	maxPadding := max(0, (width-1)/2)
	paddingX = min(editor.paddingX, maxPadding)
	contentWidth = max(1, width-paddingX*2)
	layoutWidth = contentWidth
	if paddingX == 0 {
		layoutWidth = max(1, contentWidth-1)
	}
	maxVisibleLines = max(5, editor.ui.Terminal().Rows()*3/10)
	return
}

func (editor *Editor) scrollOffsetForLayout(layoutLines []layoutLine, maxVisibleLines int) int {
	cursorLineIndex := 0
	for index, line := range layoutLines {
		if line.hasCursor {
			cursorLineIndex = index
			break
		}
	}
	offset := editor.scrollOffset
	if cursorLineIndex < offset {
		offset = cursorLineIndex
	} else if cursorLineIndex >= offset+maxVisibleLines {
		offset = cursorLineIndex - maxVisibleLines + 1
	}
	maxScrollOffset := max(0, len(layoutLines)-maxVisibleLines)
	return max(0, min(offset, maxScrollOffset))
}

// HasHiddenLinesAbove predicts whether the next render needs the top scroll border.
func (editor *Editor) HasHiddenLinesAbove(width int) bool {
	editor.mu.Lock()
	defer editor.mu.Unlock()
	_, _, layoutWidth, maxVisibleLines := editor.renderLayoutMetrics(width)
	return editor.scrollOffsetForLayout(editor.layoutText(layoutWidth), maxVisibleLines) > 0
}

// HasHiddenLinesAboveLastRender reuses Render's scroll state so border
// decoration does not repeat the O(draft size) layout pass.
func (editor *Editor) HasHiddenLinesAboveLastRender(width int) bool {
	editor.mu.Lock()
	defer editor.mu.Unlock()
	_, _, layoutWidth, _ := editor.renderLayoutMetrics(width)
	return editor.lastWidth == layoutWidth && editor.scrollOffset > 0
}

// RenderedContentRows is the number of text rows the last Render put between
// the two rails. Render emits [top rail, content…, bottom rail, autocomplete…],
// so a decorator that draws a frame needs this to find the bottom rail.
func (editor *Editor) RenderedContentRows() int {
	editor.mu.Lock()
	defer editor.mu.Unlock()
	return editor.renderVisible
}

func (editor *Editor) Render(width int) []string {
	editor.mu.Lock()
	defer editor.mu.Unlock()

	paddingX, contentWidth, layoutWidth, maxVisibleLines := editor.renderLayoutMetrics(width)
	editor.lastWidth = layoutWidth

	horizontal := editor.borderColor("─")
	layoutLines := editor.layoutText(layoutWidth)
	editor.scrollOffset = editor.scrollOffsetForLayout(layoutLines, maxVisibleLines)

	visibleLines := layoutLines[editor.scrollOffset:min(editor.scrollOffset+maxVisibleLines, len(layoutLines))]
	editor.renderPaddingX, editor.renderVisible = paddingX, len(visibleLines)

	result := make([]string, 0, len(visibleLines)+2)
	leftPadding := strings.Repeat(" ", paddingX)
	rightPadding := leftPadding

	if editor.scrollOffset > 0 {
		result = append(result, editor.borderColor(createScrollBorder("↑", editor.scrollOffset, width)))
	} else {
		result = append(result, strings.Repeat(horizontal, width))
	}

	// Emit the hardware cursor marker when focused so TUI can position the
	// cursor for IME candidate windows even while autocomplete is visible.
	emitCursorMarker := editor.focused

	for _, line := range visibleLines {
		displayText := line.text
		lineVisibleWidth := VisibleWidth(line.text)
		cursorInPadding := false
		tokens := editor.visibleTokens(line)

		if len(tokens) > 0 {
			displayText = editor.renderTokenLine(line, tokens, emitCursorMarker)
			lineVisibleWidth = VisibleWidth(displayText)
			cursorInPadding = line.hasCursor && lineVisibleWidth > contentWidth && paddingX > 0
		} else if line.hasCursor {
			before := runeSlice(displayText, 0, line.cursorPos)
			after := runeSliceFrom(displayText, line.cursorPos)
			marker := ""
			if emitCursorMarker {
				marker = CursorMarker
			}
			if after != "" {
				afterGraphemes := editor.segment(after, segmentModeGrapheme)
				firstGrapheme := ""
				if len(afterGraphemes) > 0 {
					firstGrapheme = afterGraphemes[0].text
				}
				restAfter := runeSliceFrom(after, runeLen(firstGrapheme))
				displayText = before + marker + "\x1b[7m" + firstGrapheme + "\x1b[0m" + restAfter
			} else {
				displayText = before + marker + "\x1b[7m \x1b[0m"
				lineVisibleWidth++
				if lineVisibleWidth > contentWidth && paddingX > 0 {
					cursorInPadding = true
				}
			}
		}

		if editor.selection.moved {
			start, end := editor.selection.bounds()
			if line.logicalLine >= start.row && line.logicalLine <= end.row {
				from, to := 0, runeLen(line.text)
				if line.logicalLine == start.row {
					from = max(0, start.column-line.startCol)
				}
				if line.logicalLine == end.row {
					to = min(to, end.column-line.startCol)
				}
				if to > from {
					displayText = highlightSelection(displayText, tokenDisplayColumn(line.text, tokens, from), tokenDisplayColumn(line.text, tokens, to), editor.theme.Selection)
				}
			}
		}

		padding := strings.Repeat(" ", max(0, contentWidth-lineVisibleWidth))
		lineRightPadding := rightPadding
		if cursorInPadding {
			lineRightPadding = rightPadding[1:]
		}
		result = append(result, leftPadding+displayText+padding+lineRightPadding)
	}

	linesBelow := len(layoutLines) - (editor.scrollOffset + len(visibleLines))
	if linesBelow > 0 {
		result = append(result, editor.borderColor(createScrollBorder("↓", linesBelow, width)))
	} else {
		result = append(result, strings.Repeat(horizontal, width))
	}

	if editor.popupOpenLocked() {
		for _, line := range editor.autocompleteList.Render(contentWidth) {
			linePadding := strings.Repeat(" ", max(0, contentWidth-VisibleWidth(line)))
			result = append(result, leftPadding+line+linePadding+rightPadding)
		}
	}

	return result
}

// visibleTokens returns the display tokens of a layout chunk, offset to it. A
// token holding the cursor strictly inside (reachable only by undo) draws raw.
func (editor *Editor) visibleTokens(line layoutLine) []DisplayToken {
	tokens := editor.lineTokens(editor.line(line.logicalLine), line.startCol, line.startCol+runeLen(line.text))
	if line.hasCursor {
		tokens = slices.DeleteFunc(tokens, func(token DisplayToken) bool {
			return token.Start < line.cursorPos && line.cursorPos < token.End
		})
	}
	return tokens
}

// renderTokenLine draws a chunk with its tokens replaced by their display
// form; a cursor on a token's first rune inverts the whole token.
func (editor *Editor) renderTokenLine(line layoutLine, tokens []DisplayToken, emitCursorMarker bool) string {
	marker := ""
	if emitCursorMarker {
		marker = CursorMarker
	}
	var out strings.Builder
	cursorDone := !line.hasCursor
	raw := func(from, to int) {
		if !cursorDone && line.cursorPos >= from && line.cursorPos < to {
			out.WriteString(runeSlice(line.text, from, line.cursorPos))
			graphemes := editor.lineSegments(line.text, line.cursorPos, to, segmentModeGrapheme)
			first := graphemes[0].text
			out.WriteString(marker + "\x1b[7m" + first + "\x1b[0m")
			out.WriteString(runeSlice(line.text, line.cursorPos+runeLen(first), to))
			cursorDone = true
			return
		}
		out.WriteString(runeSlice(line.text, from, to))
	}
	position := 0
	for _, token := range tokens {
		raw(position, token.Start)
		if !cursorDone && line.cursorPos == token.Start {
			out.WriteString(marker + "\x1b[7m" + token.Display + "\x1b[0m")
			cursorDone = true
		} else {
			out.WriteString(token.Display)
		}
		position = token.End
	}
	raw(position, runeLen(line.text))
	if !cursorDone {
		out.WriteString(marker + "\x1b[7m \x1b[0m")
	}
	return out.String()
}

// tokenDisplayColumn maps a rune offset in a chunk to its drawn column.
func tokenDisplayColumn(chunk string, tokens []DisplayToken, offset int) int {
	column, position := 0, 0
	for _, token := range tokens {
		if offset <= token.Start {
			break
		}
		column += VisibleWidth(runeSlice(chunk, position, token.Start))
		column += VisibleWidth(token.Display)
		position = token.End
		if offset < token.End {
			return column
		}
	}
	return column + VisibleWidth(runeSlice(chunk, position, max(position, offset)))
}

// tokenRuneAtColumn maps a drawn column in a chunk to a rune offset; a column
// on a token resolves to its nearer edge.
func tokenRuneAtColumn(chunk string, tokens []DisplayToken, column int) int {
	current, position := 0, 0
	for _, token := range tokens {
		before := runeSlice(chunk, position, token.Start)
		if column < current+VisibleWidth(before) {
			return position + runeIndexAtColumn(before, column-current)
		}
		current += VisibleWidth(before)
		width := VisibleWidth(token.Display)
		if column < current+width {
			if column-current < (width+1)/2 {
				return token.Start
			}
			return token.End
		}
		current += width
		position = token.End
	}
	return position + runeIndexAtColumn(runeSliceFrom(chunk, position), column-current)
}

// popupOpenLocked reports whether the autocomplete popup is on screen. The
// state and the list are written together under editor.mu — the list is built
// before the state is set and both are cleared at once — so the two spellings
// of this check are one condition. Callers hold editor.mu.
func (editor *Editor) popupOpenLocked() bool {
	return editor.autocompleteState != "" && editor.autocompleteList != nil
}

// WantsMouseMotion turns on hover reports only while the autocomplete popup
// is open: any-motion tracking during normal typing would flood the input
// stream, so it stays off for the rest of the editor's focused life. The
// popup open/close transitions call TUI.SyncMouseMotion to re-evaluate this.
func (editor *Editor) WantsMouseMotion() bool {
	editor.mu.Lock()
	defer editor.mu.Unlock()
	return editor.popupOpenLocked()
}

// HandleMouse places the cursor on a clicked character and accepts a clicked
// autocomplete suggestion. Border rows and the wheel fall through so the
// transcript keeps them.
func (editor *Editor) HandleMouse(event MouseEvent) bool {
	editor.mu.Lock()
	autocompleteTop := editor.renderVisible + 2
	if editor.popupOpenLocked() && event.Row >= autocompleteTop {
		local := event
		local.Row, local.Column = event.Row-autocompleteTop, max(0, event.Column-editor.renderPaddingX)
		if !editor.autocompleteList.HandleMouse(local) {
			editor.mu.Unlock()
			return false
		}
		// A suggestion is picked in one click; the list only moved its cursor.
		if local.Type == MousePress {
			if item, ok := editor.autocompleteList.GetSelectedItem(); ok && editor.autocompleteProvider != nil {
				editor.pushUndoSnapshot()
				editor.lastAction = ""
				if editor.applyCompletionResult(item) {
					editor.cancelAutocomplete()
					editor.emitChange()
				}
			}
		}
		pending := editor.pending
		editor.pending = nil
		editor.mu.Unlock()
		for _, callback := range pending {
			callback()
		}
		return true
	}
	row := event.Row - 1
	if event.Button != 0 || (event.Type != MousePress && event.Type != MouseDrag && event.Type != MouseRelease) || event.Type != MousePress && !editor.selection.active || event.Type == MousePress && (row < 0 || row >= editor.renderVisible) {
		editor.mu.Unlock()
		return false
	}
	visualLines := editor.buildVisualLineMap(editor.lastWidth)
	index := max(0, min(editor.scrollOffset+row, len(visualLines)-1))
	if len(visualLines) == 0 {
		editor.mu.Unlock()
		return false
	}
	target := visualLines[index]
	line := editor.line(target.logicalLine)
	start := runeIndexFromUTF16(line, target.startCol)
	chunk := runeSlice(line, start, runeIndexFromUTF16(line, target.startCol+target.length))
	column := max(0, event.Column-editor.renderPaddingX)
	point := mousePoint{row: target.logicalLine, column: start + runeIndexAtColumn(chunk, column)}
	if tokens := editor.lineTokens(line, start, start+runeLen(chunk)); len(tokens) > 0 {
		point.column = start + tokenRuneAtColumn(chunk, tokens, column)
	}
	if (event.Type == MousePress && event.Clicks <= 1 || event.Type != MousePress && editor.selection.unit <= 1) &&
		(strings.Contains(line, "[Image #") || strings.Contains(line, "[paste #") || editor.displayTokens != nil) {
		for _, seg := range editor.segment(line, segmentModeGrapheme) {
			end := seg.index + runeLen(seg.text)
			if editor.isAtomicText(seg.text) && seg.index < point.column && point.column < end {
				if point.column-seg.index <= (end-seg.index)/2 {
					point.column = seg.index
				} else {
					point.column = end
				}
				break
			}
		}
	}
	if event.Type == MousePress {
		editor.cancelAutocomplete()
		anchor := point
		if event.Shift {
			anchor = mousePoint{row: editor.state.cursorLine, column: editor.state.cursorCol}
			if editor.selection.moved {
				anchor = editor.selection.anchor
			}
		}
		editor.selection = mouseSelection{anchor: anchor, active: true, unit: event.Clicks}
		if event.Shift {
			editor.selection.unit = 1
		}
		if editor.selection.unit > 1 {
			editor.selection.unitStart, editor.selection.unitEnd = editor.selectionUnitBounds(point)
		}
	}
	if editor.selection.unit > 1 {
		first, last := editor.selectionUnitBounds(point)
		if point.row < editor.selection.unitStart.row || point.row == editor.selection.unitStart.row && point.column < editor.selection.unitStart.column {
			editor.selection.anchor, point = editor.selection.unitEnd, first
		} else {
			editor.selection.anchor, point = editor.selection.unitStart, last
		}
	}
	editor.selection.focus = point
	editor.selection.moved = point != editor.selection.anchor
	editor.state.cursorLine = point.row
	editor.setCursorCol(point.column)
	editor.lastAction = ""
	copied := ""
	if event.Type == MouseRelease {
		editor.selection.active = false
		copied = editor.selectedText()
	}
	pending := editor.pending
	editor.pending = nil
	editor.mu.Unlock()
	for _, callback := range pending {
		callback()
	}
	if copied != "" {
		editor.ui.copySelection(copied)
	}
	return true
}

func (editor *Editor) HandleInput(event KeyEvent) {
	if editor.InputInterceptor != nil && editor.InputInterceptor(event) {
		return
	}
	editor.mu.Lock()
	editor.handleData(event.Raw)
	pending := editor.pending
	editor.pending = nil
	editor.mu.Unlock()
	for _, callback := range pending {
		callback()
	}
}

func (editor *Editor) handleData(data string) {
	kb := GetKeybindings()

	// Character jump mode: awaiting the character to jump to.
	if editor.jumpMode != "" {
		if kb.Matches(data, "tui.editor.jumpForward") || kb.Matches(data, "tui.editor.jumpBackward") {
			editor.jumpMode = ""
			return
		}
		printable := DecodePrintableKey(data)
		if printable == "" {
			if r, _ := utf8.DecodeRuneInString(data); data != "" && r >= 32 {
				printable = data
			}
		}
		if printable != "" {
			direction := editor.jumpMode
			editor.jumpMode = ""
			editor.jumpToChar(printable, direction)
			return
		}
		// Control character: cancel and fall through to normal handling.
		editor.jumpMode = ""
	}

	// Bracketed paste mode.
	if strings.Contains(data, "\x1b[200~") {
		editor.isInPaste = true
		editor.pasteBuffer = ""
		data = strings.Replace(data, "\x1b[200~", "", 1)
	}
	if editor.isInPaste {
		editor.pasteBuffer += data
		if endIndex := strings.Index(editor.pasteBuffer, "\x1b[201~"); endIndex != -1 {
			pasteContent := editor.pasteBuffer[:endIndex]
			if pasteContent != "" && (editor.OnPaste == nil || !editor.OnPaste(pasteContent)) {
				editor.handlePaste(pasteContent)
			}
			editor.isInPaste = false
			remaining := editor.pasteBuffer[endIndex+6:]
			editor.pasteBuffer = ""
			if remaining != "" {
				editor.handleData(remaining)
			}
		}
		return
	}

	if editor.handleSelectionKey(data) {
		return
	}

	// Ctrl+C: let the parent handle (exit/clear).
	if kb.Matches(data, "tui.input.copy") {
		return
	}

	if kb.Matches(data, "tui.editor.undo") {
		editor.undo()
		return
	}

	// Autocomplete mode.
	if editor.popupOpenLocked() {
		if kb.Matches(data, "tui.select.cancel") {
			editor.cancelAutocomplete()
			return
		}
		if kb.Matches(data, "tui.select.up") || kb.Matches(data, "tui.select.down") {
			editor.autocompleteList.HandleInput(keyEventFor(data))
			return
		}
		if kb.Matches(data, "tui.input.tab") {
			if editor.applySelectedCompletionLocked() {
				editor.emitChange()
			}
			return
		}
		if kb.Matches(data, "tui.select.confirm") {
			if result := editor.confirmAutocompleteLocked(); result == "applied" || result == "rejected" {
				return
			}
			// "submit" or "none": fall through to submit.
		}
	}

	switch {
	case kb.Matches(data, "tui.input.tab") && !editor.popupOpenLocked():
		editor.handleTabCompletion()
	case kb.Matches(data, "tui.editor.deleteToLineEnd"):
		editor.deleteToEndOfLine()
	case kb.Matches(data, "tui.editor.deleteToLineStart"):
		editor.deleteToStartOfLine()
	case kb.Matches(data, "tui.editor.deleteWordBackward"):
		editor.deleteWordBackwards()
	case kb.Matches(data, "tui.editor.deleteWordForward"):
		editor.deleteWordForward()
	case kb.Matches(data, "tui.editor.deleteCharBackward"):
		editor.handleBackspace()
	case kb.Matches(data, "tui.editor.deleteCharForward"):
		editor.handleForwardDelete()
	case kb.Matches(data, "tui.editor.yank"):
		editor.yank()
	case kb.Matches(data, "tui.editor.yankPop"):
		editor.yankPop()
	case kb.Matches(data, "tui.editor.cursorLineStart"):
		editor.moveToLineStart()
	case kb.Matches(data, "tui.editor.cursorLineEnd"):
		editor.moveToLineEnd()
	case kb.Matches(data, "tui.editor.cursorWordLeft"):
		editor.moveWordBackwards()
	case kb.Matches(data, "tui.editor.cursorWordRight"):
		editor.moveWordForwards()
	case kb.Matches(data, "tui.input.newLine") ||
		(len(data) > 1 && data[0] == '\n') ||
		data == "\x1b\r" ||
		data == "\x1b[13;2~" ||
		(len(data) > 1 && strings.Contains(data, "\x1b") && strings.Contains(data, "\r")) ||
		data == "\n":
		if editor.shouldSubmitOnBackslashEnter(data, kb) {
			editor.handleBackspace()
			editor.submitValue()
			return
		}
		editor.addNewLine()
	case kb.Matches(data, "tui.input.submit"):
		if editor.DisableSubmit {
			return
		}
		// Workaround for terminals without Shift+Enter support: a backslash
		// before the cursor turns Enter into a newline.
		if editor.backslashBeforeCursor() {
			editor.handleBackspace()
			editor.addNewLine()
			return
		}
		editor.submitValue()
	// Arrow key navigation (with history support).
	case kb.Matches(data, "tui.editor.cursorUp"):
		if editor.isOnFirstVisualLine() && (editor.isEditorEmpty() || editor.historyIndex > -1 || editor.state.cursorCol == 0) {
			editor.navigateHistory(-1)
		} else if editor.isOnFirstVisualLine() {
			editor.moveToLineStart()
		} else {
			editor.moveCursor(-1, 0)
		}
	case kb.Matches(data, "tui.editor.cursorDown"):
		if editor.historyIndex > -1 && editor.isOnLastVisualLine() {
			editor.navigateHistory(1)
		} else if editor.isOnLastVisualLine() {
			editor.moveToLineEnd()
		} else {
			editor.moveCursor(1, 0)
		}
	case kb.Matches(data, "tui.editor.cursorRight"):
		editor.moveCursor(0, 1)
	case kb.Matches(data, "tui.editor.cursorLeft"):
		editor.moveCursor(0, -1)
	case kb.Matches(data, "tui.editor.pageUp"):
		editor.pageScroll(-1)
	case kb.Matches(data, "tui.editor.pageDown"):
		editor.pageScroll(1)
	case kb.Matches(data, "tui.editor.jumpForward"):
		editor.jumpMode = "forward"
	case kb.Matches(data, "tui.editor.jumpBackward"):
		editor.jumpMode = "backward"
	case MatchesKey(data, "shift+space"):
		editor.insertCharacter(" ", false)
	default:
		if printable := DecodePrintableKey(data); printable != "" {
			editor.insertCharacter(printable, false)
		} else if r, _ := utf8.DecodeRuneInString(data); data != "" && r >= 32 {
			editor.insertCharacter(data, false)
		}
	}
}

func (editor *Editor) applyCompletionResult(item SelectItem) bool {
	return editor.applyFreshCompletion(editor.autocompleteProvider, AutocompleteItem(item), editor.autocompletePrefix)
}

// applyFreshCompletion calls provider code without the lock, then checks that
// neither the editor snapshot nor the request/provider generation changed.
// Caller holds editor.mu, including when provider code panics.
func (editor *Editor) applyFreshCompletion(provider AutocompleteProvider, item AutocompleteItem, prefix string) bool {
	text := editor.getTextLocked()
	lines := append([]string(nil), editor.state.lines...)
	cursorLine, cursorCol := editor.state.cursorLine, editor.state.cursorCol
	startToken, requestID := editor.autocompleteStartToken, editor.autocompleteRequestID
	result := func() CompletionResult {
		editor.mu.Unlock()
		defer editor.mu.Lock()
		return provider.ApplyCompletion(lines, cursorLine, cursorCol, item, prefix)
	}()
	if startToken != editor.autocompleteStartToken || requestID != editor.autocompleteRequestID ||
		text != editor.getTextLocked() || cursorLine != editor.state.cursorLine || cursorCol != editor.state.cursorCol {
		return false
	}
	// Provider columns are rune offsets, including end-of-line.
	if result.CursorLine < 0 || result.CursorLine >= len(result.Lines) ||
		result.CursorCol < 0 || result.CursorCol > runeLen(result.Lines[result.CursorLine]) {
		return false
	}
	editor.state.lines = append([]string(nil), result.Lines...)
	editor.state.cursorLine = result.CursorLine
	editor.setCursorCol(result.CursorCol)
	return true
}

// wrapKey names a logical line's wrap: its text, the width, and the pastes its
// markers may name.
type wrapKey struct {
	line                string
	width, pastes, next int
}

type wrapEntry struct {
	fits   bool
	chunks []textChunk
}

// wrapLine wraps a logical line once per text and width: a keystroke changes
// one line, and wrapping every line on every render made typing into a long
// buffer quadratic.
func (editor *Editor) wrapLine(line string, width int) wrapEntry {
	key := wrapKey{line, width, len(editor.pastes), editor.pasteCounter}
	if entry, ok := editor.wraps[key]; ok {
		return entry
	}
	entry := wrapEntry{fits: VisibleWidth(line) <= width}
	if !entry.fits {
		entry.chunks = wordWrapLine(line, width, editor.segment(line, segmentModeGrapheme))
	}
	if editor.wraps == nil || len(editor.wraps) > 2*len(editor.state.lines)+256 {
		editor.wraps = map[wrapKey]wrapEntry{}
	}
	editor.wraps[key] = entry
	return entry
}

func (editor *Editor) layoutText(contentWidth int) []layoutLine {
	if len(editor.state.lines) == 0 || (len(editor.state.lines) == 1 && editor.state.lines[0] == "") {
		return []layoutLine{{text: "", hasCursor: true, cursorPos: 0}}
	}

	var layoutLines []layoutLine
	for i := range editor.state.lines {
		line := editor.line(i)
		isCurrentLine := i == editor.state.cursorLine

		wrap := editor.wrapLine(line, contentWidth)
		if wrap.fits {
			entry := layoutLine{text: line, hasCursor: isCurrentLine, logicalLine: i}
			if isCurrentLine {
				entry.cursorPos = editor.state.cursorCol
			}
			layoutLines = append(layoutLines, entry)
			continue
		}

		chunks := wrap.chunks
		for chunkIndex, chunk := range chunks {
			cursorPos := editor.state.cursorCol
			isLastChunk := chunkIndex == len(chunks)-1

			hasCursorInChunk := false
			adjustedCursorPos := 0
			if isCurrentLine {
				if isLastChunk {
					hasCursorInChunk = cursorPos >= chunk.startIndex
					adjustedCursorPos = cursorPos - chunk.startIndex
				} else {
					hasCursorInChunk = cursorPos >= chunk.startIndex && cursorPos < chunk.endIndex
					if hasCursorInChunk {
						adjustedCursorPos = cursorPos - chunk.startIndex
						// Clamp for cursors sitting in trimmed whitespace.
						if adjustedCursorPos > runeLen(chunk.text) {
							adjustedCursorPos = runeLen(chunk.text)
						}
					}
				}
			}
			if hasCursorInChunk {
				layoutLines = append(layoutLines, layoutLine{text: chunk.text, hasCursor: true, cursorPos: adjustedCursorPos, logicalLine: i, startCol: chunk.startIndex})
			} else {
				layoutLines = append(layoutLines, layoutLine{text: chunk.text, logicalLine: i, startCol: chunk.startIndex})
			}
		}
	}
	return layoutLines
}

func (editor *Editor) GetText() string {
	editor.mu.Lock()
	defer editor.mu.Unlock()
	return editor.getTextLocked()
}

func (editor *Editor) getTextLocked() string { return strings.Join(editor.state.lines, "\n") }

func (editor *Editor) expandPasteMarkers(text string) string {
	for pasteID := 1; pasteID <= editor.pasteCounter; pasteID++ {
		pasteContent, ok := editor.pastes[pasteID]
		if !ok {
			continue
		}
		markerRegex := regexp.MustCompile(fmt.Sprintf(`\[paste #%d( (\+\d+ lines|\d+ chars))?\]`, pasteID))
		text = markerRegex.ReplaceAllStringFunc(text, func(string) string { return pasteContent })
	}
	return text
}

// GetExpandedText returns the text with paste markers expanded to their
// actual content (e.g. for an external editor).
func (editor *Editor) GetExpandedText() string {
	editor.mu.Lock()
	defer editor.mu.Unlock()
	return editor.expandPasteMarkers(editor.getTextLocked())
}

// GetCursor returns the upstream-compatible UTF-16 column offset.
func (editor *Editor) GetCursor() (line, col int) {
	editor.mu.Lock()
	defer editor.mu.Unlock()
	line = editor.state.cursorLine
	col = utf16Length(runeSlice(editor.currentLine(), 0, editor.state.cursorCol))
	return line, col
}

func (editor *Editor) SetText(text string) {
	editor.mu.Lock()
	editor.cancelAutocomplete()
	editor.lastAction = ""
	editor.exitHistoryBrowsing()
	editor.deleteSelection()
	normalized := normalizeEditorText(text)
	if editor.getTextLocked() != normalized {
		editor.pushUndoSnapshot()
	}
	editor.pastes = map[int]string{}
	editor.pasteCounter = 0
	editor.setTextInternal(normalized, "end")
	pending := editor.pending
	editor.pending = nil
	editor.mu.Unlock()
	for _, callback := range pending {
		callback()
	}
}

// InsertTextAtCursor inserts text at the cursor as one undoable unit.
func (editor *Editor) InsertTextAtCursor(text string) {
	if text == "" {
		return
	}
	editor.mu.Lock()
	editor.cancelAutocomplete()
	editor.pushUndoSnapshot()
	editor.lastAction = ""
	editor.exitHistoryBrowsing()
	editor.insertTextAtCursorInternal(text)
	pending := editor.pending
	editor.pending = nil
	editor.mu.Unlock()
	for _, callback := range pending {
		callback()
	}
}

// normalizeEditorText normalizes line endings and expands tabs to 4 spaces.
func normalizeEditorText(text string) string {
	return strings.NewReplacer("\r\n", "\n", "\r", "\n", "\t", "    ").Replace(text)
}

func (editor *Editor) insertTextAtCursorInternal(text string) {
	if text == "" {
		return
	}
	normalized := normalizeEditorText(text)
	insertedLines := strings.Split(normalized, "\n")

	currentLine := editor.currentLine()
	beforeCursor := runeSlice(currentLine, 0, editor.state.cursorCol)
	afterCursor := runeSliceFrom(currentLine, editor.state.cursorCol)

	if len(insertedLines) == 1 {
		editor.state.lines[editor.state.cursorLine] = beforeCursor + normalized + afterCursor
		editor.setCursorCol(editor.state.cursorCol + runeLen(normalized))
	} else {
		newLines := make([]string, 0, len(editor.state.lines)+len(insertedLines))
		newLines = append(newLines, editor.state.lines[:editor.state.cursorLine]...)
		newLines = append(newLines, beforeCursor+insertedLines[0])
		newLines = append(newLines, insertedLines[1:len(insertedLines)-1]...)
		newLines = append(newLines, insertedLines[len(insertedLines)-1]+afterCursor)
		newLines = append(newLines, editor.state.lines[editor.state.cursorLine+1:]...)
		editor.state.lines = newLines
		editor.state.cursorLine += len(insertedLines) - 1
		editor.setCursorCol(runeLen(insertedLines[len(insertedLines)-1]))
	}
	editor.emitChange()
}

func (editor *Editor) insertCharacter(char string, skipUndoCoalescing bool) {
	editor.exitHistoryBrowsing()

	// Undo coalescing (fish-style): consecutive word chars coalesce; each
	// space is separately undoable and captures state before itself.
	if !skipUndoCoalescing {
		if isWhitespaceChar(char) || editor.lastAction != "type-word" {
			editor.pushUndoSnapshot()
		}
		editor.lastAction = "type-word"
	}

	editor.deleteSelection()
	line := editor.currentLine()
	before := runeSlice(line, 0, editor.state.cursorCol)
	after := runeSliceFrom(line, editor.state.cursorCol)
	editor.state.lines[editor.state.cursorLine] = before + char + after
	editor.setCursorCol(editor.state.cursorCol + runeLen(char))

	editor.emitChange()

	if editor.popupOpenLocked() {
		editor.updateAutocomplete()
		return
	}
	switch {
	case char == "/" && editor.isAtStartOfMessage():
		editor.tryTriggerAutocomplete()
	case slices.Contains(editor.autocompleteTriggerCharacters, char):
		currentLine := editor.currentLine()
		textBeforeCursor := runeSlice(currentLine, 0, editor.state.cursorCol)
		if matchesAutocompleteTrigger(textBeforeCursor, editor.autocompleteTriggerCharacters) {
			editor.tryTriggerAutocomplete()
		}
	case isSlashWordChar(char) || isCJKBreakGrapheme(char):
		currentLine := editor.currentLine()
		textBeforeCursor := runeSlice(currentLine, 0, editor.state.cursorCol)
		if editor.isInSlashCommandContext(textBeforeCursor) {
			editor.tryTriggerAutocomplete()
		} else if matchesAutocompleteTrigger(textBeforeCursor, editor.autocompleteTriggerCharacters) {
			editor.tryTriggerAutocomplete()
		}
	}
}

func isSlashWordChar(char string) bool {
	runes := []rune(char)
	if len(runes) != 1 {
		return false
	}
	r := runes[0]
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_'
}

var csiUCtrlInPaste = regexp.MustCompile(`\x1b\[(\d+);5u`)

func (editor *Editor) handlePaste(pastedText string) {
	editor.cancelAutocomplete()
	editor.exitHistoryBrowsing()
	editor.lastAction = ""
	editor.pushUndoSnapshot()
	editor.deleteSelection()

	// Some terminals re-encode control bytes inside bracketed paste as CSI-u
	// Ctrl+<letter> sequences; decode them back so newlines survive.
	decodedText := csiUCtrlInPaste.ReplaceAllStringFunc(pastedText, func(match string) string {
		sub := csiUCtrlInPaste.FindStringSubmatch(match)
		code, _ := strconv.Atoi(sub[1])
		if code >= 97 && code <= 122 {
			return string(rune(code - 96))
		}
		if code >= 65 && code <= 90 {
			return string(rune(code - 64))
		}
		return match
	})

	cleanText := normalizeEditorText(decodedText)

	var filtered strings.Builder
	for _, r := range cleanText {
		if r == '\n' || r >= 32 {
			filtered.WriteRune(r)
		}
	}
	filteredText := filtered.String()

	// When pasting a file path after a word character, prepend a space.
	if len(filteredText) > 0 && strings.ContainsRune("/~.", rune(filteredText[0])) {
		currentLine := []rune(editor.currentLine())
		if editor.state.cursorCol > 0 && editor.state.cursorCol <= len(currentLine) {
			before := currentLine[editor.state.cursorCol-1]
			if (before >= 'a' && before <= 'z') || (before >= 'A' && before <= 'Z') || (before >= '0' && before <= '9') || before == '_' {
				filteredText = " " + filteredText
			}
		}
	}

	pastedLines := strings.Split(filteredText, "\n")
	totalChars := utf16Length(filteredText)
	if len(pastedLines) > 10 || totalChars > 1000 {
		editor.pasteCounter++
		pasteID := editor.pasteCounter
		editor.pastes[pasteID] = filteredText
		marker := fmt.Sprintf("[paste #%d %d chars]", pasteID, totalChars)
		if len(pastedLines) > 10 {
			marker = fmt.Sprintf("[paste #%d +%d lines]", pasteID, len(pastedLines))
		}
		editor.insertTextAtCursorInternal(marker)
		return
	}

	editor.insertTextAtCursorInternal(filteredText)
}

// utf16Length mirrors JS String.prototype.length for paste-marker labels.
func utf16Length(value string) int {
	length := 0
	for _, r := range value {
		length += utf16.RuneLen(r)
	}
	return length
}

func (editor *Editor) addNewLine() {
	editor.cancelAutocomplete()
	editor.exitHistoryBrowsing()
	editor.lastAction = ""
	editor.pushUndoSnapshot()
	editor.deleteSelection()

	currentLine := editor.currentLine()
	before := runeSlice(currentLine, 0, editor.state.cursorCol)
	after := runeSliceFrom(currentLine, editor.state.cursorCol)

	editor.state.lines[editor.state.cursorLine] = before
	editor.state.lines = append(editor.state.lines[:editor.state.cursorLine+1],
		append([]string{after}, editor.state.lines[editor.state.cursorLine+1:]...)...)

	editor.state.cursorLine++
	editor.setCursorCol(0)
	editor.emitChange()
}

func (editor *Editor) shouldSubmitOnBackslashEnter(data string, kb *KeybindingsManager) bool {
	return !editor.DisableSubmit && MatchesKey(data, "enter") &&
		slices.ContainsFunc(kb.Keys("tui.input.submit"), func(key KeyID) bool { return key == "shift+enter" || key == "shift+return" }) &&
		editor.backslashBeforeCursor()
}

func (editor *Editor) backslashBeforeCursor() bool {
	currentLine := []rune(editor.currentLine())
	return editor.state.cursorCol > 0 && editor.state.cursorCol <= len(currentLine) && currentLine[editor.state.cursorCol-1] == '\\'
}

func (editor *Editor) submitValue() {
	editor.selection = mouseSelection{}
	editor.cancelAutocomplete()
	result := trimWhitespace(editor.expandPasteMarkers(editor.getTextLocked()))

	editor.state = editorState{lines: []string{""}}
	editor.pastes = map[int]string{}
	editor.pasteCounter = 0
	editor.exitHistoryBrowsing()
	editor.scrollOffset = 0
	editor.undoStack.clear()
	editor.lastAction = ""

	if editor.OnChange != nil {
		callback := editor.OnChange
		editor.pending = append(editor.pending, func() { callback("") })
	}
	if editor.OnSubmit != nil {
		callback := editor.OnSubmit
		editor.pending = append(editor.pending, func() { callback(result) })
	}
}

func (editor *Editor) handleBackspace() {
	editor.exitHistoryBrowsing()
	editor.lastAction = ""

	if editor.state.cursorCol > 0 {
		editor.pushUndoSnapshot()

		line := editor.currentLine()
		graphemes := editor.lineSegments(line, 0, editor.state.cursorCol, segmentModeGrapheme)
		lastGrapheme := ""
		if len(graphemes) > 0 {
			lastGrapheme = graphemes[len(graphemes)-1].text
		}
		graphemeLength := 1
		if lastGrapheme != "" {
			graphemeLength = runeLen(lastGrapheme)
		}

		before := runeSlice(line, 0, editor.state.cursorCol-graphemeLength)
		after := runeSliceFrom(line, editor.state.cursorCol)
		if match := pasteMarkerSingle.FindStringSubmatch(lastGrapheme); match != nil {
			targetID, _ := strconv.Atoi(match[1])
			delete(editor.pastes, targetID)
			editor.pasteCounter--
			higherIDs := make([]int, 0, len(editor.pastes))
			for id := range editor.pastes {
				if id > targetID {
					higherIDs = append(higherIDs, id)
				}
			}
			slices.Sort(higherIDs)
			for _, id := range higherIDs {
				editor.pastes[id-1] = editor.pastes[id]
				delete(editor.pastes, id)
			}

			renumber := func(text string) string {
				return pasteMarkerRegex.ReplaceAllStringFunc(text, func(fullMatch string) string {
					sub := pasteMarkerRegex.FindStringSubmatchIndex(fullMatch)
					id, _ := strconv.Atoi(fullMatch[sub[2]:sub[3]])
					if id <= targetID {
						return fullMatch
					}
					return fmt.Sprintf("[paste #%d%s", id-1, fullMatch[sub[3]:])
				})
			}
			for index, mapLine := range editor.state.lines {
				editor.state.lines[index] = renumber(mapLine)
			}
			before, after = renumber(before), renumber(after)
		}

		editor.state.lines[editor.state.cursorLine] = before + after
		editor.setCursorCol(runeLen(before))
	} else if editor.state.cursorLine > 0 {
		editor.pushUndoSnapshot()
		currentLine := editor.currentLine()
		previousLine := editor.line(editor.state.cursorLine - 1)
		editor.state.lines[editor.state.cursorLine-1] = previousLine + currentLine
		editor.state.lines = append(editor.state.lines[:editor.state.cursorLine], editor.state.lines[editor.state.cursorLine+1:]...)
		editor.state.cursorLine--
		editor.setCursorCol(runeLen(previousLine))
	}

	editor.emitChange()

	if editor.popupOpenLocked() {
		editor.updateAutocomplete()
	} else {
		textBeforeCursor := runeSlice(editor.currentLine(), 0, editor.state.cursorCol)
		if editor.isInSlashCommandContext(textBeforeCursor) {
			editor.tryTriggerAutocomplete()
		} else if matchesAutocompleteTrigger(textBeforeCursor, editor.autocompleteTriggerCharacters) {
			editor.tryTriggerAutocomplete()
		}
	}
}

// setCursorCol also clears the sticky column; use for all non-vertical moves.
func (editor *Editor) setCursorCol(col int) {
	editor.state.cursorCol = col
	editor.preferredVisualCol = -1
	editor.snappedFromCursorCol = -1
}

func (editor *Editor) moveToVisualLine(visualLines []visualLine, currentVisualLine, targetVisualLine int) {
	if currentVisualLine < 0 || currentVisualLine >= len(visualLines) || targetVisualLine < 0 || targetVisualLine >= len(visualLines) {
		return
	}
	currentVL := visualLines[currentVisualLine]
	targetVL := visualLines[targetVisualLine]

	// A snapped cursor resolves its pre-snap position against the visual
	// line it belongs to, staying correct across resizes.
	var currentVisualCol int
	if editor.snappedFromCursorCol >= 0 {
		vlIndex := findVisualLineAt(visualLines, currentVL.logicalLine, editor.snappedFromCursorCol)
		currentVisualCol = editor.snappedFromCursorCol - visualLines[vlIndex].startCol
	} else {
		cursorCol := utf16Length(runeSlice(editor.currentLine(), 0, editor.state.cursorCol))
		currentVisualCol = cursorCol - currentVL.startCol
	}

	isLastSourceSegment := currentVisualLine == len(visualLines)-1 || visualLines[currentVisualLine+1].logicalLine != currentVL.logicalLine
	sourceMaxVisualCol := currentVL.length
	if !isLastSourceSegment {
		sourceMaxVisualCol = max(0, currentVL.length-1)
	}
	isLastTargetSegment := targetVisualLine == len(visualLines)-1 || visualLines[targetVisualLine+1].logicalLine != targetVL.logicalLine
	targetMaxVisualCol := targetVL.length
	if !isLastTargetSegment {
		targetMaxVisualCol = max(0, targetVL.length-1)
	}

	moveToVisualCol := editor.computeVerticalMoveColumn(currentVisualCol, sourceMaxVisualCol, targetMaxVisualCol)

	editor.state.cursorLine = targetVL.logicalLine
	targetCol := targetVL.startCol + moveToVisualCol
	logicalLine := editor.line(targetVL.logicalLine)
	targetCol = min(targetCol, utf16Length(logicalLine))
	editor.state.cursorCol = runeIndexFromUTF16(logicalLine, targetCol)

	// Snap to atomic segment boundaries (e.g. paste markers) so the cursor
	// never lands inside a multi-rune unit.
	for _, seg := range editor.segment(logicalLine, segmentModeGrapheme) {
		segmentStart := utf16Length(runeSlice(logicalLine, 0, seg.index))
		segmentLength := utf16Length(seg.text)
		if segmentStart > targetCol {
			break
		}
		if segmentLength <= 1 {
			continue
		}
		if targetCol < segmentStart+segmentLength {
			isContinuation := segmentStart < targetVL.startCol
			isMovingDown := targetVisualLine > currentVisualLine

			if isContinuation && isMovingDown {
				// Already visited this segment on the way down: skip its
				// remaining continuation lines.
				segEnd := segmentStart + segmentLength
				next := targetVisualLine + 1
				for next < len(visualLines) && visualLines[next].logicalLine == targetVL.logicalLine && visualLines[next].startCol < segEnd {
					next++
				}
				if next < len(visualLines) {
					editor.moveToVisualLine(visualLines, currentVisualLine, next)
					return
				}
			}

			editor.snappedFromCursorCol = targetCol
			editor.state.cursorCol = seg.index
			return
		}
	}
	editor.snappedFromCursorCol = -1
}

// computeVerticalMoveColumn implements the sticky-column decision table from
// upstream (see editor.ts for the truth table).
func (editor *Editor) computeVerticalMoveColumn(currentVisualCol, sourceMaxVisualCol, targetMaxVisualCol int) int {
	hasPreferred := editor.preferredVisualCol >= 0
	cursorInMiddle := currentVisualCol < sourceMaxVisualCol
	targetTooShort := targetMaxVisualCol < currentVisualCol

	if !hasPreferred || cursorInMiddle {
		if targetTooShort {
			editor.preferredVisualCol = currentVisualCol
			return targetMaxVisualCol
		}
		editor.preferredVisualCol = -1
		return currentVisualCol
	}

	if targetTooShort || targetMaxVisualCol < editor.preferredVisualCol {
		return targetMaxVisualCol
	}

	result := editor.preferredVisualCol
	editor.preferredVisualCol = -1
	return result
}

func (editor *Editor) moveToLineStart() {
	editor.lastAction = ""
	editor.setCursorCol(0)
}

func (editor *Editor) moveToLineEnd() {
	editor.lastAction = ""
	editor.setCursorCol(runeLen(editor.currentLine()))
}

func (editor *Editor) deleteToStartOfLine() {
	editor.exitHistoryBrowsing()
	currentLine := editor.currentLine()

	if editor.state.cursorCol > 0 {
		editor.pushUndoSnapshot()
		deletedText := runeSlice(currentLine, 0, editor.state.cursorCol)
		editor.killRing.push(deletedText, true, editor.lastAction == "kill")
		editor.lastAction = "kill"
		editor.state.lines[editor.state.cursorLine] = runeSliceFrom(currentLine, editor.state.cursorCol)
		editor.setCursorCol(0)
	} else if editor.state.cursorLine > 0 {
		editor.pushUndoSnapshot()
		editor.killRing.push("\n", true, editor.lastAction == "kill")
		editor.lastAction = "kill"
		previousLine := editor.line(editor.state.cursorLine - 1)
		editor.state.lines[editor.state.cursorLine-1] = previousLine + currentLine
		editor.state.lines = append(editor.state.lines[:editor.state.cursorLine], editor.state.lines[editor.state.cursorLine+1:]...)
		editor.state.cursorLine--
		editor.setCursorCol(runeLen(previousLine))
	}
	editor.emitChange()
}

func (editor *Editor) deleteToEndOfLine() {
	editor.exitHistoryBrowsing()
	currentLine := editor.currentLine()

	if editor.state.cursorCol < runeLen(currentLine) {
		editor.pushUndoSnapshot()
		deletedText := runeSliceFrom(currentLine, editor.state.cursorCol)
		editor.killRing.push(deletedText, false, editor.lastAction == "kill")
		editor.lastAction = "kill"
		editor.state.lines[editor.state.cursorLine] = runeSlice(currentLine, 0, editor.state.cursorCol)
	} else if editor.state.cursorLine < len(editor.state.lines)-1 {
		editor.pushUndoSnapshot()
		editor.killRing.push("\n", false, editor.lastAction == "kill")
		editor.lastAction = "kill"
		nextLine := editor.line(editor.state.cursorLine + 1)
		editor.state.lines[editor.state.cursorLine] = currentLine + nextLine
		editor.state.lines = append(editor.state.lines[:editor.state.cursorLine+1], editor.state.lines[editor.state.cursorLine+2:]...)
	}
	editor.emitChange()
}

func (editor *Editor) deleteWordBackwards() {
	editor.exitHistoryBrowsing()
	currentLine := editor.currentLine()

	if editor.state.cursorCol == 0 {
		if editor.state.cursorLine > 0 {
			editor.pushUndoSnapshot()
			editor.killRing.push("\n", true, editor.lastAction == "kill")
			editor.lastAction = "kill"
			previousLine := editor.line(editor.state.cursorLine - 1)
			editor.state.lines[editor.state.cursorLine-1] = previousLine + currentLine
			editor.state.lines = append(editor.state.lines[:editor.state.cursorLine], editor.state.lines[editor.state.cursorLine+1:]...)
			editor.state.cursorLine--
			editor.setCursorCol(runeLen(previousLine))
		}
	} else {
		editor.pushUndoSnapshot()
		wasKill := editor.lastAction == "kill"

		oldCursorCol := editor.state.cursorCol
		editor.moveWordBackwards()
		deleteFrom := editor.state.cursorCol
		editor.setCursorCol(oldCursorCol)

		deletedText := runeSlice(currentLine, deleteFrom, editor.state.cursorCol)
		editor.killRing.push(deletedText, true, wasKill)
		editor.lastAction = "kill"

		editor.state.lines[editor.state.cursorLine] = runeSlice(currentLine, 0, deleteFrom) + runeSliceFrom(currentLine, editor.state.cursorCol)
		editor.setCursorCol(deleteFrom)
	}
	editor.emitChange()
}

func (editor *Editor) deleteWordForward() {
	editor.exitHistoryBrowsing()
	currentLine := editor.currentLine()

	if editor.state.cursorCol >= runeLen(currentLine) {
		if editor.state.cursorLine < len(editor.state.lines)-1 {
			editor.pushUndoSnapshot()
			editor.killRing.push("\n", false, editor.lastAction == "kill")
			editor.lastAction = "kill"
			nextLine := editor.line(editor.state.cursorLine + 1)
			editor.state.lines[editor.state.cursorLine] = currentLine + nextLine
			editor.state.lines = append(editor.state.lines[:editor.state.cursorLine+1], editor.state.lines[editor.state.cursorLine+2:]...)
		}
	} else {
		editor.pushUndoSnapshot()
		wasKill := editor.lastAction == "kill"

		oldCursorCol := editor.state.cursorCol
		editor.moveWordForwards()
		deleteTo := editor.state.cursorCol
		editor.setCursorCol(oldCursorCol)

		deletedText := runeSlice(currentLine, editor.state.cursorCol, deleteTo)
		editor.killRing.push(deletedText, false, wasKill)
		editor.lastAction = "kill"

		editor.state.lines[editor.state.cursorLine] = runeSlice(currentLine, 0, editor.state.cursorCol) + runeSliceFrom(currentLine, deleteTo)
	}
	editor.emitChange()
}

func (editor *Editor) handleForwardDelete() {
	editor.exitHistoryBrowsing()
	editor.lastAction = ""
	currentLine := editor.currentLine()

	if editor.state.cursorCol < runeLen(currentLine) {
		editor.pushUndoSnapshot()
		graphemes := editor.lineSegments(currentLine, editor.state.cursorCol, runeLen(currentLine), segmentModeGrapheme)
		graphemeLength := 1
		if len(graphemes) > 0 {
			graphemeLength = runeLen(graphemes[0].text)
		}
		before := runeSlice(currentLine, 0, editor.state.cursorCol)
		after := runeSliceFrom(currentLine, editor.state.cursorCol+graphemeLength)
		editor.state.lines[editor.state.cursorLine] = before + after
	} else if editor.state.cursorLine < len(editor.state.lines)-1 {
		editor.pushUndoSnapshot()
		nextLine := editor.line(editor.state.cursorLine + 1)
		editor.state.lines[editor.state.cursorLine] = currentLine + nextLine
		editor.state.lines = append(editor.state.lines[:editor.state.cursorLine+1], editor.state.lines[editor.state.cursorLine+2:]...)
	}

	editor.emitChange()

	if editor.popupOpenLocked() {
		editor.updateAutocomplete()
	} else {
		textBeforeCursor := runeSlice(editor.currentLine(), 0, editor.state.cursorCol)
		if editor.isInSlashCommandContext(textBeforeCursor) {
			editor.tryTriggerAutocomplete()
		} else if matchesAutocompleteTrigger(textBeforeCursor, editor.autocompleteTriggerCharacters) {
			editor.tryTriggerAutocomplete()
		}
	}
}

// buildVisualLineMap maps visual lines to upstream UTF-16 columns.
func (editor *Editor) buildVisualLineMap(width int) []visualLine {
	var visualLines []visualLine
	for i := range editor.state.lines {
		line := editor.line(i)
		if line == "" {
			visualLines = append(visualLines, visualLine{logicalLine: i})
		} else if VisibleWidth(line) <= width {
			visualLines = append(visualLines, visualLine{logicalLine: i, length: utf16Length(line)})
		} else {
			for _, chunk := range wordWrapLine(line, width, editor.segment(line, segmentModeGrapheme)) {
				startCol := utf16Length(runeSlice(line, 0, chunk.startIndex))
				endCol := utf16Length(runeSlice(line, 0, chunk.endIndex))
				visualLines = append(visualLines, visualLine{logicalLine: i, startCol: startCol, length: endCol - startCol})
			}
		}
	}
	return visualLines
}

func findVisualLineAt(visualLines []visualLine, line, col int) int {
	for i, vl := range visualLines {
		if vl.logicalLine != line {
			continue
		}
		offset := col - vl.startCol
		isLastSegmentOfLine := i == len(visualLines)-1 || visualLines[i+1].logicalLine != vl.logicalLine
		if offset >= 0 && (offset < vl.length || (isLastSegmentOfLine && offset == vl.length)) {
			return i
		}
	}
	return len(visualLines) - 1
}

func (editor *Editor) findCurrentVisualLine(visualLines []visualLine) int {
	cursorCol := utf16Length(runeSlice(editor.currentLine(), 0, editor.state.cursorCol))
	return findVisualLineAt(visualLines, editor.state.cursorLine, cursorCol)
}

func (editor *Editor) moveCursor(deltaLine, deltaCol int) {
	editor.lastAction = ""
	visualLines := editor.buildVisualLineMap(editor.lastWidth)
	currentVisualLine := editor.findCurrentVisualLine(visualLines)

	if deltaLine != 0 {
		targetVisualLine := currentVisualLine + deltaLine
		if targetVisualLine >= 0 && targetVisualLine < len(visualLines) {
			editor.moveToVisualLine(visualLines, currentVisualLine, targetVisualLine)
		}
	}

	if deltaCol != 0 {
		currentLine := editor.currentLine()
		if deltaCol > 0 {
			if editor.state.cursorCol < runeLen(currentLine) {
				graphemes := editor.lineSegments(currentLine, editor.state.cursorCol, runeLen(currentLine), segmentModeGrapheme)
				step := 1
				if len(graphemes) > 0 {
					step = runeLen(graphemes[0].text)
				}
				editor.setCursorCol(editor.state.cursorCol + step)
			} else if editor.state.cursorLine < len(editor.state.lines)-1 {
				editor.state.cursorLine++
				editor.setCursorCol(0)
			} else if currentVisualLine >= 0 && currentVisualLine < len(visualLines) {
				// At the very end: remember the visual column for up/down.
				cursorCol := utf16Length(runeSlice(currentLine, 0, editor.state.cursorCol))
				editor.preferredVisualCol = cursorCol - visualLines[currentVisualLine].startCol
			}
		} else {
			if editor.state.cursorCol > 0 {
				graphemes := editor.lineSegments(currentLine, 0, editor.state.cursorCol, segmentModeGrapheme)
				step := 1
				if len(graphemes) > 0 {
					step = runeLen(graphemes[len(graphemes)-1].text)
				}
				editor.setCursorCol(editor.state.cursorCol - step)
			} else if editor.state.cursorLine > 0 {
				editor.state.cursorLine--
				editor.setCursorCol(runeLen(editor.currentLine()))
			}
		}
	}

	// Keep an open autocomplete picker in sync with the moved cursor;
	// re-query so it refreshes or closes.
	if editor.popupOpenLocked() {
		editor.updateAutocomplete()
	}
}

func (editor *Editor) pageScroll(direction int) {
	editor.lastAction = ""
	terminalRows := editor.ui.Terminal().Rows()
	pageSize := max(5, terminalRows*3/10)

	visualLines := editor.buildVisualLineMap(editor.lastWidth)
	currentVisualLine := editor.findCurrentVisualLine(visualLines)
	targetVisualLine := max(0, min(len(visualLines)-1, currentVisualLine+direction*pageSize))
	editor.moveToVisualLine(visualLines, currentVisualLine, targetVisualLine)
}

func (editor *Editor) moveWordBackwards() {
	editor.lastAction = ""
	currentLine := editor.currentLine()

	if editor.state.cursorCol == 0 {
		if editor.state.cursorLine > 0 {
			editor.state.cursorLine--
			editor.setCursorCol(runeLen(editor.currentLine()))
		}
		return
	}
	editor.setCursorCol(findWordBackward(currentLine, editor.state.cursorCol, &wordNavigationOptions{
		// findWordBackward segments the prefix ending at the cursor.
		segment: func(text string) []segment {
			return editor.lineSegments(currentLine, 0, runeLen(text), segmentModeWord)
		},
		isAtomicSegment: editor.isAtomicText,
	}))
}

func (editor *Editor) moveWordForwards() {
	editor.lastAction = ""
	currentLine := editor.currentLine()

	if editor.state.cursorCol >= runeLen(currentLine) {
		if editor.state.cursorLine < len(editor.state.lines)-1 {
			editor.state.cursorLine++
			editor.setCursorCol(0)
		}
		return
	}
	editor.setCursorCol(findWordForward(currentLine, editor.state.cursorCol, &wordNavigationOptions{
		// findWordForward segments the suffix starting at the cursor.
		segment: func(text string) []segment {
			length := runeLen(currentLine)
			return editor.lineSegments(currentLine, length-runeLen(text), length, segmentModeWord)
		},
		isAtomicSegment: editor.isAtomicText,
	}))
}

func (editor *Editor) yank() {
	if editor.killRing.length() == 0 {
		return
	}
	editor.pushUndoSnapshot()
	editor.insertYankedText(editor.killRing.peek())
	editor.lastAction = "yank"
}

func (editor *Editor) yankPop() {
	if editor.lastAction != "yank" || editor.killRing.length() <= 1 {
		return
	}
	editor.pushUndoSnapshot()
	editor.deleteYankedText()
	editor.killRing.rotate()
	editor.insertYankedText(editor.killRing.peek())
	editor.lastAction = "yank"
}

func (editor *Editor) insertYankedText(text string) {
	editor.deleteSelection()
	editor.exitHistoryBrowsing()
	lines := strings.Split(text, "\n")

	if len(lines) == 1 {
		currentLine := editor.currentLine()
		before := runeSlice(currentLine, 0, editor.state.cursorCol)
		after := runeSliceFrom(currentLine, editor.state.cursorCol)
		editor.state.lines[editor.state.cursorLine] = before + text + after
		editor.setCursorCol(editor.state.cursorCol + runeLen(text))
	} else {
		currentLine := editor.currentLine()
		before := runeSlice(currentLine, 0, editor.state.cursorCol)
		after := runeSliceFrom(currentLine, editor.state.cursorCol)

		editor.state.lines[editor.state.cursorLine] = before + lines[0]
		for i := 1; i < len(lines)-1; i++ {
			editor.state.lines = append(editor.state.lines[:editor.state.cursorLine+i],
				append([]string{lines[i]}, editor.state.lines[editor.state.cursorLine+i:]...)...)
		}
		lastLineIndex := editor.state.cursorLine + len(lines) - 1
		editor.state.lines = append(editor.state.lines[:lastLineIndex],
			append([]string{lines[len(lines)-1] + after}, editor.state.lines[lastLineIndex:]...)...)

		editor.state.cursorLine = lastLineIndex
		editor.setCursorCol(runeLen(lines[len(lines)-1]))
	}
	editor.emitChange()
}

func (editor *Editor) deleteYankedText() {
	yankedText := editor.killRing.peek()
	if yankedText == "" {
		return
	}
	yankLines := strings.Split(yankedText, "\n")

	if len(yankLines) == 1 {
		currentLine := editor.currentLine()
		deleteLen := runeLen(yankedText)
		before := runeSlice(currentLine, 0, editor.state.cursorCol-deleteLen)
		after := runeSliceFrom(currentLine, editor.state.cursorCol)
		editor.state.lines[editor.state.cursorLine] = before + after
		editor.setCursorCol(editor.state.cursorCol - deleteLen)
	} else {
		startLine := editor.state.cursorLine - (len(yankLines) - 1)
		startCol := runeLen(editor.line(startLine)) - runeLen(yankLines[0])
		afterCursor := runeSliceFrom(editor.currentLine(), editor.state.cursorCol)
		beforeYank := runeSlice(editor.line(startLine), 0, startCol)

		merged := beforeYank + afterCursor
		editor.state.lines = append(editor.state.lines[:startLine],
			append([]string{merged}, editor.state.lines[startLine+len(yankLines):]...)...)

		editor.state.cursorLine = startLine
		editor.setCursorCol(startCol)
	}
	editor.emitChange()
}

func (editor *Editor) pushUndoSnapshot() {
	editor.undoStack.push(editorSnapshot{editor.state.clone(), maps.Clone(editor.pastes), editor.pasteCounter})
}

func (editor *Editor) undo() {
	editor.selection = mouseSelection{}
	editor.exitHistoryBrowsing()
	snapshot, ok := editor.undoStack.pop()
	if !ok {
		return
	}
	editor.state = snapshot.state
	editor.pastes = snapshot.pastes
	editor.pasteCounter = snapshot.pasteCounter
	editor.lastAction = ""
	editor.preferredVisualCol = -1
	editor.emitChange()
}

// jumpToChar jumps to the first occurrence of char in the given direction.
// Multi-line, case-sensitive, skips the current cursor position.
func (editor *Editor) jumpToChar(char, direction string) {
	editor.lastAction = ""
	isForward := direction == "forward"
	step := 1
	end := len(editor.state.lines)
	if !isForward {
		step = -1
		end = -1
	}

	for lineIdx := editor.state.cursorLine; lineIdx != end; lineIdx += step {
		line := []rune(editor.line(lineIdx))
		target := []rune(char)
		isCurrentLine := lineIdx == editor.state.cursorLine

		var idx int
		if isForward {
			from := 0
			if isCurrentLine {
				from = editor.state.cursorCol + 1
			}
			idx = runeIndexOf(line, target, from)
		} else {
			from := len(line)
			if isCurrentLine {
				from = editor.state.cursorCol - 1
			}
			idx = runeLastIndexOf(line, target, from)
		}

		if idx != -1 {
			editor.state.cursorLine = lineIdx
			editor.setCursorCol(idx)
			return
		}
	}
}

func runeIndexOf(haystack, needle []rune, from int) int {
	from = max(0, from)
	for start := from; start+len(needle) <= len(haystack); start++ {
		if string(haystack[start:start+len(needle)]) == string(needle) {
			return start
		}
	}
	return -1
}

func runeLastIndexOf(haystack, needle []rune, from int) int {
	from = min(from, len(haystack)-len(needle))
	from = min(from, len(haystack))
	for start := from; start >= 0; start-- {
		if start+len(needle) <= len(haystack) && string(haystack[start:start+len(needle)]) == string(needle) {
			return start
		}
	}
	return -1
}

// Slash menu is only allowed on the first line of the editor.
func (editor *Editor) isSlashMenuAllowed() bool { return editor.state.cursorLine == 0 }

func (editor *Editor) isAtStartOfMessage() bool {
	if !editor.isSlashMenuAllowed() {
		return false
	}
	beforeCursor := trimWhitespace(runeSlice(editor.currentLine(), 0, editor.state.cursorCol))
	return beforeCursor == "" || beforeCursor == "/"
}

func (editor *Editor) isInSlashCommandContext(textBeforeCursor string) bool {
	return editor.isSlashMenuAllowed() && strings.HasPrefix(strings.TrimLeftFunc(textBeforeCursor, unicode.IsSpace), "/")
}

// isInSlashCommandNameContext reports whether a slash command name is being
// typed ("/mo"), not arguments ("/model cla") or a path ("/open /tm").
func (editor *Editor) isInSlashCommandNameContext(textBeforeCursor string) bool {
	return editor.isInSlashCommandContext(textBeforeCursor) && !strings.Contains(strings.TrimLeftFunc(textBeforeCursor, unicode.IsSpace), " ")
}

// getBestAutocompleteMatchIndex prefers an exact value match, then the first
// prefix match; -1 keeps the default highlight. Case-sensitive.
func getBestAutocompleteMatchIndex(items []AutocompleteItem, prefix string) int {
	if prefix == "" {
		return -1
	}
	firstPrefixIndex := -1
	for i, item := range items {
		if item.Value == prefix {
			return i
		}
		if firstPrefixIndex == -1 && strings.HasPrefix(item.Value, prefix) {
			firstPrefixIndex = i
		}
	}
	return firstPrefixIndex
}

func (editor *Editor) createAutocompleteList(prefix string, items []AutocompleteItem) *SelectList {
	layout := SelectListLayoutOptions{}
	if strings.HasPrefix(prefix, "/") {
		layout = slashCommandSelectListLayout
	}
	selectItems := make([]SelectItem, len(items))
	for index, item := range items {
		selectItems[index] = SelectItem(item)
	}
	list := NewSelectList(selectItems, editor.autocompleteMaxVisible, editor.theme.SelectList, layout)
	if styler, ok := editor.autocompleteProvider.(AutocompleteItemStyler); ok {
		list.stylePrimary = func(item SelectItem, text string, selected bool) string {
			return styler.StyleAutocompleteItem(AutocompleteItem(item), text, selected)
		}
	}
	return list
}

func (editor *Editor) tryTriggerAutocomplete() {
	editor.requestAutocomplete(false, false)
}

func (editor *Editor) handleTabCompletion() {
	if editor.autocompleteProvider == nil {
		return
	}
	beforeCursor := runeSlice(editor.currentLine(), 0, editor.state.cursorCol)
	if editor.isInSlashCommandNameContext(beforeCursor) {
		editor.requestAutocomplete(false, true)
	} else {
		editor.requestAutocomplete(true, true)
	}
}

func (editor *Editor) requestAutocomplete(force, explicitTab bool) {
	if editor.autocompleteProvider == nil {
		return
	}
	if force {
		if gate, ok := editor.autocompleteProvider.(FileCompletionGate); ok {
			lines := append([]string(nil), editor.state.lines...)
			cursorLine, cursorCol := editor.state.cursorLine, editor.state.cursorCol
			editor.mu.Unlock()
			shouldTrigger := gate.ShouldTriggerFileCompletion(lines, cursorLine, cursorCol)
			editor.mu.Lock()
			if !shouldTrigger || editor.autocompleteProvider == nil {
				return
			}
		}
	}

	editor.cancelAutocompleteRequest()
	editor.autocompleteStartToken++
	startToken := editor.autocompleteStartToken

	if debounce := editor.autocompleteDebounceDuration(force, explicitTab); debounce > 0 {
		editor.autocompleteBusy++
		editor.autocompleteDebounceTimer = time.AfterFunc(debounce, guarded(func() {
			editor.mu.Lock()
			editor.autocompleteDebounceTimer = nil
			if startToken == editor.autocompleteStartToken {
				editor.startAutocompleteRequest(startToken, force, explicitTab)
			}
			editor.autocompleteDone()
			editor.mu.Unlock()
		}))
		return
	}
	editor.startAutocompleteRequest(startToken, force, explicitTab)
}

func (editor *Editor) setAutocompleteTriggerCharacters(triggerCharacters []string) {
	next := append([]string(nil), defaultAutocompleteTriggerCharacters...)
	for _, character := range triggerCharacters {
		if runeLen(character) != 1 || isWhitespaceChar(character) || slices.Contains(next, character) {
			continue
		}
		next = append(next, character)
	}
	editor.autocompleteTriggerCharacters = next
}

func (editor *Editor) autocompleteDebounceDuration(force, explicitTab bool) time.Duration {
	if explicitTab || force {
		return 0
	}
	textBeforeCursor := runeSlice(editor.currentLine(), 0, editor.state.cursorCol)
	if matchesAutocompleteTrigger(textBeforeCursor, editor.autocompleteTriggerCharacters) {
		return attachmentAutocompleteDebounce
	}
	return 0
}

// startAutocompleteRequest runs the provider query off the input goroutine,
// mirroring upstream's chained async request task. Caller holds editor.mu.
func (editor *Editor) startAutocompleteRequest(startToken int, force, explicitTab bool) {
	editor.autocompleteBusy++
	go guarded(func() {
		editor.autocompleteRunMu.Lock()
		defer editor.autocompleteRunMu.Unlock()

		editor.mu.Lock()
		if startToken != editor.autocompleteStartToken || editor.autocompleteProvider == nil {
			editor.autocompleteDone()
			editor.mu.Unlock()
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		editor.autocompleteCancel = cancel
		editor.autocompleteRequestID++
		requestID := editor.autocompleteRequestID
		snapshotText := editor.getTextLocked()
		snapshotLine := editor.state.cursorLine
		snapshotCol := editor.state.cursorCol
		lines := append([]string(nil), editor.state.lines...)
		provider := editor.autocompleteProvider
		editor.mu.Unlock()

		suggestions := provider.GetSuggestions(ctx, lines, snapshotLine, snapshotCol, force)

		editor.mu.Lock()
		current := ctx.Err() == nil &&
			requestID == editor.autocompleteRequestID &&
			editor.getTextLocked() == snapshotText &&
			editor.state.cursorLine == snapshotLine &&
			editor.state.cursorCol == snapshotCol
		if !current {
			editor.autocompleteDone()
			editor.mu.Unlock()
			cancel()
			return
		}
		editor.autocompleteCancel = nil

		if suggestions == nil || len(suggestions.Items) == 0 {
			editor.cancelAutocomplete()
		} else if force && explicitTab && len(suggestions.Items) == 1 {
			editor.pushUndoSnapshot()
			editor.lastAction = ""
			if editor.applyFreshCompletion(provider, suggestions.Items[0], suggestions.Prefix) {
				editor.emitChange()
			}
		} else {
			state := "regular"
			if force {
				state = "force"
			}
			editor.applyAutocompleteSuggestions(suggestions, state)
		}
		editor.autocompleteDone()
		pending := editor.pending
		editor.pending = nil
		editor.mu.Unlock()
		cancel()
		for _, callback := range pending {
			callback()
		}
		editor.ui.RequestRender()
	})()
}

func (editor *Editor) applyAutocompleteSuggestions(suggestions *AutocompleteSuggestions, state string) {
	wasShowing := editor.popupOpenLocked()
	editor.autocompletePrefix = suggestions.Prefix
	editor.autocompleteList = editor.createAutocompleteList(suggestions.Prefix, suggestions.Items)
	if bestMatchIndex := getBestAutocompleteMatchIndex(suggestions.Items, suggestions.Prefix); bestMatchIndex >= 0 {
		editor.autocompleteList.SetSelectedIndex(bestMatchIndex)
	}
	editor.autocompleteState = state
	if !wasShowing {
		editor.syncMouseMotionSoon()
	}
}

// FlushAutocomplete blocks until no debounce timer or request is pending
// (the Go analog of upstream tests awaiting the request task).
func (editor *Editor) FlushAutocomplete() {
	editor.mu.Lock()
	for editor.autocompleteBusy > 0 {
		editor.autocompleteIdle.Wait()
	}
	editor.mu.Unlock()
}

// autocompleteDone decrements the busy counter; caller holds editor.mu.
func (editor *Editor) autocompleteDone() {
	editor.autocompleteBusy--
	if editor.autocompleteBusy == 0 {
		editor.autocompleteIdle.Broadcast()
	}
}

func (editor *Editor) cancelAutocompleteRequest() {
	editor.autocompleteStartToken++
	if editor.autocompleteDebounceTimer != nil {
		if editor.autocompleteDebounceTimer.Stop() {
			editor.autocompleteDone()
		}
		editor.autocompleteDebounceTimer = nil
	}
	if editor.autocompleteCancel != nil {
		editor.autocompleteCancel()
		editor.autocompleteCancel = nil
	}
}

func (editor *Editor) clearAutocompleteUI() {
	wasShowing := editor.popupOpenLocked()
	editor.autocompleteState = ""
	editor.autocompleteList = nil
	editor.autocompletePrefix = ""
	if wasShowing {
		editor.syncMouseMotionSoon()
	}
}

// syncMouseMotionSoon queues the TUI's motion-tracking resync for the popup
// open/close transition. It must run via pending, outside editor.mu: the
// focus machinery locks the editor while holding the TUI's focus mutex, so
// calling in with editor.mu held would invert that order.
func (editor *Editor) syncMouseMotionSoon() {
	editor.pending = append(editor.pending, editor.ui.SyncMouseMotion)
}

func (editor *Editor) cancelAutocomplete() {
	editor.cancelAutocompleteRequest()
	editor.clearAutocompleteUI()
}

// ConfirmAutocomplete applies the currently selected autocomplete suggestion.
// It returns "none" if no completion was applied, "applied" if inserted without
// submitting, or "submit" if a slash command name was completed, or the text was
// already whole, and should be submitted.
func (editor *Editor) ConfirmAutocomplete() string {
	editor.mu.Lock()
	result := editor.confirmAutocompleteLocked()
	pending := editor.pending
	editor.pending = nil
	editor.mu.Unlock()
	for _, fn := range pending {
		fn()
	}
	return result
}

func (editor *Editor) confirmAutocompleteLocked() string {
	if !editor.popupOpenLocked() {
		return "none"
	}
	beforeCursor := runeSlice(editor.currentLine(), 0, editor.state.cursorCol)
	submitSlash := strings.HasPrefix(editor.autocompletePrefix, "/") && editor.isInSlashCommandNameContext(beforeCursor)
	if !strings.HasSuffix(beforeCursor, editor.autocompletePrefix) {
		editor.cancelAutocomplete()
		return "none"
	}
	if editor.autocompleteProvider == nil {
		return "none"
	}
	item, ok := editor.autocompleteList.GetSelectedItem()
	if !ok {
		return "none"
	}
	editor.pushUndoSnapshot()
	editor.lastAction = ""
	typed := editor.getTextLocked()
	if !editor.applyCompletionResult(item) {
		return "rejected"
	}
	editor.cancelAutocomplete()
	// With nothing left to complete, the key is for the text itself.
	if submitSlash || editor.getTextLocked() == typed {
		return "submit"
	}
	editor.emitChange()
	return "applied"
}

func (editor *Editor) applySelectedCompletionLocked() bool {
	if !editor.popupOpenLocked() || editor.autocompleteProvider == nil {
		return false
	}
	item, ok := editor.autocompleteList.GetSelectedItem()
	if !ok {
		return false
	}
	editor.pushUndoSnapshot()
	editor.lastAction = ""
	if !editor.applyCompletionResult(item) {
		return false
	}
	editor.cancelAutocomplete()
	return true
}

func (editor *Editor) IsShowingAutocomplete() bool {
	editor.mu.Lock()
	defer editor.mu.Unlock()
	return editor.popupOpenLocked()
}

func (editor *Editor) updateAutocomplete() {
	if !editor.popupOpenLocked() || editor.autocompleteProvider == nil {
		return
	}
	editor.requestAutocomplete(editor.autocompleteState == "force", false)
}

func (editor *Editor) emitChange() {
	if editor.OnChange == nil {
		return
	}
	callback, text := editor.OnChange, editor.getTextLocked()
	editor.pending = append(editor.pending, func() { callback(text) })
}

func (editor *Editor) HasSelection() bool {
	editor.mu.Lock()
	defer editor.mu.Unlock()
	return editor.selection.moved
}

func (editor *Editor) selectionUnitBounds(point mousePoint) (mousePoint, mousePoint) {
	line := editor.line(point.row)
	start, end := 0, runeLen(line)
	if editor.selection.unit == 3 && point.row+1 < len(editor.state.lines) {
		return mousePoint{row: point.row}, mousePoint{row: point.row + 1}
	}
	if editor.selection.unit == 2 {
		start, end = wordBounds(line, point.column, editor.segment(line, segmentModeWord))
	}
	return mousePoint{row: point.row, column: start}, mousePoint{row: point.row, column: end}
}

func (editor *Editor) selectedText() string {
	if !editor.selection.moved {
		return ""
	}
	start, end := editor.selection.bounds()
	lines := append([]string(nil), editor.state.lines[start.row:end.row+1]...)
	lines[len(lines)-1] = runeSlice(lines[len(lines)-1], 0, end.column)
	lines[0] = runeSliceFrom(lines[0], start.column)
	return editor.expandPasteMarkers(strings.Join(lines, "\n"))
}

// The caller owns the undo snapshot and emits one change for the whole edit.
func (editor *Editor) deleteSelection() bool {
	if !editor.selection.moved {
		editor.selection = mouseSelection{}
		return false
	}
	start, end := editor.selection.bounds()
	editor.state.lines[start.row] = runeSlice(editor.line(start.row), 0, start.column) + runeSliceFrom(editor.line(end.row), end.column)
	editor.state.lines = append(editor.state.lines[:start.row+1], editor.state.lines[end.row+1:]...)
	editor.state.cursorLine = start.row
	editor.setCursorCol(start.column)
	editor.selection = mouseSelection{}
	return true
}

func (editor *Editor) handleSelectionKey(data string) bool {
	editor.selection.active = false
	key := ParseKey(data)
	if key == "super+a" {
		editor.selection = mouseSelection{anchor: mousePoint{}}
		editor.state.cursorLine = len(editor.state.lines) - 1
		editor.setCursorCol(runeLen(editor.currentLine()))
		editor.selection.focus = mousePoint{row: editor.state.cursorLine, column: editor.state.cursorCol}
		editor.selection.moved = editor.selection.anchor != editor.selection.focus
		return true
	}
	if editor.selection.moved {
		switch key {
		case "escape":
			editor.selection = mouseSelection{}
			return true
		case "ctrl+c", "super+c", "ctrl+x", "super+x":
			text := editor.selectedText()
			editor.pending = append(editor.pending, func() { editor.ui.copySelection(text) })
			if strings.HasSuffix(key, "+x") {
				editor.pushUndoSnapshot()
				editor.deleteSelection()
				editor.lastAction = ""
				editor.emitChange()
			}
			return true
		}
		kb := GetKeybindings()
		for _, action := range []string{"deleteCharBackward", "deleteCharForward", "deleteWordBackward", "deleteWordForward", "deleteToLineStart", "deleteToLineEnd"} {
			if kb.Matches(data, "tui.editor."+action) {
				editor.pushUndoSnapshot()
				editor.deleteSelection()
				editor.lastAction = ""
				editor.cancelAutocomplete()
				editor.emitChange()
				return true
			}
		}
	}
	shift := strings.Contains(key, "shift+")
	navigation := strings.Replace(key, "shift+", "", 1)
	if !shift && !editor.selection.moved && !strings.Contains(key, "super+") && key != "alt+up" && key != "alt+down" && key != "ctrl+up" && key != "ctrl+down" {
		return false
	}
	before := mousePoint{row: editor.state.cursorLine, column: editor.state.cursorCol}
	if !shift && editor.selection.moved && (navigation == "left" || navigation == "right") {
		start, end := editor.selection.bounds()
		if navigation == "left" {
			editor.state.cursorLine = start.row
			editor.setCursorCol(start.column)
		} else {
			editor.state.cursorLine = end.row
			editor.setCursorCol(end.column)
		}
	} else {
		switch navigation {
		case "left":
			editor.moveCursor(0, -1)
		case "right":
			editor.moveCursor(0, 1)
		case "up":
			editor.moveCursor(-1, 0)
		case "down":
			editor.moveCursor(1, 0)
		case "alt+left", "ctrl+left":
			editor.moveWordBackwards()
		case "alt+right", "ctrl+right":
			editor.moveWordForwards()
		case "home":
			editor.moveToLineStart()
		case "end":
			editor.moveToLineEnd()
		case "super+left", "super+right":
			lines := editor.buildVisualLineMap(editor.lastWidth)
			line := lines[editor.findCurrentVisualLine(lines)]
			column := line.startCol
			if navigation == "super+right" {
				column += line.length
			}
			editor.setCursorCol(runeIndexFromUTF16(editor.currentLine(), column))
		case "super+up", "ctrl+home":
			editor.state.cursorLine = 0
			editor.setCursorCol(0)
		case "super+down", "ctrl+end":
			editor.state.cursorLine = len(editor.state.lines) - 1
			editor.setCursorCol(runeLen(editor.currentLine()))
		case "alt+up", "ctrl+up":
			if editor.state.cursorCol == 0 && editor.state.cursorLine > 0 {
				editor.state.cursorLine--
			}
			editor.setCursorCol(0)
		case "alt+down", "ctrl+down":
			if editor.state.cursorCol == runeLen(editor.currentLine()) && editor.state.cursorLine < len(editor.state.lines)-1 {
				editor.state.cursorLine++
			}
			editor.setCursorCol(runeLen(editor.currentLine()))
		case "pageUp":
			editor.pageScroll(-1)
		case "pageDown":
			editor.pageScroll(1)
		default:
			return false
		}
	}
	editor.cancelAutocomplete()
	editor.lastAction = ""
	if shift {
		if !editor.selection.moved {
			editor.selection.anchor = before
		}
		editor.selection.focus = mousePoint{row: editor.state.cursorLine, column: editor.state.cursorCol}
		editor.selection.moved = editor.selection.anchor != editor.selection.focus
	} else {
		editor.selection = mouseSelection{}
	}
	return true
}
