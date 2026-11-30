package tech.ordalie.orb.ui

import androidx.compose.foundation.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.*
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.first
import tech.ordalie.orb.core.*

@Composable
fun ColumnScope.Home(c: Ctx) {
    val v = c.v
    var device by rememberSaveable { mutableStateOf("") }
    var folder by rememberSaveable { mutableStateOf("") }
    LaunchedEffect(c.nav.target) {
        val target = c.nav.target
        if (target != null) {
            if (device != target.first) device = target.first
            if (folder != target.second) folder = target.second
        }
    }
    val selectedMachine = v.machine(device)
    val anyBusy = v.home.machines.any { m -> m.running.any { it.busy } } || v.state.tabs.any { it.busy }
    val needs = v.state.summary.startsWith("needs")
    // Every thread on every machine in one list, newest first: where it lives is a detail of the row.
    // A machine's card narrows the list to it (and its folders open from here). New conversations
    // start from the prompt box, which also chooses where.
    val shown = v.home.entries.filter { e -> (device.isEmpty() || e.machine == device) && (folder.isEmpty() || e.cwd == folder) }
    val browsable = v.machine(device)?.takeIf { !it.self && it.launch }
    // Newer threads arriving from other machines land above; a reader at the top stays at the top.
    val list = rememberLazyListState()
    var browsed by remember { mutableStateOf(false) } // the reader scrolled down on purpose
    LaunchedEffect(list) { snapshotFlow { list.isScrollInProgress }.collect { if (!it) browsed = list.firstVisibleItemIndex > 0 } }
    LaunchedEffect(shown.firstOrNull()?.key) { if (!browsed) list.scrollToItem(0) }
    LazyColumn(Modifier.weight(1f).fillMaxWidth(), state = list) {
        item(key = "notice") { Notice(c) }
        item(key = "magi") {
            Magi(c, device) { id ->
                if (device == id) {
                    device = ""
                    folder = ""
                    c.aim(v.state.self)
                } else {
                    device = id
                    val m = v.machine(id)
                    val keepFolder = folder.takeIf { it.isNotEmpty() && m?.folders?.any { f -> f.cwd == it } == true }.orEmpty()
                    folder = keepFolder
                    if (m == null || m.self) c.aim(v.state.self, keepFolder)
                    else if (m.connected || m.launch) c.aim(m.id, keepFolder)
                    else c.aim(v.state.self)
                }
            }
        }
        if (selectedMachine != null && (selectedMachine.folders.isNotEmpty() || (!selectedMachine.self && selectedMachine.launch))) {
            item(key = "folder-chips") {
                val targetId = if (selectedMachine.self || selectedMachine.connected || selectedMachine.launch) selectedMachine.id else v.state.self
                Row(
                    Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = Margin, vertical = 4.dp),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    FolderChip("all", selected = folder.isEmpty()) {
                        folder = ""
                        c.aim(targetId)
                    }
                    selectedMachine.folders.take(8).forEach { f ->
                        val label = f.cwd.substringAfterLast('/').ifEmpty { "/" }
                        FolderChip(label, selected = folder == f.cwd) {
                            val next = if (folder == f.cwd) "" else f.cwd
                            folder = next
                            c.aim(targetId, next)
                        }
                    }
                    if (!selectedMachine.self && selectedMachine.launch) {
                        FolderChip("browse", selected = false, trailingChevron = true) { c.nav.go(Screen.Device(selectedMachine.id)) }
                    }
                }
            }
        }
        // What runs, as the desktop's sidebar says it under the same cards: "2 working · …", "needs you · …".
        item(key = "summary") {
            Row(Modifier.padding(horizontal = Margin + 2.dp, vertical = 2.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                if (anyBusy) Dot(color = if (needs) Ink.Rupture else p.fg, size = 6.dp, pulse = true)
                T(v.state.summary, size = 13.sp, weight = if (anyBusy || needs) Medium else Regular, color = if (needs) Ink.Rupture else if (anyBusy) p.fg else p.meta, lines = 1)
            }
        }
        item(key = "launching") { Box(Modifier.padding(horizontal = Margin)) { Launching(c) } }
        browsable?.let { m ->
            item(key = "folders") {
                Row(
                    Modifier.fillMaxWidth().padding(horizontal = Margin).press { c.nav.go(Screen.Device(m.id)) }.padding(vertical = 14.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    FolderIcon(p.mute, size = 15.dp)
                    T("Folders on ${m.name}", Modifier.weight(1f), weight = Medium)
                    ChevronIcon(IconDir.Right, p.mute, size = 15.dp)
                }
            }
        }
        items(shown, key = { it.key }) { e ->
            val m = v.machine(e.machine)
            // An open one says its state as its tab does, its age once at rest; a re-sort slides it into place.
            val state = v.tab(e.tab)?.let(v::word).orEmpty().ifEmpty { if (e.live) "working" else if (e.unstored) "open" else ago(e.modified) }
            SessionRow(named(e.title), m?.name.takeIf { device.isEmpty() }.orEmpty(), state,
                e.live, e.asks, e.open, Modifier.padding(horizontal = Margin).animateItem(), hue = v.hue(e.machine), rename = { c.threadMenu(e) }) { c.open(e.key) }
        }
        // Until the view sends Home (its Mitosis starting), a loader rather than an empty list.
        if (v.home.machines.isEmpty()) item(key = "loading") {
            Row(Modifier.padding(horizontal = Margin, vertical = 22.dp), verticalAlignment = Alignment.CenterVertically) { TelemetryLoader(p.mute, size = 14.dp); Spacer(Modifier.width(10.dp)); T("reading conversations…", color = p.mute) }
        } else if (v.home.machines.size < 2) item(key = "pair") {
            Row(Modifier.fillMaxWidth().padding(horizontal = Margin).press { c.nav.go(Screen.Mitosis) }.padding(vertical = 22.dp), verticalAlignment = Alignment.CenterVertically) {
                T("No paired devices", Modifier.weight(1f), color = p.mute)
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    T("Pair", weight = Medium)
                    ChevronIcon(IconDir.Right, p.fg, size = 13.dp)
                }
            }
        }
        item { Spacer(Modifier.height(12.dp)) }
    }
    val target = c.nav.target
    val targetPeer = target?.first?.let(v::machine)
    val targetFolder = target?.second.orEmpty().substringAfterLast('/').ifEmpty { target?.second.orEmpty() }
    val placeholder = when {
        targetPeer != null && !targetPeer.self && targetFolder.isNotEmpty() -> "Work in $targetFolder on ${targetPeer.name}…"
        targetPeer != null && !targetPeer.self -> "New session on ${targetPeer.name}…"
        targetFolder.isNotEmpty() -> "Work in $targetFolder…"
        else -> "What should we work on?"
    }
    PromptBox(null, c, c.palette(null), placeholder = placeholder) { c.send(null, it) }
}

@Composable
private fun FolderChip(label: String, selected: Boolean, trailingChevron: Boolean = false, onClick: () -> Unit) =
    Row(
        Modifier.clip(Pane).background(if (selected) p.raised else Color.Transparent)
            .border(1.dp, if (selected) p.mute else p.rule, Pane).press(onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 5.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        T(label, size = 12.sp, weight = if (selected) Strong else Medium, color = if (selected) p.fg else p.mute, lines = 1)
        if (trailingChevron) ChevronIcon(IconDir.Right, if (selected) p.fg else p.mute, size = 11.dp)
    }

/**
 * Every machine of the Mitosis put to the vote, as NERV's MAGI put each decision to their three
 * computers: this phone first, up and on a current Orb, then each paired one, connected. Each says
 * 承認 (approved) or, in red, 否決 (refused), and how many Orbs run there. A card narrows the list
 * to its machine, and back.
 */
@Composable
private fun Magi(c: Ctx, device: String, pick: (String) -> Unit) {
    val v = c.v
    val prefs = remember { c.context.getSharedPreferences("orb", android.content.Context.MODE_PRIVATE) }
    var hidden by remember { mutableStateOf(prefs.getStringSet("hidden_peers", emptySet())?.toSet() ?: emptySet()) }
    var showHidden by remember { mutableStateOf(false) }
    fun setHidden(next: Set<String>) {
        hidden = next
        prefs.edit().putStringSet("hidden_peers", next).apply()
        if (next.isEmpty()) showHidden = false
    }
    val allMachines = v.home.machines.sortedByDescending { it.self }.ifEmpty { listOf(Machine(v.state.self, "", true, false, "", false, 0, emptyList(), emptyList())) }
    val hiddenCount = allMachines.count { it.id in hidden }
    val visibleMachines = if (showHidden) allMachines else allMachines.filter { it.id !in hidden }.ifEmpty { allMachines }
    // A development build is the newest there is, whatever its number.
    val current = v.state.latest.isEmpty() || !Release.newer(v.state.latest, c.rt.version) || c.rt.version.endsWith("-dev")
    val cards: List<Machine?> = visibleMachines + null
    Column(Modifier.fillMaxWidth().padding(start = Margin, end = Margin, top = 10.dp, bottom = 4.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        cards.chunked(2).forEach { row ->
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                row.forEach { m ->
                    if (m == null) {
                        Column(
                            Modifier.weight(1f).clip(Pane)
                                .background(p.fg.copy(alpha = 0.02f))
                                .border(1.dp, p.rule, Pane)
                                .press {
                                    c.pick(Picker("pair device", listOf("scan QR code", "invite a computer")) { opt ->
                                        if (opt == "scan QR code") c.context.scan(failed = { c.nav.go(Screen.Join()) }) { c.nav.go(Screen.Join(it)) } else c.nav.go(Screen.Invite)
                                    })
                                }
                                .padding(horizontal = 11.dp, vertical = 9.dp),
                            verticalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                                PlusIcon(p.mute, size = 13.dp)
                                T("pair device", size = 14.sp, weight = Medium, color = p.mute, lines = 1)
                            }
                            T("QR or invite", size = 12.sp, color = p.meta, lines = 1)
                        }
                        return@forEach
                    }
                    val isHidden = m.id in hidden
                    val up = if (m.self) v.state.up else m.connected
                    val yes = up && (!m.self || current)
                    val ink = if (yes) p.mute else Ink.Rupture
                    val on = device == m.id
                    val working = m.running.count { it.busy }
                    val open = m.running.size
                    val folders = if (m.folders.isNotEmpty()) "${m.folders.size} folder" + if (m.folders.size == 1) "" else "s" else ""
                    val machineHue = v.hue(m.id)
                    val channelColor = hue(machineHue, p.mute)
                    val borderColor = if (on) channelColor.copy(alpha = 0.60f) else p.rule
                    val stripeColor = when {
                        !yes -> Ink.Rupture.copy(alpha = 0.75f)
                        on -> channelColor
                        else -> channelColor.copy(alpha = 0.42f)
                    }
                    Column(
                        Modifier.weight(1f).clip(Pane)
                            .background(if (on) p.raised else p.fg.copy(alpha = 0.03f))
                            .border(1.dp, borderColor, Pane)
                            .press(onLong = {
                                val opts = buildList {
                                    if (!m.self && m.launch) add("browse folders")
                                    add("change color")
                                    add("providers & accounts")
                                    add("plugins")
                                    if (!m.self) add("rename")
                                    add(if (isHidden) "unhide peer" else "hide peer")
                                    if (!m.self) add("forget · revoke access")
                                }
                                c.pick(Picker(if (m.self) "this phone" else m.name, opts) { opt ->
                                    when (opt) {
                                        "browse folders" -> c.nav.go(Screen.Device(m.id))
                                        "change color" -> {
                                            val currentLabel = if (m.hue in 1..HueNames.size) HueNames[m.hue - 1] else "auto"
                                            c.pick(
                                                Picker(
                                                    title = "color · ${if (m.self) "this phone" else m.name}",
                                                    options = listOf("auto") + HueNames,
                                                    selected = currentLabel,
                                                    hues = listOf(0) + (1..HueNames.size).toList(),
                                                ) { chosen ->
                                                    val nextHue = if (chosen == "auto") 0 else HueNames.indexOf(chosen) + 1
                                                    v.setHue(m.id, nextHue)
                                                },
                                            )
                                        }
                                        "providers & accounts" -> c.nav.go(Screen.Providers(m.id))
                                        "plugins" -> c.nav.go(Screen.Plugins(m.id))
                                        "rename" -> c.rename(Rename(m.name) { name -> c.v.send("rename", "machine" to m.id, "name" to name) })
                                        "hide peer" -> {
                                            setHidden(hidden + m.id)
                                            if (device == m.id) pick(m.id)
                                        }
                                        "unhide peer" -> setHidden(hidden - m.id)
                                        "forget · revoke access" -> c.v.send("forget", "machine" to m.id)
                                    }
                                })
                            }) { pick(m.id) },
                    ) {
                        Box(Modifier.fillMaxWidth().height(2.5.dp).background(stripeColor))
                        Column(Modifier.padding(horizontal = 11.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
                                Where(v.hue(m.id), live = working > 0)
                                T(if (m.self) "this phone" else m.name, Modifier.weight(1f), size = 14.sp, weight = Strong, color = if (on) p.fg else if (isHidden) p.meta else p.fg.copy(alpha = 0.88f), lines = 1)
                                T(if (yes) "承認" else "否決", size = Size.Label, weight = Strong, color = ink)
                            }
                            if (!up) {
                                T(if (m.self) "starting…" else "offline", size = 12.sp, color = ink, lines = 1)
                            } else if (!yes) {
                                T("update", size = 12.sp, color = ink, lines = 1)
                            } else if (working > 0) {
                                Row(verticalAlignment = Alignment.CenterVertically) {
                                    T("$working working", size = 12.sp, weight = Medium, color = p.fg, lines = 1)
                                    val rest = buildList {
                                        if (open > working) add("${open - working} open")
                                        if (folders.isNotEmpty()) add(folders)
                                    }.joinToString(" · ")
                                    if (rest.isNotEmpty()) T(" · $rest", size = 12.sp, color = p.meta, lines = 1)
                                }
                            } else {
                                val sub = buildList {
                                    if (open > 0) add("$open open")
                                    if (folders.isNotEmpty()) add(folders)
                                }.joinToString(" · ").ifEmpty { "0 open" }
                                T(sub, size = 12.sp, color = p.meta, lines = 1)
                            }
                        }
                        ActivityRail(active = working > 0, color = hue(v.hue(m.id), p.fg))
                    }
                }
                if (row.size == 1) Spacer(Modifier.weight(1f))
            }
        }
        if (hiddenCount > 0) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                T(
                    if (showHidden) "$hiddenCount hidden · hide" else "$hiddenCount hidden · show",
                    Modifier.press { showHidden = !showHidden }.padding(horizontal = 4.dp, vertical = 2.dp),
                    size = 12.sp,
                    color = p.meta,
                )
            }
        }
    }
}

fun ago(ms: Long): String {
    val m = (System.currentTimeMillis() - ms) / 60_000L
    return when { m < 1 -> "now"; m < 60 -> "${m}m"; m < 1440 -> "${m / 60}h"; else -> "${m / 1440}d" }
}

/** An app update under way: it outlives Home, so swiping to a conversation doesn't cancel the download. */
private var updating by mutableStateOf("")

/** At most one line above the list: the Linux setting up, a newer Orb, or the phone's files to allow. */
@Composable
private fun Notice(c: Ctx) {
    val rt = c.rt
    val linux = rt.orb.linux
    // Dismissed, an update waits for the next release to offer itself again.
    val prefs = remember { c.context.getSharedPreferences("orb", android.content.Context.MODE_PRIVATE) }
    var skipped by remember { mutableStateOf(prefs.getString("skip", "")) }
    val next = rt.view.state.latest.takeIf { it.isNotEmpty() && it != skipped && Release.newer(it, rt.version) }
    val failed = linux.state.contains("failed") || updating.startsWith("could")
    val (text, act) = when {
        linux.state.isNotEmpty() -> linux.state to { if (failed) rt.setupLinux() }
        next != null -> updating.ifEmpty { "Orb $next is available · update" } to {
            if (updating.isEmpty() || updating.startsWith("could")) {
                updating = "downloading $next…"
                val app = c.context.applicationContext
                rt.scope.launch { updating = runCatching { Release.install(app, next) { snapshotFlow { rt.visible }.first { it } } }.fold({ "" }, { "could not update · " + it.message }) }
            }
        }
        linux.ready && !linux.storage && android.os.Build.VERSION.SDK_INT >= 30 -> "Let Orb use the phone's files · allow" to {
            c.context.startActivity(android.content.Intent(android.provider.Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION, android.net.Uri.parse("package:" + c.context.packageName)))
        }
        else -> return
    }
    Row(Modifier.fillMaxWidth().press(onClick = act).padding(start = Margin, end = Margin, top = 12.dp, bottom = 2.dp), verticalAlignment = Alignment.CenterVertically) {
        Dot(if (failed || next != null) Ink.Rupture else p.mute, pulse = !failed && (linux.state.isNotEmpty() || updating.startsWith("downloading"))); Spacer(Modifier.width(10.dp))
        T(text, Modifier.weight(1f), size = 14.sp, weight = Medium, color = if (failed) Ink.Rupture else p.mute, lines = 2)
        if (next != null && linux.state.isEmpty()) Box(Modifier.press { prefs.edit().putString("skip", next).apply(); skipped = next }.semantics { contentDescription = "close" }.padding(start = 10.dp, top = 4.dp, bottom = 4.dp), contentAlignment = Alignment.Center) {
            CloseIcon(p.meta, size = 14.dp)
        }
    }
}

/** One line per session: its title, then where it lives and its condition in words — live, asking,
 *  or how long ago. No rules between rows: the space and the weight of the open one are enough. */
@Composable
fun SessionRow(title: String, meta: String, age: String, live: Boolean, asks: Boolean, current: Boolean = false, modifier: Modifier = Modifier, hue: Int = 0, rename: (() -> Unit)? = null, open: () -> Unit) =
    Row(modifier.fillMaxWidth().press(onLong = rename, onClick = open).padding(vertical = 10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        Where(hue, live, asks)
        T(title, Modifier.weight(1f), size = 15.sp, weight = if (current || live) Strong else Regular, lines = 1)
        if (asks) {
            T(listOf(meta, "asks").filter(String::isNotEmpty).joinToString(" · "), size = 13.sp, color = Ink.Rupture, lines = 1)
        } else if (live) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                if (meta.isNotEmpty()) T("$meta ·", size = 13.sp, color = p.meta, lines = 1)
                Dot(color = p.fg, size = 5.dp, pulse = true)
                T(age.ifEmpty { "working" }, size = 13.sp, weight = Medium, color = p.fg, lines = 1)
            }
        } else {
            T(listOf(meta, age).filter(String::isNotEmpty).joinToString(" · "), size = 13.sp, color = p.meta, lines = 1)
        }
    }

/** Where a session runs, as a square: the ink for this phone, a paired device's own hue, red while
 *  it asks you something; it steps as a 2x2 micro-matrix while it works. Tabs, rows and the prompt box share it. */
@Composable
fun Where(hue: Int, live: Boolean = false, asks: Boolean = false, phone: Color = p.mute) {
    val color = if (asks) Ink.Rupture else hue(hue, phone)
    if (live) MatrixPulse(color, size = 8.dp)
    else Dot(color, 7.dp, pulse = false, square = true)
}
