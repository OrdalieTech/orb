package tech.ordalie.orb.ui

import android.provider.Settings
import androidx.compose.animation.core.*
import androidx.compose.foundation.border
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.dropShadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.shadow.Shadow
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.*
import androidx.compose.ui.text.style.TextGeometricTransform
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.*
import tech.ordalie.orb.R

/** The few colours that are the same in both themes. */
object Ink {
    val White = Color(0xFFFFFFFF)
}

/** The tokens of docs/DESIGN.md: panes told apart by tone, colour only as a touch. */
@Immutable
data class Palette(
    val dark: Boolean,
    val side: Color, val panel: Color, val raised: Color, val recessed: Color, val sunk: Color, val track: Color,
    val fg: Color, val mute: Color, val meta: Color, val faint: Color,
    val rupture: Color, val ruptureInk: Color, val crimson: Color, val amber: Color, val onAmber: Color, val active: Color,
    val plus: Color, val minus: Color,
    /** Code: keywords, strings, function names; and the code block's own ground. */
    val kw: Color, val str: Color, val fn: Color, val code: Color,
) {
    /** What floats over content (composer, running pill, menus, sheets): one fill step up. Only floating controls add a shadow ([lift]). */
    val float: Color get() = if (dark) recessed else raised
}

val DarkPalette = Palette(
    dark = true,
    side = Color(0xFF0A0B0A), panel = Color(0xFF121312), raised = Color(0xFF191A18), recessed = Color(0xFF1F201D), sunk = Color(0xFF2A2B27), track = Color(0xFF34352F),
    fg = Color(0xFFE8E6E0), mute = Color(0xFFC9C7BF), meta = Color(0xFFA5A29A), faint = Color(0xFF85827B),
    rupture = Color(0xFFFF4E26), ruptureInk = Color(0xFFFF4E26), crimson = Color(0xFFC73D1E), amber = Color(0xFFF9AE77), onAmber = Color(0xFF101110), active = Color(0xFF5ABDAC),
    plus = Color(0xFF5CC48F), minus = Color(0xFFFF7A5C),
    kw = Color(0xFFF9AE77), str = Color(0xFF7FD1A8), fn = Color(0xFF7FB2F0), code = Color(0xFF0B0C0B),
)

/** Neutral aluminium, never warm paper. */
val LightPalette = Palette(
    dark = false,
    side = Color(0xFFDADAD8), panel = Color(0xFFE7E7E5), raised = Color(0xFFF3F3F2), recessed = Color(0xFFDCDCDA), sunk = Color(0xFFCDCDCA), track = Color(0xFFC2C2BF),
    fg = Color(0xFF111111), mute = Color(0xFF333333), meta = Color(0xFF4F4F4D), faint = Color(0xFF686866),
    rupture = Color(0xFFEC401A), ruptureInk = Color(0xFFB8300F), crimson = Color(0xFFA52D12), amber = Color(0xFFB5480C), onAmber = Color(0xFFFFFFFF), active = Color(0xFF0F6B5C),
    plus = Color(0xFF1E7E5B), minus = Color(0xFFB23A1E),
    kw = Color(0xFF8E3A1E), str = Color(0xFF1E6A4E), fn = Color(0xFF2A55A0), code = Color(0xFFF3F3F2),
)

val LocalPalette = staticCompositionLocalOf { DarkPalette }
val p: Palette @Composable get() = LocalPalette.current

/** Machine channel color names (1..8; 0 is auto/default for this phone). */
val HueNames = listOf("cobalt", "emerald", "amber", "violet", "cyan", "magenta", "tangerine", "lime")

/** A machine's hue (1 to 8, as the view assigns or pins them), light then dark; a peer keeps its hue everywhere. */
internal val Hues = listOf(
    0xFF2563BE to 0xFF5B9BE6, // 1. Cobalt
    0xFF1E7E5B to 0xFF3DBB86, // 2. Emerald
    0xFFB27219 to 0xFFDDA43B, // 3. Amber
    0xFF6D4BB8 to 0xFFA78BE8, // 4. Violet
    0xFF177B8F to 0xFF45BED4, // 5. Cyan
    0xFFAD3A72 to 0xFFDC6EA3, // 6. Magenta
    0xFFBF5A2B to 0xFFE48554, // 7. Tangerine
    0xFF657D1E to 0xFFA5CA42, // 8. Lime
)

/** A device's colour: its hue, or [self] (the ink) for this device with none pinned. */
@Composable
fun hue(n: Int, self: Color = p.fg): Color = if (n <= 0) self else Hues[(n - 1) % Hues.size].let { (light, dark) -> Color(if (p.dark) dark else light) }

/** The machine voice: Iosevka Term Curly, Thin to Bold (shared with the desktop's assets). */
val Mono = FontFamily(
    Font(R.font.iosevka_thin, FontWeight.Thin),
    Font(R.font.iosevka_light, FontWeight.Light),
    Font(R.font.iosevka_regular, FontWeight.Normal),
    Font(R.font.iosevka_medium, FontWeight.Medium),
    Font(R.font.iosevka_semibold, FontWeight.SemiBold),
    Font(R.font.iosevka_bold, FontWeight.Bold),
)

/** The human voice: Orb Sans (Iosevka with Aile's letterforms, tracking baked in), Regular to Semibold; bold asks for semibold rather than a faked weight. */
val Sans = FontFamily(
    Font(R.font.orb_sans_regular, FontWeight.Normal),
    Font(R.font.orb_sans_medium, FontWeight.Medium),
    Font(R.font.orb_sans_semibold, FontWeight.SemiBold),
    Font(R.font.orb_sans_semibold, FontWeight.Bold),
)

/** Noto Serif CJK JP Bold, subset to the kanji the app writes (res/raw/kanji_license.txt). */
val Kanji = FontFamily(Font(R.font.kanji, FontWeight.Bold))

/** Prose, in sp. */
const val SIZE = 14.5f

/**
 * Phone sizes (DESIGN.md's Type): a little smaller and denser than the desktop's, prose at [SIZE].
 * Android has no wide layout, so these hold on every screen. Nothing goes under 12.
 */
object Size {
    /** Ages, captions, key hints, group labels. */
    val Caption = 12.sp
    /** Previews, labels, device names. */
    val Secondary = 12.5.sp
    /** Step lines: the work line, the step list, the running pill's step. */
    val Step = 12.5.sp
    /** UI. */
    val Ui = 13.5.sp
    /** List titles and the nav. */
    val Item = 14.sp
    /** Messages and the composer. */
    val Reading = 14.sp
    /** Header and pane titles. */
    val Title = 15.sp
    /** Code blocks. */
    val Code = 12.5.sp
    /** Light numerals in headers and rows. */
    val Numeral = 14.sp
    // Older names, kept for the screens that read them.
    val Body = Ui
    val Label = Caption
}
val Thin = FontWeight.Thin
val Light = FontWeight.Light
val Regular = FontWeight.Normal
val Medium = FontWeight.Medium
val Strong = FontWeight.SemiBold

/** Radius 2 for stamps and keys. */
val Soft = RoundedCornerShape(2.dp)
/** Radius 4 for rows, chips, code, buttons and the send button. */
val Pane = RoundedCornerShape(4.dp)
/** Radius 6 for message bubbles, choices, the composer and sheets. */
val Bubble = RoundedCornerShape(6.dp)
/** Fully round, for floating controls only: the running pill is a capsule, a floating icon button a circle. */
val Capsule = RoundedCornerShape(50)

/**
 * A floating control's one soft shadow, CSS `0 2px 8px` black at 6%, the same in both themes;
 * the running pill a lighter `0 1px 3px` at 5% ([pillLift]). Content surfaces never cast one.
 */
fun Modifier.lift(shape: Shape = Capsule, alpha: Float = 0.06f) =
    dropShadow(shape, Shadow(radius = 8.dp, color = Color.Black, offset = DpOffset(0.dp, 2.dp), alpha = alpha))

/** The running pill's shadow, lighter than other floating controls': `0 1px 3px` black at 5%. */
fun Modifier.pillLift() = dropShadow(Capsule, Shadow(radius = 3.dp, color = Color.Black, offset = DpOffset(0.dp, 1.dp), alpha = 0.05f))

/** What floats over the log keeps a faint 1px edge, ink at 5% (6% in dark), so it holds over a code block of its own fill. */
@Composable
fun Modifier.edge(shape: Shape): Modifier = border(1.dp, p.fg.copy(alpha = if (p.dark) 0.06f else 0.05f), shape)

/** A phone's edge. */
val Margin = 16.dp
/** The widest a screen's content grows on a wide screen (a tablet, a foldable opened): it keeps this reading width and centres. */
val ReadingWidth = 760.dp
/** Filled rows stack with this gap, which shows the pane: it is the separator. */
val Gap = 2.dp

/** Whether the system asks for reduced motion: animations off, or set to none in the developer options. */
val LocalReducedMotion = staticCompositionLocalOf { false }

/** DESIGN.md's curves. No bounce, no overshoot. */
object Motion {
    val Out = CubicBezierEasing(0.23f, 1f, 0.32f, 1f)
    val InOut = CubicBezierEasing(0.77f, 0f, 0.175f, 1f)
    val Drawer = CubicBezierEasing(0.32f, 0.72f, 0f, 1f)
    val In = CubicBezierEasing(0.55f, 0f, 1f, 0.45f)

    private val uses = HashMap<String, ArrayDeque<Long>>()

    /**
     * The frequency gate: an action done often becomes instant. Each call counts one use of [key];
     * after [times] uses within [windowMs] it answers true until the pace drops again, so a
     * transition someone repeats (opening the same sheet, flipping between screens) stops animating.
     */
    fun often(key: String, times: Int = 3, windowMs: Long = 60_000, now: Long = System.currentTimeMillis()): Boolean = synchronized(uses) {
        val seen = uses.getOrPut(key) { ArrayDeque() }
        while (seen.isNotEmpty() && now - seen.first() > windowMs) seen.removeFirst()
        seen.addLast(now)
        seen.size > times
    }

    /** Things that animate once per app session (the overview's first opening). */
    val once = HashSet<String>()
}

/** A tween on the given curve, or a cut to the end state under reduced motion. */
@Composable
fun <T> motion(ms: Int, easing: Easing = Motion.Out, delay: Int = 0): FiniteAnimationSpec<T> =
    if (LocalReducedMotion.current || ms <= 0) snap() else tween(ms, delay, easing)

/** Whether a transition opened as [key] cuts straight to its end: reduced motion, or done often lately. */
@Composable
fun instant(key: String): Boolean {
    val reduced = LocalReducedMotion.current
    return remember { reduced || Motion.often(key) }
}

/** The theme follows the system's; [corner] (the screen's corner radius) is unused by the flat shapes. */
@Composable
fun OrbTheme(corner: Int = 0, dark: Boolean = isSystemInDarkTheme(), reduced: Boolean? = null, content: @Composable () -> Unit) {
    val context = LocalContext.current
    val off = reduced ?: remember {
        runCatching {
            val r = context.contentResolver
            Settings.Global.getFloat(r, Settings.Global.ANIMATOR_DURATION_SCALE, 1f) == 0f || Settings.Global.getFloat(r, Settings.Global.TRANSITION_ANIMATION_SCALE, 1f) == 0f
        }.getOrDefault(false)
    }
    CompositionLocalProvider(
        LocalPalette provides if (dark) DarkPalette else LightPalette,
        LocalReducedMotion provides off,
        content = content,
    )
}

/** The human voice (Orb Sans), for what people read and write. */
fun type(size: TextUnit = Size.Ui, color: Color = Color.Unspecified, weight: FontWeight = FontWeight.Normal) =
    TextStyle(fontFamily = Sans, fontSize = size, color = color, fontWeight = weight, lineHeight = 1.45.em)

/** The machine voice (Term Curly), for code, commands, paths, step lines, numbers and keys. Numbers are tabular. */
fun mono(size: TextUnit = Size.Ui, color: Color = Color.Unspecified, weight: FontWeight = FontWeight.Normal) =
    TextStyle(fontFamily = Mono, fontSize = size, color = color, fontWeight = weight, lineHeight = 1.45.em, fontFeatureSettings = "tnum")

/** Kanji at weight 800 (the bold face is the heaviest shipped), squeezed to 80%. */
fun kanji(size: TextUnit, color: Color) = TextStyle(
    fontFamily = Kanji, fontSize = size, color = color, fontWeight = FontWeight.Bold, lineHeight = 1.em,
    textGeometricTransform = TextGeometricTransform(scaleX = 0.8f),
)

/** The only text primitive: Orb Sans by default, Term Curly with [mono]. Labels are plain sentence case at caption size. */
@Composable
fun T(
    text: String, modifier: Modifier = Modifier, size: TextUnit = Size.Ui, color: Color = p.fg, bold: Boolean = false,
    weight: FontWeight = if (bold) Strong else Regular, label: Boolean = false, lines: Int = Int.MAX_VALUE, mono: Boolean = false,
) = BasicText(
    text, modifier,
    when {
        label -> type(Size.Caption, color, Regular)
        mono -> mono(size, color, weight)
        else -> type(size, color, weight)
    },
    overflow = TextOverflow.Ellipsis, maxLines = lines,
)
