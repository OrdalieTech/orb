package tech.ordalie.orb.ui

import androidx.compose.animation.AnimatedVisibilityScope
import androidx.compose.animation.core.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.*
import androidx.compose.ui.*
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

/** Usage (活動限界) in a sheet: from the composer's instruments, or from Home's nav for the plan alone. */
@Composable
fun AnimatedVisibilityScope.UsageSheet(t: Tab?, c: Ctx, dismiss: () -> Unit) = Sheet(dismiss, key = "usage") {
    val usage = t?.usage?.takeIf { it.windows.isNotEmpty() } ?: homeUsage(c.v)?.second
    UsageContent(usage, t)
}

/**
 * The plan's windows as big orbits (inner the shortest), a Thin numeral for each window's used
 * percent with plain sentences beside it, and the context dial of the conversation. On opening,
 * the arcs draw from the window start to their value in 420 ms, inner first, outer 60 ms later.
 */
@Composable
fun UsageContent(usage: Usage?, t: Tab?) {
    val now by rememberNow(60_000)
    val reduced = LocalReducedMotion.current
    Column(Modifier.fillMaxWidth().heightIn(max = 760.dp).verticalScroll(rememberScrollState()).padding(start = 20.dp, end = 20.dp, top = 10.dp, bottom = 18.dp)) {
        TitleCard("活動限界", "Usage", size = 30.sp)
        val sub = listOfNotNull(usage?.plan?.ifEmpty { null }?.let { it.replaceFirstChar(Char::uppercaseChar) + " plan" }, usage?.let { readWords(it.at, now) }?.ifEmpty { null })
        if (sub.isNotEmpty()) T(sub.joinToString(" · "), Modifier.padding(top = 6.dp), size = Size.Secondary, color = p.meta, lines = 1)
        val ws = orbitOrder(usage?.windows.orEmpty())
        if (ws.isEmpty()) T("No plan limits read yet. They show once a conversation's Orb reads them.", Modifier.padding(vertical = 22.dp), size = Size.Ui, color = p.meta)
        else {
            val drawn = remember(ws.size) { ws.map { Animatable(if (reduced) 1f else 0f) } }
            LaunchedEffect(ws.size) {
                if (!reduced) drawn.forEachIndexed { i, a -> launch { delay(60L * i); a.animateTo(1f, tween(420, easing = Motion.Out)) } }
            }
            Orbits(ws, Modifier.fillMaxWidth().height(230.dp).padding(vertical = 8.dp), big = true, drawn = drawn.map { it.value })
            Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
                ws.forEach { w -> Measure("${(100 - w.left).roundToInt()}", "% of the ${windowWords(w.name)} window used", resetWords(w.resets, now)) }
            }
        }
        if (t != null && (t.context != null || t.contextWindow > 0)) Row(Modifier.padding(top = 22.dp), verticalAlignment = Alignment.CenterVertically) {
            Dial(t.context, 64.dp, large = true)
            Spacer(Modifier.width(18.dp))
            val tokens = if (t.tokens > 0 && t.contextWindow > 0) "${formatTokens(t.tokens)} of ${formatTokens(t.contextWindow)} tokens"
                else if (t.contextWindow > 0) "${formatTokens(t.contextWindow)} token window" else ""
            Measure(t.context?.let { "${(it * 100).roundToInt()}" }.orEmpty(), "% context, this conversation", tokens, size = 44.sp)
        }
    }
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
