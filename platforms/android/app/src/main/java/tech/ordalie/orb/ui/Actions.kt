package tech.ordalie.orb.ui

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import androidx.activity.compose.BackHandler
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.dropShadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.shadow.Shadow
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.DpOffset
import androidx.compose.ui.unit.dp
import kotlin.math.roundToInt
import kotlinx.coroutines.delay
import tech.ordalie.orb.core.Block
import tech.ordalie.orb.core.Row
import tech.ordalie.orb.core.Span

/** A message's text as it reads, without its markup. */
fun plainText(spans: List<Span>): String = spans.joinToString("") { it.text }

/** A table as tab-separated text, a line per row, so it pastes into a sheet as cells. */
fun tableText(rows: List<List<List<Span>>>): String =
    rows.joinToString("\n") { row -> row.joinToString("\t") { cell -> plainText(cell).replace('\t', ' ').replace('\n', ' ').trim() } }

/** What a block says as plain text: its words, its code, its table, the blocks of a quote. */
fun blockText(b: Block): String = when (b.type) {
    "code", "art" -> b.text
    "table" -> tableText(b.rows)
    "quote" -> b.blocks.joinToString("\n") { blockText(it) }
    "image" -> b.text.ifEmpty { b.src }
    else -> plainText(b.spans)
}

/** Spans back to markdown: bold, italic, struck, code and links as they were written. */
fun spansMarkdown(spans: List<Span>): String = spans.joinToString("") { s ->
    var t = s.text
    if (s.code) t = "`$t`"
    if (s.bold) t = "**$t**"
    if (s.italic) t = "*$t*"
    if (s.strike) t = "~~$t~~"
    if (s.href.isNotEmpty()) t = "[$t](${s.href})"
    t
}

/** A block as markdown. */
fun blockMarkdown(b: Block): String = when (b.type) {
    "h" -> "#".repeat(b.level.coerceIn(1, 6)) + " " + spansMarkdown(b.spans)
    "li" -> "  ".repeat(b.depth) + (if (b.mark.isEmpty() || b.mark == "·" || b.mark == "•") "-" else b.mark) + " " + spansMarkdown(b.spans)
    "quote" -> b.blocks.joinToString("\n\n") { blockMarkdown(it) }.lines().joinToString("\n") { if (it.isEmpty()) ">" else "> $it" }
    "code", "art" -> "```" + b.lang + "\n" + b.text.trimEnd('\n') + "\n```"
    "table" -> b.rows.mapIndexed { i, row ->
        val line = "| " + row.joinToString(" | ") { spansMarkdown(it).replace("|", "\\|") } + " |"
        if (i == 0) line + "\n|" + row.joinToString("|") { " --- " } + "|" else line
    }.joinToString("\n")
    "image" -> "![${b.text}](${b.src})"
    "rule" -> "---"
    else -> spansMarkdown(b.spans)
}

/** A whole answer as markdown: its blocks in order, list items line by line, the rest a blank line apart. */
fun answerMarkdown(rows: List<Row>): String {
    val blocks = rows.mapNotNull { r -> r.block?.takeIf { r.kind == "md" } }
    return buildString {
        blocks.forEachIndexed { i, b ->
            if (i > 0) append(if (b.type == "li" && blocks[i - 1].type == "li") "\n" else "\n\n")
            append(blockMarkdown(b))
        }
    }
}

/** Text as a markdown quote, ready for a reply under it. */
fun quoted(text: String): String = text.trim().lines().joinToString("\n") { if (it.isBlank()) ">" else "> $it" } + "\n\n"

/** Puts [text] on the clipboard, quietly: the menu says `copied` in place. */
fun Context.clip(text: String) = getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText("orb", text))

/** Hands [text] to the system's share sheet. */
fun Context.share(text: String) = startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text), null))

/** One action of a message's menu; [copies] when it puts something on the clipboard, so `copied` shows. */
class MessageAction(val label: String, val copies: Boolean = false, val run: () -> Unit)

/** A menu asked for: where the finger was (root coordinates) and what it offers. */
class Held(val at: Offset, val actions: List<MessageAction>)

/** The log's message menu; null where a long press does something else (outside the log, or while text is selectable). */
val LocalMessageMenu = staticCompositionLocalOf<((Held) -> Unit)?> { null }

/**
 * Opens the message menu on a long press, with a tick of haptics; [actions] are built when held.
 * Taps go on to what is under the finger (a link opens), and a drag scrolls.
 */
@Composable
fun Modifier.held(actions: () -> List<MessageAction>): Modifier {
    val open = LocalMessageMenu.current ?: return this
    val haptic = LocalHapticFeedback.current
    val latest by rememberUpdatedState(actions)
    val menu by rememberUpdatedState(open)
    var coords by remember { mutableStateOf<LayoutCoordinates?>(null) }
    return onGloballyPositioned { coords = it }.pointerInput(Unit) {
        detectTapGestures(onLongPress = { at ->
            val where = coords?.takeIf { it.isAttached } ?: return@detectTapGestures
            haptic.performHapticFeedback(HapticFeedbackType.LongPress)
            menu(Held(where.localToRoot(at), latest()))
        })
    }
}

/**
 * Where a conversation's log offers its message menus: a long press on a message opens a panel at
 * the finger (one fill step up, the panels' hairline edge and two-layer shadow), its
 * actions one per row. It opens in 160 ms from its anchor (scale 0.98 and fade, cut under reduced
 * motion); a tap elsewhere or back closes it. An action that copies says `copied` there for 1.2 s.
 */
@Composable
fun MessageMenuHost(modifier: Modifier = Modifier, open: (Boolean) -> Unit = {}, content: @Composable BoxScope.() -> Unit) {
    var held by remember { mutableStateOf<Held?>(null) }
    var copied by remember { mutableStateOf<Offset?>(null) }
    var origin by remember { mutableStateOf(Offset.Zero) }
    BackHandler(held != null) { held = null }
    DisposableEffect(held != null) { open(held != null); onDispose { open(false) } }
    Box(modifier.onGloballyPositioned { origin = it.positionInRoot() }) {
        CompositionLocalProvider(LocalMessageMenu provides { h -> copied = null; held = h }) { content() }
        held?.let { h ->
            Box(Modifier.matchParentSize().pointerInput(h) { detectTapGestures { held = null } })
            Anchored(h.at - origin) { MenuPanel(h) { a -> held = null; a.run(); if (a.copies) copied = h.at } }
        }
        copied?.let { at ->
            LaunchedEffect(at) { delay(1_200); copied = null }
            Anchored(at - origin) {
                T("copied", Modifier.dropShadow(Capsule, Shadow(radius = 8.dp, color = Color.Black, offset = DpOffset(0.dp, 2.dp), alpha = 0.06f)).clip(Capsule).background(p.float)
                    .padding(horizontal = 14.dp, vertical = 7.dp).semantics { contentDescription = "copied" }, size = Size.Secondary, color = p.fg, lines = 1)
            }
        }
    }
}

@Composable
private fun MenuPanel(h: Held, pick: (MessageAction) -> Unit) {
    val dark = p.dark
    val reduced = LocalReducedMotion.current
    val shown = remember(h) { Animatable(if (reduced) 1f else 0f) }
    LaunchedEffect(h) { if (!reduced) shown.animateTo(1f, tween(160, easing = Motion.Out)) }
    Column(
        Modifier.width(232.dp)
            .graphicsLayer { alpha = shown.value; val k = 0.98f + 0.02f * shown.value; scaleX = k; scaleY = k; transformOrigin = androidx.compose.ui.graphics.TransformOrigin(0f, 0f) }
            .dropShadow(Card, Shadow(radius = 6.dp, color = Color.Black, offset = DpOffset(0.dp, 2.dp), alpha = if (dark) 0.4f else 0.06f))
            .dropShadow(Card, Shadow(radius = 24.dp, color = Color.Black, offset = DpOffset(0.dp, 8.dp), alpha = if (dark) 0.5f else 0.10f))
            .clip(Card).background(p.float)
            .border(1.dp, if (dark) Color.White.copy(alpha = 0.08f) else Color.Black.copy(alpha = 0.09f), Card)
            .semantics { contentDescription = "message actions" }
            .padding(vertical = 4.dp),
    ) {
        h.actions.forEach { a ->
            Row(Modifier.fillMaxWidth().height(44.dp).press { pick(a) }.padding(horizontal = 16.dp), verticalAlignment = Alignment.CenterVertically) {
                T(a.label, size = Size.Reading, color = p.fg, lines = 1)
            }
        }
    }
}

/** Places [content] with its top left at [at], kept inside the box, above the point when there is no room below. */
@Composable
private fun Anchored(at: Offset, content: @Composable () -> Unit) = Layout(content, Modifier.fillMaxSize()) { measurables, constraints ->
    val pl = measurables.first().measure(Constraints(maxWidth = constraints.maxWidth, maxHeight = constraints.maxHeight))
    val w = constraints.maxWidth
    val h = constraints.maxHeight
    val gap = 8.dp.roundToPx()
    val x = at.x.roundToInt().coerceIn(gap, (w - pl.width - gap).coerceAtLeast(gap))
    val below = at.y.roundToInt() + gap
    val y = if (below + pl.height <= h - gap) below else (at.y.roundToInt() - gap - pl.height).coerceAtLeast(gap)
    layout(w, h) { pl.place(x, y) }
}
