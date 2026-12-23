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

/** Why Orb leaves an account out and when it tries it again; empty while it uses it. */
fun pauseWords(a: Account, now: Long): String {
    val why = when (a.paused) { "refused" -> "not connected"; "limit" -> "limit reached"; else -> return "" }
    val at = resetWords(a.due, now)
    return why + if (at.isEmpty()) ", next try now" else ", next try " + if (", at " in at) at.substringAfter(", at ") else at.removePrefix("resets ").replace(" at ", " ")
}

/** How long ago the limits were read: just now, 2 min ago, 1 h ago. */
fun readWords(at: Long, now: Long): String {
    if (at <= 0) return ""
    val m = (now - at) / 60_000
    return when { m < 1 -> "read just now"; m < 60 -> "read $m min ago"; else -> "read ${m / 60} h ago" }
}

/**
 * What a composer's usage instrument shows (DESIGN.md, "Plan or spend"): the [plan] windows of the
 * model's [provider], or with none, what its device [spent] on that provider over the last 7 days.
 */
data class Meter(val provider: String, val plan: Usage? = null, val spent: Double = 0.0)

/**
 * The instrument for a conversation or a route with [model] (`provider/model`) on device [m]: its
 * [own] windows; else the device's plan for that provider; else, with none, the device's spend on it
 * when above zero; else nothing. Never another provider's plan.
 */
fun meter(own: Usage?, model: String, m: Machine?): Meter? {
    val provider = model.substringBefore('/', "")
    own?.takeIf { it.windows.isNotEmpty() }?.let { return Meter(provider, it) }
    if (provider.isEmpty()) return null
    m?.plans?.get(provider)?.takeIf { it.windows.isNotEmpty() }?.let { return Meter(provider, it) }
    return m?.spend?.providers?.get(provider)?.takeIf { it > 0 }?.let { Meter(provider, spent = it) }
}

/** Dollars as the instrument says them: cents under $100 (`$4.21`), whole dollars from there (`$128`), `<$0.01` below a cent. */
fun dollars(x: Double): String {
    if (x < 0.01) return "<$0.01"
    val cents = Math.round(x * 100)
    return if (cents < 10_000) "$%d.%02d".format(Locale.ROOT, cents / 100, cents % 100) else "$%d".format(Locale.ROOT, Math.round(x))
}

/** What a meter says in a word, for a menu row: the shortest window's used percent, or the week's spend. */
fun Meter.word(): String = plan?.let(::headline)?.let { "${(100 - it.left).roundToInt()}%" } ?: dollars(spent)

/** The route's device: where Home's next conversation goes. */
fun routePeer(c: Ctx): String = c.nav.target?.first?.ifEmpty { null } ?: c.v.state.self

/** The instrument for Home's route: the next conversation's model on the route's device. */
fun routeMeter(c: Ctx): Meter? = meter(null, c.fresh?.model.orEmpty(), c.v.machine(routePeer(c)))

/** A device as the spend's label names it: this phone, or its name. */
fun deviceWords(v: View, peer: String): String = if (peer.isEmpty() || peer == v.state.self) "this phone" else v.machine(peer)?.name ?: "its device"

/** Usage (活動限界) in a sheet: from the composer's instruments, or from Home's grid for the route's provider. */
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
    // The conversation's, else the route's next one: its provider on its device, never another provider's plan.
    val subject = t ?: c.fresh
    val peer = (if (t != null) t.peer else routePeer(c)).ifEmpty { c.v.state.self }
    val machine = c.v.machine(peer)
    val usage = meter(t?.usage, subject?.model.orEmpty(), machine)?.plan
    val known = knownAccounts(peer)
    val listed = known.orEmpty()
    var reading by remember(peer) { mutableStateOf(peer.isNotEmpty()) }
    LaunchedEffect(peer) { if (peer.isNotEmpty()) { reading = true; c.readAccounts(peer); reading = false } }
    val provider = subject?.model?.substringBefore('/', "").orEmpty()
    // Its windows are the tab's own or its device's for its provider; with no account listed for it, they show alone.
    val mine = accountOf(provider, listed)
    val others = listed.filter { it != mine }
    // What the device spent this week, by provider, shown on the account it belongs to (its provider's active one,
    // else its first) in place of `no limits reported`; a provider with no account listed and no plan gets its own row.
    val spend = machine?.spend?.providers.orEmpty().filterValues { it > 0 }
    val holder = spend.keys.associateWith { pv -> accountOf(pv, listed) ?: listed.firstOrNull { it.provider == pv } }
    fun spentOn(a: Account?) = a?.let { spend[it.provider]?.takeIf { _ -> holder[it.provider] == it && it.windows.isEmpty() } }
    val keyed = spend.filterKeys { pv -> holder[pv] == null && machine?.plans?.get(pv)?.windows.isNullOrEmpty() && !(pv == provider && usage != null) }
        .entries.sortedWith(compareBy({ it.key != provider }, { -it.value }))
    BoxWithConstraints(Modifier.fillMaxWidth()) {
        val wide = maxWidth >= 720.dp
        Column(Modifier.fillMaxWidth().heightIn(max = 760.dp).verticalScroll(rememberScrollState()).padding(start = 20.dp, end = 20.dp, top = 10.dp, bottom = 18.dp)) {
            TitleCard("活動限界", "Usage", size = 30.sp)
            val count = listed.size + (if (usage != null && mine == null) 1 else 0) + keyed.size
            val providers = (listed.map { it.provider } + listOfNotNull(provider.takeIf { usage != null && it.isNotEmpty() }) + keyed.map { it.key }).distinct().size
            val read = maxOf(usage?.at ?: 0L, accountsReadAt(peer))
            val sub = listOfNotNull(
                "$count account${if (count == 1) "" else "s"} on $providers provider${if (providers == 1) "" else "s"}".takeIf { count > 0 },
                readWords(read, now).ifEmpty { if (reading) "reading" else "not read yet" },
            )
            T(sub.joinToString(" · "), Modifier.padding(top = 6.dp), size = Size.Secondary, color = p.meta, lines = 2)
            ReadLine(reading, Modifier.padding(top = 6.dp, bottom = 4.dp))
            val out = mine?.let { pauseWords(it, now) }.orEmpty()
            val ws = orbitOrder(if (mine?.paused == "refused") emptyList() else usage?.windows ?: mine?.windows.orEmpty())
            val title = mine?.title() ?: listOf(provider.replaceFirstChar(Char::uppercaseChar), usage?.plan.orEmpty().replaceFirstChar(Char::uppercaseChar)).filter(String::isNotEmpty).joinToString(" · ")
            if (usage != null || mine != null) {
                val names: @Composable () -> Unit = {
                    T(title, size = Size.Title, weight = Medium, lines = 2)
                    T(listOfNotNull(mine?.name, if (t != null) "this conversation's provider" else if (subject != null) "the new conversation's provider" else null).joinToString(" · "),
                        Modifier.padding(top = 2.dp, bottom = 14.dp), size = Size.Secondary, color = p.meta, lines = 2)
                }
                val numbers: @Composable () -> Unit = {
                    val spent = spentOn(mine)
                    if (ws.isEmpty() && out.isNotEmpty()) T(out, size = Size.Ui, color = p.faint)
                    else if (ws.isEmpty() && spent != null) Measure(dollars(spent), "spent on $provider this week, on ${deviceWords(c.v, peer)}", "")
                    else if (ws.isEmpty()) T(if (known == null) "not read yet" else "no limits reported", size = Size.Ui, color = p.faint)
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
            } else if (listed.isEmpty() && keyed.isEmpty() && !reading) T("No plan limits read yet. They show once a conversation's Orb reads them.", Modifier.padding(vertical = 22.dp), size = Size.Ui, color = p.meta)
            if (others.isNotEmpty() || keyed.isNotEmpty()) SetGroup(if (usage == null && mine == null) "accounts" else "other accounts") {
                others.forEach { AccountUsage(it, now, wide, spentOn(it)) }
                keyed.forEach { (pv, d) -> SpendRow(pv, d) }
            }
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
 * no window read, what the device [spent] on it this week, else `no limits reported`. Recessed, so
 * the group shows on a sheet's fill as on a page's.
 */
@Composable
private fun AccountUsage(a: Account, now: Long, wide: Boolean, spent: Double? = null) {
    val names: @Composable () -> Unit = {
        T(a.title(), size = Size.Item, lines = 2)
        T(a.name, Modifier.padding(top = 1.dp), size = Size.Secondary, color = p.meta, lines = 2)
    }
    val bars: @Composable () -> Unit = {
        val paused = pauseWords(a, now)
        if (a.drawn.isEmpty() && paused.isNotEmpty()) T(paused, Modifier.padding(top = if (wide) 0.dp else 8.dp), size = Size.Secondary, color = p.faint, lines = 1)
        else if (a.windows.isEmpty() && spent != null) BasicTextLight("${dollars(spent)} this week", p.meta, modifier = Modifier.padding(top = if (wide) 0.dp else 8.dp))
        else if (a.windows.isEmpty()) T("no limits reported", Modifier.padding(top = if (wide) 0.dp else 8.dp), size = Size.Secondary, color = p.faint, lines = 1)
        else eased(orbitOrder(a.windows)).forEachIndexed { i, w -> WindowBar(w, now, Modifier.padding(top = if (wide && i == 0) 0.dp else if (wide) 8.dp else 10.dp)) }
    }
    val fill = if (p.dark) p.sunk else p.recessed
    if (wide) Row(Modifier.fillMaxWidth().background(fill).padding(horizontal = 14.dp, vertical = 11.dp), horizontalArrangement = Arrangement.spacedBy(20.dp)) {
        Column(Modifier.weight(0.42f)) { names() }
        Column(Modifier.weight(0.58f)) { bars() }
    } else Column(Modifier.fillMaxWidth().background(fill).padding(horizontal = 14.dp, vertical = 11.dp)) { names(); bars() }
}

/** A provider with spend and no account listed: `google · API key`, and at right what the device spent on it this week. Recessed, as the accounts are. */
@Composable
private fun SpendRow(provider: String, spent: Double) = Row(
    Modifier.fillMaxWidth().background(if (p.dark) p.sunk else p.recessed).padding(horizontal = 14.dp, vertical = 11.dp).semantics(mergeDescendants = true) {},
    verticalAlignment = Alignment.CenterVertically,
) {
    T("$provider · API key", Modifier.weight(1f), size = Size.Item, lines = 1)
    Spacer(Modifier.width(12.dp))
    BasicTextLight("${dollars(spent)} this week", p.meta)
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
