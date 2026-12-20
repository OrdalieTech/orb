package tech.ordalie.orb.ui

import androidx.compose.animation.core.animate
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateCentroid
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.key.*
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.isCtrlPressed
import androidx.compose.ui.input.pointer.isMetaPressed
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlin.math.abs
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow
import kotlin.math.roundToInt
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

/** The most an image zooms over its fitted size. */
const val MaxZoom = 8f

/** How the viewer shows an image: its zoom over the fitted size (1 to [MaxZoom]) and its centre's offset from the viewport's. */
data class Lens(val zoom: Float = 1f, val pan: Offset = Offset.Zero)

/** [image] fitted inside [box] with its aspect kept: the size it shows at fit. Nothing for an empty image. */
fun fitIn(image: Size, box: Size): Size {
    if (image.width <= 0f || image.height <= 0f) return Size.Zero
    val k = min(box.width / image.width, box.height / image.height)
    return Size(image.width * k, image.height * k)
}

/** [pan] kept so the image never shows past its edges in [view]: centred on an axis where, at [zoom], it is no larger than the view. */
fun clampPan(pan: Offset, fit: Size, zoom: Float, view: Size): Offset {
    fun axis(v: Float, over: Float) = if (over <= 0f) 0f else v.coerceIn(-over, over)
    return Offset(axis(pan.x, (fit.width * zoom - view.width) / 2), axis(pan.y, (fit.height * zoom - view.height) / 2))
}

/**
 * [lens] zoomed by [factor] about [focus] (from the viewport's centre), kept between fit and
 * [MaxZoom]: the point of the image under the focus stays under it, then the pan is clamped.
 */
fun zoomAbout(lens: Lens, factor: Float, focus: Offset, fit: Size, view: Size): Lens {
    val zoom = (lens.zoom * factor).coerceIn(1f, MaxZoom)
    val pan = focus - (focus - lens.pan) * (zoom / lens.zoom)
    return Lens(zoom, clampPan(pan, fit, zoom, view))
}

/** A double tap at [at] (from the viewport's centre): back to fit when zoomed, else 2.5× about it. */
fun doubleTap(lens: Lens, at: Offset, fit: Size, view: Size): Lens =
    if (lens.zoom > 1.001f) Lens() else zoomAbout(Lens(), 2.5f, at, fit, view)

/** Whether [point] (from the viewport's centre) falls on the image as [lens] shows it. */
fun onImage(point: Offset, lens: Lens, fit: Size): Boolean {
    val d = point - lens.pan
    return abs(d.x) <= fit.width * lens.zoom / 2 && abs(d.y) <= fit.height * lens.zoom / 2
}

/** The zoom as the viewer says it, `250%`; nothing at fit. */
fun zoomLabel(zoom: Float): String = if (zoom <= 1.005f) "" else "${(zoom * 100).roundToInt()}%"

private fun lerp(a: Lens, b: Lens, t: Float) = Lens(a.zoom + (b.zoom - a.zoom) * t, a.pan + (b.pan - a.pan) * t)

/**
 * The image viewer: the opened image over a `panel` veil at 96%, fitted with 24 around it on a wide
 * screen and none on a phone. It zooms from fit to 8× about the fingers (a pinch), the pointer (the
 * wheel with Ctrl or ⌘) or the tap (a double tap goes from fit to 2.5× there, and back); zoomed, a
 * drag or the wheel pans, never past the image's edges, and the zoom shows as `250%` at the bottom
 * right. At fit a swipe down closes it and a sideways swipe moves through the gallery (`←` `→` on a
 * keyboard, and as keys on a wide screen). A tap on the veil closes it; one on the image does not.
 * Keys: `+` and `-` step by 1.5×, `0` fits. Steps ease in 160 ms, cut under reduced motion.
 */
@Composable
fun Viewer(gallery: ImageGallery, c: Ctx, close: () -> Unit) {
    if (gallery.refs.isEmpty()) return
    val pager = rememberPagerState(gallery.index.coerceIn(0, gallery.refs.lastIndex)) { gallery.refs.size }
    var lens by remember { mutableStateOf(Lens()) }
    // The image on show's fitted size, zero until it loads.
    var fit by remember { mutableStateOf(Size.Zero) }
    // How far a swipe down at fit has carried the image.
    var drop by remember { mutableFloatStateOf(0f) }
    val scope = rememberCoroutineScope()
    val reduced = LocalReducedMotion.current
    var easing by remember { mutableStateOf<Job?>(null) }
    fun ease(to: Lens) {
        easing?.cancel()
        if (reduced) { lens = to; return }
        val from = lens
        easing = scope.launch { animate(0f, 1f, animationSpec = tween(160, easing = Motion.Out)) { t, _ -> lens = lerp(from, to, t) } }
    }
    fun turn(by: Int) {
        val to = pager.currentPage + by
        if (lens.zoom <= 1.001f && to in gallery.refs.indices) scope.launch { if (reduced) pager.scrollToPage(to) else pager.animateScrollToPage(to) }
    }
    LaunchedEffect(pager.currentPage) {
        lens = Lens()
        val page = pager.currentPage
        gallery.refs.getOrNull(page)?.let { ref -> fetchPicture(ref, 2048) { c.image(gallery.tab, ref, it) } }
        listOf(page - 1, page + 1).forEach { at -> gallery.refs.getOrNull(at)?.let { ref -> prefetchPicture(ref, 2048, scope) { c.image(gallery.tab, ref, it) } } }
    }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    val density = LocalDensity.current
    BoxWithConstraints(Modifier.fillMaxSize()) {
        val view = Size(constraints.maxWidth.toFloat(), constraints.maxHeight.toFloat())
        val wide = maxWidth >= 760.dp
        val margin = with(density) { (if (wide) 24.dp else 0.dp).toPx() }
        val box = Size(view.width - 2 * margin, view.height - 2 * margin)
        Box(
            Modifier.fillMaxSize().focusRequester(focus).focusable().onKeyEvent { e ->
                if (e.type != KeyEventType.KeyDown) return@onKeyEvent false
                when (e.key) {
                    Key.Plus, Key.Equals, Key.NumPadAdd -> if (fit != Size.Zero) ease(zoomAbout(lens, 1.5f, Offset.Zero, fit, view))
                    Key.Minus, Key.NumPadSubtract -> if (fit != Size.Zero) ease(zoomAbout(lens, 1 / 1.5f, Offset.Zero, fit, view))
                    Key.Zero, Key.NumPad0 -> ease(Lens())
                    Key.DirectionLeft -> turn(-1)
                    Key.DirectionRight -> turn(1)
                    else -> return@onKeyEvent false
                }
                true
            }.semantics {
                contentDescription = "image ${pager.currentPage + 1} of ${gallery.refs.size}"
                onClick("close") { close(); true }
            },
        ) {
            // The veil, thinning as a swipe down carries the image away.
            Box(Modifier.fillMaxSize().graphicsLayer { alpha = 1f - (drop / (view.height / 2)).coerceIn(0f, 1f) }.background(p.panel.copy(alpha = 0.96f)))
            HorizontalPager(pager, Modifier.fillMaxSize(), userScrollEnabled = lens.zoom <= 1.001f) { page ->
                val ref = gallery.refs[page]
                val img = rememberPicture(ref, 2048) { c.image(gallery.tab, ref, it) }
                val shown = img?.let { fitIn(Size(it.width.toFloat(), it.height.toFloat()), box) } ?: Size.Zero
                val active = page == pager.currentPage
                if (active) SideEffect { fit = shown }
                Box(
                    Modifier.fillMaxSize()
                        .pointerInput(shown, view) {
                            detectTapGestures(
                                onTap = { at -> if (shown == Size.Zero || !onImage(at - Offset(size.width / 2f, size.height / 2f), lens, shown)) close() },
                                onDoubleTap = { at -> if (shown != Size.Zero) ease(doubleTap(lens, at - Offset(size.width / 2f, size.height / 2f), shown, view)) },
                            )
                        }
                        .pointerInput(shown, view) {
                            val slop = viewConfiguration.touchSlop
                            awaitEachGesture {
                                val down = awaitFirstDown(requireUnconsumed = false)
                                val mid = Offset(size.width / 2f, size.height / 2f)
                                var pinched = false
                                var dropping = false
                                while (true) {
                                    val event = awaitPointerEvent()
                                    val fingers = event.changes.count { it.pressed }
                                    if (fingers == 0) break
                                    when {
                                        fingers >= 2 && shown != Size.Zero -> {
                                            pinched = true
                                            easing?.cancel()
                                            val z = zoomAbout(lens, event.calculateZoom(), event.calculateCentroid(useCurrent = true) - mid, shown, view)
                                            lens = z.copy(pan = clampPan(z.pan + event.calculatePan(), shown, z.zoom, view))
                                            event.changes.forEach { it.consume() }
                                        }
                                        lens.zoom > 1.001f -> {
                                            val move = event.calculatePan()
                                            if (move != Offset.Zero) {
                                                lens = lens.copy(pan = clampPan(lens.pan + move, shown, lens.zoom, view))
                                                event.changes.forEach { it.consume() }
                                            }
                                        }
                                        !pinched -> {
                                            val change = event.changes.firstOrNull { it.id == down.id } ?: break
                                            val d = change.position - down.position
                                            if (!dropping && d.y > slop && d.y > abs(d.x)) dropping = true
                                            if (dropping) { drop = max(0f, d.y); change.consume() }
                                        }
                                    }
                                }
                                if (dropping) {
                                    if (drop > view.height / 5) close()
                                    else scope.launch { if (reduced) drop = 0f else animate(drop, 0f, animationSpec = tween(160, easing = Motion.Out)) { v, _ -> drop = v } }
                                }
                            }
                        }
                        .pointerInput(shown, view) {
                            awaitPointerEventScope {
                                while (true) {
                                    val e = awaitPointerEvent()
                                    if (e.type != PointerEventType.Scroll || shown == Size.Zero) continue
                                    val wheel = e.changes.first()
                                    val mid = Offset(size.width / 2f, size.height / 2f)
                                    lens = when {
                                        e.keyboardModifiers.isCtrlPressed || e.keyboardModifiers.isMetaPressed -> zoomAbout(lens, 1.1f.pow(-wheel.scrollDelta.y), wheel.position - mid, shown, view)
                                        lens.zoom > 1.001f -> lens.copy(pan = clampPan(lens.pan - wheel.scrollDelta * 48.dp.toPx(), shown, lens.zoom, view))
                                        else -> continue
                                    }
                                    wheel.consume()
                                }
                            }
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    if (img == null) Box(Modifier.size(96.dp).clip(Pane).background(p.recessed))
                    else Image(
                        img, null,
                        Modifier.size(with(density) { shown.width.toDp() }, with(density) { shown.height.toDp() }).graphicsLayer {
                            if (active) { scaleX = lens.zoom; scaleY = lens.zoom; translationX = lens.pan.x; translationY = lens.pan.y + drop }
                        },
                        contentScale = ContentScale.FillBounds,
                    )
                }
            }
            if (wide && gallery.refs.size > 1) Row(Modifier.align(Alignment.BottomStart).navigationBarsPadding().padding(start = 16.dp, bottom = 16.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Box(Modifier.clip(Soft).press { turn(-1) }.semantics { contentDescription = "previous image" }) { Key("←") }
                Box(Modifier.clip(Soft).press { turn(1) }.semantics { contentDescription = "next image" }) { Key("→") }
            }
            if (lens.zoom > 1.005f) T(zoomLabel(lens.zoom), Modifier.align(Alignment.BottomEnd).navigationBarsPadding().padding(end = 16.dp, bottom = 16.dp), size = 12.sp, color = p.faint, lines = 1, mono = true)
        }
    }
}
