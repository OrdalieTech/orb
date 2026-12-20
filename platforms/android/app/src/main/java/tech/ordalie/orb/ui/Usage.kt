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
 * other account of that device as a row in one tonal group. Context is not here: it stays on the
 * composer's dial. On opening, the arcs draw from the window start to their value in 420 ms, inner
 * first, outer 60 ms later.
 */
@Composable
fun UsageContent(c: Ctx, t: Tab?) {
    val now by rememberNow(60_000)
    val reduced = LocalReducedMotion.current
    val conv = t?.takeIf { it.usage?.windows?.isNotEmpty() == true } ?: homeUsage(c.v)?.first
    val usage = conv?.usage?.takeIf { it.windows.isNotEmpty() }
    val peer = conv?.peer?.ifEmpty { null } ?: c.v.state.self
    var listed by remember(peer) { mutableStateOf(emptyList<Account>()) }
    LaunchedEffect(peer) { if (peer.isNotEmpty()) listed = accounts(c.v.ask("accounts", "machine" to peer).array) }
    val provider = conv?.model?.substringBefore('/', "").orEmpty()
    // Its windows are the tab's own; with no account listed for its provider, the tab's usage shows alone.
    val mine = usage?.let { accountOf(provider, listed) }
    val others = listed.filter { it != mine }
    Column(Modifier.fillMaxWidth().heightIn(max = 760.dp).verticalScroll(rememberScrollState()).padding(start = 20.dp, end = 20.dp, top = 10.dp, bottom = 18.dp)) {
        TitleCard("活動限界", "Usage", size = 30.sp)
        val count = listed.size + if (usage != null && mine == null) 1 else 0
        val providers = (listed.map { it.provider } + listOfNotNull(provider.takeIf { usage != null && it.isNotEmpty() })).distinct().size
        val sub = listOfNotNull(
            "$count account${if (count == 1) "" else "s"} on $providers provider${if (providers == 1) "" else "s"}".takeIf { count > 0 },
            usage?.let { readWords(it.at, now) }?.ifEmpty { null },
        )
        if (sub.isNotEmpty()) T(sub.joinToString(" · "), Modifier.padding(top = 6.dp), size = Size.Secondary, color = p.meta, lines = 1)
        val ws = orbitOrder(usage?.windows.orEmpty())
        if (ws.isEmpty() && listed.isEmpty()) T("No plan limits read yet. They show once a conversation's Orb reads them.", Modifier.padding(vertical = 22.dp), size = Size.Ui, color = p.meta)
        if (ws.isNotEmpty()) {
            val drawn = remember(ws.size) { ws.map { Animatable(if (reduced) 1f else 0f) } }
            LaunchedEffect(ws.size) {
                if (!reduced) drawn.forEachIndexed { i, a -> launch { delay(60L * i); a.animateTo(1f, tween(420, easing = Motion.Out)) } }
            }
            Orbits(ws, Modifier.fillMaxWidth().height(230.dp).padding(vertical = 8.dp), big = true, drawn = drawn.map { it.value })
            T(mine?.title() ?: listOf(provider.replaceFirstChar(Char::uppercaseChar), usage?.plan.orEmpty().replaceFirstChar(Char::uppercaseChar)).filter(String::isNotEmpty).joinToString(" · "),
                size = Size.Title, weight = Medium, lines = 1)
            T(listOfNotNull(mine?.name, if (t != null && conv?.id == t.id) "this conversation's provider" else "the latest conversation's provider").joinToString(" · "),
                Modifier.padding(top = 2.dp, bottom = 14.dp), size = Size.Secondary, color = p.meta, lines = 1)
            Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
                ws.forEach { w -> Measure("${(100 - w.left).roundToInt()}", "% of the ${windowWords(w.name)} window used", resetWords(w.resets, now)) }
            }
        }
        if (others.isNotEmpty()) SetGroup(if (ws.isEmpty()) "accounts" else "other accounts") { others.forEach { AccountUsage(it, now) } }
    }
}

/** Another account: provider and plan, the account, then each window as a short bar. Recessed, so the group shows on a sheet's fill as on a page's. */
@Composable
private fun AccountUsage(a: Account, now: Long) = Column(Modifier.fillMaxWidth().background(if (p.dark) p.sunk else p.recessed).padding(horizontal = 14.dp, vertical = 11.dp)) {
    T(a.title(), size = Size.Item, lines = 1)
    T(a.name, Modifier.padding(top = 1.dp), size = Size.Secondary, color = p.meta, lines = 1)
    orbitOrder(a.windows).forEach { w -> WindowBar(w, now, Modifier.padding(top = 10.dp)) }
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
