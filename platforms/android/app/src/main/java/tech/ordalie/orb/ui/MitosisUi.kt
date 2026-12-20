package tech.ordalie.orb.ui

import android.content.*
import android.os.SystemClock
import android.widget.Toast
import androidx.compose.animation.*
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.*
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import com.google.android.gms.common.moduleinstall.*
import com.google.mlkit.vision.barcode.common.Barcode
import com.google.mlkit.vision.codescanner.*
import kotlinx.coroutines.*
import tech.ordalie.orb.core.*

/** An Orb invitation, as a scanned or pasted text holds it: the code itself, its JSON, or a link around the code. */
fun isInvitation(text: String) = text.contains("orb-mitosis:v1:") || text.contains("invitation_id")

/**
 * Photographs a QR code with Play services' scanner: the camera never belongs to this app.
 * Play services downloads the scanner on demand (the manifest asks for it at install), so a
 * phone without it yet gets it here first instead of a failed scan. [failed] runs when no
 * invitation comes of it, so a caller without a paste field can open one.
 */
fun Context.scan(failed: () -> Unit = {}, found: (String) -> Unit) {
    val say = { what: String -> Toast.makeText(this, what, Toast.LENGTH_LONG).show() }
    val fail = { what: String -> say(what); failed() }
    val options = GmsBarcodeScannerOptions.Builder().setBarcodeFormats(Barcode.FORMAT_QR_CODE).enableAutoZoom().build()
    val scanner = GmsBarcodeScanning.getClient(this, options)
    fun start() {
        scanner.startScan()
            .addOnSuccessListener { code ->
                val text = code.rawValue?.trim().orEmpty()
                if (isInvitation(text)) found(text) else fail("that QR code isn't an Orb invitation · run orb mitosis on the computer")
            }
            .addOnFailureListener { fail("couldn't open the scanner (${it.message ?: "Play services"}) · paste the code instead") }
    }
    // A download that ends after the person moved on only says it's ready; it never opens the camera on its own.
    val asked = SystemClock.elapsedRealtime()
    val stillHere = {
        SystemClock.elapsedRealtime() - asked < 60_000 &&
            (this as? LifecycleOwner)?.lifecycle?.currentState?.isAtLeast(Lifecycle.State.RESUMED) != false
    }
    val modules = ModuleInstall.getClient(this)
    modules.areModulesAvailable(scanner)
        .addOnSuccessListener {
            if (it.areModulesAvailable()) start()
            else install(modules, scanner, say, { fail("the QR scanner couldn't be installed · paste the code instead") }) {
                if (stillHere()) start() else say("the QR scanner is ready · tap scan again")
            }
        }
        .addOnFailureListener { start() } // the scan reports what is wrong
}

private fun install(modules: ModuleInstallClient, scanner: GmsBarcodeScanner, say: (String) -> Unit, failed: () -> Unit, ready: () -> Unit) {
    say("getting the QR scanner from Play services…")
    val listener = object : InstallStatusListener {
        override fun onInstallStatusUpdated(update: ModuleInstallStatusUpdate) {
            when (update.installState) {
                ModuleInstallStatusUpdate.InstallState.STATE_COMPLETED -> { modules.unregisterListener(this); ready() }
                ModuleInstallStatusUpdate.InstallState.STATE_CANCELED, ModuleInstallStatusUpdate.InstallState.STATE_FAILED -> {
                    modules.unregisterListener(this); failed()
                }
            }
        }
    }
    modules.installModules(ModuleInstallRequest.newBuilder().addApi(scanner).setListener(listener).build())
        .addOnSuccessListener { if (it.areModulesAlreadyInstalled()) { modules.unregisterListener(listener); ready() } }
        .addOnFailureListener { modules.unregisterListener(listener); failed() }
}

/**
 * Mitosis (同期): everything about the group of devices, peer to peer. Each device with its status,
 * update key and menu (this phone first), then sync, pairing a computer (scan its code, paste one,
 * or invite it) and the files every device shares (DESIGN.md, Settings, "Nav").
 */
@Composable
fun ColumnScope.MitosisScreen(c: Ctx) {
    val v = c.v
    val context = LocalContext.current
    val self = v.state.self
    val me = v.machine(self)
    val others = v.home.machines.filter { !it.self }
    if (v.state.acting) PatternBlue(stop = { v.state.tabs.filter { it.acting }.forEach { v.send("abort", "tab" to it.id) } })
    SettingsPage(c, Section.Mitosis.kanji, Section.Mitosis.word, sub = if (v.state.up) "${others.size + 1} devices · ${others.count { it.connected } + 1} online · peer to peer" else "starting") {
        SetGroup(if (others.isEmpty()) "devices" else "devices · ${others.count { it.connected }} of ${others.size} connected") {
            SetRow(me?.name?.ifEmpty { null } ?: "This phone", "this phone · orb ${c.rt.version}", mark = { Diamond(hue(v.hue(self)), 9.dp) }, onClick = { if (me != null) c.nav.go(Screen.Device(self)) }) {
                SetValue("online", p.active)
            }
            others.forEach { MachineRow(it, c) }
        }
        SetGroup("sync", note = "Each device is approved by fingerprint on its own screen. Pairs reconnect by themselves; forget revokes one.") {
            SetRow("Mitosis", if (v.state.up) "Up, peer to peer." else "Starting.") { SetValue(if (v.state.up) "on" else "starting", if (v.state.up) p.active else p.faint) }
            SetRow(self.ifEmpty { "starting" }, "This phone's id, as the other devices know it.", mono = true)
        }
        // One gesture pairs a computer: it shows a QR code, this phone photographs it, the computer says yes.
        SetGroup("pair a computer", note = "On the computer, run orb mitosis, then photograph its QR code. It asks you to approve this phone there.") {
            SetRow("Scan its code", onClick = { context.scan { c.nav.go(Screen.Join(it)) } }) { ActionKey("scan") { context.scan { c.nav.go(Screen.Join(it)) } } }
            SetRow("Paste a code", onClick = { c.nav.go(Screen.Join(context.paste())) }) { ActionKey("paste") { c.nav.go(Screen.Join(context.paste())) } }
            SetRow("Invite a computer", "Show a code it can join with, or reach it over SSH.", onClick = { c.nav.go(Screen.Invite) }) { ChevronIcon(IconDir.Right, p.faint, size = 10.dp) }
        }
        SetGroup("shared files") {
            SetRow("Shared files", "What every paired device sees.", onClick = { c.nav.go(Screen.Files("mitosis")) }) { ChevronIcon(IconDir.Right, p.faint, size = 10.dp) }
        }
    }
}

/**
 * A paired device on Mitosis: its diamond (in `track` while it is away), its name, sessions and
 * version, online or not; an update when it is behind. A tap browses its folders (or, for one that
 * starts no Orb, offers its menu); held, the menu: folders, providers, plugins, colour, rename,
 * forget.
 */
@Composable
internal fun MachineRow(peer: Machine, c: Ctx) {
    val scope = rememberCoroutineScope()
    var updating by remember(peer.version) { mutableStateOf("") }
    val menu = { machineMenu(peer, c) }
    SetRow(
        peer.name,
        updating.ifEmpty { listOfNotNull(if (peer.connected) "${peer.running.size} session" + (if (peer.running.size == 1) "" else "s") else "away", peer.version.ifEmpty { null }?.let { "orb $it" }).joinToString(" · ") },
        labelInk = if (peer.connected) p.fg else p.meta,
        mark = { Diamond(if (peer.connected) hue(c.v.hue(peer.id)) else p.track, 9.dp) },
        onLong = menu,
        onClick = { if (peer.launch) c.nav.go(Screen.Device(peer.id)) else menu() },
    ) {
        // A device behind the latest release updates from here (its Orb swaps itself and restarts Mitosis).
        c.rt.effectiveLatest.takeIf { it.isNotEmpty() && peer.version.isNotEmpty() && peer.connected && Release.newer(it, peer.version) && updating.isEmpty() }?.let { next ->
            ActionKey("update") { updating = "updating to $next…"; scope.launch { c.v.ask("update", "machine" to peer.id).let { updating = it.error ?: it.result?.toString().orEmpty() } } }
        }
        SetValue(if (peer.connected) "online" else "away", if (peer.connected) p.active else p.faint)
        Box(Modifier.press(onClick = menu).semantics { contentDescription = "more" }.padding(4.dp)) { MoreIcon(p.meta, size = 16.dp) }
    }
}

/** What a paired device offers, named here (it may not say its own name), colour-pinned or forgotten. */
private fun machineMenu(peer: Machine, c: Ctx) =
    c.pick(Picker(peer.name, listOfNotNull("browse folders".takeIf { peer.launch }, "providers & accounts", "plugins", "change colour", "rename", "forget · revoke its access")) { opt ->
        when (opt) {
            "browse folders" -> c.nav.go(Screen.Device(peer.id))
            "providers & accounts" -> c.nav.go(Screen.Providers(peer.id))
            "plugins" -> c.nav.go(Screen.Plugins(peer.id))
            "change colour" -> chooseHue(c, peer.id, peer.name, peer.hue)
            "rename" -> c.rename(Rename(peer.name) { name -> c.v.send("rename", "machine" to peer.id, "name" to name) })
            else -> c.v.send("forget", "machine" to peer.id)
        }
    })

private data class SpreadHost(val alias: String, val hostname: String, val user: String, val port: Int)
private data class SpreadClient(val id: String, val name: String, val found: Boolean)

@Composable
fun ColumnScope.InviteScreen(c: Ctx) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val inv = c.v.state.invitation
    var now by remember { mutableLongStateOf(System.currentTimeMillis() / 1000) }
    var spreadMachine by remember { mutableStateOf("") }
    var spreadMachineName by remember { mutableStateOf("") }
    var sshHosts by remember { mutableStateOf<List<SpreadHost>>(emptyList()) }
    var clients by remember { mutableStateOf<List<SpreadClient>>(emptyList()) }
    var sshTarget by remember { mutableStateOf("") }
    var spreading by remember { mutableStateOf(false) }
    var spreadStatus by remember { mutableStateOf("") }
    var spreadError by remember { mutableStateOf("") }

    LaunchedEffect(Unit) {
        if (inv == null) c.v.send("invite")
        launch {
            val obj = c.v.ask("spread.info").obj ?: return@launch
            spreadMachine = obj.optString("machine")
            spreadMachineName = obj.optString("machine_name")
            val hostsArr = obj.optJSONArray("ssh_hosts")
            if (hostsArr != null) {
                sshHosts = buildList {
                    for (i in 0 until hostsArr.length()) {
                        val h = hostsArr.optJSONObject(i) ?: continue
                        val alias = h.optString("alias")
                        if (alias.isNotEmpty()) {
                            add(SpreadHost(alias, h.optString("hostname"), h.optString("user"), h.optInt("port", 22)))
                        }
                    }
                }
            }
            val clientsArr = obj.optJSONArray("clients")
            if (clientsArr != null) {
                clients = buildList {
                    for (i in 0 until clientsArr.length()) {
                        val cl = clientsArr.optJSONObject(i) ?: continue
                        val name = cl.optString("name")
                        if (name.isNotEmpty() && cl.optBoolean("found")) {
                            add(SpreadClient(cl.optString("id"), name, true))
                        }
                    }
                }
            }
        }
        while (true) { delay(1000); now = System.currentTimeMillis() / 1000 }
    }

    val left = ((inv?.expires ?: now) - now).coerceAtLeast(0)
    val code = inv?.code.orEmpty()
    val joinCmd = "orb mitosis join $code"
    val installAndJoinCmd = "command -v orb >/dev/null || curl -fsSL https://raw.githubusercontent.com/OrdalieTech/orb/main/scripts/install.sh | sh; orb mitosis join $code"
    val browserLink = "https://netapy.com/orb/#$code"

    fun runSpread() {
        val target = sshTarget.trim()
        if (target.isEmpty() || code.isEmpty() || spreading) return
        spreading = true
        spreadError = ""
        spreadStatus = "spreading to $target…"
        scope.launch {
            val reply = c.v.ask("spread.ssh", "machine" to spreadMachine, "target" to target, "code" to code)
            spreading = false
            if (reply.error != null) {
                spreadStatus = ""
                spreadError = reply.error
            } else {
                spreadError = ""
                val msg = reply.obj?.optString("message").orEmpty().ifEmpty { reply.result?.toString().orEmpty() }
                spreadStatus = msg.ifEmpty { "spread sent to $target" }
            }
        }
    }

    Header("Invite a computer", back = c.nav::back)
    Column(
        Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(horizontal = Margin),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            T("on the computer, run", Modifier.weight(1f), label = true)
            T(if (inv == null) "creating" else "%d:%02d · single use".format(left / 60, left % 60), size = Size.Label, color = if (left > 0 || inv == null) p.meta else failInk())
        }
        Box(Modifier.fillMaxWidth().clip(Pane).background(p.raised).padding(14.dp)) {
            T("orb mitosis join " + code.ifEmpty { "…" }, size = Size.Secondary, color = if (left > 0) p.fg else p.meta, mono = true)
        }
        Row(
            Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Btn("install + join", inverted = true) { if (code.isNotEmpty()) context.copy(installAndJoinCmd, "install + join copied") }
            Btn("browser link") { if (code.isNotEmpty()) context.copy(browserLink, "browser link copied") }
            Btn("join") { if (code.isNotEmpty()) context.copy(joinCmd, "join command copied") }
            Btn("share") { if (code.isNotEmpty()) context.startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, joinCmd), "Orb invitation")) }
            Btn("new code") { c.v.send("invite") }
        }

        Rule()

        Row(verticalAlignment = Alignment.CenterVertically) {
            T("spread via ssh", Modifier.weight(1f), label = true)
            if (spreadMachineName.isNotEmpty()) T("via $spreadMachineName", size = Size.Label, color = p.meta)
        }
        Row(
            Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.weight(1f).clip(Pane).background(p.recessed).padding(horizontal = 12.dp, vertical = 10.dp)) {
                BasicTextField(
                    value = sshTarget,
                    onValueChange = { sshTarget = it; spreadError = "" },
                    modifier = Modifier.fillMaxWidth(),
                    singleLine = true,
                    textStyle = type(Size.Secondary, p.fg),
                    cursorBrush = SolidColor(p.fg),
                )
                if (sshTarget.isEmpty()) T("ssh user@host or host alias", size = Size.Secondary, color = p.meta, lines = 1)
            }
            Btn(if (spreading) "…" else "spread", inverted = true) { runSpread() }
        }
        if (sshHosts.isNotEmpty()) {
            Row(
                Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                sshHosts.forEach { host ->
                    val selected = sshTarget.trim() == host.alias
                    Box(
                        Modifier.clip(Pane)
                            .background(if (selected) p.sunk else p.recessed)
                            .press { sshTarget = host.alias; spreadError = "" }
                            .padding(horizontal = 10.dp, vertical = 5.dp),
                    ) {
                        T(host.alias, size = Size.Caption, weight = if (selected) Strong else Medium, color = if (selected) p.fg else p.mute, lines = 1)
                    }
                }
            }
        }
        if (spreadStatus.isNotEmpty()) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (spreading) Dot(p.mute, pulse = true)
                T(spreadStatus, size = Size.Caption, color = p.mute)
            }
        }
        if (spreadError.isNotEmpty()) {
            T(spreadError, size = Size.Secondary, color = failInk())
        }

        if (clients.isNotEmpty()) {
            Rule()
            T("hand to an agent", label = true)
            Row(
                Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                clients.forEach { client ->
                    Box(
                        Modifier.clip(Pane)
                            .background(p.recessed)
                            .press {
                                if (code.isNotEmpty()) {
                                    val prompt = "Install Orb if needed (curl -fsSL https://raw.githubusercontent.com/OrdalieTech/orb/main/scripts/install.sh | sh) and join my Mitosis mesh by running: orb mitosis join $code"
                                    context.copy(prompt, "prompt for ${client.name} copied")
                                }
                            }
                            .padding(horizontal = 10.dp, vertical = 5.dp),
                    ) {
                        T("hand to ${client.name}", size = Size.Caption, weight = Medium, color = p.mute, lines = 1)
                    }
                }
            }
        }

        Rule()
        Row(verticalAlignment = Alignment.CenterVertically) { Dot(p.mute, pulse = true); Spacer(Modifier.width(10.dp)); T("waiting for the computer", color = p.mute) }
        T("You approve it here by fingerprint once it runs the command. The code works once, for ten minutes.", Modifier.padding(bottom = 16.dp), size = Size.Label, color = p.meta)
    }
}

@Composable
fun ColumnScope.JoinScreen(c: Ctx, text: String) {
    val v = c.v
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var value by remember { mutableStateOf(text) }
    var error by remember { mutableStateOf("") }
    // What the code is, as the view reads it: an invitation from which device, until when.
    var inviter by remember { mutableStateOf("") }
    var expires by remember { mutableLongStateOf(0L) }
    LaunchedEffect(value) {
        val r = v.ask("invitation", "text" to value)
        inviter = r.obj?.optString("peer").orEmpty(); expires = r.obj?.optLong("expires") ?: 0
        // A code that cannot pair (expired, cut short) says why as it arrives, not only once "pair" is tapped.
        if (value.isNotBlank()) error = r.error.orEmpty()
    }
    fun pair() { error = ""; scope.launch { v.ask("join", "text" to value, timeoutMs = 11 * 60_000L).error?.let { if (it != "cancelled") error = it } } }
    LaunchedEffect(v.state.joining) { if (v.state.joining == "paired") { delay(1100); v.send("join.cancel"); while (c.nav.stack.size > 1) c.nav.back() } }
    // Leaving the screen any way (Back as its ‹ does, a notification opening a conversation) cancels its
    // pairing: one left running shows as this screen's state the next time it opens. An activity going
    // away keeps the screen on the stack, and the pairing with it.
    DisposableEffect(Unit) { onDispose { if (Screen.Join(text) !in c.nav.stack && v.state.joining.isNotEmpty()) v.send("join.cancel") } }
    Header("Pair", back = { v.send("join.cancel"); c.nav.back() })
    AnimatedContent(v.state.joining, Modifier.weight(1f), transitionSpec = { fadeIn(tween(240)) togetherWith fadeOut(tween(160)) }, label = "join") { state ->
        Column(Modifier.padding(horizontal = Margin), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (state.isEmpty()) {
                // The code is read after the first frame, so the card shows once it is; "edit" shows the field.
                var editing by remember { mutableStateOf(false) }
                if (!editing && inviter.isNotEmpty()) {
                    // A valid code reads as what it is: an invitation from one machine, for a while.
                    val left = (expires - System.currentTimeMillis() / 1000).coerceAtLeast(0)
                    Column(Modifier.fillMaxWidth().clip(Pane).background(p.raised).padding(16.dp)) {
                        T("invitation from", label = true, color = p.meta)
                        T(inviter.substringAfterLast(':').take(8), Modifier.padding(vertical = 8.dp), size = 28.sp, weight = Strong, mono = true)
                        T(inviter, size = Size.Label, color = p.meta)
                        Row(Modifier.padding(top = 12.dp)) {
                            T(if (left > 0) "valid %d:%02d · single use".format(left / 60, left % 60) else "expired", Modifier.weight(1f), size = Size.Secondary, color = if (left > 0) p.mute else failInk())
                            Box(Modifier.press { editing = true }) { T("edit", size = Size.Secondary, color = p.meta) }
                        }
                    }
                    T("Pairing lets this device read and drive the phone's conversations. Once it approves the phone, the phone gets its conversations and can start Orb in its folders. Pair only with a device you know.", size = Size.Label, color = p.meta)
                } else {
                    T("Paste the code from  orb mitosis,  or scan its QR code.", color = p.mute)
                    Box(Modifier.fillMaxWidth().heightIn(min = 120.dp).clip(Pane).background(p.recessed).padding(16.dp)) {
                        BasicTextField(value, { value = it; error = "" }, Modifier.fillMaxWidth(), textStyle = mono(Size.Secondary, p.fg), cursorBrush = SolidColor(p.amber))
                        if (value.isEmpty()) T("orb-mitosis:v1:…", color = p.meta, size = Size.Caption)
                    }
                    if (inviter.isNotEmpty()) T("from " + inviter.substringAfterLast(':').take(8), size = Size.Label, color = p.meta)
                }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Btn("pair", inverted = true) { pair() }
                    Btn("scan") { context.scan { value = it } }
                    Btn("paste") { value = context.paste() }
                }
                if (error.isNotEmpty()) T(error, color = failInk())
            } else {
                T(if (state == "paired") "Paired" else "Approve on the computer", Modifier.padding(top = 12.dp), size = 24.sp, weight = Strong)
                T(if (state == "paired") "The computer said yes. Its sessions appear on Home." else "On the computer, answer y. It shows this phone as", color = p.mute)
                if (state != "paired") {
                    // The fingerprint exactly as the terminal prints it, its start large enough to compare at a glance.
                    T(v.state.self.substringAfterLast(':').take(8), size = 28.sp, weight = Strong, mono = true)
                    T(v.state.self, size = Size.Secondary, color = p.meta, mono = true)
                    Row(Modifier.padding(top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                        Dot(p.mute, pulse = true); Spacer(Modifier.width(10.dp)); T(if (state == "claiming") "reaching the computer" else "waiting for the yes", Modifier.weight(1f), color = p.mute)
                        Btn("cancel") { v.send("join.cancel") }
                    }
                }
            }
        }
    }
}

