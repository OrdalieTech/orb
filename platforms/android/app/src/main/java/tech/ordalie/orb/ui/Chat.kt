@file:OptIn(androidx.compose.foundation.layout.ExperimentalLayoutApi::class)

package tech.ordalie.orb.ui

import androidx.compose.animation.*
import androidx.compose.animation.core.*
import androidx.compose.foundation.*
import androidx.compose.foundation.gestures.animateScrollBy
import androidx.compose.foundation.interaction.DragInteraction
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.InlineTextContent
import androidx.compose.foundation.text.appendInlineContent
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.*
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.*
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.*
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first
import org.json.JSONObject
import tech.ordalie.orb.core.*

/**
 * A turn is one speaker's run: what the person said, or everything Orb said and did until the next
 * one. A turn also starts at a row in [breaks], where older rows were loaded above, so a turn on
 * screen keeps its first row, and so its key, when what came before it arrives.
 */
internal fun turns(rows: List<Row>, breaks: Set<String> = emptySet()): List<List<Row>> = buildList {
    var run = mutableListOf<Row>()
    for (r in rows) {
        if (r.kind == "you") { if (run.isNotEmpty()) add(run); add(listOf(r)); run = mutableListOf() }
        else { if (r.key in breaks && run.isNotEmpty()) { add(run); run = mutableListOf() }; run += r }
    }
    if (run.isNotEmpty()) add(run)
}

/** Older messages asked for: the row that was first, and the turn on screen with its offset, to keep in place. */
private class Earlier(val first: String?, val anchor: Any?, val offset: Int)

/** The log's side margin. */
private val Side = 18.dp

/**
 * A conversation: its header, the log in one column, and the dock floating over the log's bottom
 * (DESIGN.md, "Conversation"): the log runs down to the composer's top edge and scrolls under the
 * process list, the running pill or new message chip and the queued rows, which cast their soft
 * shadow over it with no band or fill of their own.
 */
@Composable
fun ColumnScope.Chat(c: Ctx, t: Tab) {
    val v = c.v
    val rows = v.rows[t.id].orEmpty()
    val entry = v.home.entries.firstOrNull { it.tab == t.id }
    ChatHeader(c, t, entry)
    var dismissedActing by remember(t.id) { mutableStateOf(false) }
    LaunchedEffect(t.acting) { if (!t.acting) dismissedActing = false }
    if (t.acting && !dismissedActing) PatternBlue(stop = { v.send("abort", "tab" to t.id) }, dismiss = { dismissedActing = true })
    var breaks by remember(t.id) { mutableStateOf(emptySet<String>()) }
    val turns = turns(rows, breaks)
    // Anchored at the top, the list never moves on its own: what streams in follows only a reader at
    // the bottom. Scrolling away leaves them where they read until they come back down, or send. It
    // opens at its end, and only a scroll the reader ends there or away decides whether it follows.
    val list = rememberLazyListState(turns.size + if (t.earlier) 1 else 0, Int.MAX_VALUE)
    var follow by remember(t.id) { mutableStateOf(true) }
    // Earlier messages load above what is on screen and never move it (DESIGN.md, "Earlier messages"):
    // once they come, before the list lays them out, it is told to keep the turn that was on screen
    // where it was; with nothing after 10 s, the control can be pressed again.
    var earlier by remember(t.id) { mutableStateOf<Earlier?>(null) }
    earlier?.let { e ->
        if (rows.firstOrNull()?.key != e.first) {
            val at = turns.indexOfFirst { it.first().key == e.anchor }
            if (at >= 0) list.requestScrollToItem(at + if (t.earlier) 1 else 0, -e.offset)
            SideEffect { earlier = null }
        }
    }
    LaunchedEffect(earlier) { if (earlier != null) { delay(10_000); earlier = null } }
    LaunchedEffect(list) { list.interactionSource.interactions.collect { if (it is DragInteraction.Start) follow = false } }
    LaunchedEffect(list) { snapshotFlow { list.isScrollInProgress }.drop(1).collect { if (!it) follow = !list.canScrollForward } }
    LaunchedEffect(list) {
        snapshotFlow { list.canScrollForward to list.layoutInfo.totalItemsCount }.collect { (more, n) -> if (follow && more && n > 0) list.requestScrollToItem(n - 1, Int.MAX_VALUE) }
    }
    val lead = if (t.earlier) 1 else 0
    val scope = rememberCoroutineScope()
    val reduced = LocalReducedMotion.current
    val firstLine = with(LocalDensity.current) { 20.dp.roundToPx() }
    val current by rememberUpdatedState(turns)
    fun item(key: String) = current.indexOfFirst { it.first().key == key }.takeIf { it >= 0 }?.plus(lead)
    // A turn's first line is on screen.
    fun seen(key: String): Boolean {
        val at = item(key) ?: return true
        val li = list.layoutInfo
        val info = li.visibleItemsInfo.firstOrNull { it.index == at } ?: return false
        return info.offset >= li.viewportStartOffset - 1 && info.offset + firstLine <= li.viewportEndOffset
    }
    // Brings a turn's first line under the header: eased 240 ms when it is laid out, cut otherwise.
    fun reveal(key: String) {
        val at = item(key) ?: return
        follow = false
        scope.launch {
            val info = list.layoutInfo.visibleItemsInfo.firstOrNull { it.index == at }
            if (reduced || info == null) list.scrollToItem(at)
            else list.animateScrollBy((info.offset - list.layoutInfo.viewportStartOffset).toFloat(), tween(240, easing = Motion.Out))
        }
    }
    // The new message chip (DESIGN.md, "New message chip"): the agent finished, or a message came
    // from elsewhere while the reader is up the log, and the start of it is not on screen.
    var fresh by remember(t.id) { mutableStateOf<NewMessages?>(null) }
    val working = t.busy && !t.waiting
    var wasWorking by remember(t.id) { mutableStateOf(working) }
    LaunchedEffect(working) {
        if (wasWorking && !working) {
            withFrameNanos {}
            current.lastOrNull { it.first().kind != "you" }?.first()?.key?.let { key -> if (!seen(key)) fresh = fresh.plus(key) }
        }
        wasWorking = working
    }
    var lastTurn by remember(t.id) { mutableStateOf(turns.lastOrNull()?.first()?.key) }
    LaunchedEffect(turns.lastOrNull()?.first()?.key) {
        val was = lastTurn
        lastTurn = current.lastOrNull()?.first()?.key
        val from = current.indexOfFirst { it.first().key == was }
        if (follow || was == null || from < 0) return@LaunchedEffect
        withFrameNanos {}
        current.drop(from + 1).filter { it.first().kind == "you" || it.first().kind == "peer" }.forEach { b -> if (!seen(b.first().key)) fresh = fresh.plus(b.first().key) }
    }
    LaunchedEffect(fresh?.first) { fresh?.first?.let { key -> snapshotFlow { seen(key) }.first { it }; fresh = null } }
    // Your last message (DESIGN.md): while it is scrolled above the log's top edge, a band under the header.
    val mine = turns.indexOfLast { it.first().kind == "you" }.takeIf { it >= 0 }
    val mineText = mine?.let { turns[it].first().text.lineSequence().firstOrNull { l -> l.isNotBlank() }?.trim() }.orEmpty()
    val mineAbove by remember(mine, lead) {
        derivedStateOf {
            val at = (mine ?: return@derivedStateOf false) + lead
            val li = list.layoutInfo
            val info = li.visibleItemsInfo.firstOrNull { it.index == at }
            if (info != null) info.offset + info.size <= li.viewportStartOffset else (li.visibleItemsInfo.firstOrNull()?.index ?: -1) > at
        }
    }
    // Under the band, opaque with its hairline, the log fades over 12 instead of 24 under the header; eased with its 120 ms.
    val banded = mineAbove && mineText.isNotEmpty()
    val band by animateFloatAsState(if (banded) 1f else 0f, motion(120), label = "band")
    // What floats over the log's bottom, measured: the log's bottom padding is its height plus 12, so
    // at rest the last line clears it; eased as it changes, so the log glides rather than jumps.
    var floating by remember(t.id) { mutableIntStateOf(0) }
    val density = LocalDensity.current
    val pad by animateDpAsState(with(density) { if (floating > 0) floating.toDp() + DockGap + 12.dp else 12.dp }, motion(160), label = "dock")
    MessageMenuHost(Modifier.weight(1f).fillMaxWidth()) {
        Box(
            Modifier.fillMaxSize()
                // The log fades out under the header rather than meeting it at a line (under the band, from
                // its hairline over 12). While more of it
                // lies below, it fades into the panel from 24 above the dock's top edge to 16 below it
                // and stays under the panel down to the composer, so no text peeks between the dock's
                // rows; with no dock, its last 32 fade.
                .graphicsLayer { compositingStrategy = CompositingStrategy.Offscreen }
                .drawWithContent {
                    drawContent()
                    val h = size.height
                    val under = BandHeight.toPx() * band
                    val e = (under / h).coerceIn(0f, 0.5f)
                    val f = ((under + (24.dp.toPx() + (12.dp.toPx() - 24.dp.toPx()) * band)) / h).coerceIn(e, 0.5f)
                    val top = arrayOf(0f to Color.Transparent, e to Color.Transparent, f to Color.Black)
                    val mask = when {
                        !list.canScrollForward -> top + (1f to Color.Black)
                        floating > 0 -> {
                            val edge = h - floating - DockGap.toPx()
                            val a = ((edge - 24.dp.toPx()) / h).coerceIn(f, 1f)
                            val b = ((edge + 16.dp.toPx()) / h).coerceIn(a, 1f)
                            top + arrayOf(a to Color.Black, b to Color.Transparent, 1f to Color.Transparent)
                        }
                        else -> top + arrayOf((1f - 32.dp.toPx() / h).coerceIn(f, 1f) to Color.Black, 1f to Color.Transparent)
                    }
                    drawRect(Brush.verticalGradient(*mask), blendMode = BlendMode.DstIn)
                },
        ) {
            // A thread still coming says so at once; a loaded one only once its rows had time to come,
            // so an opening thread never flashes "Ready".
            var waited by remember(t.id) { mutableStateOf(false) }
            LaunchedEffect(t.id) { delay(700); waited = true }
            if (turns.isEmpty() && (waited || !t.loaded || t.busy)) Column(Modifier.fillMaxSize(), Arrangement.spacedBy(12.dp, Alignment.CenterVertically), Alignment.CenterHorizontally) {
                if (!t.busy && t.loaded && !t.asleep) Ordalie()
                T(if (t.busy) t.status.ifBlank { "Working" } else t.empty, size = Size.Secondary, color = p.faint)
            }
            // Items never slide: a streamed line would set every row around it moving.
            LazyColumn(Modifier.fillMaxSize(), list, contentPadding = PaddingValues(top = 12.dp, bottom = pad)) {
                if (t.earlier) item(key = "earlier") {
                    val loading = earlier != null
                    Row(
                        Modifier.fillMaxWidth().press(enabled = !loading) {
                            val first = list.layoutInfo.visibleItemsInfo.firstOrNull { it.key != "earlier" && it.key != "end" }
                            earlier = Earlier(rows.firstOrNull()?.key, first?.key, first?.offset ?: 0)
                            rows.firstOrNull()?.key?.let { breaks = breaks + it }
                            follow = false
                            v.send("earlier", "tab" to t.id)
                        }.padding(vertical = 12.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally), verticalAlignment = Alignment.CenterVertically,
                    ) {
                        if (loading) TelemetryLoader(p.faint, size = 12.dp)
                        T(if (loading) "Loading earlier messages" else "Earlier messages", size = Size.Caption, color = p.faint)
                    }
                }
                itemsIndexed(turns, key = { _, b -> b.first().key }) { i, b ->
                    // A held finger opens the message's menu (DESIGN.md, "Message actions"), whose
                    // Select text lets the system select its words. Only the conversation's very first
                    // turn sits closer to the top: a turn that may get older ones above it keeps its
                    // spacing, so loading them leaves it where it is.
                    Box(Modifier.padding(top = if (i == 0 && !t.earlier) 4.dp else 22.dp)) { Turn(b, t, c) }
                }
                // Room under the last message, where the caret waits while Orb writes.
                item(key = "end") {
                    Box(Modifier.fillMaxWidth().height(24.dp).padding(start = Side, top = 4.dp)) {
                        if (t.streaming) Caret(p.amber)
                    }
                }
            }
        }
        androidx.compose.animation.AnimatedVisibility(banded, Modifier.align(Alignment.TopCenter), enter = fadeIn(motion(120)), exit = fadeOut(motion(120))) {
            Column(Modifier.fillMaxWidth()) {
                // Opaque on the pill's fill: translucent, the text scrolling under it showed through its words.
                Row(
                    Modifier.fillMaxWidth().height(BandHeight - 1.dp).background(p.float).press { turns.getOrNull(mine ?: -1)?.first()?.key?.let(::reveal) }
                        .semantics { contentDescription = "your last message" }.padding(horizontal = Side),
                    verticalAlignment = Alignment.CenterVertically,
                ) { T("↑  $mineText", size = Size.Secondary, color = p.meta, lines = 1) }
                Box(Modifier.fillMaxWidth().height(1.dp).background(p.track))
            }
        }
        Floating(c, t, rows, entry, fresh, Modifier.align(Alignment.BottomCenter).fillMaxWidth().padding(bottom = DockGap).onSizeChanged { floating = it.height }) { fresh?.first?.let(::reveal) }
    }
    Dock(c, t) { follow = true; fresh = null }
}

/** The band of your last message under the header: 28, then its hairline. */
private val BandHeight = 29.dp

/** How far the floating dock sits above the composer: the running pill's 6. */
private val DockGap = 6.dp

/** What the dock's one centred place shows: the new message chip or the running pill. */
private enum class Place { Chip, Pill }

/** The new message chip's count: [first] the earliest message not seen yet (its turn's key) and how many came. */
data class NewMessages(val first: String, val count: Int)

/** One more unseen message: the first stays the one the chip leads to. */
fun NewMessages?.plus(key: String) = this?.copy(count = count + 1) ?: NewMessages(key, 1)

/** What the chip says: `↓ New message`, `↓ 2 new messages`. */
fun chipWords(count: Int) = if (count > 1) "↓ $count new messages" else "↓ New message"

/** Failure text: crimson on the light panes; on the dark ones crimson is too dim to read, so the red ink. */
@Composable
fun failInk() = if (p.dark) p.ruptureInk else p.crimson

/** A conversation's folder: the last element of its path, Windows paths included. */
fun folderOf(cwd: String) = cwd.replace('\\', '/').trimEnd('/').substringAfterLast('/')

/**
 * The starter of a conversation another agent started, as its header names it: the starter's
 * current title when Home lists it, else the title part of `from.who` (`mac · Better-orb` gives
 * `Better-orb`).
 */
fun starterName(from: Origin, entries: List<Entry>): String {
    if (from.key.isNotEmpty()) entries.firstOrNull { it.key == from.key }?.let { return named(it.title) }
    val parts = from.who.split(" · ")
    return if (parts.size > 1) parts.drop(1).joinToString(" · ") else from.who
}

/** The conversation on an exchange's other end, `t:<peer>|<session>`; null when it is no conversation's (a subagent, an unknown session). */
fun relationKey(ex: Exchange): String? = if (ex.scope == "peer" && ex.peer.isNotEmpty() && ex.session.isNotEmpty()) "t:${ex.peer}|${ex.session}" else null

/**
 * The header: title, the device diamond, device and folder, and `↳ <starter>` when another agent
 * started it (a tap opens the starter); the run's elapsed time and the cost in Light numerals, then the menu.
 */
@Composable
private fun ChatHeader(c: Ctx, t: Tab, entry: Entry?) = Column(Modifier.fillMaxWidth().statusBarsPadding().padding(start = 4.dp, end = 4.dp, top = 2.dp, bottom = 4.dp)) {
    val now by rememberNow(1000)
    Row(verticalAlignment = Alignment.CenterVertically) {
        IconButton("home", onClick = c.nav::leave) { BackIcon(p.fg, size = 18.dp) }
        T(t.name, Modifier.weight(1f).press(onLong = { c.tabMenu(t) }) {}.padding(vertical = 6.dp), size = Size.Title, weight = Strong, lines = 1)
        MenuMark("menu") { c.nav.menu = true }
    }
    Row(Modifier.padding(start = 14.dp, end = 14.dp, bottom = 2.dp), verticalAlignment = Alignment.CenterVertically) {
        Diamond(hue(c.v.hue(t.peer)), 8.dp)
        Spacer(Modifier.width(8.dp))
        // The starter follows the device and folder, and goes under them when the line has no room for it.
        FlowRow(Modifier.weight(1f), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            T(listOf(t.where.ifEmpty { "This phone" }, folderOf(t.cwd)).filter(String::isNotEmpty).joinToString(" · "), size = Size.Secondary, color = p.meta, lines = 1)
            entry?.from?.let { from ->
                val name = starterName(from, c.v.home.entries)
                val faint = p.faint
                val meta = p.meta
                BasicText(
                    buildAnnotatedString { withStyle(SpanStyle(color = faint)) { append("↳ ") }; withStyle(SpanStyle(color = meta)) { append(name) } },
                    Modifier.press(enabled = from.key.isNotEmpty()) { c.open(from.key) }.semantics { contentDescription = "started by $name" },
                    style = type(Size.Secondary), maxLines = 1, overflow = androidx.compose.ui.text.style.TextOverflow.Ellipsis,
                )
            }
        }
        if (t.busy && t.since > 0) { Spacer(Modifier.width(12.dp)); Reading(clock(now - t.since), "elapsed", ink = p.mute) }
        if (t.cost > 0.0) { Spacer(Modifier.width(14.dp)); Reading("$" + "%.2f".format(java.util.Locale.ROOT, t.cost), "cost", ink = p.mute) }
    }
}

/**
 * The dock's ground under the log: the run's status and its plugins' lines when there are any
 * (words, so on the panel, not floating), then the composer, whose top edge the log runs down to.
 */
@Composable
private fun Dock(c: Ctx, t: Tab, sent: () -> Unit) {
    val open = (t.busy || t.waiting) && t.ask == null
    val said = (t.status.isNotBlank() && !open) || t.slots.isNotEmpty() || t.ask != null
    Column(Modifier.fillMaxWidth().padding(top = if (said) 6.dp else 0.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) { DockLines(t, open); PromptBox(t, c, c.palette(t)) { sent(); c.send(t, it) } }
}

@Composable
private fun DockLines(t: Tab, open: Boolean) {
    if (t.status.isNotBlank() && !open) T(t.status, Modifier.padding(horizontal = Side), size = Size.Caption, color = p.faint, lines = 1)
    // What its plugins show beside it: the task list, a status, the last notice.
    t.slots.forEach { s -> Box(Modifier.padding(horizontal = Side)) { Folded(s.lines.joinToString("\n"), if (s.alarm) failInk() else p.meta) } }
    // Asked something, it says so first, in red.
    t.ask?.let { a -> T("input · " + a.title.ifBlank { a.message }.ifBlank { "waiting for input" }, Modifier.padding(horizontal = Side), size = Size.Secondary, color = p.ruptureInk, lines = 2) }
}

/**
 * What floats over the log's bottom, from the top: the process list (DESIGN.md, "Process list");
 * the running pill, or in its place the new message chip; the messages waiting to land. Each casts
 * its soft shadow over the text behind it; nothing draws a band behind them, and between them the
 * log stays live to a finger.
 */
@Composable
private fun Floating(c: Ctx, t: Tab, rows: List<Row>, entry: Entry?, fresh: NewMessages?, modifier: Modifier, jump: () -> Unit) = Column(modifier, verticalArrangement = Arrangement.spacedBy(6.dp)) {
    val open = (t.busy || t.waiting) && t.ask == null
    val processes = processesOf(t, rows)
    val run = rows.lastOrNull { it.kind == "run" && it.live }
    val step = if (t.waiting) waitStep(processes) else pillStep(t, processes, run?.now?.ifEmpty { null } ?: entry?.detail?.ifEmpty { null })
    // The list's rows: what runs, and what just finished for a moment more.
    val lingering = remember(t.id) { Lingering() }
    val latest = rememberUpdatedState(processes)
    var shown by remember(t.id) { mutableStateOf(lingering.update(processes, Clock.now())) }
    LaunchedEffect(t.id) {
        snapshotFlow { latest.value }.collectLatest { procs ->
            while (true) {
                shown = lingering.update(procs, Clock.now())
                if (shown.all { it.live }) break
                delay(250)
            }
        }
    }
    // The pill's own process is the pill's; waiting, every background task lists.
    val rows2 = if (t.waiting) shown else shown.filter { it.key != step.named }
    var chosen by remember(t.id) { mutableStateOf<Boolean?>(null) }
    LaunchedEffect(open) { if (!open) chosen = null }
    val listed = rows2.isNotEmpty() && (chosen ?: (t.waiting || rows2.any { it.background }))
    AnimatedVisibility(listed, Modifier.fillMaxWidth(), enter = fadeIn(motion(160)), exit = fadeOut(motion(120, Motion.In))) {
        ProcessList(rows2, Modifier.padding(horizontal = 12.dp))
    }
    // One place, centred over the rows: the chip takes the pill's, never both at once (the one
    // leaves before the other comes).
    val rise = with(LocalDensity.current) { 6.dp.roundToPx() }
    val place = when { fresh != null -> Place.Chip; open -> Place.Pill; else -> null }
    var count by remember(t.id) { mutableIntStateOf(1) }
    if (fresh != null) count = fresh.count
    AnimatedVisibility(
        place != null, Modifier.fillMaxWidth(),
        enter = fadeIn(motion(160)) + slideInVertically(motion(160)) { rise },
        exit = fadeOut(motion(120, Motion.In)),
    ) {
        var held by remember { mutableStateOf(place ?: Place.Pill) }
        if (place != null) held = place
        val comes = motion<Float>(160, delay = 120)
        val goes = motion<Float>(120, Motion.In)
        AnimatedContent(
            held, Modifier.fillMaxWidth(),
            transitionSpec = { fadeIn(comes) togetherWith fadeOut(goes) using SizeTransform(clip = false) },
            contentAlignment = Alignment.Center, label = "place",
        ) { shown ->
            // A narrow phone gives the step the trace's room.
            BoxWithConstraints(Modifier.fillMaxWidth().padding(horizontal = 12.dp), contentAlignment = Alignment.Center) {
                if (shown == Place.Chip) NewMessageChip(c, t, count, jump)
                else RunningPill(c, t, step, trace = maxWidth >= 376.dp, slot = if (maxWidth >= 600.dp) 260.dp else 150.dp) { chosen = !listed }
            }
        }
    }
    QueuedMessages(t.queued, Modifier.padding(horizontal = 12.dp))
}

/**
 * The running pill, 30 tall, a capsule lifted by a light shadow: 作業中, the step in the present with
 * `+N` for what else runs, the live trace (left out on a narrow phone, where the step needs its
 * room), the running time in amber, `esc` to stop. The step sits in a fixed [slot] (narrower only
 * when the screen is), cut with an ellipsis, so the pill never changes width while it runs; a new
 * step flies in from below as the old one leaves upward, clipped by the slot, in 160 ms (cut under
 * reduced motion). While the turn
 * waits on background work: 待機, `waiting on` the newest task, its elapsed time in `meta`. A tap
 * opens or folds the process list.
 */
@Composable
private fun RunningPill(c: Ctx, t: Tab, step: PillStep, trace: Boolean, slot: Dp, toggle: () -> Unit) {
    val started = if (t.waiting) step.started else t.since.takeIf { it > 0 } ?: step.started
    val now by rememberNow(1000)
    Row(
        // The round ends need more room than square ones: the stamp and the key keep clear of the curve.
        Modifier.height(30.dp).pillLift().clip(Capsule).background(p.float).edge(Capsule).press(onClick = toggle)
            .semantics { contentDescription = "processes" }.padding(start = 6.dp, end = 5.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Stamp(if (t.waiting) Mark.Idle else Mark.Working, height = 18.dp)
        val reduced = LocalReducedMotion.current
        Row(Modifier.weight(1f, fill = false).width(slot), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            AnimatedContent(
                step.text, Modifier.weight(1f).clipToBounds(),
                transitionSpec = {
                    if (reduced) EnterTransition.None togetherWith ExitTransition.None
                    else (slideInVertically(tween(160, easing = Motion.Out)) { it } + fadeIn(tween(160, easing = Motion.Out))) togetherWith
                        (slideOutVertically(tween(160, easing = Motion.Out)) { -it } + fadeOut(tween(120, easing = Motion.In))) using SizeTransform(clip = true)
                },
                contentAlignment = Alignment.CenterStart, label = "step",
            ) { text -> T(text, size = Size.Step, color = p.mute, lines = 1, mono = true) }
            if (step.more > 0) T("+${step.more}", size = Size.Step, color = p.faint, lines = 1, mono = true)
        }
        if (trace && !t.waiting && t.trace != null) TraceLine(t.trace, "working", Modifier.size(56.dp, 16.dp))
        if (started > 0) BasicTextLight(clock(now - started), if (t.waiting) p.meta else p.amber, Size.Ui)
        Box(Modifier.clip(Soft).press { c.v.send("abort", "tab" to t.id) }.semantics { contentDescription = "stop" }) { Key("esc") }
    }
}

/**
 * The new message chip in the pill's place: `↓ New message` (`↓ 2 new messages`), Orb Sans 13 on
 * the pill's fill, a capsule with its soft shadow, the device diamond when the conversation is
 * another device's. A tap brings the first unseen message's first line under the header.
 */
@Composable
private fun NewMessageChip(c: Ctx, t: Tab, count: Int, jump: () -> Unit) = Row(
    Modifier.height(30.dp).lift().clip(Capsule).background(p.float).edge(Capsule).press(onClick = jump).padding(horizontal = 16.dp),
    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp),
) {
    if (t.peer.isNotEmpty() && t.peer != c.v.state.self) Diamond(hue(c.v.hue(t.peer)), 8.dp)
    T(chipWords(count), size = 13.sp, color = p.fg, lines = 1)
}

/**
 * A turn as the log shows it. A long press on a message opens its menu; `Select text` in it makes
 * the turn's words selectable, with the system's handles, until `Done`.
 */
@Composable
private fun Turn(rows: List<Row>, t: Tab, c: Ctx) {
    var selecting by remember(rows.first().key) { mutableStateOf(false) }
    val select = MessageAction("Select text") { selecting = true }
    if (selecting) Column(Modifier.fillMaxWidth()) {
        CompositionLocalProvider(LocalMessageMenu provides null) { SelectionContainer { TurnBody(rows, t, c, select) } }
        T("Done", Modifier.align(if (rows.first().kind == "you") Alignment.End else Alignment.Start).padding(horizontal = Side).clip(Pane).press { selecting = false }
            .padding(horizontal = 10.dp, vertical = 8.dp), size = Size.Caption, color = p.meta, lines = 1)
    } else TurnBody(rows, t, c, select)
}

/** What the person said, a recessed bubble at the right; Orb's turn, its work line, then what it wrote. */
@Composable
private fun TurnBody(rows: List<Row>, t: Tab, c: Ctx, select: MessageAction) {
    val ctx = LocalContext.current
    // A path Orb wrote, from the conversation's folder.
    val resolve: (String) -> String = { raw ->
        when {
            raw.startsWith("/") || raw.startsWith("~") -> raw
            t.cwd.isNotEmpty() -> "${t.cwd.trimEnd('/')}/$raw"
            else -> raw
        }
    }
    val openFile: (String) -> Unit = { c.nav.go(Screen.File(t.peer, resolve(it))) }
    // Images in what Orb wrote are files on the conversation's device, read through it.
    val figures = remember(t.peer, t.cwd) { Figures({ "file:${t.peer}:${resolve(it)}" }) { c.picture(t.peer, resolve(it)) } }
    val you = rows.singleOrNull()?.takeIf { it.kind == "you" }
    if (you != null) Column(Modifier.fillMaxWidth().padding(horizontal = Side), horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(6.dp)) {
        val scope = rememberCoroutineScope()
        var editing by remember(you.key, you.entryId) { mutableStateOf(false) }
        var draft by remember(you.key, you.text) { mutableStateOf(you.text) }
        var saving by remember(you.key) { mutableStateOf(false) }
        var editError by remember(you.key) { mutableStateOf<String?>(null) }
        if (you.via.isNotEmpty()) T("Sent from another device", size = Size.Caption, color = p.faint)
        Pictures(you.images, t, c)
        if (editing) {
            Column(Modifier.fillMaxWidth().clip(Bubble).background(p.recessed).padding(horizontal = 14.dp, vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                BasicTextField(
                    value = draft,
                    onValueChange = { draft = it; editError = null },
                    modifier = Modifier.fillMaxWidth().semantics { contentDescription = "edit message" },
                    textStyle = type(Size.Reading, p.fg),
                    cursorBrush = SolidColor(p.amber),
                )
                if (editError != null) T(editError!!, size = Size.Caption, color = failInk())
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(Gap, Alignment.End)) {
                    Btn("Cancel") { if (!saving) { editing = false; draft = you.text; editError = null } }
                    Btn("Save", inverted = true) {
                        if (saving || draft.trim().isEmpty()) return@Btn
                        saving = true
                        editError = null
                        scope.launch {
                            val r = c.v.editMessage(t.id, you.entryId, draft.trim())
                            saving = false
                            if (r.error != null) editError = r.error else editing = false
                        }
                    }
                }
            }
        } else if (you.text.isNotBlank()) Box(Modifier.fillMaxWidth(0.72f), contentAlignment = Alignment.CenterEnd) {
            // Yours, at right, one step darker than Orb's bubbles.
            BasicText(
                tokens(you.text, p.fg, p.panel, onLink = { openExternalLink(ctx, it) }, onFile = openFile),
                Modifier.held {
                    listOfNotNull(
                        MessageAction("Copy", copies = true) { ctx.clip(you.text) },
                        MessageAction("Edit and branch") { draft = you.text; editError = null; editing = true }.takeIf { you.entryId.isNotEmpty() },
                        MessageAction("Copy into the composer") { c.nav.insert = you.text },
                        MessageAction("Share…") { ctx.share(you.text) },
                        select,
                    )
                }.clip(Bubble).background(p.sunk).padding(horizontal = 15.dp, vertical = 11.dp),
                type(Size.Reading, p.fg).copy(lineHeight = 1.55.em),
            )
        }
        if (!editing && (you.branches.size > 1 || you.entryId.isNotEmpty())) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                if (you.branches.size > 1) {
                    val total = you.branches.size
                    val current = you.branch.coerceIn(1, total)
                    val idx = current - 1
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                        BranchIcon(p.faint, size = 12.dp)
                        Box(Modifier.press { c.v.switchBranch(t.id, you.branches[(idx - 1 + total) % total]) }.semantics { contentDescription = "previous branch" }.padding(horizontal = 6.dp, vertical = 4.dp)) {
                            ChevronIcon(IconDir.Left, p.meta, size = 12.dp)
                        }
                        T("$current / $total", size = Size.Caption, color = p.meta, mono = true)
                        Box(Modifier.press { c.v.switchBranch(t.id, you.branches[(idx + 1) % total]) }.semantics { contentDescription = "next branch" }.padding(horizontal = 6.dp, vertical = 4.dp)) {
                            ChevronIcon(IconDir.Right, p.meta, size = 12.dp)
                        }
                    }
                }
                if (you.entryId.isNotEmpty()) T("Edit", Modifier.press { draft = you.text; editError = null; editing = true }.padding(horizontal = 4.dp, vertical = 4.dp), size = Size.Caption, color = p.faint)
            }
        }
    } else Column(Modifier.fillMaxWidth().padding(horizontal = Side)) {
        val answer = remember(rows) { answerMarkdown(rows) }
        val whole = rows.count { it.kind == "md" && it.block != null } > 1
        // Words: the paragraph held, the whole answer, a quote of it in the reply.
        fun said(text: String) = listOfNotNull(
            MessageAction("Copy", copies = true) { ctx.clip(text) },
            MessageAction("Copy whole answer", copies = true) { ctx.clip(answer) }.takeIf { whole },
            select,
            MessageAction("Quote in reply") { c.nav.insert = quoted(text) },
            MessageAction("Share…") { ctx.share(text) },
        )
        // A block standing on its own: code and tables copy as themselves.
        fun standing(b: Block) = when (b.type) {
            "code", "art" -> listOf(MessageAction("Copy code", copies = true) { ctx.clip(cleanCodeCopy(b.text)) }, MessageAction("Share…") { ctx.share(b.text) })
            "table" -> tableText(b.rows).let { tsv -> listOf(MessageAction("Copy table", copies = true) { ctx.clip(tsv) }, MessageAction("Share…") { ctx.share(tsv) }) }
            else -> listOf(MessageAction("Copy whole answer", copies = true) { ctx.clip(answer) }, select, MessageAction("Share…") { ctx.share(answer) })
        }
        var last: Piece? = null
        pieces(rows).forEach { piece ->
            // Bubbles of one answer stack close; anything else keeps the column's spacing.
            val gap = when { last == null -> 0.dp; last is Piece.Words && piece is Piece.Words -> 4.dp; else -> 14.dp }
            last = piece
            Box(Modifier.padding(top = gap)) {
                when (piece) {
                    is Piece.Words -> Words(piece.rows) { b -> Box(Modifier.held { said(blockText(b)) }) { Markdown(b, onFile = openFile, figures = figures) } }
                    is Piece.Whole -> {
                        val r = piece.row
                        when (r.kind) {
                            "md" -> r.block?.let { b -> Box(Modifier.held { standing(b) }) { Markdown(b, onFile = openFile, figures = figures) } }
                            // A group with nothing finished yet says nothing: the running pill carries its step.
                            "run" -> if (r.say.isNotEmpty()) WorkLine(r, t, c)
                            "peer" -> r.exchange?.let { PeerExchangeView(it, c) }
                            "note" -> Folded(r.text, if (r.alarm) failInk() else p.meta)
                        }
                    }
                }
            }
            // What the tools showed the model stays in view.
            if (piece is Piece.Whole && piece.row.kind == "run") Pictures(piece.row.images, t, c)
        }
    }
}

/** What a turn of Orb's shows, in order: its words, a bubble each run of them, and everything else at the column's width. */
internal sealed interface Piece {
    /** Text blocks of one message, one after another: they share a bubble. */
    class Words(val rows: List<Row>) : Piece
    /** A work line, a note, an exchange, or a block too wide for a bubble (code, a drawing, a table, an image, a rule). */
    class Whole(val row: Row) : Piece
}

/** The blocks that are words, and so go in a bubble. */
private val WORDS = setOf("p", "h", "li", "quote")

/** Which message an md row belongs to: the view keys a message's blocks under its own key (`7.0.2` is block 2 of `7.0`); null when a key says none. */
private fun messageOf(key: String) = if (key.count { it == '.' } >= 2) key.substringBeforeLast('.') else null

/**
 * A turn's rows as the log draws them (docs/DESIGN.md, the conversation's tinted bubbles): the text
 * blocks of one message, one after another, share one bubble; a wide block, a work line or another
 * message (as both keys say) ends it.
 */
internal fun pieces(rows: List<Row>): List<Piece> = buildList {
    var words = mutableListOf<Row>()
    fun close() { if (words.isNotEmpty()) { add(Piece.Words(words)); words = mutableListOf() } }
    for (r in rows) {
        val block = r.block
        if (r.kind == "md" && block != null && block.type in WORDS) {
            val before = words.lastOrNull()?.let { messageOf(it.key) }
            val now = messageOf(r.key)
            if (before != null && now != null && before != now) close()
            words += r
        } else { close(); add(Piece.Whole(r)) }
    }
    close()
}

/**
 * Orb's words in a bubble at left: one step darker than the pane in light (`recessed`), one lighter
 * in dark (`raised`), radius 6, 11×15 in, at most 92% of the column; inline code in it on the next
 * step (`sunk` in light, `recessed` in dark).
 */
@Composable
private fun Words(rows: List<Row>, block: @Composable (Block) -> Unit) = Box(Modifier.fillMaxWidth(0.92f), contentAlignment = Alignment.CenterStart) {
    val dark = p.dark
    CompositionLocalProvider(LocalCodeChip provides if (dark) p.recessed else p.sunk) {
        Column(
            Modifier.clip(Bubble).background(if (dark) p.raised else p.recessed).padding(horizontal = 15.dp, vertical = 11.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) { rows.forEach { r -> r.block?.let { block(it) } } }
    }
}

/**
 * The room before a work line's outcome, time and chevron: an en and a thin space, 0.7 em. Being
 * spaces, a wrap hangs them at the end of the line instead of indenting the next one.
 */
internal const val GAP = "  "

/**
 * A work line: the steps between two pieces of prose, folded where they happened into the
 * sentence the view words of them (`Read 3 files, edited bucket.go, ran tests twice`), the
 * outcome (`42 passed` in active, `1 failed` in the failure ink), the duration in Light numerals
 * and a chevron. Live it says only what is done: the running pill carries the step under way. A
 * tap opens the step list, and a group with a failed step opens by itself; the list's height
 * eases over 180 ms, a cut under reduced motion.
 */
@Composable
private fun WorkLine(r: Row, t: Tab, c: Ctx) = Column(Modifier.fillMaxWidth()) {
    // Opened or closed by hand, it stays so; until then it is open when a step failed.
    var chosen by rememberSaveable(r.key) { mutableStateOf<Boolean?>(null) }
    val open = chosen ?: r.open
    val turn by animateFloatAsState(if (open) 90f else 0f, motion(180), label = "chevron")
    val ink = if (r.live) p.meta else p.faint
    val name = SpanStyle(fontFamily = Mono, fontSize = Size.Step, color = p.meta, fontFeatureSettings = "tnum")
    val passed = SpanStyle(color = p.active)
    val failed = SpanStyle(color = failInk())
    val time = SpanStyle(fontFamily = Mono, fontSize = Size.Step, fontWeight = Light, fontFeatureSettings = "tnum")
    // One text, so the outcome and the time flow on from the sentence's last line rather than under it.
    val line = remember(r.say, r.passed, r.failed, r.ms, r.live, name, passed, failed) {
        buildAnnotatedString {
            r.say.forEach { s -> if (s.code) withStyle(name) { append(s.text) } else append(s.text) }
            fun then(style: SpanStyle, text: String) { append(GAP); withStyle(style) { append(text) } }
            if (r.passed > 0) then(passed, "${r.passed}\u00A0passed")
            if (r.failed > 0) then(failed, "${r.failed}\u00A0failed")
            // Live, its steps so far would read as the whole: the header and the pill keep the time.
            if (r.ms > 0 && !r.live) then(time, seconds(r.ms))
            append(GAP)
            appendInlineContent("chevron", "›")
        }
    }
    val faint = p.faint
    val marks = mapOf(
        "chevron" to InlineTextContent(Placeholder(0.8.em, 1.em, PlaceholderVerticalAlign.TextCenter)) {
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { ChevronIcon(IconDir.Right, faint, Modifier.rotate(turn), size = 10.dp) }
        },
    )
    BasicText(
        line, Modifier.clip(Pane).press { chosen = !open }.semantics { contentDescription = if (open) "close steps" else "open steps" }.padding(vertical = 3.dp),
        style = type(Size.Step, ink), inlineContent = marks,
    )
    AnimatedVisibility(
        open, Modifier.fillMaxWidth(),
        enter = expandVertically(motion(180), Alignment.Top), exit = shrinkVertically(motion(180), Alignment.Top),
    ) { StepList(r, t, c) }
}

/**
 * The opened step list, on a block one fill step up: the run timeline across its top (承認 at its
 * end when the group's last test run passed), then one row per step: the last eight, the earlier
 * ones folded behind `N earlier steps`.
 */
@Composable
private fun StepList(r: Row, t: Tab, c: Ctx) = Column(
    Modifier.padding(top = 6.dp).fillMaxWidth().clip(Pane).background(p.float).padding(start = 12.dp, end = 12.dp, top = 12.dp, bottom = 8.dp),
) {
    val now by rememberNow(if (r.live) 1000 else 3_600_000)
    val approved = !r.live && r.passed > 0 && r.failed == 0
    val timed = segments(r.actions, now).isNotEmpty()
    if (timed || approved) Row(Modifier.fillMaxWidth().padding(bottom = 4.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        if (timed) RunTimeline(r.actions, r.live, Modifier.weight(1f), ground = p.float) else Spacer(Modifier.weight(1f))
        if (approved) Stamp(Mark.Approved)
    }
    // The last eight show; the earlier ones fold behind one line, a tap away (none is dropped).
    var all by remember(r.key) { mutableStateOf(false) }
    val hidden = if (all) 0 else (r.actions.size - 8).coerceAtLeast(0)
    if (hidden > 0) T("$hidden earlier steps", Modifier.press { all = true }.padding(vertical = 4.dp), size = Size.Caption, color = p.faint)
    r.actions.drop(hidden).forEach { Step(it, t, c, now) }
}

private val DIFF = Regex("""^\+(\d+) -(\d+)$""")

/**
 * A step: its verb in the human voice, what it acted on in the machine's, what came of it (失敗
 * when it failed) and how long it took, or its running time in amber. It opens onto what it was
 * given and returned, a thought onto its text.
 */
@Composable
private fun Step(a: Action, t: Tab, c: Ctx, now: Long) = Column(Modifier.fillMaxWidth()) {
    var open by remember { mutableStateOf(false) }
    var detail by remember { mutableStateOf<JSONObject?>(null) }
    LaunchedEffect(open, a.result, a.live) { if (open) detail = c.v.ask("detail", "tab" to t.id, "key" to a.key).obj }
    Row(
        Modifier.fillMaxWidth().heightIn(min = 26.dp).press { open = !open },
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        T(a.did, Modifier.width(58.dp), size = Size.Step, color = p.faint, lines = 1)
        T(a.target, Modifier.weight(1f), size = Size.Step, color = if (a.live) p.fg else p.mute, lines = 1, mono = true)
        val diff = DIFF.find(a.result.trim())
        when {
            a.live -> Unit
            a.failed -> {
                if (a.result.isNotEmpty() && a.result != "failed") T(a.result, Modifier.widthIn(max = 96.dp), size = Size.Step, color = failInk(), lines = 1, mono = true)
                Stamp(Mark.Failed, height = 18.dp)
            }
            diff != null -> Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                T("+" + diff.groupValues[1], size = Size.Step, color = p.plus, lines = 1, mono = true)
                T("−" + diff.groupValues[2], size = Size.Step, color = p.minus, lines = 1, mono = true)
            }
            a.result.isNotEmpty() -> T(a.result, Modifier.widthIn(max = 104.dp), size = Size.Step, color = p.meta, lines = 1, mono = true)
        }
        Box(Modifier.widthIn(min = 34.dp), contentAlignment = Alignment.CenterEnd) {
            when {
                a.live && a.started > 0 -> BasicText(clock(now - a.started), style = mono(Size.Step, p.amber, Light))
                a.ms != null -> BasicText(seconds(a.ms), style = mono(Size.Step, p.faint, Light))
            }
        }
    }
    if (open) Panel {
        val d = detail
        val diff = d?.optString("diff").orEmpty().trimEnd('\n')
        if (a.verb == "thought") BasicText(d?.optString("text").orEmpty().ifEmpty { "…" }, style = type(Size.Secondary, p.mute))
        // An edit shows what it changed, its lines inked by what happened to them.
        else if (diff.isNotEmpty()) Column {
            diff.lines().forEach { line ->
                val ink = when { line.startsWith('+') -> p.plus; line.startsWith('-') -> p.minus; else -> p.meta }
                BasicText(line, style = mono(Size.Caption, ink))
            }
        }
        else {
            val args = d?.optString("args").orEmpty()
            if (args.isNotBlank()) {
                BasicText(args, style = mono(Size.Caption, p.mute))
                Spacer(Modifier.height(6.dp))
            }
            BasicText(d?.optString("output") ?: "…", style = mono(Size.Caption, if (a.failed) failInk() else p.mute))
        }
    }
}

/** What a step opens onto: a height-capped tray under it, on the list's ground. */
@Composable
private fun Panel(content: @Composable ColumnScope.() -> Unit) = Column(
    Modifier.padding(top = 2.dp, bottom = 6.dp).fillMaxWidth().heightIn(max = 260.dp).clip(Pane).background(p.panel)
        .verticalScroll(rememberScrollState()).padding(horizontal = 12.dp, vertical = 10.dp),
    verticalArrangement = Arrangement.spacedBy(4.dp), content = content,
)

/** Long errors fold to three lines; a tap opens them. */
@Composable
private fun Folded(text: String, color: Color) {
    var open by remember { mutableStateOf(false) }
    Box(Modifier.press { open = !open }) { T(text, size = Size.Secondary, color = color, lines = if (open) Int.MAX_VALUE else 3) }
}

/** A message between agents (a Mitosis peer or a local subagent) on a raised block; a subagent's
 *  children each say how they stand, and its reply opens below. With a conversation on its other
 *  end, a quiet link at its right opens it: `starter ›` on the way in, `open ›` on the way out. */
@Composable
private fun PeerExchangeView(ex: Exchange, c: Ctx) = Column(Modifier.fillMaxWidth().clip(Pane).background(p.raised).animateContentSize(motion(180)).padding(horizontal = 12.dp, vertical = 9.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
    var open by remember { mutableStateOf(false) }
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        ArrowIcon(if (ex.dir == "in") IconDir.Left else IconDir.Right, p.meta, size = 12.dp)
        T(ex.who, Modifier.weight(1f), size = Size.Secondary, weight = Medium, color = p.fg, lines = 1)
        if (ex.status.isNotEmpty()) T(ex.status, size = Size.Caption, color = if (ex.failed) failInk() else p.faint, lines = 1)
        relationKey(ex)?.let { key ->
            val incoming = ex.dir == "in"
            Row(
                Modifier.heightIn(min = 28.dp).clip(Soft).press { c.open(key) }
                    .semantics(mergeDescendants = true) { contentDescription = if (incoming) "open the conversation that started this one" else "open that conversation" }
                    .padding(start = 4.dp),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                T(if (incoming) "starter" else "open", size = Size.Secondary, color = p.meta, lines = 1)
                ChevronIcon(IconDir.Right, p.meta, size = 9.dp)
            }
        }
    }
    if (ex.children.isNotEmpty()) {
        var inspectedChild by remember { mutableStateOf<Int?>(null) }
        ex.children.forEachIndexed { idx, child ->
            val expanded = inspectedChild == idx
            val childState = when {
                child.error -> "failed"
                child.state.isNotBlank() -> child.state
                ex.live -> "running"
                else -> "completed"
            }
            val failed = childState.equals("failed", ignoreCase = true) || childState.equals("error", ignoreCase = true)
            Column(Modifier.fillMaxWidth().press { inspectedChild = if (expanded) null else idx }, verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    ProcessStateBadge(childState)
                    T(child.agent.ifBlank { "subagent" }, size = Size.Caption, weight = Strong, color = if (failed) failInk() else p.fg, lines = 1)
                    if (child.prompt.isNotBlank()) T(child.prompt, Modifier.weight(1f), size = Size.Caption, color = p.mute, lines = if (expanded) Int.MAX_VALUE else 1)
                }
                if (expanded && child.step.isNotBlank()) T(child.step, Modifier.padding(start = 28.dp), size = Size.Caption, color = p.meta, mono = true)
            }
        }
    } else if (ex.text.isNotBlank()) {
        BasicText(ex.text, style = type(Size.Secondary, p.fg))
    }
    if (ex.scope == "subagent" && (ex.reply.isNotBlank() || ex.steps.isNotBlank())) {
        val preview = if (open) "Hide reply" else ex.reply.lineSequence().map { it.trim() }.firstOrNull { it.isNotEmpty() } ?: "View details"
        T(preview, Modifier.press { open = !open }.padding(vertical = 2.dp), size = Size.Caption, color = p.faint, lines = if (open) 1 else 2)
        if (open) Column(Modifier.fillMaxWidth().clip(Pane).background(p.recessed).padding(10.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            if (ex.steps.isNotBlank()) BasicText(ex.steps, style = mono(Size.Caption, p.meta))
            if (ex.reply.isNotBlank()) BasicText(ex.reply, style = type(Size.Secondary, p.fg))
        }
    }
}

/** A row of thumbnails, fetched small from the Orb; a tap opens the conversation's image gallery at that image. */
@Composable
private fun Pictures(images: List<String>, t: Tab, c: Ctx) {
    if (images.isNotEmpty()) Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        images.forEach { ref ->
            Picture(ref, 384, { c.image(t.id, ref, it) }, Modifier.height(112.dp).clip(Pane).press {
                val all = c.v.rows[t.id].orEmpty().flatMap { r ->
                    if (r.kind == "you" || r.kind == "run") r.images else emptyList()
                }
                val refs = if (all.isNotEmpty()) all else images
                val index = refs.indexOf(ref).coerceAtLeast(0)
                c.view(ImageGallery(t.id, refs, index))
            })
        }
    }
}

private val TOKEN_RE = Regex("""(?<=^|\s)(/skill:[\w.-]+|@[^\s]+|#[\w-]+)""")
private val URL_RE = Regex("""(?<![@/\w])https?://[^\s<>"]+""")

/** Cited files, skills, references, and clickable bare URLs stay recognisable after sending. */
fun tokens(text: String, fg: Color, bg: Color, onLink: ((String) -> Unit)? = null, onFile: ((String) -> Unit)? = null): AnnotatedString = buildAnnotatedString {
    append(text)
    TOKEN_RE.findAll(text).forEach { m ->
        if (m.value[0] == '@' && onFile != null) {
            val filePath = m.value.drop(1)
            addLink(
                LinkAnnotation.Clickable(
                    tag = "file",
                    styles = TextLinkStyles(style = SpanStyle(textDecoration = TextDecoration.Underline)),
                    linkInteractionListener = LinkInteractionListener { onFile(filePath) },
                ),
                start = m.range.first,
                end = m.range.last + 1,
            )
        } else {
            addStyle(if (m.value[0] == '/') SpanStyle(color = bg, background = fg) else SpanStyle(textDecoration = TextDecoration.Underline), m.range.first, m.range.last + 1)
        }
    }
    URL_RE.findAll(text).forEach { m ->
        var url = m.value
        while (url.isNotEmpty()) {
            val last = url.last()
            val strip = when (last) {
                '.', ',', ';', ':', '!', '?', '\'', '>', ']', '}' -> true
                ')' -> url.count { it == ')' } > url.count { it == '(' }
                else -> false
            }
            if (!strip) break
            url = url.dropLast(1)
        }
        if (url.length > "https://".length || (url.startsWith("http://") && url.length > "http://".length)) {
            val start = m.range.first
            val end = start + url.length
            val clean = url
            addLink(
                LinkAnnotation.Url(
                    url = clean,
                    styles = TextLinkStyles(style = SpanStyle(textDecoration = TextDecoration.Underline)),
                    linkInteractionListener = onLink?.let { fn -> LinkInteractionListener { fn(clean) } },
                ),
                start = start,
                end = end,
            )
        }
    }
}

/** Another device is driving this session: one raised notice, with stop and, where given, dismiss. */
@Composable
fun PatternBlue(stop: () -> Unit, dismiss: (() -> Unit)? = null) = Row(
    Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp).clip(Pane).background(p.raised).padding(start = 14.dp, end = 6.dp, top = 8.dp, bottom = 8.dp),
    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp),
) {
    T("Another device is controlling this session", Modifier.weight(1f), size = Size.Secondary, color = p.fg, lines = 2)
    Btn("Stop", inverted = true, onClick = stop)
    if (dismiss != null) Box(Modifier.press(onClick = dismiss).semantics { contentDescription = "close" }.padding(8.dp), contentAlignment = Alignment.Center) {
        CloseIcon(p.meta, size = 12.dp)
    }
}
