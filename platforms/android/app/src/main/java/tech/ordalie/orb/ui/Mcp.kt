package tech.ordalie.orb.ui

import android.content.Intent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.*
import tech.ordalie.orb.MainActivity
import tech.ordalie.orb.core.*

/** MCP servers configured on a machine, with inline OAuth sign-in, toggle, remove, and add form. */
@Composable
fun ColumnScope.McpScreen(c: Ctx, initialPeer: String = "") {
    val context = LocalContext.current
    val tint = p.bg
    var peer by remember(initialPeer) { mutableStateOf(initialPeer.ifEmpty { c.v.state.self }) }
    var servers by remember { mutableStateOf<List<MCPServer>>(emptyList()) }
    var errors by remember { mutableStateOf<List<String>>(emptyList()) }
    var loading by remember { mutableStateOf(true) }
    var busy by remember { mutableStateOf(false) }
    var note by remember { mutableStateOf("") }

    var adding by remember { mutableStateOf(false) }
    var remoteMode by remember { mutableStateOf(true) }
    var name by remember { mutableStateOf("") }
    var url by remember { mutableStateOf("") }
    var command by remember { mutableStateOf("") }
    var token by remember { mutableStateOf("") }

    val login = c.v.state.login?.takeIf { it.provider.startsWith("mcp:") && (it.machine == peer || it.machine.isEmpty()) }

    fun reload() {
        loading = true
        c.v.mcpList(peer) { list, errs, err ->
            servers = list
            errors = errs
            if (err != null) note = err
            loading = false
        }
    }

    LaunchedEffect(peer) { reload() }

    LaunchedEffect(login?.state) {
        if (login?.state == "done") {
            reload()
            note = ""
            val app = context.applicationContext
            app.startActivity(
                Intent(app, MainActivity::class.java).addFlags(
                    Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP
                )
            )
        }
    }

    DisposableEffect(Unit) {
        onDispose {
            val l = c.v.state.login
            if (l != null && l.provider.startsWith("mcp:") && l.state !in listOf("done", "failed")) {
                c.v.send("login.cancel")
            }
        }
    }

    val machines = c.v.home.machines.filter { it.self || it.launch }
    val device = c.v.machine(peer)?.name ?: if (peer == c.v.state.self) "this phone" else "that device"
    val sub = "$device · " + if (loading && servers.isEmpty()) "reading…" else "${servers.count { it.enabled }} of ${servers.size} on"

    Header("MCP", sub = sub, back = c.nav::back)

    if (machines.size > 1) {
        LazyRow(
            Modifier.fillMaxWidth().padding(horizontal = Margin, vertical = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            items(machines, key = { it.id }) { m ->
                val selected = m.id == peer || (m.self && peer.isEmpty())
                Chip(
                    label = m.name,
                    kind = if (selected) ChipKind.Inverted else ChipKind.Outline,
                    modifier = Modifier.press { peer = m.id; note = "" },
                )
            }
        }
    }

    LazyColumn(
        Modifier.weight(1f).fillMaxWidth().padding(horizontal = Margin),
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        if (login != null) {
            item(key = "mcp-login") {
                McpLoginCard(
                    login = login,
                    remote = peer != c.v.state.self,
                    onOpen = { u -> u.takeIf { it.isNotEmpty() }?.let { context.browse(it, tint) } },
                    onAnswer = { text -> c.v.send("login.answer", "text" to text) },
                    onClose = { c.v.send("login.cancel") },
                )
            }
        }

        if (note.isNotEmpty()) {
            item(key = "mcp-note") {
                T(note, Modifier.padding(vertical = 8.dp), size = 13.sp, color = Ink.Rupture)
            }
        }

        if (errors.isNotEmpty()) {
            item(key = "mcp-errors") {
                Column(Modifier.padding(vertical = 6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    errors.forEach { e -> T(e, size = 12.sp, color = Ink.Rupture) }
                }
            }
        }

        if (!loading && servers.isEmpty()) {
            item(key = "mcp-empty") {
                T(
                    "No MCP servers configured on $device.",
                    Modifier.padding(vertical = 20.dp),
                    size = 14.sp,
                    color = p.meta,
                )
            }
        }

        items(servers, key = { it.name }) { s ->
            val needsAuth = s.enabled && s.oauth && !s.signedIn
            val dotColor = when {
                !s.enabled -> p.rule
                needsAuth -> Ink.Rupture
                else -> p.fg
            }
            val target = s.target.ifEmpty { s.url.ifEmpty { s.command } }
            val status = when {
                !s.enabled -> "disabled"
                s.oauth && s.signedIn -> if (s.synced) "signed in · synced" else "signed in"
                s.oauth -> "needs sign-in"
                s.transport == "stdio" -> "local · stdio"
                s.synced -> "ready · synced"
                else -> "ready"
            }
            Column(Modifier.fillMaxWidth().padding(vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    Dot(dotColor, 8.dp)
                    Column(Modifier.weight(1f)) {
                        T(s.name, size = 17.sp, weight = if (s.enabled) Strong else Regular, color = if (s.enabled) p.fg else p.mute, lines = 1)
                        if (target.isNotEmpty()) T(target, size = 13.sp, color = p.meta, lines = 1)
                        T(status, size = 12.sp, color = if (needsAuth) Ink.Rupture else p.meta, lines = 1)
                    }
                }
                Row(
                    Modifier.padding(start = 20.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Chip(
                        label = if (s.enabled) "disable" else "enable",
                        kind = ChipKind.Outline,
                        modifier = Modifier.press(enabled = !busy) {
                            busy = true
                            note = ""
                            c.v.mcpToggle(peer, s.name, !s.enabled) { err ->
                                busy = false
                                if (err != null) note = err
                                reload()
                            }
                        },
                    )
                    if (s.oauth && !s.signedIn) {
                        Chip(
                            label = "sign in",
                            kind = ChipKind.Inverted,
                            modifier = Modifier.press(enabled = !busy) {
                                note = ""
                                c.v.send("login", "machine" to peer, "provider" to "mcp:${s.name}", "auth" to "oauth")
                            },
                        )
                    } else if (s.oauth && s.signedIn) {
                        Chip(
                            label = "sign out",
                            kind = ChipKind.Outline,
                            modifier = Modifier.press(enabled = !busy) {
                                busy = true
                                note = ""
                                c.v.mcpLogout(peer, s.name) { err ->
                                    busy = false
                                    if (err != null) note = err
                                    reload()
                                }
                            },
                        )
                    }
                    Chip(
                        label = "remove",
                        kind = ChipKind.Quiet,
                        modifier = Modifier.press(enabled = !busy) {
                            busy = true
                            note = ""
                            c.v.mcpRemove(peer, s.name) { err ->
                                busy = false
                                if (err != null) note = err
                                reload()
                            }
                        },
                    )
                }
            }
            Rule()
        }

        item(key = "mcp-add") {
            Column(Modifier.fillMaxWidth().padding(top = 16.dp, bottom = 24.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Row(
                    Modifier.fillMaxWidth().press { adding = !adding }.padding(vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    T(if (adding) "− Add MCP server" else "+ Add MCP server", size = 15.sp, weight = Strong)
                }
                AnimatedVisibility(adding) {
                    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Chip("Remote URL", if (remoteMode) ChipKind.Inverted else ChipKind.Outline, Modifier.press { remoteMode = true })
                            Chip("Local command", if (!remoteMode) ChipKind.Inverted else ChipKind.Outline, Modifier.press { remoteMode = false })
                        }
                        Field(name, "Name (e.g. linear)", Modifier.fillMaxWidth()) { name = it }
                        if (remoteMode) {
                            Field(url, "https://mcp.example.com", Modifier.fillMaxWidth()) { url = it }
                            Field(token, "Bearer token (optional)", Modifier.fillMaxWidth(), secret = true) { token = it }
                        } else {
                            Field(command, "Command (e.g. npx -y @modelcontextprotocol/server-filesystem .)", Modifier.fillMaxWidth()) { command = it }
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Btn("add", inverted = true) {
                                val trimmedName = name.trim()
                                val trimmedUrl = url.trim()
                                val parts = command.trim().split(Regex("\\s+")).filter(String::isNotEmpty)
                                if (trimmedName.isEmpty()) {
                                    note = "Enter a server name."
                                    return@Btn
                                }
                                if (remoteMode && trimmedUrl.isEmpty()) {
                                    note = "Enter a server URL."
                                    return@Btn
                                }
                                if (!remoteMode && parts.isEmpty()) {
                                    note = "Enter a command."
                                    return@Btn
                                }
                                busy = true
                                note = ""
                                c.v.mcpAdd(
                                    machine = peer,
                                    name = trimmedName,
                                    url = if (remoteMode) trimmedUrl else "",
                                    command = if (!remoteMode) parts.first() else "",
                                    args = if (!remoteMode) parts.drop(1) else emptyList(),
                                    token = if (remoteMode) token.trim() else "",
                                ) { err ->
                                    busy = false
                                    if (err != null) {
                                        note = err
                                    } else {
                                        name = ""
                                        url = ""
                                        command = ""
                                        token = ""
                                        adding = false
                                        reload()
                                    }
                                }
                            }
                            Btn("cancel") { adding = false }
                        }
                    }
                }
                T(
                    "Public https:// servers and OAuth sign-ins sync automatically across Mitosis.",
                    size = Size.Label,
                    color = p.meta,
                )
            }
        }
    }
}

@Composable
private fun McpLoginCard(
    login: Login,
    remote: Boolean,
    onOpen: (String) -> Unit,
    onAnswer: (String) -> Unit,
    onClose: () -> Unit,
) {
    var paste by remember(login.provider, login.url) { mutableStateOf("") }
    Column(
        Modifier.fillMaxWidth().padding(vertical = 10.dp).clip(Pane).border(1.dp, p.fg, Pane).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        T("sign in · ${login.provider.removePrefix("mcp:")}", label = true, color = p.meta)
        when (login.state) {
            "starting" -> Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Dot(p.mute, pulse = true)
                T(login.detail.ifEmpty { "starting…" }, size = 14.sp, color = p.mute)
            }
            "browser" -> {
                LaunchedEffect(login.url) { onOpen(login.url) }
                T("Continue in the browser", size = 16.sp, weight = Strong)
                T(
                    if (remote) "Finish on the page that opened, then paste the code or final redirect URL below."
                    else "Finish on the page that opened. It redirects back to Orb.",
                    size = 13.sp,
                    color = p.mute,
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Btn("open again", inverted = true) { onOpen(login.url) }
                    Btn("cancel", onClick = onClose)
                }
                login.prompt?.takeIf { it.kind == "manual_code" }?.let { pr ->
                    T(pr.message, size = 13.sp, color = p.meta)
                    Row(
                        Modifier.fillMaxWidth().clip(Soft).border(1.dp, if (paste.isEmpty()) p.rule else p.fg, Soft).padding(start = 12.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Box(Modifier.weight(1f)) {
                            BasicTextField(
                                value = paste,
                                onValueChange = { paste = it },
                                modifier = Modifier.fillMaxWidth(),
                                textStyle = type(14.sp, p.fg),
                                cursorBrush = SolidColor(p.fg),
                                singleLine = true,
                                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                            )
                            if (paste.isEmpty()) T(pr.placeholder.ifEmpty { "paste code or redirect URL" }, size = 14.sp, color = p.meta, lines = 1)
                        }
                        Btn("save", inverted = true) {
                            if (paste.isNotBlank()) {
                                onAnswer(paste.trim())
                                paste = ""
                            }
                        }
                    }
                }
            }
            "done" -> {
                T("Signed in", size = 16.sp, weight = Strong)
                Btn("done", inverted = true, onClick = onClose)
            }
            "failed" -> {
                T(login.detail.ifEmpty { "sign-in failed" }, size = 14.sp, color = Ink.Rupture)
                Btn("close", onClick = onClose)
            }
            else -> {
                T(login.detail.ifEmpty { login.state }, size = 14.sp, color = p.mute)
                Btn("cancel", onClick = onClose)
            }
        }
    }
}
