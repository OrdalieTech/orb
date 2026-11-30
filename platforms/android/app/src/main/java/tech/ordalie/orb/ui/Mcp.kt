package tech.ordalie.orb.ui

import android.content.Intent
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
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
    var menuServer by remember { mutableStateOf<MCPServer?>(null) }
    var shownServer by remember { mutableStateOf<MCPServer?>(null) }
    if (menuServer != null) shownServer = menuServer

    val login = c.v.state.login?.takeIf { it.provider.startsWith("mcp:") && (it.machine == peer || it.machine.isEmpty()) }

    fun reload() {
        val asked = peer
        loading = true
        c.v.mcpList(asked) { list, errs, err ->
            // A machine shown before answering late is not the one on screen.
            if (asked != peer) return@mcpList
            servers = list
            errors = errs
            if (err != null) note = err
            loading = false
        }
    }

    // Another machine's servers never show under this one's name, where a tap would act on this one.
    LaunchedEffect(peer) { servers = emptyList(); errors = emptyList(); reload() }
    BackHandler(menuServer != null) { menuServer = null }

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

    Box(Modifier.weight(1f).fillMaxWidth()) {
        Column(Modifier.fillMaxSize()) {
            Header(
                "MCP",
                sub = sub,
                back = c.nav::back,
                right = {
                    Row(
                        Modifier.press { adding = !adding }.padding(horizontal = 8.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        if (!adding) PlusIcon(p.fg, size = 13.dp)
                        T(
                            if (adding) "done" else "add",
                            size = 14.sp,
                            weight = Medium,
                            color = p.fg,
                        )
                    }
                },
            )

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
                Modifier.weight(1f).fillMaxWidth(),
            ) {
                if (login != null) {
                    item(key = "mcp-login") {
                        Box(Modifier.padding(horizontal = Margin)) {
                            McpLoginCard(
                                login = login,
                                remote = peer != c.v.state.self,
                                onOpen = { u -> u.takeIf { it.isNotEmpty() }?.let { context.browse(it, tint) } },
                                onAnswer = { text -> c.v.send("login.answer", "text" to text) },
                                onClose = { c.v.send("login.cancel") },
                            )
                        }
                    }
                }

                if (note.isNotEmpty()) {
                    item(key = "mcp-note") {
                        T(note, Modifier.padding(horizontal = Margin, vertical = 8.dp), size = 13.sp, color = Ink.Rupture)
                    }
                }

                if (errors.isNotEmpty()) {
                    item(key = "mcp-errors") {
                        Column(Modifier.padding(horizontal = Margin, vertical = 6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            errors.forEach { e -> T(e, size = 12.sp, color = Ink.Rupture) }
                        }
                    }
                }

                item(key = "mcp-add") {
                    AnimatedVisibility(adding) {
                        Column(
                            Modifier.fillMaxWidth().padding(horizontal = Margin, vertical = 12.dp),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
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
                                    if (busy) return@Btn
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
                            Rule()
                        }
                    }
                }

                if (!loading && servers.isEmpty()) {
                    item(key = "mcp-empty") {
                        T(
                            "No MCP servers configured on $device.",
                            Modifier.padding(horizontal = Margin, vertical = 20.dp),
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
                    val subtitle = if (needsAuth) {
                        "needs sign-in"
                    } else if (target.isNotEmpty()) {
                        "$target · $status"
                    } else {
                        status
                    }
                    Row(
                        Modifier
                            .fillMaxWidth()
                            .press(
                                enabled = !busy,
                                onLong = { menuServer = s },
                                onClick = { menuServer = s },
                            )
                            .padding(horizontal = 20.dp, vertical = 14.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        Dot(dotColor, 8.dp)
                        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                            T(
                                s.name,
                                size = 16.sp,
                                weight = if (s.enabled) Strong else Regular,
                                color = if (s.enabled) p.fg else p.mute,
                                lines = 1,
                            )
                            T(
                                subtitle,
                                size = 12.sp,
                                color = if (needsAuth) Ink.Rupture else p.meta,
                                lines = 1,
                            )
                        }
                        if (needsAuth) {
                            T(
                                "sign in ›",
                                Modifier
                                    .press(enabled = !busy) {
                                        note = ""
                                        c.v.send("login", "machine" to peer, "provider" to "mcp:${s.name}", "auth" to "oauth")
                                    }
                                    .padding(horizontal = 4.dp, vertical = 4.dp),
                                size = 13.sp,
                                weight = Medium,
                                color = Ink.Rupture,
                                lines = 1,
                            )
                        }
                        ToggleSwitch(on = s.enabled, enabled = !busy) {
                            busy = true
                            note = ""
                            c.v.mcpToggle(peer, s.name, !s.enabled) { err ->
                                busy = false
                                if (err != null) note = err
                                reload()
                            }
                        }
                        Box(
                            Modifier
                                .press(enabled = !busy) { menuServer = s }
                                .semantics { contentDescription = "more" }
                                .padding(horizontal = 4.dp, vertical = 4.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            MoreIcon(p.meta, size = 18.dp)
                        }
                    }
                    Rule(Modifier.padding(horizontal = 20.dp))
                }

                item(key = "mcp-footer") {
                    T(
                        "Public https:// servers and OAuth sign-ins sync automatically across Mitosis.",
                        Modifier.padding(horizontal = Margin, vertical = 16.dp),
                        size = Size.Label,
                        color = p.meta,
                    )
                }
            }
        }

        androidx.compose.animation.AnimatedVisibility(
            visible = menuServer != null,
            enter = fadeIn(tween(180)),
            exit = fadeOut(tween(180)),
        ) {
            shownServer?.let { s ->
                val target = s.target.ifEmpty { s.url.ifEmpty { s.command } }
                Sheet(dismiss = { menuServer = null }) {
                    Column(Modifier.padding(horizontal = 20.dp, vertical = 16.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        T(s.name, size = 16.sp, weight = Strong, lines = 1)
                        if (target.isNotEmpty()) T(target, size = 12.sp, color = p.meta, lines = 1)
                    }
                    Rule()
                    if (s.oauth && !s.signedIn) {
                        Row(
                            Modifier
                                .fillMaxWidth()
                                .press(enabled = !busy) {
                                    menuServer = null
                                    note = ""
                                    c.v.send("login", "machine" to peer, "provider" to "mcp:${s.name}", "auth" to "oauth")
                                }
                                .padding(horizontal = 20.dp, vertical = 15.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            T("sign in", size = 15.sp, weight = Medium, color = p.fg)
                        }
                        Rule()
                    } else if (s.oauth && s.signedIn) {
                        Row(
                            Modifier
                                .fillMaxWidth()
                                .press(enabled = !busy) {
                                    menuServer = null
                                    busy = true
                                    note = ""
                                    c.v.mcpLogout(peer, s.name) { err ->
                                        busy = false
                                        if (err != null) note = err
                                        reload()
                                    }
                                }
                                .padding(horizontal = 20.dp, vertical = 15.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            T("sign out", size = 15.sp, weight = Medium, color = p.fg)
                        }
                        Rule()
                    }
                    Row(
                        Modifier
                            .fillMaxWidth()
                            .press(enabled = !busy) {
                                menuServer = null
                                busy = true
                                note = ""
                                c.v.mcpRemove(peer, s.name) { err ->
                                    busy = false
                                    if (err != null) note = err
                                    reload()
                                }
                            }
                            .padding(horizontal = 20.dp, vertical = 15.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        T("remove", size = 15.sp, weight = Medium, color = Ink.Rupture)
                    }
                }
            }
        }
    }
}

@Composable
private fun ToggleSwitch(on: Boolean, enabled: Boolean = true, onToggle: () -> Unit) {
    val track by animateColorAsState(if (on) p.fg else p.rule, tween(180), label = "toggleTrack")
    val thumbOffset by animateDpAsState(if (on) 16.dp else 0.dp, tween(180), label = "toggleThumb")
    Box(
        Modifier
            .size(width = 38.dp, height = 22.dp)
            .clip(CircleShape)
            .background(track)
            .press(enabled = enabled, onClick = onToggle)
            .padding(3.dp),
        contentAlignment = Alignment.CenterStart,
    ) {
        Box(
            Modifier
                .offset(x = thumbOffset)
                .size(16.dp)
                .clip(CircleShape)
                .background(p.bg),
        )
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
