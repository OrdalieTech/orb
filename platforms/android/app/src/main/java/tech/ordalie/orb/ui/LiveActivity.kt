package tech.ordalie.orb.ui

import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.layout.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.drawBehind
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
        if (input != null) {
            add("input")
            if (processes.isEmpty() && input.question.isNotBlank()) add(input.question)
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
                            add(LiveProcess(kind = "tool", verb = a.verb.ifBlank { "tool" }, target = a.target))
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

private fun Modifier.leftRail(color: Color, indent: Dp, bottom: Dp = 0.dp) =
    fillMaxWidth()
        .padding(start = 3.dp, bottom = bottom)
        .drawBehind { drawRect(color, size = size.copy(width = 1.dp.toPx())) }
        .padding(start = indent)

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

@Composable
internal fun ProcessStateBadge(state: String) {
    when (state.lowercase()) {
        "failed", "error" -> T("!", size = 11.sp, weight = Strong, color = Ink.Rupture, lines = 1)
        "completed", "done" -> T("✓", size = 11.sp, weight = Strong, color = p.fg, lines = 1)
        "queued", "waiting", "pending" -> Box(Modifier.padding(top = 4.dp)) { Dot(color = p.meta, size = 5.dp, pulse = false) }
        else -> Box(Modifier.padding(top = 4.dp)) { Dot(color = p.fg, size = 5.dp, pulse = true) }
    }
}

@Composable
fun LiveActivityBar(t: Tab, rows: List<Row>, modifier: Modifier = Modifier) {
    val snap = collectTabActivity(t, rows)
    if (snap.isEmpty) return

    var userToggled by remember(t.id) { mutableStateOf<Boolean?>(null) }
    val open = userToggled ?: (snap.processes.size > 1)
    var inspected by remember(t.id) { mutableStateOf<String?>(null) }
    val ink = if (snap.input != null) Ink.Rupture else p.fg
    val rule = p.rule

    Column(modifier.fillMaxWidth().animateContentSize()) {
        Row(Modifier.fillMaxWidth().press { userToggled = !open }.padding(vertical = 5.dp), verticalAlignment = Alignment.CenterVertically) {
            Dot(color = ink, size = 6.dp, pulse = true, square = true)
            Spacer(Modifier.width(7.dp))
            T(snap.summary, Modifier.weight(1f), size = 12.5.sp, weight = Medium, color = ink, lines = 1)
            Spacer(Modifier.width(6.dp))
            ChevronIcon(if (open) IconDir.Down else IconDir.Right, p.mute, size = 12.dp)
        }

        if (open) {
            Column(Modifier.leftRail(rule, indent = 10.dp, bottom = 6.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                snap.input?.let { item ->
                    Row(Modifier.fillMaxWidth().padding(vertical = 1.dp), verticalAlignment = Alignment.Top, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        T("input", size = 11.5.sp, weight = Strong, color = Ink.Rupture, lines = 1)
                        T(item.question, Modifier.weight(1f), size = 11.5.sp, weight = Medium, color = p.fg, lines = 2)
                    }
                }

                snap.processes.forEachIndexed { idx, proc ->
                    val rowKey = proc.id.ifBlank { "$idx:${proc.kind}:${proc.verb}:${proc.target}" }
                    val expanded = inspected == rowKey
                    val stateColor = if (proc.state.equals("failed", ignoreCase = true) || proc.state.equals("error", ignoreCase = true)) Ink.Rupture else p.fg
                    Column(
                        Modifier
                            .fillMaxWidth()
                            .press { inspected = if (expanded) null else rowKey }
                            .padding(vertical = 1.dp),
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.Top) {
                            ProcessStateBadge(proc.state)
                            Box(Modifier.padding(top = 2.dp)) {
                                ProcessKindIcon(proc.kind, proc.verb, p.mute)
                            }
                            T(proc.verb, size = 11.5.sp, weight = Strong, color = stateColor, lines = 1)
                            if (proc.target.isNotBlank()) {
                                T(
                                    proc.target,
                                    Modifier.weight(1f),
                                    size = 11.5.sp,
                                    color = p.mute,
                                    lines = if (expanded) Int.MAX_VALUE else 2,
                                )
                            }
                        }
                        if (proc.detail.isNotBlank()) {
                            T(
                                proc.detail,
                                Modifier.padding(start = 24.dp),
                                size = 10.5.sp,
                                color = p.meta,
                                lines = if (expanded) Int.MAX_VALUE else 1,
                            )
                        }
                    }
                }
            }
        }
    }
}
