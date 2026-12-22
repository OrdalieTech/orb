package tech.ordalie.orb.ui

import androidx.compose.animation.*
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.BasicText
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.*
import kotlinx.coroutines.delay
import tech.ordalie.orb.core.*

/** Something a turn runs, as the dock shows it; [started] Unix ms, 0 when unknown. */
data class LiveProcess(
    val id: String = "",
    val kind: String = "",
    val verb: String,
    val target: String,
    val detail: String = "",
    val state: String = "",
    val started: Long = 0L,
) {
    /** Still under way: queued, running or waiting. */
    val live: Boolean get() = state.lowercase() !in Finished
    /** A subagent, a background job or a peer: what runs beside the step rather than as it. */
    val background: Boolean get() = kind != "tool"
    /** What it does, in the present: `running go test ./...`. */
    val phrase: String get() = listOf(verb, target).filter(String::isNotBlank).joinToString(" ")
    /** What it is called: its title or command, else its verb. */
    val title: String get() = target.ifBlank { verb }
    /** One per process even when the view gives it no id. */
    val key: String get() = id.ifBlank { "$kind:$verb:$target" }
}

private val Finished = setOf("completed", "done", "failed", "error")

/** An older Orb's past-tense step, as the present the view now says (`ran` is `running`). */
private val Present = mapOf(
    "ran" to "running", "read" to "reading", "edited" to "editing", "wrote" to "writing", "searched" to "searching",
    "fetched" to "fetching", "delegated" to "delegating", "listed" to "listing", "found" to "finding",
)

/**
 * Everything a conversation's turn runs: the view's processes, or, from an older Orb that sends
 * none, its live steps and exchanges as the log has them.
 */
fun processesOf(t: Tab, rows: List<Row>): List<LiveProcess> {
    if (t.processes.isNotEmpty()) return t.processes.map { p ->
        LiveProcess(p.id, p.kind, p.verb.ifBlank { p.kind.ifBlank { "process" } }, p.target, p.detail, p.state.ifBlank { "running" }, p.started)
    }
    return buildList {
        for (r in rows) when {
            r.kind == "run" && r.live -> r.actions.filter { it.live && it.verb != "thought" }.forEach { a ->
                add(LiveProcess("${r.key}:${a.key}", "tool", Present[a.did] ?: a.did, a.target, state = "running", started = a.started))
            }
            r.kind == "peer" -> r.exchange?.takeIf { it.live }?.let { ex ->
                if (ex.children.isEmpty()) add(LiveProcess(r.key, "peer", ex.who.ifBlank { "subagent" }, ex.text.ifBlank { ex.steps }.ifBlank { ex.status }, state = if (ex.failed) "failed" else "running"))
                else ex.children.forEachIndexed { i, child ->
                    val role = child.agent.ifBlank { ex.who.ifBlank { "subagent" } }
                    val state = when { child.error -> "failed"; child.state.isNotBlank() -> child.state; else -> "running" }
                    add(LiveProcess("${r.key}:$i", "subagent", role, child.prompt.ifBlank { child.step }, if (child.prompt.isNotBlank()) child.step else "", state))
                }
            }
        }
    }
}

/** What the pill says: [text], [more] other processes beside it (`+N`), the process it names ([named]) and when that began. */
data class PillStep(val text: String, val more: Int, val named: String?, val started: Long)

/** The newest of [list]: the latest started, the last listed among equals. */
private fun newest(list: List<LiveProcess>) = list.withIndex().maxWithOrNull(compareBy({ it.value.started }, { it.index }))?.value

/**
 * The running pill's step, always in the present: the newest live tool (`editing sidebar.go`),
 * else `writing` while the answer streams, else [legacy] (an older Orb's step) or `thinking`; with
 * how many other processes run beside it. It never counts verbs.
 */
fun pillStep(t: Tab, processes: List<LiveProcess>, legacy: String? = null): PillStep {
    val live = processes.filter { it.live }
    val tool = newest(live.filter { !it.background })
    val text = when {
        tool != null -> tool.phrase
        t.streaming -> "writing"
        live.isEmpty() && !legacy.isNullOrBlank() -> legacy
        else -> "thinking"
    }
    return PillStep(text, live.count { it !== tool }, tool?.key, tool?.started ?: 0L)
}

/** While the turn waits on its background work: `waiting on` the newest background task, `+N` for the rest. */
fun waitStep(processes: List<LiveProcess>): PillStep {
    val bg = processes.filter { it.live && it.background }
    val job = newest(bg)
    return PillStep("waiting on " + (job?.title ?: "background work"), (bg.size - 1).coerceAtLeast(0), job?.key, job?.started ?: 0L)
}

/** Whether the process list shows by itself: a subagent, a job or a peer is live (parallel tools alone keep it folded). */
fun listOpensItself(processes: List<LiveProcess>) = processes.any { it.live && it.background }

/**
 * The process list's rows over time, newest last: every live process, and each that finished (it
 * left the view's list, or says completed or failed) kept [keep] ms longer, as completed when it
 * just left, so it can show 完了 and fade before it goes.
 */
class Lingering(private val keep: Long = 2_000) {
    private val order = mutableListOf<String>()
    private val last = HashMap<String, LiveProcess>()
    private val ended = HashMap<String, Long>()
    /** Finished ones that have left while the view still lists them: they never come back. */
    private val retired = HashSet<String>()

    fun update(current: List<LiveProcess>, now: Long): List<LiveProcess> {
        val byKey = current.associateBy { it.key }
        retired.retainAll(byKey.keys)
        for (p in current) {
            if (p.key in retired) { if (p.live) retired -= p.key else continue }
            if (p.key !in last) order += p.key
            last[p.key] = p
            if (p.live) ended -= p.key else ended.putIfAbsent(p.key, now)
        }
        for (k in order) if (k !in byKey && k !in ended) {
            ended[k] = now
            last[k] = last.getValue(k).copy(state = "completed")
        }
        val due = ended.filterValues { now - it >= keep }.keys
        for (k in due) { ended -= k; order -= k; last -= k; if (k in byKey) retired += k }
        return order.mapNotNull { last[it] }
    }
}

/** A process's state as its stamp: 作業中 running, 待機 queued or waiting, 完了 done, 失敗 failed. */
private fun stampOf(state: String) = when (state.lowercase()) {
    "failed", "error" -> Mark.Failed
    "completed", "done" -> Mark.Done
    "queued", "waiting", "pending" -> Mark.Idle
    else -> Mark.Working
}

/** How a background process stands: a mark, still (no pulsing). */
@Composable
internal fun ProcessStateBadge(state: String) {
    when (state.lowercase()) {
        "failed", "error" -> T("!", size = Size.Caption, weight = Strong, color = failInk(), lines = 1)
        "completed", "done" -> T("✓", size = Size.Caption, weight = Strong, color = p.meta, lines = 1)
        "queued", "waiting", "pending" -> Dot(color = p.faint, size = 5.dp)
        else -> Dot(color = p.amber, size = 5.dp)
    }
}

/**
 * The process list stacked over the pill, newest last: one 32-tall row each on the pill's fill,
 * radius 6, its state stamp, the verb in Orb Sans `faint`, the command or title in Term Curly, the
 * latest progress after a ` · ` while there is room, and the elapsed time at the right. At most 4
 * rows, `+N more` opening the rest; a tap on a row opens what it was given and returned. A row
 * that finished stays 1.5 s with 完了, then fades in 120 ms.
 */
@Composable
fun ProcessList(rows: List<LiveProcess>, modifier: Modifier = Modifier) {
    if (rows.isEmpty()) return
    val now by rememberNow(1000)
    var all by remember { mutableStateOf(false) }
    var opened by remember { mutableStateOf<String?>(null) }
    val reduced = LocalReducedMotion.current
    val shown = if (all || rows.size <= 4) rows else rows.takeLast(4)
    Column(modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(3.dp)) {
        if (shown.size < rows.size) T(
            "+${rows.size - shown.size} more", Modifier.clip(Soft).press { all = true }.padding(horizontal = 10.dp, vertical = 4.dp),
            size = Size.Caption, color = p.faint, lines = 1, mono = true,
        )
        shown.forEach { proc ->
            key(proc.key) {
                val visible = remember { MutableTransitionState(true) }
                if (!proc.live) LaunchedEffect(Unit) { delay(1_500); visible.targetState = false }
                AnimatedVisibility(visible, enter = EnterTransition.None, exit = if (reduced) ExitTransition.None else fadeOut(motion(120, Motion.In))) {
                    ProcessRow(proc, now, open = opened == proc.key) { opened = if (opened == proc.key) null else proc.key }
                }
            }
        }
    }
}

@Composable
private fun ProcessRow(proc: LiveProcess, now: Long, open: Boolean, toggle: () -> Unit) {
    val faint = p.faint; val meta = p.meta; val ink = p.mute
    val words = buildAnnotatedString {
        withStyle(SpanStyle(fontFamily = Mono, color = ink)) { append(proc.title.takeIf { it != proc.verb }.orEmpty()) }
        if (proc.detail.isNotBlank()) withStyle(SpanStyle(color = meta)) { append(" · " + proc.detail) }
    }
    Column(
        // Floating over the log, it casts the floating controls' soft shadow on the text behind it.
        Modifier.fillMaxWidth().lift(Bubble).clip(Bubble).background(p.float).edge(Bubble).press(onClick = toggle)
            .semantics(mergeDescendants = true) { contentDescription = "${proc.verb} ${proc.title}, ${stampOf(proc.state).word}" }
            .padding(start = 8.dp, end = 12.dp),
    ) {
        Row(Modifier.fillMaxWidth().height(32.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Stamp(stampOf(proc.state), height = 18.dp)
            T(proc.verb, size = Size.Step, color = faint, lines = 1)
            BasicText(words, Modifier.weight(1f), style = type(Size.Step), maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (proc.started > 0) BasicTextLight(clock(now - proc.started), meta, Size.Step)
        }
        if (open) Column(Modifier.padding(start = 2.dp, bottom = 8.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            if (proc.target.isNotBlank()) BasicText(proc.target, style = mono(Size.Step, ink))
            if (proc.detail.isNotBlank()) T(proc.detail, size = Size.Step, color = meta)
        }
    }
}

/**
 * Messages sent during the run that wait to land, oldest first, over the composer: one compact row
 * each on the pill's fill, radius 6, `queued` (lands when the run ends) or `steering` (after the
 * current step) in Term Curly `faint`, then the message's first line. At most 3, then `+N queued`.
 */
@Composable
fun QueuedMessages(queued: List<Queued>, modifier: Modifier = Modifier) {
    if (queued.isEmpty()) return
    Column(modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(3.dp)) {
        queued.take(3).forEach { q ->
            Row(
                Modifier.fillMaxWidth().lift(Bubble).clip(Bubble).background(p.float).edge(Bubble).padding(horizontal = 12.dp, vertical = 7.dp),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                T(if (q.steer) "steering" else "queued", size = Size.Caption, color = p.faint, lines = 1, mono = true)
                T(q.text.lineSequence().firstOrNull { it.isNotBlank() }.orEmpty().trim(), Modifier.weight(1f), size = 13.sp, color = p.fg, lines = 1)
            }
        }
        if (queued.size > 3) T("+${queued.size - 3} queued", Modifier.padding(horizontal = 12.dp), size = Size.Caption, color = p.faint, lines = 1, mono = true)
    }
}
