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
data class Palette(val bg: Color, val fg: Color, val mute: Color, val meta: Color, val rule: Color, val raised: Color, val recessed: Color, val amber: Color, val violet: Color, val active: Color)

/** OP-1 field bead-blasted aluminum paper light & OP-XY matte-black dark. */
val LightPalette = Palette(
    bg = Color(0xFFE7E6DF),
    fg = Color(0xFF201D29),
    mute = Color(0xFF4B4855),
    meta = Color(0xFF615D69),
    rule = Color(0xFFCDC9CE),
    raised = Color(0xFFF8F7F1),
    recessed = Color(0xFFDCD9E5),
    amber = Color(0xFF944402),
    violet = Color(0xFF443B70),
    active = Color(0xFF126558),
)
val DarkPalette = Palette(
    bg = Color(0xFF131219),
    fg = Color(0xFFF2EFE6),
    mute = Color(0xFFBDB9CB),
    meta = Color(0xFFA09BAF),
    rule = Color(0xFF3F394D),
    raised = Color(0xFF201E29),
    recessed = Color(0xFF292436),
    amber = Color(0xFFFFB32C),
    violet = Color(0xFFC0B9DF),
    active = Color(0xFF86DAC0),
)
val LocalPalette = staticCompositionLocalOf { LightPalette }

/** Machine channel color names (1..8; 0 is auto/default for this phone). */
val HueNames = listOf("cobalt", "emerald", "amber", "violet", "cyan", "magenta", "tangerine", "lime")

/** A machine's hue (1 to 8, as the view assigns or pins them; 0, this phone's default, takes the ink):
 *  eight refined matte Teenage Engineering encoder-cap shades apart from signal vermilion. */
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

/** The only text primitive. Labels stay in natural case at label size in medium weight. */
@Composable
fun T(
    text: String, modifier: Modifier = Modifier, size: TextUnit = Size.Body, color: Color = p.fg, bold: Boolean = false,
    weight: FontWeight = if (bold) Strong else Regular, label: Boolean = false, lines: Int = Int.MAX_VALUE,
) = BasicText(
    text, modifier,
    if (label) type(Size.Label, color, Medium) else type(size, color, weight),
    overflow = TextOverflow.Ellipsis, maxLines = lines,
)
