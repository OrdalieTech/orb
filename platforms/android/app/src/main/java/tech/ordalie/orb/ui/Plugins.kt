package tech.ordalie.orb.ui

import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.*
import kotlinx.coroutines.*
import tech.ordalie.orb.core.*

/** These read a computer's Claude Code or Codex: neither belongs on a phone. */
internal val COMPUTER = setOf("claude-sessions")

/**
 * Plugins (拡張) of a machine: Orb's bundled plugins, each on or off with a square switch, its
 * choices under it as segmented keys (a dropdown past four). Each one only ever renders into a slot
 * or raises an interrupt.
 */
@Composable
fun ColumnScope.PluginsScreen(c: Ctx, peer: String) {
    val scope = rememberCoroutineScope()
    var list by remember { mutableStateOf<List<Plugin>>(emptyList()) }
    var note by remember { mutableStateOf("") }
    suspend fun load() {
        val r = c.v.ask("plugins", "machine" to peer)
        r.error?.let { note = it }
        list = plugins(r.array).filter { peer != c.v.state.self || it.name !in COMPUTER }
    }
    // A plugin on or off, or one of its choices; the machine's Orbs opened here reopen with it.
    fun change(vararg args: Pair<String, Any?>) = scope.launch {
        note = c.v.ask("plugin", "machine" to peer, *args).error.orEmpty()
        load()
    }
    LaunchedEffect(peer) { load() }
    val device = if (peer == c.v.state.self) "this phone" else c.v.machine(peer)?.name ?: "that device"
    SettingsPage(c, Section.Plugins.kanji, Section.Plugins.word, sub = "$device · " + if (list.isEmpty()) "reading" else "${list.count { it.on }} of ${list.size} on") {
        if (list.isNotEmpty()) SetGroup(note = note.ifEmpty { "An Orb reads its plugins when it starts: those open here reopen with a change at their next message." }) {
            list.forEach { pl ->
                SetRow(pl.name, pl.about, labelInk = if (pl.on) p.fg else p.mute, onClick = { change("name" to pl.name, "on" to !pl.on) }) {
                    SquareSwitch(pl.on, description = pl.name) { change("name" to pl.name, "on" to !pl.on) }
                }
                if (pl.on) pl.choices.forEach { ch ->
                    SetRow(ch.key, labelInk = p.meta) {
                        if (ch.values.size <= 4) Segmented(ch.values, ch.value) { v -> change("name" to pl.name, "key" to ch.key, "value" to v) }
                        else DropdownKey(ch.value) { c.pick(Picker(ch.key, ch.values, ch.value) { v -> change("name" to pl.name, "key" to ch.key, "value" to v) }) }
                    }
                }
            }
        } else if (note.isNotEmpty()) T(note, Modifier.padding(4.dp, 18.dp), size = Size.Caption, color = failInk())
    }
}
