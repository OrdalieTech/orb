package tech.ordalie.orb.ui

import android.content.res.Configuration
import android.graphics.Shader
import android.os.Build
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.dropShadow
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.asComposeRenderEffect
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.shadow.Shadow
import androidx.compose.ui.input.key.*
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.*
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import tech.ordalie.orb.core.Entry
import tech.ordalie.orb.core.named

private val WORD = Regex("[^\\p{L}\\p{N}]+")

/**
 * How well a conversation matches [q] (trimmed, lowercase): 0 its title starts with it, 1 a word of
 * its title does, 2 its title holds it, 3 its folder, device or preview line does; null, no match.
 */
fun matchRank(e: Entry, q: String): Int? {
    val title = named(e.title).lowercase()
    return when {
        title.startsWith(q) -> 0
        title.split(WORD).any { it.startsWith(q) } -> 1
        title.contains(q) -> 2
        listOfNotNull(e.folder, e.where.ifEmpty { "This phone" }, e.detail, e.from?.who).any { it.lowercase().contains(q) } -> 3
        else -> null
    }
}

/** What a search lists for [query]: every conversation in the view's order while empty, else those that match, best first, the view's order among equals. */
fun searchConversations(entries: List<Entry>, query: String): List<Entry> {
    val q = query.trim().lowercase()
    if (q.isEmpty()) return entries
    return entries.mapNotNull { e -> matchRank(e, q)?.let { e to it } }.sortedBy { it.second }.map { it.first }
}

/** Where row [at] of [list] sits among its date labels, as [dated] lays them out. */
private fun datedIndex(list: List<Entry>, at: Int, now: Long): Int {
    var labels = 0
    var last = ""
    for (i in 0..at) {
        val g = group(list[i].modified, list[i].working, now)
        if (g != last) { labels++; last = g }
    }
    return at + labels
}

/**
 * Search (検索): the field on top with no box (Orb Sans 15, `Search conversations`, `esc` at the
 * right when a keyboard is attached), then the list. Empty, it lists `New conversation` first, then
 * every conversation under Home's date labels in the view's order; typing filters at once on the
 * title, folder, device and preview line, best matches first. Home holds a month, so typing also
 * asks the view (150 ms after the last key) for matches among every conversation, and those Home
 * does not list follow under an `Older` label. Rows are Home's two lines. With a keyboard, ↑↓ move
 * the picked row, ⏎ opens it and esc closes. [page] adds the back chevron of a pushed page;
 * [close] leaves.
 */
@Composable
fun Search(c: Ctx, close: () -> Unit, modifier: Modifier = Modifier, page: Boolean) = Column(modifier) {
    var query by rememberSaveable { mutableStateOf("") }
    val focus = remember { FocusRequester() }
    val ime = LocalSoftwareKeyboardController.current
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() }; ime?.show() }
    val keys = LocalConfiguration.current.keyboard == Configuration.KEYBOARD_QWERTY
    val now by rememberNow(1000)
    val found = searchConversations(c.v.home.entries, query)
    val empty = query.isBlank()
    val lead = if (empty) 1 else 0
    // What the view finds among every conversation; those Home does not hold list under Older.
    var remote by remember { mutableStateOf(emptyList<Entry>()) }
    LaunchedEffect(query) {
        val q = query.trim()
        if (q.isEmpty()) { remote = emptyList(); return@LaunchedEffect }
        delay(150)
        remote = runCatching { c.v.search(q) }.getOrDefault(emptyList())
    }
    val held = c.v.home.entries.mapTo(HashSet()) { it.key }
    val older = if (empty) emptyList() else remote.filter { it.key !in held }
    val rows = found + older
    var picked by remember(query) { mutableIntStateOf(0) }
    val list = rememberLazyListState()
    val scope = rememberCoroutineScope()
    fun start() { close(); c.nav.go(Screen.New) }
    fun open(i: Int) {
        if (empty && i == 0) start() else rows.getOrNull(i - lead)?.let { close(); c.open(it.key) }
    }
    fun pick(i: Int) {
        picked = i.coerceIn(0, (rows.size + lead - 1).coerceAtLeast(0))
        val row = picked - lead
        scope.launch { list.animateScrollToItem(if (row < 0) 0 else if (empty) lead + datedIndex(found, row, now) else if (row < found.size) row else row + 1) }
    }
    Row(Modifier.fillMaxWidth().height(56.dp).padding(start = if (page) 4.dp else 20.dp, end = 18.dp), verticalAlignment = Alignment.CenterVertically) {
        if (page) IconButton("back", onClick = close) { BackIcon(p.fg, size = 18.dp) }
        Box(Modifier.weight(1f).padding(start = if (page) 6.dp else 0.dp), contentAlignment = Alignment.CenterStart) {
            BasicTextField(
                query, { query = it },
                Modifier.fillMaxWidth().focusRequester(focus).semantics { contentDescription = "search conversations" }.onPreviewKeyEvent { e ->
                    if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                    when (e.key) {
                        Key.DirectionDown -> pick(picked + 1)
                        Key.DirectionUp -> pick(picked - 1)
                        Key.Enter, Key.NumPadEnter -> open(picked)
                        else -> return@onPreviewKeyEvent false
                    }
                    true
                },
                textStyle = type(15.sp, p.fg), cursorBrush = SolidColor(p.amber), singleLine = true,
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search), keyboardActions = KeyboardActions(onSearch = { open(picked) }),
            )
            if (query.isEmpty()) T("Search conversations", size = 15.sp, color = p.faint, lines = 1)
        }
        if (keys) T("esc", size = Size.Caption, color = p.faint, lines = 1, mono = true)
    }
    LazyColumn(Modifier.weight(1f, fill = false).fillMaxWidth(), state = list, contentPadding = PaddingValues(bottom = 8.dp)) {
        if (empty) item(key = "new") { NewRow(keys, picked == 0 && keys) { start() } }
        val at = rows.withIndex().associate { it.value.key to it.index + lead }
        if (empty) dated(found, now) { e -> ActivityRow(e, now, Modifier.padding(horizontal = 8.dp, vertical = 1.dp), selected = keys && picked == at[e.key], onLong = { c.threadMenu(e) }) { open(at.getValue(e.key)) } }
        else items(found, key = { it.key }) { e -> ActivityRow(e, now, Modifier.padding(horizontal = 8.dp, vertical = 1.dp), selected = keys && picked == at[e.key], onLong = { c.threadMenu(e) }) { open(at.getValue(e.key)) } }
        if (older.isNotEmpty()) {
            item(key = "older") { T("Older", Modifier.padding(start = 18.dp, top = 14.dp, bottom = 4.dp), size = Size.Caption, color = p.faint, lines = 1) }
            items(older, key = { "older:" + it.key }) { e -> ActivityRow(e, now, Modifier.padding(horizontal = 8.dp, vertical = 1.dp), selected = keys && picked == at[e.key], onLong = { c.threadMenu(e) }) { open(at.getValue(e.key)) } }
        }
        if (!empty && rows.isEmpty()) item(key = "none") {
            T("Nothing matches ${query.trim()}", Modifier.padding(horizontal = 18.dp, vertical = 14.dp), size = Size.Secondary, color = p.meta)
        }
    }
}

/** `New conversation`, the search's first row while it is empty, with its `⌘N` when a keyboard is attached. */
@Composable
private fun NewRow(keys: Boolean, picked: Boolean, start: () -> Unit) = Row(
    Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 1.dp).clip(Pane).background(if (picked) (if (p.dark) p.recessed else p.sunk) else Color.Transparent).press(onClick = start)
        .padding(horizontal = 10.dp, vertical = 12.dp),
    verticalAlignment = Alignment.CenterVertically,
) {
    T("New conversation", Modifier.weight(1f), size = Size.Item, lines = 1)
    if (keys) Key("⌘N")
}

/** What lies behind an open window: blurred 10 and desaturated to 85% (Android 12 and later). */
fun Modifier.veiled(on: Boolean) = graphicsLayer {
    renderEffect = if (on && Build.VERSION.SDK_INT >= 31) {
        val r = 10.dp.toPx()
        android.graphics.RenderEffect.createChainEffect(
            android.graphics.RenderEffect.createColorFilterEffect(android.graphics.ColorMatrixColorFilter(android.graphics.ColorMatrix().apply { setSaturation(0.85f) })),
            android.graphics.RenderEffect.createBlurEffect(r, r, Shader.TileMode.DECAL),
        ).asComposeRenderEffect()
    } else null
}

/**
 * Search as a window, as ⌘K opens it on a wide screen: 640 wide and at most 560 high, centred a fifth
 * down, over the veil (lightened in light, darkened in dark; [veiled] blurs what is behind). Its fill
 * is the windows' own, with a hairline edge and the two-layer window shadow. A tap on the veil closes it.
 */
@Composable
fun SearchWindow(c: Ctx, close: () -> Unit) = BoxWithConstraints(Modifier.fillMaxSize()) {
    val dark = p.dark
    Box(Modifier.fillMaxSize().background(if (dark) Color.Black.copy(alpha = 0.4f) else Color(0xFFE7E7E5).copy(alpha = 0.35f)).pointerInput(Unit) { detectTapGestures { close() } })
    Search(
        c, close,
        Modifier.align(Alignment.TopCenter).padding(top = maxHeight / 5).width(minOf(640.dp, maxWidth - 32.dp)).heightIn(max = 560.dp)
            .dropShadow(Bubble, Shadow(radius = 6.dp, color = Color.Black, offset = DpOffset(0.dp, 2.dp), alpha = if (dark) 0.4f else 0.06f))
            .dropShadow(Bubble, Shadow(radius = 50.dp, color = Color.Black, offset = DpOffset(0.dp, 18.dp), alpha = if (dark) 0.6f else 0.16f))
            .clip(Bubble).background(if (dark) Color(0xFF1C1D1B) else Color(0xFFEDEDEB))
            .border(1.dp, if (dark) Color.White.copy(alpha = 0.08f) else Color.Black.copy(alpha = 0.09f), Bubble)
            // Taps inside the window stay in it.
            .pointerInput(Unit) { detectTapGestures {} },
        page = false,
    )
}
