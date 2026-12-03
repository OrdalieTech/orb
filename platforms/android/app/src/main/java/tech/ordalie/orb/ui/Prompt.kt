package tech.ordalie.orb.ui

import androidx.compose.animation.*
import androidx.compose.animation.core.*
import androidx.compose.foundation.*
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.snapshots.SnapshotStateList
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.*
import androidx.compose.ui.graphics.*
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.*
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.*
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.input.*
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.*
import kotlinx.coroutines.delay
import tech.ordalie.orb.core.*

/** The box's buttons sit in its rounded corner, so they round fully, concentric with it. */
private val Pill = RoundedCornerShape(50)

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

@Composable
fun PromptBox(
    session: Tab?, c: Ctx, commands: List<Command>, placeholder: String = "Message…", modifier: Modifier = Modifier,
    targetOverride: Pair<String, String>? = null,
    onSend: (String) -> Unit,
) {
    // Asked for (the overview's new-session card, ⌘L), the box of the page on screen takes the keyboard once the page settles.
    val focus = remember { FocusRequester() }
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(c.nav.compose, c.nav.open?.id) {
        if (!c.nav.compose || session?.id != c.nav.open?.id) return@LaunchedEffect
        if (runCatching { focus.requestFocus() }.isFailure) { delay(400); runCatching { focus.requestFocus() } }
        keyboard?.show(); c.nav.compose = false
    }
    val cites = c.cites
    // Saved per page: each tab keeps its draft while you swipe away.
    var value by rememberSaveable(stateSaver = TextFieldValue.Saver) { mutableStateOf(TextFieldValue("")) }
    // A message the view refused comes back to the box it was sent from, unless a new draft took its place.
    LaunchedEffect(c.nav.unsent) {
        val (tab, text) = c.nav.unsent ?: return@LaunchedEffect
        if (tab != session?.id.orEmpty()) return@LaunchedEffect
        if (value.text.isEmpty()) value = TextFieldValue(text, TextRange(text.length))
        c.nav.unsent = null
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
    val tokens = remember(pal) { Tokens(pal.fg, pal.bg, pal.meta, pal.recessed) }
    fun take(): String? {
        val body = value.text.trim()
        if (body.isEmpty() && cites.isEmpty()) return null
        val text = (cites.map { "@$it" } + body).filter(String::isNotEmpty).joinToString(" ")
        value = TextFieldValue(""); cites.clear()
        return text
    }
    // Its corners follow the screen's, from where it floats: above the navigation bar (excluding IME so there's no double gap).
    val shape = bezel(8.dp + WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding())
    Column(
        modifier.fillMaxWidth().windowInsetsPadding(WindowInsets.navigationBars.exclude(WindowInsets.ime)).padding(start = 8.dp, end = 8.dp, bottom = 8.dp)
            .clip(shape).background(p.raised).border(1.dp, p.rule, shape).animateContentSize(spring(stiffness = 500f)),
    ) {
        // The top edge is a handle, unmarked until used: drag it to give the draft more room.
        Box(Modifier.fillMaxWidth().padding(top = 6.dp, bottom = 2.dp).pointerInput(Unit) {
            detectVerticalDragGestures { _, dy -> extra = (extra - dy / density.density).coerceIn(0f, 320f) }
        }, contentAlignment = Alignment.Center) { Box(Modifier.size(36.dp, 3.dp).clip(RoundedCornerShape(2.dp)).background(if (extra > 0f) p.fg else Color.Transparent)) }
        if (cites.isNotEmpty()) Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 4.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            cites.toList().forEach { cite ->
                Row(
                    Modifier.press { cites.remove(cite) }.clip(Soft).border(1.dp, p.rule, Soft).padding(horizontal = 8.dp, vertical = 2.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    T("@ ${cite.substringAfterLast('/')}", size = 12.sp, color = p.fg, weight = Medium)
                    CloseIcon(p.meta, size = 10.dp)
                }
            }
            Row(
                Modifier.press(onClick = c.onCite).semantics { contentDescription = "attach" }.clip(Soft).border(1.dp, p.rule, Soft).padding(horizontal = 8.dp, vertical = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                PlusIcon(p.mute, size = 10.dp)
                T("cite", size = 12.sp, color = p.mute, weight = Medium)
            }
        }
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
        if (rows.isNotEmpty()) Column(Modifier.fillMaxWidth().heightIn(max = 200.dp).verticalScroll(rememberScrollState()).padding(top = 2.dp)) {
            rows.forEach { (row, pick) ->
                Row(Modifier.fillMaxWidth().press(onClick = pick).padding(horizontal = 18.dp, vertical = 9.dp), verticalAlignment = Alignment.CenterVertically) {
                    T(row.name, size = 15.sp, weight = Strong, lines = 1)
                    Spacer(Modifier.width(12.dp))
                    T(row.hint, Modifier.weight(1f), size = 13.sp, color = p.meta, lines = 1)
                }
            }
        }
        Box(
            Modifier
                .fillMaxWidth()
                .heightIn(min = ((if (rows.isEmpty()) 44 else 38) + extra).dp, max = (148 + extra).dp)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 14.dp, vertical = 6.dp),
        ) {
            BasicTextField(
                value, { value = it }, Modifier.fillMaxWidth().focusRequester(focus).onFocusChanged { c.nav.promptFocused = it.isFocused }, textStyle = type(16.sp, p.fg), cursorBrush = SolidColor(p.fg),
                visualTransformation = tokens,
                decorationBox = { inner -> if (value.text.isEmpty()) T(if (busy) "Steer…" else placeholder, size = 16.sp, color = p.meta); inner() },
            )
        }
        Row(
            Modifier.fillMaxWidth().heightIn(min = 44.dp).padding(start = 14.dp, end = 8.dp, top = 2.dp, bottom = 8.dp),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            // Where it runs is chosen on Home; a conversation stays where it started, as on the desktop.
            Row(Modifier.press(enabled = session == null && targetOverride == null, onClick = c::chooseWhere).padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                val target = (targetOverride ?: c.nav.target).takeIf { session == null }
                Where(c.v.hue(session?.peer ?: target?.first), phone = p.fg); Spacer(Modifier.width(7.dp))
                // The model matters more here: a long machine name gives way to it.
                val whereLabel = session?.where?.takeIf { session.remote } ?: target?.let { (m, cwd) ->
                    val peerName = c.v.machine(m)?.takeUnless { it.self }?.name.orEmpty()
                    val folderName = cwd.substringAfterLast('/').ifEmpty { cwd }
                    when {
                        peerName.isNotEmpty() && folderName.isNotEmpty() -> {
                            val pShort = if (peerName.length > 8) peerName.take(7) + "…" else peerName
                            val fShort = if (folderName.length > 10) folderName.take(9) + "…" else folderName
                            "$pShort · $fShort"
                        }
                        folderName.isNotEmpty() -> folderName
                        peerName.isNotEmpty() -> peerName
                        else -> "phone"
                    }
                } ?: "phone"
                val shownWhere = if (whereLabel.length > 20) whereLabel.take(19) + "…" else whereLabel
                T(shownWhere, size = 14.sp, weight = Strong, lines = 1)
                if (session == null && targetOverride == null) {
                    Spacer(Modifier.width(4.dp))
                    ChevronIcon(IconDir.Down, p.fg, size = 11.dp)
                }
            }
            Row(Modifier.weight(1f).press { c.chooseModel(session) }.padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                val on = session ?: c.fresh
                val name = on?.model?.substringAfter('/')?.ifEmpty { null } ?: if (on?.loaded == true && !on.asleep && on.models.isEmpty()) "connect a provider" else "model"
                T(name, Modifier.weight(1f, fill = false), size = 14.sp, weight = Medium, color = p.mute, lines = 1)
                Spacer(Modifier.width(4.dp))
                ChevronIcon(IconDir.Down, p.mute, size = 11.dp)
                // Reasoning as a small meter: one bar per level the model takes, lit up to the current one.
                val levels = on?.levels.orEmpty()
                val at = levels.indexOf(on?.thinking)
                if (levels.isNotEmpty()) Row(Modifier.padding(start = 8.dp), horizontalArrangement = Arrangement.spacedBy(2.dp), verticalAlignment = Alignment.Bottom) {
                    levels.forEachIndexed { i, l -> Box(Modifier.size(3.dp, (5 + 2 * i).dp).background(if (i <= at && l != "off") p.fg else p.rule)) }
                }
            }
            if (cites.isEmpty()) Box(Modifier.press(onClick = c.onCite).semantics { contentDescription = "attach" }.padding(6.dp), contentAlignment = Alignment.Center) {
                AttachIcon(p.mute, size = 18.dp)
            }
            val mode = when { busy && value.text.isBlank() -> 0; busy -> 1; else -> 2 }
            AnimatedContent(mode, transitionSpec = { (fadeIn(tween(180)) + scaleIn(tween(180), 0.9f)) togetherWith fadeOut(tween(120)) }, label = "act") { m ->
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    when (m) {
                        0 -> Round("stop", Ink.Rupture, { session?.let { c.v.send("abort", "tab" to it.id) } }) { StopIcon(p.bg) }
                        1 -> {
                            Box(Modifier.press { take()?.let(onSend) }.padding(horizontal = 8.dp, vertical = 6.dp)) { T("queue", size = 14.sp, weight = Medium, color = p.mute) }
                            Round("send", p.fg, { take()?.let { text -> session?.let { c.v.send("steer", "tab" to it.id, "text" to text) } } }) { SendIcon(p.bg) }
                        }
                        else -> Round("send", if (value.text.isBlank() && cites.isEmpty()) p.rule else p.fg, { take()?.let(onSend) }) { SendIcon(p.bg) }
                    }
                }
            }
        }
    }
}

/** The box's one action, as on the desktop: a filled circle with its mark. */
@Composable
private fun Round(description: String, fill: Color, onClick: () -> Unit, icon: @Composable () -> Unit) =
    Box(
        Modifier.press(onClick = onClick).semantics { contentDescription = description }.size(36.dp).clip(Pill).background(fill),
        contentAlignment = Alignment.Center,
    ) { icon() }
