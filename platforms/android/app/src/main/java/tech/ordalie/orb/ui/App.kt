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
import androidx.compose.foundation.gestures.detectTapGestures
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
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.graphics.*
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.platform.*
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.*
import androidx.compose.ui.unit.*
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.distinctUntilChanged
import tech.ordalie.orb.Runtime
import tech.ordalie.orb.core.Release
import tech.ordalie.orb.core.Tab
import tech.ordalie.orb.core.named

sealed interface Screen {
    /** Home, and the conversation on screen pushed over it ([Nav.shown]). */
    data object Home : Screen
    /** New conversation (新規): the title card, the route and the composer, centred. */
    data object New : Screen
    /** Settings (設定): the sections, each pushing its page; [SettingsSection] for those with no screen of their own. */
    data object Settings : Screen
    data class SettingsSection(val section: Section) : Screen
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
    /** A new file in [folder], in the editor at once; it is written when left. */
    data class NewFile(val peer: String, val folder: String) : Screen
    /** The terminal where [on] runs: this phone's Linux, or its machine over Mitosis. */
    data class Terminal(val on: Tab? = null) : Screen
}

class Nav(private val rt: Runtime, private val scope: CoroutineScope) {
    val stack = mutableStateListOf<Screen>(Screen.Home)
    var forward by mutableStateOf(true) // which way the last move went
    /** The overview's order, the view's held still under touch ([HeldOrder]); [App] keeps it. */
    var order by mutableStateOf(emptyList<String>())
    /** A finger on the overview, or its filter open: [order] holds. */
    var holdOverview by mutableStateOf(false)
    /** The conversations the view keeps loaded, in [order]: one it drops goes at once, a new one waits at the end. */
    val tabs: List<Tab> get() = rt.view.state.tabs.let { all -> all.associateBy { it.id }.let { byId -> HeldOrder.keep(order, all.map { it.id }).mapNotNull(byId::get) } }
    /** The conversation pushed over Home, by tab id; null on Home. */
    var shown by mutableStateOf<String?>(null)
    /** The conversation on screen; null on Home, and until the view lists the one [shown] names. */
    val open: Tab? get() = rt.view.tab(shown)
    /** A message the view refused, for the prompt box it came from to take back: its tab ("" for Home) and text. */
    var unsent by mutableStateOf<Pair<String, String>?>(null)
    /** Where Home's next message starts a conversation: a machine and a folder; null, this phone. */
    var target by mutableStateOf<Pair<String, String>?>(null)
    /** The route's current stop (device, folder, model, reasoning), which ⇥ moves. */
    var stop by mutableIntStateOf(0)
    /** Set once ⇥ is used in the composer, so the route shows its focus only for keyboard use. */
    var keyed by mutableStateOf(false)
    /** The overview shows in place of the deck. */
    var overview by mutableStateOf(false)
    /** The overview's selected row, by tab id (its keyboard's ↑↓). */
    var pick by mutableStateOf<String?>(null)
    /** The overview's filter, opened with `/`; null while closed. */
    var find by mutableStateOf<String?>(null)
    /** Usage shows in a sheet: for a conversation by its tab id, "" for the plan alone; null, closed. */
    var usage by mutableStateOf<String?>(null)
    /** The menu sheet of the conversation on screen (or of this phone on Home). */
    var menu by mutableStateOf(false)
    /** Home's prompt box takes the keyboard when it next shows (the overview's new-session card). */
    var compose by mutableStateOf(false)
    /** Whether the active prompt box currently holds keyboard focus. */
    var promptFocused by mutableStateOf(false)
    /** Printable text typed on a hardware keyboard while unfocused, forwarded into the active prompt box. */
    var typed by mutableStateOf("")
    /** The page on screen was opened from the overview, which Back returns to. */
    var fromOverview by mutableStateOf(false)
    /** The screen on top's own ⌘N and ⌘S, while it shows: Files' new file, the editor's write now. */
    var onNew: (() -> Unit)? = null
    var onSave: (() -> Unit)? = null
    /** The folder each Files screen last showed, by device and the folder it opened on. */
    val folders = mutableMapOf<String, String>()
    fun go(s: Screen) { forward = true; stack += s }
    fun back() { if (stack.size > 1) { forward = false; stack.removeAt(stack.lastIndex) } }
    fun home() = show(null)
    /** Shows a conversation by its tab id, Home for null, closing any screen above them. A tab just
     *  opened shows once the view lists it. */
    fun show(tab: String?) {
        forward = false
        fromOverview = false
        overview = false
        while (stack.size > 1) stack.removeAt(stack.lastIndex)
        shown = tab
    }
    /** Back from the conversation on screen (chevron, system back, a swipe from the left edge): to the overview it was opened from, else Home. */
    fun leave() { if (fromOverview) overview = true else home() }
}

/** A name to change, rising from the bottom with the current one ready to edit. */
class Rename(val title: String, val apply: (String) -> Unit)

/** A choice list rising from the bottom: places, menus, confirmations all use it. */
class Picker(val title: String, val options: List<String>, val selected: String = "", val hues: List<Int?> = emptyList(), val pick: (String) -> Unit)

@Composable
fun App(rt: Runtime, cites: SnapshotStateList<String>, onCite: () -> Unit, shared: MutableState<String?>, shortcuts: ((KeyEvent) -> Boolean) -> Unit) {
    val scope = rememberCoroutineScope()
    val nav = remember { Nav(rt, scope) }
    var picker by remember { mutableStateOf<Picker?>(null) }
    var deck by remember { mutableStateOf<Tab?>(null) } // the model sheet's conversation, or with no id a machine's default
    var renaming by remember { mutableStateOf<Rename?>(null) }
    var viewing by remember { mutableStateOf<ImageGallery?>(null) }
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
    // The system bars' icons follow the theme: dark on aluminium, light on the dark panes.
    val dark = p.dark
    LaunchedEffect(dark) {
        WindowCompat.getInsetsController(activity.window, activity.window.decorView).run { isAppearanceLightStatusBars = !dark; isAppearanceLightNavigationBars = !dark }
    }
    // Shared text is either a Mitosis invitation or something to cite.
    LaunchedEffect(shared.value) {
        val text = shared.value ?: return@LaunchedEffect
        shared.value = null
        if (isInvitation(text)) nav.go(Screen.Join(text))
        else java.io.File(rt.orb.cwd, "cites/shared-${System.currentTimeMillis() / 1000}.txt").apply { parentFile?.mkdirs(); writeText(text); cites += "cites/$name" }
    }
    BackHandler(nav.stack.size > 1 || nav.open != null || picker != null || nav.menu || deck != null || renaming != null || viewing != null || nav.overview || nav.usage != null) {
        if (viewing != null) viewing = null else if (renaming != null) renaming = null else if (picker != null) picker = null else if (nav.menu) nav.menu = false
        else if (deck != null) deck = null else if (nav.usage != null) nav.usage = null
        else if (nav.stack.size > 1) nav.back() else if (nav.overview && nav.find != null) nav.find = null else if (nav.overview) nav.overview = false else nav.leave()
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
            val tabs = nav.tabs
            // What a shortcut opens takes the place of any sheet up.
            fun calm() { picker = null; nav.menu = false; deck = null; renaming = null; viewing = null; nav.usage = null }
            fun show(tab: String?) { calm(); nav.show(tab) }
            fun step(by: Int) {
                val nextPage = stepPageIndex(tabs.indexOfFirst { it.id == nav.open?.id } + 1, by, tabs.size)
                show(tabs.getOrNull(nextPage - 1)?.id)
            }
            val inDeck = top is Screen.Home && !nav.overview && picker == null && !nav.menu && deck == null && renaming == null && viewing == null && nav.open?.ask == null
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
            // The overview's keys, as its hints say them: ↑↓ select, ⏎ open, a answer, / filter.
            if (e.action == KeyEvent.ACTION_DOWN && !cmd && !e.isAltPressed && top is Screen.Home && nav.overview && !nav.promptFocused && picker == null && !nav.menu && renaming == null) {
                val ids = tabs.map { it.id }
                val at = ids.indexOf(nav.pick ?: nav.open?.id)
                when (e.keyCode) {
                    KeyEvent.KEYCODE_DPAD_DOWN -> { nav.pick = ids.getOrNull((at + 1).coerceAtMost(ids.lastIndex)); return@shortcuts true }
                    KeyEvent.KEYCODE_DPAD_UP -> { nav.pick = ids.getOrNull((at - 1).coerceAtLeast(0)); return@shortcuts true }
                    KeyEvent.KEYCODE_ENTER, KeyEvent.KEYCODE_NUMPAD_ENTER -> { ids.getOrNull(at)?.let { show(it) }; return@shortcuts true }
                    KeyEvent.KEYCODE_A -> { (tabs.firstOrNull { it.id == ids.getOrNull(at) && it.ask != null } ?: tabs.firstOrNull { it.ask != null })?.let { show(it.id) }; return@shortcuts true }
                    KeyEvent.KEYCODE_SLASH -> { nav.find = ""; return@shortcuts true }
                }
            }
            if (!cmd || e.action != KeyEvent.ACTION_DOWN) return@shortcuts false
            when (e.keyCode) {
                KeyEvent.KEYCODE_T -> if (!shift) { show(null); nav.compose = true } else return@shortcuts false
                KeyEvent.KEYCODE_N -> { calm(); nav.onNew?.invoke() ?: nav.go(Screen.New) }
                KeyEvent.KEYCODE_S -> nav.onSave?.invoke() ?: return@shortcuts false
                KeyEvent.KEYCODE_O -> { calm(); if (top !is Screen.Home) show(nav.open?.id); nav.overview = !nav.overview }
                // A screen over Home goes back; a conversation is never closed.
                KeyEvent.KEYCODE_W -> if (top !is Screen.Home) { calm(); nav.back() } else return@shortcuts false
                in KeyEvent.KEYCODE_1..KeyEvent.KEYCODE_8 -> tabs.getOrNull(e.keyCode - KeyEvent.KEYCODE_1)?.let { show(it.id) }
                KeyEvent.KEYCODE_9 -> tabs.lastOrNull()?.let { show(it.id) }
                KeyEvent.KEYCODE_TAB -> step(if (shift) -1 else 1)
                KeyEvent.KEYCODE_RIGHT_BRACKET, KeyEvent.KEYCODE_LEFT_BRACKET -> if (shift) step(if (e.keyCode == KeyEvent.KEYCODE_RIGHT_BRACKET) 1 else -1) else return@shortcuts false
                KeyEvent.KEYCODE_EQUALS, KeyEvent.KEYCODE_PLUS, KeyEvent.KEYCODE_NUMPAD_ADD -> zoom = (zoom * 1.1f).coerceAtMost(2f)
                KeyEvent.KEYCODE_MINUS, KeyEvent.KEYCODE_NUMPAD_SUBTRACT -> zoom = (zoom / 1.1f).coerceAtLeast(0.5f)
                KeyEvent.KEYCODE_0 -> zoom = 1f
                KeyEvent.KEYCODE_F -> if (e.isMetaPressed && e.isCtrlPressed) full = !full else return@shortcuts false
                // Go to: Home, the conversations loaded, then the rest of the history, which `open` loads.
                KeyEvent.KEYCODE_K, KeyEvent.KEYCODE_P -> {
                    val to = listOf<Pair<String, () -> Unit>>("Home" to { show(null) }) + tabs.map { t -> t.name to { show(t.id) } } +
                        rt.view.home.entries.filter { en -> tabs.none { it.id == en.tab } }.map { en -> named(en.title) to { nav.overview = false; ctx.open(en.key); Unit } }
                    calm()
                    picker = Picker("Go to", to.map { it.first }, nav.open?.name ?: "Home") { name -> to.first { it.first == name }.second() }
                }
                KeyEvent.KEYCODE_L -> { show(nav.open?.id); nav.compose = true }
                KeyEvent.KEYCODE_COMMA -> { calm(); nav.go(Screen.Settings) }
                KeyEvent.KEYCODE_M -> { calm(); ctx.chooseModel(nav.open) }
                KeyEvent.KEYCODE_J -> { calm(); if (shell) nav.back() else nav.go(Screen.Terminal(nav.open)) }
                KeyEvent.KEYCODE_PERIOD -> nav.open?.takeIf { it.busy || it.acting }?.let { rt.view.send("abort", "tab" to it.id) }
                else -> return@shortcuts false
            }
            true
        }
    }
    // The overview never reorders under a finger: the view's order, held (DESIGN.md, "Sidebar order").
    val order = rememberHeldOrder(rt.view.state.tabs.map { it.id }, nav.holdOverview)
    SideEffect { nav.order = order }
    // The view follows the conversation on screen at full pace, and all of them in the overview.
    // Keep the active tab subscribed while briefly viewing Terminal or Files so Back is instant.
    LaunchedEffect(nav) {
        snapshotFlow {
            val top = nav.stack.last()
            when {
                top is Screen.Home && nav.overview -> rt.view.state.tabs.map { it.id }
                top is Screen.Home || top is Screen.Terminal || top is Screen.Files -> listOfNotNull(nav.open?.id)
                else -> emptyList()
            }
        }.distinctUntilChanged().collect { rt.view.show(it) }
    }
    val density = LocalDensity.current
    CompositionLocalProvider(LocalDensity provides Density(density.density * zoom, density.fontScale)) { Box(Modifier.fillMaxSize().sidewaysInert().background(p.panel)) {
        val top = nav.stack.last()
        val reduced = LocalReducedMotion.current
        // Screens fade into each other briefly; one moved to often, or with reduced motion, cuts.
        AnimatedContent(top, Modifier.fillMaxSize(), transitionSpec = {
            if (reduced || Motion.often("screen", times = 6)) EnterTransition.None togetherWith ExitTransition.None
            else fadeIn(tween(160, easing = Motion.Out)) togetherWith fadeOut(tween(120, easing = Motion.In))
        }, label = "screen") { s ->
            // Home and its conversations handle their own edges; the other screens sit between the bars,
            // and go back as a conversation does.
            Column(Modifier.fillMaxSize().then(if (s is Screen.Home) Modifier else Modifier.edgeBack(nav::back)).background(p.panel)
                .then(if (s is Screen.Home) Modifier else Modifier.statusBarsPadding().navigationBarsPadding()).imePadding()) {
                when (s) {
                    Screen.Home -> PinchOverviewHost(
                        overview = nav.overview,
                        enabled = rt.view.state.tabs.isNotEmpty(),
                        onOverviewChange = { nav.overview = it },
                    ) {
                        AnimatedContent(nav.overview, transitionSpec = {
                            if (reduced || Motion.often("overview", times = 4)) EnterTransition.None togetherWith ExitTransition.None
                            else (fadeIn(tween(160, easing = Motion.Out)) + scaleIn(tween(160, easing = Motion.Out), initialScale = 0.98f)) togetherWith fadeOut(tween(120, easing = Motion.In))
                        }, label = "overview") { on ->
                            if (on) Overview(ctx) { nav.overview = false } else kept.SaveableStateProvider("deck") { Deck(ctx) }
                        }
                    }
                    Screen.New -> NewScreen(ctx)
                    Screen.Settings -> SettingsScreen(ctx)
                    is Screen.SettingsSection -> SettingsSectionScreen(ctx, s.section)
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
                    is Screen.NewFile -> NewFileScreen(ctx, s.peer, s.folder)
                    is Screen.Terminal -> TerminalScreen(ctx, s.on)
                }
            }
        }
        // A question stops the world once its conversation is on screen; out of sight it waits, its
        // row marked 問 and its preview in red ink. The takeover wipes itself in and out.
        val asking = nav.open?.takeIf { top is Screen.Home && !nav.overview }
        Overlay(asking?.ask, still = true, hold = 300) { a ->
            Interrupt(a, asking?.let { listOf(it.where.ifEmpty { "This phone" }, it.name).joinToString(" · ") }.orEmpty()) { v -> asking?.let { t -> rt.view.send("answer", "tab" to t.id, "value" to v) } }
        }
        Overlay(rt.view.state.claim, still = true) { PairRequest(it, ctx) }
        Overlay(nav.usage) { id -> UsageSheet(rt.view.tab(id.ifEmpty { null }), ctx) { nav.usage = null } }
        Overlay(picker) { pk -> PickerSheet(pk) { picker = null } }
        Overlay(true.takeIf { nav.menu }) { MenuSheet(ctx, nav.open.takeIf { top is Screen.Home && !nav.overview }) { nav.menu = false } }
        Overlay(deck?.let { if (it.id.isEmpty()) it else rt.view.tab(it.id) }) { t -> ModelSheet(t, ctx) { deck = null } }
        Overlay(renaming) { r -> RenameSheet(r) { renaming = null } }
        Overlay(viewing) { gallery -> Viewer(gallery, ctx) { viewing = null } }
    } }
}

/**
 * Home, and the conversation on screen pushed over it: in from the right on the drawer curve over
 * 280 ms (cut under reduced motion), back with the chevron, the system's back or a swipe from the
 * left edge. There is no sideways paging between conversations (DESIGN.md, "Phones and narrow Web").
 */
@Composable
private fun Deck(c: Ctx) {
    val open = c.nav.open?.id
    val reduced = LocalReducedMotion.current
    val saved = rememberSaveableStateHolder() // each conversation's scroll and draft, while Home shows
    val focus = LocalFocusManager.current
    var homeFocused by remember { mutableStateOf(false) }
    LaunchedEffect(open) { if (open != null && homeFocused) focus.clearFocus() }
    Box(Modifier.fillMaxSize()) {
        // Home stays under the conversation, so going back shows it at once; out of TalkBack's and the keyboard's reach meanwhile.
        Column(Modifier.fillMaxSize().background(p.side).onFocusChanged { homeFocused = it.hasFocus }.then(if (open != null) Modifier.clearAndSetSemantics {} else Modifier)) { Home(c) }
        AnimatedContent(open, Modifier.fillMaxSize(), transitionSpec = {
            val drawer = tween<IntOffset>(280, easing = Motion.Drawer)
            when {
                reduced || initialState != null && targetState != null -> EnterTransition.None togetherWith ExitTransition.None
                targetState != null -> slideInHorizontally(drawer) { it } togetherWith ExitTransition.None
                else -> EnterTransition.None togetherWith slideOutHorizontally(drawer) { it }
            }
        }, label = "conversation") { id ->
            c.v.tab(id)?.let { t ->
                saved.SaveableStateProvider(t.id) { Column(Modifier.fillMaxSize().edgeBack(c.nav::leave).background(p.panel)) { Chat(c, t) } }
            }
        }
    }
}

/**
 * A sideways swipe that nothing under it took (a code block or the image viewer scrolls sideways)
 * is no tap on the row it crossed either: with no paging between conversations, it does nothing.
 */
fun Modifier.sidewaysInert() = pointerInput(Unit) {
    awaitEachGesture {
        val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
        var sideways = false
        var taken = false
        while (true) {
            val change = awaitPointerEvent(PointerEventPass.Initial).changes.firstOrNull { it.id == down.id } ?: return@awaitEachGesture
            if (!change.pressed) { if (sideways && !taken) change.consume(); return@awaitEachGesture }
            val d = change.position - down.position
            if (!sideways && d.getDistance() > viewConfiguration.touchSlop) {
                if (kotlin.math.abs(d.x) <= kotlin.math.abs(d.y)) return@awaitEachGesture
                sideways = true
            }
            // The same move once what is under it has had it: taken if it scrolled.
            if (awaitPointerEvent(PointerEventPass.Final).changes.any { it.id == down.id && it.isConsumed }) taken = true
        }
    }
}

/**
 * Back by a swipe from the left edge: a drag that starts within 24dp of it and goes right pulls the
 * screen along; past a third of the width, or flicked, it lets go and [back] runs, else it springs
 * back. A tap by the edge (the chevron) stays a tap; a sideways swipe anywhere else does nothing.
 */
@Composable
fun Modifier.edgeBack(back: () -> Unit): Modifier {
    val x = remember { mutableFloatStateOf(0f) }
    val scope = rememberCoroutineScope()
    val reduced = LocalReducedMotion.current
    val latest by rememberUpdatedState(back)
    return pointerInput(reduced) {
        val slop = viewConfiguration.touchSlop
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
            if (down.position.x > 24.dp.toPx()) return@awaitEachGesture
            val speed = androidx.compose.ui.input.pointer.util.VelocityTracker().apply { addPosition(down.uptimeMillis, down.position) }
            var pulling = false
            while (true) {
                val change = awaitPointerEvent(PointerEventPass.Initial).changes.firstOrNull { it.id == down.id } ?: return@awaitEachGesture
                speed.addPosition(change.uptimeMillis, change.position)
                val d = change.position - down.position
                if (!pulling) {
                    if (!change.pressed) return@awaitEachGesture
                    if (d.getDistance() < slop) continue
                    if (d.x <= kotlin.math.abs(d.y)) return@awaitEachGesture
                    pulling = true
                }
                change.consume()
                x.floatValue = d.x.coerceAtLeast(0f)
                if (!change.pressed) break
            }
            val width = size.width.toFloat()
            val go = x.floatValue > width / 3 || speed.calculateVelocity().x > 1000.dp.toPx()
            scope.launch {
                if (!reduced) animate(x.floatValue, if (go) width else 0f, animationSpec = tween(if (go) 220 else 180, easing = if (go) Motion.Drawer else Motion.Out)) { v, _ -> x.floatValue = v }
                // Gone: it stays off to the right while it leaves; back where it was if it did not.
                if (go) { latest(); delay(400) }
                x.floatValue = 0f
            }
        }
    }.graphicsLayer { translationX = x.floatValue }
}

/**
 * Keeps the last value on screen while it animates away: a sheet's scrim fades in 160 ms and out in
 * 120 ms; [still] content animates itself, held [hold] ms after its value goes so it can leave.
 */
@Composable
private fun <V : Any> Overlay(value: V?, still: Boolean = false, hold: Int = 0, content: @Composable AnimatedVisibilityScope.(V) -> Unit) {
    var last by remember { mutableStateOf(value) }
    if (value != null) last = value
    val reduced = LocalReducedMotion.current
    AnimatedVisibility(value != null,
        enter = if (still || reduced) EnterTransition.None else fadeIn(tween(160, easing = Motion.Out)),
        exit = when {
            reduced -> ExitTransition.None
            still -> if (hold > 0) fadeOut(tween(60, delayMillis = hold)) else ExitTransition.None
            else -> fadeOut(tween(120, easing = Motion.In))
        }) { last?.let { content(it) } }
}

@Composable
fun AnimatedVisibilityScope.PickerSheet(pk: Picker, dismiss: () -> Unit) = Sheet(dismiss, key = "picker") {
    // A choice needs the whole sheet: the keyboard goes away when one opens.
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(Unit) { keyboard?.hide() }
    T(pk.title.replaceFirstChar(Char::uppercaseChar), Modifier.padding(start = 20.dp, end = 20.dp, top = 12.dp, bottom = 6.dp), size = Size.Secondary, color = p.meta, lines = 1)
    // Closed before its choice runs, so a choice may open the next sheet (a confirmation).
    LazyColumn(Modifier.heightIn(max = 440.dp), state = rememberLazyListState((pk.options.indexOf(pk.selected) - 2).coerceAtLeast(0)), contentPadding = PaddingValues(horizontal = 8.dp)) {
        itemsIndexed(pk.options) { n, o ->
            val sel = o == pk.selected
            Row(Modifier.fillMaxWidth().clip(Pane).background(if (sel) p.recessed else Color.Transparent).press { dismiss(); pk.pick(o) }.padding(horizontal = 12.dp, vertical = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                pk.hues.getOrNull(n)?.let { h ->
                    Diamond(hue(h), 9.dp)
                    Spacer(Modifier.width(10.dp))
                }
                T(o, Modifier.weight(1f), size = Size.Reading, weight = if (sel) Strong else Regular, lines = 1)
                if (sel) Dot(p.fg)
            }
        }
    }
    Spacer(Modifier.height(10.dp))
}

/**
 * The menu of the conversation on screen: rename it, its terminal, files and usage; then the
 * machine it runs on, and Settings. On Home it is the grid button's: Overview, Usage, Settings and
 * the devices, then this phone's own.
 */
@Composable
fun AnimatedVisibilityScope.MenuSheet(c: Ctx, t: Tab?, dismiss: () -> Unit) = Sheet(dismiss, key = "menu") {
    val v = c.v
    val peer = t?.peer ?: v.state.self
    @Composable fun Section(name: String) = T(name, Modifier.padding(start = 20.dp, end = 20.dp, top = 16.dp, bottom = 4.dp), size = Size.Secondary, color = p.meta, lines = 1)
    @Composable fun Item(name: String, meta: String = "", act: () -> Unit) =
        Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp).clip(Pane).press { dismiss(); act() }.padding(horizontal = 12.dp, vertical = 12.dp), verticalAlignment = Alignment.CenterVertically) {
            T(name, Modifier.weight(1f), size = Size.Reading, lines = 1)
            T(meta, Modifier.padding(start = 16.dp).widthIn(max = 220.dp), size = Size.Secondary, color = p.meta, lines = 1, mono = true)
        }
    if (t != null) {
        // As the conversation's header: the title with nothing in front, the device diamond under it.
        Column(Modifier.padding(start = 20.dp, end = 20.dp, top = 12.dp, bottom = 6.dp)) {
            T(t.name, size = Size.Title, weight = Strong, lines = 1)
            Row(verticalAlignment = Alignment.CenterVertically) {
                Diamond(hue(v.hue(t.peer)), 8.dp)
                Spacer(Modifier.width(8.dp))
                T(listOf(t.where.ifEmpty { "This phone" }, t.model.substringAfter('/')).filter(String::isNotEmpty).joinToString(" · "), size = Size.Secondary, color = p.meta, lines = 1)
            }
        }
        Item("Rename") { c.rename(Rename(t.title) { name -> v.send("rename", "tab" to t.id, "name" to name) }) }
        Item("Terminal", tidy(t.cwd)) { c.nav.go(Screen.Terminal(t)) }
        Item("Usage") { c.usage(t) }
    } else {
        Spacer(Modifier.height(6.dp))
        val loaded = v.state.tabs.size
        Item("Overview", if (loaded > 0) "$loaded" else "") { c.nav.overview = true }
        val usage = homeUsage(v)
        Item("Usage", usage?.second?.let(::headline)?.let { "${kotlin.math.round(100 - it.left).toInt()}%" }.orEmpty()) { c.nav.usage = usage?.first?.id.orEmpty() }
        Item("Settings") { c.nav.go(Screen.Settings) }
        val others = v.home.machines.count { !it.self }
        Item("Devices", if (others == 0) "pair one" else "$others paired") { c.nav.go(Screen.Mitosis) }
    }
    Section(if (peer == v.state.self) "This phone" else v.machine(peer)?.name ?: "Its machine")
    Item("Files") { c.nav.go(Screen.Files(peer)) }
    Item("Providers") { c.nav.go(Screen.Providers(peer)) }
    Item("Plugins") { c.nav.go(Screen.Plugins(peer)) }
    Item("MCP servers") { c.nav.go(Screen.Mcp(peer)) }
    if (t == null) Item("Terminal") { c.nav.go(Screen.Terminal()) }
    if (t != null) {
        Section("Orb")
        Item("Settings") { c.nav.go(Screen.Settings) }
        Item("Devices", v.state.summary) { c.nav.go(Screen.Mitosis) }
    }
    Spacer(Modifier.height(12.dp))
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
                        .clip(Pane)
                        .background(Color(0x99000000))
                        .padding(horizontal = 12.dp, vertical = 6.dp),
                ) {
                    T("${pagerState.currentPage + 1} / ${gallery.refs.size}", size = Size.Secondary, weight = Medium, color = Color.White)
                }
            } else {
                Spacer(Modifier.width(1.dp))
            }
            Box(
                Modifier
                    .size(36.dp)
                    .clip(Pane)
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

/** Clamps a tab index into [0, count - 1], or returns -1 when no tabs are open. */
internal fun clampTabIndex(index: Int, count: Int): Int = if (count <= 0) -1 else index.coerceIn(0, count - 1)

/** Wraps a keyboard step across Home (0) and [tabCount] open tabs. */
internal fun stepPageIndex(currentPage: Int, by: Int, tabCount: Int): Int {
    val total = (tabCount + 1).coerceAtLeast(1)
    return ((currentPage + by) % total + total) % total
}

internal fun hasRequestedPermission(context: android.content.Context, permission: String): Boolean = runCatching {
    val info = context.packageManager.getPackageInfo(context.packageName, android.content.pm.PackageManager.GET_PERMISSIONS)
    info.requestedPermissions?.contains(permission) == true
}.getOrDefault(false)

/** A long-pressed row's name, in a field over the list; done saves it, outside or back leaves it. */
@Composable
fun AnimatedVisibilityScope.RenameSheet(r: Rename, dismiss: () -> Unit) = Sheet(dismiss, key = "rename") {
    var value by remember { mutableStateOf(TextFieldValue(r.title, TextRange(0, r.title.length))) }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    fun done() { value.text.trim().takeIf { it.isNotEmpty() && it != r.title }?.let(r.apply); dismiss() }
    T("Rename", Modifier.padding(start = 20.dp, top = 12.dp), size = Size.Secondary, color = p.meta)
    Row(Modifier.padding(start = 20.dp, end = 12.dp, top = 10.dp, bottom = 16.dp), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.weight(1f).clip(Pane).background(p.recessed).padding(horizontal = 12.dp, vertical = 10.dp)) {
            BasicTextField(value, { value = it }, Modifier.fillMaxWidth().focusRequester(focus), textStyle = type(Size.Reading, p.fg, Medium), singleLine = true, cursorBrush = SolidColor(p.amber),
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done), keyboardActions = KeyboardActions(onDone = { done() }))
        }
        Spacer(Modifier.width(8.dp)); Btn("Save", inverted = true) { done() }
    }
}
