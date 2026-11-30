package tech.ordalie.orb.ui

import androidx.compose.animation.*
import androidx.compose.animation.core.*
import androidx.compose.foundation.*
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateCentroidSize
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.grid.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.*
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChanged
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.unit.*
import java.util.Locale
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import tech.ordalie.orb.core.*

/** The scopes a card and its conversation's page share, so that one grows out of the other. */
@OptIn(ExperimentalSharedTransitionApi::class)
class Morph(val shared: SharedTransitionScope, val scope: AnimatedVisibilityScope)

val LocalMorph = staticCompositionLocalOf<Morph?> { null }

/** Marks what shows conversation [key] in the overview and on its page: going from one to the other, it grows or shrinks between them. */
@OptIn(ExperimentalSharedTransitionApi::class)
@Composable
fun Modifier.morph(key: String): Modifier {
    val m = LocalMorph.current ?: return this
    return with(m.shared) { this@morph.sharedBounds(rememberSharedContentState(key), m.scope, boundsTransform = { _, _ -> spring(dampingRatio = 0.86f, stiffness = 420f) }) }
}

/**
 * Interactive two-finger pinch wrapper around the deck and overview:
 * pinching inward on a conversation shrinks it 1:1 with rounded card corners and a haptic detent
 * before handing off into the shared-element morph to Overview; pinching outward in Overview zooms
 * back into the active conversation. Single-finger scrolls and swipes pass through untouched.
 */
@Composable
fun PinchOverviewHost(
    overview: Boolean,
    enabled: Boolean,
    onOverviewChange: (Boolean) -> Unit,
    content: @Composable () -> Unit,
) {
    val scope = rememberCoroutineScope()
    val haptic = LocalHapticFeedback.current
    val pinchScale = remember { Animatable(1f) }
    val overviewState by rememberUpdatedState(overview)
    val enabledState by rememberUpdatedState(enabled)
    val onChangeState by rememberUpdatedState(onOverviewChange)

    // Normalize live pinch progress (0 = resting, 1 = full pinch) for the active direction.
    val s = pinchScale.value
    val deckProgress = if (!overview && s < 1f) ((1f - s) / 0.30f).coerceIn(0f, 1f) else 0f
    val overProgress = if (overview && s > 1f) ((s - 1f) / 0.32f).coerceIn(0f, 1f) else 0f
    val activeScale = when {
        !overview && s < 1f -> 1f - 0.22f * deckProgress
        !overview && s > 1f -> 1f + ((s - 1f) * 0.08f).coerceAtMost(0.04f) // gentle rubber-band
        overview && s > 1f -> 1f + 0.12f * overProgress
        overview && s < 1f -> 1f - ((1f - s) * 0.06f).coerceAtMost(0.03f)
        else -> 1f
    }
    val corner = (18f * deckProgress).dp
    val ruleColor = p.rule
    val bg = p.bg

    Box(
        Modifier
            .fillMaxSize()
            .background(bg)
            .pointerInput(Unit) {
                awaitEachGesture {
                    awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
                    var engaged = false
                    var cumZoom = 1f
                    var detentHit = false
                    var committed = false
                    var lastZoom = 1f
                    var lastTime = 0L
                    var velocity = 0f

                    while (true) {
                        val event = awaitPointerEvent(PointerEventPass.Initial)
                        val pressed = event.changes.count { it.pressed }
                        if (pressed == 0) break
                        if (!enabledState || pressed < 2) {
                            if (engaged) {
                                // One finger lifted after pinching: finalize immediately.
                                break
                            }
                            continue
                        }
                        val zoomDelta = event.calculateZoom()
                        val span = event.calculateCentroidSize(useCurrent = true)
                        if (zoomDelta == 1f || span <= 0f) continue
                        val nextZoom = (cumZoom * zoomDelta).coerceIn(0.55f, 1.55f)
                        val wantOverview = !overviewState
                        val towardsTarget = if (wantOverview) nextZoom < 1f else nextZoom > 1f
                        if (!engaged) {
                            if (abs(nextZoom - 1f) < 0.03f) {
                                cumZoom = nextZoom
                                continue
                            }
                            if (!towardsTarget) {
                                cumZoom = nextZoom
                                continue
                            }
                            engaged = true
                        }
                        val now = event.changes.firstOrNull()?.uptimeMillis ?: 0L
                        if (lastTime > 0L && now > lastTime) {
                            val dt = (now - lastTime) / 1000f
                            velocity = (nextZoom - lastZoom) / dt
                        }
                        lastZoom = nextZoom
                        lastTime = now
                        cumZoom = nextZoom
                        event.changes.forEach { if (it.positionChanged()) it.consume() }

                        val progress = if (wantOverview) ((1f - cumZoom) / 0.30f).coerceIn(0f, 1f)
                            else ((cumZoom - 1f) / 0.32f).coerceIn(0f, 1f)
                        if (progress >= 0.42f && !detentHit) {
                            detentHit = true
                            haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                        } else if (progress < 0.34f && detentHit) {
                            detentHit = false
                        }
                        scope.launch { pinchScale.snapTo(cumZoom) }

                        // Deep pinch commits seamlessly mid-gesture.
                        if (progress >= 0.88f) {
                            committed = true
                            onChangeState(wantOverview)
                            scope.launch { pinchScale.snapTo(1f) }
                            break
                        }
                    }

                    if (engaged && !committed) {
                        val wantOverview = !overviewState
                        val progress = if (wantOverview) ((1f - cumZoom) / 0.30f).coerceIn(0f, 1f)
                            else ((cumZoom - 1f) / 0.32f).coerceIn(0f, 1f)
                        val flick = if (wantOverview) velocity < -0.65f else velocity > 0.65f
                        if (progress >= 0.42f || (progress >= 0.22f && flick)) {
                            if (!detentHit) haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            onChangeState(wantOverview)
                            scope.launch { pinchScale.snapTo(1f) }
                        } else {
                            scope.launch {
                                pinchScale.animateTo(1f, spring(dampingRatio = 0.76f, stiffness = 460f))
                            }
                        }
                    }
                }
            },
    ) {
        Box(
            Modifier
                .fillMaxSize()
                .graphicsLayer {
                    scaleX = activeScale
                    scaleY = activeScale
                    alpha = 1f - 0.16f * overProgress
                    if (deckProgress > 0.01f) {
                        shape = RoundedCornerShape(corner)
                        clip = true
                        shadowElevation = (12f * deckProgress)
                    }
                }
                .then(
                    if (deckProgress > 0.01f) {
                        Modifier.border(1.dp, ruleColor.copy(alpha = deckProgress.coerceIn(0f, 1f)), RoundedCornerShape(corner))
                    } else Modifier,
                ),
        ) {
            content()
        }
    }
}

/**
 * Every open conversation at once, strictly in tab order, each a live digital-instrument tile:
 * channel hue stripe, status, recessed LCD output well, and token/context/cost telemetry.
 * Adapts columns and card height to tab count and screen width.
 */
@Composable
fun Overview(c: Ctx, done: () -> Unit) {
    val tabs = c.v.state.tabs
    val working = tabs.count { it.busy }
    val asking = tabs.count { it.ask != null }
    LaunchedEffect(Unit) { c.nav.fromOverview = false }
    // It opens on the conversation that was on screen.
    val grid = rememberLazyGridState(tabs.indexOfFirst { it.id == c.nav.open?.id }.coerceAtLeast(0))

    BoxWithConstraints(Modifier.fillMaxSize().background(p.bg)) {
        val wide = maxWidth >= 520.dp
        val columns = when {
            wide -> GridCells.Adaptive(196.dp)
            tabs.size <= 2 -> GridCells.Fixed(1)
            else -> GridCells.Fixed(2)
        }
        val tileHeight = when {
            wide -> if (tabs.size <= 4) 224.dp else 168.dp
            tabs.size <= 2 -> ((maxHeight - 108.dp) / tabs.size.coerceAtLeast(1)).coerceIn(190.dp, 300.dp)
            tabs.size <= 4 -> ((maxHeight - 112.dp) / 2).coerceIn(160.dp, 240.dp)
            tabs.size <= 6 -> ((maxHeight - 120.dp) / 3).coerceIn(124.dp, 168.dp)
            else -> 138.dp
        }
        val compact = tileHeight < 156.dp

        Column(Modifier.fillMaxSize()) {
            // Compact telemetry header bar
            Row(
                Modifier.fillMaxWidth().padding(horizontal = Margin, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                if (working > 0) TelemetryLoader(color = if (asking > 0) Ink.Rupture else p.fg, size = 11.dp)
                val summary = buildList {
                    add("${tabs.size} open")
                    if (working > 0) add("$working working")
                    if (asking > 0) add("$asking asking")
                }.joinToString(" · ")
                T(summary, Modifier.weight(1f), label = true, color = if (asking > 0) Ink.Rupture else p.mute, lines = 1)
                Box(
                    Modifier.clip(Soft)
                        .background(p.raised)
                        .border(1.dp, p.rule, Soft)
                        .press { done(); c.nav.home(); c.nav.compose = true }
                        .padding(horizontal = 10.dp, vertical = 5.dp),
                ) {
                    T("+ new session", size = 12.sp, weight = Medium, color = p.fg, lines = 1)
                }
            }

            LazyVerticalGrid(
                columns = columns,
                modifier = Modifier.weight(1f).fillMaxWidth(),
                state = grid,
                contentPadding = PaddingValues(start = Margin - 4.dp, end = Margin - 4.dp, top = 4.dp, bottom = 14.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                items(tabs, key = { it.id }) { t ->
                    val scope = rememberCoroutineScope()
                    Card(t, c, tileHeight, compact, Modifier.animateItem()) {
                        scope.launch {
                            c.nav.pager.scrollToPage(1 + c.v.state.tabs.indexOfFirst { it.id == t.id })
                            done()
                            c.nav.fromOverview = true
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun Card(t: Tab, c: Ctx, tileHeight: Dp, compact: Boolean, modifier: Modifier, open: () -> Unit) {
    val tabHue = c.v.hue(t.peer)
    val channelColor = hue(tabHue, p.fg)
    val borderInk by animateColorAsState(
        when {
            t.ask != null -> Ink.Rupture
            t.busy -> channelColor.copy(alpha = 0.55f)
            else -> p.rule
        },
        tween(240),
        label = "cardBorder",
    )
    // Swiped aside, it closes its conversation, as an app switcher's card does.
    val swipe = remember { Animatable(0f) }
    val scope = rememberCoroutineScope()
    var width by remember { mutableIntStateOf(1) }
    val away = Modifier.onSizeChanged { width = it.width }
        .graphicsLayer { translationX = swipe.value; alpha = 1f - 0.7f * (abs(swipe.value) / width).coerceIn(0f, 1f) }
        .pointerInput(t.id) {
            detectHorizontalDragGestures(
                onDragEnd = {
                    scope.launch {
                        if (abs(swipe.value) > width * 0.35f) {
                            swipe.animateTo(if (swipe.value > 0) width * 1.2f else -width * 1.2f, tween(160))
                            c.close(t)
                            delay(1500)
                            swipe.animateTo(0f, spring(0.7f, 600f))
                        } else {
                            swipe.animateTo(0f, spring(0.7f, 600f))
                        }
                    }
                },
                onDragCancel = { scope.launch { swipe.animateTo(0f, spring(0.7f, 600f)) } },
            ) { change, dx -> change.consume(); scope.launch { swipe.snapTo(swipe.value + dx) } }
        }

    Column(
        modifier.then(away)
            .morph("tab-${t.id}")
            .alpha(if (t.asleep) 0.62f else 1f)
            .height(tileHeight)
            .clip(Pane)
            .background(p.raised)
            .border(1.dp, borderInk, Pane)
            .press(onLong = { c.tabMenu(t) }, onClick = open),
    ) {
        // Top 2.5dp channel-hue bar
        Box(Modifier.fillMaxWidth().height(2.5.dp).background(if (t.ask != null) Ink.Rupture else channelColor.copy(alpha = if (t.busy) 0.24f else 0.55f))) {
            if (t.busy && t.ask == null) {
                ActivityRail(active = true, color = channelColor, modifier = Modifier.fillMaxSize())
            }
        }

        Column(Modifier.weight(1f).fillMaxWidth().padding(horizontal = if (compact) 8.dp else 10.dp, vertical = if (compact) 6.dp else 8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (t.busy && t.ask == null) TelemetryLoader(color = channelColor, size = 10.dp)
                else Where(tabHue, live = false, asks = t.ask != null, phone = p.fg)
                Spacer(Modifier.width(6.dp))
                T(t.name, Modifier.weight(1f), size = if (compact) 12.sp else 13.sp, weight = Strong, lines = 1)
                if (t.unread > 0) {
                    Box(
                        Modifier.padding(start = 5.dp).clip(Soft).background(p.fg).padding(horizontal = 5.dp, vertical = 1.dp),
                    ) {
                        T("${t.unread}", size = 10.sp, weight = Strong, color = p.bg, lines = 1)
                    }
                }
            }

            val state = if (t.ask != null) "asks · " + t.ask.title.ifEmpty { "approval" } else c.v.word(t).ifEmpty { t.model.substringAfter('/') }
            AnimatedContent(
                listOf(t.where.takeIf { t.remote } ?: "phone", state).filter(String::isNotEmpty).joinToString(" · "),
                Modifier.padding(top = 2.dp),
                transitionSpec = { (fadeIn(tween(200)) + slideInVertically(tween(200)) { it / 2 }) togetherWith fadeOut(tween(120)) },
                label = "state",
            ) { line ->
                T(line, size = Size.Label, color = if (t.ask != null) Ink.Rupture else p.meta, lines = 1)
            }

            // Recessed LCD preview well showing the latest output / active tool
            val lines = tail(c.v.rows[t.id].orEmpty())
            val wellGround = p.recessed
            Box(
                Modifier.weight(1f).fillMaxWidth().padding(top = if (compact) 5.dp else 7.dp)
                    .clip(Soft)
                    .background(wellGround)
                    .padding(horizontal = 7.dp, vertical = 5.dp)
                    .clipToBounds()
                    .drawWithContent {
                        drawContent()
                        drawRect(Brush.verticalGradient(listOf(wellGround, Color.Transparent), endY = size.height * 0.35f))
                    },
                contentAlignment = Alignment.BottomStart,
            ) {
                T(lines.ifEmpty { t.empty }, Modifier.wrapContentHeight(Alignment.Bottom, unbounded = true), size = if (compact) 10.sp else 11.sp, color = p.mute)
            }

            // Telemetry footer row: context gauge + formatted tokens + context% + cost
            val hasTelemetry = t.tokens > 0L || t.context > 0.0 || t.cost >= 0.005
            if (hasTelemetry) {
                Row(
                    Modifier.fillMaxWidth().padding(top = if (compact) 4.dp else 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    if (t.context > 0.0) {
                        val rule = p.rule
                        val fill by animateColorAsState(if (t.context > 0.8) Ink.Rupture else channelColor, tween(240), label = "fill")
                        val full by animateFloatAsState(t.context.toFloat().coerceIn(0f, 1f), tween(400, easing = FastOutSlowInEasing), label = "context")
                        Canvas(Modifier.width(if (compact) 26.dp else 34.dp).height(3.dp)) {
                            drawRect(rule)
                            drawRect(fill, size = size.copy(width = size.width * full))
                        }
                    }
                    val stats = buildList {
                        if (t.tokens > 0L) add(formatTokens(t.tokens))
                        if (t.context > 0.0) add("${(t.context * 100).roundToInt()}%")
                    }.joinToString(" · ")
                    if (stats.isNotEmpty()) T(stats, Modifier.weight(1f), size = 10.sp, color = p.meta, lines = 1)
                    else Spacer(Modifier.weight(1f))
                    if (t.cost >= 0.005) {
                        T("$%.2f".format(Locale.US, t.cost), size = 10.sp, color = p.meta, lines = 1)
                    }
                }
            }
        }
    }
}

/** Formats a token count compactly for instrument readouts (e.g. 42000 -> "42k", 42100 -> "42.1k"). */
internal fun formatTokens(tokens: Long): String = when {
    tokens < 1_000L -> tokens.toString()
    tokens < 1_000_000L -> {
        val tenths = (tokens / 100L)
        if (tenths % 10L == 0L) "${tenths / 10L}k" else "%.1fk".format(Locale.US, tenths / 10.0)
    }
    else -> "%.1fM".format(Locale.US, tokens / 1_000_000.0)
}

/** The last lines a conversation shows, as plain text: what you asked, what it wrote, what it did. */
private fun tail(rows: List<Row>): String = rows.takeLast(8).mapNotNull { r ->
    when (r.kind) {
        "you" -> "› " + r.text
        "md" -> r.block?.plain()
        "run" -> "· " + r.now.ifEmpty { r.what }
        "note" -> r.text
        else -> null
    }?.trim()?.takeIf(String::isNotEmpty)
}.joinToString("\n").lines().takeLast(14).joinToString("\n")

private fun Block.plain(): String =
    (listOf(text, spans.joinToString("") { it.text }) + blocks.map { it.plain() } + rows.map { r -> r.joinToString("  ") { cell -> cell.joinToString("") { it.text } } })
        .filter(String::isNotBlank).joinToString("\n")
