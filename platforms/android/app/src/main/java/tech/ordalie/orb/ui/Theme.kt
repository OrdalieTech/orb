package tech.ordalie.orb.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.*
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.*
import tech.ordalie.orb.R

/** Ordalie tokens: pure teenage engineering (OP-1 field light & OP-XY matte-black dark) × Evangelion. */
object Ink {
    val Texte = Color(0xFFFFFFFF)
    val Rupture = Color(0xFFEB431E)
    val Blue = Color(0xFF0044CC)
    val Charcoal = Color(0xFF161614)
}

@Immutable
data class Palette(val bg: Color, val fg: Color, val mute: Color, val meta: Color, val rule: Color, val raised: Color, val recessed: Color)

/** OP-1 field bead-blasted aluminum paper light & OP-XY matte-black dark. */
val LightPalette = Palette(
    bg = Color(0xFFECEAE3),
    fg = Color(0xFF1C1C19),
    mute = Color(0xFF575650),
    meta = Color(0xFF7F7D76),
    rule = Color(0xFFD3CFC6),
    raised = Color(0xFFF6F5F0),
    recessed = Color(0xFFE3E0D8),
)
val DarkPalette = Palette(
    bg = Color(0xFF111211),
    fg = Color(0xFFE5E3DD),
    mute = Color(0xFFA19F98),
    meta = Color(0xFF73726C),
    rule = Color(0xFF2B2D29),
    raised = Color(0xFF191A18),
    recessed = Color(0xFF0D0E0D),
)
val LocalPalette = staticCompositionLocalOf { LightPalette }

/** Machine channel color names (1..8; 0 is auto/default for this phone). */
val HueNames = listOf("cobalt", "emerald", "amber", "violet", "cyan", "magenta", "tangerine", "lime")

/** A machine's hue (1 to 8, as the view assigns or pins them; 0, this phone's default, takes the ink):
 *  eight maximally distinct hardware channel LED tones apart from signal vermilion. */
internal val Hues = listOf(
    0xFF0052E0 to 0xFF4A9EFF, // 1. Cobalt
    0xFF008558 to 0xFF1CD48C, // 2. Emerald
    0xFFC26D00 to 0xFFF0A820, // 3. Amber
    0xFF6D38D6 to 0xFFB18CFF, // 4. Violet
    0xFF00809B to 0xFF26D4EC, // 5. Cyan
    0xFFC42878 to 0xFFF560AC, // 6. Magenta
    0xFFCC5218 to 0xFFFF8243, // 7. Tangerine
    0xFF5C8200 to 0xFFB4E328, // 8. Lime
)
@Composable
fun hue(n: Int, phone: Color = p.mute): Color = if (n <= 0) phone else Hues[(n - 1) % Hues.size].let { (light, dark) -> Color(if (p == DarkPalette) dark else light) }
val p: Palette @Composable get() = LocalPalette.current

/** Ubuntu Sans Mono, variable, so its weights are real; set without tracking at reading sizes (a
 *  monospace's cells are already tight), tracked out for small caps, in for titles. */
val Mono = FontFamily(listOf(400, 500, 600, 700).map { Font(R.font.ubuntu_sans_mono, FontWeight(it), variationSettings = FontVariation.Settings(FontVariation.weight(it))) })

/** One scale — title 19 · body 15 · label 11 — and three weights: regular reads, medium marks, semibold names. */
object Size { val Title = 19.sp; val Body = 15.sp; val Label = 11.sp }
val Regular = FontWeight.Normal
val Medium = FontWeight.Medium
val Strong = FontWeight.SemiBold

/** Machined teenage engineering chamfer: 3dp / 5dp precision geometry. */
val Soft = RoundedCornerShape(3.dp)
val Pane = RoundedCornerShape(5.dp)
val Margin = 16.dp

/** The display's corner radius, as the platform reports it; none where the screen is square. */
val LocalCorner = staticCompositionLocalOf { 0.dp }
/** A surface floating [inset] above the screen's bottom edge: its corners run concentric with the screen's. */
@Composable
fun bezel(inset: Dp) = RoundedCornerShape((LocalCorner.current - inset).coerceAtLeast(10.dp))

/** [corner] is the screen's corner radius in pixels. */
@Composable
fun OrbTheme(corner: Int = 0, content: @Composable () -> Unit) = CompositionLocalProvider(
    LocalPalette provides if (isSystemInDarkTheme()) DarkPalette else LightPalette,
    LocalCorner provides with(LocalDensity.current) { corner.toDp() }, content = content,
)

fun type(size: TextUnit = Size.Body, color: Color = Color.Unspecified, weight: FontWeight = FontWeight.Normal) =
    TextStyle(fontFamily = Mono, fontSize = size, color = color, fontWeight = weight, letterSpacing = if (size >= Size.Title) (-0.02).em else 0.em, lineHeight = 1.45.em)

/** The only text primitive. Labels are small caps in medium weight; everything else is sentence case. */
@Composable
fun T(
    text: String, modifier: Modifier = Modifier, size: TextUnit = Size.Body, color: Color = p.fg, bold: Boolean = false,
    weight: FontWeight = if (bold) Strong else Regular, label: Boolean = false, lines: Int = Int.MAX_VALUE,
) = BasicText(
    if (label) text.uppercase() else text, modifier,
    if (label) type(Size.Label, color, Medium).copy(letterSpacing = 0.06.em) else type(size, color, weight),
    overflow = TextOverflow.Ellipsis, maxLines = lines,
)
