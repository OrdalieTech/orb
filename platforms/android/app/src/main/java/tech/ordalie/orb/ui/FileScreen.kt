package tech.ordalie.orb.ui

import android.graphics.BitmapFactory
import android.util.Base64
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.launch
import tech.ordalie.orb.core.FsEntry
import tech.ordalie.orb.core.FsFile
import tech.ordalie.orb.core.FsList

private fun formatBytes(bytes: Long): String = when {
    bytes < 1024L -> "$bytes B"
    bytes < 1024L * 1024L -> "%.1f KB".format(java.util.Locale.ROOT, bytes / 1024.0)
    else -> "%.1f MB".format(java.util.Locale.ROOT, bytes / (1024.0 * 1024.0))
}

private fun joinFsPath(base: String, name: String): String = when {
    base.isEmpty() || base == "." -> name
    base.endsWith("/") -> "$base$name"
    else -> "$base/$name"
}

/**
 * Clean Teenage Engineering file browser for any machine (`peer`) or the Mitosis shared file pack (`peer == "mitosis"`).
 */
@Composable
fun ColumnScope.FilesScreen(c: Ctx, peer: String, initialPath: String = "") {
    val isMitosis = peer == "mitosis"
    val scope = rememberCoroutineScope()
    var currentPath by remember(peer, initialPath) { mutableStateOf(initialPath) }
    var listing by remember(peer, currentPath) { mutableStateOf<FsList?>(null) }
    var loading by remember(peer, currentPath) { mutableStateOf(true) }
    var error by remember(peer, currentPath) { mutableStateOf<String?>(null) }
    var refreshTick by remember { mutableIntStateOf(0) }
    var creating by remember { mutableStateOf(false) }
    var newName by remember { mutableStateOf("") }
    var createError by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(peer, currentPath, refreshTick) {
        loading = true
        error = null
        val (res, err) = c.v.fsList(peer, currentPath)
        listing = res
        error = err
        loading = false
    }

    val title = if (isMitosis) "shared files" else c.v.machine(peer)?.name ?: if (peer == c.v.state.self) "this phone" else "files"
    val shownPath = listing?.path?.ifEmpty { currentPath } ?: currentPath
    val sub = tidy(shownPath).ifEmpty { if (isMitosis) "mitosis pack" else "/" }

    Header(
        title = title,
        sub = sub,
        back = c.nav::back,
        hue = if (isMitosis) 0 else c.v.hue(peer),
    ) {
        if (isMitosis) {
            Btn("+ new", inverted = creating) {
                creating = !creating
                createError = null
            }
        }
    }

    if (isMitosis && creating) {
        Column(Modifier.fillMaxWidth().padding(horizontal = Margin, vertical = 6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Field(newName, "notes/note.md", Modifier.weight(1f)) { newName = it; createError = null }
                Spacer(Modifier.width(8.dp))
                Btn("create", inverted = true) {
                    val clean = newName.trim().trimStart('/')
                    if (clean.isEmpty()) return@Btn
                    val target = joinFsPath(shownPath, clean)
                    scope.launch {
                        val (_, err) = c.v.fsWrite("mitosis", target, "")
                        if (err != null) {
                            createError = err
                        } else {
                            creating = false
                            newName = ""
                            refreshTick++
                            c.nav.go(Screen.File("mitosis", target))
                        }
                    }
                }
            }
            if (createError != null) T(createError!!, size = 12.sp, color = Ink.Rupture)
        }
    }

    when {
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
            T(error!!, size = 14.sp, color = Ink.Rupture)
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
                            T("..", Modifier.weight(1f), size = 15.sp, weight = Medium, color = p.meta)
                        }
                        Rule(color = p.rule.copy(alpha = 0.5f))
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
                        val full = joinFsPath(shownPath, entry.name)
                        Row(
                            Modifier.fillMaxWidth().press {
                                if (entry.dir) currentPath = full else c.nav.go(Screen.File(peer, full))
                            }.padding(vertical = 12.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            T(
                                if (entry.dir) "${entry.name}/" else entry.name,
                                Modifier.weight(1f),
                                size = 15.sp,
                                weight = if (entry.dir) Medium else Regular,
                                color = p.fg,
                                lines = 1,
                            )
                            if (entry.git.isNotEmpty()) {
                                T(entry.git, size = 11.sp, weight = Strong, color = Ink.Blue)
                            }
                            if (entry.dir) {
                                ChevronIcon(IconDir.Right, p.meta, size = 12.dp)
                            } else {
                                T(formatBytes(entry.size), size = 12.sp, color = p.meta)
                            }
                        }
                        Rule(color = p.rule.copy(alpha = 0.45f))
                    }
                }
            }
        }
    }
}

/**
 * Clean Teenage Engineering file viewer / editor for any machine (`peer`) or Mitosis shared file pack.
 */
@Composable
fun ColumnScope.FileScreen(c: Ctx, peer: String, path: String) {
    val scope = rememberCoroutineScope()
    var file by remember(peer, path) { mutableStateOf<FsFile?>(null) }
    var content by remember(peer, path) { mutableStateOf("") }
    var savedContent by remember(peer, path) { mutableStateOf("") }
    var modTime by remember(peer, path) { mutableLongStateOf(0L) }
    var loading by remember(peer, path) { mutableStateOf(true) }
    var saving by remember(peer, path) { mutableStateOf(false) }
    var error by remember(peer, path) { mutableStateOf<String?>(null) }
    var conflict by remember(peer, path) { mutableStateOf(false) }
    var notice by remember(peer, path) { mutableStateOf<String?>(null) }
    var loadTick by remember { mutableIntStateOf(0) }

    val dirty = content != savedContent

    LaunchedEffect(peer, path, loadTick) {
        loading = true
        error = null
        conflict = false
        notice = null
        val (res, err) = c.v.fsRead(peer, path)
        if (res != null) {
            file = res
            content = res.content
            savedContent = res.content
            modTime = res.modTime
        }
        error = err
        loading = false
    }

    fun save(force: Boolean = false) {
        saving = true
        error = null
        notice = null
        scope.launch {
            val (newMod, err) = c.v.fsWrite(peer, path, content, modTime = if (force) 0L else modTime)
            saving = false
            if (err != null) {
                val isConflict = err.contains("conflict", ignoreCase = true) ||
                    err.contains("modified", ignoreCase = true) ||
                    err.contains("mismatch", ignoreCase = true)
                conflict = isConflict
                error = err
            } else {
                savedContent = content
                if (newMod != null && newMod > 0L) modTime = newMod
                conflict = false
                notice = "saved"
            }
        }
    }

    val fileName = file?.name?.ifEmpty { null } ?: path.substringAfterLast('/').ifEmpty { path }
    val machineLabel = if (peer == "mitosis") "mitosis" else c.v.machine(peer)?.name ?: if (peer == c.v.state.self) "this phone" else peer

    Header(
        title = (if (dirty) "• " else "") + fileName,
        sub = "$machineLabel · ${tidy(path)}",
        back = c.nav::back,
        hue = if (peer == "mitosis") 0 else c.v.hue(peer),
    ) {
        Btn("Reload") { if (!loading && !saving) loadTick++ }
        if (file != null && !file!!.binary) {
            Btn("Save", inverted = dirty) { if (!saving && dirty) save(force = false) }
        }
    }

    if (conflict) {
        Row(
            Modifier.fillMaxWidth()
                .padding(horizontal = Margin, vertical = 6.dp)
                .clip(RoundedCornerShape(8.dp))
                .background(Ink.Rupture.copy(alpha = 0.10f))
                .border(1.dp, Ink.Rupture.copy(alpha = 0.4f), RoundedCornerShape(8.dp))
                .padding(horizontal = 12.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            T("modified externally", Modifier.weight(1f), size = 13.sp, weight = Medium, color = Ink.Rupture)
            Btn("Reload") { loadTick++ }
            Btn("Overwrite", inverted = true) { save(force = true) }
        }
    } else if (error != null && file != null) {
        T(error!!, Modifier.padding(horizontal = Margin, vertical = 4.dp), size = 13.sp, color = Ink.Rupture)
    } else if (notice != null && !dirty) {
        T(notice!!, Modifier.padding(horizontal = Margin, vertical = 4.dp), size = 12.sp, color = p.meta)
    }

    when {
        loading && file == null -> Column(
            Modifier.weight(1f).fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            TelemetryLoader(p.mute, size = 16.dp)
            T("loading…", label = true, color = p.meta)
        }
        error != null && file == null -> Column(
            Modifier.weight(1f).fillMaxWidth().padding(horizontal = Margin),
            verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            T(error!!, size = 14.sp, color = Ink.Rupture)
            Btn("retry") { loadTick++ }
        }
        file?.binary == true -> {
            val f = file!!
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
                    Image(
                        bitmap = imageBitmap,
                        contentDescription = f.name,
                        modifier = Modifier.fillMaxSize(),
                        contentScale = ContentScale.Fit,
                    )
                } else {
                    T("binary file · ${f.mime.ifEmpty { "unknown" }} · ${formatBytes(f.size)}", size = 14.sp, color = p.meta)
                }
            }
        }
        else -> {
            Box(
                Modifier.weight(1f)
                    .fillMaxWidth()
                    .padding(horizontal = Margin, vertical = 8.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .background(p.recessed)
                    .border(1.dp, p.rule.copy(alpha = 0.6f), RoundedCornerShape(8.dp))
                    .verticalScroll(rememberScrollState())
                    .padding(12.dp),
            ) {
                BasicTextField(
                    value = content,
                    onValueChange = { content = it; notice = null },
                    modifier = Modifier.fillMaxWidth().semantics { contentDescription = "file editor" },
                    textStyle = type(14.sp, p.fg),
                    cursorBrush = SolidColor(p.fg),
                )
            }
        }
    }
}
