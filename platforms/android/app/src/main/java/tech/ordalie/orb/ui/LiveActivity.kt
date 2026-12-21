package tech.ordalie.orb.ui

import androidx.compose.animation.core.Animatable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.BasicText
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.*
import tech.ordalie.orb.core.*

/** Something a turn runs, as its live step list shows it; [started] Unix ms, 0 when unknown. */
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

/** What a turn does now: [text] in the present, when that began, and the [tool] it names, if any. */
data class LiveStep(val text: String, val started: Long = 0L, val tool: LiveProcess? = null)

/** The newest of [list]: the latest started, the last listed among equals. */
private fun newest(list: List<LiveProcess>) = list.withIndex().maxWithOrNull(compareBy({ it.value.started }, { it.index }))?.value

/**
 * The step under way, always in the present: the newest live tool (`editing sidebar.go`), else
 * `writing` while the answer streams, else `thinking`; or, when only background work is left, what the turn is `waiting on`. It never counts verbs.
 */
fun liveStep(t: Tab, processes: List<LiveProcess>): LiveStep {
    val live = processes.filter { it.live }
    if (t.waiting) return newest(live.filter { it.background }).let { LiveStep("waiting on " + (it?.title ?: "background work"), it?.started ?: 0L) }
    val tool = newest(live.filter { !it.background })
    val text = when {
        tool != null -> tool.phrase
        t.streaming -> "writing"
        else -> "thinking"
    }
    return LiveStep(text, tool?.started ?: 0L, tool)
}

/**
 * A turn under way as the log's end shows it (DESIGN.md, "Under way"): its [step], what runs
 * [beside] it, and the work line it continues, [group]; null when prose, a message or nothing is
 * last, and the live line stands on its own.
 */
class Live(val step: LiveStep, val beside: List<LiveProcess>, val waiting: Boolean, val since: Long, val group: String?)

/** A live subagent's exchange: a row of the live step list, not a card of its own as well. */
internal fun listed(r: Row) = r.kind == "peer" && r.exchange?.let { it.live && it.scope == "subagent" } == true

/** The turn under way in [t], null when none is. */
fun liveOf(t: Tab, rows: List<Row>): Live? {
    if (!t.busy && !t.waiting) return null
    val processes = processesOf(t, rows)
    val step = liveStep(t, processes)
    val group = rows.lastOrNull { !listed(it) }?.takeIf { it.kind == "run" && !t.waiting }?.key
    // The view keeps what ended: only what this run started shows, before what still runs.
    val beside = processes.filter { it.key != step.tool?.key && (it.live || t.since > 0 && it.started >= t.since) }.sortedBy { it.live }
    return Live(step, beside, t.waiting, if (t.waiting) step.started else t.since.takeIf { it > 0 } ?: step.started, group)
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
 * What runs beside the step, rows of the same list, newest last: the state stamp, the verb in Orb
 * Sans `faint`, the title in Term Curly, the latest progress after a ` · ` while there is room, the
 * time at the right. The newest 4, then `+N more`; a tap on a row opens what it was given and returned.
 */
@Composable
fun ProcessList(rows: List<LiveProcess>, t: Tab, c: Ctx, now: Long) {
    var all by remember { mutableStateOf(false) }
    val shown = if (all) rows else rows.takeLast(4)
    shown.forEach { proc -> key(proc.key) { Arriving { ProcessRow(proc, t, c, now) } } }
    if (shown.size < rows.size) T("+${rows.size - shown.size} more", Modifier.press { all = true }.padding(vertical = 4.dp), size = Size.Caption, color = p.faint, lines = 1, mono = true)
}

/** A row that joins a live list fades in over 120 ms. */
@Composable
internal fun Arriving(content: @Composable () -> Unit) {
    val alpha = remember { Animatable(0f) }
    val spec = motion<Float>(120)
    LaunchedEffect(Unit) { alpha.animateTo(1f, spec) }
    Box(Modifier.graphicsLayer { this.alpha = alpha.value }) { content() }
}

@Composable
private fun ProcessRow(proc: LiveProcess, t: Tab, c: Ctx, now: Long) = Column(Modifier.fillMaxWidth()) {
    var open by remember { mutableStateOf(false) }
    val meta = p.meta; val ink = p.mute
    val words = buildAnnotatedString {
        withStyle(SpanStyle(fontFamily = Mono, color = ink)) { append(proc.title.takeIf { it != proc.verb }.orEmpty()) }
        if (proc.detail.isNotBlank()) withStyle(SpanStyle(color = meta)) { append(" · " + proc.detail) }
    }
    Row(
        Modifier.fillMaxWidth().heightIn(min = 26.dp).press { open = !open }
            .semantics(mergeDescendants = true) { contentDescription = "${proc.verb} ${proc.title}, ${stampOf(proc.state).word}" },
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Stamp(stampOf(proc.state), height = 18.dp)
        T(proc.verb, size = Size.Step, color = p.faint, lines = 1)
        BasicText(words, Modifier.weight(1f), style = type(Size.Step), maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (proc.live && proc.started > 0) BasicTextLight(clock(now - proc.started), meta, Size.Step)
    }
    if (open) {
        // The view names a tool's process after its step, which has the whole of it.
        val (kind, step) = proc.id.split(':').let { it[0] to it.getOrElse(1) { "" } }
        if (kind == "tool" || kind == "sub" || kind == "peer") StepDetail(step, t, c, proc.detail)
        else Panel {
            BasicText(proc.title, style = mono(Size.Caption, ink))
            if (proc.detail.isNotBlank()) T(proc.detail, size = Size.Caption, color = meta)
        }
    }
}
