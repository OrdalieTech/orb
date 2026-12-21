package tech.ordalie.orb.ui

import androidx.compose.animation.*
import androidx.compose.animation.core.*
import androidx.compose.foundation.*
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateCentroidSize
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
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
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChanged
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.unit.*
import java.util.Locale
import kotlin.math.abs
import kotlin.math.exp
import kotlin.math.roundToInt
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import tech.ordalie.orb.core.*

/**
 * Pure state machine for bottom-overscroll pull-up to Overview Grid View.
 * Only arms when a direct user drag starts while the list is ALREADY resting at the bottom
 * (ignoring fling momentum and mid-scroll gestures that hit the bottom) so normal scrolling
 * to the bottom of a conversation never triggers Grid View accidentally.
 */
internal class BottomPullOverviewState(
    val deadzonePx: Float,
    val commitPx: Float,
) {
    var rawPullPx: Float = 0f
        private set
    var listScrolledInGesture: Boolean = false
        private set
    var armed: Boolean = false
        private set

    fun resetGesture() {
        listScrolledInGesture = false
    }

    /** Lets a user pulling back down unwind the shrink smoothly before scrolling the list up. */
    fun onPreScroll(availableY: Float, isUserInput: Boolean): Float {
        if (!isUserInput || rawPullPx <= 0f || availableY <= 0f) return 0f
        val consumed = minOf(availableY, rawPullPx)
        rawPullPx = (rawPullPx - consumed).coerceAtLeast(0f)
        if (armed && rawPullPx < commitPx * 0.86f) {
            armed = false
        }
        return consumed
    }

    /**
     * Feeds post-scroll deltas from the nested scroll child.
     * Returns true on the exact frame the pull crosses the commit threshold (for haptic detent).
     */
    fun onPostScroll(consumedY: Float, availableY: Float, isUserInput: Boolean, enabled: Boolean): Boolean {
        if (!isUserInput || !enabled) return false
        if (abs(consumedY) > 0.5f) {
            listScrolledInGesture = true
            return false
        }
        if (listScrolledInGesture || availableY >= -0.5f) return false
        rawPullPx = (rawPullPx + -availableY).coerceAtMost(commitPx * 2.2f)
        if (!armed && rawPullPx >= commitPx) {
            armed = true
            return true
        }
        return false
    }

    /** Smooth rubber-band visual progress in [0..1], staying 0 inside the deadzone. */
    fun dampedProgress(): Float {
        if (rawPullPx <= deadzonePx || commitPx <= deadzonePx) return 0f
        val effective = (rawPullPx - deadzonePx) / (commitPx - deadzonePx)
        val p = if (effective <= 1f) {
            effective * 0.85f
        } else {
            0.85f + 0.15f * (1f - exp(-(effective - 1f) * 1.8f).toFloat())
        }
        return p.coerceIn(0f, 1f)
    }

    /** Finalizes the pull on release; returns true when Overview Grid View should open. */
    fun onRelease(): Boolean {
        val shouldCommit = armed
        rawPullPx = 0f
        armed = false
        listScrolledInGesture = false
        return shouldCommit
    }
}

/**
 * Interactive pinch + bottom-overscroll pull-up wrapper around the deck and overview:
 * - Pinching inward shrinks the active conversation into Overview; pinching outward zooms back in.
 * - Pulling upward when ALREADY resting at the bottom of a conversation gently shrinks the window
 *   with rounded corners and a subtle haptic detent before releasing into Overview Grid View.
 *   Normal scrolling/flinging to the bottom of a long list never triggers it.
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
    val density = LocalDensity.current
    val pinchScale = remember { Animatable(1f) }
    val pullVisual = remember { Animatable(0f) }
    var pullArmed by remember { mutableStateOf(false) }
    val pullState = remember(density) {
        BottomPullOverviewState(
            deadzonePx = with(density) { 28.dp.toPx() },
            commitPx = with(density) { 128.dp.toPx() },
        )
    }
    val overviewState by rememberUpdatedState(overview)
    val enabledState by rememberUpdatedState(enabled)
    val onChangeState by rememberUpdatedState(onOverviewChange)

    fun finishPull() {
        val hadPull = pullState.rawPullPx > 0f || pullVisual.value > 0.001f
        val commit = pullState.onRelease()
        pullArmed = false
        if (commit && enabledState && !overviewState) {
            haptic.performHapticFeedback(HapticFeedbackType.LongPress)
            onChangeState(true)
            scope.launch { pullVisual.snapTo(0f) }
        } else if (hadPull) {
            scope.launch {
                pullVisual.animateTo(0f, tween(180, easing = Motion.Out))
            }
        }
    }

    LaunchedEffect(overview) {
        if (overview) {
            pullState.onRelease()
            pullArmed = false
            pullVisual.snapTo(0f)
        }
    }

    val pullConnection = remember(pullState) {
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                val consumedY = pullState.onPreScroll(available.y, source == NestedScrollSource.UserInput)
                if (consumedY != 0f) {
                    pullArmed = pullState.armed
                    val p = pullState.dampedProgress()
                    scope.launch { pullVisual.snapTo(p) }
                    return Offset(0f, consumedY)
                }
                return Offset.Zero
            }

            override fun onPostScroll(consumed: Offset, available: Offset, source: NestedScrollSource): Offset {
                val crossedDetent = pullState.onPostScroll(
                    consumedY = consumed.y,
                    availableY = available.y,
                    isUserInput = source == NestedScrollSource.UserInput,
                    enabled = enabledState && !overviewState,
                )
                if (crossedDetent) {
                    haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                }
                if (pullState.rawPullPx > 0f) {
                    pullArmed = pullState.armed
                    val p = pullState.dampedProgress()
                    scope.launch { pullVisual.snapTo(p) }
                    return Offset(0f, available.y)
                }
                return Offset.Zero
            }

            override suspend fun onPreFling(available: Velocity): Velocity {
                if (pullState.rawPullPx > 0f || pullVisual.value > 0.001f) {
                    finishPull()
                    return available
                }
                return Velocity.Zero
            }
        }
    }

    // Normalize live pinch & pull-up progress (0 = resting, 1 = full gesture).
    val s = pinchScale.value
    val deckProgress = if (!overview && s < 1f) ((1f - s) / 0.30f).coerceIn(0f, 1f) else 0f
    val overProgress = if (overview && s > 1f) ((s - 1f) / 0.32f).coerceIn(0f, 1f) else 0f
    val pullProgress = if (!overview) pullVisual.value.coerceIn(0f, 1f) else 0f
    val shrinkProgress = maxOf(deckProgress, pullProgress)
    val pinchActiveScale = when {
        !overview && s < 1f -> 1f - 0.22f * deckProgress
        !overview && s > 1f -> 1f + ((s - 1f) * 0.08f).coerceAtMost(0.04f) // gentle rubber-band
        overview && s > 1f -> 1f + 0.12f * overProgress
        overview && s < 1f -> 1f - ((1f - s) * 0.06f).coerceAtMost(0.03f)
        else -> 1f
    }
    val pullScale = 1f - 0.11f * pullProgress
    val activeScale = if (deckProgress >= pullProgress) pinchActiveScale else pullScale
    val pullLiftPx = with(density) { (26.dp * pullProgress).toPx() }
    val bg = p.panel
    val side = p.side

    Box(
        Modifier
            .fillMaxSize()
            .background(if (pullProgress > 0.01f) side else bg)
            .nestedScroll(pullConnection)
            .pointerInput(Unit) {
                awaitEachGesture {
                    awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
                    pullState.resetGesture()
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
                                pinchScale.animateTo(1f, tween(180, easing = Motion.Out))
                            }
                        }
                    } else if (!engaged && (pullState.rawPullPx > 0f || pullVisual.value > 0.001f)) {
                        // Slow pull release without fling velocity still commits or springs back cleanly.
                        finishPull()
                    }
                }
            },
    ) {
        if (pullProgress > 0.12f) {
            val hintAlpha = ((pullProgress - 0.12f) / 0.35f).coerceIn(0f, 1f)
            Box(
                Modifier
                    .align(Alignment.BottomCenter)
                    .navigationBarsPadding()
                    .padding(bottom = 16.dp)
                    .alpha(hintAlpha),
            ) {
                T(
                    text = if (pullArmed) "release for the overview" else "pull for the overview",
                    size = Size.Caption,
                    weight = if (pullArmed) Medium else Regular,
                    color = if (pullArmed) p.fg else p.faint,
                    lines = 1,
                )
            }
        }
        Box(
            Modifier
                .fillMaxSize()
                .graphicsLayer {
                    scaleX = activeScale
                    scaleY = activeScale
                    translationY = -pullLiftPx
                    alpha = 1f - 0.16f * overProgress
                    if (shrinkProgress > 0.01f) { shape = Bubble; clip = true }
                },
        ) {
            content()
        }
    }
}

/**
 * The overview (一覧): every conversation the view keeps loaded as a roster row, in the view's order
 * (activity). A row says what it is and, in words and ink, how it stands and what it does now, where
 * it runs, what it streamed over the last ten minutes, how long its run has gone and how full its
 * context is. Held, a row offers its menu; nothing closes or reorders a conversation. Between the
 * header and the roster, while a listed conversation has a trace, the activity field draws them all
 * on one scale: 136 high with 32 at the sides and 16 below on a wide pane, 118, 16 and 10 on a phone.
 */
@Composable
fun Overview(c: Ctx, done: () -> Unit) {
    // In the pages' order, held still under touch, a scroll or the filter (DESIGN.md, "Sidebar order").
    val tabs = c.nav.tabs
    val entries = c.v.home.entries.filter { it.tab.isNotEmpty() }.associateBy { it.tab }
    LaunchedEffect(Unit) { c.nav.fromOverview = false }
    val list = rememberLazyListState(clampTabIndex(tabs.indexOfFirst { it.id == c.nav.open?.id }, tabs.size).coerceAtLeast(0))
    var touching by remember { mutableStateOf(false) }
    val holding = touching || list.isScrollInProgress || c.nav.find != null
    LaunchedEffect(holding) { c.nav.holdOverview = holding }
    DisposableEffect(Unit) { onDispose { c.nav.holdOverview = false } }
    val q = c.nav.find?.trim()?.lowercase().orEmpty()
    val all = tabs.map { t -> t to stateOf(t, entries[t.id]) }
    val states = all
        .filter { (t, _) -> q.isEmpty() || listOf(t.name, t.where, entries[t.id]?.detail.orEmpty()).any { it.lowercase().contains(q) } }
    // Rows rise in on the first opening of a session only.
    val reduced = LocalReducedMotion.current
    val stagger = remember { !reduced && Motion.once.add("overview") }
    val now by rememberNow(1000)
    fun open(t: Tab) {
        c.nav.shown = t.id
        done()
        c.nav.fromOverview = true
    }
    Column(Modifier.fillMaxSize().background(p.panel).statusBarsPadding().wrapContentWidth().widthIn(max = ReadingWidth)) {
        Row(Modifier.fillMaxWidth().padding(start = 4.dp, top = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            IconButton("back", onClick = done) { BackIcon(p.fg, size = 18.dp) }
        }
        TitleCard("一覧", "Overview", Modifier.padding(start = 20.dp, end = Margin, top = 2.dp))
        val working = all.count { it.second == "working" }
        val asking = all.count { it.second == "asking" }
        val failed = all.count { it.second == "failed" }
        val counts = buildAnnotatedString {
            append("${all.size} conversation" + if (all.size == 1) "" else "s")
            if (working > 0) { append(" · "); withStyle(SpanStyle(color = p.amber, fontWeight = Strong)) { append("$working working") } }
            if (asking > 0) { append(" · "); withStyle(SpanStyle(color = p.ruptureInk, fontWeight = Strong)) { append("$asking needs you") } }
            if (failed > 0) append(" · $failed failed")
        }
        androidx.compose.foundation.text.BasicText(counts, Modifier.padding(start = 20.dp, end = Margin, top = 10.dp, bottom = 12.dp), style = type(Size.Secondary, p.meta))
        c.nav.find?.let { f -> Filter(f, Modifier.padding(start = 12.dp, end = 12.dp, bottom = 8.dp), hint = "Filter conversations", focused = { c.nav.promptFocused = it }) { c.nav.find = it } }
        if (all.isEmpty()) T("No conversation yet. Start one from Home and it shows here.", Modifier.padding(horizontal = 20.dp, vertical = 12.dp), size = Size.Secondary, color = p.faint)
        val traced = fieldTraces(states)
        if (traced.isNotEmpty()) BoxWithConstraints(Modifier.fillMaxWidth()) {
            // Wide as the other apps take it: a pane of 760 or more.
            val wide = maxWidth >= 760.dp
            val side = if (wide) 32.dp else 16.dp
            ActivityField(traced, Modifier.padding(start = side, end = side, bottom = if (wide) 16.dp else 10.dp).fillMaxWidth().height(if (wide) 136.dp else 118.dp))
        }
        LazyColumn(
            Modifier.weight(1f).fillMaxWidth().touching { touching = it },
            state = list,
            contentPadding = PaddingValues(start = 8.dp, end = 8.dp, bottom = 14.dp + WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()),
            verticalArrangement = Arrangement.spacedBy(Gap),
        ) {
            itemsIndexed(states, key = { _, (t, _) -> t.id }) { i, (t, state) ->
                val rise = remember { Animatable(if (stagger) 0f else 1f) }
                LaunchedEffect(Unit) { if (rise.value < 1f) { delay(20L * i); rise.animateTo(1f, tween(180, easing = Motion.Out)) } }
                val mod = Modifier.animateItem(placementSpec = motion(180)).graphicsLayer { alpha = rise.value; translationY = (1f - rise.value) * 4.dp.toPx() }
                RosterRow(t, entries[t.id], state, c, now, selected = c.nav.open?.id == t.id || c.nav.pick == t.id, modifier = mod, menu = { c.tabMenu(t) }) { open(t) }
            }
        }
        // A keyboard's keys, shown only when one is attached.
        if (LocalConfiguration.current.keyboard == android.content.res.Configuration.KEYBOARD_QWERTY) Row(
            Modifier.fillMaxWidth().navigationBarsPadding().padding(horizontal = 20.dp, vertical = 12.dp), horizontalArrangement = Arrangement.spacedBy(18.dp),
        ) {
            Hint("↑↓", "select"); Hint("⏎", "open"); Hint("a", "answer"); Hint("/", "filter")
        }
    }
}

/** How an open conversation stands: as Home lists it, or from its tab when Home has no row for it. */
fun stateOf(t: Tab, e: Entry?): String = e?.state ?: when { t.ask != null -> "asking"; t.busy -> "working"; else -> "idle" }

/**
 * A roster row, starting with its title and nothing in front: the title and its preview (the
 * question in red ink, the step in Term Curly, the failure in crimson, the result); then the device,
 * the output trace for the last ten minutes, the elapsed time (amber while working, `now` in red ink
 * when it needs you) and the context dial. Transparent at rest, raised when selected.
 */
@Composable
private fun RosterRow(t: Tab, e: Entry?, state: String, c: Ctx, now: Long, selected: Boolean, modifier: Modifier, menu: () -> Unit, open: () -> Unit) {
    val step = when (state) {
        "asking" -> e?.detail?.ifEmpty { null } ?: t.ask?.title?.lines()?.firstOrNull().orEmpty()
        // Before Home's row comes, the last answer the conversation shows.
        else -> e?.detail ?: c.v.rows[t.id]?.lastOrNull { it.kind == "md" }?.block?.spans?.joinToString("") { it.text }?.lineSequence()?.firstOrNull().orEmpty()
    }
    val stepInk = when (state) { "asking" -> p.ruptureInk; "failed" -> failInk(); else -> p.meta }
    Row(
        modifier.fillMaxWidth().clip(Pane).background(if (selected) p.raised else Color.Transparent).press(onLong = menu, onClick = open)
            .padding(start = 12.dp, end = 12.dp, top = 12.dp, bottom = 12.dp),
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                // Answers that finished out of sight: the title semibold in full ink, the dot at the line's end, until it shows.
                val news = dotted(e?.unread ?: t.unread, state == "asking", c.nav.open?.id == t.id)
                val rest = state == "done" && !news
                T(t.name, Modifier.weight(1f), size = Size.Item, weight = if (rest) Medium else Strong, color = if (rest) p.mute else p.fg, lines = 1)
                if (news) NewDot()
            }
            if (step.isNotEmpty()) Crossfade(step, label = "step", animationSpec = motion(150)) { s -> T(s, size = Size.Secondary, color = stepInk, lines = 1, mono = state == "working") }
            Row(Modifier.padding(top = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                Diamond(hue(c.v.hue(t.peer)), 8.dp)
                Spacer(Modifier.width(7.dp))
                T(t.where.ifEmpty { "This phone" }, Modifier.weight(1f), size = Size.Secondary, color = p.mute, lines = 1)
                Spacer(Modifier.width(8.dp))
                TraceLine(t.trace, state, Modifier.size(76.dp, 18.dp))
                Box(Modifier.width(54.dp), contentAlignment = Alignment.CenterEnd) {
                    when {
                        state == "asking" -> T("now", size = Size.Ui, color = p.ruptureInk, lines = 1)
                        t.busy && t.since > 0 -> BasicTextLight(clock(now - t.since), if (state == "working") p.amber else p.mute, Size.Ui)
                    }
                }
                Spacer(Modifier.width(12.dp))
                Dial(t.context, 17.dp)
                Box(Modifier.width(24.dp), contentAlignment = Alignment.CenterEnd) {
                    t.context?.let { T("${(it * 100).roundToInt()}", size = Size.Secondary, color = p.meta, lines = 1, mono = true) }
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
