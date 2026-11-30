package tech.ordalie.orb.ui

import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.layout.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.*
import tech.ordalie.orb.core.*

data class LiveProcess(val verb: String, val target: String)
data class LiveInput(val question: String)

data class TabActivitySnapshot(
    val input: LiveInput?,
    val processes: List<LiveProcess>,
    val summary: String,
) {
    val isEmpty: Boolean get() = input == null && processes.isEmpty()
}

fun collectTabActivity(t: Tab, rows: List<Row>): TabActivitySnapshot {
    val input = t.ask?.let { ask ->
        LiveInput(ask.title.ifBlank { ask.message }.ifBlank { "waiting for input" })
    }

    val processes = buildList {
        for (r in rows) {
            when {
                r.kind == "run" && r.live -> {
                    r.actions.filter { it.live && it.verb != "thought" }.forEach { a ->
                        add(LiveProcess(a.verb.ifBlank { "tool" }, a.target))
                    }
                }
                r.kind == "peer" -> r.exchange?.takeIf { it.live }?.let { ex ->
                    add(LiveProcess(ex.who.ifBlank { "subagent" }, ex.text.ifBlank { ex.steps }.ifBlank { ex.status }))
                }
            }
        }
    }

    val parts = buildList {
        if (input != null) {
            add("input")
            if (input.question.isNotBlank()) add(input.question)
        }
        processes.take(3).forEach { proc ->
            add(if (proc.target.isNotBlank()) "${proc.verb}: ${proc.target}" else proc.verb)
        }
        if (processes.size > 3) add("+${processes.size - 3}")
    }

    return TabActivitySnapshot(input, processes, parts.joinToString(" · "))
}

private fun Modifier.leftRail(color: Color, indent: Dp, bottom: Dp = 0.dp) =
    fillMaxWidth()
        .padding(start = 3.dp, bottom = bottom)
        .drawBehind { drawRect(color, size = size.copy(width = 1.dp.toPx())) }
        .padding(start = indent)

@Composable
fun LiveActivityBar(t: Tab, rows: List<Row>, modifier: Modifier = Modifier) {
    val snap = collectTabActivity(t, rows)
    if (snap.isEmpty) return

    var open by remember(t.id) { mutableStateOf(false) }
    val ink = if (snap.input != null) Ink.Rupture else p.fg
    val rule = p.rule

    Column(modifier.fillMaxWidth().animateContentSize()) {
        Row(Modifier.fillMaxWidth().press { open = !open }.padding(vertical = 5.dp), verticalAlignment = Alignment.CenterVertically) {
            Dot(color = ink, size = 6.dp, pulse = true, square = true)
            Spacer(Modifier.width(7.dp))
            T(snap.summary, Modifier.weight(1f), size = 12.5.sp, weight = Medium, color = ink, lines = 1)
            Spacer(Modifier.width(6.dp))
            ChevronIcon(if (open) IconDir.Down else IconDir.Right, p.mute, size = 12.dp)
        }

        if (open) {
            Column(Modifier.leftRail(rule, indent = 10.dp, bottom = 6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                snap.input?.let { item ->
                    Row(Modifier.fillMaxWidth().padding(vertical = 1.dp), verticalAlignment = Alignment.Top, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        T("input", size = 11.5.sp, weight = Strong, color = Ink.Rupture, lines = 1)
                        T(item.question, Modifier.weight(1f), size = 11.5.sp, weight = Medium, color = p.fg, lines = 2)
                    }
                }

                snap.processes.forEach { proc ->
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.Top) {
                        T(proc.verb, size = 11.5.sp, weight = Medium, color = p.fg, lines = 1)
                        if (proc.target.isNotBlank()) T(proc.target, Modifier.weight(1f), size = 11.5.sp, color = p.mute, lines = 2)
                    }
                }
            }
        }
    }
}
