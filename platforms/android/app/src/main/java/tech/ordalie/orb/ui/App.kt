@file:OptIn(androidx.compose.animation.ExperimentalSharedTransitionApi::class)

package tech.ordalie.orb.ui

import android.view.KeyEvent
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.compose.animation.*
import androidx.compose.animation.core.*
import androidx.compose.foundation.*
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectDragGesturesAfterLongPress
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.pager.*
import androidx.compose.foundation.text.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.snapshots.SnapshotStateList
import androidx.compose.ui.*
import androidx.compose.ui.focus.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.graphics.*
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.*
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.*
import androidx.compose.ui.unit.*
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import kotlin.math.abs
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import tech.ordalie.orb.Runtime
import tech.ordalie.orb.core.Release
import tech.ordalie.orb.core.Tab
import tech.ordalie.orb.core.named

sealed interface Screen {
    /** Home and the open conversations, side by side ([Nav.pager]). */
    data object Home : Screen
    data object Mitosis : Screen
    data object Invite : Screen
    data class Join(val text: String = "") : Screen
    /** The providers of a machine on Mitosis, this phone included. */
    data class Providers(val peer: String) : Screen
    data class Vendor(val id: String, val peer: String) : Screen
    data class Plugins(val peer: String) : Screen
    data class Mcp(val peer: String = "") : Screen
    data class Device(val peer: String) : Screen
    data class Folder(val peer: String, val cwd: String) : Screen
    data class Files(val peer: String, val path: String = "") : Screen
    data class File(val peer: String, val path: String) : Screen
    /** The terminal where [on] runs: this phone's Linux, or its machine over Mitosis. */
    data class Terminal(val on: Tab? = null) : Screen
}

class Nav(private val rt: Runtime, private val scope: CoroutineScope) {
    val stack = mutableStateListOf<Screen>(Screen.Home)
    var forward by mutableStateOf(true) // which way the last move went, so screens slide the right way
    /** Home is the first page, then a page per open conversation, in tab order: a swipe moves between them. */
    val pager = PagerState { 1 + rt.view.state.tabs.size }
    /** The conversation on screen, or the one a swipe is nearest; null on Home. */
    val open: Tab? get() = rt.view.state.tabs.getOrNull(pager.currentPage - 1)
    /** A message the view refused, for the prompt box it came from to take back: its tab ("" for Home) and text. */
    var unsent by mutableStateOf<Pair<String, String>?>(null)
    /** Where Home's next message starts a conversation: a machine and a folder; null, this phone. */
    var target by mutableStateOf<Pair<String, String>?>(null)
    /** Home's prompt box takes the keyboard when it next shows (the overview's new-session card). */
    var compose by mutableStateOf(false)
    /** Whether the active prompt box currently holds keyboard focus. */
    var promptFocused by mutableStateOf(false)
    /** Printable text typed on a hardware keyboard while unfocused, forwarded into the active prompt box. */
    var typed by mutableStateOf("")
    /** The page on screen was opened from the overview, which Back returns to. */
    var fromOverview by mutableStateOf(false)
    /** The conversation just closed, by name, and what opens it again, while its undo shows. */
    var closed by mutableStateOf<Pair<String, () -> Unit>?>(null)
    /** What opens each conversation closed again, newest last, for ⌘⇧T. */
    val reopen = mutableListOf<() -> Unit>()
    fun go(s: Screen) { forward = true; stack += s }
    fun back() { if (stack.size > 1) { forward = false; stack.removeAt(stack.lastIndex) } }
    fun home() = show(null)
    /** Slides to a conversation by its tab id, Home for null, closing any screen above them; a tab
     *  just opened slides in once the view lists it. */
    fun show(tab: String?) {
        forward = false
        fromOverview = false
        while (stack.size > 1) stack.removeAt(stack.lastIndex)
        scope.launch {
            val page = if (tab == null) 0 else withTimeoutOrNull(5000) { snapshotFlow { rt.view.state.tabs.indexOfFirst { it.id == tab } }.first { it >= 0 } }?.plus(1) ?: return@launch
            // A page just added is laid out a frame later; scrolled to before, the pager stops short of it.
            withFrameNanos {}
            pager.animateScrollToPage(page)
            if (pager.currentPage != page) pager.scrollToPage(page)
        }
    }
}

/** A name to change, rising from the bottom with the current one ready to edit. */
class Rename(val title: String, val apply: (String) -> Unit)

/** A choice list rising from the bottom — places, menus, confirmations all use it. */
class Picker(val title: String, val options: List<String>, val selected: String = "", val hues: List<Int?> = emptyList(), val pick: (String) -> Unit)

@Composable
fun App(rt: Runtime, cites: SnapshotStateList<String>, onCite: () -> Unit, shared: MutableState<String?>, shortcuts: ((KeyEvent) -> Boolean) -> Unit) {
    val scope = rememberCoroutineScope()
    val nav = remember { Nav(rt, scope) }
    var picker by remember { mutableStateOf<Picker?>(null) }
    var menu by remember { mutableStateOf(false) }
    var deck by remember { mutableStateOf<Tab?>(null) } // the model sheet's conversation, or with no id a machine's default
    var renaming by remember { mutableStateOf<Rename?>(null) }
    var viewing by remember { mutableStateOf<ImageGallery?>(null) }
    var overview by rememberSaveable { mutableStateOf(false) } // every conversation at once, in place of the deck
    val kept = rememberSaveableStateHolder() // the deck's pages and drafts, while the overview or another screen shows
    var zoom by rememberSaveable { mutableFloatStateOf(1f) } // ⌘= and ⌘-, as a browser's
    var full by rememberSaveable { mutableStateOf(false) } // ⌃⌘F hides the system bars
    val activity = LocalContext.current as ComponentActivity
    LaunchedEffect(full) {
        WindowCompat.getInsetsController(activity.window, activity.window.decorView).run {
            systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
            if (full) hide(WindowInsetsCompat.Type.systemBars()) else show(WindowInsetsCompat.Type.systemBars())
        }
    }
    // Shared text is either a Mitosis invitation or something to cite.
    LaunchedEffect(shared.value) {
        val text = shared.value ?: return@LaunchedEffect
        shared.value = null
        if (isInvitation(text)) nav.go(Screen.Join(text))
        else java.io.File(rt.orb.cwd, "cites/shared-${System.currentTimeMillis() / 1000}.txt").apply { parentFile?.mkdirs(); writeText(text); cites += "cites/$name" }
    }
    BackHandler(nav.stack.size > 1 || nav.pager.currentPage > 0 || picker != null || menu || deck != null || renaming != null || viewing != null || overview) {
        if (viewing != null) viewing = null else if (renaming != null) renaming = null else if (picker != null) picker = null else if (menu) menu = false else if (deck != null) deck = null
        else if (nav.stack.size > 1) nav.back() else if (overview) overview = false else if (nav.fromOverview) overview = true else nav.home()
    }
    // A notification asked for a conversation: show its tab.
    LaunchedEffect(rt.show) { rt.show?.let { nav.show(it); rt.show = null } }
    // What a new conversation starts on, before one runs: the active target machine's models and
    // default, read again once the target changes, the sheet closes, a screen gives way, or another
    // page shows (a conversation's model change becomes the default).
    val topFolderPeer = (nav.stack.lastOrNull() as? Screen.Folder)?.peer
    val targetPeer = topFolderPeer ?: nav.target?.first?.takeIf { it.isNotEmpty() } ?: rt.view.state.self
    LaunchedEffect(rt.view.state.up, deck == null, targetPeer) {
        if (rt.view.state.up && deck == null && targetPeer.isNotEmpty()) rt.view.readDefault(targetPeer)
    }
    val fresh = rt.view.defaults[targetPeer] ?: rt.view.defaults[rt.view.state.self]
    val ctx = Ctx(rt, nav, cites, onCite, LocalContext.current, fresh, { deck = it }, { renaming = it }, { picker = it }) { viewing = it }
    // A keyboard's shortcuts, the desktop's: Ctrl or Meta is ⌘ (⌃⌘ is both; Android keeps most Meta
    // letters for itself). In the terminal Ctrl and Esc are the shell's (^W, ^D, vim), so ⌘ is
    // Ctrl+Shift there, as in a Linux terminal.
    SideEffect {
        shortcuts { e ->
            val top = nav.stack.last()
            val shell = top is Screen.Terminal
            val cmd = e.isMetaPressed || e.isCtrlPressed && (!shell || e.isShiftPressed)
            val shift = e.isShiftPressed && !(shell && !e.isMetaPressed)
            if (e.keyCode == KeyEvent.KEYCODE_ESCAPE && !shell) {
                // Back, but never out of the app, as Android's own Esc does on Home.
                if (e.action == KeyEvent.ACTION_DOWN && activity.onBackPressedDispatcher.hasEnabledCallbacks()) activity.onBackPressedDispatcher.onBackPressed()
                return@shortcuts true
            }
            // F11 too, since Android takes ⌃⌘F before the app sees it.
            if (e.keyCode == KeyEvent.KEYCODE_F11) { if (e.action == KeyEvent.ACTION_DOWN) full = !full; return@shortcuts true }
            val tabs = rt.view.state.tabs
            // What a shortcut opens takes the place of any sheet up.
            fun calm() { picker = null; menu = false; deck = null; renaming = null; viewing = null }
            fun show(tab: String?) { calm(); overview = false; nav.show(tab) }
            fun step(by: Int) {
                val nextPage = stepPageIndex(nav.pager.currentPage, by, tabs.size)
                show(tabs.getOrNull(nextPage - 1)?.id)
            }
            val inDeck = top is Screen.Home && !overview && picker == null && !menu && deck == null && renaming == null && viewing == null && nav.open?.ask == null
            if (e.action == KeyEvent.ACTION_DOWN && !cmd && !e.isAltPressed && inDeck && !nav.promptFocused) {
                // Shift+Left / Shift+Right switch tabs when not focused in a text field.
                if (e.isShiftPressed && (e.keyCode == KeyEvent.KEYCODE_DPAD_LEFT || e.keyCode == KeyEvent.KEYCODE_DPAD_RIGHT)) {
                    step(if (e.keyCode == KeyEvent.KEYCODE_DPAD_RIGHT) 1 else -1)
                    return@shortcuts true
                }
                // Type-to-focus: printable text on a hardware keyboard focuses the active prompt box.
                val ch = e.unicodeChar
                if (ch != 0 && !Character.isISOControl(ch) && ch != ' '.code) {
                    nav.typed += ch.toChar()
                    nav.compose = true
                    return@shortcuts true
                }
            }
            if (!cmd || e.action != KeyEvent.ACTION_DOWN) return@shortcuts false
            when (e.keyCode) {
                KeyEvent.KEYCODE_T -> if (!shift) { show(null); nav.compose = true } else nav.reopen.removeLastOrNull()?.let { if (nav.closed?.second == it) nav.closed = null; calm(); overview = false; it() }
                KeyEvent.KEYCODE_W -> { calm(); if (top !is Screen.Home) nav.back() else nav.open?.let(ctx::close) }
                in KeyEvent.KEYCODE_1..KeyEvent.KEYCODE_8 -> tabs.getOrNull(e.keyCode - KeyEvent.KEYCODE_1)?.let { show(it.id) }
                KeyEvent.KEYCODE_9 -> tabs.lastOrNull()?.let { show(it.id) }
                KeyEvent.KEYCODE_TAB -> step(if (shift) -1 else 1)
                KeyEvent.KEYCODE_RIGHT_BRACKET, KeyEvent.KEYCODE_LEFT_BRACKET -> if (shift) step(if (e.keyCode == KeyEvent.KEYCODE_RIGHT_BRACKET) 1 else -1) else return@shortcuts false
                KeyEvent.KEYCODE_EQUALS, KeyEvent.KEYCODE_PLUS, KeyEvent.KEYCODE_NUMPAD_ADD -> zoom = (zoom * 1.1f).coerceAtMost(2f)
                KeyEvent.KEYCODE_MINUS, KeyEvent.KEYCODE_NUMPAD_SUBTRACT -> zoom = (zoom / 1.1f).coerceAtLeast(0.5f)
                KeyEvent.KEYCODE_0 -> zoom = 1f
                KeyEvent.KEYCODE_F -> if (e.isMetaPressed && e.isCtrlPressed) full = !full else return@shortcuts false
                // Go to: Home, the conversations open, then the threads that are not.
                KeyEvent.KEYCODE_K, KeyEvent.KEYCODE_P -> {
                    val to = listOf<Pair<String, () -> Unit>>("home" to { show(null) }) + tabs.map { t -> t.name to { show(t.id) } } +
                        rt.view.home.entries.filterNot { it.open }.map { en -> named(en.title) to { overview = false; ctx.open(en.key); Unit } }
                    calm()
                    picker = Picker("go to", to.map { it.first }, nav.open?.name ?: "home") { name -> to.first { it.first == name }.second() }
                }
                KeyEvent.KEYCODE_L -> { show(nav.open?.id); nav.compose = true }
                KeyEvent.KEYCODE_COMMA -> { calm(); menu = true }
                KeyEvent.KEYCODE_M -> { calm(); ctx.chooseModel(nav.open) }
                KeyEvent.KEYCODE_J -> { calm(); if (shell) nav.back() else nav.go(Screen.Terminal(nav.open)) }
                KeyEvent.KEYCODE_PERIOD -> nav.open?.takeIf { it.busy || it.acting }?.let { rt.view.send("abort", "tab" to it.id) }
                else -> return@shortcuts false
            }
            true
        }
    }
    // The view follows the settled conversation at full pace, and all of them in the overview.
    // Keep the active tab subscribed while briefly viewing Terminal or Files so Back is instant.
    LaunchedEffect(nav) {
        snapshotFlow {
            val top = nav.stack.last()
            val settled = rt.view.state.tabs.getOrNull(nav.pager.settledPage - 1)?.id
            when {
                top is Screen.Home && overview -> rt.view.state.tabs.map { it.id }
                top is Screen.Home || top is Screen.Terminal || top is Screen.Files -> listOfNotNull(settled)
                else -> emptyList()
            }
        }.distinctUntilChanged().collect { rt.view.show(it) }
    }
    val density = LocalDensity.current
    CompositionLocalProvider(LocalDensity provides Density(density.density * zoom, density.fontScale)) { Box(Modifier.fillMaxSize().background(p.bg)) {
        val top = nav.stack.last()
        Column(Modifier.fillMaxSize()) {
            // Home and every conversation share one bar: switching sessions never leaves it.
            AnimatedVisibility(top is Screen.Home, enter = fadeIn() + expandVertically(), exit = fadeOut() + shrinkVertically()) { TopBar(ctx, overview, { menu = true }) { overview = !overview } }
            AnimatedContent(top, Modifier.weight(1f), transitionSpec = {
                val d = if (nav.forward) 1 else -1
                (slideInHorizontally(tween(300, easing = FastOutSlowInEasing)) { d * it / 4 } + fadeIn(tween(200, 40))) togetherWith
                    (slideOutHorizontally(tween(300, easing = FastOutSlowInEasing)) { -d * it / 8 } + fadeOut(tween(120)))
            }, label = "screen") { s ->
                // Home's bar above and its prompt boxes below handle the edges.
                Column(Modifier.fillMaxSize().then(if (s is Screen.Home) Modifier else Modifier.statusBarsPadding().navigationBarsPadding()).imePadding()) {
                    when (s) {
                        // The overview and the deck trade places as a zoom: a card grows into its page, a page shrinks into its card.
                        Screen.Home -> PinchOverviewHost(
                            overview = overview,
                            enabled = rt.view.state.tabs.isNotEmpty(),
                            onOverviewChange = { overview = it },
                        ) {
                            SharedTransitionLayout {
                                AnimatedContent(
                                    overview,
                                    transitionSpec = {
                                        if (targetState) {
                                            (fadeIn(tween(200)) + scaleIn(spring(dampingRatio = 0.88f, stiffness = 420f), initialScale = 1.06f)) togetherWith
                                                (fadeOut(tween(150)) + scaleOut(tween(180), targetScale = 0.92f))
                                        } else {
                                            (fadeIn(tween(180)) + scaleIn(spring(dampingRatio = 0.88f, stiffness = 420f), initialScale = 0.92f)) togetherWith
                                                (fadeOut(tween(140)) + scaleOut(tween(180), targetScale = 1.05f))
                                        }
                                    },
                                    label = "overview",
                                ) { on ->
                                    CompositionLocalProvider(LocalMorph provides Morph(this@SharedTransitionLayout, this)) { if (on) Overview(ctx) { overview = false } else kept.SaveableStateProvider("deck") { Deck(ctx) } }
                                }
                            }
                        }
                        Screen.Mitosis -> MitosisScreen(ctx)
                        Screen.Invite -> InviteScreen(ctx)
                        is Screen.Join -> JoinScreen(ctx, s.text)
                        is Screen.Providers -> ProvidersScreen(ctx, s.peer)
                        is Screen.Vendor -> VendorScreen(ctx, s.id, s.peer)
                        is Screen.Plugins -> PluginsScreen(ctx, s.peer)
                        is Screen.Mcp -> McpScreen(ctx, s.peer)
                        is Screen.Device -> DeviceScreen(ctx, s.peer)
                        is Screen.Folder -> FolderScreen(ctx, s.peer, s.cwd)
                        is Screen.Files -> FilesScreen(ctx, s.peer, s.path)
                        is Screen.File -> FileScreen(ctx, s.peer, s.path)
                        is Screen.Terminal -> TerminalScreen(ctx, s.on)
                    }
                }
            }
        }
        // A conversation just closed can come back briefly, as a mail app's undo.
        LaunchedEffect(nav.closed) { if (nav.closed != null) { delay(5000); nav.closed = null } }
        Overlay(nav.closed) { (name, undo) ->
            Box(Modifier.fillMaxWidth().statusBarsPadding().padding(top = 52.dp), contentAlignment = Alignment.TopCenter) {
                Row(
                    Modifier.clip(Soft).background(p.fg).padding(start = 14.dp, end = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    T("closed · " + name, Modifier.widthIn(max = 190.dp).padding(vertical = 9.dp), size = 14.sp, color = p.bg, lines = 1)
                    Box(
                        Modifier.press { nav.closed = null; nav.reopen.remove(undo); undo() }
                            .padding(horizontal = 10.dp, vertical = 9.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        T("undo", size = 14.sp, weight = Strong, color = p.bg, lines = 1)
                    }
                    Box(
                        Modifier.sizeIn(minWidth = 34.dp, minHeight = 36.dp)
                            .press { nav.closed = null }
                            .semantics { contentDescription = "dismiss" },
                        contentAlignment = Alignment.Center,
                    ) {
                        CloseIcon(p.bg.copy(alpha = 0.72f), size = 11.dp)
                    }
                }
            }
        }
        // An interrupt stops the world once its conversation is on screen; out of sight it waits, its
        // tab marked and Home saying it needs you, as on the desktop.
        val asking = nav.open?.takeIf { top is Screen.Home }
        Overlay(asking?.ask, rise = true) { Interrupt(it) { v -> asking?.let { t -> rt.view.send("answer", "tab" to t.id, "value" to v) } } }
        Overlay(rt.view.state.claim, rise = true) { PairRequest(it, ctx) }
        Overlay(picker) { pk -> PickerSheet(pk) { picker = null } }
        Overlay(true.takeIf { menu }) { MenuSheet(ctx, nav.open) { menu = false } }
        Overlay(deck?.let { if (it.id.isEmpty()) it else rt.view.tab(it.id) }) { t -> ModelSheet(t, ctx) { deck = null } }
        Overlay(renaming) { r -> RenameSheet(r) { renaming = null } }
        Overlay(viewing) { gallery -> Viewer(gallery, ctx) { viewing = null } }
    } }
}

/** Four squares, the overview: filled while it shows, with a subtle tab count when tabs are open. */
@Composable
private fun GridMark(on: Boolean, count: Int, onClick: () -> Unit) = Row(
    Modifier
        .sizeIn(minWidth = 40.dp, minHeight = 40.dp)
        .press(onClick = onClick)
        .padding(horizontal = 10.dp, vertical = 8.dp),
    verticalAlignment = Alignment.CenterVertically,
    horizontalArrangement = Arrangement.spacedBy(5.dp),
) {
    val ink = p.fg
    val fill by animateFloatAsState(if (on) 1f else 0f, tween(200), label = "grid")
    Canvas(Modifier.size(13.dp)) {
        val s = size.width * 0.42f
        val line = 1.7.dp.toPx()
        listOf(Offset.Zero, Offset(size.width - s, 0f), Offset(0f, size.height - s), Offset(size.width - s, size.height - s)).forEach { o ->
            drawRect(ink, o + Offset(line / 2, line / 2), androidx.compose.ui.geometry.Size(s - line, s - line), style = Stroke(line))
            drawRect(ink.copy(alpha = fill), o, androidx.compose.ui.geometry.Size(s, s))
        }
    }
    if (count > 0) {
        T("$count", size = 11.sp, weight = if (on) Strong else Medium, color = if (on) p.fg else p.meta, lines = 1)
    }
}

/** Full-screen swipeable image gallery: pinch or double-tap to zoom, swipe between images at 1x, tap to close. */
@Composable
fun Viewer(gallery: ImageGallery, c: Ctx, close: () -> Unit) {
    if (gallery.refs.isEmpty()) return
    val initial = gallery.index.coerceIn(0, gallery.refs.lastIndex)
    val pagerState = rememberPagerState(initialPage = initial) { gallery.refs.size }
    var zoom by remember { mutableFloatStateOf(1f) }
    var pan by remember { mutableStateOf(Offset.Zero) }
    var viewport by remember { mutableStateOf(IntSize.Zero) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(pagerState.currentPage) {
        zoom = 1f
        pan = Offset.Zero
        val page = pagerState.currentPage
        // Wait for the active image to finish loading before prefetching neighbors on mobile.
        gallery.refs.getOrNull(page)?.let { curRef ->
            fetchPicture(curRef, 2048) { c.image(gallery.tab, curRef, it) }
        }
        listOf(page - 1, page + 1).forEach { adj ->
            gallery.refs.getOrNull(adj)?.let { adjRef ->
                prefetchPicture(adjRef, 2048, scope) { c.image(gallery.tab, adjRef, it) }
            }
        }
    }

    Box(
        Modifier
            .fillMaxSize()
            .background(Color.Black)
            .onSizeChanged { viewport = it },
    ) {
        HorizontalPager(
            state = pagerState,
            modifier = Modifier.fillMaxSize(),
            userScrollEnabled = zoom <= 1.01f,
        ) { page ->
            val ref = gallery.refs[page]
            Box(
                Modifier
                    .fillMaxSize()
                    .pointerInput(page) {
                        detectTapGestures(
                            onTap = { if (zoom <= 1.01f) close() },
                            onDoubleTap = {
                                if (zoom > 1.01f) {
                                    zoom = 1f
                                    pan = Offset.Zero
                                } else {
                                    zoom = 2.5f
                                }
                            },
                        )
                    }
                    .pointerInput(page) {
                        awaitEachGesture {
                            awaitFirstDown(requireUnconsumed = false)
                            do {
                                val event = awaitPointerEvent()
                                val pressedCount = event.changes.count { it.pressed }
                                if (pressedCount >= 2) {
                                    val zoomChange = event.calculateZoom()
                                    val panChange = event.calculatePan()
                                    val nextZoom = (zoom * zoomChange).coerceIn(1f, 8f)
                                    zoom = nextZoom
                                    if (nextZoom <= 1.01f) {
                                        pan = Offset.Zero
                                    } else {
                                        val maxX = viewport.width * (nextZoom - 1f) / 2f
                                        val maxY = viewport.height * (nextZoom - 1f) / 2f
                                        pan = Offset(
                                            (pan.x + panChange.x).coerceIn(-maxX, maxX),
                                            (pan.y + panChange.y).coerceIn(-maxY, maxY),
                                        )
                                    }
                                    event.changes.forEach { it.consume() }
                                } else if (zoom > 1.01f) {
                                    val panChange = event.calculatePan()
                                    if (panChange != Offset.Zero) {
                                        val maxX = viewport.width * (zoom - 1f) / 2f
                                        val maxY = viewport.height * (zoom - 1f) / 2f
                                        pan = Offset(
                                            (pan.x + panChange.x).coerceIn(-maxX, maxX),
                                            (pan.y + panChange.y).coerceIn(-maxY, maxY),
                                        )
                                        event.changes.forEach { it.consume() }
                                    }
                                }
                            } while (event.changes.any { it.pressed })
                        }
                    },
                contentAlignment = Alignment.Center,
            ) {
                val active = pagerState.currentPage == page
                Picture(
                    ref = ref,
                    px = 2048,
                    load = { c.image(gallery.tab, ref, it) },
                    modifier = Modifier.fillMaxSize().graphicsLayer {
                        if (active) {
                            scaleX = zoom
                            scaleY = zoom
                            translationX = pan.x
                            translationY = pan.y
                        }
                    },
                )
            }
        }

        // Non-intrusive overlay header: page counter at top-left (when > 1 image) and close button at top-right.
        Row(
            Modifier
                .fillMaxWidth()
                .statusBarsPadding()
                .padding(horizontal = 16.dp, vertical = 12.dp)
                .align(Alignment.TopCenter),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            if (gallery.refs.size > 1) {
                Box(
                    Modifier
                        .clip(RoundedCornerShape(50))
                        .background(Color(0x99000000))
                        .padding(horizontal = 12.dp, vertical = 6.dp),
                ) {
                    T("${pagerState.currentPage + 1} / ${gallery.refs.size}", size = 13.sp, weight = Medium, color = Color.White)
                }
            } else {
                Spacer(Modifier.width(1.dp))
            }
            Box(
                Modifier
                    .size(36.dp)
                    .clip(CircleShape)
                    .background(Color(0x99000000))
                    .press(onClick = close)
                    .semantics { contentDescription = "close" },
                contentAlignment = Alignment.Center,
            ) {
                CloseIcon(Color.White, size = 15.dp)
            }
        }
    }
}

/** Home, then each open conversation, a swipe apart; a hairline shows between two pages as they move. */
@Composable
private fun Deck(c: Ctx) = HorizontalPager(c.nav.pager, Modifier.fillMaxSize().background(p.rule), pageSpacing = 1.dp,
    key = { if (it == 0) "home" else c.rt.view.state.tabs.getOrNull(it - 1)?.id ?: it }) { page ->
    val t = c.rt.view.state.tabs.getOrNull(page - 1)
    Column(Modifier.fillMaxSize().then(if (t != null) Modifier.morph("tab-${t.id}") else Modifier).background(p.bg)) { if (t == null) Home(c) else Chat(c, t) }
}

/**
 * The wordmark, which is Home; a tab for each open session — this phone's and those followed on
 * paired devices; the menu. A tab's square says where it runs, as in the prompt box: red when it
 * asks, pulsing while it works.
 */
@Composable
private fun TopBar(c: Ctx, overview: Boolean, menu: () -> Unit, toggle: () -> Unit) = Column(Modifier.statusBarsPadding()) {
    val pager = c.nav.pager
    Row(Modifier.fillMaxWidth().height(46.dp).padding(start = 10.dp, end = 2.dp), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.press { if (overview) toggle(); c.nav.home() }.padding(horizontal = 6.dp, vertical = 8.dp)) {
            T(
                "ORB",
                Modifier.graphicsLayer(scaleX = 0.84f, scaleY = 1.38f),
                size = 16.sp,
                weight = Strong,
                color = if (pager.currentPage == 0 && !overview) p.fg else p.meta,
            )
        }
        // A tab held then dragged along the bar takes another place, its neighbours making room as it
        // passes them; held and let go, it opens its menu.
        val ids = c.rt.view.state.tabs.map { it.id }
        var order by remember { mutableStateOf(ids) }
        var dragged by remember { mutableStateOf<String?>(null) }
        var dx by remember { mutableFloatStateOf(0f) }
        val widths = remember { mutableStateMapOf<String, Int>() }
        val haptic = LocalHapticFeedback.current
        LaunchedEffect(ids) { if (dragged == null) order = ids }
        // The tab on screen scrolls into the strip whole, however it came to show: a send, a swipe, a notification.
        val strip = rememberLazyListState()
        val current = c.nav.open?.id
        // Checked again as the tab widens (its × shows once it is on screen).
        LaunchedEffect(current, order) {
            val at = order.indexOf(current).takeIf { it >= 0 } ?: return@LaunchedEffect
            snapshotFlow { strip.layoutInfo.let { i -> if (i.totalItemsCount > at) i.visibleItemsInfo.firstOrNull { it.index == at }?.size ?: 0 else null } }
                .filterNotNull().distinctUntilChanged().collect {
                    val info = strip.layoutInfo
                    val seen = info.visibleItemsInfo.firstOrNull { it.index == at }
                    if (seen == null || seen.offset < info.viewportStartOffset || seen.offset + seen.size > info.viewportEndOffset) strip.animateScrollToItem(at)
                }
        }
        val ground = p.bg
        val orderedTabs = order.mapNotNull { id -> c.rt.view.state.tabs.firstOrNull { it.id == id } }
        val activeIdx = orderedTabs.indexOfFirst { it.id == current }
        // Tabs cut by the strip's end fade into it, rather than leaving a stray letter by the icons.
        BoxWithConstraints(Modifier.weight(1f).fillMaxHeight()) {
            val stripDp = maxWidth.value.coerceAtLeast(180f)
            val layouts = remember(orderedTabs, activeIdx, stripDp) {
                computeMobileTabLayout(orderedTabs, activeIdx, stripDp)
            }
            LazyRow(Modifier.fillMaxSize().drawWithContent {
                drawContent()
                val fade = 28.dp.toPx()
                if (strip.canScrollForward) drawRect(Brush.horizontalGradient(listOf(Color.Transparent, ground), startX = size.width - fade, endX = size.width))
                if (strip.canScrollBackward) drawRect(Brush.horizontalGradient(listOf(ground, Color.Transparent), startX = 0f, endX = fade))
            }, state = strip, horizontalArrangement = Arrangement.spacedBy(layouts.gapDp.dp), contentPadding = PaddingValues(start = 6.dp, end = 8.dp)) {
                items(order, key = { it }) { id ->
                    val t = c.rt.view.state.tabs.firstOrNull { it.id == id } ?: return@items
                    val page = ids.indexOf(id) + 1
                    val layIdx = orderedTabs.indexOfFirst { it.id == id }
                    val lay = layouts.items.getOrNull(layIdx)
                    val drag = Modifier.animateItem(
                        fadeInSpec = tween(160),
                        fadeOutSpec = tween(140),
                        placementSpec = if (dragged == id) null else spring(stiffness = Spring.StiffnessMediumLow),
                    )
                        .onSizeChanged { widths[id] = it.width }.zIndex(if (dragged == id) 1f else 0f)
                        .graphicsLayer { translationX = if (dragged == id) dx else 0f }
                    // Inside the tab's tap, which would otherwise take the touch before a hold is seen.
                    val hold = Modifier.pointerInput(id) {
                        var net = 0f // how far the finger went, whatever the swaps: a hold that stays put opens the menu
                        detectDragGesturesAfterLongPress(
                            onDragStart = { dragged = id; dx = 0f; net = 0f; haptic.performHapticFeedback(HapticFeedbackType.LongPress) },
                            onDrag = { change, d ->
                                change.consume()
                                dx += d.x
                                net += d.x
                                val at = order.indexOf(id)
                                val next = order.getOrNull(at + 1)?.let { it to (widths[it] ?: 0) }
                                val prev = order.getOrNull(at - 1)?.let { it to (widths[it] ?: 0) }
                                if (next != null && dx > next.second / 2f) {
                                    order = order.toMutableList().apply { removeAt(at); add(at + 1, id) }
                                    dx -= next.second
                                } else if (prev != null && dx < -prev.second / 2f) {
                                    order = order.toMutableList().apply { removeAt(at); add(at - 1, id) }
                                    dx += prev.second
                                }
                            },
                            // Read live, never captured: this gesture outlives compositions, and the order with them.
                            onDragCancel = { order = c.rt.view.state.tabs.map { it.id }; dragged = null; dx = 0f },
                            onDragEnd = {
                                if (abs(net) < viewConfiguration.touchSlop) c.tabMenu(t) else c.v.send("move", "tab" to id, "to" to order.indexOf(id))
                                dragged = null
                                dx = 0f
                            },
                        )
                    }
                    TabMark(t, c.v.word(t), c.v.hue(t.peer), pager.currentPage == page, lay, drag, hold, { c.close(t) }) { c.nav.show(id) }
                }
            }
        }
        GridMark(overview, ids.size, toggle)
        MenuMark(menu)
    }
    Rule()
}

/** Clamps a tab index into [0, count - 1], or returns -1 when no tabs are open. */
internal fun clampTabIndex(index: Int, count: Int): Int = if (count <= 0) -1 else index.coerceIn(0, count - 1)

/** Wraps a pager step across Home (0) and [tabCount] open tabs. */
internal fun stepPageIndex(currentPage: Int, by: Int, tabCount: Int): Int {
    val total = (tabCount + 1).coerceAtLeast(1)
    return ((currentPage + by) % total + total) % total
}

/** Returns the neighbour tab id to focus after closing [closedIndex], or null for Home. */
internal fun nextTabAfterClose(tabIds: List<String>, closedIndex: Int): String? {
    if (closedIndex !in tabIds.indices) return null
    return tabIds.getOrNull(closedIndex + 1) ?: tabIds.getOrNull(closedIndex - 1)
}

/** Clamps a saved close position into [0, currentTabCount] when reopening a tab. */
internal fun clampReopenIndex(savedIndex: Int, currentTabCount: Int): Int =
    savedIndex.coerceIn(0, currentTabCount.coerceAtLeast(0))

private val TAB_STOP_WORDS = setOf(
    "fix", "add", "update", "implement", "investigate", "refactor", "debug",
    "audit", "check", "test", "review", "optimize", "verify", "draft",
    "polish", "migrate", "benchmark", "the", "a", "an",
)

internal data class MobileTabItemLayout(
    val widthDp: Float,
    val padStartDp: Float,
    val padEndDp: Float,
    val label: String,
    val pipOnly: Boolean,
    val compactBadge: Boolean,
)

internal data class MobileTabStripLayout(val gapDp: Float, val items: List<MobileTabItemLayout>)

private fun firstTabWord(title: String): String {
    val words = title.trim().split(Regex("\\s+")).filter { it.isNotEmpty() }
    if (words.size >= 2 && words[0].lowercase() in TAB_STOP_WORDS) return words[1].lowercase()
    return words.firstOrNull()?.lowercase().orEmpty()
}

internal fun smartMobileTabLabel(title: String, allTitles: List<String>, tight: Boolean): String {
    val clean = title.trim()
    if (!tight || clean.length <= 8) return clean
    var words = clean.split(Regex("\\s+")).filter { it.isNotEmpty() }
    if (words.size >= 3 && words[0].lowercase() in TAB_STOP_WORDS) words = words.drop(1)
    if (words.size >= 2 && allTitles.size > 1) {
        val lead = words[0].lowercase()
        if (allTitles.count { firstTabWord(it) == lead } >= 2) words = words.drop(1)
    }
    return words.joinToString(" ").ifEmpty { clean }
}

internal fun computeMobileTabLayout(tabs: List<Tab>, activeIdx: Int, stripDp: Float): MobileTabStripLayout {
    if (tabs.isEmpty()) return MobileTabStripLayout(3f, emptyList())
    val n = tabs.size
    val perTab = stripDp / n
    val spacious = perTab >= 128f
    val crowded = perTab < 82f
    val veryCrowded = perTab < 60f
    val gap = when {
        veryCrowded -> 1f
        crowded -> 2f
        spacious -> 4f
        else -> 3f
    }
    val avail = (stripDp - 12f - gap * (n - 1).coerceAtLeast(0)).coerceAtLeast(0f)
    val allTitles = tabs.map { it.name }
    val charW = 7.2f

    val mins = FloatArray(n)
    val maxs = FloatArray(n)
    val weights = FloatArray(n)
    val meta = Array(n) { i ->
        val t = tabs[i]
        val d = if (activeIdx >= 0) abs(i - activeIdx) else 99
        val isAct = d == 0
        val isAsk = t.ask != null
        val isNear = d == 1 || isAsk
        when {
            isAct -> {
                val ps = if (spacious) 10f else if (crowded) 6f else 8f
                val pe = if (spacious) 6f else 4f
                val lbl = smartMobileTabLabel(t.name, allTitles, true)
                val nat = ps + pe + 2f + 30f + lbl.length * charW
                val fl = minOf(nat, minOf(148f, maxOf(92f, stripDp * 0.54f))).coerceAtLeast(62f)
                val cp = maxOf(fl, minOf(nat, 192f))
                mins[i] = fl; maxs[i] = cp; weights[i] = 2.4f
                MobileTabItemLayout(fl, ps, pe, lbl, pipOnly = false, compactBadge = veryCrowded)
            }
            else -> {
                val ps = if (spacious) 9f else if (veryCrowded) 4f else if (crowded) 5f else 7f
                val pe = ps
                val lbl = smartMobileTabLabel(t.name, allTitles, crowded)
                val badgeW = if (t.unread > 0 && !isAsk) (if (veryCrowded) 14f else 18f) else 0f
                val nat = ps + pe + 2f + badgeW + lbl.length * charW
                val fl = minOf(nat, (if (isNear) 80f else 62f) + badgeW).coerceAtLeast(30f)
                val cp = maxOf(fl, minOf(nat, (if (isNear) 114f else 128f) + badgeW))
                mins[i] = fl; maxs[i] = cp; weights[i] = if (isNear) 1.4f else 1.0f
                MobileTabItemLayout(fl, ps, pe, lbl, pipOnly = false, compactBadge = veryCrowded)
            }
        }
    }

    val widths = mins.copyOf()
    var rem = avail - widths.sum()
    val caps = FloatArray(n) { (maxs[it] - widths[it]).coerceAtLeast(0f) }
    var alive = (0 until n).filter { caps[it] > 0.1f }
    while (rem > 0.5f && alive.isNotEmpty()) {
        val tw = alive.sumOf { weights[it].toDouble() }.toFloat()
        var spent = 0f
        val next = mutableListOf<Int>()
        for (i in alive) {
            val add = minOf(caps[i], rem * (weights[i] / tw))
            widths[i] += add; caps[i] -= add; spent += add
            if (caps[i] > 0.1f) next.add(i)
        }
        if (spent <= 0.05f) break
        rem -= spent; alive = next
    }
    return MobileTabStripLayout(gap, meta.mapIndexed { i, it -> it.copy(widthDp = widths[i]) })
}

@Composable
private fun TabMark(s: Tab, word: String, hue: Int, on: Boolean, layout: MobileTabItemLayout?, modifier: Modifier, hold: Modifier, close: () -> Unit, open: () -> Unit) {
    val tabEase = tween<Dp>(durationMillis = 165, easing = FastOutSlowInEasing)
    val targetWidth = (layout?.widthDp ?: if (on) 136f else 84f).dp
    val animWidth by animateDpAsState(targetWidth, tabEase, label = "tabWidth")
    val animStart by animateDpAsState((layout?.padStartDp ?: 6f).dp, tabEase, label = "tabPadStart")
    val animEnd by animateDpAsState((layout?.padEndDp ?: if (on) 4f else 6f).dp, tabEase, label = "tabPadEnd")
    val ask = s.ask != null
    val peerTint = hue(hue, p.fg)
    val bg by animateColorAsState(
        when {
            on -> p.fg
            ask -> Ink.Rupture
            else -> Color.Transparent
        },
        tween(140),
        label = "tabBg",
    )
    val border by animateColorAsState(
        when {
            on -> p.fg
            ask -> Ink.Rupture
            s.busy -> peerTint
            else -> Color.Transparent
        },
        tween(140),
        label = "tabBorder",
    )
    val labelText = layout?.label ?: s.name
    val ink = when {
        on -> p.bg
        ask -> if (p == DarkPalette) p.bg else Color.White
        s.busy -> p.fg
        s.online -> p.mute
        else -> p.meta
    }
    Column(
        modifier.fillMaxHeight().width(animWidth).padding(vertical = 5.dp)
            .background(bg, RectangleShape).border(1.dp, border, RectangleShape).press(onClick = open).then(hold)
            .padding(start = animStart, end = animEnd),
    ) {
        Row(Modifier.weight(1f).fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            T(
                labelText,
                Modifier.weight(1f),
                size = 13.5.sp,
                weight = if (on || ask || s.unread > 0) Strong else Regular,
                color = ink,
                lines = 1,
            )
            if (s.unread > 0 && !on && !ask) {
                T("${s.unread}", Modifier.padding(start = 4.dp), size = Size.Label, weight = Strong, color = p.fg)
            } else if (word == "stopped" && !on && !ask && layout?.compactBadge != true) {
                T(word, Modifier.padding(start = 4.dp), size = Size.Label, color = p.meta)
            }
            if (on) Box(
                Modifier.padding(start = 2.dp)
                    .sizeIn(minWidth = 26.dp, minHeight = 34.dp)
                    .press(onClick = close)
                    .semantics { contentDescription = "close" },
                contentAlignment = Alignment.Center,
            ) {
                CloseIcon(p.bg, size = 12.dp)
            }
        }
    }
}

/** Keeps the last value on screen while it animates away; interrupts rise, sheets fade their scrim. */
@Composable
private fun <V : Any> Overlay(value: V?, rise: Boolean = false, content: @Composable AnimatedVisibilityScope.(V) -> Unit) {
    var last by remember { mutableStateOf(value) }
    if (value != null) last = value
    AnimatedVisibility(value != null,
        enter = if (rise) slideInVertically(tween(360, easing = FastOutSlowInEasing)) { it / 3 } + fadeIn(tween(200)) else fadeIn(tween(180)),
        exit = if (rise) slideOutVertically(tween(260)) { it / 4 } + fadeOut(tween(200)) else fadeOut(tween(220))) { last?.let { content(it) } }
}

@Composable
fun AnimatedVisibilityScope.PickerSheet(pk: Picker, dismiss: () -> Unit) = Sheet(dismiss) {
    // A choice needs the whole sheet: the keyboard goes away when one opens.
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(Unit) { keyboard?.hide() }
    T(pk.title, Modifier.padding(start = Margin, end = Margin, top = 18.dp, bottom = 6.dp), label = true, color = p.meta, lines = 1)
    // Closed before its choice runs, so a choice may open the next sheet (a confirmation).
    LazyColumn(Modifier.heightIn(max = 440.dp), state = rememberLazyListState((pk.options.indexOf(pk.selected) - 2).coerceAtLeast(0))) {
        itemsIndexed(pk.options) { n, o ->
            val sel = o == pk.selected
            Row(Modifier.animateEnterExit(enter = fadeIn(tween(240, 60 + n * 25)) + slideInVertically(tween(300, 40 + n * 25)) { it / 2 }).fillMaxWidth().press { dismiss(); pk.pick(o) }.padding(horizontal = Margin, vertical = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                pk.hues.getOrNull(n)?.let { hue ->
                    Where(hue, phone = p.fg)
                    Spacer(Modifier.width(9.dp))
                }
                T(o, Modifier.weight(1f), size = 16.sp, weight = if (sel) Strong else Regular, lines = 1)
                if (sel) Dot(p.fg)
            }
        }
    }
    Spacer(Modifier.height(10.dp))
}

/**
 * The menu, sorted by what each thing acts on: the conversation on screen, the machine it runs on
 * (this phone on Home), and the Mitosis that links them.
 */
@Composable
fun AnimatedVisibilityScope.MenuSheet(c: Ctx, t: Tab?, dismiss: () -> Unit) = Sheet(dismiss) {
    val v = c.v
    val peer = t?.peer ?: v.state.self
    @Composable fun Section(name: String) = T(name, Modifier.padding(start = Margin, end = Margin, top = 18.dp, bottom = 2.dp), label = true, color = p.meta, lines = 1)
    @Composable fun Item(name: String, meta: String = "", act: () -> Unit) =
        Row(Modifier.fillMaxWidth().press { dismiss(); act() }.padding(horizontal = Margin, vertical = 11.dp), verticalAlignment = Alignment.CenterVertically) {
            T(name, Modifier.weight(1f), size = 16.sp, lines = 1)
            T(meta, Modifier.padding(start = 16.dp).widthIn(max = 220.dp), size = 13.sp, color = p.meta, lines = 1)
        }
    if (t != null) {
        Row(Modifier.padding(start = Margin, end = Margin, top = 20.dp, bottom = 6.dp), verticalAlignment = Alignment.CenterVertically) {
            Where(v.hue(t.peer), t.busy, t.ask != null)
            Spacer(Modifier.width(9.dp))
            Column {
                T(t.name, size = 17.sp, weight = Strong, lines = 1)
                T(listOf(t.model.substringAfter('/'), t.where).filter(String::isNotEmpty).joinToString(" · "), size = 13.sp, color = p.meta, lines = 1)
            }
        }
        Item("rename") { c.rename(Rename(t.title) { name -> v.send("rename", "tab" to t.id, "name" to name) }) }
        Item("terminal", tidy(t.cwd)) { c.nav.go(Screen.Terminal(t)) }
        Item("close conversation") { c.close(t) }
        Rule(Modifier.padding(top = 6.dp))
    }
    Section(if (peer == v.state.self) "this phone" else v.machine(peer)?.name ?: "its machine")
    Item("files") { c.nav.go(Screen.Files(peer)) }
    Item("providers") { c.nav.go(Screen.Providers(peer)) }
    Item("plugins") { c.nav.go(Screen.Plugins(peer)) }
    Item("MCP") { c.nav.go(Screen.Mcp(peer)) }
    if (t == null) Item("terminal") { c.nav.go(Screen.Terminal()) }
    Rule(Modifier.padding(top = 6.dp))
    Section("mitosis")
    Item("shared files") { c.nav.go(Screen.Files("mitosis")) }
    Item("devices", v.state.summary) { c.nav.go(Screen.Mitosis) }
    val canSelfUpdate = remember { hasRequestedPermission(c.context, android.Manifest.permission.REQUEST_INSTALL_PACKAGES) }
    if (canSelfUpdate) {
        val latest = c.rt.effectiveLatest
        val hasUpdate = latest.isNotEmpty() && Release.newer(latest, c.rt.version)
        if (hasUpdate) {
            Item("update to Orb $latest", "tap to install") {
                val app = c.context.applicationContext
                c.rt.scope.launch {
                    runCatching { Release.install(app, latest) { snapshotFlow { c.rt.visible }.first { it } } }
                        .onFailure { c.rt.updateCheckNote = "could not update · ${it.message}" }
                }
            }
        } else {
            Item("check for updates", c.rt.updateCheckNote.ifEmpty { "orb ${c.rt.version}" }) {
                c.rt.checkForUpdates(force = true)
            }
        }
    }
    Row(Modifier.padding(start = Margin, top = 8.dp, bottom = 14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
        Ordalie(11.dp, p.meta)
        T("orb ${c.rt.version}", size = 12.sp, color = p.meta)
    }
}

internal fun hasRequestedPermission(context: android.content.Context, permission: String): Boolean = runCatching {
    val info = context.packageManager.getPackageInfo(context.packageName, android.content.pm.PackageManager.GET_PERMISSIONS)
    info.requestedPermissions?.contains(permission) == true
}.getOrDefault(false)

/** A long-pressed row's name, in a field over the list; done saves it, outside or back leaves it. */
@Composable
fun AnimatedVisibilityScope.RenameSheet(r: Rename, dismiss: () -> Unit) = Sheet(dismiss) {
    var value by remember { mutableStateOf(TextFieldValue(r.title, TextRange(0, r.title.length))) }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    fun done() { value.text.trim().takeIf { it.isNotEmpty() && it != r.title }?.let(r.apply); dismiss() }
    T("rename", Modifier.padding(start = Margin, top = 18.dp), label = true, color = p.meta)
    Row(Modifier.padding(start = Margin, end = 12.dp, top = 10.dp, bottom = 16.dp), verticalAlignment = Alignment.CenterVertically) {
        BasicTextField(value, { value = it }, Modifier.weight(1f).focusRequester(focus), textStyle = type(18.sp, p.fg, Medium), singleLine = true, cursorBrush = SolidColor(p.fg),
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done), keyboardActions = KeyboardActions(onDone = { done() }))
        Spacer(Modifier.width(8.dp)); Btn("save", inverted = true) { done() }
    }
}
