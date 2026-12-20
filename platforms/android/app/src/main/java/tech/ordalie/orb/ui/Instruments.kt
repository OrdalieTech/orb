package tech.ordalie.orb.ui

import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.*
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.BasicText
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size as GSize
import androidx.compose.ui.graphics.*
import androidx.compose.ui.graphics.drawscope.*
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.*
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.*
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import java.util.Locale
import kotlin.math.*
import kotlinx.coroutines.delay
import tech.ordalie.orb.core.Action
import tech.ordalie.orb.core.Tab
import tech.ordalie.orb.core.Trace
import tech.ordalie.orb.core.Window

/** The time every drawn value is read at; screenshots pin it so their clocks do not move. */
object Clock {
    var now: () -> Long = System::currentTimeMillis
}

/** Now, read again every [periodMs] while the app is on screen: off screen, nothing ticks. */
@Composable
fun rememberNow(periodMs: Long): State<Long> {
    val now = remember { mutableLongStateOf(Clock.now()) }
    val owner = LocalLifecycleOwner.current
    LaunchedEffect(periodMs, owner) {
        owner.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (true) {
                now.longValue = Clock.now()
                delay(periodMs - Clock.now() % periodMs)
            }
        }
    }
    return now
}

/** A running time: mm:ss under an hour, h:mm:ss above. */
fun clock(ms: Long): String {
    val s = (ms / 1000).coerceAtLeast(0)
    return if (s >= 3600) "%d:%02d:%02d".format(Locale.ROOT, s / 3600, s % 3600 / 60, s % 60) else "%02d:%02d".format(Locale.ROOT, s / 60, s % 60)
}

/** An age: now, 2m, 1h, 2d; empty when unknown. */
fun ago(ms: Long, now: Long = Clock.now()): String {
    if (ms <= 0) return ""
    val m = (now - ms) / 60_000L
    return when { m < 1 -> "now"; m < 60 -> "${m}m"; m < 1440 -> "${m / 60}h"; else -> "${m / 1440}d" }
}

/** A step's duration: 0.2s, 11.4s, 2m 05s. */
fun seconds(ms: Long): String = when {
    ms < 60_000 -> "%.1fs".format(Locale.ROOT, ms / 1000.0)
    else -> "%dm %02ds".format(Locale.ROOT, ms / 60_000, ms / 1000 % 60)
}

/** A countdown in words: 3 h 42 min, 12 min, 2 d 4 h. */
fun span(ms: Long): String {
    val m = (ms / 60_000).coerceAtLeast(0)
    return when {
        m >= 2880 -> "${m / 1440} d ${m % 1440 / 60} h"
        m >= 60 -> "${m / 60} h ${m % 60} min"
        else -> "$m min"
    }
}

/**
 * How a conversation stands, as its stamp says it. Stamps live in the log, the running pill and the
 * question takeover, never in front of a conversation in a list: lists say the state in words and ink.
 */
enum class Mark(val kanji: String, val word: String) {
    Working("作業中", "working"), Asking("問", "needs you"), Failed("失敗", "failed"),
    Approved("承認", "approved"), Done("完了", "done"), Idle("待機", "idle"),
}

/** Kanji on a filled block; a state change cross-fades. */
@Composable
fun Stamp(mark: Mark, modifier: Modifier = Modifier, height: Dp = 20.dp) =
    Crossfade(mark, modifier.semantics { contentDescription = mark.word }, motion(150), label = "stamp") { m ->
        val (fill, ink) = when (m) {
            Mark.Working -> p.amber to p.onAmber
            Mark.Asking -> p.rupture to Ink.White
            Mark.Failed -> p.crimson to Ink.White
            Mark.Approved -> p.active to p.panel
            Mark.Done, Mark.Idle -> p.sunk to p.meta
        }
        Box(Modifier.height(height).defaultMinSize(minWidth = height).clip(Soft).background(fill).padding(horizontal = 5.dp), contentAlignment = Alignment.Center) {
            BasicText(m.kanji, style = kanji(12.5.sp, ink))
        }
    }

/** A device: a diamond in its hue, this one in the ink. No number inside. */
@Composable
fun Diamond(color: Color, size: Dp = 8.dp, modifier: Modifier = Modifier) = Canvas(modifier.size(size)) {
    val c = this.size.width / 2
    drawPath(Path().apply { moveTo(c, 0f); lineTo(this@Canvas.size.width, c); lineTo(c, this@Canvas.size.height); lineTo(0f, c); close() }, color)
}

/** A key: a square-ish recessed block with its glyph. */
@Composable
fun Key(glyph: String, modifier: Modifier = Modifier, fill: Color = p.recessed, ink: Color = p.meta) =
    Box(modifier.height(20.dp).defaultMinSize(minWidth = 20.dp).clip(Soft).background(fill).padding(horizontal = 5.dp), contentAlignment = Alignment.Center) {
        BasicText(glyph, style = mono(12.sp, ink, Strong).copy(lineHeight = 1.em))
    }

/** A key and what it does: `⏎ send`. */
@Composable
fun Hint(glyph: String, word: String, modifier: Modifier = Modifier, fill: Color = p.recessed, ink: Color = p.faint) =
    Row(modifier, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
        Key(glyph, fill = fill, ink = if (ink == p.faint) p.meta else ink)
        T(word, size = Size.Caption, color = ink, lines = 1)
    }

/** A title card: squeezed kanji with its plain word beside it, on one baseline. */
@Composable
fun TitleCard(
    kanji: String, word: String, modifier: Modifier = Modifier, size: TextUnit = 34.sp, ink: Color = p.fg,
    wordSize: TextUnit = Size.Title, wordInk: Color = p.fg, wordWeight: androidx.compose.ui.text.font.FontWeight = Strong,
    trailing: @Composable RowScope.() -> Unit = {},
) = Row(modifier, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
    BasicText(kanji, Modifier.alignByBaseline(), style = kanji(size, ink))
    BasicText(word, Modifier.alignByBaseline(), style = type(wordSize, wordInk, wordWeight))
    trailing()
}

/** Numerals in the Light face, with a lowercase caption after them: `21:09 elapsed`. */
@Composable
fun Reading(value: String, caption: String, modifier: Modifier = Modifier, size: TextUnit = Size.Numeral, ink: Color = p.fg) =
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
        BasicText(value, Modifier.alignByBaseline(), style = mono(size, ink, Light).copy(letterSpacing = (-0.01).em))
        if (caption.isNotEmpty()) BasicText(caption, Modifier.alignByBaseline(), style = type(Size.Caption, p.meta))
    }

/** One stroke weight for every drawn value. */
private val Stroke125 = 1.25.dp

/** A trace's ink: amber while its conversation works, the ink while it waits on you, faint at rest. */
fun traceInk(state: String, pal: Palette) = when (state) { "working" -> pal.amber; "asking" -> pal.fg; else -> pal.faint }

/**
 * Now as a trace reads it, every [periodMs]. Under reduced motion only once per sample period
 * (ten seconds), so the trace steps when a sample is due instead of sliding.
 */
@Composable
fun rememberTraceNow(periodMs: Long): State<Long> = rememberNow(if (LocalReducedMotion.current) 10_000 else periodMs)

/** How many sample widths a trace has slid left since its newest sample: one per ten seconds, at most six. */
fun traceShift(trace: Trace, now: Long) = (now - trace.at).coerceIn(0, 60_000) / 10_000f

/** The line through a trace's points, smoothed as every trace is: cubic, its control points at mid x. */
fun traceCurve(pts: List<Offset>) = Path().apply {
    moveTo(pts[0].x, pts[0].y)
    for (i in 1 until pts.size) {
        val (x0, y0) = pts[i - 1]; val (x1, y1) = pts[i]; val mx = (x0 + x1) / 2
        cubicTo(mx, y0, mx, y1, x1, y1)
    }
}

/**
 * What a conversation streamed over the last ten minutes, newest on the right, over a track
 * baseline: amber while it works (a dot on the newest sample), the ink while it waits on you,
 * faint at rest. It slides left one sample width per ten seconds between the view's states.
 * Without samples nothing is drawn.
 */
@Composable
fun TraceLine(trace: Trace?, state: String, modifier: Modifier = Modifier) {
    if (trace == null || trace.cps.isEmpty()) { Box(modifier); return }
    val ink = traceInk(state, p)
    val live = state == "working"
    val track = p.track
    // Slow enough to cost nothing: a sample is a few pixels wide and takes ten seconds to cross.
    val now by rememberTraceNow(500)
    val shift = traceShift(trace, now)
    Canvas(modifier.clipToBounds().semantics { contentDescription = "output, last 10 min" }) {
        val stroke = Stroke125.toPx()
        val h = size.height
        val right = size.width - 3.dp.toPx()
        val step = right / 59f
        drawLine(track, Offset(0f, h - stroke / 2), Offset(right, h - stroke / 2), 1.dp.toPx())
        // Samples narrower than 2dp are averaged in bins from the newest back, so a small trace stays a line.
        val k = max(1, ceil(2.dp.toPx() / step).toInt())
        val bins = trace.cps.reversed().chunked(k) { it.average().toFloat() }.reversed()
        val top = bins.max().coerceAtLeast(30f)
        val n = bins.size
        val pts = bins.mapIndexed { i, cps -> Offset(right - (n - 1 - i) * step * k - shift * step, h - 2.dp.toPx() - cps / top * (h - 5.dp.toPx())) }
        drawPath(traceCurve(pts), ink, style = Stroke(stroke, cap = StrokeCap.Round, join = StrokeJoin.Round))
        if (live) drawCircle(ink, 2.4.dp.toPx(), pts.last())
    }
}

/** The traces Overview's activity field draws: each listed conversation's that has samples, with its state. None, no field. */
fun fieldTraces(listed: List<Pair<Tab, String>>): List<Pair<Trace, String>> =
    listed.mapNotNull { (t, state) -> t.trace?.takeIf { it.cps.isNotEmpty() }?.let { it to state } }

/**
 * Overview's activity field: the last ten minutes of output from every listed conversation on one
 * time axis and one scale (`N c/s`, the highest sample of all, top left), so their heights compare.
 * Registration crosses in `track` mark a column per minute and a row per quarter of the scale; a
 * ruler under the plot ticks every 10 s, longer each minute, with numerals every other minute.
 * Each trace steps plot width / 59 per sample, newest at the right, slides and is smoothed as a
 * trace is: working ones amber at 1.4 ending in a 4.8 dot, asking ones the ink at 1.4, the rest
 * faint at 1, drawn quiet first so the live ones sit on top. Hidden from accessibility: the rows
 * say the same in words.
 */
@Composable
fun ActivityField(traces: List<Pair<Trace, String>>, modifier: Modifier = Modifier) {
    val now by rememberTraceNow(250)
    val measurer = rememberTextMeasurer()
    val pal = p
    val label = mono(Size.Caption, pal.faint)
    // Quiet ones first, so the live ones draw on top.
    val order = remember(traces) { traces.sortedBy { (_, state) -> when (state) { "working" -> 2; "asking" -> 1; else -> 0 } } }
    Canvas(modifier.clipToBounds().clearAndSetSemantics {}) {
        val hair = 1.dp.toPx()
        val left = 4.dp.toPx()
        val right = size.width - 4.dp.toPx()
        val top = 16.dp.toPx()
        val bottom = size.height - 26.dp.toPx()
        val w = right - left
        val h = bottom - top
        val peak = max(order.maxOfOrNull { (t, _) -> t.cps.maxOrNull() ?: 0 } ?: 0, 1)
        val arm = 3.dp.toPx()
        for (c in 0..10) for (r in 0..4) {
            val x = left + w * c / 10
            val y = top + h * r / 4
            drawLine(pal.track, Offset(x - arm, y), Offset(x + arm, y), hair, StrokeCap.Round)
            drawLine(pal.track, Offset(x, y - arm), Offset(x, y + arm), hair, StrokeCap.Round)
        }
        drawText(measurer.measure("$peak c/s", label), topLeft = Offset(left, 0f))
        drawLine(pal.track, Offset(left, bottom), Offset(right, bottom), hair, StrokeCap.Round)
        for (t in 0..60) {
            val x = left + w * t / 60
            val minute = t % 6 == 0
            drawLine(if (minute) pal.faint else pal.track, Offset(x, bottom), Offset(x, bottom + (if (minute) 6 else 3).dp.toPx()), hair, StrokeCap.Round)
            if (t % 12 == 0) {
                val text = measurer.measure(if (t == 60) "now" else "-${10 - t / 6}", label)
                val at = when (t) { 0 -> x; 60 -> x - text.size.width; else -> x - text.size.width / 2f }
                drawText(text, topLeft = Offset(at, size.height - text.size.height))
            }
        }
        val step = w / 59
        for ((trace, state) in order) {
            if (trace.cps.isEmpty()) continue
            val n = trace.cps.size
            val shift = traceShift(trace, now) * step
            val pts = trace.cps.mapIndexed { i, v -> Offset(right - (n - 1 - i) * step - shift, bottom - v.toFloat() / peak * h) }
            val ink = traceInk(state, pal)
            val weight = if (state == "working" || state == "asking") 1.4.dp else 1.dp
            drawPath(traceCurve(pts), ink, style = Stroke(weight.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round))
            if (state == "working") drawCircle(ink, 2.4.dp.toPx(), pts.last())
        }
    }
}

/** A dial's arc colour: the ink below half, amber from half, red from [hot]. */
@Composable
fun arcInk(v: Float, hot: Float): Color = when { v >= hot -> p.rupture; v >= 0.5f -> p.amber; else -> p.fg }

private fun dialAngle(t: Float) = Math.toRadians(135.0 + 270.0 * t).toFloat()

/**
 * The context dial: a 270° arc open at the bottom. Small, a track, the value arc and a needle;
 * [large], 31 ticks (every fifth longer) lit up to the value, a needle and a centre dot. With no
 * value (just after a compaction) only the track shows.
 */
@Composable
fun Dial(value: Double?, size: Dp, modifier: Modifier = Modifier, large: Boolean = false) {
    val target = value?.toFloat()?.coerceIn(0f, 1f)
    val v by animateFloatAsState(target ?: 0f, motion(240), label = "dial")
    val track = p.track
    val fg = p.fg
    val ink = arcInk(target ?: 0f, 0.7f)
    Canvas(modifier.size(size).semantics { contentDescription = target?.let { "context ${(it * 100).roundToInt()}%" } ?: "context unknown" }) {
        val c = this.size.width / 2
        val stroke = Stroke125.toPx()
        fun at(r: Float, t: Float) = Offset(c + r * cos(dialAngle(t)), c + r * sin(dialAngle(t)))
        if (large) {
            val r1 = c - 1.dp.toPx()
            val r2 = c - this.size.width * 0.13f
            for (i in 0 until 31) {
                val t = i / 30f
                val r0 = if (i % 5 == 0) r2 - 4.dp.toPx() else r2
                drawLine(if (target != null && t <= v + 1e-4f) ink else track, at(r0, t), at(r1, t), stroke, StrokeCap.Round)
            }
            if (target != null) {
                drawLine(fg, Offset(c, c), at(r2 - 10.dp.toPx(), v), stroke, StrokeCap.Round)
                drawCircle(fg, 2.5.dp.toPx(), Offset(c, c))
            }
        } else {
            val r = c - 1.2.dp.toPx()
            val corner = Offset(c - r, c - r)
            val box = GSize(2 * r, 2 * r)
            drawArc(track, 135f, 270f, false, corner, box, style = Stroke(stroke, cap = StrokeCap.Round))
            if (target != null) {
                drawArc(ink, 135f, 270f * max(v, 0.001f), false, corner, box, style = Stroke(stroke, cap = StrokeCap.Round))
                drawLine(fg, Offset(c, c), at(r - 1.dp.toPx(), v), stroke, StrokeCap.Round)
            }
        }
    }
}

/** A plan window's used share, 0..1. */
fun used(w: Window) = ((100 - w.left) / 100).toFloat().coerceIn(0f, 1f)

/** The plan windows, shortest inside; those without a known length go outermost. */
fun orbitOrder(windows: List<Window>) = windows.sortedBy { if (it.span > 0) it.span else Long.MAX_VALUE }

/**
 * Plan orbits: an ellipse per window, shortest inside. From the top, clockwise, a bright arc for
 * the share used. [big] adds a tick at the top where the window starts with its name, a dot at the
 * arc's end and a hollow ring where now sits in the window (only when its length is known); the
 * mini form marks now with a dot. [drawn] is each orbit's drawn share, for the opening animation.
 */
@Composable
fun Orbits(windows: List<Window>, modifier: Modifier = Modifier, big: Boolean = false, drawn: List<Float> = emptyList()) {
    val ws = orbitOrder(windows)
    val now by rememberNow(60_000)
    val track = p.track
    val fg = p.fg
    val panel = p.panel
    val meta = p.meta
    val inks = ws.map { arcInk(used(it), 0.9f) }
    val measurer = rememberTextMeasurer()
    val label = mono(Size.Caption, meta)
    Canvas(modifier.semantics { contentDescription = "plan windows " + ws.joinToString { "${it.name} ${(used(it) * 100).roundToInt()}%" } }) {
        if (ws.isEmpty()) return@Canvas
        val stroke = Stroke125.toPx()
        val cx = size.width / 2
        val cy = size.height / 2
        // Room above the outer ring for its window name, beside the start tick.
        val outRx = cx - if (big) 12.dp.toPx() else 1.5.dp.toPx()
        val outRy = cy - if (big) 26.dp.toPx() else 1.5.dp.toPx()
        val inRx = outRx * if (big) 0.65f else 0.6f
        val inRy = outRy * if (big) 0.47f else 0.55f
        ws.forEachIndexed { i, w ->
            val f = if (ws.size == 1) 1f else i / (ws.size - 1f)
            val rx = if (ws.size == 1) outRx * 0.8f else inRx + (outRx - inRx) * f
            val ry = if (ws.size == 1) outRy * 0.8f else inRy + (outRy - inRy) * f
            fun pt(t: Float): Offset { val a = Math.toRadians(-90.0 + 360.0 * t); return Offset(cx + rx * cos(a).toFloat(), cy + ry * sin(a).toFloat()) }
            drawOval(track, Offset(cx - rx, cy - ry), GSize(rx * 2, ry * 2), style = Stroke(stroke))
            val share = used(w) * (drawn.getOrNull(i) ?: 1f)
            if (share > 0f) {
                val steps = max(2, (96 * share).roundToInt())
                val path = Path().apply { (0..steps).forEach { k -> val q = pt(share * k / steps); if (k == 0) moveTo(q.x, q.y) else lineTo(q.x, q.y) } }
                drawPath(path, inks[i], style = Stroke(if (big) 2.dp.toPx() else stroke, cap = StrokeCap.Round, join = StrokeJoin.Round))
                if (big) drawCircle(inks[i], 3.dp.toPx(), pt(share))
            }
            val start = w.resets - w.span
            val at = if (w.span > 0 && w.resets > 0) ((now - start).toFloat() / w.span).coerceIn(0f, 1f) else null
            if (big) {
                drawLine(fg, Offset(cx, cy - ry - 6.dp.toPx()), Offset(cx, cy - ry + 6.dp.toPx()), stroke, StrokeCap.Round)
                val text = measurer.measure(w.name, label)
                drawText(text, topLeft = Offset(cx - 10.dp.toPx() - text.size.width, cy - ry - 9.dp.toPx() - text.size.height))
                at?.let { val q = pt(it); drawCircle(panel, 4.5.dp.toPx(), q); drawCircle(fg, 4.5.dp.toPx(), q, style = Stroke(stroke)) }
            } else at?.let { drawCircle(fg, 1.6.dp.toPx(), pt(it)) }
        }
    }
}

/** A segment of a run: a step with its duration, or the one running and how long so far. */
data class Segment(val label: String, val ms: Long, val live: Boolean, val count: Int = 1)

/** The steps a run timeline spaces by duration: those timed (thoughts too), and the tool running once seen starting. */
fun segments(actions: List<Action>, now: Long): List<Segment> = actions.mapNotNull { a ->
    when {
        a.live && a.started > 0 -> Segment(a.did, (now - a.started).coerceAtLeast(0), true)
        !a.live && a.ms != null -> Segment(a.did, a.ms, false)
        else -> null
    }
}

/** Merges segments until each label has room: neighbours doing the same first, then the earliest into one. */
fun fit(segs: List<Segment>, room: (List<Segment>) -> Boolean): List<Segment> {
    var out = segs.fold(mutableListOf<Segment>()) { acc, s ->
        val last = acc.lastOrNull()
        if (last != null && last.label == s.label && !last.live && !s.live) acc[acc.lastIndex] = last.copy(ms = last.ms + s.ms, count = last.count + s.count) else acc += s
        acc
    }.toList()
    while (out.size > 1 && !room(out)) {
        val a = out[0]; val b = out[1]
        val n = a.count + b.count
        out = listOf(Segment("$n steps", a.ms + b.ms, b.live, n)) + out.drop(2)
    }
    return out
}

/** The most steps a run timeline draws: a longer run shows its last ones, arriving from the left. */
const val TimelineCap = 10

/**
 * A run timeline laid out from [x0] to [end]: its [segs] (merged until their labels fit), the x of
 * each node, and, when the run has more than [TimelineCap] steps, where the dashed run-in standing
 * for the earlier ones ends ([runIn], [lead] past [x0]; null when every step shows).
 */
class TimelineLayout(val segs: List<Segment>, val xs: List<Float>, val runIn: Float?)

fun layTimeline(raw: List<Segment>, x0: Float, end: Float, lead: Float, need: (Segment) -> Float): TimelineLayout {
    val cut = raw.size > TimelineCap
    val start = if (cut) x0 + lead else x0
    val segs = fit(if (cut) raw.takeLast(TimelineCap) else raw) { list -> list.sumOf { need(it).toDouble() } <= end - start }
    val mins = segs.map(need)
    val spare = max(0f, end - start - mins.sum())
    val sum = segs.sumOf { it.ms }.coerceAtLeast(1)
    val xs = mutableListOf(start)
    segs.forEachIndexed { i, s -> xs += xs.last() + mins[i] + spare * s.ms / sum }
    return TimelineLayout(segs, xs, if (cut) start else null)
}

/** A segment's ink on the line: amber while it runs, `meta` once done. */
fun timelineInk(s: Segment, pal: Palette) = if (s.live) pal.amber else pal.meta

/**
 * How high the running step's segment has climbed, in dp, among the steps drawn: nothing until it
 * has taken twice the median of the finished ones, then up to 8 by eight times. Nothing when no
 * step runs or none has finished.
 */
fun overrun(steps: List<Segment>): Float {
    val live = steps.lastOrNull { it.live } ?: return 0f
    val done = steps.filter { !it.live }.map { it.ms }.sorted()
    if (done.isEmpty()) return 0f
    val ratio = live.ms / max(done[done.size / 2].toDouble(), 1.0)
    return if (ratio <= 2) 0f else (min(1.0, (ratio - 2) / 6) * 8).toFloat()
}

/**
 * The run timeline across the top of an opened step list: one line at 11 in its 34, a node per
 * step boundary spaced by duration (each segment at least as wide as its label), `verb 0.2s` under
 * each. The end node is filled `active` once the group finished; while it runs, the last segment
 * grows in amber and ends in an amber dot, and climbs as it outlasts the finished steps drawn
 * ([overrun]): a quadratic to its end raised by the climb, its control point 35% of the segment
 * back from the end on the line, the dot riding its end. A new node appears with a 120 ms fade and
 * scale from 0.6. It draws at most the last [TimelineCap] steps: a longer run arrives from the left
 * as a 28dp dashed run-in in `meta` (2 on, 3 off), the step list below keeping every step. Nothing
 * without timings. [ground] is what it sits on, the hollow nodes' fill.
 */
@Composable
fun RunTimeline(actions: List<Action>, live: Boolean, modifier: Modifier = Modifier, ground: Color = p.panel) {
    val now by rememberNow(if (live) 250 else 3_600_000)
    val raw = segments(actions, now)
    if (raw.isEmpty()) return
    val measurer = rememberTextMeasurer()
    val labelStyle = mono(12.5.sp, p.faint)
    val pal = p
    val track = p.track; val meta = p.meta; val fg = p.fg; val amber = p.amber; val active = p.active
    val appear = remember { Animatable(1f) }
    var seen by remember { mutableIntStateOf(raw.size) }
    val reduced = LocalReducedMotion.current
    LaunchedEffect(raw.size) { if (raw.size > seen && !reduced) { appear.snapTo(0f); appear.animateTo(1f, tween(120, easing = Motion.Out)) }; seen = raw.size }
    val density = LocalDensity.current
    BoxWithConstraints(modifier.fillMaxWidth().height(34.dp).semantics { contentDescription = "run timeline ${seconds(raw.sumOf { it.ms })}" }) {
        val width = with(density) { maxWidth.toPx() }
        Canvas(Modifier.fillMaxSize()) {
            val stroke = Stroke125.toPx()
            val x0 = 4.dp.toPx()
            val end = width - 4.dp.toPx()
            // Low enough in the 34 for a climbing step and its dot to stay inside.
            val y = 11.dp.toPx()
            fun label(s: Segment) = "${s.label} ${seconds(s.ms)}"
            fun need(s: Segment) = measurer.measure(label(s), labelStyle).size.width + 12.dp.toPx()
            val lay = layTimeline(raw, x0, end, 28.dp.toPx(), ::need)
            val segs = lay.segs
            val xs = lay.xs
            val running = segs.last().live
            // Measured on the steps drawn, before merging for labels, as the step list shows them.
            val rise = if (running) overrun(raw.takeLast(TimelineCap)).dp.toPx() else 0f
            lay.runIn?.let { to ->
                drawLine(meta, Offset(0f, y), Offset(to, y), stroke, StrokeCap.Butt, PathEffect.dashPathEffect(floatArrayOf(2.dp.toPx(), 3.dp.toPx())))
            }
            drawLine(track, Offset(xs.first(), y), Offset(if (rise > 0f) xs[xs.lastIndex - 1] else xs.last(), y), stroke, StrokeCap.Round)
            segs.forEachIndexed { i, s ->
                val a = xs[i]
                val b = xs[i + 1]
                if (s.live && rise > 0f) {
                    drawPath(Path().apply { moveTo(a, y); quadraticTo(b - (b - a) * 0.35f, y, b, y - rise) }, timelineInk(s, pal), style = Stroke(stroke, cap = StrokeCap.Round))
                } else {
                    drawLine(timelineInk(s, pal), Offset(a, y), Offset(b, y), stroke, StrokeCap.Round)
                }
                val text = measurer.measure(label(s), labelStyle)
                drawText(text, topLeft = Offset((a + b) / 2 - text.size.width / 2, size.height - 2.dp.toPx() - text.size.height))
            }
            xs.forEachIndexed { i, x ->
                val last = i == xs.lastIndex
                val grow = if (i == xs.lastIndex - (if (running) 1 else 0)) appear.value else 1f
                val k = 0.6f + 0.4f * grow
                when {
                    last && running -> drawCircle(amber, 2.6.dp.toPx(), Offset(x, y - rise))
                    last && !live -> drawCircle(active.copy(alpha = grow), 3.dp.toPx() * k, Offset(x, y))
                    else -> {
                        drawCircle(ground.copy(alpha = grow), 2.4.dp.toPx() * k, Offset(x, y))
                        drawCircle(fg.copy(alpha = grow), 2.4.dp.toPx() * k, Offset(x, y), style = Stroke(stroke))
                    }
                }
            }
        }
    }
}

/**
 * A stop of the route: its caption, its value, and what its ring holds: the device's [dot] in its
 * hue, or the reasoning's [needle] (0 at the lowest level, 1 at the highest; null, none).
 */
class Stop(val caption: String, val value: String, val dot: Color? = null, val needle: Float? = null, val open: () -> Unit)

/** A stop's place across the route: its left edge and width, its ring on its centre. */
data class RouteSlot(val left: Float, val width: Float) {
    val centre: Float get() = left + width / 2
}

/** The order in which stops give way when the route is too narrow: model, folder, device, reasoning. */
private val GiveWay = listOf(2, 1, 0, 3)

/**
 * Where the route's stops go across [width], from each stop's natural width (the wider of its
 * caption and value). While every stop fits its share they stand on an equal pitch. Otherwise each
 * takes its natural width and the gaps share what is left, at least [minGap]; when even that
 * overflows, the model gives way first, then the folder, the device and the reasoning, each down
 * to [minWidth] at most, its value cut at its end.
 */
fun routeSlots(natural: List<Float>, width: Float, minGap: Float, minWidth: Float): List<RouteSlot> {
    val n = natural.size
    if (n == 0) return emptyList()
    val pitch = width / n
    if (natural.all { it <= pitch }) return List(n) { RouteSlot(pitch * it, pitch) }
    val widths = natural.toMutableList()
    var over = widths.sum() + minGap * (n - 1) - width
    for (i in GiveWay) {
        if (i >= n || over <= 0f) continue
        val give = min(over, max(0f, widths[i] - minWidth))
        widths[i] -= give
        over -= give
    }
    val gap = if (n > 1) max(minGap, (width - widths.sum()) / (n - 1)) else 0f
    var x = 0f
    return widths.map { w -> RouteSlot(x, w).also { x += w + gap } }
}

/** How high a hop rises over the [span] it draws: 5%, kept between [low] and [high] (4 and 8 dp). */
fun hopHeight(span: Float, low: Float, high: Float) = (span * 0.05f).coerceIn(low, high)

private val CaptionRow = 16.dp
private val Lane = 22.dp
private val LaneGap = 6.dp
private val RingRadius = 7.dp
/** The amber orbit around the ⇥ stop; the hops step back to clear it. */
private val OrbitSize = DpSize(32.dp, 13.dp)
/** How far a hop stops short of a ring or the orbit. */
private val HopGap = 3.dp

/**
 * The route a new message takes, read like a hardware panel: device, folder, model and reasoning as
 * stops on one hairline that hops from ring to ring, each stop its lowercase caption in Term Curly,
 * its ring and its value. The line and every ring share one ink (`faint`) and one 1dp stroke; each
 * hop stops 3dp short of the rings it joins. Only values carry colour: the device's dot in its hue
 * and the reasoning's needle. The [focus] stop (amber, inside a tilted amber orbit) shows only once
 * ⇥ has moved through the route, so touch never sees an arbitrary stop highlighted. Each stop is a
 * control.
 */
@Composable
fun Route(stops: List<Stop>, focus: Int?, modifier: Modifier = Modifier, valueSize: TextUnit = Size.Item) {
    if (stops.isEmpty()) return
    val ink = p.faint; val fg = p.fg; val amber = p.amber; val onAmber = p.onAmber
    var centres by remember { mutableStateOf(emptyList<Float>()) }
    val appear = remember { Animatable(1f) }
    val reduced = LocalReducedMotion.current
    LaunchedEffect(focus) {
        if (focus != null && !reduced) { appear.snapTo(0f); appear.animateTo(1f, tween(120, easing = Motion.Out)) } else appear.snapTo(1f)
    }
    val sweeps = stops.mapIndexed { i, s -> key(i) { animateFloatAsState(s.needle ?: 0f, motion(200), label = "needle") } }
    Layout(
        content = {
            stops.forEach { s ->
                Column(
                    Modifier.press(onClick = s.open).semantics { contentDescription = "${s.caption} ${s.value}" },
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Box(Modifier.height(CaptionRow), contentAlignment = Alignment.Center) {
                        BasicText(s.caption, Modifier.wrapContentHeight(unbounded = true), mono(Size.Caption, ink), maxLines = 1, softWrap = false)
                    }
                    Spacer(Modifier.height(LaneGap + Lane + LaneGap))
                    BasicText(s.value, style = type(valueSize, fg), maxLines = 1, softWrap = false, overflow = TextOverflow.Ellipsis)
                }
            }
        },
        modifier = modifier.fillMaxWidth().drawBehind {
            val xs = centres
            if (xs.size != stops.size) return@drawBehind
            val stroke = 1.dp.toPx()
            val r = RingRadius.toPx()
            val y = (CaptionRow + LaneGap + Lane / 2).toPx()
            val grow = appear.value
            // The focused stop's clearance grows from its ring's to its orbit's as the orbit appears.
            fun clear(i: Int) = HopGap.toPx() + if (i == focus) r + (OrbitSize.width.toPx() / 2 - r) * grow else r
            val hops = Path()
            for (i in 0 until xs.size - 1) {
                val x0 = xs[i] + clear(i)
                val x1 = xs[i + 1] - clear(i + 1)
                if (x1 <= x0) continue
                // A quadratic curve peaks at half its control point's offset.
                val h = hopHeight(x1 - x0, 4.dp.toPx(), 8.dp.toPx())
                hops.moveTo(x0, y)
                hops.quadraticTo((x0 + x1) / 2, y - 2 * h, x1, y)
            }
            drawPath(hops, ink, style = Stroke(stroke, cap = StrokeCap.Round))
            stops.forEachIndexed { i, s ->
                val c = Offset(xs[i], y)
                val on = i == focus
                if (on) drawCircle(amber, r, c) else drawCircle(ink, r - stroke / 2, c, style = Stroke(stroke))
                s.dot?.let { drawCircle(if (on) onAmber else it, 2.dp.toPx(), c) }
                if (s.needle != null) {
                    val a = dialAngle(sweeps[i].value)
                    val len = r - 2.5.dp.toPx()
                    drawLine(if (on) onAmber else fg, c, Offset(c.x + len * cos(a), c.y + len * sin(a)), Stroke125.toPx(), StrokeCap.Round)
                }
                if (on) {
                    val o = OrbitSize.toSize()
                    val k = 0.8f + 0.2f * grow
                    withTransform({ rotate(-20f, c); scale(k, k, c) }) {
                        drawOval(amber.copy(alpha = grow), Offset(c.x - o.width / 2, c.y - o.height / 2), o, style = Stroke(stroke))
                    }
                }
            }
        },
    ) { measurables, constraints ->
        val minGap = 12.dp.toPx()
        val natural = measurables.map { it.maxIntrinsicWidth(Constraints.Infinity).toFloat() }
        val width = if (constraints.hasBoundedWidth) constraints.maxWidth.toFloat() else natural.sum() + minGap * (natural.size - 1)
        val slots = routeSlots(natural, width, minGap, 56.dp.toPx())
        val placeables = measurables.mapIndexed { i, m -> m.measure(Constraints.fixedWidth(slots[i].width.roundToInt().coerceAtLeast(0))) }
        centres = slots.map { it.centre }
        layout(width.roundToInt(), placeables.maxOf { it.height }) {
            placeables.forEachIndexed { i, pl -> pl.place(slots[i].left.roundToInt(), 0) }
        }
    }
}

/** The reasoning level as bars, one per level the model takes, lit up to the current one. */
@Composable
fun Levels(levels: List<String>, level: String, modifier: Modifier = Modifier) {
    if (levels.isEmpty()) return
    val at = levels.indexOf(level)
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(2.dp), verticalAlignment = Alignment.Bottom) {
        levels.forEachIndexed { i, l -> Box(Modifier.size(3.dp, (4 + 3 * i).coerceAtMost(13).dp).background(if (i <= at && l != "off") p.fg else p.track)) }
    }
}
