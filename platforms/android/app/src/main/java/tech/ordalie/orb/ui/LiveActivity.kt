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
data class LiveInput(val tabId: String, val title: String, val question: String, val where: String)
data class LiveAgent(val tabId: String, val title: String, val where: String, val hue: Int, val processes: List<LiveProcess>)
data class LiveUnopened(val instance: String, val label: String, val where: String, val hue: Int)

data class LiveActivitySnapshot(
    val inputs: List<LiveInput>,
    val agents: List<LiveAgent>,
    val unopened: List<LiveUnopened>,
    val summary: String,
) {
    val empty: Boolean get() = inputs.isEmpty() && agents.isEmpty() && unopened.isEmpty()
}

private fun View.tabWhere(t: Tab) =
    t.where.ifBlank { if (t.remote) machine(t.peer)?.name.orEmpty() else "this phone" }

fun collectLiveActivity(v: View): LiveActivitySnapshot {
    val inputs = v.state.tabs.mapNotNull { t ->
        val ask = t.ask ?: return@mapNotNull null
        LiveInput(t.id, t.name, ask.title.ifBlank { ask.message }, v.tabWhere(t))
    }

    val agents = v.state.tabs.filter { it.busy || it.streaming }.map { t ->
        val processes = buildList {
            for (r in v.rows[t.id].orEmpty()) {
                when {
                    r.kind == "run" && r.live -> {
                        val acts = r.actions.filter { it.live }.ifEmpty { listOfNotNull(r.actions.lastOrNull()) }
                        if (acts.isNotEmpty()) acts.forEach { add(LiveProcess(it.verb.ifBlank { "tool" }, it.target)) }
                        else if (r.now.isNotBlank() || r.what.isNotBlank()) add(LiveProcess(r.what.ifBlank { "working" }, r.now))
                    }
                    r.kind == "peer" -> r.exchange?.takeIf { it.live }?.let { ex ->
                        add(LiveProcess(ex.who.ifBlank { "subagent" }, ex.text.ifBlank { ex.steps }.ifBlank { ex.status }))
                    }
                }
            }
            if (isEmpty()) {
                val verb = if (t.streaming) "streaming" else "working"
                add(LiveProcess(verb, t.status.ifBlank { if (t.streaming) "writing reply…" else "working…" }))
            }
        }
        LiveAgent(t.id, t.name, v.tabWhere(t), v.hue(t.peer), processes)
    }

    val unopened = v.home.machines.flatMap { m ->
        m.running.filter { it.busy && !it.open }.map { r ->
            LiveUnopened(r.instance, r.label.ifBlank { "running agent" }, if (m.self) "this phone" else m.name, v.hue(m.id))
        }
    }

    val totalRunning = agents.size + unopened.size
    val parts = buildList {
        if (totalRunning > 0) add("$totalRunning running")
        if (inputs.isNotEmpty()) add("${inputs.size} ${if (inputs.size == 1) "input" else "inputs"}")
        val first = agents.firstOrNull()?.processes?.firstOrNull()
        when {
            first != null -> add(if (first.target.isNotBlank()) "${first.verb}: ${first.target}" else first.verb)
            inputs.isNotEmpty() -> inputs.first().question.takeIf { it.isNotBlank() }?.let(::add)
            unopened.isNotEmpty() -> add(unopened.first().label)
        }
    }

    return LiveActivitySnapshot(inputs, agents, unopened, parts.joinToString(" · "))
}

private fun Modifier.leftRail(color: Color, indent: Dp, bottom: Dp = 0.dp) =
    fillMaxWidth()
        .padding(start = 3.dp, bottom = bottom)
        .drawBehind { drawRect(color, size = size.copy(width = 1.dp.toPx())) }
        .padding(start = indent)

@Composable
private fun ActivityRow(
    dotColor: Color,
    title: String,
    where: String,
    modifier: Modifier = Modifier,
    tag: String? = null,
    trailing: String? = null,
) {
    Row(modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        Dot(color = dotColor, size = 6.dp, square = true)
        if (tag != null) T(tag, size = 11.5.sp, weight = Strong, color = Ink.Rupture, lines = 1)
        T(title, Modifier.weight(1f), size = 12.5.sp, weight = Medium, color = p.fg, lines = 1)
        if (where.isNotBlank()) T(where, size = 11.sp, color = p.meta, lines = 1)
        if (trailing != null) T(trailing, size = 11.5.sp, weight = Medium, color = p.mute, lines = 1)
    }
}

@Composable
fun LiveActivityBar(c: Ctx, currentTabId: String? = null, modifier: Modifier = Modifier) {
    val snap = collectLiveActivity(c.v)
    if (snap.empty) return

    var open by remember { mutableStateOf(false) }
    val ink = if (snap.inputs.isNotEmpty()) Ink.Rupture else p.fg
    val rule = p.rule
    val jump: (String) -> Unit = { id -> if (id != currentTabId) c.nav.show(id) else open = false }

    Column(modifier.fillMaxWidth().animateContentSize()) {
        Row(Modifier.fillMaxWidth().press { open = !open }.padding(vertical = 5.dp), verticalAlignment = Alignment.CenterVertically) {
            Dot(color = ink, size = 6.dp, pulse = true)
            Spacer(Modifier.width(7.dp))
            T(snap.summary, Modifier.weight(1f), size = 12.5.sp, weight = Medium, color = ink, lines = 1)
            Spacer(Modifier.width(6.dp))
            T(if (open) "⌄" else "›", size = 14.sp, color = p.mute)
        }

        if (open) {
            Column(Modifier.leftRail(rule, indent = 10.dp, bottom = 6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                snap.inputs.forEach { item ->
                    ActivityRow(
                        dotColor = Ink.Rupture,
                        title = item.question.ifBlank { item.title },
                        where = item.where,
                        modifier = Modifier.press { jump(item.tabId) }.padding(vertical = 2.dp),
                        tag = "input",
                    )
                }

                snap.agents.forEach { agent ->
                    Column(Modifier.fillMaxWidth().press { jump(agent.tabId) }, verticalArrangement = Arrangement.spacedBy(3.dp)) {
                        ActivityRow(hue(agent.hue), agent.title, agent.where, Modifier.padding(vertical = 1.dp))
                        Column(Modifier.leftRail(rule, indent = 9.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                            agent.processes.forEach { proc ->
                                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.Top) {
                                    T(proc.verb, size = 11.5.sp, weight = Medium, color = p.fg, lines = 1)
                                    if (proc.target.isNotBlank()) T(proc.target, Modifier.weight(1f), size = 11.5.sp, color = p.mute, lines = 2)
                                }
                            }
                        }
                    }
                }

                snap.unopened.forEach { u ->
                    ActivityRow(
                        dotColor = hue(u.hue),
                        title = u.label,
                        where = u.where,
                        modifier = Modifier.press { c.open("i:" + u.instance) }.padding(vertical = 2.dp),
                        trailing = "open ›",
                    )
                }
            }
        }
    }
}
