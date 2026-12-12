package tech.ordalie.orb.ui

import android.graphics.Paint
import android.graphics.Rect
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.*
import androidx.compose.ui.graphics.drawscope.*
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.*
import androidx.compose.ui.unit.*
import kotlinx.coroutines.delay
import tech.ordalie.orb.R
import tech.ordalie.orb.core.*

/** A request for intervention is the only place red fills the screen. */
@Composable
fun Interrupt(a: Ask, answer: (String?) -> Unit) = key(a) {
    val word = when (a.owner) { "permissions" -> "Approval"; "mitosis" -> "Pairing"; else -> "Question" }
    // An approval or a pairing weighs its choices equally; a question leads with its first.
    val neutral = a.owner == "permissions" || a.owner == "mitosis"
    var text by remember { mutableStateOf("") }
    // Each ask is answered once: the view moves to a questionnaire's next question at the first
    // answer, so a second tap would answer that one too. One that did not take frees the choices again.
    var answered by remember { mutableStateOf(false) }
    LaunchedEffect(answered) { if (answered) { delay(3000); answered = false } }
    val once = { v: String? -> if (!answered) { answered = true; answer(v) } }
    val ink = Ink.Charcoal
    val tint = ink.copy(alpha = 0.14f)
    BoxWithConstraints(Modifier.fillMaxSize().background(Ink.Rupture).press {}.statusBarsPadding().navigationBarsPadding().imePadding()) {
        val band = minOf(96.dp, maxHeight * 0.12f)
        val choicesMax = maxHeight * 0.5f
        Column(Modifier.fillMaxSize()) {
            Row(Modifier.fillMaxWidth().padding(start = Margin, top = 20.dp).height(band), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Title(word, Modifier.fillMaxWidth(0.7f).fillMaxHeight())
                Intervention(Modifier.weight(1f).padding(end = Margin).fillMaxHeight())
            }
            // The request scrolls in the room the choices leave: a tool's arguments can run to pages.
            Column(Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = Margin, vertical = 20.dp)) {
                // Orb's prompts put the request on the first line and its evidence below.
                val lines = a.title.lines()
                T(lines.first(), size = 22.sp, weight = Strong, color = ink)
                val detail = (lines.drop(1) + a.message).filter(String::isNotBlank).joinToString("\n")
                if (detail.isNotEmpty()) T(detail, Modifier.padding(top = 12.dp), size = 14.sp, color = ink)
            }
            Column(Modifier.heightIn(max = choicesMax).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                a.choices.forEachIndexed { i, choice ->
                    val lead = i == 0 && !neutral
                    // Orb's own prompts lead with their key ("y approve once"); others get one.
                    val keyed = Regex("^([a-z]) (.+)").find(choice)
                    val key = keyed?.groupValues?.get(1) ?: when (choice) { "allow" -> "y"; "deny" -> "n"; else -> (i + 1).toString() }
                    val on = if (lead) Ink.Rupture else ink
                    Row(Modifier.fillMaxWidth().background(if (lead) ink else tint).press { once(choice) }.padding(horizontal = Margin, vertical = 18.dp)) {
                        T(key, Modifier.width(32.dp), size = 16.sp, bold = true, color = on)
                        T(keyed?.groupValues?.get(2) ?: choice, size = 16.sp, weight = Medium, color = on)
                    }
                }
            }
            if (a.free) Row(Modifier.fillMaxWidth().padding(top = 2.dp).background(tint), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.weight(1f).padding(horizontal = Margin, vertical = 16.dp)) {
                    BasicTextField(text, { text = it }, Modifier.fillMaxWidth(), textStyle = type(color = ink), cursorBrush = SolidColor(ink))
                    if (text.isEmpty()) T("Type an answer", color = ink.copy(alpha = 0.6f))
                }
                Box(Modifier.background(ink).press { if (text.isNotBlank()) once(text) }.padding(horizontal = 20.dp, vertical = 16.dp)) { T("send", weight = Strong, color = Ink.Rupture) }
            }
            Row(Modifier.fillMaxWidth().padding(start = Margin), verticalAlignment = Alignment.CenterVertically) {
                T(a.owner, Modifier.weight(1f), size = 13.sp, color = ink, lines = 1)
                Box(Modifier.press { once(null) }.padding(horizontal = Margin, vertical = 16.dp)) { T("back  ·  dismiss", size = 13.sp, weight = Medium, color = ink) }
            }
        }
    }
}

/** Fit the actual ink bounds, including descenders. */
@Composable
private fun Title(word: String, modifier: Modifier) {
    val context = LocalContext.current
    val paint = remember {
        Paint(Paint.ANTI_ALIAS_FLAG).apply {
            typeface = context.resources.getFont(R.font.ubuntu_sans_mono)
            fontVariationSettings = "'wght' 700"
            textSize = 100f
            color = Ink.Charcoal.toArgb()
        }
    }
    val ink = remember(word) { Rect().also { paint.getTextBounds(word, 0, word.length, it) } }
    Canvas(modifier.semantics { heading(); contentDescription = word }) {
        scale(size.width / ink.width(), size.height / ink.height(), Offset.Zero) {
            drawIntoCanvas { it.nativeCanvas.drawText(word, -ink.left.toFloat(), -ink.top.toFloat(), paint) }
        }
    }
}

// Tangent circles in the same 128-unit space as desktop/intervention.svg.
@Composable
private fun Intervention(modifier: Modifier) = Canvas(modifier) {
    val u = size.minDimension / 128f
    if (u <= 0f) return@Canvas
    rotate(-32f) {
        fun ring(radius: Float, width: Float) {
            drawCircle(Ink.Charcoal, radius * u, center + Offset((58f - radius) * u, 0f), style = Stroke(width * u))
        }
        ring(58f, 2f)
        ring(54f, 2.5f)
        ring(49f, 3f)
        ring(43f, 4f)
        ring(36f, 6f)
        drawCircle(Ink.Charcoal, 26f * u, center + Offset(32f * u, 0f))
    }
}

/** Someone claimed this phone's invitation: its fingerprint, and the owner's yes or no. */
@Composable
fun PairRequest(claim: Claim, c: Ctx) =
    Interrupt(Ask("pair:${claim.claimant}", "mitosis", "Pair with ${claim.claimant.substringAfterLast(':').take(8)}?",
        "Check the other device shows this fingerprint:\n${claim.claimant}\nAllowing lets it read and drive this phone's conversations, run what they run, and start Orb here.", listOf("allow", "deny"), false)) { v ->
        c.v.send(if (v == "allow") "approve" else "deny")
    }
