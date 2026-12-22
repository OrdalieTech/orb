package tech.ordalie.orb.ui

import androidx.compose.animation.*
import androidx.compose.animation.core.*
import androidx.compose.foundation.*
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.snapshots.SnapshotStateList
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.*
import androidx.compose.ui.graphics.*
import androidx.compose.ui.input.key.*
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.*
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.*
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.*
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.*
import kotlin.math.roundToInt
import kotlinx.coroutines.delay
import tech.ordalie.orb.core.*

/** Tokens and live Markdown stay plain text on the wire; the box only styles them while you write. */
internal class Tokens(val fg: Color, val bg: Color, val meta: Color, val recessed: Color = bg) : VisualTransformation {
    override fun filter(text: AnnotatedString) = TransformedText(buildAnnotatedString {
        append(text)
        HEADING.findAll(text).forEach { m ->
            addStyle(SpanStyle(fontWeight = Strong), m.range.first, m.range.last + 1)
        }
        QUOTE.findAll(text).forEach { m ->
            addStyle(SpanStyle(color = meta, fontStyle = FontStyle.Italic), m.range.first, m.range.last + 1)
        }
        BOLD.findAll(text).forEach { m ->
            addStyle(SpanStyle(fontWeight = Strong), m.range.first, m.range.last + 1)
        }
        ITALIC.findAll(text).forEach { m ->
            addStyle(SpanStyle(fontStyle = FontStyle.Italic), m.range.first, m.range.last + 1)
        }
        STRIKE.findAll(text).forEach { m ->
            addStyle(SpanStyle(color = meta, textDecoration = TextDecoration.LineThrough), m.range.first, m.range.last + 1)
        }
        CODE.findAll(text).forEach { m ->
            addStyle(SpanStyle(background = recessed), m.range.first, m.range.last + 1)
        }
        TOKEN.findAll(text).forEach { m ->
            val style = when (m.value[0]) {
                '/' -> SpanStyle(color = bg, background = fg, fontWeight = Strong)
                '@' -> SpanStyle(fontWeight = Medium, textDecoration = TextDecoration.Underline)
                else -> SpanStyle(color = meta, fontWeight = Medium)
            }
            addStyle(style, m.range.first, m.range.last + 1)
        }
    }, OffsetMapping.Identity)
    companion object {
        val TOKEN = Regex("""^/[\w:.-]+|(?<=^|\s)(/skill:[\w.-]+|@[^\s]+|#[\w-]+)""")
        val HEADING = Regex("""(?m)^#{1,6}\s+.+$""")
        val QUOTE = Regex("""(?m)^>\s+.+$""")
        val BOLD = Regex("""\*\*[^*\n]+?\*\*""")
        val ITALIC = Regex("""(?<!\*)\*(?!\*)[^*\n]+?(?<!\*)\*(?!\*)""")
        val STRIKE = Regex("""~~[^~\n]+?~~""")
        val CODE = Regex("""`[^`\n]+`""")
    }
}

/**
 * The composer: a floating box one fill step up, no shadow, what you write (`Message, or
 * / for commands`), then a foot: attach, then right-aligned the model with its level bars, the
 * context mini dial and the plan mini orbits (each opens its control), and the square send button,
 * stop while a run goes.
 * Typing / opens the palette, @ asks the Orb what it completes to; while a run goes, a message
 * steers it or queues. On Home and New, ⇥ walks the route's stops.
 */
@Composable
fun PromptBox(
    session: Tab?, c: Ctx, commands: List<Command>, placeholder: String = "Message, or / for commands", modifier: Modifier = Modifier,
    targetOverride: Pair<String, String>? = null, route: Boolean = session == null && targetOverride == null, ground: Color = p.panel,
    autofocus: Boolean = false, onSend: (String) -> Unit,
) {
    // Asked for (⌘L, ⌘T), the box of the page on screen takes the keyboard once the page settles.
    val focus = remember { FocusRequester() }
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(c.nav.compose, c.nav.open?.id) {
        if (!c.nav.compose || session?.id != c.nav.open?.id) return@LaunchedEffect
        if (runCatching { focus.requestFocus() }.isFailure) { delay(400); runCatching { focus.requestFocus() } }
        keyboard?.show(); c.nav.compose = false
    }
    if (autofocus) LaunchedEffect(Unit) { delay(60); runCatching { focus.requestFocus() } }
    val cites = c.cites
    // Saved per page: each conversation keeps its draft while you swipe away.
    var value by rememberSaveable(stateSaver = TextFieldValue.Saver) { mutableStateOf(TextFieldValue("")) }
    // A message the view refused comes back to the box it was sent from, unless a new draft took its place.
    LaunchedEffect(c.nav.unsent) {
        val (tab, text) = c.nav.unsent ?: return@LaunchedEffect
        if (tab != session?.id.orEmpty()) return@LaunchedEffect
        if (value.text.isEmpty()) value = TextFieldValue(text, TextRange(text.length))
        c.nav.unsent = null
    }
    // A message action's text goes after the draft, on its own lines, and the box takes the keyboard.
    LaunchedEffect(c.nav.insert, c.nav.open?.id) {
        val text = c.nav.insert ?: return@LaunchedEffect
        if (session?.id != c.nav.open?.id) return@LaunchedEffect
        val next = if (value.text.isBlank()) text else value.text.trimEnd() + "\n\n" + text
        value = TextFieldValue(next, TextRange(next.length))
        c.nav.insert = null
        c.nav.compose = true
    }
    // Type-to-focus on hardware keyboard: carry characters typed while unfocused into this box.
    LaunchedEffect(c.nav.typed, c.nav.open?.id) {
        val text = c.nav.typed
        if (text.isEmpty() || session?.id != c.nav.open?.id) return@LaunchedEffect
        val next = value.text + text
        value = TextFieldValue(next, TextRange(next.length))
        c.nav.typed = ""
    }
    var extra by remember { mutableFloatStateOf(0f) }
    val density = LocalDensity.current
    val busy = session?.busy == true
    val pal = p
    val tokens = remember(pal) { Tokens(pal.fg, pal.panel, pal.meta, pal.recessed) }
    val stops = if (route) routeStops(c).size else 0
    val hardware = LocalConfiguration.current.keyboard == android.content.res.Configuration.KEYBOARD_QWERTY
    fun take(): String? {
        val body = value.text.trim()
        if (body.isEmpty() && cites.isEmpty()) return null
        val text = (cites.map { "@$it" } + body).filter(String::isNotEmpty).joinToString(" ")
        value = TextFieldValue(""); cites.clear()
        return text
    }
    fun send() { take()?.let { text -> if (busy) session?.let { c.v.send("steer", "tab" to it.id, "text" to text) } else onSend(text) } }
    Column(modifier.fillMaxWidth().windowInsetsPadding(WindowInsets.navigationBars.exclude(WindowInsets.ime)).padding(start = 12.dp, end = 12.dp, bottom = 10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        // Typing / opens the palette: the app's commands and the core's, filtered as you type.
        val query = value.text.takeIf { it.startsWith("/") && it.none(Char::isWhitespace) }?.drop(1)
        val matches = query?.let { q -> commands.filter { it.name.startsWith(q, true) } + commands.filter { !it.name.startsWith(q, true) && it.name.contains(q, true) } }.orEmpty()
        // An @ token asks the Orb what it completes to, as the TUI does: skills, then files.
        val cursor = value.selection.start
        val at = value.text.take(cursor).let { it.substring(it.indexOfLast(Char::isWhitespace) + 1) }.takeIf { it.startsWith("@") && session != null }
        var found by remember { mutableStateOf(emptyList<Completion>()) }
        LaunchedEffect(at) { if (at == null) found = emptyList() else { delay(120); found = completions(c.v.ask("complete", "tab" to session!!.id, "text" to at.drop(1)).array) } }
        val rows = if (matches.isNotEmpty()) matches.map { cmd ->
            Command("/" + cmd.name, cmd.hint) to {
                if (cmd.now) { value = TextFieldValue(""); onSend("/" + cmd.name) }
                else ("/" + cmd.name + " ").let { value = TextFieldValue(it, TextRange(it.length)) }
            }
        } else found.takeIf { at != null }.orEmpty().map { f ->
            Command(if (f.text.startsWith("/skill:")) "◆ " + f.label else f.label, f.detail) to {
                // A folder keeps the token open, so completion goes on inside it.
                val gap = if (f.text.endsWith("/") || f.text.endsWith("/\"")) "" else " "
                val end = (cursor until value.text.length).firstOrNull { value.text[it].isWhitespace() } ?: value.text.length
                val text = value.text.take(cursor - at!!.length) + f.text + gap + value.text.drop(end)
                value = TextFieldValue(text, TextRange(text.length - (value.text.length - end) - if (f.text.endsWith("/\"")) 1 else 0))
            }
        }
        // The palette floats over the log, as a menu does.
        if (rows.isNotEmpty()) Column(
            Modifier.fillMaxWidth().heightIn(max = 240.dp).clip(Card).background(p.float).verticalScroll(rememberScrollState()).padding(6.dp),
            verticalArrangement = Arrangement.spacedBy(Gap),
        ) {
            rows.forEach { (row, pick) ->
                Row(Modifier.fillMaxWidth().clip(Pane).press(onClick = pick).padding(horizontal = 10.dp, vertical = 9.dp), verticalAlignment = Alignment.CenterVertically) {
                    T(row.name, size = Size.Ui, weight = Medium, lines = 1, mono = true)
                    Spacer(Modifier.width(12.dp))
                    T(row.hint, Modifier.weight(1f), size = Size.Secondary, color = p.meta, lines = 1)
                }
            }
        }
        if (cites.isNotEmpty()) Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            cites.toList().forEach { cite ->
                Row(
                    Modifier.clip(Pane).background(p.recessed).press { cites.remove(cite) }.padding(horizontal = 10.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    T("@" + cite.substringAfterLast('/'), size = Size.Caption, color = p.fg, lines = 1, mono = true)
                    CloseIcon(p.meta, size = 9.dp)
                }
            }
        }
        val typed = value.text.isNotBlank() || cites.isNotEmpty()
        fun abort() { session?.let { c.v.send("abort", "tab" to it.id) } }
        Column(Modifier.fillMaxWidth().clip(Card).background(p.float).padding(start = 16.dp, end = 10.dp, top = 14.dp, bottom = 10.dp)) {
            Box(
                Modifier.fillMaxWidth().heightIn(min = 24.dp, max = (148 + extra).dp).verticalScroll(rememberScrollState())
                    // The top of the box is a handle, unmarked: drag it to give the draft more room.
                    .pointerInput(Unit) { detectVerticalDragGestures { _, dy -> extra = (extra - dy / density.density).coerceIn(0f, 320f) } },
            ) {
                BasicTextField(
                    value, { value = it },
                    Modifier.fillMaxWidth().focusRequester(focus).onFocusChanged { c.nav.promptFocused = it.isFocused }.onPreviewKeyEvent { e ->
                        val hard = e.nativeKeyEvent.flags and android.view.KeyEvent.FLAG_SOFT_KEYBOARD == 0 && e.nativeKeyEvent.deviceId > 0
                        when {
                            e.type != KeyEventType.KeyDown -> false
                            // The first ⇥ shows where the route stands; each next one moves it.
                            e.key == Key.Tab && stops > 0 -> {
                                if (!c.nav.keyed) c.nav.keyed = true
                                else c.nav.stop = ((c.nav.stop + if (e.isShiftPressed) -1 else 1) % stops + stops) % stops
                                true
                            }
                            e.key == Key.Enter && hard && !e.isShiftPressed -> { send(); true }
                            else -> false
                        }
                    },
                    textStyle = type(Size.Reading, p.fg), cursorBrush = SolidColor(p.amber),
                    visualTransformation = tokens,
                    decorationBox = { inner -> if (value.text.isEmpty()) T(if (busy) "Steer, or / for commands" else placeholder, size = Size.Reading, color = p.faint, lines = 1); inner() },
                )
            }
            Row(Modifier.fillMaxWidth().padding(top = 10.dp).offset(x = (-6).dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                if (cites.isEmpty()) IconButton("attach", Modifier.size(34.dp), onClick = c.onCite) { PlusIcon(p.meta, size = 14.dp) }
                if (route && hardware) Row(Modifier.padding(start = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
                    Key("⇥"); T("next stop", size = Size.Caption, color = p.faint, lines = 1)
                }
                // Right-aligned; on a narrow phone only the model's name gives way, never the send button.
                Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(2.dp, Alignment.End)) {
                // A draft typed during a run: its keys (stop, queue, steer) take the instruments' room.
                val steering = busy && typed
                if (session != null) Instruments(session, c, steering)
                else routeMeter(c)?.let { m -> MeterChip(m, deviceWords(c.v, routePeer(c))) { c.nav.usage = "" } }
                if (steering) IconButton("stop", Modifier.size(34.dp), onClick = { abort() }) { StopIcon(p.meta, size = 12.dp) }
                if (steering) Box(Modifier.clip(Pane).press { take()?.let(onSend) }.padding(horizontal = 8.dp, vertical = 8.dp)) { T("queue", size = Size.Caption, color = p.meta, lines = 1) }
                val stop = busy && !typed
                Box(
                    Modifier.padding(start = 6.dp).size(36.dp).clip(Pane).background(p.fg.copy(alpha = if (typed || stop) 1f else 0.3f))
                        .press { if (stop) abort() else send() }
                        .semantics { contentDescription = if (stop) "stop" else if (busy) "steer" else "send" },
                    contentAlignment = Alignment.Center,
                ) { if (stop) StopIcon(pal.panel, size = 12.dp) else SendIcon(pal.panel, size = 14.dp) }
                }
            }
        }
    }
}

/** A foot chip: content on a recessed fill when pressed, nothing at rest. */
@Composable
private fun FootChip(description: String, onClick: () -> Unit, modifier: Modifier = Modifier, content: @Composable RowScope.() -> Unit) =
    Row(modifier.height(32.dp).clip(Pane).press(onClick = onClick).semantics { contentDescription = description }.padding(horizontal = 7.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp), content = content)

/** The plan windows' mini orbits and the shortest window's used percent; a tap opens Usage. */
@Composable
fun PlanChip(u: Usage, onClick: () -> Unit) = FootChip("usage", onClick) {
    Orbits(u.windows, Modifier.size(26.dp, 14.dp))
    headline(u)?.let { w -> T("${(100 - w.left).roundToInt()}%", size = Size.Caption, color = p.meta, lines = 1, mono = true) }
}

/**
 * The usage instrument (DESIGN.md, "Plan or spend"): its provider's plan as mini orbits, or with no
 * plan, the week's spend on [device] in Light numerals `meta` with no orbit; a tap opens Usage.
 */
@Composable
fun MeterChip(m: Meter, device: String, onClick: () -> Unit) {
    val plan = m.plan
    if (plan != null) PlanChip(plan, onClick)
    else FootChip("${dollars(m.spent)} on ${m.provider} this week, on $device", onClick) { BasicTextLight(dollars(m.spent), p.meta, Size.Caption) }
}

/** A conversation's instruments in the composer foot: its model and reasoning, its context, its plan or spend. */
@Composable
private fun RowScope.Instruments(t: Tab, c: Ctx, modelOnly: Boolean = false) {
    FootChip("model", { c.chooseModel(t) }, Modifier.weight(1f, fill = false)) {
        T(t.modelName.ifEmpty { if (t.loaded && !t.asleep && t.models.isEmpty()) "connect" else "model" }, Modifier.weight(1f, fill = false).widthIn(max = 140.dp), size = Size.Secondary, color = p.mute, lines = 1)
        Levels(t.levels, t.thinking)
    }
    if (modelOnly) return
    if (t.context != null || t.contextWindow > 0) FootChip("context", { c.usage(t) }) {
        Dial(t.context, 15.dp)
        t.context?.let { T("${(it * 100).roundToInt()}%", size = Size.Caption, color = p.meta, lines = 1, mono = true) }
    }
    meter(t.usage, t.model, c.v.machine(t.peer.ifEmpty { c.v.state.self }))?.let { m -> MeterChip(m, deviceWords(c.v, t.peer)) { c.usage(t) } }
}
