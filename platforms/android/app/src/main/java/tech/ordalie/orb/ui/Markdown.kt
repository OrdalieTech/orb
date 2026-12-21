package tech.ordalie.orb.ui

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.widget.Toast
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.*
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.*
import tech.ordalie.orb.core.*

/** Trims leading/trailing whitespace and blank lines for clean code block copying. */
fun cleanCodeCopy(text: String): String = text.trim()

private val LINE_COL_SUFFIX = Regex(""":\d+(?::\d+)?$""")
private val FILE_EXT_RE = Regex("""^[A-Za-z0-9_.-]+\.[A-Za-z][A-Za-z0-9]{0,7}$""")
private val PATH_CHARS_RE = Regex("""^[~./A-Za-z0-9_@+-][A-Za-z0-9_./@+-]*$""")

/**
 * Recognizes a likely file path inside an inline code span (e.g. `platforms/desktop/chat.go`,
 * `notes/todo.md`, `foo.kt:42`, `/abs/path`, `~/file`), returning the clean path without any
 * `:line[:col]` suffix, or null for URLs, commands, flags, or plain identifiers.
 */
fun detectFilePath(raw: String): String? {
    val trimmed = raw.trim()
    if (trimmed.isEmpty() || trimmed.any(Char::isWhitespace)) return null
    val lower = trimmed.lowercase()
    if (lower.startsWith("http://") || lower.startsWith("https://") || lower.startsWith("mailto:") || trimmed.contains("://")) return null
    if (trimmed.startsWith("-")) return null
    val clean = trimmed.replace(LINE_COL_SUFFIX, "")
    if (clean.isEmpty() || clean.endsWith("/")) return null
    if (!PATH_CHARS_RE.matches(clean)) return null
    return when {
        clean.startsWith("/") -> if (clean.length > 1 && clean.count { it == '/' } >= 1) clean else null
        clean.startsWith("~/") -> if (clean.length > 2) clean else null
        clean.startsWith("./") || clean.startsWith("../") -> if (clean.substringAfterLast('/').isNotEmpty()) clean else null
        clean.contains('/') -> {
            val parts = clean.split('/')
            if (parts.size >= 2 && parts.all { it.isNotEmpty() }) clean else null
        }
        else -> {
            if (!FILE_EXT_RE.matches(clean)) return null
            val base = clean.substringBeforeLast('.')
            if (base.isEmpty() || base.all { it.isDigit() } || (base.startsWith("v") && base.drop(1).all { it.isDigit() || it == '.' })) null
            else clean
        }
    }
}

/** Opens an http(s) or mailto link in the system handler, with a quiet fallback toast if none exists. */
fun openExternalLink(context: Context, url: String) {
    val trimmed = url.trim()
    val lower = trimmed.lowercase()
    if (!lower.startsWith("http://") && !lower.startsWith("https://") && !lower.startsWith("mailto:")) return
    val intent = Intent(Intent.ACTION_VIEW, Uri.parse(trimmed)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    if (runCatching { context.startActivity(intent) }.isFailure) {
        runCatching { Toast.makeText(context, "Could not open link", Toast.LENGTH_SHORT).show() }
    }
}

/** Styled runs as text: bold, italic, code on a raised ground, struck, clickable links and file paths underlined. */
fun spans(
    spans: List<Span>,
    code: Color,
    codeBg: Color,
    onLink: ((String) -> Unit)? = null,
    onFile: ((String) -> Unit)? = null,
): AnnotatedString = buildAnnotatedString {
    spans.forEach { s ->
        val detectedFile = if (s.code && s.href.isEmpty() && onFile != null) detectFilePath(s.text) else null
        // Inline code is set in Term Curly; its recessed chip is drawn under it by [Prose].
        if (s.code) pushStringAnnotation(CODE_CHIP, "")
        val style = SpanStyle(
            fontWeight = if (s.bold) Strong else null,
            fontStyle = if (s.italic) FontStyle.Italic else null,
            fontFamily = if (s.code) Mono else null,
            fontSize = if (s.code) 0.86.em else TextUnit.Unspecified,
            // Inline code keeps Term Curly's own spacing, inside prose set tighter ([Tight]).
            letterSpacing = if (s.code) 0.sp else TextUnit.Unspecified,
            color = if (s.code) code else Color.Unspecified,
            textDecoration = when {
                s.strike -> TextDecoration.LineThrough
                s.href.isNotEmpty() || detectedFile != null -> TextDecoration.Underline
                else -> null
            },
        )
        when {
            s.href.isNotEmpty() -> {
                withLink(
                    LinkAnnotation.Url(
                        url = s.href,
                        styles = TextLinkStyles(style = style),
                        linkInteractionListener = onLink?.let { fn -> LinkInteractionListener { fn(s.href) } },
                    ),
                ) { append(s.text) }
            }
            detectedFile != null -> {
                withLink(
                    LinkAnnotation.Clickable(
                        tag = "file",
                        styles = TextLinkStyles(style = style),
                        linkInteractionListener = LinkInteractionListener { onFile?.invoke(detectedFile) },
                    ),
                ) { append(s.text) }
            }
            else -> withStyle(style) { append(s.text) }
        }
        if (s.code) pop()
    }
}

private const val CODE_CHIP = "code"

/** The fill inline code sits on where text is drawn; inside a bubble, the next step from its tint. */
val LocalCodeChip = compositionLocalOf<Color?> { null }

/**
 * Text with inline code: each code run gets a chip ([LocalCodeChip], else `recessed`), radius 4,
 * about its glyphs rather than the whole line's height, wrapping with the run across lines.
 */
@Composable
fun Prose(text: AnnotatedString, modifier: Modifier = Modifier, style: TextStyle) {
    val chip = LocalCodeChip.current ?: p.recessed
    val chips = remember(text) { text.getStringAnnotations(CODE_CHIP, 0, text.length) }
    var layout by remember { mutableStateOf<TextLayoutResult?>(null) }
    BasicText(text, modifier.drawBehind {
        val l = layout ?: return@drawBehind
        val em = style.fontSize.toPx() * 0.86f
        chips.forEach { a ->
            var start = a.start
            while (start < a.end) {
                val line = l.getLineForOffset(start)
                val end = minOf(a.end, l.getLineEnd(line, visibleEnd = true))
                if (end <= start) break
                val x0 = l.getBoundingBox(start).left
                val x1 = l.getBoundingBox(end - 1).right
                val base = l.getLineBaseline(line)
                drawRoundRect(chip, Offset(x0 - 4.dp.toPx(), base - em * 0.98f), androidx.compose.ui.geometry.Size(x1 - x0 + 8.dp.toPx(), em * 1.34f), CornerRadius(4.dp.toPx()))
                start = if (line + 1 < l.lineCount) l.getLineStart(line + 1) else break
            }
        }
    }, style, onTextLayout = { layout = it })
}

/** How a conversation's markdown reaches its images' files: [ref] names one in the picture cache, [read] fetches it as base64, both by the src the block gives. */
class Figures(val ref: (src: String) -> String, val read: suspend (src: String) -> String?)

/** How much tighter the assistant's prose reads than Orb Sans as built (DESIGN.md, "Type"); its inline code stays at 0. */
val Tight = (-0.017).em

/** One block of what Orb wrote, parsed by the view: a paragraph, heading, list item, quote, code, drawing, table, image or rule. */
@Composable
fun Markdown(b: Block, size: Float = SIZE, ink: Color = p.fg, onFile: ((String) -> Unit)? = null, figures: Figures? = null) {
    val ctx = LocalContext.current
    val openLink: (String) -> Unit = remember(ctx) { { url -> openExternalLink(ctx, url) } }
    val body = type(size.sp, ink).copy(lineHeight = 1.65.em, letterSpacing = Tight)
    val indent = Modifier.padding(start = (b.depth * 18).dp)
    when (b.type) {
        "p" -> Prose(spans(b.spans, p.fg, p.recessed, openLink, onFile), indent, body)
        "h" -> BasicText(spans(b.spans, p.fg, p.recessed, openLink, onFile), indent.padding(top = 4.dp), type(if (b.level <= 2) (size + 1.5f).sp else size.sp, ink, Strong).copy(letterSpacing = Tight))
        "li" -> Row(indent) {
            DisableSelection { T(b.mark, Modifier.width(if (b.mark == "·") (size + 1).dp else (size * 1.8f).dp), size = size.sp, color = p.faint) }
            Prose(spans(b.spans, p.fg, p.recessed, openLink, onFile), Modifier.weight(1f), body)
        }
        // A quote holds blocks of its own, set in from the text and muted: no bar beside it.
        "quote" -> Column(indent.padding(start = 14.dp), verticalArrangement = Arrangement.spacedBy((size * 0.6f).dp)) {
            b.blocks.forEach { Markdown(it, size, p.mute, onFile, figures) }
        }
        "code", "art" -> Code(b, indent)
        "table" -> Grid(b.rows, size, indent, onFile)
        "image" -> Figure(b, indent, figures, onFile)
        "rule" -> Spacer(Modifier.height(4.dp))
    }
}

/**
 * An image Orb's markdown shows, with its alt (or its file's name) under it, as the web app shows
 * one. A file is read through the conversation's device and opens on a tap; a web address is not
 * fetched, and its caption is the link.
 */
@Composable
private fun Figure(b: Block, modifier: Modifier, figures: Figures?, onFile: ((String) -> Unit)?) {
    val ctx = LocalContext.current
    val web = b.src.startsWith("http://", ignoreCase = true) || b.src.startsWith("https://", ignoreCase = true)
    val label = b.text.ifEmpty { b.src.trimEnd('/').substringAfterLast('/').ifEmpty { b.src } }
    val open: (() -> Unit)? = when {
        web -> { { openExternalLink(ctx, b.src) } }
        onFile != null -> { { onFile(b.src) } }
        else -> null
    }
    val tap = if (open != null) Modifier.press(onClick = open) else Modifier
    Column(modifier, verticalArrangement = Arrangement.spacedBy(6.dp)) {
        if (!web && figures != null && b.src.isNotEmpty()) {
            Picture(figures.ref(b.src), 1024, { figures.read(b.src) }, Modifier.heightIn(max = 440.dp).clip(Pane).then(tap).semantics { contentDescription = label })
        }
        BasicText(label, tap, type(Size.Caption, p.meta).copy(textDecoration = if (web) TextDecoration.Underline else null), maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/** Code on its own ground, radius 4, its language and copy above it, coloured as the desktop colours it.
 *  It wraps, so a long line reads without sideways scrolling (a swipe to the right over it goes
 *  back), and a line that wraps goes on under its own indent; a drawing scrolls, its lines flush. */
@Composable
private fun Code(b: Block, modifier: Modifier) {
    val ctx = LocalContext.current
    Column(modifier.fillMaxWidth().clip(Pane).background(p.code)) {
        DisableSelection {
            Row(Modifier.fillMaxWidth().height(34.dp).padding(start = 14.dp, end = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                T(b.lang, Modifier.weight(1f), size = Size.Caption, color = p.meta, lines = 1, mono = true)
                T("copy", Modifier.clip(Pane).press { ctx.copy(cleanCodeCopy(b.text)) }.padding(horizontal = 10.dp, vertical = 8.dp), size = Size.Caption, color = p.meta)
            }
        }
        val style = mono(Size.Code, p.fg).copy(lineHeight = 1.6.em)
        val pal = p
        val text = remember(b.text, b.lang, pal) { highlight(b.text.replace("\t", "    "), b.lang, pal) }
        BoxWithConstraints(Modifier.padding(start = 14.dp, end = 14.dp, bottom = 13.dp)) {
            if (b.type == "art") Box(Modifier.horizontalScroll(rememberScrollState())) { BasicText(b.text, style = style.copy(lineHeight = 1.1.em, letterSpacing = 0.sp), softWrap = false) }
            else {
                val measurer = rememberTextMeasurer()
                val cell = remember(style) { measurer.measure("0".repeat(20), style).size.width / 20f }
                val cols = (constraints.maxWidth / cell).toInt().coerceAtLeast(20)
                BasicText(remember(text, cols) { hang(text, cols) }, style = style, softWrap = false)
            }
        }
    }
}

/**
 * Code wrapped at [cols] columns (the face is monospaced), each continuation set two columns in
 * from its line's own indent; it breaks after a space when one is near enough, else mid-word.
 */
fun hang(code: AnnotatedString, cols: Int): AnnotatedString = buildAnnotatedString {
    var at = 0
    val lines = code.text.split('\n')
    lines.forEachIndexed { n, line ->
        val start = at
        at += line.length + 1
        if (n > 0) append('\n')
        if (line.length <= cols) { append(code.subSequence(start, start + line.length)); return@forEachIndexed }
        val hangAt = minOf(line.takeWhile { it == ' ' }.length + 2, cols / 2)
        var from = 0
        var room = cols
        while (line.length - from > room) {
            var cut = from + room
            val space = line.lastIndexOf(' ', cut - 1)
            if (space > from + room / 3 && line.substring(from, space).isNotBlank()) cut = space + 1
            append(code.subSequence(start + from, start + cut))
            append('\n'); append(" ".repeat(hangAt))
            from = cut
            room = cols - hangAt
        }
        append(code.subSequence(start + from, start + line.length))
    }
}

private val KEYWORDS = setOf(
    "func", "for", "if", "else", "return", "true", "false", "nil", "var", "val", "let", "const", "fun", "def", "class", "struct", "type", "interface",
    "import", "package", "from", "in", "range", "go", "defer", "select", "switch", "case", "break", "continue", "while", "do", "new", "this", "self",
    "null", "None", "True", "False", "async", "await", "public", "private", "static", "int", "int64", "int32", "uint64", "bool", "string", "float64",
    "byte", "error", "void", "match", "when", "object", "impl", "pub", "fn", "mut", "use", "mod", "enum", "trait", "where", "as", "is", "not", "and",
    "or", "with", "try", "catch", "finally", "throw", "export", "default", "yield", "lambda", "map", "chan", "override", "suspend", "data",
)
private val HASH_COMMENTS = setOf("py", "python", "sh", "bash", "shell", "zsh", "yaml", "yml", "toml", "rb", "ruby", "r", "makefile", "dockerfile", "conf", "ini")
private val PLAIN = setOf("", "text", "txt", "plain", "console", "output", "log", "art")
private val CODE_TOKEN = Regex("""//[^\n]*|#[^\n]*|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|`[^`]*`|\b[A-Za-z_][A-Za-z0-9_]*\b""")

/** Keywords, strings, comments and called names in the palette's code colours; a diff by its signs. */
fun highlight(code: String, lang: String, pal: Palette): AnnotatedString = buildAnnotatedString {
    append(code)
    val l = lang.lowercase()
    if (l == "diff") {
        var at = 0
        code.split('\n').forEach { line ->
            val ink = when { line.startsWith("+") -> pal.plus; line.startsWith("-") -> pal.minus; line.startsWith("@@") -> pal.faint; else -> null }
            if (ink != null) addStyle(SpanStyle(color = ink), at, at + line.length)
            at += line.length + 1
        }
        return@buildAnnotatedString
    }
    if (l in PLAIN) return@buildAnnotatedString
    CODE_TOKEN.findAll(code).forEach { m ->
        val v = m.value
        val ink = when {
            v.startsWith("//") -> pal.faint
            v.startsWith("#") -> if (l in HASH_COMMENTS) pal.faint else null
            v.startsWith("\"") || v.startsWith("'") || v.startsWith("`") -> pal.str
            v in KEYWORDS -> pal.kw
            code.getOrNull(m.range.last + 1) == '(' -> pal.fn
            else -> null
        }
        if (ink != null) addStyle(SpanStyle(color = ink), m.range.first, m.range.last + 1)
    }
}

/** A table cell that reads as a quantity: digits with an optional sign or currency, separators, a decimal point and a short unit (4.82 ms, 26.4M ops/s, 42%, 12x). */
private val NUMERIC_CELL = Regex("""^[+\-\u2212±~≈]?[${'$'}€£¥]?\d(?:[,_']?\d)*(?:\.\d+)?(?:\s?(?:%|×|[A-Za-zµ°]{1,6}(?:/[A-Za-z]{1,6})?(?:\s[A-Za-z]{1,6}(?:/[A-Za-z]{1,6})?)?))?$""")
private val PLACEHOLDERS = setOf("", "-", "\u2013", "\u2014")

/** Which columns of a table (header row first) hold quantities: every body cell that says something reads as one. Those set right-aligned in Term Curly, their header too. */
fun numericColumns(rows: List<List<List<Span>>>): List<Boolean> = (0 until (rows.maxOfOrNull { it.size } ?: 0)).map { c ->
    val said = rows.drop(1).map { r -> r.getOrNull(c).orEmpty().joinToString("") { it.text }.trim() }.filter { it !in PLACEHOLDERS }
    said.isNotEmpty() && said.all(NUMERIC_CELL::matches)
}

/** A table flat on the pane, as the prototype draws it: no fills or rules, a faint header, the first column in
 *  fg and the rest in mute, columns of quantities right-aligned in Term Curly with their header. Each column is
 *  as wide as its cells (text up to 28 characters, wrapping beyond); a table narrower than the room it has, up
 *  to 560, spreads to it, its columns sharing it as a browser's do; a wide one scrolls sideways. */
@Composable
private fun Grid(rows: List<List<List<Span>>>, size: Float, modifier: Modifier, onFile: ((String) -> Unit)? = null) {
    if (rows.isEmpty()) return
    val ctx = LocalContext.current
    val openLink: (String) -> Unit = remember(ctx) { { url -> openExternalLink(ctx, url) } }
    val num = remember(rows) { numericColumns(rows) }
    val head = type((size - 2).sp, p.faint, Medium)
    val text = type((size - 1).sp)
    val figures = mono((size - 1.5f).sp)
    // Orb Sans sets some 0.62 em a character, Term Curly 0.5 and a little room; 12 of padding follows each cell.
    val scale = LocalDensity.current.fontScale
    val widths = num.indices.map { c ->
        rows.foldIndexed(3 * (size - 1) * 0.62f) { r, w, row ->
            val n = row.getOrNull(c)?.sumOf { it.text.length } ?: 0
            maxOf(w, when {
                r == 0 -> minOf(n, 28) * (size - 2) * 0.62f
                num[c] -> n * (size - 1.5f) * 0.52f
                else -> minOf(n, 28) * (size - 1) * 0.62f
            })
        } * scale + 12
    }
    BoxWithConstraints(modifier.fillMaxWidth()) {
        val total = widths.sum()
        val room = minOf(maxWidth.value, 560f)
        val spread = if (total < room) room / total else 1f
        Column(Modifier.horizontalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(Gap)) {
            rows.forEachIndexed { r, row ->
                Row {
                    for (c in num.indices) {
                        val ink = if (c == 0) p.fg else p.mute
                        val style = when {
                            r == 0 -> head
                            num[c] -> figures.copy(color = ink)
                            else -> text.copy(color = ink)
                        }
                        BasicText(
                            spans(row.getOrNull(c).orEmpty(), p.fg, p.recessed, openLink, onFile),
                            Modifier.alignByBaseline().width((widths[c] * spread).dp)
                                .padding(end = 12.dp, top = if (r == 0) 0.dp else 6.dp, bottom = if (r == 0) 2.dp else 6.dp),
                            style.copy(textAlign = if (num[c]) TextAlign.End else TextAlign.Start),
                            softWrap = r == 0 || !num[c],
                        )
                    }
                }
            }
        }
    }
}
