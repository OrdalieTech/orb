package tech.ordalie.orb.ui

import androidx.compose.animation.*
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.*
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.*
import kotlin.math.roundToInt
import kotlinx.coroutines.launch
import tech.ordalie.orb.core.*

/**
 * The model selector (docs/DESIGN.md, "Model selector"), a short sheet one fill step up, flat:
 * typing filters at once (no search box, a `filter 11 models` hint; a keyboard types into it
 * straight away, a touch brings the phone's up); the models grouped by provider, each provider's
 * 5-hour window used at right (amber from half); a row per model by name, a tick on the
 * current one, `default` on the default one (a held row makes it the default), its score at right;
 * the older ones behind one line at the end; one row of reasoning keys; the account and
 * `providers ›` at the foot. With no conversation (Home, Settings) it chooses what new
 * conversations start on, on its machine.
 */
@Composable
fun AnimatedVisibilityScope.ModelSheet(session: Tab, c: Ctx, dismiss: () -> Unit) = Sheet(dismiss, Modifier.heightIn(max = LocalConfiguration.current.screenHeightDp.dp * 0.62f), key = "model") {
    var query by remember { mutableStateOf("") }
    var accountList by remember(session.peer) { mutableStateOf(emptyList<Account>()) }
    // Asked as it opens: a conversation elsewhere may have changed it.
    LaunchedEffect(session.peer) {
        c.v.readDefault(session.peer)
        accountList = accounts(c.v.ask("accounts", "machine" to session.peer).array)
    }
    val def = c.v.defaults[session.peer]
    val home = session.id.isEmpty()
    val s = if (home) def ?: session else session
    // Run past the sheet, which a pick closes.
    fun default(model: String, level: String = "") = c.rt.scope.launch { c.v.makeDefault(s.peer, model, level) }
    fun choose(id: String) { if (home) default(id) else c.v.send("model", "tab" to s.id, "name" to id); dismiss() }
    var unfolded by remember { mutableStateOf(false) }
    val shown = remember(s.models, query, unfolded, s.model, def?.model) { listedModels(s.models, query, unfolded, s.model, def?.model) }
    val groups = shown.groupBy { it.id.substringBefore('/') }
    val older = if (query.isBlank()) s.models.size - shown.size else 0
    val best = s.models.maxOfOrNull { it.score } ?: 0.0
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }

    Row(Modifier.fillMaxWidth().padding(start = 18.dp, end = 18.dp, top = 4.dp, bottom = 4.dp).heightIn(min = 32.dp), verticalAlignment = Alignment.CenterVertically) {
        T("›", Modifier.padding(end = 8.dp), size = 12.5.sp, color = p.faint, mono = true)
        BasicTextField(
            query, { query = it }, Modifier.weight(1f).focusRequester(focus).semantics { contentDescription = "filter models" },
            textStyle = mono(12.5.sp, p.fg), cursorBrush = SolidColor(p.fg), singleLine = true,
            keyboardOptions = KeyboardOptions(showKeyboardOnFocus = false, imeAction = ImeAction.Done, autoCorrectEnabled = false),
            decorationBox = { inner -> Box { if (query.isEmpty()) T("filter ${s.models.size} models", size = 12.5.sp, color = p.faint, mono = true, lines = 1); inner() } },
        )
    }
    LazyColumn(Modifier.weight(1f, fill = false).padding(horizontal = 8.dp)) {
        groups.forEach { (provider, models) ->
            item(key = "h:$provider") {
                Row(Modifier.fillMaxWidth().padding(start = 10.dp, end = 10.dp, top = 10.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                    T(shortProvider(provider), Modifier.weight(1f), size = Size.Secondary, color = p.meta, lines = 1)
                    fiveHour(accountList, provider)?.let { (name, used) -> T("$name $used%", size = Size.Caption, color = if (used >= 50) p.amber else p.faint, mono = true, lines = 1) }
                }
            }
            items(models, key = { "m:${it.id}" }) { m ->
                Row(
                    Modifier.fillMaxWidth().clip(Pane).press(onLong = { default(m.id) }) { choose(m.id) }.padding(horizontal = 10.dp, vertical = 12.dp),
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    T(m.name, Modifier.weight(1f), size = Size.Ui, color = p.fg, lines = 1)
                    if (m.id == def?.model) T("default", size = Size.Caption, color = p.faint, mono = true, lines = 1)
                    if (m.id == s.model) CheckIcon(p.fg, size = 13.dp)
                    if (m.score > 0) Column(Modifier.width(28.dp), horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        T("${m.score.roundToInt()}", size = Size.Caption, color = p.faint, mono = true, lines = 1)
                        Box(Modifier.fillMaxWidth().height(2.dp).background(p.track)) { Box(Modifier.fillMaxWidth((m.score / best).toFloat()).fillMaxHeight().background(p.fg)) }
                    }
                }
            }
        }
        if (shown.isEmpty()) item(key = "none") { T("no model matches “${query.trim()}”", Modifier.padding(horizontal = 10.dp, vertical = 14.dp), size = Size.Ui, color = p.meta) }
        if (older > 0 || shown.any { it.score > 0 }) item(key = "older") {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                if (older > 0) T("$older older model${if (older == 1) "" else "s"}", Modifier.clip(Pane).press { unfolded = true }.padding(horizontal = 10.dp, vertical = 12.dp), size = Size.Secondary, color = p.meta, lines = 1)
                Spacer(Modifier.weight(1f))
                if (best > 0) T("scores: Artificial Analysis", Modifier.padding(horizontal = 10.dp, vertical = 12.dp), size = Size.Caption, color = p.faint, lines = 1)
            }
        }
    }
    // Reasoning is what changes most often: it sits last, where the thumb already is.
    if (s.levels.isNotEmpty()) Row(Modifier.fillMaxWidth().padding(start = 18.dp, end = 18.dp, top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        T("reasoning", Modifier.padding(end = 12.dp), size = Size.Secondary, color = p.meta, lines = 1)
        Box(Modifier.weight(1f).horizontalScroll(rememberScrollState()), contentAlignment = Alignment.CenterEnd) {
            Segmented(s.levels, s.thinking) { level -> if (home) default(s.model, level) else c.v.send("thinking", "tab" to s.id, "name" to level) }
        }
    }
    val account = accountList.firstOrNull { it.provider == s.model.substringBefore('/') && it.active }?.name
    Row(Modifier.fillMaxWidth().padding(start = 18.dp, end = 8.dp, top = 6.dp, bottom = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        T(account ?: s.where.ifEmpty { "this phone" }, Modifier.weight(1f), size = Size.Caption, color = p.faint, mono = true, lines = 1)
        T("providers ›", Modifier.press { dismiss(); c.nav.go(Screen.Providers(s.peer)) }.padding(horizontal = 10.dp, vertical = 8.dp), size = Size.Caption, color = p.meta, mono = true, lines = 1)
    }
}

/** A provider's 5-hour window, as its account in use reads it: its name and the share used; null when unknown. */
internal fun fiveHour(accounts: List<Account>, provider: String): Pair<String, Int>? {
    val a = accounts.firstOrNull { it.provider == provider && it.active } ?: accounts.firstOrNull { it.provider == provider } ?: return null
    val w = a.windows.firstOrNull { it.span == 18_000_000L || it.name == "5h" } ?: a.windows.filter { it.span > 0 }.minByOrNull { it.span } ?: a.windows.firstOrNull() ?: return null
    return w.name to (100 - w.left).roundToInt().coerceIn(0, 100)
}

private fun shortProvider(provider: String): String = when (provider) {
    "openai-codex" -> "codex"
    "github-copilot" -> "copilot"
    "google-antigravity" -> "antigravity"
    else -> provider
}
