package tech.ordalie.orb.ui

import androidx.compose.animation.AnimatedVisibilityScope
import androidx.compose.animation.core.*
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.*
import java.util.Calendar
import java.util.Locale
import kotlin.math.roundToInt
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import tech.ordalie.orb.core.*

/** A window's name as a sentence says it: 5h is the 5-hour window, 7d the weekly one, Opus 7d the Opus weekly one. */
fun windowWords(name: String): String {
    val parts = name.trim().split(Regex("\\s+"))
    val last = parts.lastOrNull().orEmpty().lowercase()
    val head = parts.dropLast(1).joinToString(" ")
    val span = Regex("^(\\d+)\\s*([hdwm])$").find(last)?.let { m ->
        val n = m.groupValues[1].toInt()
        when (m.groupValues[2]) {
            "h" -> "$n-hour"
            "d" -> when (n) { 1 -> "daily"; 7 -> "weekly"; 30, 31 -> "monthly"; else -> "$n-day" }
            "w" -> if (n == 1) "weekly" else "$n-week"
            else -> if (n == 1) "monthly" else "$n-month"
        }
    } ?: when (last) { "month" -> "monthly"; "week" -> "weekly"; "day" -> "daily"; else -> last }
    return listOf(head, span).filter(String::isNotEmpty).joinToString(" ")
}

/** When a window resets, in words: "resets in 3 h 42 min, at 22:24", or past a day "resets Thursday at 09:00". */
fun resetWords(resets: Long, now: Long): String {
    if (resets <= 0 || resets <= now) return ""
    val at = Calendar.getInstance().apply { timeInMillis = resets }
    val clock = "%02d:%02d".format(Locale.ROOT, at.get(Calendar.HOUR_OF_DAY), at.get(Calendar.MINUTE))
    return if (resets - now < 86_400_000L) "resets in ${span(resets - now)}, at $clock"
    else "resets " + at.getDisplayName(Calendar.DAY_OF_WEEK, Calendar.LONG, Locale.ENGLISH) + " at " + clock
}

/** How long ago the limits were read: just now, 2 min ago, 1 h ago. */
fun readWords(at: Long, now: Long): String {
    if (at <= 0) return ""
    val m = (now - at) / 60_000
    return when { m < 1 -> "read just now"; m < 60 -> "read $m min ago"; else -> "read ${m / 60} h ago" }
}

/** Usage (活動限界) in a sheet: from the composer's instruments, or from Home's grid for the latest plan read. */
@Composable
fun AnimatedVisibilityScope.UsageSheet(t: Tab?, c: Ctx, dismiss: () -> Unit) = Sheet(dismiss, key = "usage") { UsageContent(c, t) }

/** The account a conversation on [provider] runs on, as web and desktop take it: that provider's active one; null when none is listed. */
fun accountOf(provider: String, accounts: List<Account>): Account? = accounts.firstOrNull { it.provider == provider && it.active }

private fun Account.title() = listOf(providerName.substringBefore(" ("), plan.replaceFirstChar(Char::uppercaseChar)).filter(String::isNotEmpty).joinToString(" · ")

/**
 * Provider quota for every connected account (DESIGN.md, "Usage"): the account [t] (or the latest
 * conversation that read its plan) runs on first, under its provider and plan, its windows as big
 * orbits (inner the shortest) and a Thin numeral each with plain sentences beside it; then every
 * other account of that device as a row in one tonal group. It opens at once on what was read
 * last, the summary saying how long ago, and reads again in place: a 2px `faint` line under the
 * summary while it reads, numbers easing to their new values, never a blank screen. An account
 * with no window read says so. Under 720 wide the current account stacks, its names and numbers
 * first, then the orbits at most 300 wide; each other account's bars go under its name. Context is
 * not here: it stays on the composer's dial. On opening, the arcs draw from the window start to
 * their value in 420 ms, inner first, outer 60 ms later.
 */
@Composable
fun UsageContent(c: Ctx, t: Tab?) {
    val now by rememberNow(60_000)
    val reduced = LocalReducedMotion.current
    val conv = t?.takeIf { it.usage?.windows?.isNotEmpty() == true } ?: homeUsage(c.v)?.first
    val usage = conv?.usage?.takeIf { it.windows.isNotEmpty() }
    val peer = conv?.peer?.ifEmpty { null } ?: t?.peer?.ifEmpty { null } ?: c.v.state.self
    val known = knownAccounts(peer)
    val listed = known.orEmpty()
    var reading by remember(peer) { mutableStateOf(peer.isNotEmpty()) }
    LaunchedEffect(peer) { if (peer.isNotEmpty()) { reading = true; c.readAccounts(peer); reading = false } }
    val provider = (conv ?: t)?.model?.substringBefore('/', "").orEmpty()
    // Its windows are the tab's own when it read them; with no account listed for its provider, the tab's usage shows alone.
    val mine = accountOf(provider, listed)
    val others = listed.filter { it != mine }
    BoxWithConstraints(Modifier.fillMaxWidth()) {
        val wide = maxWidth >= 720.dp
        Column(Modifier.fillMaxWidth().heightIn(max = 760.dp).verticalScroll(rememberScrollState()).padding(start = 20.dp, end = 20.dp, top = 10.dp, bottom = 18.dp)) {
            TitleCard("活動限界", "Usage", size = 30.sp)
            val count = listed.size + if (usage != null && mine == null) 1 else 0
            val providers = (listed.map { it.provider } + listOfNotNull(provider.takeIf { usage != null && it.isNotEmpty() })).distinct().size
            val read = maxOf(usage?.at ?: 0L, accountsReadAt(peer))
            val sub = listOfNotNull(
                "$count account${if (count == 1) "" else "s"} on $providers provider${if (providers == 1) "" else "s"}".takeIf { count > 0 },
                readWords(read, now).ifEmpty { if (reading) "reading" else "not read yet" },
            )
            T(sub.joinToString(" · "), Modifier.padding(top = 6.dp), size = Size.Secondary, color = p.meta, lines = 2)
            ReadLine(reading, Modifier.padding(top = 6.dp, bottom = 4.dp))
            val ws = orbitOrder(usage?.windows ?: mine?.windows.orEmpty())
            val title = mine?.title() ?: listOf(provider.replaceFirstChar(Char::uppercaseChar), usage?.plan.orEmpty().replaceFirstChar(Char::uppercaseChar)).filter(String::isNotEmpty).joinToString(" · ")
            if (usage != null || mine != null) {
                val names: @Composable () -> Unit = {
                    T(title, size = Size.Title, weight = Medium, lines = 2)
                    T(listOfNotNull(mine?.name, if (t != null && conv?.id == t.id) "this conversation's provider" else if (conv != null) "the latest conversation's provider" else null).joinToString(" · "),
                        Modifier.padding(top = 2.dp, bottom = 14.dp), size = Size.Secondary, color = p.meta, lines = 2)
                }
                val numbers: @Composable () -> Unit = {
                    if (ws.isEmpty()) T(if (known == null) "not read yet" else "no limits reported", size = Size.Ui, color = p.faint)
                    else Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
                        eased(ws).forEach { w -> Measure("${(100 - w.left).roundToInt()}", "% of the ${windowWords(w.name)} window used", resetWords(w.resets, now)) }
                    }
                }
                val orbits: @Composable (Modifier) -> Unit = { m ->
                    if (ws.isNotEmpty()) {
                        val drawn = remember(ws.size) { ws.map { Animatable(if (reduced) 1f else 0f) } }
                        LaunchedEffect(ws.size) {
                            if (!reduced) drawn.forEachIndexed { i, a -> launch { delay(60L * i); a.animateTo(1f, tween(420, easing = Motion.Out)) } }
                        }
                        Orbits(eased(ws), m, big = true, drawn = drawn.map { it.value })
                    }
                }
                if (wide) Row(Modifier.fillMaxWidth().padding(top = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(24.dp)) {
                    orbits(Modifier.weight(1f).heightIn(max = 300.dp).aspectRatio(1.6f))
                    Column(Modifier.weight(1f)) { names(); numbers() }
                } else Column(Modifier.fillMaxWidth().padding(top = 8.dp)) {
                    names(); numbers()
                    orbits(Modifier.padding(top = 12.dp).widthIn(max = 300.dp).fillMaxWidth().aspectRatio(1.3f).align(Alignment.CenterHorizontally))
                }
            } else if (listed.isEmpty() && !reading) T("No plan limits read yet. They show once a conversation's Orb reads them.", Modifier.padding(vertical = 22.dp), size = Size.Ui, color = p.meta)
            if (others.isNotEmpty()) SetGroup(if (usage == null && mine == null) "accounts" else "other accounts") { others.forEach { AccountUsage(it, now, wide) } }
        }
    }
}

/** While Usage reads its accounts again: a 2px `faint` line sweeping under the summary, still under reduced motion. Its room stays when it does not read. */
@Composable
private fun ReadLine(reading: Boolean, modifier: Modifier) {
    val faint = p.faint
    val reduced = LocalReducedMotion.current
    val sweep = if (reading && !reduced) rememberInfiniteTransition(label = "read").animateFloat(0f, 1f, infiniteRepeatable(tween(1_100, easing = LinearEasing)), label = "sweep").value else 0f
    Canvas(modifier.fillMaxWidth().height(2.dp)) {
        if (!reading) return@Canvas
        if (reduced) drawLine(faint, Offset(0f, size.height / 2), Offset(size.width, size.height / 2), size.height)
        else {
            val w = size.width * 0.3f
            val x = -w + (size.width + w) * sweep
            drawLine(faint, Offset(x.coerceAtLeast(0f), size.height / 2), Offset((x + w).coerceAtMost(size.width), size.height / 2), size.height)
        }
    }
}

/** [ws] with their used shares easing to a new reading over 240 ms (cut under reduced motion). */
@Composable
private fun eased(ws: List<Window>): List<Window> = ws.map { w ->
    key(w.name) {
        val left by animateFloatAsState(w.left.toFloat(), motion(240), label = "left")
        w.copy(left = left.toDouble())
    }
}

/**
 * Another account: provider and plan, the account (each wrapping to two lines rather than cut),
 * then each window as a short bar, under the names on a phone and beside them on a wide pane; with
 * no window read, `no limits reported`. Recessed, so the group shows on a sheet's fill as on a page's.
 */
@Composable
private fun AccountUsage(a: Account, now: Long, wide: Boolean) {
    val names: @Composable () -> Unit = {
        T(a.title(), size = Size.Item, lines = 2)
        T(a.name, Modifier.padding(top = 1.dp), size = Size.Secondary, color = p.meta, lines = 2)
    }
    val bars: @Composable () -> Unit = {
        if (a.windows.isEmpty()) T("no limits reported", Modifier.padding(top = if (wide) 0.dp else 8.dp), size = Size.Secondary, color = p.faint, lines = 1)
        else eased(orbitOrder(a.windows)).forEachIndexed { i, w -> WindowBar(w, now, Modifier.padding(top = if (wide && i == 0) 0.dp else if (wide) 8.dp else 10.dp)) }
    }
    val fill = if (p.dark) p.sunk else p.recessed
    if (wide) Row(Modifier.fillMaxWidth().background(fill).padding(horizontal = 14.dp, vertical = 11.dp), horizontalArrangement = Arrangement.spacedBy(20.dp)) {
        Column(Modifier.weight(0.42f)) { names() }
        Column(Modifier.weight(0.58f)) { bars() }
    } else Column(Modifier.fillMaxWidth().background(fill).padding(horizontal = 14.dp, vertical = 11.dp)) { names(); bars() }
}

/** A window as a short bar: its name, a track with the used share (amber from 50%, rupture from 90%), the percent, and when it resets under it. */
@Composable
private fun WindowBar(w: Window, now: Long, modifier: Modifier) = Column(modifier.semantics(mergeDescendants = true) {}) {
    val used = (100 - w.left).roundToInt().coerceIn(0, 100)
    val ink = when { used >= 90 -> p.ruptureInk; used >= 50 -> p.amber; else -> p.fg }
    val track = p.track
    Row(verticalAlignment = Alignment.CenterVertically) {
        T(w.name, Modifier.width(36.dp), size = Size.Caption, color = p.meta, lines = 1, mono = true)
        Canvas(Modifier.weight(1f).height(6.dp)) {
            val y = size.height / 2
            drawLine(track, Offset(0f, y), Offset(size.width, y), 1.dp.toPx())
            if (used > 0) drawLine(ink, Offset(0f, y), Offset(size.width * used / 100f, y), 3.dp.toPx())
        }
        Box(Modifier.width(48.dp), contentAlignment = Alignment.CenterEnd) { T("$used%", size = Size.Caption, color = if (used >= 50) ink else p.meta, lines = 1, mono = true) }
    }
    resetWords(w.resets, now).substringBefore(", at").ifEmpty { null }?.let { T(it, Modifier.padding(start = 36.dp, top = 3.dp), size = Size.Caption, color = p.meta, lines = 1, mono = true) }
}

/** A Thin numeral with its plain sentence and a quieter line under it, on one baseline. */
@Composable
private fun Measure(value: String, words: String, under: String, size: TextUnit = 60.sp) = Row {
    if (value.isNotEmpty()) BasicText(value, Modifier.alignByBaseline(), style = mono(size, p.fg, Thin).copy(lineHeight = 1.em, letterSpacing = (-0.02).em))
    Spacer(Modifier.width(10.dp))
    Column(Modifier.alignByBaseline()) {
        T(words, size = Size.Ui, color = p.fg, lines = 2)
        if (under.isNotEmpty()) T(under, Modifier.padding(top = 2.dp), size = Size.Secondary, color = p.meta, lines = 1)
    }
}
