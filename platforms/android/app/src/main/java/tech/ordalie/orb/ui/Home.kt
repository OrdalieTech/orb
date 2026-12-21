package tech.ordalie.orb.ui

import androidx.compose.animation.*
import androidx.compose.animation.core.*
import androidx.compose.foundation.*
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
import androidx.compose.foundation.interaction.collectIsHoveredAsState
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.*
import java.time.Instant
import java.time.ZoneId
import java.time.temporal.ChronoUnit
import java.util.Locale
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.first
import tech.ordalie.orb.core.*

/**
 * Home: search and new at the top, then every conversation on every machine in one list in the
 * view's order (working ones first, newest run first, then the rest by latest activity; never
 * grouped by device) under date labels; this phone and its devices with the grid button, then the
 * route and the composer start a new one. Search pushes its own page.
 */
@Composable
fun ColumnScope.Home(c: Ctx) {
    val v = c.v
    val hasAnyModel = (c.fresh?.models?.isNotEmpty() == true) || v.state.tabs.any { it.models.isNotEmpty() }
    var onboardDismissed by rememberSaveable { mutableStateOf(false) }
    val showOnboarding = !onboardDismissed && v.state.up && c.fresh != null && !hasAnyModel
    Column(Modifier.weight(1f).fillMaxWidth().background(p.side).statusBarsPadding()) {
        HomeBar(c)
        Notice(c)
        Box(Modifier.padding(horizontal = Margin)) { Launching(c) }
        if (showOnboarding) Onboarding(v.home.machines.any { !it.self && it.connected },
            onConnect = { c.nav.go(Screen.Providers(c.nav.target?.first?.ifEmpty { null } ?: v.state.self)) }, onPair = { c.nav.go(Screen.Mitosis) }) { onboardDismissed = true }
        Activity(c, Modifier.weight(1f))
    }
    Column(Modifier.fillMaxWidth().background(p.side)) {
        Footer(c)
        HomeRoute(c, Modifier.padding(start = 20.dp, end = 20.dp, bottom = 12.dp))
        PromptBox(null, c, c.palette(null), ground = p.side) { c.send(null, it) }
    }
}

/** The wordmark, then two square buttons: search (its page) and new conversation. */
@Composable
fun HomeBar(c: Ctx) =
    Row(Modifier.fillMaxWidth().height(60.dp).padding(start = 18.dp, end = 12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        Wordmark()
        Spacer(Modifier.weight(1f))
        Square("search", onClick = { c.nav.go(Screen.Search) }) { SearchIcon(p.mute, size = 15.dp) }
        Square("new conversation", onClick = { c.nav.go(Screen.New) }) { PlusIcon(p.mute, size = 14.dp) }
    }

/** A square icon button, radius 4, one fill step up from the side. */
@Composable
fun Square(description: String, modifier: Modifier = Modifier, onClick: () -> Unit, glyph: @Composable () -> Unit) =
    Box(modifier.size(38.dp).press(onClick = onClick).clip(Pane).background(p.float).semantics { contentDescription = description }, contentAlignment = Alignment.Center) { glyph() }

/** ORB, condensed and tall. */
@Composable
fun Wordmark(ink: Color = p.fg) = T(
    "ORB",
    Modifier.graphicsLayer { scaleX = 0.92f; scaleY = 1.4f; transformOrigin = TransformOrigin(0f, 0.5f) },
    size = 18.sp, weight = FontWeight.Bold, color = ink, lines = 1, mono = true,
)

/** A filter field over a list (the overview's, opened with `/`). */
@Composable
fun Filter(value: String, modifier: Modifier = Modifier, hint: String = "Search conversations", focused: (Boolean) -> Unit = {}, set: (String) -> Unit) {
    val focus = remember { FocusRequester() }
    DisposableEffect(Unit) { onDispose { focused(false) } }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    Row(modifier.fillMaxWidth().height(40.dp).clip(Pane).background(p.recessed).padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically) {
        SearchIcon(p.faint, size = 14.dp)
        Spacer(Modifier.width(10.dp))
        Box(Modifier.weight(1f)) {
            BasicTextField(value, set, Modifier.fillMaxWidth().focusRequester(focus).onFocusChanged { focused(it.isFocused) }.semantics { contentDescription = "filter" }, textStyle = type(Size.Ui, p.fg), cursorBrush = SolidColor(p.amber), singleLine = true)
            if (value.isEmpty()) T(hint, size = Size.Ui, color = p.faint, lines = 1)
        }
        if (value.isNotEmpty()) Box(Modifier.press { set("") }.semantics { contentDescription = "clear filter" }.padding(6.dp)) { CloseIcon(p.meta, size = 11.dp) }
    }
}

/** The plan windows Home shows: those of the conversation that read them last. */
fun homeUsage(v: View): Pair<Tab, Usage>? = v.state.tabs.mapNotNull { t -> t.usage?.takeIf { it.windows.isNotEmpty() }?.let { t to it } }.maxByOrNull { it.second.at }

/** The used share of the shortest window, the one nearest to running out first. */
fun headline(u: Usage): Window? = orbitOrder(u.windows).firstOrNull()

/**
 * The date label a row falls under, by its latest activity in local time: `Today` (working rows
 * always), `Yesterday`, `Last 7 days`, `Last 30 days`, then its month, with the year when it is
 * not this one. A row that has never moved says `Earlier`.
 */
fun group(modified: Long, working: Boolean, now: Long, zone: ZoneId = ZoneId.systemDefault()): String {
    if (working) return "Today"
    if (modified <= 0) return "Earlier"
    val day = Instant.ofEpochMilli(modified).atZone(zone).toLocalDate()
    val today = Instant.ofEpochMilli(now).atZone(zone).toLocalDate()
    val days = ChronoUnit.DAYS.between(day, today)
    return when {
        days <= 0 -> "Today"
        days == 1L -> "Yesterday"
        days <= 7 -> "Last 7 days"
        days <= 30 -> "Last 30 days"
        else -> day.month.getDisplayName(java.time.format.TextStyle.FULL, Locale.ENGLISH) + if (day.year != today.year) " ${day.year}" else ""
    }
}

/** Whether a row counts as working for its place and label: its run under way, as the view orders it. */
internal val Entry.working get() = state == "working" || since > 0

/**
 * [list] under its date labels (caption size, `faint`, 14 above each but the first), each row
 * drawn by [row]. Labels and rows fade in and slide to their places as the order changes.
 */
fun LazyListScope.dated(list: List<Entry>, now: Long, row: @Composable LazyItemScope.(Entry) -> Unit) {
    var last = ""
    list.forEach { e ->
        val g = group(e.modified, e.working, now)
        if (g != last) {
            val top = if (last.isEmpty()) 2.dp else 14.dp
            last = g
            item(key = "group:$g:${e.key}") {
                T(g, Modifier.animateItem(fadeInSpec = motion(150), placementSpec = motion(180), fadeOutSpec = motion(120)).padding(start = 18.dp, top = top, bottom = 4.dp), size = Size.Caption, color = p.faint, lines = 1)
            }
        }
        item(key = e.key) { row(e) }
    }
}

/**
 * The conversations, in the order the view sends them, held still under touch: while a finger is
 * down, the list scrolls or a row stands open, and a moment after ([HeldOrder]). Rows draw lazily.
 * The list holds a month (DESIGN.md, "Sidebar length"): it ends with `Older conversations · N`,
 * which asks the view for the next page once it comes into view (or on a tap); they arrive under
 * their month labels. A left swipe on a row reveals its archive and delete keys, and with a
 * pointer on a wide screen hovering shows them in place of its age (DESIGN.md, "Row actions").
 */
@Composable
private fun Activity(c: Ctx, modifier: Modifier) {
    val v = c.v
    val list = rememberLazyListState()
    var touching by remember { mutableStateOf(false) }
    // The row swiped open, the row asking whether to delete for good, and rows taken out before the view says so.
    var opened by remember { mutableStateOf<String?>(null) }
    var asking by remember { mutableStateOf<String?>(null) }
    var gone by remember { mutableStateOf(emptySet<String>()) }
    var archived by remember { mutableStateOf<Entry?>(null) }
    LaunchedEffect(archived) { if (archived != null) { delay(5_000); archived = null } }
    // An undone archive comes back to its place at once, held or not, before the view lists it again:
    // where each archived row was, and the rows put back, until the view has them again.
    var places by remember { mutableStateOf(emptyMap<String, Int>()) }
    var back by remember { mutableStateOf(emptyMap<String, Entry>()) }
    val listed = v.home.entries.map { it.key }
    val truth = listed + back.keys.filter { it !in listed }
    val order = rememberHeldOrder(truth, touching || list.isScrollInProgress || opened != null || asking != null, back.keys.associateWith { places[it] ?: 0 })
    LaunchedEffect(listed, order) { back = back.filterKeys { it !in listed || it !in order } }
    val byKey = back + v.home.entries.associateBy { it.key }
    val shown = order.mapNotNull(byKey::get).filter { it.key !in gone }
    val now by rememberNow(1000)
    val pointer = LocalConfiguration.current.screenWidthDp >= 600
    // Wide as the other apps take it, rows are the sidebar's 34 (52); on a phone, 48 (66) for the finger.
    val wide = LocalConfiguration.current.screenWidthDp >= 760
    val self = v.state.self
    fun archive(e: Entry) {
        opened = null; asking = null
        places = places + (e.key to order.indexOf(e.key).coerceAtLeast(0))
        gone = gone + e.key
        archived = e
        v.archive(e.key, true) { error -> if (error != null) { gone = gone - e.key; if (archived?.key == e.key) archived = null } }
    }
    fun ask(e: Entry) { opened = null; asking = e.key }
    Box(modifier.fillMaxWidth()) {
        LazyColumn(
            Modifier.fillMaxSize().touching { touching = it },
            state = list,
            contentPadding = PaddingValues(bottom = 8.dp),
        ) {
            dated(shown, now) { e ->
                val keys: @Composable RowScope.(Boolean) -> Unit = { swiped -> RowKeys(e, swiped, { archive(e) }) { ask(e) } }
                SwipeRow(
                    open = opened == e.key, count = if (e.deletable) 2 else 1,
                    onOpen = { open -> opened = if (open) e.key else null; if (open && asking == e.key) asking = null },
                    keys = { keys(true) },
                    modifier = Modifier.animateItem(fadeInSpec = motion(150), placementSpec = motion(180), fadeOutSpec = motion(120)),
                ) {
                    HomeRow(
                        e, now, device = if (e.machine == self) "" else e.where, wide = wide,
                        Modifier.padding(horizontal = 8.dp, vertical = 1.dp), onLong = { c.threadMenu(e) },
                        hoverKeys = if (pointer) { { keys(false) } } else null,
                        confirm = if (asking == e.key) { { DeleteConfirm(onDelete = { asking = null; gone = gone + e.key; v.send("delete", "key" to e.key) }) { asking = null } } } else null,
                    ) { if (opened != null) opened = null else c.open(e.key) }
                }
            }
            // A month is listed; the rest comes a page at a time as the list reaches its end.
            if (v.home.older > 0) item(key = "older") {
                LaunchedEffect(v.home.older, v.home.entries.size) { v.send("older") }
                T(
                    "Older conversations · ${v.home.older}",
                    Modifier.fillMaxWidth().press { v.send("older") }.padding(start = 18.dp, top = 14.dp, bottom = 10.dp),
                    size = Size.Caption, color = p.faint, lines = 1,
                )
            }
            // Until the view sends Home (its Mitosis starting), words rather than an empty list.
            if (v.home.machines.isEmpty()) item(key = "loading") {
                T("Reading conversations…", Modifier.padding(horizontal = 18.dp, vertical = 18.dp), color = p.meta)
            }
        }
        // Archived: the row went at once; for 5 s it can come back.
        val rise = with(LocalDensity.current) { 6.dp.roundToPx() }
        AnimatedVisibility(
            archived != null, Modifier.align(Alignment.BottomCenter).padding(bottom = 10.dp),
            enter = fadeIn(motion(160)) + slideInVertically(motion(160)) { rise }, exit = fadeOut(motion(120, Motion.In)),
        ) {
            var last by remember { mutableStateOf(archived) }
            if (archived != null) last = archived
            Row(
                Modifier.height(36.dp).lift().clip(Capsule).background(p.float).padding(start = 16.dp, end = 6.dp),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                T("Archived", size = 13.sp, color = p.fg, lines = 1)
                T("·", size = 13.sp, color = p.faint, lines = 1)
                T("undo", Modifier.clip(Capsule).press {
                    last?.let { e -> archived = null; back = back + (e.key to e); gone = gone - e.key; v.archive(e.key, false) }
                }.padding(horizontal = 10.dp, vertical = 6.dp), size = 13.sp, color = p.fg, weight = Strong, lines = 1)
            }
        }
    }
}

/**
 * A row that a left swipe opens onto its [keys], behind it at its right; a right swipe, or a tap
 * on the row, closes it. It settles open past half way or on a leftward flick, in 180 ms (cut
 * under reduced motion). [count] is how many 64-wide keys it reveals.
 */
@Composable
private fun SwipeRow(open: Boolean, count: Int, onOpen: (Boolean) -> Unit, keys: @Composable RowScope.() -> Unit, modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    val reveal = with(LocalDensity.current) { (KeyWidth * count + 8.dp).toPx() }
    val x = remember { mutableFloatStateOf(0f) }
    val reduced = LocalReducedMotion.current
    val latest by rememberUpdatedState(onOpen)
    LaunchedEffect(open, reveal) {
        val to = if (open) -reveal else 0f
        if (reduced) x.floatValue = to else animate(x.floatValue, to, animationSpec = tween(180, easing = Motion.Out)) { v, _ -> x.floatValue = v }
    }
    Box(modifier.fillMaxWidth()) {
        if (x.floatValue < 0f) Row(Modifier.matchParentSize().padding(end = 8.dp, top = 1.dp, bottom = 1.dp), horizontalArrangement = Arrangement.spacedBy(2.dp, Alignment.End), content = keys)
        Box(
            Modifier.fillMaxWidth().graphicsLayer { translationX = x.floatValue }.background(p.side)
                .draggable(
                    rememberDraggableState { d -> x.floatValue = (x.floatValue + d).coerceIn(-reveal, 0f) },
                    Orientation.Horizontal,
                    onDragStopped = { speed ->
                        val go = x.floatValue < -reveal / 2 && speed < 600f || speed < -600f
                        latest(go)
                        val to = if (go) -reveal else 0f
                        if (reduced) x.floatValue = to else animate(x.floatValue, to, animationSpec = tween(180, easing = Motion.Out)) { v, _ -> x.floatValue = v }
                    },
                ),
        ) { content() }
    }
}

/** How wide a swiped row's keys are. */
private val KeyWidth = 64.dp

/**
 * A row's archive and delete keys: behind it when [swiped] (archive on `sunk`, delete in crimson,
 * the row's height), else on hover in place of its age (24 square, 14 glyphs in `faint`, `fg`
 * under the pointer). Delete is there only when the view can delete the conversation.
 */
@Composable
private fun RowScope.RowKeys(e: Entry, swiped: Boolean, archive: () -> Unit, delete: () -> Unit) {
    if (swiped) {
        Box(Modifier.width(KeyWidth).fillMaxHeight().clip(Pane).background(p.sunk).press(onClick = archive).semantics { contentDescription = "archive conversation" }, contentAlignment = Alignment.Center) {
            ArchiveIcon(p.fg, size = 16.dp)
        }
        if (e.deletable) Box(Modifier.width(KeyWidth).fillMaxHeight().clip(Pane).background(p.crimson).press(onClick = delete).semantics { contentDescription = "delete conversation" }, contentAlignment = Alignment.Center) {
            TrashIcon(Ink.White, size = 16.dp)
        }
    } else {
        HoverKey("archive conversation", archive) { ink -> ArchiveIcon(ink, size = 14.dp) }
        if (e.deletable) HoverKey("delete conversation", delete) { ink -> TrashIcon(ink, size = 14.dp) }
    }
}

@Composable
private fun HoverKey(description: String, onClick: () -> Unit, glyph: @Composable (Color) -> Unit) {
    val source = remember { androidx.compose.foundation.interaction.MutableInteractionSource() }
    val hovered by source.collectIsHoveredAsState()
    Box(Modifier.size(24.dp).clip(Soft).hoverable(source).press(onClick = onClick).semantics { contentDescription = description }, contentAlignment = Alignment.Center) {
        glyph(if (hovered) p.fg else p.faint)
    }
}

/** Delete asks first, on a second line the row opens: `Delete forever?` in crimson, then `delete` and `keep`. */
@Composable
private fun DeleteConfirm(onDelete: () -> Unit, onKeep: () -> Unit) = Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
    T("Delete forever?", Modifier.weight(1f, fill = false), size = Size.Secondary, color = failInk(), lines = 1)
    Box(Modifier.clip(Soft).background(p.crimson).press(onClick = onDelete).padding(horizontal = 8.dp, vertical = 3.dp)) { T("delete", size = Size.Caption, color = Ink.White, lines = 1, mono = true) }
    Box(Modifier.clip(Soft).background(p.recessed).press(onClick = onKeep).padding(horizontal = 8.dp, vertical = 3.dp)) { T("keep", size = Size.Caption, color = p.fg, lines = 1, mono = true) }
}

/**
 * Under the list: this phone and how many devices it is paired with (they open devices and
 * pairing), and the grid button that opens Overview, Usage and Settings.
 */
@Composable
private fun Footer(c: Ctx) {
    val others = c.v.home.machines.count { !it.self }
    Row(Modifier.fillMaxWidth().height(52.dp).padding(start = 8.dp, end = 12.dp), verticalAlignment = Alignment.CenterVertically) {
        Row(Modifier.weight(1f).clip(Pane).press { c.nav.go(Screen.Mitosis) }.semantics { contentDescription = "devices" }.padding(horizontal = 10.dp, vertical = 9.dp),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            T("This phone", size = Size.Ui, color = p.mute, lines = 1)
            if (others == 0) T("pair a device", size = Size.Secondary, color = p.fg, lines = 1)
            else T("$others device" + if (others == 1) "" else "s", size = Size.Secondary, color = p.faint, lines = 1, mono = true)
        }
        Square("overview, usage and settings", onClick = { c.nav.menu = true }) { OverviewGlyph(p.mute, size = 15.dp) }
    }
}

/**
 * A row's second line, a plain subtitle: the device, then the question in red ink, the step under
 * way, or the failure in crimson; at rest, who started it when another agent did (`from mac ·
 * Better-orb`), else the folder.
 */
@Composable
fun subtitle(e: Entry): AnnotatedString {
    val meta = p.meta; val ask = p.ruptureInk; val fail = failInk()
    return buildAnnotatedString {
        withStyle(SpanStyle(color = meta)) { append(e.where.ifEmpty { "This phone" }) }
        val (said, ink) = when {
            e.detail.isEmpty() -> "" to meta
            e.state == "asking" -> e.detail to ask
            e.state == "working" -> e.detail to meta
            e.state == "failed" -> "Failed: ${e.detail}" to fail
            else -> "" to meta
        }
        val rest = said.ifEmpty { e.from?.let { "from ${it.who}" } ?: e.folder }
        if (rest.isNotEmpty()) { withStyle(SpanStyle(color = meta)) { append(" · ") }; withStyle(SpanStyle(color = if (said.isEmpty()) meta else ink)) { append(rest) } }
    }
}

/** A row's age at right: the running time in amber Light numerals while it works, `now` in red ink when it asks, else the age (in `fg` with news). */
@Composable
private fun Age(e: Entry, now: Long, news: Boolean) = when {
    e.state == "working" && e.since > 0 -> BasicText(clock(now - e.since), style = mono(Size.Caption, p.amber, Light))
    e.state == "asking" -> T("now", size = Size.Caption, color = p.ruptureInk, lines = 1)
    else -> T(ago(e.modified, now), size = Size.Caption, color = if (news) p.fg else p.faint, lines = 1)
}

/**
 * A conversation as search lists it, in two lines and with nothing in front: its title and, at
 * right, its age, its running time in amber while it works, or `now` in red ink when it needs
 * you; then the plain subtitle. With news (answers that finished out of sight, loaded or not), its
 * title is semibold, its age in `fg` and the finished-answers dot after it (none on a question:
 * its red `now` says it); semibold too when it needs you.
 */
@Composable
fun ActivityRow(e: Entry, now: Long, modifier: Modifier = Modifier, selected: Boolean = false, onLong: (() -> Unit)? = null, onClick: () -> Unit) = Column(
    modifier.fillMaxWidth().clip(Pane).background(if (selected) (if (p.dark) p.recessed else p.sunk) else Color.Transparent).press(onLong = onLong, onClick = onClick)
        .padding(start = 10.dp, end = 10.dp, top = 9.dp, bottom = 10.dp)
        .semantics { if (e.unread > 0 && !selected) stateDescription = "${e.unread} new" },
    verticalArrangement = Arrangement.spacedBy(2.dp),
) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        val news = e.unread > 0 && !selected
        T(named(e.title), Modifier.weight(1f), size = Size.Item, weight = if (selected || e.state == "asking" || news) Strong else Regular, lines = 1)
        Spacer(Modifier.width(10.dp))
        Age(e, now, news)
        if (dotted(e.unread, e.state == "asking", selected)) NewDot()
    }
    Crossfade(subtitle(e), Modifier.fillMaxWidth(), motion(150), label = "preview") { text ->
        BasicText(text, style = type(Size.Secondary), maxLines = 1, overflow = androidx.compose.ui.text.style.TextOverflow.Ellipsis)
    }
}

/**
 * What a Home row says on its second line, or null: the step while it works, the question while
 * it asks, the failure after a failed run (until it shows). Nothing else: no folder, no starter, no
 * last answer; the conversation's header says those.
 */
fun secondLine(e: Entry): String? = when {
    e.state == "working" || e.state == "asking" -> e.detail.ifEmpty { null }
    e.state == "failed" -> if (e.detail.isEmpty()) "Failed" else "Failed: ${e.detail}"
    else -> null
}

/**
 * A Home row (DESIGN.md, "Sidebar"), one line with nothing in front, 48 tall for the finger (34
 * [wide]): the title, never wrapped, then at right another device's [device] name in `faint`
 * caption (cut past 84, which fits `MacBook Pro`, so wider rows give their room to titles), the age, running time or `now`, and the unread
 * dot. A second caption line (66, or 52) opens only while there is something to say ([secondLine]:
 * the step in `muted`, the question in red ink, the failure in crimson), or for [confirm]. With
 * [hoverKeys] a pointer over it shows them in place of the device and age.
 */
@Composable
private fun HomeRow(
    e: Entry, now: Long, device: String, wide: Boolean, modifier: Modifier, onLong: () -> Unit,
    hoverKeys: (@Composable RowScope.() -> Unit)?, confirm: (@Composable () -> Unit)?, onClick: () -> Unit,
) {
    val source = remember { androidx.compose.foundation.interaction.MutableInteractionSource() }
    val hovered by source.collectIsHoveredAsState()
    val line = secondLine(e)
    val two = line != null || confirm != null
    val news = e.unread > 0
    Column(
        modifier.fillMaxWidth().height(if (wide) (if (two) 52.dp else 34.dp) else if (two) 66.dp else 48.dp)
            .clip(RoundedCornerShape(8.dp)).hoverable(source).press(onLong = onLong, onClick = onClick).padding(horizontal = 10.dp)
            .semantics { if (news) stateDescription = "${e.unread} new" },
        verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
    ) {
        // With hover keys, the line keeps their 24 of room, so a row never grows under the pointer.
        Row(Modifier.heightIn(min = if (hoverKeys != null) 24.dp else 0.dp), verticalAlignment = Alignment.CenterVertically) {
            T(named(e.title), Modifier.weight(1f), size = Size.Item, weight = if (e.state == "asking" || news) Strong else Regular, lines = 1)
            Spacer(Modifier.width(10.dp))
            if (hovered && hoverKeys != null) Row(horizontalArrangement = Arrangement.spacedBy(2.dp), verticalAlignment = Alignment.CenterVertically, content = hoverKeys)
            else {
                if (device.isNotEmpty()) { T(device, Modifier.widthIn(max = 84.dp), size = Size.Caption, color = p.faint, lines = 1); Spacer(Modifier.width(6.dp)) }
                Age(e, now, news)
            }
            if (dotted(e.unread, e.state == "asking")) NewDot()
        }
        when {
            confirm != null -> confirm()
            line != null -> {
                val ink = when (e.state) { "asking" -> p.ruptureInk; "failed" -> failInk(); else -> p.mute }
                Crossfade(line to ink, Modifier.fillMaxWidth(), motion(150), label = "step") { (text, color) -> T(text, size = Size.Caption, color = color, lines = 1) }
            }
        }
    }
}

/** Numerals in the Light face, as running times are set. */
@Composable
fun BasicTextLight(text: String, ink: Color, size: TextUnit = Size.Secondary, modifier: Modifier = Modifier) =
    BasicText(text, modifier, mono(size, ink, Light))

/**
 * A filled list row: a title, what it says under it, a word at right. Rows stack with the 2dp gap
 * that shows the pane, which is their only separator.
 */
@Composable
fun Item(
    title: String, sub: String = "", modifier: Modifier = Modifier, right: String = "", rightInk: Color = p.meta, titleInk: Color = p.fg, fill: Color = p.raised,
    weight: FontWeight = Regular, mark: (@Composable () -> Unit)? = null, onLong: (() -> Unit)? = null, onClick: (() -> Unit)? = null,
) = Row(
    modifier.fillMaxWidth().clip(Pane).background(fill).then(if (onClick != null) Modifier.press(onLong = onLong, onClick = onClick) else Modifier)
        .padding(horizontal = 14.dp, vertical = if (sub.isEmpty()) 13.dp else 10.dp),
    verticalAlignment = Alignment.CenterVertically,
) {
    if (mark != null) { mark(); Spacer(Modifier.width(12.dp)) }
    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
        T(title, size = Size.Item, weight = weight, color = titleInk, lines = 1)
        if (sub.isNotEmpty()) T(sub, size = Size.Secondary, color = p.meta, lines = 2)
    }
    if (right.isNotEmpty()) { Spacer(Modifier.width(12.dp)); T(right, Modifier.widthIn(max = 200.dp), size = Size.Secondary, color = rightInk, lines = 1, mono = right.firstOrNull { !it.isWhitespace() }?.let { it.isDigit() || right.startsWith("orb ") } == true) }
}

/** Where Home's next message goes: device, folder, model and reasoning, each a stop to change. */
@Composable
fun HomeRoute(c: Ctx, modifier: Modifier = Modifier) {
    val stops = routeStops(c)
    Route(stops, routeFocus(c, stops.size), modifier)
}

/** The stop ⇥ stands on, once a keyboard has used ⇥ in the composer; before that, none. */
fun routeFocus(c: Ctx, count: Int): Int? = if (c.nav.keyed && count > 0) c.nav.stop.coerceIn(0, count - 1) else null

/** The route's stops for the next conversation, as Home and New show them. */
@Composable
fun routeStops(c: Ctx): List<Stop> {
    val v = c.v
    val peer = c.nav.target?.first?.ifEmpty { null } ?: v.state.self
    val m = v.machine(peer)
    val device = if (m == null || m.self) "This phone" else m.name
    val cwd = c.nav.target?.second.orEmpty()
    val folder = cwd.replace('\\', '/').trimEnd('/').substringAfterLast('/').ifEmpty { if (cwd.isEmpty()) "default" else cwd }
    val on = c.fresh
    val model = on?.model?.substringAfter('/')?.ifEmpty { null } ?: if (on != null && on.models.isEmpty()) "connect" else "model"
    // The device's dot: the ink for this phone, a peer's own hue.
    val dot = if (m == null || m.self) p.fg else hue(v.hue(peer))
    return buildList {
        add(Stop("device", device, dot = dot) { c.nav.stop = 0; c.chooseWhere() })
        add(Stop("folder", folder) { c.nav.stop = 1; c.chooseFolder(peer) })
        add(Stop("model", model) { c.nav.stop = 2; c.chooseModel(null) })
        if (on != null && on.levels.isNotEmpty()) {
            val at = on.levels.indexOf(on.thinking)
            val needle = if (at < 0) null else if (on.levels.size > 1) at / (on.levels.size - 1f) else 1f
            add(Stop("reasoning", on.thinking.ifEmpty { "default" }, needle = needle) { c.nav.stop = 3; c.chooseLevel() })
        }
    }
}

/** New conversation (新規): everything centred, the title card, the route, and the composer just below. */
@Composable
fun ColumnScope.NewScreen(c: Ctx) {
    Row(Modifier.fillMaxWidth().padding(start = 4.dp, top = 4.dp)) {
        IconButton("back", onClick = c.nav::back) { BackIcon(p.fg, size = 18.dp) }
    }
    Column(
        Modifier.weight(1f).fillMaxWidth().padding(bottom = 56.dp),
        verticalArrangement = Arrangement.spacedBy(28.dp, Alignment.CenterVertically), horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        TitleCard("新規", "New conversation", size = 56.sp, wordSize = Size.Title, wordInk = p.meta, wordWeight = Regular)
        HomeRoute(c, Modifier.padding(horizontal = 20.dp))
        PromptBox(null, c, c.palette(null), autofocus = true) { c.send(null, it); c.nav.back() }
    }
}

@Composable
private fun Onboarding(hasPaired: Boolean, onConnect: () -> Unit, onPair: () -> Unit, onDismiss: () -> Unit) =
    Column(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 6.dp).clip(Pane).background(p.raised).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            T("Welcome to Orb", Modifier.weight(1f), size = Size.Title, weight = Strong)
            Box(Modifier.press(onClick = onDismiss).semantics { contentDescription = "close" }.padding(6.dp)) { CloseIcon(p.meta, size = 12.dp) }
        }
        T(if (hasPaired) "Choose a provider to send your first message." else "Choose a provider to send your first message. You can pair another device later.", size = Size.Secondary, color = p.mute)
        Row(horizontalArrangement = Arrangement.spacedBy(Gap)) {
            Btn("Connect a provider", inverted = true, onClick = onConnect)
            Btn("Pair a device", onClick = onPair)
        }
    }

/** An app update under way: it outlives Home, so swiping to a conversation doesn't cancel the download. */
private var updating by mutableStateOf("")

/** At most one line above the list: the Linux setting up, a newer Orb, or the phone's files to allow. */
@Composable
private fun Notice(c: Ctx) {
    val rt = c.rt
    val linux = rt.orb.linux
    // Dismissed, an update snoozes for 12 hours (or resets immediately when a newer release arrives).
    val prefs = remember { c.context.getSharedPreferences("orb", android.content.Context.MODE_PRIVATE) }
    var skippedVer by remember { mutableStateOf(prefs.getString("skip_ver", "") ?: "") }
    var snoozeUntil by remember { mutableStateOf(prefs.getLong("skip_until", 0L)) }
    val canSelfUpdate = remember { hasRequestedPermission(c.context, android.Manifest.permission.REQUEST_INSTALL_PACKAGES) }
    val canRequestAllFiles = remember { hasRequestedPermission(c.context, android.Manifest.permission.MANAGE_EXTERNAL_STORAGE) }
    val latest = rt.effectiveLatest
    val next = if (canSelfUpdate) latest.takeIf { Release.shouldRemind(it, rt.version, skippedVer, snoozeUntil, System.currentTimeMillis()) } else null
    val failed = linux.state.contains("failed") || updating.startsWith("could")
    val (text, act) = when {
        linux.state.isNotEmpty() -> linux.state to { if (failed) rt.setupLinux() }
        next != null -> updating.ifEmpty { "Orb $next is available, tap to update" } to {
            if (updating.isEmpty() || updating.startsWith("could")) {
                updating = "downloading $next…"
                val app = c.context.applicationContext
                rt.scope.launch { updating = runCatching { Release.install(app, next) { snapshotFlow { rt.visible }.first { it } } }.fold({ "" }, { "could not update · " + it.message }) }
            }
        }
        canRequestAllFiles && linux.ready && !linux.storage && android.os.Build.VERSION.SDK_INT >= 30 -> "Let Orb use the phone's files" to {
            c.context.startActivity(android.content.Intent(android.provider.Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION, android.net.Uri.parse("package:" + c.context.packageName)))
        }
        else -> return
    }
    Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp).clip(Pane).background(p.raised).press(onClick = act).padding(horizontal = 14.dp, vertical = 11.dp), verticalAlignment = Alignment.CenterVertically) {
        T(text, Modifier.weight(1f), size = Size.Secondary, weight = Medium, color = if (failed) failInk() else p.mute, lines = 2)
        if (next != null && linux.state.isEmpty()) Box(Modifier.press {
            val until = System.currentTimeMillis() + Release.SNOOZE_MS
            prefs.edit().putString("skip_ver", next).putLong("skip_until", until).apply()
            skippedVer = next; snoozeUntil = until
        }.semantics { contentDescription = "close" }.padding(start = 10.dp, top = 4.dp, bottom = 4.dp), contentAlignment = Alignment.Center) {
            CloseIcon(p.meta, size = 12.dp)
        }
    }
}
