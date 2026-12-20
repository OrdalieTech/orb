package tech.ordalie.orb.ui

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.ParagraphStyle
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextGeometricTransform
import androidx.compose.ui.unit.em
import androidx.compose.ui.unit.sp
import java.text.Normalizer
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

// The editor's text work, kept to plain functions of a text and its selection (docs/DESIGN.md,
// "Files and the editor"): naming a new file, ⏎ in lists and code, the keys above the keyboard.

/** A text and its selection, as ⏎ and the editor's keys change them; [start] may come after [end]. */
data class Edit(val text: String, val start: Int, val end: Int = start) {
    val min get() = minOf(start, end)
    val max get() = maxOf(start, end)
}

private fun String.lineStart(at: Int) = lastIndexOf('\n', at - 1) + 1
private fun String.lineEnd(at: Int) = indexOf('\n', at).let { if (it < 0) length else it }

/** A heading's marks; a list item's indentation, marker (its number and delimiter), spacing and task box. */
private val HEADING = Regex("""^(#{1,6})[ \t]+""")
private val ITEM = Regex("""^([ \t]*)([-*+]|(\d{1,9})([.)]))([ \t]+)(\[[ xX]][ \t]+)?""")
private val TASK = Regex("""^[ \t]*(?:[-*+]|\d{1,9}[.)])[ \t]+\[([ xX])]""")
private val LEAD = Regex("""^\s*(?:#{1,6}\s+|>\s*|(?:[-*+]|\d{1,9}[.)])\s+(?:\[[ xX]]\s+)?)""")

/** The name a new file takes from its first line: `# Rate limiter notes` gives `rate-limiter-notes.md`, nothing `untitled.md`. */
fun suggestName(text: String): String = slug(text.lineSequence().firstOrNull { it.isNotBlank() }.orEmpty()).ifEmpty { "untitled" } + ".md"

/** A line as a file name: its words lowercased and joined by dashes, accents dropped, Markdown marks gone, at most [max] long. */
internal fun slug(line: String, max: Int = 60): String {
    val words = buildString {
        for (ch in line.replaceFirst(LEAD, "")) {
            val c = if (ch in 'À'..'ɏ') Normalizer.normalize(ch.toString(), Normalizer.Form.NFD)[0] else ch
            append(if (c.isLetterOrDigit()) c.lowercaseChar() else '-')
        }
    }.replace(Regex("-+"), "-").trim('-')
    if (words.length <= max) return words
    val cut = words.take(max + 1)
    return (if ('-' in cut) cut.substringBeforeLast('-') else words.take(max)).trim('-')
}

/** [name], or the first of `name-2`, `name-3`… that [taken] does not hold, regardless of case (a Mac's disk ignores it). */
fun uniqueName(name: String, taken: Collection<String>): String {
    val held = taken.mapTo(HashSet()) { it.lowercase() }
    if (name.lowercase() !in held) return name
    val dot = name.lastIndexOf('.').takeIf { it > 0 } ?: name.length
    return generateSequence(2) { it + 1 }.map { name.substring(0, dot) + "-$it" + name.substring(dot) }.first { it.lowercase() !in held }
}

/**
 * Where a draft in [folder] goes, as its folder and name: [typed] when given (a `/` in it reaches a
 * subfolder, and one at its end puts the [suggested] name there), else [suggested].
 */
fun draftTarget(folder: String, typed: String, suggested: String): Pair<String, String> {
    val t = typed.trim().trimStart('/')
    val name = if (t.isEmpty() || t.endsWith('/')) t + suggested else t
    val sub = name.substringBeforeLast('/', "")
    return (if (sub.isEmpty()) folder else joinPath(folder, sub)) to name.substringAfterLast('/')
}

internal fun joinPath(base: String, name: String): String = when {
    base.isEmpty() || base == "." -> name
    base.endsWith("/") -> "$base$name"
    else -> "$base/$name"
}

private val PROSE = setOf("md", "markdown", "mdx", "txt", "text")

/** Whether a file edits as Markdown, in Orb Sans; anything else edits as code, in Term Curly. */
fun isProse(name: String) = name.substringAfterLast('.', "").lowercase() in PROSE

/** Whether [after] is [before] with one newline typed over its selection: ⏎, from a keyboard of any kind. */
fun typedNewline(before: Edit, after: Edit): Boolean {
    val b = before.text
    val a = after.text
    return after.start == after.end && after.start == before.min + 1 && a.length == b.length - (before.max - before.min) + 1 &&
        a[before.min] == '\n' && a.regionMatches(0, b, 0, before.min) && a.regionMatches(before.min + 1, b, before.max, b.length - before.max)
}

/**
 * A text field types into its own copy of the text and brings it up to date only when it is drawn,
 * so keys that come faster than frames, right after ⏎ carried a list on, are typed into [seen] while
 * the text is [now]. What the field made of [seen], [edited], is typed into [now] instead: at the
 * same place, after what [now] changed there; over the selection where both changed the same text.
 */
fun rebase(seen: Edit, edited: Edit, now: Edit): Edit {
    if (seen.text == now.text) return edited
    val (a, b, typed) = changed(seen.text, edited.text, minOf(seen.min, edited.min))
    val (c, d, ours) = changed(seen.text, now.text, minOf(seen.min, now.min))
    if (a < d && b > c) return insert(now, typed)
    val shift = ours.length - (d - c)
    val after = a >= d
    val text = if (after) now.text.replaceRange(a + shift, b + shift, typed) else now.text.replaceRange(a, b, typed)
    // Where [now]'s change ends, counted in [edited].
    val end = if (after) d else d + typed.length - (b - a)
    fun at(x: Int) = (if (x >= end) x + shift else x).coerceIn(0, text.length)
    return Edit(text, at(edited.start), at(edited.end))
}

/** The one stretch of [from] that [to] changed, sought no further in than [cap]: where it starts and ends, and what took its place. */
private fun changed(from: String, to: String, cap: Int): Triple<Int, Int, String> {
    val a = minOf(from.commonPrefixWith(to).length, cap)
    val s = from.substring(a).commonSuffixWith(to.substring(a)).length
    return Triple(a, from.length - s, to.substring(a, to.length - s))
}

/**
 * ⏎ in Markdown: a list item goes on with the next marker (`- `, `2. `, `- [ ] `), and an empty item
 * ends the list, its marker gone. Null when the line is no list item, for a plain newline.
 */
fun continueList(e: Edit): Edit? {
    val t = e.text
    val start = t.lineStart(e.min)
    val m = ITEM.find(t.substring(start, e.min)) ?: return null
    if (t.substring(start + m.value.length, e.min).isBlank() && t.substring(e.max, t.lineEnd(e.max)).isBlank()) {
        return Edit(t.substring(0, start) + t.substring(t.lineEnd(e.max)), start)
    }
    val number = m.groupValues[3].toIntOrNull()
    val marker = if (number != null) "${number + 1}${m.groupValues[4]}" else m.groupValues[2]
    val box = if (m.groupValues[6].isNotEmpty()) "[ ] " else ""
    return insert(e, "\n" + m.groupValues[1] + marker + m.groupValues[5] + box)
}

private val OPENS = mapOf('{' to '}', '(' to ')', '[' to ']')

/**
 * ⏎ in code: the new line starts at the current one's indentation, one [unit] deeper after an
 * opening `{`, `(`, `[` or `:`; typed between a pair of brackets, the closing one gets its own line.
 */
fun autoIndent(e: Edit, unit: String): Edit {
    val t = e.text
    val head = t.substring(t.lineStart(e.min), e.min)
    val indent = head.takeWhile { it == ' ' || it == '\t' }
    val last = head.trimEnd().lastOrNull()
    val deeper = last != null && (last in OPENS || last == ':')
    val line = "\n" + indent + if (deeper) unit else ""
    val closes = last != null && OPENS[last] != null && t.getOrNull(e.max) == OPENS[last]
    return insert(e, line + if (closes) "\n$indent" else "", back = if (closes) indent.length + 1 else 0)
}

/** The file's own indentation step: a tab when its lines mostly start with one, else the step its lines most often go deeper by, else [fallback]. */
fun indentUnit(text: String, fallback: String = "    "): String {
    var tabs = 0
    var spaced = 0
    val steps = IntArray(9)
    var previous = 0
    for (line in text.lineSequence()) {
        if (line.isBlank()) continue
        if (line[0] == '\t') { tabs++; continue }
        val n = line.indexOfFirst { it != ' ' }
        if (n > 0) spaced++
        (n - previous).takeIf { it in 2..8 }?.let { steps[it]++ }
        previous = n
    }
    if (tabs > spaced) return "\t"
    val step = (2..8).maxBy { steps[it] }
    return if (steps[step] == 0) fallback else " ".repeat(step)
}

/** Types [s] over the selection, the cursor after it, or [back] characters before its end. */
fun insert(e: Edit, s: String, back: Int = 0): Edit = Edit(e.text.substring(0, e.min) + s + e.text.substring(e.max), e.min + s.length - back)

/** ← and →: the cursor one character over, or a selection collapsed to that side. */
fun move(e: Edit, by: Int): Edit = Edit(e.text, (if (e.start != e.end) (if (by < 0) e.min else e.max) else e.start + by).coerceIn(0, e.text.length))

/** The start of each line the selection touches: a selection ending at a line's start leaves that line out. */
private fun lineStarts(e: Edit): List<Int> {
    val t = e.text
    val starts = mutableListOf(t.lineStart(e.min))
    var nl = t.indexOf('\n', starts[0])
    while (nl >= 0 && nl + 1 < e.max) { starts += nl + 1; nl = t.indexOf('\n', nl + 1) }
    return starts
}

/** ⇥: [unit] typed at the cursor; with [lines] (a Markdown list item) or a selection over lines, each line it touches one [unit] deeper. */
fun indent(e: Edit, unit: String, lines: Boolean): Edit {
    if (!lines && '\n' !in e.text.substring(e.min, e.max)) return insert(e, unit)
    val starts = lineStarts(e)
    val out = StringBuilder(e.text)
    for (s in starts.asReversed()) out.insert(s, unit)
    fun map(o: Int) = o + unit.length * starts.count { it <= o }
    return Edit(out.toString(), map(e.start), map(e.end))
}

/** ⇧⇥: each line the selection touches one [unit] shallower, as far as its indentation goes. */
fun outdent(e: Edit, unit: String): Edit {
    val t = e.text
    val width = if (unit == "\t") 4 else unit.length
    val cuts = lineStarts(e).map { s ->
        s to when {
            t.startsWith(unit, s) -> unit.length
            t.getOrNull(s) == '\t' -> 1
            else -> { var k = 0; while (k < width && t.getOrNull(s + k) == ' ') k++; k }
        }
    }
    val out = StringBuilder(t)
    for ((s, n) in cuts.asReversed()) out.delete(s, s + n)
    fun map(o: Int) = o - cuts.sumOf { (s, n) -> (o - s).coerceIn(0, n) }
    return Edit(out.toString(), map(e.start), map(e.end))
}

/** [len] characters at [at] become [with]; a cursor inside them, or at [at] for an insertion, ends up after [with]. */
private fun replaceAt(e: Edit, at: Int, len: Int, with: String): Edit {
    fun map(o: Int) = if (o < at) o else if (o < at + len) at + with.length else o + with.length - len
    return Edit(e.text.substring(0, at) + with + e.text.substring(at + len), map(e.start), map(e.end))
}

/** Whether the cursor's line is a Markdown list item, which ⇥ and ⇧⇥ indent whole. */
fun onListItem(e: Edit): Boolean = e.text.lineStart(e.min).let { s -> ITEM.containsMatchIn(e.text.substring(s, e.text.lineEnd(s))) }

/** `#` in Markdown: the line one heading level deeper (`# `, `## `… `###### `, then plain again). */
fun heading(e: Edit): Edit {
    val s = e.text.lineStart(e.min)
    val m = HEADING.find(e.text.substring(s, e.text.lineEnd(s)))
    return when {
        m == null -> replaceAt(e, s, 0, "# ")
        m.groupValues[1].length == 6 -> replaceAt(e, s, m.value.length, "")
        else -> replaceAt(e, s, 0, "#")
    }
}

/** `-` in Markdown: at the start of a line, a list item; elsewhere a dash. */
fun dash(e: Edit): Edit = insert(e, if (e.min == e.max && e.text.substring(e.text.lineStart(e.min), e.min).isBlank()) "- " else "-")

/** `` ` `` in Markdown: around a selection, a code span; else one backtick. */
fun tick(e: Edit): Edit =
    if (e.min == e.max) insert(e, "`") else Edit(e.text.substring(0, e.min) + "`" + e.text.substring(e.min, e.max) + "`" + e.text.substring(e.max), e.min + 1, e.max + 1)

/** `[ ]` in Markdown: the line becomes a task (`- [ ] `, after its list marker if it has one), or a task's box toggles. */
fun task(e: Edit): Edit {
    val s = e.text.lineStart(e.min)
    val line = e.text.substring(s, e.text.lineEnd(s))
    val m = ITEM.find(line)
    return when {
        m == null -> replaceAt(e, s + line.takeWhile { it == ' ' || it == '\t' }.length, 0, "- [ ] ")
        m.groupValues[6].isEmpty() -> replaceAt(e, s + m.value.length, 0, "[ ] ")
        else -> toggleTask(e.text, s)?.let { Edit(it, e.start, e.end) } ?: e
    }
}

/** A tap at [at] on a task's box (`[ ]` or `[x]`) or its marker ticks it, or clears it; null when the tap fell elsewhere. */
fun toggleTask(text: String, at: Int): String? {
    val s = text.lineStart(at.coerceIn(0, text.length))
    val m = TASK.find(text.substring(s, text.lineEnd(s))) ?: return null
    val mark = s + m.groups[1]!!.range.first
    if (at !in s..mark + 2) return null
    return text.replaceRange(mark, mark + 1, if (text[mark] == ' ') "x" else " ")
}

private val CODE_SPAN = Regex("`[^`\n]+`")
private val STRONG = Regex("""\*\*[^*\n]+\*\*""")

/** Heading sizes in the editor, by level, over Orb Sans 15 prose. */
private val HEADS = listOf(22f, 19f, 17f, 15f, 15f, 15f)

/** What a newline touching a heading becomes on screen: nothing, since the heading's own paragraph already breaks the line there. */
private const val UNSEEN = '​'

/**
 * Markdown as it is typed, lightly set: headings at their sizes, code spans and fenced blocks in Term
 * Curly, bold in semibold, marks in `faint`, a ticked task faint. As many characters, at the same
 * offsets; only the newlines around a heading turn [UNSEEN], or each would draw an empty line.
 */
fun styleMarkdown(text: String, pal: Palette): AnnotatedString {
    val shown = text.toCharArray()
    val spans = mutableListOf<AnnotatedString.Range<SpanStyle>>()
    val paragraphs = mutableListOf<AnnotatedString.Range<ParagraphStyle>>()
    fun addStyle(style: SpanStyle, start: Int, end: Int) { spans += AnnotatedString.Range(style, start, end) }
    val quiet = SpanStyle(color = pal.faint)
    val code = SpanStyle(fontFamily = Mono, fontSize = 0.9.em, background = pal.recessed)
    var at = 0
    var fenced = false
    for (line in text.split('\n')) {
        val end = at + line.length
        val fence = line.trimStart().startsWith("```")
        when {
            fence || fenced -> {
                addStyle(SpanStyle(fontFamily = Mono, fontSize = 0.88.em, color = if (fence) pal.faint else pal.mute), at, end)
                if (fence) fenced = !fenced
            }
            else -> {
                HEADING.find(line)?.let { m ->
                    val size = HEADS[m.groupValues[1].length - 1]
                    // Its own paragraph, as tall as its size asks.
                    if (at > 0) shown[at - 1] = UNSEEN
                    if (end < text.length) shown[end] = UNSEEN
                    paragraphs += AnnotatedString.Range(ParagraphStyle(lineHeight = (size * 1.35f).sp), at, (end + 1).coerceAtMost(text.length))
                    addStyle(SpanStyle(fontSize = size.sp, fontWeight = FontWeight.SemiBold), at, end)
                    addStyle(quiet, at, at + m.value.length)
                }
                ITEM.find(line)?.let { m ->
                    val box = m.groupValues[6]
                    addStyle(quiet, at + m.groupValues[1].length, at + m.value.length - box.length)
                    if (box.isNotEmpty()) {
                        val ticked = box[1] != ' '
                        addStyle(SpanStyle(fontFamily = Mono, color = if (ticked) pal.faint else pal.meta), at + m.value.length - box.length, at + m.value.length)
                        if (ticked) addStyle(SpanStyle(color = pal.faint, textDecoration = TextDecoration.LineThrough), at + m.value.length, end)
                    }
                }
                if (line.startsWith(">")) addStyle(SpanStyle(color = pal.meta), at, end)
                for (r in STRONG.findAll(line)) {
                    addStyle(SpanStyle(fontWeight = FontWeight.SemiBold), at + r.range.first, at + r.range.last + 1)
                    addStyle(quiet, at + r.range.first, at + r.range.first + 2)
                    addStyle(quiet, at + r.range.last - 1, at + r.range.last + 1)
                }
                for (r in CODE_SPAN.findAll(line)) {
                    addStyle(code, at + r.range.first, at + r.range.last + 1)
                    addStyle(quiet, at + r.range.first, at + r.range.first + 1)
                    addStyle(quiet, at + r.range.last, at + r.range.last + 1)
                }
            }
        }
        at = end + 1
    }
    return AnnotatedString(String(shown), spans, paragraphs)
}

/**
 * A tab, drawn as a space stretched to four cells, since Android sets tabs at 20 px stops (letter
 * spacing would do it too, but Android trims it at the start of a line, where tabs are).
 */
private val TAB = SpanStyle(textGeometricTransform = TextGeometricTransform(scaleX = 4f))

/** Code as it is typed: its syntax colours (none past [limit] characters), each tab four cells wide. As many characters, at the same offsets. */
fun styleCode(text: String, ext: String, pal: Palette, limit: Int = 120_000): AnnotatedString {
    val coloured = if (text.length > limit) AnnotatedString(text) else highlight(text, ext, pal)
    if ('\t' !in text) return coloured
    val tabs = text.indices.filter { text[it] == '\t' }.map { AnnotatedString.Range(TAB, it, it + 1) }
    return AnnotatedString(text.replace('\t', ' '), coloured.spanStyles + tabs, coloured.paragraphStyles)
}

/** What the editor asks of a device: the names in a folder, its file again, and a write guarded by a modification time (0: whatever is there). */
interface Disk {
    suspend fun names(dir: String): List<String>
    suspend fun read(path: String): Pair<Pair<String, Long>?, String?>
    suspend fun write(path: String, content: String, modTime: Long): Pair<Long?, String?>
}

/** Where a file stands: a draft not yet written, saved, being saved, refused, or changed elsewhere since it was read. */
enum class Kept { Draft, Saved, Saving, Failed, Changed }

/**
 * An open file and how it is written (docs/DESIGN.md, "Saving"): a draft in [folder] (no [path])
 * once it is left, an open file [wait] ms after the last edit and when it is left, each write
 * guarded by the modification time it was read or last written at, so a file changed elsewhere
 * is never overwritten unless asked ([keepMine]). [scope] outlives the screen, so leaving still
 * writes; what still could not be written is [held] for the next time it opens.
 */
class Doc(
    private val scope: CoroutineScope,
    private val disk: Disk,
    private val peer: String,
    val folder: String,
    path: String?,
    modTime: Long = 0L,
    text: String = "",
    private val wait: Long = 800L,
) {
    var path by mutableStateOf(path)
        private set
    var kept by mutableStateOf(if (path == null) Kept.Draft else Kept.Saved)
        private set
    /** Why the last write failed, as its device said. */
    var problem by mutableStateOf("")
        private set
    var modTime = modTime
        private set
    private var written = text
    private var pending: Job? = null
    private val lock = Mutex()

    /** An edit: an open file is written [wait] ms after the last one, unless it changed elsewhere. */
    fun typed(text: String) {
        pending?.cancel()
        if (path == null || kept == Kept.Changed) return
        if (text != written) kept = Kept.Saving
        // Once a write is on its way it finishes, so its new modification time is never lost.
        pending = scope.launch { delay(wait); withContext(NonCancellable) { save(text) } }
    }

    /** Leaving (back, another screen, the app going away, ⌘S): written now; a blank draft leaves nothing, a draft takes its name from [typed]. */
    fun leave(text: String, typed: String = ""): Job {
        pending?.cancel()
        return scope.launch(NonCancellable) {
            if (path != null) save(text) else if (text.isNotBlank()) lock.withLock {
                if (path != null) return@withLock
                val (dir, name) = draftTarget(folder, typed, suggestName(text))
                val target = joinPath(dir, uniqueName(name, disk.names(dir)))
                val (mod, err) = disk.write(target, text, 0L)
                if (err != null) { kept = Kept.Failed; problem = err; return@withLock }
                path = target
                done(text, mod)
            }
            val at = key(peer, path, folder)
            if (kept == Kept.Saved || path == null && text.isBlank()) held.remove(at) else held[at] = text to modTime
        }
    }

    /** `keep mine`: written over what changed elsewhere. */
    fun keepMine(text: String): Job { pending?.cancel(); return scope.launch(NonCancellable) { save(text, force = true) } }

    /** `reload`: the file as it is now, or null (and why) when it cannot be read. */
    suspend fun reload(): String? = lock.withLock {
        pending?.cancel()
        val p = path ?: return null
        val (file, err) = disk.read(p)
        if (file == null) { problem = err ?: "could not read it"; kept = Kept.Failed; return null }
        written = file.first
        modTime = file.second
        kept = Kept.Saved
        problem = ""
        file.first
    }

    private suspend fun save(text: String, force: Boolean = false) = lock.withLock {
        val p = path ?: return@withLock
        if (!force && kept == Kept.Changed) return@withLock
        if (!force && text == written) { kept = Kept.Saved; problem = ""; return@withLock }
        kept = Kept.Saving
        val (mod, err) = disk.write(p, text, if (force) 0L else modTime)
        when {
            err == null -> done(text, mod)
            err.contains("conflict", ignoreCase = true) -> { kept = Kept.Changed; problem = err }
            else -> { kept = Kept.Failed; problem = err }
        }
    }

    private fun done(text: String, mod: Long?) {
        written = text
        if (mod != null && mod > 0L) modTime = mod
        kept = Kept.Saved
        problem = ""
    }

    companion object {
        /** What could not be written when its editor was left, with the modification time it was based on, by [key]: opened again, it comes back. */
        val held = HashMap<String, Pair<String, Long>>()
        /** A file by its device and path; a draft by its folder. */
        fun key(peer: String, path: String?, folder: String) = "$peer|" + (path ?: "$folder/")
    }
}
