package tech.ordalie.orb.ui

import androidx.compose.animation.*
import androidx.compose.animation.core.*
import androidx.compose.foundation.*
import androidx.compose.foundation.interaction.DragInteraction
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.*
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.*
import kotlin.math.roundToInt
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first
import org.json.JSONObject
import tech.ordalie.orb.core.*

/** Conversation text, in sp. */
const val SIZE = 15f

/** A turn is one speaker's run: what the person said, or everything Orb said and did until the next one. */
private fun turns(rows: List<Row>): List<List<Row>> = buildList {
    var run = mutableListOf<Row>()
    for (r in rows) {
        if (r.kind == "you") { if (run.isNotEmpty()) add(run); add(listOf(r)); run = mutableListOf() } else run += r
    }
    if (run.isNotEmpty()) add(run)
}

@Composable
fun ColumnScope.Chat(c: Ctx, t: Tab) {
    val v = c.v
    val rows = v.rows[t.id].orEmpty()
    val hasLiveActivity = !collectTabActivity(t, rows).isEmpty
    Strip(t, v.word(t), hasLiveActivity, { c.usage(t) }) { c.nav.go(Screen.Terminal(t)) }
    var dismissedActing by remember(t.id) { mutableStateOf(false) }
    LaunchedEffect(t.acting) { if (!t.acting) dismissedActing = false }
    AnimatedVisibility(t.acting && !dismissedActing, enter = expandVertically(spring(stiffness = 400f)) + fadeIn(), exit = shrinkVertically() + fadeOut()) {
        PatternBlue(stop = { v.send("abort", "tab" to t.id) }, dismiss = { dismissedActing = true })
    }
    val turns = turns(rows)
    val lastRowLive = rows.lastOrNull()?.live == true
    // Anchored at the top, the list never moves on its own: what streams in follows only a reader at
    // the bottom. Scrolling away leaves them where they read until they come back down, or send. It
    // opens at its end, and only a scroll the reader ends there or away decides whether it follows.
    val list = rememberLazyListState(turns.size + if (t.earlier) 1 else 0, Int.MAX_VALUE)
    var follow by remember(t.id) { mutableStateOf(true) }
    LaunchedEffect(list) { list.interactionSource.interactions.collect { if (it is DragInteraction.Start) follow = false } }
    LaunchedEffect(list) { snapshotFlow { list.isScrollInProgress }.drop(1).collect { if (!it) follow = !list.canScrollForward } }
    LaunchedEffect(list) {
        snapshotFlow { list.canScrollForward to list.layoutInfo.totalItemsCount }.collect { (more, n) -> if (follow && more && n > 0) list.requestScrollToItem(n - 1, Int.MAX_VALUE) }
    }
    Box(Modifier.weight(1f).fillMaxWidth()) {
        // A thread still coming shows its loader at once; a loaded one only once its rows had time
        // to come, so an opening thread never flashes "ready".
        var waited by remember(t.id) { mutableStateOf(false) }
        LaunchedEffect(t.id) { delay(700); waited = true }
        val ghost by animateFloatAsState(if (turns.isEmpty() && (waited || !t.loaded || t.busy)) 1f else 0f, tween(400), label = "standby")
        if (ghost > 0f && turns.isEmpty()) Column(Modifier.fillMaxSize().alpha(ghost), Arrangement.spacedBy(10.dp, Alignment.CenterVertically), Alignment.CenterHorizontally) {
            if (t.busy && !hasLiveActivity) {
                WorkingCue(t.status.ifBlank { "working…" })
            } else if (!t.busy) {
                if (!t.loaded) TelemetryLoader(p.mute, size = 16.dp) else if (!t.asleep) Ordalie()
                T(t.empty, label = true, color = p.meta)
            }
        }
        // Items never slide: a streamed line would set every row around it moving.
        LazyColumn(Modifier.fillMaxSize(), list) {
            if (t.earlier) item(key = "earlier") {
                // Older messages load above; the ones read so far stay where they are.
                val shown = turns.size
                Box(Modifier.fillMaxWidth().press {
                    v.send("earlier", "tab" to t.id)
                    c.rt.scope.launch { snapshotFlow { turns(v.rows[t.id].orEmpty()).size }.first { it != shown }.let { list.scrollToItem((it - shown).coerceAtLeast(0)) } }
                }.padding(vertical = 12.dp), contentAlignment = Alignment.Center) {
                    T("earlier messages", size = 13.sp, weight = Medium, color = p.meta)
                }
            }
            itemsIndexed(turns, key = { _, b -> b.first().key }) { i, b ->
                // A held finger selects words, in what anyone said, with the system's copy and share.
                SelectionContainer(Modifier.animateItem(fadeInSpec = tween(280), placementSpec = null, fadeOutSpec = tween(160))) { Turn(b, first = i == 0, t, c) }
            }
            // Room under the last message, where the caret or working cue waits while Orb runs.
            item(key = "end") {
                Box(Modifier.fillMaxWidth().height(40.dp).padding(start = Margin, top = 6.dp)) {
                    if (t.streaming) Caret(Ink.Rupture, (SIZE * 0.55f).dp, (SIZE * 1.1f).dp)
                    else if (t.busy && !lastRowLive && !hasLiveActivity) WorkingCue(t.status.ifBlank { "working…" })
                }
            }
        }
        // Over the room under the last message, so the list never changes height as it comes and goes.
        androidx.compose.animation.AnimatedVisibility(t.status.isNotBlank(), Modifier.align(Alignment.BottomStart), enter = fadeIn(), exit = fadeOut()) {
            T(t.status, Modifier.fillMaxWidth().background(p.bg).padding(horizontal = Margin + 6.dp, vertical = 6.dp), size = 13.sp, color = p.meta, lines = 1)
        }
    }
    // What its plugins show beside it: the task list, a status, the last notice.
    t.slots.forEach { s -> Box(Modifier.padding(horizontal = Margin + 6.dp, vertical = 2.dp)) { Folded(s.lines.joinToString("\n"), if (s.alarm) Ink.Rupture else p.meta) } }
    LiveActivityBar(t, rows, modifier = Modifier.padding(horizontal = Margin + 2.dp))
    PromptBox(t, c, c.palette(t), placeholder = "Message…") { follow = true; c.send(t, it) }
}

/**
 * Under the bar, what matters while reading: the device when it is not this phone, its state, how
 * full its context is, its plan's window nearest the limit (all of them a tap away), what it cost;
 * at right, the terminal where it runs.
 */
@Composable
private fun Strip(t: Tab, word: String, hasLiveActivity: Boolean, usage: () -> Unit, terminal: () -> Unit) =
    Row(Modifier.fillMaxWidth().padding(start = Margin, end = 10.dp).height(28.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
        // The readings give way on a narrow phone, never the terminal: it is measured before them.
        Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            val showBusy = t.busy && !hasLiveActivity
            val label = word.ifEmpty { if (showBusy) "working" else "" }
            Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                if (showBusy || t.ask != null) Dot(color = if (t.ask != null) Ink.Rupture else p.fg, size = 5.dp, pulse = true)
                T(listOfNotNull(t.where.takeIf { t.remote }, label.ifEmpty { null }).joinToString(" · "), size = 13.sp, weight = Medium, color = if (showBusy) p.fg else p.meta, lines = 1)
            }
            // Context as a synchronisation rate, as Evangelion reads one out.
            if (t.context > 0) Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Gauge(t.context, 0.8)
                T("${(t.context * 100).roundToInt()}%", size = 13.sp, color = if (t.context > 0.8) Ink.Rupture else p.meta)
            }
            // 活動限界, the activity limit an EVA's battery counts down to: the plan's window nearest its end, and when it resets.
            t.usage?.windows?.minByOrNull { it.left }?.let { w ->
                val ink = if (w.left < 15) Ink.Rupture else p.meta
                val reset = if (w.resets > 0) " · " + java.text.SimpleDateFormat("HH:mm", java.util.Locale.getDefault()).format(w.resets) else ""
                Row(Modifier.press(onClick = usage), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    T("活動限界", size = Size.Label, color = ink)
                    T("${w.name} ${w.left.roundToInt()}%$reset", size = 13.sp, color = ink, lines = 1)
                }
            }
            if (t.cost > 0.0) T("$" + "%.2f".format(java.util.Locale.ROOT, t.cost), size = 13.sp, color = p.meta, lines = 1)
        }
        Box(Modifier.press(onClick = terminal).semantics { contentDescription = "terminal" }.padding(horizontal = 6.dp, vertical = 4.dp), contentAlignment = Alignment.Center) {
            TerminalIcon(p.fg, size = 18.dp)
        }
    }

/** What the person said sits at right on a soft ground (a peer's says it came by Mitosis); Orb
 *  just speaks, full width, its actions inline. */
@Composable
private fun Turn(rows: List<Row>, first: Boolean, t: Tab, c: Ctx) {
    val ctx = LocalContext.current
    val openFile: (String) -> Unit = { raw ->
        val resolved = when {
            raw.startsWith("/") || raw.startsWith("~") -> raw
            t.cwd.isNotEmpty() -> "${t.cwd.trimEnd('/')}/$raw"
            else -> raw
        }
        c.nav.go(Screen.File(t.peer, resolved))
    }
    val you = rows.singleOrNull()?.takeIf { it.kind == "you" }
    if (you != null) {
        val scope = rememberCoroutineScope()
        var editing by remember(you.key, you.entryId) { mutableStateOf(false) }
        var draft by remember(you.key, you.text) { mutableStateOf(you.text) }
        var saving by remember(you.key) { mutableStateOf(false) }
        var editError by remember(you.key) { mutableStateOf<String?>(null) }
        Column(
            Modifier.fillMaxWidth().padding(start = 48.dp, end = Margin, top = if (first) 12.dp else 28.dp, bottom = 16.dp),
            horizontalAlignment = Alignment.End,
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (you.via.isNotEmpty()) T("from a peer", size = Size.Label, color = Ink.Blue)
            Pictures(you.images, t, c)
            if (editing) {
                Column(
                    Modifier.fillMaxWidth()
                        .background(p.raised, RoundedCornerShape(8.dp))
                        .border(1.dp, p.fg.copy(alpha = 0.45f), RoundedCornerShape(8.dp))
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    BasicTextField(
                        value = draft,
                        onValueChange = { draft = it; editError = null },
                        modifier = Modifier.fillMaxWidth().semantics { contentDescription = "edit message" },
                        textStyle = type(SIZE.sp, p.fg),
                        cursorBrush = SolidColor(p.fg),
                    )
                    if (editError != null) T(editError!!, size = 12.sp, color = Ink.Rupture)
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End, verticalAlignment = Alignment.CenterVertically) {
                        Btn("cancel") { if (!saving) { editing = false; draft = you.text; editError = null } }
                        Spacer(Modifier.width(8.dp))
                        Btn("save", inverted = true) {
                            if (saving || draft.trim().isEmpty()) return@Btn
                            saving = true
                            editError = null
                            scope.launch {
                                val r = c.v.editMessage(t.id, you.entryId, draft.trim())
                                saving = false
                                if (r.error != null) editError = r.error else editing = false
                            }
                        }
                    }
                }
            } else if (you.text.isNotBlank()) {
                BasicText(
                    tokens(
                        you.text,
                        p.fg,
                        p.bg,
                        onLink = { openExternalLink(ctx, it) },
                        onFile = openFile,
                    ),
                    Modifier.background(p.recessed, RoundedCornerShape(8.dp))
                        .border(1.dp, p.rule.copy(alpha = 0.55f), RoundedCornerShape(8.dp))
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                    type(SIZE.sp, p.fg),
                )
            }
            if (!editing && (you.branches.size > 1 || you.entryId.isNotEmpty())) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    if (you.branches.size > 1) {
                        val total = you.branches.size
                        val current = you.branch.coerceIn(1, total)
                        val idx = current - 1
                        Row(
                            Modifier.clip(RoundedCornerShape(6.dp))
                                .background(p.recessed)
                                .border(1.dp, p.rule.copy(alpha = 0.65f), RoundedCornerShape(6.dp))
                                .padding(horizontal = 6.dp, vertical = 2.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            BranchIcon(p.meta, size = 12.dp)
                            Box(
                                Modifier.press {
                                    val prevId = you.branches[(idx - 1 + total) % total]
                                    c.v.switchBranch(t.id, prevId)
                                }.semantics { contentDescription = "previous branch" }.padding(horizontal = 4.dp, vertical = 2.dp),
                                contentAlignment = Alignment.Center,
                            ) {
                                ChevronIcon(IconDir.Left, p.fg, size = 12.dp)
                            }
                            T("$current / $total", size = 12.sp, weight = Medium, color = p.fg)
                            Box(
                                Modifier.press {
                                    val nextId = you.branches[(idx + 1) % total]
                                    c.v.switchBranch(t.id, nextId)
                                }.semantics { contentDescription = "next branch" }.padding(horizontal = 4.dp, vertical = 2.dp),
                                contentAlignment = Alignment.Center,
                            ) {
                                ChevronIcon(IconDir.Right, p.fg, size = 12.dp)
                            }
                        }
                    }
                    if (you.entryId.isNotEmpty()) {
                        Row(
                            Modifier.press { draft = you.text; editError = null; editing = true }
                                .padding(horizontal = 4.dp, vertical = 2.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            EditIcon(p.meta, size = 12.dp)
                            T("edit", size = 12.sp, color = p.meta)
                        }
                    }
                }
            }
        }
    } else Column(Modifier.fillMaxWidth().padding(start = Margin, end = Margin, top = 4.dp, bottom = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        rows.forEach { r ->
            when (r.kind) {
                "md" -> r.block?.let { Markdown(it, onFile = openFile) }
                "run" -> if (r.actions.size == 1) ActionView(r.actions[0], t, c) else Worked(r, t, c)
                "peer" -> r.exchange?.let { PeerExchangeView(it) }
                "note" -> Folded(r.text, if (r.alarm) Ink.Rupture else p.meta)
            }
            // What the tools showed the model stays in view, even while their run is folded.
            Pictures(r.images.takeIf { r.kind == "run" }.orEmpty(), t, c)
        }
    }
}

/** A lightweight inter-agent message (Mitosis peer or local subagent) on a quiet recessed surface. */
@Composable
private fun PeerExchangeView(ex: Exchange) = Column(Modifier.fillMaxWidth().animateContentSize()) {
    var open by remember { mutableStateOf(false) }
    val accent = when {
        ex.failed -> Ink.Rupture
        ex.scope == "peer" -> Ink.Blue
        else -> p.meta
    }
    Column(Modifier.fillMaxWidth().background(p.fg.copy(alpha = 0.045f), Soft).padding(horizontal = 10.dp, vertical = 7.dp), verticalArrangement = Arrangement.spacedBy(3.dp)) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            ArrowIcon(if (ex.dir == "in") IconDir.Left else IconDir.Right, accent, size = 12.dp)
            T(ex.who, size = Size.Label, color = p.fg, modifier = Modifier.weight(1f))
            if (ex.status.isNotEmpty()) T(ex.status, size = Size.Label, color = if (ex.failed) Ink.Rupture else p.meta)
        }
        if (ex.children.isNotEmpty()) {
            var inspectedChild by remember { mutableStateOf<Int?>(null) }
            Column(Modifier.fillMaxWidth().padding(top = 2.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                ex.children.forEachIndexed { idx, child ->
                    val expanded = inspectedChild == idx
                    val childState = when {
                        child.error -> "failed"
                        child.state.isNotBlank() -> child.state
                        ex.live -> "running"
                        else -> "completed"
                    }
                    val roleColor = if (childState.equals("failed", ignoreCase = true) || childState.equals("error", ignoreCase = true)) Ink.Rupture else p.fg
                    Column(
                        Modifier
                            .fillMaxWidth()
                            .press { inspectedChild = if (expanded) null else idx },
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.Top) {
                            ProcessStateBadge(childState)
                            T(child.agent.ifBlank { "subagent" }, size = Size.Label, weight = Strong, color = roleColor, lines = 1)
                            if (child.prompt.isNotBlank()) {
                                T(
                                    child.prompt,
                                    Modifier.weight(1f),
                                    size = Size.Label,
                                    color = p.mute,
                                    lines = if (expanded) Int.MAX_VALUE else 1,
                                )
                            }
                        }
                        if (expanded && child.step.isNotBlank()) {
                            T(child.step, Modifier.padding(start = 16.dp), size = 11.sp, color = p.meta, lines = Int.MAX_VALUE)
                        }
                    }
                }
            }
        } else if (ex.text.isNotBlank()) {
            BasicText(ex.text, style = type(SIZE.sp, p.fg))
        }
        if (ex.scope == "subagent" && (ex.reply.isNotBlank() || ex.steps.isNotBlank())) {
            val preview = if (open) "hide reply" else ex.reply.lineSequence().map { it.trim() }.firstOrNull { it.isNotEmpty() } ?: "view details"
            Row(Modifier.press { open = !open }, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                ArrowIcon(IconDir.Left, p.meta, size = 12.dp)
                T(preview, size = Size.Label, color = p.meta)
            }
            if (open) Column(Modifier.fillMaxWidth().background(p.fg.copy(alpha = 0.05f), Soft).padding(8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                if (ex.steps.isNotBlank()) BasicText(ex.steps, style = type(11f.sp, p.meta))
                if (ex.reply.isNotBlank()) BasicText(ex.reply, style = type(12.5f.sp, p.fg))
            }
        }
    }
}

/** A row of thumbnails, fetched small from the Orb; a tap opens the conversation's image gallery at that image. */
@Composable
private fun Pictures(images: List<String>, t: Tab, c: Ctx) {
    if (images.isNotEmpty()) Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        images.forEach { ref ->
            Picture(ref, 384, { c.image(t.id, ref, it) }, Modifier.height(112.dp).clip(Soft).press {
                val all = c.v.rows[t.id].orEmpty().flatMap { r ->
                    if (r.kind == "you" || r.kind == "run") r.images else emptyList()
                }
                val refs = if (all.isNotEmpty()) all else images
                val index = refs.indexOf(ref).coerceAtLeast(0)
                c.view(ImageGallery(t.id, refs, index))
            })
        }
    }
}

/** A run of actions folds into one line, as the TUI folds exploration, naming what runs now; it opens to the actions. */
@Composable
private fun Worked(r: Row, t: Tab, c: Ctx) = Column(Modifier.fillMaxWidth().animateContentSize()) {
    var open by remember { mutableStateOf(false) }
    val now = r.now.takeIf { !open && it.isNotBlank() }
    val rule = p.rule
    Box(Modifier.press { open = !open }) { ActionLine(if (r.live) "working" else "worked", listOfNotNull(r.what, now).joinToString(" · "), if (r.failed > 0) "${r.failed} failed" else "", live = r.live, failed = r.failed > 0, open = open) }
    if (open) Column(Modifier.padding(start = 5.dp).drawBehind { drawRect(rule, size = this.size.copy(width = 1.dp.toPx())) }.padding(start = 11.dp)) {
        r.actions.forEach { ActionView(it, t, c) }
    }
}

/** A thought or a tool call: one line that opens into a bounded, scrollable tray with its text, diff, or output. */
@Composable
private fun ActionView(a: Action, t: Tab, c: Ctx) = Column(Modifier.fillMaxWidth().animateContentSize()) {
    var open by remember { mutableStateOf(false) }
    var detail by remember { mutableStateOf<JSONObject?>(null) }
    LaunchedEffect(open, a.result, a.live) { if (open) detail = c.v.ask("detail", "tab" to t.id, "key" to a.key).obj }
    Box(Modifier.press { open = !open }) { ActionLine(a.verb, a.target, a.result, a.live, a.failed, open) }
    if (open) Panel(failed = a.failed) {
        val d = detail
        val diff = d?.optString("diff").orEmpty().trimEnd('\n')
        if (a.verb == "thought") BasicText(d?.optString("text").orEmpty().ifEmpty { "…" }, style = type((SIZE - 2).sp, p.mute))
        // An edit shows what it changed: muted ink over a soft tint per added/removed line.
        else if (diff.isNotEmpty()) Column(verticalArrangement = Arrangement.spacedBy(1.dp)) {
            diff.lines().forEach { line ->
                val ink = when { line.startsWith('+') -> hue(5); line.startsWith('-') -> Ink.Rupture; else -> p.meta }
                val bg = when { line.startsWith('+') -> ink.copy(alpha = 0.10f); line.startsWith('-') -> Ink.Rupture.copy(alpha = 0.10f); else -> Color.Transparent }
                BasicText(line, Modifier.fillMaxWidth().background(bg, Soft).padding(horizontal = 6.dp, vertical = 1.dp), style = type(12.sp, ink))
            }
        }
        else {
            val args = d?.optString("args").orEmpty()
            if (args.isNotBlank()) {
                if (!args.startsWith("$ ") && a.verb != "write") T("input", label = true, color = p.meta)
                BasicText(args, style = type(12.sp, p.mute))
                Rule(color = p.rule.copy(alpha = 0.6f))
            }
            BasicText(d?.optString("output") ?: "…", style = type(12.sp, if (a.failed) Ink.Rupture else p.mute))
        }
    }
}

/** What an action line opens onto: a quiet, height-capped scrollable tray under it. */
@Composable
private fun Panel(failed: Boolean = false, content: @Composable ColumnScope.() -> Unit) = Column(
    Modifier
        .padding(start = 16.dp, top = 4.dp, bottom = 4.dp)
        .fillMaxWidth()
        .heightIn(max = 260.dp)
        .clip(Pane)
        .background(p.raised, Pane)
        .border(1.dp, if (failed) Ink.Rupture.copy(alpha = 0.35f) else p.rule.copy(alpha = 0.7f), Pane)
        .verticalScroll(rememberScrollState())
        .padding(horizontal = 12.dp, vertical = 10.dp),
    verticalArrangement = Arrangement.spacedBy(6.dp), content = content,
)

/** Long errors fold to three lines; a tap opens them. */
@Composable
private fun Folded(text: String, color: Color) {
    var open by remember { mutableStateOf(false) }
    Box(Modifier.press { open = !open }.animateContentSize()) { T(text, size = 14.sp, color = color, lines = if (open) Int.MAX_VALUE else 3) }
}

private val TOKEN_RE = Regex("""(?<=^|\s)(/skill:[\w.-]+|@[^\s]+|#[\w-]+)""")
private val URL_RE = Regex("""(?<![@/\w])https?://[^\s<>"]+""")

/** Cited files, skills, references, and clickable bare URLs stay recognisable after sending. */
fun tokens(text: String, fg: Color, bg: Color, onLink: ((String) -> Unit)? = null, onFile: ((String) -> Unit)? = null): AnnotatedString = buildAnnotatedString {
    append(text)
    TOKEN_RE.findAll(text).forEach { m ->
        if (m.value[0] == '@' && onFile != null) {
            val filePath = m.value.drop(1)
            addLink(
                LinkAnnotation.Clickable(
                    tag = "file",
                    styles = TextLinkStyles(style = SpanStyle(textDecoration = TextDecoration.Underline)),
                    linkInteractionListener = LinkInteractionListener { onFile(filePath) },
                ),
                start = m.range.first,
                end = m.range.last + 1,
            )
        } else {
            addStyle(if (m.value[0] == '/') SpanStyle(color = bg, background = fg) else SpanStyle(textDecoration = TextDecoration.Underline), m.range.first, m.range.last + 1)
        }
    }
    URL_RE.findAll(text).forEach { m ->
        var url = m.value
        while (url.isNotEmpty()) {
            val last = url.last()
            val strip = when (last) {
                '.', ',', ';', ':', '!', '?', '\'', '>', ']', '}' -> true
                ')' -> url.count { it == ')' } > url.count { it == '(' }
                else -> false
            }
            if (!strip) break
            url = url.dropLast(1)
        }
        if (url.length > "https://".length || (url.startsWith("http://") && url.length > "http://".length)) {
            val start = m.range.first
            val end = start + url.length
            val clean = url
            addLink(
                LinkAnnotation.Url(
                    url = clean,
                    styles = TextLinkStyles(style = SpanStyle(textDecoration = TextDecoration.Underline)),
                    linkInteractionListener = onLink?.let { fn -> LinkInteractionListener { fn(clean) } },
                ),
                start = start,
                end = end,
            )
        }
    }
}

/** Another Orb is driving this phone. Blue fills space here and nowhere else. */
@Composable
fun PatternBlue(stop: () -> Unit, dismiss: (() -> Unit)? = null) = Column(Modifier.fillMaxWidth().background(Ink.Blue)) {
    Hazard(6.dp, Ink.Blue, Ink.Texte.copy(alpha = 0.5f))
    Column(Modifier.padding(horizontal = Margin, vertical = 14.dp)) { PatternBlueBody(stop, dismiss) }
}

@Composable
private fun PatternBlueBody(stop: () -> Unit, dismiss: (() -> Unit)? = null) {
    Stretch("PATTERN BLUE", 30.dp, Ink.Texte)
    T("パターン青 · another orb is driving", Modifier.padding(top = 6.dp), label = true, color = Ink.Texte.copy(alpha = 0.75f))
    Row(Modifier.fillMaxWidth().padding(top = 10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        T("A peer is prompting this phone", Modifier.weight(1f), color = Ink.Texte, weight = Medium)
        Btn("stop", inverted = true, color = Ink.Texte, on = Ink.Blue, onClick = stop)
        if (dismiss != null) {
            Box(Modifier.clip(Soft).press(onClick = dismiss).semantics { contentDescription = "close" }.padding(horizontal = 8.dp, vertical = 6.dp), contentAlignment = Alignment.Center) {
                CloseIcon(Ink.Texte, size = 14.dp)
            }
        }
    }
}
