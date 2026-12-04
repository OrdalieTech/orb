package tech.ordalie.orb.ui

import androidx.compose.animation.*
import androidx.compose.animation.core.*
import androidx.compose.foundation.*
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateCentroidSize
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectDragGesturesAfterLongPress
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

/** Pure helper moving the element at [from] to [to] for live Overview tile reordering. */
internal fun <T> reorderItems(list: List<T>, from: Int, to: Int): List<T> {
    if (from == to || from !in list.indices || to !in list.indices) return list
    return list.toMutableList().apply { add(to, removeAt(from)) }
}

/**
 * Every open conversation at once, strictly in tab order, each a live digital-instrument tile:
 * channel hue stripe, status, recessed LCD output well, and token/context/cost telemetry.
 * Adapts columns and card height to tab count and screen width. Long-press and drag any tile
 * onto another slot to reorder tabs effortlessly on mobile.
 */
@Composable
fun Overview(c: Ctx, done: () -> Unit) {
    val tabs = c.v.state.tabs
    val tabMap = remember(tabs) { tabs.associateBy { it.id } }
    val haptic = LocalHapticFeedback.current
    LaunchedEffect(Unit) { c.nav.fromOverview = false }
    // It opens on the conversation that was on screen.
    val grid = rememberLazyGridState(tabs.indexOfFirst { it.id == c.nav.open?.id }.coerceAtLeast(0))

    // Optimistic tile order while long-press dragging so displaced tiles slide live under the finger.
    var orderedIds by remember { mutableStateOf(tabs.map { it.id }) }
    var draggingId by remember { mutableStateOf<String?>(null) }
    var dragStartIndex by remember { mutableIntStateOf(-1) }
    var dragCurrentIndex by remember { mutableIntStateOf(-1) }
    var dragOffset by remember { mutableStateOf(Offset.Zero) }
    var dragMoved by remember { mutableStateOf(false) }

    val serverIds = remember(tabs) { tabs.map { it.id } }
    LaunchedEffect(serverIds, draggingId) {
        if (draggingId == null) orderedIds = serverIds
    }
    val orderedTabs = remember(orderedIds, tabMap) { orderedIds.mapNotNull { tabMap[it] } }

    BoxWithConstraints(Modifier.fillMaxSize().background(p.bg)) {
        val wide = maxWidth >= 520.dp
        val columns = when {
            wide -> GridCells.Adaptive(196.dp)
            orderedTabs.size <= 2 -> GridCells.Fixed(1)
            else -> GridCells.Fixed(2)
        }
        val tileHeight = when {
            wide -> if (orderedTabs.size <= 4) 224.dp else 168.dp
            orderedTabs.size <= 2 -> ((maxHeight - 36.dp) / orderedTabs.size.coerceAtLeast(1)).coerceIn(210.dp, 340.dp)
            orderedTabs.size <= 4 -> ((maxHeight - 36.dp) / 2).coerceIn(180.dp, 280.dp)
            orderedTabs.size <= 6 -> ((maxHeight - 44.dp) / 3).coerceIn(136.dp, 196.dp)
            else -> 148.dp
        }
        val compact = tileHeight < 156.dp

        LazyVerticalGrid(
            columns = columns,
            modifier = Modifier
                .fillMaxSize()
                .pointerInput(orderedTabs.size) {
                    detectDragGesturesAfterLongPress(
                        onDragStart = { startPos ->
                            val hit = grid.layoutInfo.visibleItemsInfo.firstOrNull { item ->
                                startPos.x >= item.offset.x && startPos.x <= item.offset.x + item.size.width &&
                                    startPos.y >= item.offset.y && startPos.y <= item.offset.y + item.size.height
                            } ?: return@detectDragGesturesAfterLongPress
                            val id = hit.key as? String ?: return@detectDragGesturesAfterLongPress
                            draggingId = id
                            dragStartIndex = hit.index
                            dragCurrentIndex = hit.index
                            dragOffset = Offset.Zero
                            dragMoved = false
                            haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                        },
                        onDrag = { change, amount ->
                            val id = draggingId ?: return@detectDragGesturesAfterLongPress
                            change.consume()
                            dragOffset += amount
                            if (!dragMoved && dragOffset.getDistance() > 14f) dragMoved = true
                            val curItem = grid.layoutInfo.visibleItemsInfo.firstOrNull { it.key == id }
                                ?: return@detectDragGesturesAfterLongPress
                            val centerX = curItem.offset.x + curItem.size.width / 2f + dragOffset.x
                            val centerY = curItem.offset.y + curItem.size.height / 2f + dragOffset.y
                            val target = grid.layoutInfo.visibleItemsInfo.firstOrNull { other ->
                                other.key != id &&
                                    centerX >= other.offset.x && centerX <= other.offset.x + other.size.width &&
                                    centerY >= other.offset.y && centerY <= other.offset.y + other.size.height
                            }
                            if (target != null && target.index != dragCurrentIndex) {
                                val next = reorderItems(orderedIds, dragCurrentIndex, target.index)
                                orderedIds = next
                                // Compensate offset by slot delta so the lifted tile stays locked under the finger.
                                dragOffset += Offset(
                                    (curItem.offset.x - target.offset.x).toFloat(),
                                    (curItem.offset.y - target.offset.y).toFloat(),
                                )
                                dragCurrentIndex = target.index
                                dragMoved = true
                                haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            }
                        },
                        onDragEnd = {
                            val id = draggingId
                            val from = dragStartIndex
                            val to = dragCurrentIndex
                            val moved = dragMoved
                            draggingId = null
                            dragOffset = Offset.Zero
                            dragStartIndex = -1
                            dragCurrentIndex = -1
                            dragMoved = false
                            if (id != null) {
                                if (moved && from >= 0 && to >= 0 && from != to) {
                                    c.v.send("move", "tab" to id, "to" to to)
                                } else if (!moved) {
                                    tabMap[id]?.let { c.tabMenu(it) }
                                }
                            }
                        },
                        onDragCancel = {
                            draggingId = null
                            dragOffset = Offset.Zero
                            dragStartIndex = -1
                            dragCurrentIndex = -1
                            dragMoved = false
                            orderedIds = serverIds
                        },
                    )
                },
            state = grid,
            contentPadding = PaddingValues(start = Margin - 4.dp, end = Margin - 4.dp, top = 10.dp, bottom = 14.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            items(orderedTabs, key = { it.id }) { t ->
                val scope = rememberCoroutineScope()
                val isDragged = draggingId == t.id
                val liftMod = if (isDragged) {
                    Modifier.zIndex(10f).graphicsLayer {
                        translationX = dragOffset.x
                        translationY = dragOffset.y
                        scaleX = 1.03f
                        scaleY = 1.03f
                        shadowElevation = 18f
                    }
                } else {
                    Modifier.animateItem()
                }
                Card(t, c, tileHeight, compact, dragging = draggingId != null, modifier = liftMod) {
                    scope.launch {
                        val idx = c.v.state.tabs.indexOfFirst { it.id == t.id }.coerceAtLeast(0)
                        c.nav.pager.scrollToPage(1 + idx)
                        done()
                        c.nav.fromOverview = true
                    }
                }
            }
        }
    }
}

@Composable
private fun Card(t: Tab, c: Ctx, tileHeight: Dp, compact: Boolean, dragging: Boolean, modifier: Modifier, open: () -> Unit) {
    val tabHue = c.v.hue(t.peer)
    // Swiped aside, it closes its conversation, as an app switcher's card does (paused while reordering).
    val swipe = remember { Animatable(0f) }
    val scope = rememberCoroutineScope()
    var width by remember { mutableIntStateOf(1) }
    val away = if (dragging) Modifier else Modifier.onSizeChanged { width = it.width }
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

    val cardGround = p.raised
    Column(
        modifier.then(away)
            .morph("tab-${t.id}")
            .alpha(if (t.asleep) 0.62f else 1f)
            .height(tileHeight)
            .clip(Pane)
            .background(cardGround)
            .border(1.dp, p.rule, Pane)
            .press(onClick = open)
            .padding(horizontal = if (compact) 8.dp else 10.dp, vertical = if (compact) 6.dp else 8.dp),
    ) {
        // Slim 1-line header: 6dp Where pip + Title + monochrome TelemetryLoader if busy + unread count
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            Where(tabHue, live = false, asks = t.ask != null, phone = p.fg, size = 6.dp)
            T(t.name, Modifier.weight(1f), size = 13.sp, weight = Strong, lines = 1)
            if (t.busy && t.ask == null) {
                TelemetryLoader(color = p.fg, size = 10.dp)
            }
            if (t.unread > 0) {
                T("${t.unread}", size = 11.sp, weight = Strong, color = p.fg, lines = 1)
            }
        }

        // Live transcript directly on the card ground (~80% of the tile), fading softly at the top
        val lines = tail(c.v.rows[t.id].orEmpty())
        Box(
            Modifier.weight(1f).fillMaxWidth().padding(top = 5.dp, bottom = 5.dp)
                .clipToBounds()
                .drawWithContent {
                    drawContent()
                    drawRect(Brush.verticalGradient(listOf(cardGround, Color.Transparent), endY = size.height * 0.28f))
                },
            contentAlignment = Alignment.BottomStart,
        ) {
            T(lines.ifEmpty { t.empty }, Modifier.wrapContentHeight(Alignment.Bottom, unbounded = true), size = if (compact) 10.sp else 11.sp, color = p.mute)
        }

        // Ultra-minimal 1-line footer, shown ONLY when there's an ask, token count, or context gauge
        if (t.ask != null || t.tokens > 0L || t.context > 0.0) {
            Row(
                Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                if (t.ask != null) {
                    T("asks", Modifier.weight(1f), size = 10.sp, weight = Medium, color = Ink.Rupture, lines = 1)
                } else {
                    Spacer(Modifier.weight(1f))
                }
                val stats = buildList {
                    if (t.tokens > 0L) add(formatTokens(t.tokens))
                    if (t.context > 0.0) add("${(t.context * 100).roundToInt()}%")
                }.joinToString(" · ")
                if (stats.isNotEmpty()) {
                    T(stats, size = 10.sp, color = p.meta, lines = 1)
                }
                if (t.context > 0.0) {
                    val rule = p.rule
                    val fill by animateColorAsState(if (t.context > 0.8) Ink.Rupture else p.mute, tween(240), label = "fill")
                    val full by animateFloatAsState(t.context.toFloat().coerceIn(0f, 1f), tween(400, easing = FastOutSlowInEasing), label = "context")
                    Canvas(Modifier.width(24.dp).height(2.dp)) {
                        drawRect(rule)
                        drawRect(fill, size = size.copy(width = size.width * full))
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
