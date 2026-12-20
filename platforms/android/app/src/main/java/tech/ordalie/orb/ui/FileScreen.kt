package tech.ordalie.orb.ui

import android.content.Context
import android.graphics.BitmapFactory
import android.util.Base64
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.isShiftPressed
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.layout.positionInParent
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.OffsetMapping
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.input.TransformedText
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.em
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import tech.ordalie.orb.core.FsEntry
import tech.ordalie.orb.core.FsFile
import tech.ordalie.orb.core.FsList
import tech.ordalie.orb.core.FsMatch
import tech.ordalie.orb.core.View

private val IMAGE_EXTS = setOf("png", "jpg", "jpeg", "gif", "webp", "bmp", "svg", "ico", "heic")
private val VIDEO_EXTS = setOf("mp4", "mov", "webm", "mkv", "avi", "m4v")
private val CODE_EXTS = setOf(
    "kt", "kts", "go", "ts", "tsx", "js", "jsx", "py", "rs", "c", "h", "cpp", "hpp", "java",
    "swift", "rb", "php", "sh", "bash", "zsh", "json", "yaml", "yml", "toml", "xml", "html",
    "css", "scss", "sql", "proto", "gradle", "md",
)

@Composable
private fun EntryIcon(name: String, dir: Boolean) {
    if (dir) {
        FolderIcon(p.fg, size = 15.dp)
        return
    }
    val ext = name.substringAfterLast('.', "").lowercase()
    when {
        ext in IMAGE_EXTS -> ImageIcon(p.meta, size = 15.dp)
        ext in VIDEO_EXTS -> VideoIcon(p.meta, size = 15.dp)
        ext in CODE_EXTS -> CodeIcon(p.meta, size = 15.dp)
        else -> FileIcon(p.meta, size = 15.dp)
    }
}

private fun formatBytes(bytes: Long): String = when {
    bytes < 1024L -> "$bytes B"
    bytes < 1024L * 1024L -> "%.1f KB".format(java.util.Locale.ROOT, bytes / 1024.0)
    else -> "%.1f MB".format(java.util.Locale.ROOT, bytes / (1024.0 * 1024.0))
}

/** A device's files as their screens title them. */
private fun filesTitle(c: Ctx, peer: String) =
    if (peer == "mitosis") "shared files" else c.v.machine(peer)?.name ?: if (peer == c.v.state.self) "this phone" else "files"

private fun folderLabel(peer: String, folder: String) = tidy(folder).ifEmpty { if (peer == "mitosis") "mitosis pack" else "/" }

/**
 * Clean Teenage Engineering file browser for any machine (`peer`) or the Mitosis shared file pack (`peer == "mitosis"`).
 */
@Composable
fun ColumnScope.FilesScreen(c: Ctx, peer: String, initialPath: String = "") {
    val isMitosis = peer == "mitosis"
    // Back from a file (or a new one) lands in the folder it was opened from.
    val opened = "$peer|$initialPath"
    var currentPath by remember(peer, initialPath) { mutableStateOf(c.nav.folders[opened] ?: initialPath) }
    SideEffect { c.nav.folders[opened] = currentPath }
    var listing by remember(peer, currentPath) { mutableStateOf<FsList?>(null) }
    var loading by remember(peer, currentPath) { mutableStateOf(true) }
    var error by remember(peer, currentPath) { mutableStateOf<String?>(null) }
    var refreshTick by remember { mutableIntStateOf(0) }
    var query by remember(peer) { mutableStateOf("") }
    var searching by remember(peer) { mutableStateOf(false) }
    var searchResults by remember(peer) { mutableStateOf<List<FsMatch>>(emptyList()) }
    var searchError by remember(peer) { mutableStateOf<String?>(null) }

    LaunchedEffect(peer, currentPath, refreshTick) {
        loading = true
        error = null
        val (res, err) = c.v.fsList(peer, currentPath)
        listing = res
        error = err
        loading = false
    }

    val title = filesTitle(c, peer)
    val shownPath = listing?.path?.ifEmpty { currentPath } ?: currentPath
    val sub = folderLabel(peer, shownPath)
    // `+ new` (⌘N here): an empty editor at once, in the folder on screen.
    val new = remember(peer, shownPath) { { c.nav.go(Screen.NewFile(peer, shownPath)) } }
    DisposableEffect(new) {
        c.nav.onNew = new
        onDispose { if (c.nav.onNew === new) c.nav.onNew = null }
    }

    LaunchedEffect(peer, shownPath, query) {
        val q = query.trim()
        if (q.isEmpty()) {
            searching = false
            searchResults = emptyList()
            searchError = null
            return@LaunchedEffect
        }
        searching = true
        delay(150)
        val (matches, err) = c.v.fsFind(peer, shownPath, q, limit = 40)
        searchResults = matches
        searchError = err
        searching = false
    }

    Header(
        title = title,
        sub = sub,
        back = c.nav::back,
        hue = if (isMitosis) 0 else c.v.hue(peer),
    ) {
        if (isMitosis) SharedIcon(p.meta, size = 15.dp)
        Btn("+ new", onClick = new)
    }

    Row(
        Modifier.fillMaxWidth()
            .padding(horizontal = Margin, vertical = 6.dp)
            .clip(Pane)
            .background(p.recessed)
            .padding(horizontal = 10.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        SearchIcon(p.meta, size = 15.dp)
        Box(Modifier.weight(1f)) {
            if (query.isEmpty()) T("find files…", size = Size.Ui, color = p.meta)
            BasicTextField(
                value = query,
                onValueChange = { query = it },
                modifier = Modifier.fillMaxWidth().semantics { contentDescription = "find files" },
                textStyle = type(Size.Ui, p.fg),
                singleLine = true,
                cursorBrush = SolidColor(p.fg),
            )
        }
        if (query.isNotEmpty()) {
            Box(
                Modifier.press { query = "" }.semantics { contentDescription = "clear search" }.padding(2.dp),
                contentAlignment = Alignment.Center,
            ) {
                CloseIcon(p.meta, size = 12.dp)
            }
        }
    }

    when {
        query.isNotBlank() -> {
            when {
                searching && searchResults.isEmpty() -> Column(
                    Modifier.weight(1f).fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    TelemetryLoader(p.mute, size = 16.dp)
                    T("searching…", label = true, color = p.meta)
                }
                searchError != null && searchResults.isEmpty() -> Column(
                    Modifier.weight(1f).fillMaxWidth().padding(horizontal = Margin),
                    verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    T(searchError!!, size = Size.Ui, color = failInk())
                }
                else -> LazyColumn(Modifier.weight(1f).fillMaxWidth().padding(horizontal = Margin)) {
                    if (searchResults.isEmpty()) {
                        item(key = "no-matches") {
                            Box(Modifier.fillMaxWidth().padding(vertical = 32.dp), contentAlignment = Alignment.Center) {
                                T("no matches", label = true, color = p.meta)
                            }
                        }
                    } else {
                        items(searchResults, key = { (if (it.dir) "d:" else "f:") + it.path }) { m ->
                            Row(
                                Modifier.fillMaxWidth().press {
                                    if (m.dir) {
                                        query = ""
                                        currentPath = m.path
                                    } else {
                                        c.nav.go(Screen.File(peer, m.path))
                                    }
                                }.padding(vertical = 11.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                EntryIcon(m.name, m.dir)
                                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                    T(
                                        if (m.dir) "${m.name}/" else m.name,
                                        size = Size.Item,
                                        weight = if (m.dir) Medium else Regular,
                                        color = p.fg,
                                        lines = 1,
                                    )
                                    val rel = m.rel.ifEmpty { m.path }
                                    if (rel != m.name) {
                                        T(rel, size = Size.Caption, color = p.meta, lines = 1)
                                    }
                                }
                                if (m.dir) {
                                    ChevronIcon(IconDir.Right, p.meta, size = 12.dp)
                                } else {
                                    T(formatBytes(m.size), size = Size.Caption, color = p.meta)
                                }
                            }
                            Rule()
                        }
                    }
                }
            }
        }
        loading && listing == null -> Column(
            Modifier.weight(1f).fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            TelemetryLoader(p.mute, size = 16.dp)
            T("loading…", label = true, color = p.meta)
        }
        error != null && listing == null -> Column(
            Modifier.weight(1f).fillMaxWidth().padding(horizontal = Margin),
            verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            T(error!!, size = Size.Ui, color = failInk())
            Btn("retry") { refreshTick++ }
        }
        else -> {
            val l = listing
            val entries = l?.entries.orEmpty().sortedWith(compareByDescending<FsEntry> { it.dir }.thenBy { it.name.lowercase() })
            val hasParent = l != null && l.parent.isNotEmpty() && l.parent != l.path
            LazyColumn(Modifier.weight(1f).fillMaxWidth().padding(horizontal = Margin)) {
                if (hasParent) {
                    val parentPath = l.parent
                    item(key = "..") {
                        Row(
                            Modifier.fillMaxWidth().press { currentPath = parentPath }.padding(vertical = 12.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            T("..", Modifier.weight(1f), size = Size.Item, weight = Medium, color = p.meta)
                        }
                        Rule()
                    }
                }
                if (entries.isEmpty()) {
                    item(key = "empty") {
                        Box(Modifier.fillMaxWidth().padding(vertical = 32.dp), contentAlignment = Alignment.Center) {
                            T(if (isMitosis) "no shared files yet" else "empty folder", label = true, color = p.meta)
                        }
                    }
                } else {
                    items(entries, key = { (if (it.dir) "d:" else "f:") + it.name }) { entry ->
                        val full = joinPath(shownPath, entry.name)
                        Row(
                            Modifier.fillMaxWidth().press {
                                if (entry.dir) currentPath = full else c.nav.go(Screen.File(peer, full))
                            }.padding(vertical = 12.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            EntryIcon(entry.name, entry.dir)
                            T(
                                if (entry.dir) "${entry.name}/" else entry.name,
                                Modifier.weight(1f),
                                size = Size.Item,
                                weight = if (entry.dir) Medium else Regular,
                                color = p.fg,
                                lines = 1,
                            )
                            if (entry.git.isNotEmpty()) {
                                T(entry.git, size = Size.Caption, weight = Strong, color = p.amber, mono = true)
                            }
                            if (entry.dir) {
                                ChevronIcon(IconDir.Right, p.meta, size = 12.dp)
                            } else {
                                T(formatBytes(entry.size), size = Size.Caption, color = p.meta)
                            }
                        }
                        Rule()
                    }
                }
            }
        }
    }
}


/** A device's files through the view, as the editor asks for them. */
private fun viewDisk(v: View, peer: String) = object : Disk {
    override suspend fun names(dir: String) = v.fsList(peer, dir).first?.entries?.map { it.name }.orEmpty()
    override suspend fun read(path: String) = v.fsRead(peer, path).let { (f, err) -> f?.takeIf { !it.binary }?.let { it.content to it.modTime } to err }
    override suspend fun write(path: String, content: String, modTime: Long) = v.fsWrite(peer, path, content, modTime)
}

/** A file on [peer] (a machine, or `mitosis` for the shared pack): text opens in the editor, a picture shows, another binary file says what it is. */
@Composable
fun ColumnScope.FileScreen(c: Ctx, peer: String, path: String) {
    var file by remember(peer, path) { mutableStateOf<FsFile?>(null) }
    var error by remember(peer, path) { mutableStateOf<String?>(null) }
    var loadTick by remember { mutableIntStateOf(0) }
    LaunchedEffect(peer, path, loadTick) {
        error = null
        val (res, err) = c.v.fsRead(peer, path)
        file = res
        error = err ?: "could not read it".takeIf { res == null }
    }
    val f = file
    val folder = path.substringBeforeLast('/', "")
    if (f != null && !f.binary) return Editor(c, peer, folder, path, f.content, f.modTime)
    Header(path.substringAfterLast('/').ifEmpty { path }, "${filesTitle(c, peer)} · ${folderLabel(peer, folder)}", c.nav::back, if (peer == "mitosis") 0 else c.v.hue(peer))
    when {
        f == null && error == null -> Column(
            Modifier.weight(1f).fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            TelemetryLoader(p.mute, size = 16.dp)
            T("loading…", label = true, color = p.meta)
        }
        f == null -> Column(
            Modifier.weight(1f).fillMaxWidth().padding(horizontal = Margin),
            verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            T(error.orEmpty(), size = Size.Ui, color = failInk())
            Btn("retry") { loadTick++ }
        }
        else -> {
            val imageBitmap = remember(f.content, f.mime) {
                if (f.mime.startsWith("image/") && f.content.isNotEmpty()) {
                    runCatching {
                        val bytes = Base64.decode(f.content, Base64.DEFAULT)
                        BitmapFactory.decodeByteArray(bytes, 0, bytes.size)?.asImageBitmap()
                    }.getOrNull()
                } else null
            }
            Box(Modifier.weight(1f).fillMaxWidth().padding(Margin), contentAlignment = Alignment.Center) {
                if (imageBitmap != null) {
                    Image(bitmap = imageBitmap, contentDescription = f.name, modifier = Modifier.fillMaxSize(), contentScale = ContentScale.Fit)
                } else {
                    T("binary file · ${f.mime.ifEmpty { "unknown" }} · ${formatBytes(f.size)}", size = Size.Ui, color = p.meta)
                }
            }
        }
    }
}

/** `+ new`: an empty editor at once in [folder] on [peer], the cursor in the text and the keyboard up. */
@Composable
fun ColumnScope.NewFileScreen(c: Ctx, peer: String, folder: String) = Editor(c, peer, folder, null, "", 0L)

private val TextFieldValue.edit get() = Edit(text, selection.start, selection.end)
private fun Edit.toValue() = TextFieldValue(text, TextRange(start, end))

/** Prose sizes: Orb Sans 15 with room between lines; code in Term Curly 13. */
private val ProseSize = 15.sp
private val CodeSize = 13.sp

/**
 * The editor (docs/DESIGN.md, "Files and the editor"): a draft ([path] null, in [folder]) or an open
 * file, written by its [Doc] with no save button; Markdown lightly styled as it is typed, code with
 * line numbers; ⏎ continues lists and indentation; a row of keys over the keyboard while it types.
 */
@Composable
private fun ColumnScope.Editor(c: Ctx, peer: String, folder: String, path: String?, text: String, modTime: Long) {
    val pal = p
    val scope = rememberCoroutineScope()
    val disk = remember(peer) { viewDisk(c.v, peer) }
    // What could not be written when this file (or a draft here) was last left comes back, to write again.
    val held = remember { Doc.held.remove(Doc.key(peer, path, folder)) }
    val doc = remember { Doc(c.rt.scope, disk, peer, folder, path, held?.second?.takeIf { path != null } ?: modTime, text) }
    // Each file reopens with the cursor where it was left.
    val cursors = remember { c.context.getSharedPreferences("orb-cursors", Context.MODE_PRIVATE) }
    // Never equal to what it was: each change, even to the same text, redraws the field, which is when
    // the field brings its own copy of the text up to date (and [seen] with it, below).
    var value by remember {
        val start = held?.first ?: text
        mutableStateOf(TextFieldValue(start, TextRange(path?.let { cursors.getInt("$peer|$it", 0) }?.coerceIn(0, start.length) ?: 0)), neverEqualPolicy())
    }
    // The field's own copy of the text, which it types into: what it last handed back, or what it was last drawn with.
    val seen = remember { arrayOf(value) }
    LaunchedEffect(Unit) { if (held != null) doc.typed(value.text) }
    // A draft's name: typed, or (empty) the one its first line suggests, `-2` when the folder has it.
    var name by remember { mutableStateOf(TextFieldValue("")) }
    var taken by remember { mutableStateOf(emptyList<String>()) }
    LaunchedEffect(Unit) { if (path == null) taken = disk.names(folder) }
    val suggestion = uniqueName(suggestName(value.text), taken)
    val fileName = doc.path?.substringAfterLast('/') ?: draftTarget(folder, name.text, suggestion).second
    val prose = isProse(fileName)
    val unit = remember(prose) { indentUnit(value.text, if (prose) "  " else "    ") }

    val focus = remember { FocusRequester() }
    var focused by remember { mutableStateOf(false) }
    val focusManager = LocalFocusManager.current
    LaunchedEffect(Unit) { if (path == null) { withFrameNanos {}; runCatching { focus.requestFocus() } } }

    fun leave() {
        doc.leave(value.text, name.text)
        doc.path?.let { cursors.edit().putInt("$peer|$it", value.selection.start).apply() }
    }
    // Written when left: back, another conversation, the app going to the background, ⌘S.
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) { leave() }
    DisposableEffect(Unit) {
        val save = { leave() }
        c.nav.onSave = save
        onDispose { if (c.nav.onSave === save) c.nav.onSave = null; leave() }
    }

    fun set(next: TextFieldValue) {
        val changed = next.text != value.text
        value = next
        if (changed) doc.typed(next.text)
    }
    fun change(new: TextFieldValue) {
        val before = value.edit
        // Typed into an older copy (keys faster than frames after ⏎ in a list): typed into the text as it is.
        val got = if (seen[0].text == value.text) new else rebase(seen[0].edit, new.edit, before).toValue()
        seen[0] = new
        val e = if (typedNewline(before, got.edit)) (if (prose) continueList(before) else autoIndent(before, unit)) else null
        set(e?.toValue() ?: got)
    }
    fun onKey(k: String) {
        val e = value.edit
        set(when (k) {
            "⇥" -> indent(e, unit, lines = prose && onListItem(e))
            "⇧⇥" -> outdent(e, unit)
            "#" -> if (prose) heading(e) else insert(e, "#")
            "-" -> if (prose) dash(e) else insert(e, "-")
            "`" -> if (prose) tick(e) else insert(e, "`")
            "[ ]" -> if (prose) task(e) else insert(e, "[]", back = 1)
            "←" -> move(e, -1)
            else -> move(e, 1)
        }.toValue())
    }

    val device = when (peer) {
        "mitosis" -> "another device"
        c.v.state.self -> "this phone"
        else -> c.v.machine(peer)?.name ?: "another device"
    }
    EditorHeader(c, peer, doc.path?.substringBeforeLast('/', "") ?: folder, doc, device,
        reload = { scope.launch { doc.reload()?.let { set(TextFieldValue(it, TextRange(value.selection.start.coerceAtMost(it.length)))) } } },
        keepMine = { doc.keepMine(value.text) })

    val scroll = rememberScrollState()
    val density = LocalDensity.current
    var viewport by remember { mutableIntStateOf(0) }
    var fieldTop by remember { mutableFloatStateOf(0f) }
    var layout by remember { mutableStateOf<TextLayoutResult?>(null) }
    // An opened file shows where its cursor was left.
    var placed by remember { mutableStateOf(path == null) }
    LaunchedEffect(layout, viewport) {
        val l = layout ?: return@LaunchedEffect
        if (placed || viewport == 0) return@LaunchedEffect
        placed = true
        val y = fieldTop + l.getCursorRect(value.selection.start.coerceIn(0, l.layoutInput.text.length)).top
        scroll.scrollTo((y - viewport / 3f).toInt().coerceAtLeast(0))
    }
    val ext = fileName.substringAfterLast('.', "")
    val look = remember(pal, prose, ext) {
        VisualTransformation { t ->
            TransformedText(if (prose) styleMarkdown(t.text, pal) else styleCode(t.text, ext, pal), OffsetMapping.Identity)
        }
    }
    val style = if (prose) type(ProseSize, pal.fg).copy(lineHeight = 1.5.em) else mono(CodeSize, pal.fg)

    Column(
        Modifier.weight(1f).fillMaxWidth().onSizeChanged { viewport = it.height }.verticalScroll(scroll)
            .padding(start = if (prose) Margin else 8.dp, end = Margin, top = 2.dp, bottom = 24.dp),
    ) {
        NameLine(if (doc.path == null) name else null, suggestion, fileName, Modifier.padding(start = if (prose) 0.dp else 8.dp), set = { name = it }) { focus.requestFocus() }
        Spacer(Modifier.height(12.dp))
        val field = @Composable { modifier: Modifier ->
            val shown = value
            SideEffect { seen[0] = shown }
            BasicTextField(
                shown, ::change,
                // As tall as the screen at least, so a tap under the last line still lands in the text.
                modifier.heightIn(min = (with(density) { viewport.toDp() } - 72.dp).coerceAtLeast(0.dp)).focusRequester(focus).onFocusChanged { focused = it.isFocused }
                    // A keyboard's ⇥ indents here rather than moving focus away.
                    .onPreviewKeyEvent { e ->
                        if (e.key != Key.Tab) false
                        else { if (e.type == KeyEventType.KeyDown) onKey(if (e.isShiftPressed) "⇧⇥" else "⇥"); true }
                    }
                    .then(if (prose) Modifier.pointerInput(Unit) {
                        // A tap on a task's box ticks it, once the field has placed its cursor there.
                        awaitEachGesture {
                            val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
                            val up = waitForUpOrCancellation(PointerEventPass.Initial) ?: return@awaitEachGesture
                            if ((up.position - down.position).getDistance() > viewConfiguration.touchSlop) return@awaitEachGesture
                            if (up.uptimeMillis - down.uptimeMillis > viewConfiguration.longPressTimeoutMillis) return@awaitEachGesture
                            val at = layout?.getOffsetForPosition(up.position) ?: return@awaitEachGesture
                            scope.launch { withFrameNanos {}; toggleTask(value.text, at)?.let { set(value.copy(text = it)) } }
                        }
                    } else Modifier)
                    .semantics { contentDescription = "file editor" },
                textStyle = style,
                cursorBrush = SolidColor(pal.fg),
                visualTransformation = look,
                onTextLayout = { layout = it },
                keyboardOptions = if (prose) KeyboardOptions(capitalization = KeyboardCapitalization.Sentences)
                else KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false),
            )
        }
        Box(Modifier.onPlaced { fieldTop = it.positionInParent().y }) {
            if (prose) field(Modifier.fillMaxWidth())
            else Row {
                Gutter(value.text, layout, mono(CodeSize, pal.faint))
                field(Modifier.weight(1f))
            }
        }
    }
    if (focused) EditKeys(::onKey) { focusManager.clearFocus() }
}

/**
 * The editor's bar: back, the device and folder as Files names them, and how the file stands at
 * right (`saved` faint, `saving`); refused, why, in red ink, in place of the folder, and changed
 * elsewhere `changed on <device>: reload, or keep mine`.
 */
@Composable
private fun EditorHeader(c: Ctx, peer: String, folder: String, doc: Doc, device: String, reload: () -> Unit, keepMine: () -> Unit) =
    Row(Modifier.fillMaxWidth().heightIn(min = 56.dp).padding(start = 4.dp, end = Margin, top = 4.dp, bottom = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        IconButton("back", onClick = c.nav::back) { BackIcon(p.fg, size = 18.dp) }
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Diamond(hue(if (peer == "mitosis") 0 else c.v.hue(peer)))
                T(filesTitle(c, peer), Modifier.weight(1f, fill = false), size = Size.Title, weight = Strong, lines = 1)
            }
            val ink = p.ruptureInk
            when (doc.kept) {
                Kept.Changed -> Row(verticalAlignment = Alignment.CenterVertically) {
                    T("changed on $device: ", Modifier.weight(1f, fill = false), size = Size.Secondary, color = ink, lines = 1)
                    T("reload", Modifier.press(onClick = reload).padding(vertical = 4.dp), size = Size.Secondary, weight = Strong, color = ink, lines = 1)
                    T(", or ", size = Size.Secondary, color = ink, lines = 1)
                    T("keep mine", Modifier.press(onClick = keepMine).padding(vertical = 4.dp), size = Size.Secondary, weight = Strong, color = ink, lines = 1)
                }
                Kept.Failed -> T(doc.problem, size = Size.Secondary, color = ink, lines = 1)
                else -> T(folderLabel(peer, folder), size = Size.Secondary, color = p.meta, lines = 1)
            }
        }
        when (doc.kept) {
            Kept.Saved -> T("saved", size = Size.Secondary, color = p.faint, lines = 1)
            Kept.Saving -> T("saving", size = Size.Secondary, color = p.meta, lines = 1)
            else -> {}
        }
    }

/**
 * The file's name, a quiet line over its text: a draft's is editable ([name], empty while it follows
 * the [suggestion], which is filled in with its stem selected when the line is tapped); once written,
 * plain. ⏎ goes back to the text.
 */
@Composable
private fun NameLine(name: TextFieldValue?, suggestion: String, fileName: String, modifier: Modifier, set: (TextFieldValue) -> Unit, next: () -> Unit) {
    if (name == null) return T(fileName, modifier, size = Size.Ui, color = p.meta, lines = 1, mono = true)
    BasicTextField(
        name, set,
        modifier.fillMaxWidth().onFocusChanged {
            if (it.isFocused && name.text.isEmpty()) set(TextFieldValue(suggestion, TextRange(0, suggestion.lastIndexOf('.').takeIf { d -> d > 0 } ?: suggestion.length)))
            else if (!it.isFocused && name.text == suggestion) set(TextFieldValue(""))
        }.semantics { contentDescription = "file name" },
        textStyle = mono(Size.Ui, p.meta),
        singleLine = true,
        cursorBrush = SolidColor(p.fg),
        keyboardOptions = KeyboardOptions(autoCorrectEnabled = false, keyboardType = KeyboardType.Uri, imeAction = ImeAction.Next),
        keyboardActions = KeyboardActions(onNext = { next() }),
        decorationBox = { inner -> Box { if (name.text.isEmpty()) T(suggestion, size = Size.Ui, color = p.faint, lines = 1, mono = true); inner() } },
    )
}

/** Line numbers in `faint` beside code, one per line of the file however many rows it wraps to. */
@Composable
private fun Gutter(text: String, layout: TextLayoutResult?, style: TextStyle) {
    val numbers = remember(text, layout) {
        val fits = layout != null && layout.layoutInput.text.length == text.length
        buildString {
            var start = 0
            var n = 1
            while (true) {
                val end = text.indexOf('\n', start).let { if (it < 0) text.length else it }
                append(n)
                repeat(if (fits) layout!!.getLineForOffset(end) - layout.getLineForOffset(start) + 1 else 1) { append('\n') }
                if (end >= text.length) break
                start = end + 1
                n++
            }
        }.trimEnd('\n')
    }
    BasicText(numbers, Modifier.padding(end = 12.dp), style = style.copy(textAlign = TextAlign.End))
}

/**
 * The keys a phone keyboard lacks, in one row over it, as the app's keys: ⇥ ⇧⇥ # - ` [ ] ← →, and
 * `done`, which puts the keyboard away.
 */
@Composable
private fun EditKeys(press: (String) -> Unit, done: () -> Unit) =
    Row(Modifier.fillMaxWidth().background(p.panel).padding(horizontal = 8.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
        Row(Modifier.weight(1f).horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            for (k in listOf("⇥", "⇧⇥", "#", "-", "`", "[ ]", "←", "→")) EditKey(k) { press(k) }
        }
        Spacer(Modifier.width(8.dp))
        EditKey("done", onClick = done)
    }

@Composable
private fun EditKey(glyph: String, onClick: () -> Unit) =
    Box(Modifier.height(36.dp).defaultMinSize(minWidth = 38.dp).clip(Soft).background(p.recessed).press(onClick = onClick).padding(horizontal = 10.dp).semantics { contentDescription = glyph }, contentAlignment = Alignment.Center) {
        // Term Curly draws its arrows small: they take a larger size to read as the others.
        BasicText(glyph, style = mono(if (glyph.any { it in "⇥⇧←→" }) 19.sp else 15.sp, p.mute).copy(lineHeight = 1.em))
    }
