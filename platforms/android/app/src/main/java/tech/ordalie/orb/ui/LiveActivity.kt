package tech.ordalie.orb.ui

import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.layout.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.*
import tech.ordalie.orb.core.*

data class LiveProcess(
    val id: String = "",
    val kind: String = "",
    val verb: String,
    val target: String,
    val detail: String = "",
    val state: String = "",
)
data class LiveInput(val question: String)

data class TabActivitySnapshot(
    val input: LiveInput?,
    val processes: List<LiveProcess>,
    val summary: String,
) {
    val isEmpty: Boolean get() = input == null && processes.isEmpty()
}

private fun pluralizeProcess(label: String, count: Int): String =
    if (count == 1 || label.endsWith("s")) label else "${label}s"

private fun formatActivitySummary(input: LiveInput?, processes: List<LiveProcess>): String {
    val parts = buildList {
        // A question waiting leads, whatever else runs.
        if (input != null) {
            add("input")
            if (input.question.isNotBlank()) add(input.question)
        }
        when (processes.size) {
            0 -> Unit
            1 -> {
                val proc = processes.first()
                add(proc.verb)
                val desc = proc.target.ifBlank { proc.detail }
                if (desc.isNotBlank()) add(desc)
            }
            else -> {
                val counts = LinkedHashMap<String, Int>()
                for (proc in processes) {
                    val label = proc.verb.ifBlank { proc.kind.ifBlank { "process" } }
                    counts[label] = (counts[label] ?: 0) + 1
                }
                for ((label, count) in counts) {
                    add("$count ${pluralizeProcess(label, count)}")
                }
            }
        }
    }
    return parts.joinToString(" · ")
}

fun collectTabActivity(t: Tab, rows: List<Row>): TabActivitySnapshot {
    val input = t.ask?.let { ask ->
        LiveInput(ask.title.ifBlank { ask.message }.ifBlank { "waiting for input" })
    }

    val processes = if (t.processes.isNotEmpty()) {
        t.processes.map { proc ->
            LiveProcess(
                id = proc.id,
                kind = proc.kind,
                verb = proc.verb.ifBlank { proc.kind.ifBlank { "process" } },
                target = proc.target,
                detail = proc.detail,
                state = proc.state,
            )
        }
    } else {
        buildList {
            for (r in rows) {
                when {
                    r.kind == "run" && r.live -> {
                        r.actions.filter { it.live && it.verb != "thought" }.forEach { a ->
                            add(LiveProcess(kind = "tool", verb = a.did, target = a.target))
                        }
                    }
                    r.kind == "peer" -> r.exchange?.takeIf { it.live }?.let { ex ->
                        if (ex.children.isNotEmpty()) {
                            ex.children.forEachIndexed { idx, child ->
                                val role = child.agent.ifBlank { ex.who.ifBlank { "subagent" } }
                                val childState = when {
                                    child.error -> "failed"
                                    child.state.isNotBlank() -> child.state
                                    else -> "running"
                                }
                                add(
                                    LiveProcess(
                                        id = "${r.key}:$idx",
                                        kind = role,
                                        verb = role,
                                        target = child.prompt.ifBlank { child.step },
                                        detail = if (child.prompt.isNotBlank()) child.step else "",
                                        state = childState,
                                    ),
                                )
                            }
                        } else {
                            add(
                                LiveProcess(
                                    id = r.key,
                                    kind = "peer",
                                    verb = ex.who.ifBlank { "subagent" },
                                    target = ex.text.ifBlank { ex.steps }.ifBlank { ex.status },
                                    state = if (ex.failed) "failed" else "running",
                                ),
                            )
                        }
                    }
                }
            }
        }
    }

    return TabActivitySnapshot(input, processes, formatActivitySummary(input, processes))
}

@Composable
private fun ProcessKindIcon(kind: String, verb: String, color: Color) {
    val k = kind.lowercase()
    val v = verb.lowercase()
    when {
        k == "scout" || v == "scout" -> EyeIcon(color, size = 12.dp)
        k == "worker" || k == "subagent" || v == "worker" || v == "subagent" -> LightningIcon(color, size = 12.dp)
        k == "job" || k == "background" || k == "bg" -> ActivityIcon(color, size = 12.dp)
        k == "peer" -> SendIcon(color, size = 12.dp)
        else -> TerminalIcon(color, size = 12.dp)
    }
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
 * What runs beside the conversation besides its step (subagents, scouts, background jobs, a
 * question waiting), folded to one line that opens to each. The step itself is the dock's.
 */
@Composable
fun LiveActivityBar(t: Tab, rows: List<Row>, modifier: Modifier = Modifier) {
    val snap = collectTabActivity(t, rows)
    if (snap.isEmpty || (snap.input == null && snap.processes.all { it.kind == "tool" })) return
    var open by remember(t.id) { mutableStateOf(false) }
    var inspected by remember(t.id) { mutableStateOf<String?>(null) }
    Column(modifier.fillMaxWidth().animateContentSize(motion(160))) {
        Row(Modifier.fillMaxWidth().press { open = !open }.padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
            T(snap.summary, Modifier.weight(1f), size = Size.Secondary, color = if (snap.input != null) p.ruptureInk else p.mute, lines = 1)
            Spacer(Modifier.width(6.dp))
            ChevronIcon(if (open) IconDir.Down else IconDir.Right, p.faint, size = 12.dp)
        }
        if (open) Column(Modifier.fillMaxWidth().padding(start = 4.dp, bottom = 6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            snap.input?.let { item ->
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    T("input", size = Size.Caption, weight = Strong, color = p.ruptureInk, lines = 1)
                    T(item.question, Modifier.weight(1f), size = Size.Caption, color = p.fg, lines = 2)
                }
            }
            snap.processes.forEachIndexed { idx, proc ->
                val rowKey = proc.id.ifBlank { "$idx:${proc.kind}:${proc.verb}:${proc.target}" }
                val expanded = inspected == rowKey
                val failed = proc.state.equals("failed", ignoreCase = true) || proc.state.equals("error", ignoreCase = true)
                Column(Modifier.fillMaxWidth().press { inspected = if (expanded) null else rowKey }, verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                        ProcessStateBadge(proc.state)
                        ProcessKindIcon(proc.kind, proc.verb, p.meta)
                        T(proc.verb, size = Size.Caption, weight = Strong, color = if (failed) failInk() else p.fg, lines = 1)
                        if (proc.target.isNotBlank()) T(proc.target, Modifier.weight(1f), size = Size.Caption, color = p.mute, lines = if (expanded) Int.MAX_VALUE else 1)
                    }
                    if (expanded && proc.detail.isNotBlank()) T(proc.detail, Modifier.padding(start = 34.dp), size = Size.Caption, color = p.meta)
                }
            }
        }
    }
}
