package tech.ordalie.orb.ui

import android.content.Intent
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.unit.*
import kotlin.math.roundToInt
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import tech.ordalie.orb.core.MCPServer
import tech.ordalie.orb.core.Release
import tech.ordalie.orb.core.plugins

/**
 * Settings (設定) on a phone (docs/DESIGN.md, "Settings (設定)"): the nav is the first screen, one
 * row per section with its monoline icon and, at right, a count or a state (red ink when something
 * needs you); each section pushes its own page. Under them, Orb's version, which checks for or
 * installs an update.
 */
@Composable
fun ColumnScope.SettingsScreen(c: Ctx) {
    val v = c.v
    val self = v.state.self
    var pluginsOn by remember { mutableStateOf<Int?>(null) }
    var mcp by remember { mutableStateOf<List<MCPServer>?>(null) }
    LaunchedEffect(self) {
        if (self.isEmpty()) return@LaunchedEffect
        launch { c.reloadProviders(self) }
        pluginsOn = pluginsOf(c, self).count { it.on }
    }
    LaunchedEffect(self) { if (self.isNotEmpty()) v.mcpList(self) { list, _, _ -> mcp = list } }
    Row(Modifier.fillMaxWidth().padding(start = 4.dp, top = 4.dp)) {
        IconButton("back", onClick = c.nav::back) { BackIcon(p.fg, size = 18.dp) }
    }
    TitleCard("設定", "Settings", Modifier.padding(start = 20.dp, end = Margin, top = 2.dp, bottom = 10.dp))
    Column(Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 12.dp)) {
        Column(Modifier.fillMaxWidth().clip(Bubble), verticalArrangement = Arrangement.spacedBy(Gap)) {
            Section.entries.forEach { s ->
                val waiting = mcp.orEmpty().count { it.enabled && it.oauth && !it.signedIn }
                val (count, ink) = when (s) {
                    Section.Providers -> readyProviders(self)?.toString().orEmpty() to p.faint
                    Section.Usage -> homeUsage(v)?.second?.let(::headline)?.let { "${(100 - it.left).roundToInt()}%" }.orEmpty() to p.faint
                    Section.Machines -> v.home.machines.size.takeIf { it > 0 }?.toString().orEmpty() to p.faint
                    Section.Plugins -> pluginsOn?.toString().orEmpty() to p.faint
                    // Servers waiting for a sign-in, in red ink: they need you.
                    Section.Mcp -> if (waiting > 0) "$waiting" to p.ruptureInk else mcp?.size?.takeIf { it > 0 }?.toString().orEmpty() to p.faint
                    Section.Mitosis -> (if (v.state.up) "" else "starting") to p.faint
                    else -> "" to p.faint
                }
                SetRow(s.word, mark = { SectionIcon(s, p.mute) }, onClick = { c.nav.go(screenOf(s, self)) }) {
                    if (count.isNotEmpty()) SetValue(count, ink)
                    ChevronIcon(IconDir.Right, p.faint, size = 10.dp)
                }
            }
        }
        Version(c, Modifier.padding(start = 4.dp, top = 22.dp, bottom = 24.dp))
    }
}

/** Where a section's row goes: the existing screens for this phone, the others by section. */
private fun screenOf(s: Section, self: String): Screen = when (s) {
    Section.Providers -> Screen.Providers(self)
    Section.Plugins -> Screen.Plugins(self)
    Section.Mcp -> Screen.Mcp(self)
    Section.Mitosis -> Screen.Mitosis
    else -> Screen.SettingsSection(s)
}

/** The plugins a machine has, as the Plugins page lists them (a phone has no computer-only ones). */
internal suspend fun pluginsOf(c: Ctx, peer: String) = plugins(c.v.ask("plugins", "machine" to peer).array).filter { peer != c.v.state.self || it.name !in COMPUTER }

/** Orb's version and how it stands: `Orb 0.35.1, up to date`, or an update to install; a tap checks or installs. */
@Composable
private fun Version(c: Ctx, modifier: Modifier) {
    val canSelfUpdate = remember { hasRequestedPermission(c.context, android.Manifest.permission.REQUEST_INSTALL_PACKAGES) }
    val latest = c.rt.effectiveLatest
    val newer = latest.isNotEmpty() && Release.newer(latest, c.rt.version)
    val words = when {
        c.rt.updateCheckNote.isNotEmpty() -> "Orb ${c.rt.version}, ${c.rt.updateCheckNote}"
        newer -> "Orb ${c.rt.version}, $latest to install"
        latest.isNotEmpty() -> "Orb ${c.rt.version}, up to date"
        else -> "Orb ${c.rt.version}"
    }
    Row(modifier.then(if (canSelfUpdate) Modifier.press { if (newer) install(c, latest) else c.rt.checkForUpdates(force = true) } else Modifier).padding(vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Ordalie(12.dp, p.faint)
        T(words, size = Size.Caption, color = if (newer) p.fg else p.faint, mono = true, lines = 1)
    }
}

private fun install(c: Ctx, latest: String) {
    val app = c.context.applicationContext
    c.rt.scope.launch {
        runCatching { Release.install(app, latest) { snapshotFlow { c.rt.visible }.first { it } } }
            .onFailure { c.rt.updateCheckNote = "could not update · ${it.message}" }
    }
}

/** A section's page that is no existing screen: General, Usage, Machines, Shortcuts. */
@Composable
fun ColumnScope.SettingsSectionScreen(c: Ctx, s: Section) = when (s) {
    Section.General -> GeneralPage(c)
    Section.Usage -> UsagePage(c)
    Section.Machines -> MachinesPage(c)
    else -> ShortcutsPage(c)
}

/**
 * General (一般): how the app looks (the theme follows the phone; this phone's colour on the other
 * devices), what a new conversation starts on here (model and reasoning), where alerts are set, and
 * Orb's version.
 */
@Composable
private fun ColumnScope.GeneralPage(c: Ctx) {
    val v = c.v
    val self = v.state.self
    LaunchedEffect(self) { if (self.isNotEmpty()) v.readDefault(self) }
    val def = v.defaults[self]
    SettingsPage(c, Section.General.kanji, Section.General.word) {
        SetGroup("appearance") {
            SetRow("Theme", "As the phone is set.") { SetValue(if (p.dark) "dark" else "light", p.meta) }
            val pinned = v.machine(self)?.hue?.takeIf { it in 1..HueNames.size }
            SetRow("Colour", "Its diamond on every device.") {
                DropdownKey(pinned?.let { HueNames[it - 1] } ?: "auto", dot = hue(v.hue(self))) { chooseHue(c, self, "this phone", pinned ?: 0) }
            }
        }
        SetGroup("new conversations") {
            SetRow("Model", "For conversations started here.") {
                DropdownKey(def?.model?.substringAfter('/')?.ifEmpty { null } ?: "none") { if (def != null && def.models.isNotEmpty()) c.deck(def) else c.nav.go(Screen.Providers(self)) }
            }
            if (def != null && def.levels.isNotEmpty()) SetRow("Reasoning") {
                fun pick(level: String) { c.rt.scope.launch { v.makeDefault(self, def.model, level) } }
                if (def.levels.size <= 4) Segmented(def.levels, def.thinking, pick = ::pick)
                else DropdownKey(def.thinking.ifEmpty { "default" }) { c.pick(Picker("reasoning", def.levels, def.thinking) { pick(it) }) }
            }
        }
        SetGroup("notifications") {
            SetRow("Alerts", "Needs you, or done out of sight.") {
                ActionKey("android ›") {
                    runCatching {
                        c.context.startActivity(Intent(android.provider.Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                            .putExtra(android.provider.Settings.EXTRA_APP_PACKAGE, c.context.packageName).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                    }
                }
            }
        }
        val canSelfUpdate = remember { hasRequestedPermission(c.context, android.Manifest.permission.REQUEST_INSTALL_PACKAGES) }
        val latest = c.rt.effectiveLatest
        val newer = latest.isNotEmpty() && Release.newer(latest, c.rt.version)
        SetGroup("orb", note = c.rt.updateCheckNote) {
            SetRow("Orb ${c.rt.version}", when { newer -> "Orb $latest is out."; latest.isNotEmpty() -> "Up to date."; else -> "" }) {
                if (canSelfUpdate) ActionKey(if (newer) "update" else "check", ink = if (newer) p.fg else p.mute) { if (newer) install(c, latest) else c.rt.checkForUpdates(force = true) }
            }
        }
    }
}

/** A device's colour, from the hues every device is told apart by. */
internal fun chooseHue(c: Ctx, machine: String, name: String, current: Int) =
    c.pick(Picker("colour · $name", listOf("auto") + HueNames, if (current in 1..HueNames.size) HueNames[current - 1] else "auto", listOf(0) + (1..HueNames.size).toList()) { chosen ->
        c.v.setHue(machine, if (chosen == "auto") 0 else HueNames.indexOf(chosen) + 1)
    })

/** Usage (活動限界): the plan's windows as the composer's sheet shows them, on a page. */
@Composable
private fun ColumnScope.UsagePage(c: Ctx) {
    Row(Modifier.fillMaxWidth().padding(start = 4.dp, top = 4.dp)) {
        IconButton("back", onClick = c.nav::back) { BackIcon(p.fg, size = 18.dp) }
    }
    Box(Modifier.weight(1f).fillMaxWidth()) { UsageContent(homeUsage(c.v)?.second, null) }
}

/**
 * Machines (端末): this phone (its folders, files and terminal), then every device it is paired
 * with: its state, an update when it is behind, and what it offers (folders, providers, plugins,
 * colour, rename, forget); pairing another one.
 */
@Composable
private fun ColumnScope.MachinesPage(c: Ctx) {
    val v = c.v
    val self = v.state.self
    val others = v.home.machines.filter { !it.self }
    val me = v.machine(self)
    SettingsPage(c, Section.Machines.kanji, Section.Machines.word, sub = "${others.size + 1} devices · ${others.count { it.connected } + 1} online") {
        SetGroup("this phone") {
            SetRow(me?.name?.ifEmpty { null } ?: "This phone", "orb ${c.rt.version}", mark = { Diamond(hue(v.hue(self)), 9.dp) }, onClick = { if (me != null) c.nav.go(Screen.Device(self)) }) {
                SetValue("online", p.active)
            }
            SetRow("Files", "What Orb keeps on it.", onClick = { c.nav.go(Screen.Files(self)) }) { ChevronIcon(IconDir.Right, p.faint, size = 10.dp) }
            SetRow("Terminal", "Its Linux, where its agent works.", onClick = { c.nav.go(Screen.Terminal()) }) { ChevronIcon(IconDir.Right, p.faint, size = 10.dp) }
        }
        SetGroup("paired", note = "Each device is approved by fingerprint on its own screen. Pairs reconnect by themselves; forget revokes one.") {
            others.forEach { MachineRow(it, c) }
            SetRow("Pair a device", "Scan the code orb mitosis shows.", onClick = { c.context.scan(failed = { c.nav.go(Screen.Join()) }) { c.nav.go(Screen.Join(it)) } }) {
                ActionKey("scan") { c.context.scan(failed = { c.nav.go(Screen.Join()) }) { c.nav.go(Screen.Join(it)) } }
            }
        }
    }
}

/** Shortcuts (鍵盤): what a hardware keyboard does, `ctrl` standing for Ctrl or Meta. */
@Composable
private fun ColumnScope.ShortcutsPage(c: Ctx) = SettingsPage(c, Section.Shortcuts.kanji, Section.Shortcuts.word, sub = "With a keyboard attached; ctrl is Ctrl or Meta.") {
    SetGroup("anywhere") {
        SetRow("New conversation") { KeyRow("ctrl", "N") }
        SetRow("Home, its composer") { KeyRow("ctrl", "T") }
        SetRow("Go to a conversation") { KeyRow("ctrl", "K") }
        SetRow("Conversations 1 to 9") { KeyRow("ctrl", "1–9") }
        SetRow("Next, previous") { KeyRow("ctrl", "tab") }
        SetRow("Overview") { KeyRow("ctrl", "O") }
        SetRow("Settings") { KeyRow("ctrl", ",") }
        SetRow("Zoom in, out, back") { KeyRow("ctrl", "=", "-", "0") }
        SetRow("Full screen") { KeyRow("F11") }
        SetRow("Back") { KeyRow("esc") }
    }
    SetGroup("a conversation") {
        SetRow("Its composer") { KeyRow("ctrl", "L") }
        SetRow("Model") { KeyRow("ctrl", "M") }
        SetRow("Terminal") { KeyRow("ctrl", "J") }
        SetRow("Stop") { KeyRow("ctrl", ".") }
        SetRow("Switch conversations") { KeyRow("shift", "←", "→") }
    }
    SetGroup("files") {
        SetRow("New file") { KeyRow("ctrl", "N") }
        SetRow("Save now") { KeyRow("ctrl", "S") }
        SetRow("Indent, outdent") { KeyRow("tab", "shift", "tab") }
    }
    SetGroup("overview") {
        SetRow("Select") { KeyRow("↑", "↓") }
        SetRow("Open") { KeyRow("enter") }
        SetRow("Answer") { KeyRow("a") }
        SetRow("Filter") { KeyRow("/") }
    }
}
