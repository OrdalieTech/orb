package tech.ordalie.orb.ui

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size as Box2
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.PathParser
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.toggleableState
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.em
import androidx.compose.ui.unit.sp

// Settings' parts (docs/DESIGN.md, "Settings (設定)"): a page with its kanji title card, groups of
// rows on a tonal fill 2dp apart, and the controls a row ends with. No outlines, no hairlines.

/** A group's rows: `raised` on the light panes, `recessed` on the dark. */
val groupFill: Color @Composable get() = if (p.dark) p.recessed else p.raised
/** A control's slot on a row: `recessed` on light, `sunk` on dark, one step from the row under it. */
private val slotFill: Color @Composable get() = if (p.dark) p.sunk else p.recessed

/** The rows' type: the label in Orb Sans 14, a control's value in Term Curly 12.5. */
private val ControlSize = 12.5.sp

/**
 * A section's page: back, its kanji title card and name, an optional line under them, an action at
 * right, then [content] scrolling (groups, usually). [scroll] false leaves the scrolling to it.
 */
@Composable
fun ColumnScope.SettingsPage(
    c: Ctx, kanji: String, name: String, sub: String = "", scroll: Boolean = true,
    right: @Composable RowScope.() -> Unit = {}, content: @Composable ColumnScope.() -> Unit,
) {
    SettingsHead(c, kanji, name, sub, right)
    Column(
        Modifier.weight(1f).fillMaxWidth().then(if (scroll) Modifier.verticalScroll(rememberScrollState()) else Modifier)
            .padding(start = 12.dp, end = 12.dp, top = 4.dp, bottom = 24.dp),
        content = content,
    )
}

/** A page's head: back and an action at right, then its kanji title card and name, and a line under them. */
@Composable
fun SettingsHead(c: Ctx, kanji: String, name: String, sub: String = "", right: @Composable RowScope.() -> Unit = {}) = Column {
    Row(Modifier.fillMaxWidth().padding(start = 4.dp, top = 4.dp, end = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        IconButton("back", onClick = c.nav::back) { BackIcon(p.fg, size = 18.dp) }
        Spacer(Modifier.weight(1f))
        right()
    }
    TitleCard(kanji, name, Modifier.padding(start = 20.dp, end = Margin, top = 2.dp))
    if (sub.isNotEmpty()) T(sub, Modifier.padding(start = 20.dp, end = Margin, top = 6.dp), size = Size.Secondary, color = p.meta, lines = 2)
}

/** A group: its lowercase caption in `faint`, then its rows 2dp apart, the whole radius 6; [note] in `meta` under it. */
@Composable
fun SetGroup(caption: String = "", note: String = "", content: @Composable ColumnScope.() -> Unit) {
    if (caption.isNotEmpty()) T(caption, Modifier.padding(start = 4.dp, top = 18.dp, bottom = 6.dp), size = Size.Secondary, color = p.faint, lines = 1)
    else Spacer(Modifier.height(14.dp))
    Column(Modifier.fillMaxWidth().clip(Bubble), verticalArrangement = Arrangement.spacedBy(Gap), content = content)
    if (note.isNotEmpty()) T(note, Modifier.padding(start = 4.dp, end = 4.dp, top = 8.dp), size = Size.Caption, color = p.meta)
}

/**
 * A row, at least 48 high on its group's fill: [mark] in front (a device's diamond), the label in
 * Orb Sans 14 ([labelInk]; [mono] for a name the machine gave), an optional one-line [explain] in
 * 12.5 `meta` under it ([rich] when part of it takes another ink), the [control] at right. A row
 * with [onClick] presses, [onLong] holds.
 */
@Composable
fun SetRow(
    label: String, explain: String = "", modifier: Modifier = Modifier, labelInk: Color = p.fg, explainInk: Color = p.meta, mono: Boolean = false,
    rich: androidx.compose.ui.text.AnnotatedString? = null,
    strong: Boolean = false, mark: (@Composable () -> Unit)? = null, onLong: (() -> Unit)? = null, onClick: (() -> Unit)? = null,
    control: @Composable RowScope.() -> Unit = {},
) = Row(
    modifier.fillMaxWidth().heightIn(min = 48.dp).background(groupFill)
        .then(if (onClick != null || onLong != null) Modifier.press(onLong = onLong) { onClick?.invoke() } else Modifier)
        .padding(horizontal = 14.dp, vertical = 8.dp),
    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp),
) {
    if (mark != null) mark()
    Column(Modifier.weight(1f)) {
        T(label, size = Size.Item, color = labelInk, weight = if (strong) Strong else Regular, lines = 1, mono = mono)
        if (rich != null) BasicText(rich, Modifier.padding(top = 1.dp), style = type(Size.Secondary, explainInk), maxLines = 2, overflow = androidx.compose.ui.text.style.TextOverflow.Ellipsis)
        else if (explain.isNotEmpty()) T(explain, Modifier.padding(top = 1.dp), size = Size.Secondary, color = explainInk, lines = 2)
    }
    control()
}

/** A row's shape inside a group laid out row by row (a lazy list): only the group's ends are rounded. */
fun groupShape(i: Int, n: Int): androidx.compose.ui.graphics.Shape = when {
    n == 1 -> Bubble
    i == 0 -> RoundedCornerShape(topStart = 6.dp, topEnd = 6.dp)
    i == n - 1 -> RoundedCornerShape(bottomStart = 6.dp, bottomEnd = 6.dp)
    else -> androidx.compose.ui.graphics.RectangleShape
}

/** A value at a row's end in Term Curly: a count, a state ([ink] red when it needs you), a `›` for a page. */
@Composable
fun SetValue(text: String, ink: Color = p.faint) = T(text, size = ControlSize, color = ink, lines = 1, mono = true)

/** Segmented keys for two to four short choices, in Term Curly 12.5: the chosen one filled `fg`. */
@Composable
fun Segmented(options: List<String>, chosen: String, modifier: Modifier = Modifier, label: (String) -> String = { it }, pick: (String) -> Unit) {
    val ground = groupFill
    Row(modifier.clip(Pane).background(slotFill).padding(2.dp), horizontalArrangement = Arrangement.spacedBy(2.dp)) {
        options.forEach { o ->
            val on = o == chosen
            val fill by animateColorAsState(if (on) p.fg else Color.Transparent, motion(120), label = "segment")
            Box(
                Modifier.clip(Soft).background(fill).press { if (!on) pick(o) }.semantics { selected = on; role = Role.Tab }
                    .padding(horizontal = 10.dp, vertical = 4.dp),
                contentAlignment = Alignment.Center,
            ) {
                BasicText(label(o), style = mono(ControlSize, if (on) ground else p.meta).copy(lineHeight = 1.3.em))
            }
        }
    }
}

/** A dropdown key for a long list: its value in Term Curly on a slot, a chevron; [dot] a device's hue in front. */
@Composable
fun DropdownKey(value: String, modifier: Modifier = Modifier, dot: Color? = null, onClick: () -> Unit) =
    Row(
        modifier.heightIn(min = 30.dp).widthIn(max = 220.dp).clip(Pane).background(slotFill).press(onClick = onClick).padding(horizontal = 9.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (dot != null) Diamond(dot, 7.dp)
        T(value, Modifier.weight(1f, fill = false), size = ControlSize, color = p.mute, lines = 1, mono = true)
        ChevronIcon(IconDir.Down, p.meta, size = 10.dp)
    }

/** An action as a key: its word in Term Curly on a slot, radius 2. */
@Composable
fun ActionKey(label: String, modifier: Modifier = Modifier, ink: Color = p.mute, enabled: Boolean = true, onClick: () -> Unit) =
    Box(modifier.heightIn(min = 30.dp).clip(Soft).background(slotFill).press(enabled = enabled, onClick = onClick).padding(horizontal = 10.dp), contentAlignment = Alignment.Center) {
        T(label, size = ControlSize, color = if (enabled) ink else p.faint, lines = 1, mono = true)
    }

/**
 * A square switch, 34×18 radius 3 with a 12dp radius-2 knob: on, the track `fg` and the knob the
 * row's fill at its right; off, the track a slot and the knob `meta` at its left.
 */
@Composable
fun SquareSwitch(on: Boolean, enabled: Boolean = true, description: String = "", toggle: () -> Unit) {
    val ground = groupFill
    val track by animateColorAsState(if (on) p.fg else slotFill, motion(120), label = "switchTrack")
    val knob by animateColorAsState(if (on) ground else p.meta, motion(120), label = "switchKnob")
    val at by animateDpAsState(if (on) 16.dp else 0.dp, motion(120), label = "switchKnobAt")
    Box(
        Modifier.size(34.dp, 18.dp).clip(RoundedCornerShape(3.dp)).background(track).press(enabled = enabled, onClick = toggle)
            .semantics { toggleableState = ToggleableState(on); role = Role.Switch; if (description.isNotEmpty()) contentDescription = description }
            .padding(3.dp),
        contentAlignment = Alignment.CenterStart,
    ) {
        Box(Modifier.offset(x = at).size(12.dp).clip(Soft).background(knob))
    }
}

/** Keys at a row's end: each glyph on its own key (`ctrl`, `N`). */
@Composable
fun KeyRow(vararg glyphs: String) = Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
    glyphs.forEach { Key(it, fill = slotFill, ink = p.mute) }
}

/** Settings' sections, each with its kanji, name and monoline icon. */
enum class Section(val kanji: String, val word: String) {
    General("一般", "General"), Providers("接続", "Providers"), Usage("活動限界", "Usage"), Machines("端末", "Machines"),
    Plugins("拡張", "Plugins"), Mcp("連携", "MCP"), Mitosis("同期", "Mitosis"), Shortcuts("鍵盤", "Shortcuts"),
}

/** One stroke weight drawn on a 16 grid, as the prototype draws them. */
private val IconPaths = mapOf(
    Section.General to "M8 1.5v2M8 12.5v2M1.5 8h2M12.5 8h2M3.4 3.4l1.4 1.4M11.2 11.2l1.4 1.4M3.4 12.6l1.4-1.4M11.2 4.8l1.4-1.4",
    Section.Machines to "M6 13.5h4",
    Section.Mcp to "M6 10l4-4M7 4.5l1.5-1.5a2.5 2.5 0 0 1 3.5 3.5L10.5 8M9 11.5L7.5 13a2.5 2.5 0 0 1-3.5-3.5L5.5 8",
    Section.Shortcuts to "M5 9.5h6",
)

/** A section's 16dp monoline icon in [ink]. */
@Composable
fun SectionIcon(section: Section, ink: Color, modifier: Modifier = Modifier) = Canvas(modifier.size(16.dp)) {
    val u = size.width / 16f
    val line = Stroke(1.25f * u, cap = StrokeCap.Round, join = StrokeJoin.Round)
    fun at(x: Float, y: Float) = Offset(x * u, y * u)
    fun box(x: Float, y: Float, w: Float, h: Float, fill: Boolean = false) =
        drawRoundRect(ink, at(x, y), Box2(w * u, h * u), CornerRadius(u, u), style = if (fill) androidx.compose.ui.graphics.drawscope.Fill else line)
    fun dot(x: Float, y: Float) = drawCircle(ink, 0.7f * u, at(x, y))
    IconPaths[section]?.let { d -> drawPath(PathParser().parsePathString(d).toPath().apply { transform(androidx.compose.ui.graphics.Matrix().apply { scale(u, u) }) }, ink, style = line) }
    when (section) {
        Section.General -> drawCircle(ink, 2.4f * u, at(8f, 8f), style = line)
        Section.Providers -> { box(2f, 3f, 12f, 4f); box(2f, 9f, 12f, 4f); dot(5f, 5f); dot(5f, 11f) }
        Section.Usage -> { drawOval(ink, at(2f, 4.8f), Box2(12f * u, 6.4f * u), style = line); drawCircle(ink, u, at(12.6f, 9.6f)) }
        Section.Machines -> box(2f, 3f, 12f, 8f)
        Section.Plugins -> { box(2f, 2f, 5f, 5f); box(9f, 2f, 5f, 5f); box(2f, 9f, 5f, 5f); box(9f, 9f, 5f, 5f, fill = true) }
        Section.Mitosis -> { drawCircle(ink, 3.5f * u, at(5.5f, 8f), style = line); drawCircle(ink, 3.5f * u, at(10.5f, 8f), style = line) }
        Section.Shortcuts -> { box(1.5f, 4f, 13f, 8f); listOf(4f, 6.5f, 9f, 11.5f).forEach { dot(it, 7f) } }
        Section.Mcp -> {}
    }
}
