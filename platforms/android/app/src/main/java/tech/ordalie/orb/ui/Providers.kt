package tech.ordalie.orb.ui

import android.content.*
import android.net.Uri
import androidx.browser.customtabs.*
import androidx.compose.animation.*
import androidx.compose.animation.core.tween
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.shape.*
import androidx.compose.foundation.text.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.*
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.*
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.*
import kotlinx.coroutines.*
import kotlin.math.roundToInt
import tech.ordalie.orb.MainActivity
import tech.ordalie.orb.core.*

/** The last listing per machine ("" is this phone), so the screen opens full and refreshes in place. */
private val listings = mutableStateMapOf<String, List<Provider>>()

private fun known(peer: String) = listings[peer].orEmpty()

/** The last accounts listing per machine, with plan limits: they take a few seconds to read. */
private val accountListings = mutableStateMapOf<String, List<Account>>()

/** When each machine's accounts were last read (Unix ms). */
private val accountsRead = mutableStateMapOf<String, Long>()

/** A machine's accounts as last read; null before the first reading. */
internal fun knownAccounts(peer: String): List<Account>? = accountListings[peer]

/** When a machine's accounts were last read; 0 before the first reading. */
internal fun accountsReadAt(peer: String): Long = accountsRead[peer] ?: 0L

/** Reads a machine's accounts and their plan limits again, keeping what was read until the answer comes. */
internal suspend fun Ctx.readAccounts(peer: String) {
    v.ask("accounts", "machine" to peer).array?.let { accountListings[peer] = accounts(it); accountsRead[peer] = Clock.now() }
}

private suspend fun Ctx.reload(peer: String) {
    v.ask("providers", "machine" to peer).array?.let { listings[peer] = providers(it) }
}

/** Reads a machine's providers again, for Settings' count. */
internal suspend fun Ctx.reloadProviders(peer: String) = reload(peer)

/** How many providers are ready on a machine, as last read; null before the first reading. */
internal fun readyProviders(peer: String): Int? = listings[peer]?.count { it.ready }

/** Opens a page in a Custom Tab tinted like the app, or the browser when there is none. */
fun Context.browse(url: String, tint: androidx.compose.ui.graphics.Color) = runCatching {
    CustomTabsIntent.Builder().setShowTitle(true).setShareState(CustomTabsIntent.SHARE_STATE_OFF)
        .setDefaultColorSchemeParams(CustomTabColorSchemeParams.Builder().setToolbarColor(tint.toArgb()).build()).build()
        .launchUrl(this, Uri.parse(url))
}.getOrElse { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url))) }

/**
 * Providers (接続) of a machine: the model new conversations start on, the accounts it signs in with
 * and what their plan windows have used (a tap makes one the one in use), then every provider, ready
 * first, a tap away from signing in or out.
 */
@Composable
fun ColumnScope.ProvidersScreen(c: Ctx, peer: String) {
    var query by remember { mutableStateOf("") }
    var switching by remember { mutableStateOf<Account?>(null) }
    var note by remember { mutableStateOf("") }
    val scope = rememberCoroutineScope()
    LaunchedEffect(peer) { c.reload(peer) }
    LaunchedEffect(peer) { c.readAccounts(peer) }
    LaunchedEffect(peer) { c.v.readDefault(peer) }
    val def = c.v.defaults[peer]?.takeIf { it.models.isNotEmpty() }
    val known = known(peer)
    val q = query.trim()
    val accounts = accountListings[peer].orEmpty().filter { q.isEmpty() || it.name.contains(q, true) || it.providerName.contains(q, true) }
    val shown = known.filter { q.isEmpty() || it.name.contains(q, true) || it.id.contains(q, true) }
    val device = if (peer == c.v.state.self) "this phone" else c.v.machine(peer)?.name ?: "that device"
    SettingsPage(c, Section.Providers.kanji, Section.Providers.word,
        sub = listOf(device, if (known.isEmpty()) "reading Orb's providers…" else "${known.count { it.ready }} ready · ${known.size} to choose from").joinToString(" · ")) {
        Field(query, "Anthropic, OpenAI, Groq…", Modifier.padding(top = 12.dp).fillMaxWidth()) { query = it }
        if (def != null) SetGroup("new conversations") {
            SetRow("Default model") {
                DropdownKey(listOf(def.model.substringAfter('/'), def.thinking).filter(String::isNotEmpty).joinToString(" · ")) { c.deck(def) }
            }
        }
        if (accounts.isNotEmpty()) SetGroup("accounts", note = note) {
            accounts.forEach { a ->
                AccountRow(a, switching == a) {
                    if (a.reconnects) return@AccountRow c.nav.go(Screen.Vendor(a.provider, peer))
                    switching = a
                    note = ""
                    scope.launch {
                        note = c.v.ask("account", "machine" to peer, "provider" to a.provider, "account" to a.id).error.orEmpty()
                        c.readAccounts(peer)
                        switching = null
                    }
                }
            }
        }
        @Composable fun section(name: String, rows: List<Provider>) {
            if (rows.isNotEmpty()) SetGroup(name) { rows.forEach { pr -> ProviderRow(pr) { c.nav.go(Screen.Vendor(pr.id, peer)) } } }
        }
        section("ready", shown.filter { it.ready })
        section("your subscription", shown.filter { !it.ready && it.methods.any(Method::account) })
        section("api key", shown.filter { !it.ready && it.methods.none(Method::account) })
    }
}

/** A provider: ready with what it holds and how many models, or how it signs in. */
@Composable
private fun ProviderRow(pr: Provider, open: () -> Unit) = SetRow(
    // Its group already says how it signs in; only one offering both says so.
    pr.name, if (pr.ready) pr.holds else if (pr.methods.map(Method::account).distinct().size > 1) "account or api key" else "", strong = pr.ready, onClick = open,
) {
    SetValue(when { pr.ready -> "${pr.models} model${if (pr.models == 1) "" else "s"}"; pr.methods.any(Method::account) -> "sign in ›"; else -> "add key ›" }, if (pr.ready) p.meta else p.faint)
}

/**
 * An account: its provider and plan, and each plan window's used share (amber from half). A tap makes
 * it the one its provider uses (the one in use too: sessions rotate across accounts, a tap pins them
 * back to it). A tap on one whose login was refused opens its sign-in.
 */
@Composable
private fun AccountRow(a: Account, busy: Boolean, use: () -> Unit) {
    val amber = p.amber
    val line = buildAnnotatedString {
        append(listOf(a.providerName.substringBefore(" ("), a.plan.replaceFirstChar(Char::uppercase)).filter(String::isNotEmpty).joinToString(" · "))
        a.drawn.forEachIndexed { i, w ->
            val used = (100 - w.left).roundToInt()
            append(if (i == 0) " · " else ", ")
            if (used >= 50) withStyle(SpanStyle(color = amber)) { append("${w.name} $used%") } else append("${w.name} $used%")
        }
        if (a.drawn.isNotEmpty()) append(" used")
        pauseWords(a, Clock.now()).ifEmpty { null }?.let { append(" · $it") }
    }
    SetRow(a.name, rich = line, strong = a.active, onClick = { if (!busy) use() }) {
        SetValue(when { busy -> "switching…"; a.reconnects -> "reconnect ›"; a.active -> "in use"; else -> "use ›" }, if (a.active) p.fg else p.faint)
    }
}

/** One provider: its sign-in methods exactly as /login offers them, the flow running, and what it unlocked. */
@Composable
fun ColumnScope.VendorScreen(c: Ctx, id: String, peer: String) {
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val tint = p.panel
    val pr = known(peer).firstOrNull { it.id == id } ?: Provider(id, id, emptyList(), 0, false, "", "", "")
    // The sign-in the view runs for this provider on this machine, if any.
    val flow = c.v.state.login?.takeIf { it.machine == peer && it.provider == id }
    var note by remember { mutableStateOf("") }
    LaunchedEffect(Unit) { if (known(peer).none { it.id == id }) c.reload(peer) }
    DisposableEffect(Unit) { onDispose { if (c.v.state.login?.state !in listOf(null, "done", "failed")) c.v.send("login.cancel") } }
    // Signed in: the listing says what it unlocked, and the browser in front gives way to the app.
    LaunchedEffect(flow?.state) {
        if (flow?.state == "done") {
            c.reload(peer); note = ""
            val app = context.applicationContext
            app.startActivity(Intent(app, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP))
        }
    }
    fun start(m: Method) { note = ""; c.v.send("login", "machine" to peer, "provider" to id, "auth" to m.auth) }
    Header(pr.name, sub = pr.methods.joinToString(" · ") { it.about }, back = c.nav::back)
    Column(Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(horizontal = Margin).animateContentSize(), verticalArrangement = Arrangement.spacedBy(18.dp)) {
        T(if (pr.ready) "Ready through ${pr.holds} · ${pr.models} model${if (pr.models == 1) "" else "s"}" else "Not signed in", size = Size.Ui, weight = Medium, color = if (pr.ready) p.fg else p.mute)
        val f = flow
        AnimatedContent(f?.state?.takeUnless { it == "failed" } ?: "", transitionSpec = { (fadeIn(tween(260)) + slideInVertically(tween(300)) { it / 6 }) togetherWith fadeOut(tween(160)) }, label = "flow") { state ->
            if (state.isEmpty() || f == null) Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                if (f?.state == "failed") T(f.detail.ifEmpty { "Sign-in failed" }, color = failInk())
                pr.methods.forEach { m -> MethodCard(m, pr.ready) { start(m) } }
                if (pr.ready) SignOut(c, peer, pr) { note = it; scope.launch { c.reload(peer) } }
            } else Flow(f, state, tint, remote = peer != c.v.state.self, c) { c.v.send("login.cancel") }
        }
        if (note.isNotEmpty()) T(note, color = p.mute)
        Spacer(Modifier.height(20.dp))
    }
}

@Composable
private fun MethodCard(m: Method, ready: Boolean, go: () -> Unit) = Column(
    Modifier.fillMaxWidth().clip(Card).background(p.raised).press(onClick = go).padding(18.dp),
) {
    T(if (m.account) "account" else "api key", label = true, color = p.meta)
    T(m.label, Modifier.padding(top = 6.dp), size = Size.Title, weight = Strong)
    T(m.about, Modifier.padding(top = 2.dp), size = Size.Ui, color = p.meta)
    Row(Modifier.padding(top = 14.dp)) { Btn(if (m.account) (if (ready) "sign in again" else "sign in") else (if (ready) "replace key" else "add key"), inverted = !ready, onClick = go) }
}

/** Removes the credential from Orb's store, as `orb logout` does; one configured elsewhere is changed there. */
@Composable
private fun SignOut(c: Ctx, peer: String, pr: Provider, done: (String) -> Unit) {
    val scope = rememberCoroutineScope()
    if (pr.status != "oauth" && pr.source != "stored") return T("Configured outside the app (${pr.source}); change it there.", size = Size.Secondary, color = p.meta)
    Row { Btn(if (pr.status == "oauth") "sign out" else "remove key") {
        scope.launch {
            val error = c.v.ask("logout", "machine" to peer, "provider" to pr.id).error
            done(error ?: if (pr.status == "oauth") "signed out of ${pr.name}" else "key removed")
        }
    } }
}

/** A sign-in in progress: a browser page, a device code, or a question, as the TUI shows them. */
@Composable
private fun Flow(f: Login, state: String, tint: androidx.compose.ui.graphics.Color, remote: Boolean, c: Ctx, close: () -> Unit) = Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
    val answer = { text: String -> c.v.send("login.answer", "text" to text) }
    val context = LocalContext.current
    when (state) {
        "starting" -> Row(verticalAlignment = Alignment.CenterVertically) { Dot(p.mute, pulse = true); Spacer(Modifier.width(10.dp)); T(f.detail.ifEmpty { "starting…" }, color = p.mute) }
        "browser" -> {
            LaunchedEffect(f.url) { f.url.takeIf { it.isNotEmpty() }?.let { context.browse(it, tint) } }
            T("Continue in the browser", size = Size.Title, weight = Strong)
            // A device signing in over Mitosis listens on its own localhost: the code or final URL comes back by paste.
            T(if (remote) "Finish on the page that opened, then paste the code it shows or the final redirect URL here." else "Finish on the page that opened. It redirects to Orb on this phone, which brings you back here.", color = p.mute)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) { Btn("open again", inverted = true) { f.url.takeIf { it.isNotEmpty() }?.let { context.browse(it, tint) } }; Btn("cancel", onClick = close) }
            f.prompt?.takeIf { it.kind == "manual_code" }?.let { pr ->
                var paste by remember { mutableStateOf(remote) }
                if (!paste) Box(Modifier.press { paste = true }) { T("signing in from another device? paste the code or redirect URL", size = Size.Secondary, color = p.meta) }
                else Answer(pr.message, pr.placeholder, secret = false) { answer(it) }
            }
        }
        "code" -> {
            val code = f.code
            // The code rides the clipboard to the page, which opens by itself.
            LaunchedEffect(code) { context.copy(code, "code copied"); f.url.takeIf { it.isNotEmpty() }?.let { context.browse(it, tint) } }
            T("enter this code", label = true, color = p.meta)
            Box(Modifier.press { context.copy(code, "code copied") }) { T(code, size = 34.sp, weight = Strong, mono = true) }
            T("It is on your clipboard. The page is " + f.url.removePrefix("https://"), size = Size.Secondary, color = p.mute)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) { Btn("open page", inverted = true) { f.url.takeIf { it.isNotEmpty() }?.let { context.browse(it, tint) } }; Btn("cancel", onClick = close) }
            if (f.detail.isNotEmpty()) T(f.detail, size = Size.Secondary, color = p.meta)
        }
        "asking" -> f.prompt?.let { pr ->
            if (pr.options.isNotEmpty()) {
                T(pr.message, color = p.mute)
                pr.options.forEachIndexed { i, (id, label) -> Btn(label, inverted = i == 0) { answer(id) } }
            } else Answer(pr.message, pr.placeholder, secret = pr.kind == "secret") { answer(it) }
            Btn("cancel", onClick = close)
        }
        "done" -> {
            T("Signed in", size = Size.Title, weight = Strong)
            T(if (remote) "That device holds the new credential; its sessions can use the models now." else "The core restarted with the new credential; its models are in the model deck.", color = p.mute)
            Btn("done", inverted = true, onClick = close)
        }
    }
}

@Composable
private fun Answer(question: String, hint: String, secret: Boolean, send: (String) -> Unit) = Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
    var text by remember(question) { mutableStateOf("") }
    var shown by remember { mutableStateOf(false) }
    T(question, size = Size.Ui, color = p.mute)
    Row(Modifier.fillMaxWidth().clip(Pane).background(p.recessed).padding(start = 14.dp, end = 6.dp, top = 6.dp, bottom = 6.dp), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.weight(1f)) {
            BasicTextField(text, { text = it }, Modifier.fillMaxWidth(), textStyle = mono(Size.Ui, p.fg), cursorBrush = SolidColor(p.amber), singleLine = true,
                visualTransformation = if (secret && !shown) PasswordVisualTransformation('·') else VisualTransformation.None,
                keyboardOptions = KeyboardOptions(keyboardType = if (secret) KeyboardType.Password else KeyboardType.Uri))
            if (text.isEmpty()) T(hint.ifEmpty { if (secret) "paste it here" else "" }, size = Size.Ui, color = p.meta, lines = 1)
        }
        if (secret) Box(Modifier.press { shown = !shown }.padding(horizontal = 8.dp)) { T(if (shown) "hide" else "show", size = Size.Label, color = p.meta) }
        Btn("save", inverted = true) { if (text.isNotBlank()) send(text.trim()) }
    }
    if (secret) T("Orb stores it in its own credential store on this phone, as /login does.", size = Size.Secondary, color = p.meta)
}
