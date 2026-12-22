package tui

import (
	"bytes"
	"regexp"
	"strings"
	"sync"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

type DefaultTextStyle struct {
	Color         StyleFunc
	Background    StyleFunc
	Bold          bool
	Italic        bool
	Strikethrough bool
	Underline     bool
}

type MarkdownTheme struct {
	Heading         StyleFunc
	Link            StyleFunc
	LinkURL         StyleFunc
	Code            StyleFunc
	CodeBlock       StyleFunc
	CodeBlockBorder StyleFunc
	Quote           StyleFunc
	QuoteBorder     StyleFunc
	HorizontalRule  StyleFunc
	// TableRule draws a table open, with one hairline under its header; without it every cell is boxed.
	TableRule       StyleFunc
	ListBullet      StyleFunc
	Bold            StyleFunc
	Italic          StyleFunc
	Strikethrough   StyleFunc
	Underline       StyleFunc
	HighlightCode   func(code, language string) []string
	CodeBlockIndent string
	// CodeBlockBackground paints code blocks as a panel; without it they
	// render on the page background.
	CodeBlockBackground StyleFunc
}

type MarkdownOptions struct {
	PreserveOrderedListMarkers bool
	PreserveBackslashEscapes   bool
	Hyperlinks                 bool
	// Transform rewrites the markdown before parsing, given the content width
	// available after horizontal padding (upstream markdown.ts options.transform).
	Transform func(markdown string, availableWidth int) string
}

type inlineStyleContext struct {
	apply  StyleFunc
	prefix string
}

type Markdown struct {
	mu           sync.Mutex
	text         string
	paddingX     int
	paddingY     int
	theme        MarkdownTheme
	defaultStyle *DefaultTextStyle
	options      MarkdownOptions

	cachedText  string
	cachedWidth int
	cachedLines []string
	cached      bool
}

func NewMarkdown(text string, paddingX, paddingY int, theme MarkdownTheme, defaultStyle *DefaultTextStyle, options *MarkdownOptions) *Markdown {
	markdown := &Markdown{text: text, paddingX: max(0, paddingX), paddingY: max(0, paddingY), theme: normalizeMarkdownTheme(theme), defaultStyle: defaultStyle}
	if options != nil {
		markdown.options = *options
	}
	return markdown
}

func (markdown *Markdown) SetText(value string) {
	markdown.mu.Lock()
	defer markdown.mu.Unlock()
	markdown.text = value
	markdown.cached = false
	markdown.cachedLines = nil
}

func (markdown *Markdown) Invalidate() {
	markdown.mu.Lock()
	defer markdown.mu.Unlock()
	markdown.cached = false
	markdown.cachedLines = nil
}

func (markdown *Markdown) Render(width int) []string {
	markdown.mu.Lock()
	defer markdown.mu.Unlock()
	if markdown.cached && markdown.cachedText == markdown.text && markdown.cachedWidth == width {
		return markdown.cachedLines
	}

	// Transform runs before the empty check and tab normalization, matching
	// upstream markdown.ts render ordering.
	contentWidth := max(1, width-markdown.paddingX*2)
	source := markdown.text
	if markdown.options.Transform != nil {
		source = markdown.options.Transform(source, contentWidth)
	}
	if strings.TrimSpace(source) == "" {
		markdown.cache(width, []string{})
		return markdown.cachedLines
	}
	source = strings.ReplaceAll(source, "\t", "   ")
	if markdown.options.PreserveBackslashEscapes {
		source = protectBackslashEscapes(source)
	}
	contents := []byte(source)
	root := markdownParser.Parser().Parse(text.NewReader(contents))
	rendered := markdown.renderBlocks(root, contents, contentWidth, nil)

	wrapped := make([]string, 0, len(rendered))
	for _, line := range rendered {
		wrapped = append(wrapped, wrapTextWithANSI(line, contentWidth, true)...)
	}

	left, right := strings.Repeat(" ", markdown.paddingX), strings.Repeat(" ", markdown.paddingX)
	lines := make([]string, 0, len(wrapped)+markdown.paddingY*2)
	empty := strings.Repeat(" ", max(0, width))
	for range max(0, markdown.paddingY) {
		lines = append(lines, ApplyBackgroundToLine(empty, width, markdown.background()))
	}
	for _, line := range wrapped {
		line = restoreBackslashEscapes(left + line + right)
		lines = append(lines, ApplyBackgroundToLine(line, width, markdown.background()))
	}
	for range max(0, markdown.paddingY) {
		lines = append(lines, ApplyBackgroundToLine(empty, width, markdown.background()))
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	markdown.cache(width, lines)
	return markdown.cachedLines
}

func (markdown *Markdown) cache(width int, lines []string) {
	markdown.cachedText, markdown.cachedWidth = markdown.text, width
	markdown.cachedLines, markdown.cached = lines, true
}

func (markdown *Markdown) background() StyleFunc {
	if markdown.defaultStyle == nil {
		return nil
	}
	return markdown.defaultStyle.Background
}

// ponytail: goldmark keeps parse state per call, so one parser is safe to share.
var markdownParser = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Linkify, extension.TaskList), goldmark.WithParserOptions(
	parser.WithInlineParsers(util.Prioritized(strictStrikethroughParser{}, 500), util.Prioritized(cjkEmphasisParser{}, 499)),
))

// cjkEmphasisParser is goldmark's emphasis parser with markdown-cjk-friendly's flanking rule: a CJK
// letter beside a delimiter run counts as punctuation does, so 这是**「重要」**内容 is bold (pi 1.4.0).
type cjkEmphasisParser struct{}

func (cjkEmphasisParser) Trigger() []byte { return []byte{'*', '_'} }
func (cjkEmphasisParser) Parse(_ ast.Node, reader text.Reader, context parser.Context) ast.Node {
	before := reader.PrecendingCharacter()
	line, segment := reader.PeekLine()
	length := 1
	for length < len(line) && line[length] == line[0] {
		length++
	}
	after := ' '
	if length < len(line) {
		after = util.ToRune(line, length)
	}
	cjk := func(r rune) bool {
		return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Bopomofo)
	}
	beforeSpace, afterSpace, beforePunct, afterPunct := util.IsSpaceRune(before), util.IsSpaceRune(after), util.IsPunctRune(before), util.IsPunctRune(after)
	left := !afterSpace && (!afterPunct || beforeSpace || beforePunct || cjk(before))
	right := !beforeSpace && (!beforePunct || afterSpace || afterPunct || cjk(after))
	canOpen, canClose := left, right
	if line[0] == '_' {
		canOpen, canClose = left && (!right || beforePunct || cjk(before)), right && (!left || afterPunct || cjk(after))
	}
	delimiter := parser.NewDelimiter(canOpen, canClose, length, line[0], cjkEmphasisProcessor{})
	delimiter.Segment = segment.WithStop(segment.Start + length)
	reader.Advance(length)
	context.PushDelimiter(delimiter)
	return delimiter
}

type cjkEmphasisProcessor struct{}

func (cjkEmphasisProcessor) IsDelimiter(value byte) bool { return value == '*' || value == '_' }
func (cjkEmphasisProcessor) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	return opener.Char == closer.Char
}
func (cjkEmphasisProcessor) OnMatch(consumes int) ast.Node { return ast.NewEmphasis(consumes) }

type strictStrikethroughProcessor struct{}

func (strictStrikethroughProcessor) IsDelimiter(value byte) bool { return value == '~' }
func (strictStrikethroughProcessor) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	return opener.Char == closer.Char
}
func (strictStrikethroughProcessor) OnMatch(int) ast.Node { return extast.NewStrikethrough() }

type strictStrikethroughParser struct{}

func (strictStrikethroughParser) Trigger() []byte { return []byte{'~'} }
func (strictStrikethroughParser) Parse(_ ast.Node, reader text.Reader, context parser.Context) ast.Node {
	before := reader.PrecendingCharacter()
	line, segment := reader.PeekLine()
	delimiter := parser.ScanDelimiter(line, before, 2, strictStrikethroughProcessor{})
	if delimiter == nil || delimiter.OriginalLength != 2 || before == '~' {
		return nil
	}
	delimiter.Segment = segment.WithStop(segment.Start + 2)
	reader.Advance(2)
	context.PushDelimiter(delimiter)
	return delimiter
}
func (strictStrikethroughParser) CloseBlock(ast.Node, parser.Context) {}

const escapeSentinel = "\ue000"

var escapablePunctuation = regexp.MustCompile(`\\([!"#$%&'()*+,\-./:;<=>?@\[\\\]^_` + "`" + `{|}~])`)

func protectBackslashEscapes(value string) string {
	return escapablePunctuation.ReplaceAllString(value, escapeSentinel+`$1`)
}

func restoreBackslashEscapes(value string) string {
	return strings.ReplaceAll(value, escapeSentinel, `\`)
}

func normalizeMarkdownTheme(theme MarkdownTheme) MarkdownTheme {
	identity := func(value string) string { return value }
	for _, target := range []*StyleFunc{
		&theme.Heading, &theme.Link, &theme.LinkURL, &theme.Code, &theme.CodeBlock,
		&theme.CodeBlockBorder, &theme.Quote, &theme.QuoteBorder, &theme.HorizontalRule,
		&theme.ListBullet, &theme.Bold, &theme.Italic, &theme.Strikethrough, &theme.Underline, &theme.CodeBlockBackground,
	} {
		if *target == nil {
			*target = identity
		}
	}
	if theme.CodeBlockIndent == "" {
		theme.CodeBlockIndent = "  "
	}
	return theme
}

func (markdown *Markdown) applyDefaultStyle(value string) string {
	if markdown.defaultStyle == nil {
		return value
	}
	styled := value
	if markdown.defaultStyle.Color != nil {
		styled = markdown.defaultStyle.Color(styled)
	}
	if markdown.defaultStyle.Bold {
		styled = markdown.theme.Bold(styled)
	}
	if markdown.defaultStyle.Italic {
		styled = markdown.theme.Italic(styled)
	}
	if markdown.defaultStyle.Strikethrough {
		styled = markdown.theme.Strikethrough(styled)
	}
	if markdown.defaultStyle.Underline {
		styled = markdown.theme.Underline(styled)
	}
	return styled
}

func stylePrefix(style StyleFunc) string {
	const sentinel = "\x00"
	styled := style(sentinel)
	if index := strings.Index(styled, sentinel); index >= 0 {
		return styled[:index]
	}
	return ""
}

func (markdown *Markdown) defaultInlineContext() inlineStyleContext {
	return inlineStyleContext{apply: markdown.applyDefaultStyle, prefix: stylePrefix(markdown.applyDefaultStyle)}
}

func (markdown *Markdown) renderBlocks(parent ast.Node, source []byte, width int, style *inlineStyleContext) []string {
	lines := make([]string, 0)
	var previous ast.Node
	for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
		if isHTMLComment(node, source) {
			continue
		}
		if len(lines) > 0 && lines[len(lines)-1] != "" && (node.HasBlankPreviousLines() || blankLineBetween(previous, node, source)) {
			lines = append(lines, "")
		}
		next := node.NextSibling()
		for next != nil && isHTMLComment(next, source) {
			next = next.NextSibling()
		}
		lines = append(lines, markdown.renderBlock(node, source, width, next, style)...)
		previous = node
	}
	return lines
}

func (markdown *Markdown) renderBlock(node ast.Node, source []byte, width int, next ast.Node, style *inlineStyleContext) []string {
	spacing := func(lines []string, exceptList bool) []string {
		if next != nil && (!exceptList || next.Kind() != ast.KindList) {
			return append(lines, "")
		}
		return lines
	}
	switch typed := node.(type) {
	case *ast.Heading:
		styleHeading := func(value string) string {
			if typed.Level == 1 {
				return markdown.theme.Heading(markdown.theme.Bold(markdown.theme.Underline(value)))
			}
			return markdown.theme.Heading(markdown.theme.Bold(value))
		}
		context := inlineStyleContext{apply: styleHeading, prefix: stylePrefix(styleHeading)}
		value := markdown.renderInlineChildren(typed, source, context)
		if typed.Level >= 3 {
			value = styleHeading(strings.Repeat("#", typed.Level)+" ") + value
		}
		return spacing([]string{value}, false)
	case *ast.Paragraph, *ast.TextBlock:
		context := markdown.resolveInlineContext(style)
		return spacing([]string{markdown.renderInlineChildren(node, source, context)}, true)
	case *ast.FencedCodeBlock:
		return spacing(markdown.renderFencedCodeBlock(typed, source, width), false)
	case *ast.CodeBlock:
		return spacing(markdown.renderCodeBlock(blockText(typed, source), "", width), false)
	case *ast.List:
		return markdown.renderList(typed, source, 0, width, style)
	case *extast.Table:
		return spacing(markdown.renderTable(typed, source, width, style), false)
	case *ast.Blockquote:
		return spacing(markdown.renderBlockquote(typed, source, width), false)
	case *ast.ThematicBreak:
		return spacing([]string{markdown.theme.HorizontalRule(strings.Repeat("─", min(width, 80)))}, false)
	case *ast.HTMLBlock:
		// Inside a quote it takes the quote's style.
		return []string{markdown.resolveInlineContext(style).apply(strings.TrimSpace(htmlComment.ReplaceAllString(htmlBlockText(typed, source), "")))}
	default:
		if node.Type() == ast.TypeInline {
			return []string{markdown.renderInline(node, source, markdown.resolveInlineContext(style))}
		}
		return markdown.renderBlocks(node, source, width, style)
	}
}

var blankLinePattern = regexp.MustCompile(`\n[ \t>]*\n`)

func blankLineBetween(previous, next ast.Node, source []byte) bool {
	if previous == nil || next == nil {
		return false
	}
	end, start := blockBoundary(previous, false), blockBoundary(next, true)
	if end < 0 || start < end || start > len(source) {
		return false
	}
	return blankLinePattern.Match(source[end:start])
}

func blockBoundary(node ast.Node, start bool) int {
	value := -1
	if node.Type() == ast.TypeBlock && node.Lines().Len() > 0 {
		if start {
			value = node.Lines().At(0).Start
		} else {
			value = node.Lines().At(node.Lines().Len() - 1).Stop
		}
	}
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		candidate := blockBoundary(child, start)
		if candidate < 0 {
			continue
		}
		if value < 0 || (start && candidate < value) || (!start && candidate > value) {
			value = candidate
		}
	}
	return value
}

func blockText(node ast.Node, source []byte) []byte {
	var result bytes.Buffer
	lines := node.Lines()
	for index := 0; index < lines.Len(); index++ {
		segment := lines.At(index)
		result.Write(segment.Value(source))
	}
	return bytes.TrimSuffix(result.Bytes(), []byte("\n"))
}

// An unclosed comment runs to the end of its HTML block, as in CommonMark, so a streamed comment stays hidden.
var htmlComment = regexp.MustCompile(`(?s)<!--.*?(?:-->|$)`)

// isHTMLComment reports an HTML block holding only comments, which renders no line (pi #11710).
func isHTMLComment(node ast.Node, source []byte) bool {
	block, ok := node.(*ast.HTMLBlock)
	return ok && strings.TrimSpace(htmlComment.ReplaceAllString(htmlBlockText(block, source), "")) == ""
}

func htmlBlockText(block *ast.HTMLBlock, source []byte) string {
	var result bytes.Buffer
	result.Write(blockText(block, source))
	if block.HasClosure() {
		closure := block.ClosureLine
		result.Write(closure.Value(source))
	}
	return result.String()
}

// renderCodeBlock draws a code block as a panel: the language as a dim label
// on its top padding row, then the code, wrapped inside the panel so copying
// rejoins long lines.
func (markdown *Markdown) renderCodeBlock(code []byte, language string, width int) []string {
	value := strings.TrimSuffix(string(code), "\n")
	var codeLines []string
	if markdown.theme.HighlightCode != nil {
		codeLines = markdown.theme.HighlightCode(value, language)
	} else {
		for _, line := range strings.Split(value, "\n") {
			codeLines = append(codeLines, markdown.theme.CodeBlock(line))
		}
	}
	indent := markdown.theme.CodeBlockIndent
	inner := max(1, width-2*VisibleWidth(indent))
	panel := func(line string) string {
		return ApplyBackgroundToLine(line, width, markdown.theme.CodeBlockBackground)
	}
	label := ""
	if language != "" {
		label = indent + markdown.theme.CodeBlockBorder(language)
	}
	lines := []string{panel(label)}
	for _, line := range codeLines {
		for _, row := range wrapTextWithANSI(line, inner, true) {
			lines = append(lines, panel(indent+row))
		}
	}
	return append(lines, panel(""))
}

func (markdown *Markdown) renderFencedCodeBlock(block *ast.FencedCodeBlock, source []byte, width int) []string {
	value := strings.TrimSuffix(string(blockText(block, source)), "\n")
	marker, size := fencedMarker(block, source)
	parts := strings.Split(value, "\n")
	if len(parts) > 0 {
		last := parts[len(parts)-1]
		if len(last) > 0 && len(last) < size && strings.Trim(last, string(marker)) == "" && !hasClosingFence(block, source, marker, size) {
			parts = parts[:len(parts)-1]
			value = strings.Join(parts, "\n")
		}
	}
	return markdown.renderCodeBlock([]byte(value), string(block.Language(source)), width)
}

func hasClosingFence(block *ast.FencedCodeBlock, source []byte, marker byte, size int) bool {
	lines := block.Lines()
	if lines.Len() == 0 {
		return false
	}
	position := lines.At(lines.Len() - 1).Stop
	for position < len(source) && (source[position] == '\n' || source[position] == '\r') {
		position++
	}
	for position < len(source) && source[position] == ' ' {
		position++
	}
	count := 0
	for position+count < len(source) && source[position+count] == marker {
		count++
	}
	return count >= size
}

func fencedMarker(block *ast.FencedCodeBlock, source []byte) (byte, int) {
	position := 0
	if block.Info != nil {
		position = block.Info.Segment.Start
	} else if block.Lines().Len() > 0 {
		position = block.Lines().At(0).Start
	}
	lineStart := position
	for lineStart > 0 && source[lineStart-1] != '\n' {
		lineStart--
	}
	if lineStart == position && lineStart > 0 {
		lineStart--
		for lineStart > 0 && source[lineStart-1] != '\n' {
			lineStart--
		}
	}
	lineEnd := lineStart
	for lineEnd < len(source) && source[lineEnd] != '\n' {
		lineEnd++
	}
	line := strings.TrimLeft(string(source[lineStart:lineEnd]), " ")
	if line == "" || (line[0] != '`' && line[0] != '~') {
		return '`', 3
	}
	marker := line[0]
	size := 0
	for size < len(line) && line[size] == marker {
		size++
	}
	return marker, max(3, size)
}

func (markdown *Markdown) resolveInlineContext(context *inlineStyleContext) inlineStyleContext {
	if context != nil {
		return *context
	}
	return markdown.defaultInlineContext()
}
