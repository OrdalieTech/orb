package tech.ordalie.orb.ui

import android.content.*
import android.graphics.BitmapFactory
import android.util.LruCache
import android.widget.Toast
import androidx.compose.animation.*
import androidx.compose.animation.core.*
import androidx.compose.foundation.*
import androidx.compose.foundation.interaction.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.*
import androidx.compose.foundation.text.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.*
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.*
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.*
import androidx.compose.ui.text.input.*
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.*
import androidx.compose.ui.graphics.drawscope.*
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import tech.ordalie.orb.R
import kotlinx.coroutines.*
import java.io.File
import java.security.MessageDigest
import java.util.concurrent.ConcurrentHashMap

/** Regions are told apart by fills and the 2dp gap between them, never by a line: this is that gap. */
@Composable
fun Rule(modifier: Modifier = Modifier) = Spacer(modifier.fillMaxWidth().height(Gap))

enum class ChipKind { Inverted, Outline, Quiet }

/** A small filled choice: the chosen one sunk and semibold, the others recessed. */
@Composable
fun Chip(label: String, kind: ChipKind = ChipKind.Outline, modifier: Modifier = Modifier) {
    val (fill, ink) = when (kind) {
        ChipKind.Inverted -> p.sunk to p.fg
        ChipKind.Outline -> p.recessed to p.mute
        ChipKind.Quiet -> Color.Transparent to p.meta
    }
    Box(modifier.clip(Pane).background(fill).padding(horizontal = 10.dp, vertical = 5.dp)) {
        T(label, size = Size.Secondary, color = ink, weight = if (kind == ChipKind.Inverted) Strong else Regular, lines = 1)
    }
}

/** Presses give way to 0.97 for 100 ms and confirm with a tick. */
@Composable
fun Modifier.press(enabled: Boolean = true, onLong: (() -> Unit)? = null, onClick: () -> Unit): Modifier {
    val source = remember { MutableInteractionSource() }
    val pressed by source.collectIsPressedAsState()
    val haptic = LocalHapticFeedback.current
    val s by animateFloatAsState(if (pressed) 0.97f else 1f, motion(100), label = "press")
    return this.graphicsLayer { scaleX = s; scaleY = s }.combinedClickable(
        source, indication = null, enabled = enabled,
        onLongClick = onLong?.let { { haptic.performHapticFeedback(HapticFeedbackType.LongPress); it() } },
    ) { haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove); onClick() }
}

/** A filled button, radius 6: the main one sunk with semibold ink, the others recessed. */
@Composable
fun Btn(label: String, inverted: Boolean = false, modifier: Modifier = Modifier, color: Color = Color.Unspecified, on: Color = Color.Unspecified, shape: Shape = Pane, onClick: () -> Unit) =
    Box(modifier.press(onClick = onClick).clip(shape).background(if (on != Color.Unspecified) on else if (inverted) p.sunk else p.recessed).padding(horizontal = 14.dp, vertical = 9.dp), contentAlignment = Alignment.Center) {
        T(label, size = Size.Ui, weight = if (inverted) Strong else Medium, color = if (color != Color.Unspecified) color else if (inverted) p.fg else p.mute, lines = 1)
    }

/** The one text field: a recessed fill, radius 6. */
@Composable
fun Field(value: String, hint: String, modifier: Modifier = Modifier, secret: Boolean = false, set: (String) -> Unit) =
    Box(modifier.clip(Pane).background(p.recessed).padding(horizontal = 12.dp, vertical = 11.dp)) {
        BasicTextField(value, set, Modifier.fillMaxWidth(), textStyle = mono(Size.Ui, p.fg), cursorBrush = SolidColor(p.amber), singleLine = true,
            visualTransformation = if (secret) PasswordVisualTransformation('·') else VisualTransformation.None,
            keyboardOptions = KeyboardOptions(keyboardType = if (secret) KeyboardType.Password else KeyboardType.Uri))
        if (value.isEmpty()) T(hint, size = Size.Ui, color = p.faint, lines = 1)
    }

/**
 * A sheet: it floats, so it sits one fill step up with no shadow, its top corners radius 6. It
 * rises over 260 ms on the drawer curve over a dimmed screen and leaves in 120 ms; a tap outside
 * closes it. Opened often, it shows at once. On a wide screen it keeps a reading width (760), centred.
 */
@Composable
fun AnimatedVisibilityScope.Sheet(dismiss: () -> Unit, modifier: Modifier = Modifier, key: String = "sheet", content: @Composable ColumnScope.() -> Unit) =
    Box(Modifier.fillMaxSize().background(Color(0x73000000)).press(onClick = dismiss), contentAlignment = Alignment.BottomCenter) {
        val fast = instant(key)
        val shape = RoundedCornerShape(topStart = 6.dp, topEnd = 6.dp)
        Column(
            Modifier.animateEnterExit(
                enter = if (fast) EnterTransition.None else slideInVertically(tween(260, easing = Motion.Drawer)) { it },
                exit = if (fast) ExitTransition.None else slideOutVertically(tween(120, easing = Motion.In)) { it },
            )
                .widthIn(max = ReadingWidth).fillMaxWidth().then(modifier).clip(shape).background(p.float)
                .navigationBarsPadding().imePadding().press {}.padding(top = 6.dp),
        ) {
            Box(Modifier.fillMaxWidth().padding(top = 4.dp, bottom = 2.dp), contentAlignment = Alignment.Center) { Box(Modifier.size(32.dp, 4.dp).clip(Soft).background(p.track)) }
            content()
        }
    }

/** A small filled square or dot: a chosen row's mark. Still: nothing pulses. */
@Composable
fun Dot(color: Color = p.fg, size: Dp = 6.dp, square: Boolean = false, @Suppress("UNUSED_PARAMETER") pulse: Boolean = false) =
    Box(Modifier.size(size).background(color, if (square) RoundedCornerShape(0) else CircleShape))

/**
 * Whether a conversation's row carries the finished-answers dot (DESIGN.md, "Finished answers"):
 * answers came while it was not on screen, it is not the one showing, and it does not ask (its red
 * `now` says that).
 */
fun dotted(unread: Int, asks: Boolean, shown: Boolean = false) = unread > 0 && !asks && !shown

/** The finished-answers dot at the right end of a row's first line, after its age: 7 in `active`. */
@Composable
fun NewDot() { Spacer(Modifier.width(6.dp)); Dot(p.active, 7.dp) }

/** A device as the older screens name it: its diamond, this phone's in [phone]. */
@Composable
fun Where(hue: Int, @Suppress("UNUSED_PARAMETER") live: Boolean = false, @Suppress("UNUSED_PARAMETER") asks: Boolean = false, phone: Color = p.fg, size: Dp = 8.dp) =
    Diamond(hue(hue, phone), size)

/** Something loading: three small squares lit in turn, still under reduced motion. */
@Composable
fun TelemetryLoader(color: Color = p.meta, modifier: Modifier = Modifier, size: Dp = 14.dp) {
    val reduced = LocalReducedMotion.current
    var at by remember { mutableIntStateOf(0) }
    if (!reduced) LaunchedEffect(Unit) { while (true) { delay(360); at = (at + 1) % 3 } }
    Row(modifier.height(size), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(size / 6)) {
        repeat(3) { i -> Box(Modifier.size(size / 4).background(if (reduced || i == at) color else color.copy(alpha = 0.3f))) }
    }
}

/** The caret where Orb writes, steady under reduced motion. */
@Composable
fun Caret(color: Color = p.amber, width: Dp = 2.dp, height: Dp = 18.dp) {
    val on = if (LocalReducedMotion.current) remember { mutableStateOf(true) } else blink(530)
    Box(Modifier.width(width).height(height).graphicsLayer { alpha = if (on.value) 1f else 0f }.background(color))
}

/** Flips every [ms], every blink in step and read as it draws: a frame per flip, not sixty a second. */
@Composable
private fun blink(ms: Long): State<Boolean> {
    val on = remember { mutableStateOf(true) }
    LaunchedEffect(ms) { while (true) { delay(ms - System.currentTimeMillis() % ms); on.value = System.currentTimeMillis() / ms % 2 == 0L } }
    return on
}

/** The maker's mark, small and faint where the app waits on you, as the TUI's empty chat shows it. */
@Composable
fun Ordalie(size: Dp = 26.dp, color: Color = p.track) = Image(painterResource(R.drawable.ic_ordalie), null, Modifier.size(size), colorFilter = ColorFilter.tint(color))

/** An icon button: 40dp to touch, the glyph in meta. */
@Composable
fun IconButton(description: String, modifier: Modifier = Modifier, onClick: () -> Unit, glyph: @Composable () -> Unit) =
    Box(modifier.size(40.dp).press(onClick = onClick).semantics { contentDescription = description }, contentAlignment = Alignment.Center) { glyph() }

/** Three dots: the menu. */
@Composable
fun MenuMark(description: String = "menu", ink: Color = p.meta, onClick: () -> Unit) = IconButton(description, onClick = onClick) {
    Canvas(Modifier.size(16.dp, 4.dp)) {
        listOf(0.1f, 0.5f, 0.9f).forEach { f -> drawCircle(ink, 1.6.dp.toPx(), Offset(size.width * f, size.height / 2)) }
    }
}

/** The grid button's glyph: four outlined squares. */
@Composable
fun OverviewGlyph(ink: Color, size: Dp = 15.dp) = Canvas(Modifier.size(size)) {
    val s = this.size.width * 5f / 16f
    val stroke = 1.3.dp.toPx()
    listOf(Offset(2f, 2f), Offset(9f, 2f), Offset(2f, 9f), Offset(9f, 9f)).forEach { o ->
        val at = Offset(o.x / 16f * this.size.width, o.y / 16f * this.size.height)
        drawRect(ink, at, androidx.compose.ui.geometry.Size(s, s), style = androidx.compose.ui.graphics.drawscope.Stroke(stroke))
    }
}

/** A plain section name over what follows, with its state at right. */
@Composable
fun Slot(name: String, state: String = "", modifier: Modifier = Modifier, body: @Composable () -> Unit) = Column(modifier) {
    Row(Modifier.fillMaxWidth().padding(top = 18.dp, bottom = 8.dp)) {
        T(name, Modifier.weight(1f), size = Size.Secondary, weight = Medium, color = p.meta)
        T(state, size = Size.Caption, color = p.faint)
    }
    body()
}

/** The bar of every screen below Home: back, the name, what it shows, an action at right. */
@Composable
fun Header(title: String, sub: String = "", back: () -> Unit, hue: Int? = null, right: @Composable RowScope.() -> Unit = {}) = HeaderBar(title, sub, back, hue?.let { tech.ordalie.orb.ui.hue(it) }, right)

@Composable
private fun HeaderBar(title: String, sub: String, back: () -> Unit, ink: Color?, right: @Composable RowScope.() -> Unit) =
    Row(Modifier.fillMaxWidth().heightIn(min = 56.dp).padding(start = 4.dp, end = 8.dp, top = 4.dp, bottom = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        IconButton("back", onClick = back) { BackIcon(p.fg, size = 18.dp) }
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (ink != null) Diamond(ink)
                T(title, size = Size.Title, weight = Strong, lines = 1)
            }
            if (sub.isNotEmpty()) T(sub, size = Size.Secondary, color = p.meta, lines = 1)
        }
        right()
    }

/**
 * A list row of the screens below Home, as Home's rows with nothing in front: a title with its age
 * at right (`now` in red ink when it needs you, amber while it works), its detail under it; with
 * [unread] answers, its title semibold, its age in `fg` and the finished-answers dot after it.
 */
@Composable
fun SessionRow(
    title: String, meta: String, age: String, live: Boolean, asks: Boolean, current: Boolean = false, modifier: Modifier = Modifier, unread: Int = 0,
    @Suppress("UNUSED_PARAMETER") hue: Int = 0, rename: (() -> Unit)? = null, open: () -> Unit,
) = Column(
    modifier.fillMaxWidth().clip(Pane).background(if (current) p.sunk else Color.Transparent).press(onLong = rename, onClick = open).padding(horizontal = 10.dp, vertical = 9.dp),
    verticalArrangement = Arrangement.spacedBy(2.dp),
) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        val news = unread > 0 && !current
        T(title, Modifier.weight(1f), size = Size.Item, weight = if (asks || current || news) Strong else Regular, lines = 1)
        val when_ = if (asks) "now" else age
        if (when_.isNotEmpty()) T(when_, Modifier.padding(start = 10.dp), size = Size.Caption, color = when { asks -> p.ruptureInk; live -> p.amber; news -> p.fg; else -> p.faint }, lines = 1)
        if (dotted(unread, asks, current)) NewDot()
    }
    if (meta.isNotEmpty()) T(meta, size = Size.Secondary, color = p.meta, lines = 1)
}

/** Decoded pictures by reference and size, within an eighth of the heap, backed by a bounded 32 MB disk cache. */
private val pictures = object : LruCache<String, ImageBitmap>((java.lang.Runtime.getRuntime().maxMemory() / 8).toInt()) {
    override fun sizeOf(key: String, value: ImageBitmap) = value.width * value.height * 4
}

/** Deduplicates concurrent fetches for the same (ref, px) across scrolling, recomposition, and prefetch. */
private val inflightPictures = ConcurrentHashMap<String, Deferred<ImageBitmap?>>()

private const val MAX_DISK_CACHE_BYTES = 32L * 1024L * 1024L
private val diskCacheLock = Any()
@Volatile private var pictureCacheDir: File? = null

/** Initializes the persistent disk thumbnail cache under `context.cacheDir/orb-images`. */
fun initPictureCache(context: Context) {
    if (pictureCacheDir == null) {
        pictureCacheDir = File(context.applicationContext.cacheDir, "orb-images")
    }
}

private fun pictureCacheKey(key: String): String {
    val digest = MessageDigest.getInstance("SHA-256").digest(key.toByteArray(Charsets.UTF_8))
    return buildString(digest.size * 2) {
        for (b in digest) append("%02x".format(b))
    }
}

private fun readDiskPicture(key: String): ByteArray? {
    val dir = pictureCacheDir ?: return null
    val file = File(dir, pictureCacheKey(key))
    if (!file.isFile) return null
    return runCatching {
        file.setLastModified(System.currentTimeMillis())
        file.readBytes()
    }.getOrNull()
}

private fun writeDiskPicture(key: String, bytes: ByteArray) {
    val dir = pictureCacheDir ?: return
    runCatching {
        if (!dir.exists()) dir.mkdirs()
        val hash = pictureCacheKey(key)
        val target = File(dir, hash)
        val tmp = File(dir, "$hash.${System.nanoTime()}.tmp")
        tmp.writeBytes(bytes)
        if (!tmp.renameTo(target)) tmp.delete()
        synchronized(diskCacheLock) {
            val files = dir.listFiles()?.filter { it.isFile && !it.name.endsWith(".tmp") } ?: return@synchronized
            var total = files.sumOf { it.length() }
            if (total > MAX_DISK_CACHE_BYTES) {
                val targetBytes = (MAX_DISK_CACHE_BYTES * 3L) / 4L
                for (f in files.sortedBy { it.lastModified() }) {
                    if (total <= targetBytes) break
                    val len = f.length()
                    if (f.delete()) total -= len
                }
            }
        }
    }
}

/** Returns the cached bitmap for [ref] at [px], falling back to the 384px thumbnail while larger sizes load. */
fun cachedPicture(ref: String, px: Int): ImageBitmap? =
    pictures.get("$ref:$px") ?: if (px > 384) pictures.get("$ref:384") else null

internal suspend fun fetchPicture(ref: String, px: Int, load: suspend (Int) -> String?): ImageBitmap? {
    val key = "$ref:$px"
    pictures.get(key)?.let { return it }
    val created = CompletableDeferred<ImageBitmap?>()
    val existing = inflightPictures.putIfAbsent(key, created)
    if (existing != null) return existing.await()
    return try {
        val decoded = withContext(Dispatchers.IO) {
            val cachedBytes = readDiskPicture(key)
            if (cachedBytes != null) {
                val img = BitmapFactory.decodeByteArray(cachedBytes, 0, cachedBytes.size)?.asImageBitmap()
                if (img != null) return@withContext img
                pictureCacheDir?.let { File(it, pictureCacheKey(key)).delete() }
            }
            val rawBytes = load(px)?.let { runCatching { java.util.Base64.getDecoder().decode(it) }.getOrNull() }
                ?: return@withContext null
            val img = BitmapFactory.decodeByteArray(rawBytes, 0, rawBytes.size)?.asImageBitmap()
                ?: return@withContext null
            writeDiskPicture(key, rawBytes)
            img
        }
        if (decoded != null) pictures.put(key, decoded)
        created.complete(decoded)
        decoded
    } catch (e: Throwable) {
        created.complete(null)
        if (e is CancellationException) throw e
        null
    } finally {
        inflightPictures.remove(key, created)
    }
}

/** Warms [ref] at [px] in the background without blocking the caller. */
fun prefetchPicture(ref: String, px: Int, scope: CoroutineScope, load: suspend (Int) -> String?) {
    val key = "$ref:$px"
    if (pictures.get(key) != null || inflightPictures.containsKey(key)) return
    scope.launch(Dispatchers.IO) { runCatching { fetchPicture(ref, px, load) } }
}

/** The bitmap of [ref] at [px], [load]ed once; any cached thumbnail meanwhile, null until one comes. */
@Composable
fun rememberPicture(ref: String, px: Int, load: suspend (Int) -> String?): ImageBitmap? {
    initPictureCache(LocalContext.current)
    val key = "$ref:$px"
    val image by produceState(cachedPicture(ref, px), key) {
        if (pictures.get(key) == null) {
            fetchPicture(ref, px, load)?.let { value = it }
        }
    }
    return image
}

/** An image [load]ed at [px], already fitted by its Orb, showing any cached thumbnail immediately and cross-fading in. */
@Composable
fun Picture(ref: String, px: Int, load: suspend (Int) -> String?, modifier: Modifier = Modifier, showLoading: Boolean = true) {
    val img = rememberPicture(ref, px, load)
    if (img != null) {
        val alpha by animateFloatAsState(1f, motion(180), label = "pictureAlpha")
        Image(img, null, modifier.graphicsLayer { this.alpha = alpha }, contentScale = ContentScale.Fit)
    } else if (showLoading) {
        Box(modifier.size(96.dp).clip(Pane).background(p.recessed))
    } else {
        Box(modifier.size(96.dp))
    }
}

fun Context.copy(text: String, what: String = "copied") {
    getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText("orb", text))
    Toast.makeText(this, what, Toast.LENGTH_SHORT).show()
}
fun Context.paste(): String = getSystemService(ClipboardManager::class.java).primaryClip?.getItemAt(0)?.coerceToText(this)?.toString().orEmpty()
