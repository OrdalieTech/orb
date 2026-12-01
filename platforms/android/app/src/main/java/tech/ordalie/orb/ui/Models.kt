package tech.ordalie.orb.ui

import androidx.compose.animation.*
import androidx.compose.animation.core.tween
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.*
import androidx.compose.ui.unit.*
import kotlin.math.roundToInt
import kotlinx.coroutines.launch
import tech.ordalie.orb.core.*

/**
 * The model sheet rises from the bottom: the model and its reasoning on top, every model below,
 * those in use first, then grouped by provider and narrowed by search. With no conversation (Home,
 * Providers) it chooses the default new conversations start on, on its machine.
 */
@Composable
fun AnimatedVisibilityScope.ModelSheet(session: Tab, c: Ctx, dismiss: () -> Unit) = Sheet(dismiss, Modifier.heightIn(max = LocalConfiguration.current.screenHeightDp.dp * 0.8f)) {
    var query by remember { mutableStateOf("") }
    var providerFilter by remember(session.peer) { mutableStateOf("") }
    var accountList by remember(session.peer) { mutableStateOf(emptyList<Account>()) }
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(Unit) { keyboard?.hide() }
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
    val providers = remember(s.models) { s.models.map { it.substringBefore('/') }.filter(String::isNotEmpty).distinct() }
    val scopedModels = remember(s.models, providerFilter) {
        if (providerFilter.isEmpty()) s.models else s.models.filter { it.substringBefore('/') == providerFilter }
    }
    val searching = query.isNotBlank()
    val ranked = remember(scopedModels, query) { if (searching) fuzzyFilterModels(scopedModels, query) else emptyList() }
    val groups = if (providerFilter.isEmpty()) scopedModels.groupBy { it.substringBefore('/') }
    else mapOf(providerFilter to scopedModels)
    Row(
        Modifier.fillMaxWidth().padding(start = Margin, end = Margin, top = 8.dp, bottom = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Where(c.v.hue(s.peer), size = 7.dp)
        T(s.model.substringAfter('/').ifEmpty { "none" }, Modifier.weight(1f), size = 16.sp, weight = Strong, lines = 1)
        if (!home && def != null && s.model.isNotEmpty() && s.model != def.model) {
            T("make default", Modifier.press { default(s.model, s.thinking) }.padding(horizontal = 4.dp, vertical = 4.dp), size = 12.sp, weight = Medium, color = p.mute, lines = 1)
        }
        T("providers ›", Modifier.press { dismiss(); c.nav.go(Screen.Providers(s.peer)) }.padding(start = 4.dp, top = 4.dp, bottom = 4.dp), size = 12.sp, weight = Medium, color = p.mute, lines = 1)
    }
    Box(
        Modifier.fillMaxWidth().padding(horizontal = Margin, vertical = 6.dp)
            .clip(Soft).background(p.recessed).border(1.dp, p.rule, Soft)
            .padding(horizontal = 12.dp, vertical = 9.dp),
    ) {
        BasicTextField(
            query,
            { query = it },
            Modifier.fillMaxWidth(),
            textStyle = type(15.sp, p.fg),
            cursorBrush = SolidColor(p.fg),
            singleLine = true,
        )
        if (query.isEmpty()) T("Search…", size = 15.sp, color = p.meta, lines = 1)
    }
    if (providers.isNotEmpty()) {
        Row(
            Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(start = Margin, end = Margin, bottom = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            ProviderChip("all", selected = providerFilter.isEmpty()) { providerFilter = "" }
            providers.forEach { prov ->
                val activeAcct = accountList.firstOrNull { it.provider == prov && it.active } ?: accountList.firstOrNull { it.provider == prov }
                val tightest = activeAcct?.windows?.minByOrNull { it.left }
                val quota = tightest?.let { " ${it.left.roundToInt()}%" }.orEmpty()
                val warn = tightest != null && tightest.left < 15
                ProviderChip(shortProvider(prov) + quota, selected = providerFilter == prov, warn = warn) {
                    providerFilter = if (providerFilter == prov) "" else prov
                }
            }
        }
    }
    LazyColumn(Modifier.weight(1f, fill = false)) {
        if (searching) {
            if (ranked.isEmpty()) {
                item(key = "empty") {
                    T("no matching models", Modifier.padding(horizontal = Margin, vertical = 16.dp), size = 14.sp, color = p.meta)
                }
            } else {
                item(key = "h:matches") {
                    T("matches · ${ranked.size}", Modifier.padding(start = Margin, top = 12.dp, bottom = 2.dp), label = true, color = p.meta)
                }
                items(ranked, key = { "q:$it" }) { id ->
                    val on = id == s.model
                    val provider = id.substringBefore('/', "")
                    Row(Modifier.fillMaxWidth().press {
                        if (home) default(id) else c.v.send("model", "tab" to s.id, "name" to id)
                        dismiss()
                    }.padding(horizontal = Margin, vertical = 11.dp), verticalAlignment = Alignment.CenterVertically) {
                        T(id.substringAfter('/'), Modifier.weight(1f), size = 16.sp, weight = if (on) Strong else Regular, lines = 1)
                        if (provider.isNotEmpty()) T(provider, Modifier.padding(start = 10.dp), size = 12.sp, color = p.meta, lines = 1)
                        if (id == def?.model) T("default", Modifier.padding(start = 10.dp, end = 6.dp), label = true, color = p.meta)
                        else if (!home) T("set default", Modifier.press {
                            default(id)
                            android.widget.Toast.makeText(c.context, "default model set", android.widget.Toast.LENGTH_SHORT).show()
                        }.padding(start = 10.dp, end = 6.dp, top = 2.dp, bottom = 2.dp), label = true, color = p.meta)
                        if (on) { Spacer(Modifier.width(6.dp)); Dot(p.fg) }
                    }
                }
            }
        } else {
            groups.filterValues { it.isNotEmpty() }.forEach { (group, ids) ->
                item(key = "h:$group") { T("$group · ${ids.size}", Modifier.padding(start = Margin, top = 12.dp, bottom = 2.dp), label = true, color = p.meta) }
                items(ids, key = { "$group:$it" }) { id ->
                    val on = id == s.model
                    Row(Modifier.fillMaxWidth().press {
                        if (home) default(id) else c.v.send("model", "tab" to s.id, "name" to id)
                        dismiss()
                    }.padding(horizontal = Margin, vertical = 11.dp), verticalAlignment = Alignment.CenterVertically) {
                        T(id.substringAfter('/'), Modifier.weight(1f), size = 16.sp, weight = if (on) Strong else Regular, lines = 1)
                        if (id == def?.model) T("default", Modifier.padding(start = 10.dp, end = 10.dp), label = true, color = p.meta)
                        else if (!home) T("set default", Modifier.press {
                            default(id)
                            android.widget.Toast.makeText(c.context, "default model set", android.widget.Toast.LENGTH_SHORT).show()
                        }.padding(start = 10.dp, end = 10.dp, top = 2.dp, bottom = 2.dp), label = true, color = p.meta)
                        if (on) Dot(p.fg)
                    }
                }
            }
        }
        item(key = "add") {
            Row(Modifier.fillMaxWidth().press { dismiss(); c.nav.go(Screen.Providers(s.peer)) }.padding(horizontal = Margin, vertical = 16.dp)) { T("+ connect a provider", weight = Medium, color = p.mute) }
        }
    }
    val accountProvider = providerFilter.ifEmpty { s.model.substringBefore('/') }
    Accounts(s, c, accountProvider, accountList) {
        accountList = accounts(c.v.ask("accounts", "machine" to s.peer).array)
    }
    // Reasoning is what changes most often: it sits last, where the thumb already is.
    if (s.levels.isNotEmpty()) { Rule(); Reasoning(s.levels, s.thinking) { if (home) default(s.model, it) else c.v.send("thinking", "tab" to s.id, "name" to it) } }
}

@Composable
private fun ProviderChip(label: String, selected: Boolean, warn: Boolean = false, onClick: () -> Unit) =
    Box(
        Modifier.clip(Pane).background(if (selected) p.raised else Color.Transparent)
            .border(1.dp, if (selected) p.fg else p.rule, Pane).press(onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 5.dp),
    ) {
        T(label, size = 12.sp, weight = if (selected) Strong else Medium, color = when {
            warn -> Ink.Rupture
            selected -> p.fg
            else -> p.mute
        }, lines = 1)
    }

private fun shortProvider(provider: String): String = when (provider) {
    "openai-codex" -> "codex"
    "github-copilot" -> "copilot"
    "google-antigravity" -> "antigravity"
    else -> provider
}

/**
 * The accounts the model's provider has on the machine the session runs on, as that machine lists
 * them (its own, not this phone's): the one in use marked, the others a tap away with what their
 * plans have left.
 */
@Composable
private fun Accounts(session: Tab, c: Ctx, provider: String, list: List<Account>, onRefresh: suspend () -> Unit) {
    val scope = rememberCoroutineScope()
    var note by remember(provider) { mutableStateOf("") }
    val mine = list.filter { it.provider == provider }
    if (mine.isEmpty()) return
    Rule()
    Column(Modifier.padding(start = Margin, end = Margin, top = 12.dp, bottom = 4.dp)) {
        T("account · $provider · ${session.where}", label = true, color = p.meta)
        mine.forEach { a ->
            // The account in use stays tappable: sessions rotate across accounts, a tap pins them back to it.
            Row(Modifier.fillMaxWidth().press {
                scope.launch {
                    note = c.v.ask("account", "machine" to session.peer, "provider" to a.provider, "account" to a.id).error.orEmpty()
                    onRefresh()
                }
            }.padding(vertical = 10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Dot(if (a.active) p.fg else p.rule)
                T(a.name, Modifier.weight(1f), size = 15.sp, weight = if (a.active) Strong else Regular, lines = 1)
                a.windows.minByOrNull { it.left }?.let { w ->
                    T("${w.name} ${w.left.roundToInt()}% left", size = 13.sp, color = if (w.left < 15) Ink.Rupture else p.meta, lines = 1)
                }
            }
        }
        if (note.isNotEmpty()) T(note, size = 13.sp, color = Ink.Rupture)
    }
}

/** Reasoning as a Teenage Engineering machined step track: flush keycaps in a recessed housing. */
@Composable
private fun Reasoning(levels: List<String>, level: String, pick: (String) -> Unit) = Column(Modifier.padding(start = Margin, end = Margin, top = 12.dp, bottom = 16.dp)) {
    T("reasoning", label = true, color = p.meta)
    Row(
        Modifier.padding(top = 6.dp).fillMaxWidth()
            .clip(RoundedCornerShape(6.dp)).background(p.recessed)
            .border(1.dp, p.rule, RoundedCornerShape(6.dp)).padding(2.dp),
    ) {
        levels.forEach { l ->
            val on = l == level
            val fill by animateColorAsState(if (on) p.fg else Color.Transparent, tween(160), label = "level")
            Box(
                Modifier.weight(1f).clip(RoundedCornerShape(4.dp)).background(fill).press { pick(l) }.padding(vertical = 8.dp),
                contentAlignment = Alignment.Center,
            ) {
                T(l.replace("minimal", "min").replace("medium", "med"), size = 12.sp, weight = if (on) Strong else Medium, color = if (on) p.bg else p.mute, lines = 1)
            }
        }
    }
}
