package tech.ordalie.orb.ui

import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.graphics.*
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.draw.*
import androidx.compose.ui.unit.*
import kotlinx.coroutines.delay
import tech.ordalie.orb.core.*

/** A plugin stopping the world: the only place red fills space. The word names who is asking. */
@Composable
fun Interrupt(a: Ask, answer: (String?) -> Unit) {
    val (word, caption) = when (a.owner) {
        "permissions" -> "APPROVAL" to "approval required"
        "mitosis" -> "PAIR" to "pairing request"
        else -> "QUESTION" to "a question for you"
    }
    var text by remember(a.id) { mutableStateOf("") }
    // Each ask is answered once: the view moves to a questionnaire's next question at the first
    // answer, so a second tap would answer that one too. One that did not take frees the choices again.
    var answered by remember(a) { mutableStateOf(false) }
    LaunchedEffect(answered) { if (answered) { delay(3000); answered = false } }
    val once = { v: String? -> if (!answered) { answered = true; answer(v) } }
    val ink = Ink.Charcoal
    Column(Modifier.fillMaxSize().background(Ink.Rupture).press {}.statusBarsPadding().navigationBarsPadding().imePadding()) {
        // Framed in warning stripes, as an emergency is in Evangelion.
        Hazard(14.dp, Ink.Rupture, ink)
        Row(Modifier.fillMaxWidth().padding(horizontal = Margin, vertical = 16.dp)) { T(a.owner, Modifier.weight(1f), label = true, color = ink); T("waiting on you", size = Size.Label, color = ink) }
        Rule(color = ink)
        // The request scrolls in the room the choices leave: a tool's arguments can run to pages.
        Column(Modifier.weight(1f).verticalScroll(rememberScrollState())) {
            // The word wipes in from the left, then its caption: a rare moment, so it may take its time.
            val wiped = reveal(a.id)
            Stretch(word, 168.dp, ink, squeeze = if (word.length > 5) 0.6f else 1f, modifier = Modifier.padding(start = Margin, end = Margin, top = 22.dp, bottom = 10.dp)
                .drawWithContent { clipRect(right = size.width * wiped) { this@drawWithContent.drawContent() } })
            T(caption, Modifier.padding(start = Margin, bottom = 16.dp).alpha(reveal(a.id, 140)), label = true, color = ink)
            // Orb's prompts put the request on the first line and its evidence below.
            val lines = a.title.lines()
            T(lines.first(), Modifier.padding(horizontal = Margin), size = Size.Title, color = ink)
            val detail = (lines.drop(1) + a.message).filter(String::isNotBlank).joinToString("\n")
            if (detail.isNotEmpty()) T(detail, Modifier.padding(horizontal = Margin, vertical = 10.dp), size = 14.sp, color = ink.copy(alpha = 0.8f))
        }
        Rule(color = ink)
        a.choices.forEachIndexed { i, choice ->
            val first = i == 0
            // Orb's own prompts lead with their key ("y approve once"); others get one.
            val keyed = Regex("^([a-z]) (.+)").find(choice)
            val key = keyed?.groupValues?.get(1) ?: when (choice) { "allow" -> "y"; "deny" -> "n"; else -> (i + 1).toString() }
            Row(Modifier.fillMaxWidth().background(if (first) ink else Color.Transparent).press { once(choice) }.padding(horizontal = 20.dp, vertical = 16.dp)) {
                T(key, Modifier.width(36.dp), bold = true, color = if (first) Ink.Rupture else ink)
                T(keyed?.groupValues?.get(2) ?: choice, color = if (first) Ink.Rupture else ink)
            }
        }
        if (a.free) Row(Modifier.fillMaxWidth().padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.weight(1f).border(1.dp, ink, Soft).padding(horizontal = 18.dp, vertical = 12.dp)) {
                BasicTextField(text, { text = it }, Modifier.fillMaxWidth(), textStyle = type(color = ink), cursorBrush = SolidColor(ink))
                if (text.isEmpty()) T("type an answer", color = ink.copy(alpha = 0.6f))
            }
            Spacer(Modifier.width(8.dp))
            Btn("send", inverted = true, color = ink, on = Ink.Rupture) { once(text) }
        }
        Rule(color = ink)
        Box(Modifier.fillMaxWidth().press { once(null) }.padding(16.dp)) { T("back  ·  dismiss", size = Size.Label, color = ink) }
        Hazard(14.dp, Ink.Rupture, ink)
    }
}

/** Someone claimed this phone's invitation: its fingerprint, and the owner's yes or no. */
@Composable
fun PairRequest(claim: Claim, c: Ctx) =
    Interrupt(Ask("pair:${claim.claimant}", "mitosis", "Pair with ${claim.claimant.substringAfterLast(':').take(8)}?",
        "Check the other device shows this fingerprint:\n${claim.claimant}\nAllowing lets it read and drive this phone's conversations, run what they run, and start Orb here.", listOf("allow", "deny"), false)) { v ->
        c.v.send(if (v == "allow") "approve" else "deny")
    }
