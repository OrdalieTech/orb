package tech.ordalie.orb.ui

import androidx.compose.animation.core.*
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.*
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.semantics.*
import androidx.compose.ui.unit.*
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import tech.ordalie.orb.core.*

/**
 * The question takeover, the one full-colour surface: the whole screen in vermilion, its title
 * card, where it comes from, the question, its detail, the choices as rows with their keys (the
 * suggested one white), a reply when it takes one, and later. It wipes in from the top; a choice
 * flashes its row, then the page wipes away downward before the answer goes.
 */
@Composable
fun Interrupt(a: Ask, where: String = "", answer: (String?) -> Unit) = key(a) { Takeover(a, where, answer) }

@Composable
private fun Takeover(a: Ask, where: String, answer: (String?) -> Unit) {
    val (kanji, word) = when (a.owner) { "permissions" -> "承認" to "Approval"; "mitosis" -> "接続" to "Pairing"; else -> "質問" to "Question" }
    // An approval or a pairing weighs its choices equally; a question leads with its first.
    val neutral = a.owner == "permissions" || a.owner == "mitosis"
    var text by remember { mutableStateOf("") }
    // A reply is typed on demand, from its hint or the keyboard's tab, so the choices lead.
    var replying by remember { mutableStateOf(false) }
    val replyFocus = remember { androidx.compose.ui.focus.FocusRequester() }
    LaunchedEffect(replying) { if (replying) runCatching { replyFocus.requestFocus() } }
    val red = p.rupture
    val white = Ink.White
    val shade = Color.Black.copy(alpha = 0.2f)
    val reduced = LocalReducedMotion.current
    val scope = rememberCoroutineScope()
    // The wipe: how far down the page is drawn, and from where (leaving, its top moves down).
    val reveal = remember { Animatable(if (reduced) 1f else 0f) }
    val content = remember { Animatable(if (reduced) 1f else 0f) }
    val leave = remember { Animatable(0f) }
    var flashed by remember { mutableStateOf<String?>(null) }
    // Each ask is answered once: the view moves to a questionnaire's next question at the first
    // answer, so a second tap would answer that one too. One that did not take comes back.
    var answered by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        if (reduced) return@LaunchedEffect
        launch { reveal.animateTo(1f, tween(260, easing = Motion.Drawer)) }
        delay(140); content.animateTo(1f, tween(120, easing = Motion.Out))
    }
    LaunchedEffect(answered) {
        if (!answered) return@LaunchedEffect
        delay(3000)
        answered = false; flashed = null; leave.snapTo(0f)
    }
    fun once(v: String?) {
        if (answered) return
        answered = true
        // The answer goes at once; the page flashes the choice and wipes away while the app holds it.
        answer(v)
        if (!reduced) scope.launch {
            if (v != null) { flashed = v; delay(100) }
            leave.animateTo(1f, tween(200, easing = Motion.In))
        }
    }
    val gone = leave.value >= 1f
    if (gone) return
    BoxWithConstraints(
        Modifier.fillMaxSize().drawWithContent {
            clipRect(top = size.height * leave.value, bottom = size.height * reveal.value) { this@drawWithContent.drawContent() }
        }.background(red).press {}.statusBarsPadding().navigationBarsPadding().imePadding().semantics { paneTitle = word },
    ) {
        // A tool's arguments can run to pages: the detail scrolls within its own block, so the choices stay in view under it.
        val detailMax = maxHeight * 0.32f
        Column(Modifier.fillMaxSize().graphicsLayer { alpha = content.value }) {
            Column(Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()).padding(start = 24.dp, end = 24.dp, top = 40.dp, bottom = 16.dp), verticalArrangement = Arrangement.spacedBy(22.dp)) {
                TitleCard(kanji, word, size = 68.sp, ink = white, wordSize = 17.sp, wordInk = white.copy(alpha = 0.9f), wordWeight = Regular)
                if (where.isNotEmpty()) Row(Modifier.padding(top = 2.dp), verticalAlignment = Alignment.CenterVertically) {
                    Diamond(white, 8.dp)
                    Spacer(Modifier.width(9.dp))
                    T(where, size = Size.Ui, color = white.copy(alpha = 0.88f), lines = 1)
                }
                // Orb's prompts put the request on the first line and its evidence below.
                val lines = a.title.lines()
                BasicText(lines.first(), style = type(25.sp, white, Strong).copy(lineHeight = 1.3.em))
                val detail = (lines.drop(1) + a.message).filter(String::isNotBlank).joinToString("\n")
                if (detail.isNotEmpty()) Box(Modifier.fillMaxWidth().heightIn(max = detailMax).clip(Bubble).background(Color.Black.copy(alpha = 0.18f)).verticalScroll(rememberScrollState())) {
                    BasicText(detail, Modifier.padding(horizontal = 14.dp, vertical = 12.dp), style = mono(Size.Secondary, white).copy(lineHeight = 1.6.em))
                }
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    a.choices.forEachIndexed { i, choice ->
                        val lead = i == 0 && !neutral
                        // Orb's own prompts lead with their key ("y approve once"); others get one.
                        val keyed = Regex("^([a-z]) (.+)").find(choice)
                        val key = keyed?.groupValues?.get(1) ?: when (choice) { "allow" -> "y"; "deny" -> "n"; else -> (i + 1).toString() }
                        val flash = flashed == choice
                        val (fill, ink) = when {
                            flash -> (if (lead) red else white) to (if (lead) white else red)
                            lead -> white to red
                            else -> white.copy(alpha = 0.13f).compositeOver(red) to white
                        }
                        Row(Modifier.fillMaxWidth().height(54.dp).press { once(choice) }.clip(Bubble).background(fill).padding(horizontal = 14.dp), verticalAlignment = Alignment.CenterVertically) {
                            Key(key, fill = if (lead != flash) red else shade, ink = white)
                            Spacer(Modifier.width(14.dp))
                            T(keyed?.groupValues?.get(2) ?: choice, size = 16.sp, weight = if (lead) Strong else Regular, color = ink, lines = 1)
                        }
                    }
                    if (a.free && replying) Row(Modifier.fillMaxWidth().heightIn(min = 54.dp).clip(Bubble).background(white.copy(alpha = 0.13f).compositeOver(red)), verticalAlignment = Alignment.CenterVertically) {
                        Box(Modifier.weight(1f).padding(horizontal = 14.dp, vertical = 14.dp)) {
                            BasicTextField(text, { text = it }, Modifier.fillMaxWidth().focusRequester(replyFocus).semantics { contentDescription = "reply" }, textStyle = type(16.sp, white), cursorBrush = SolidColor(white))
                            if (text.isEmpty()) T("type a reply", size = 16.sp, color = white.copy(alpha = 0.7f), lines = 1)
                        }
                        Row(Modifier.press { if (text.isNotBlank()) once(text) }.padding(horizontal = 14.dp, vertical = 14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
                            Key("⏎", fill = shade, ink = white)
                            T("send", size = Size.Caption, color = white.copy(alpha = 0.88f))
                        }
                    }
                }
            }
            Row(Modifier.fillMaxWidth().padding(start = 24.dp, end = 16.dp, top = 12.dp, bottom = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(18.dp, Alignment.End)) {
                if (a.choices.size > 1) Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Key(keyOf(a.choices.first(), 0), fill = shade, ink = white)
                    T("–", size = Size.Caption, color = white.copy(alpha = 0.8f))
                    Key(keyOf(a.choices.last(), a.choices.lastIndex), fill = shade, ink = white)
                    T("answer", size = Size.Caption, color = white.copy(alpha = 0.8f))
                }
                if (a.free && !replying) Row(Modifier.press { replying = true }.padding(vertical = 12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
                    Key("tab", fill = shade, ink = white)
                    T("type a reply", size = Size.Caption, color = white.copy(alpha = 0.88f))
                }
                Row(Modifier.press { once(null) }.semantics { contentDescription = "later" }.padding(vertical = 12.dp, horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
                    Key("esc", fill = shade, ink = white)
                    T("later", size = Size.Caption, color = white.copy(alpha = 0.88f))
                }
            }
        }
    }
}

private fun keyOf(choice: String, i: Int) = Regex("^([a-z]) ").find(choice)?.groupValues?.get(1) ?: when (choice) { "allow" -> "y"; "deny" -> "n"; else -> (i + 1).toString() }

/** Someone claimed this phone's invitation: its fingerprint, and the owner's yes or no. */
@Composable
fun PairRequest(claim: Claim, c: Ctx) =
    Interrupt(Ask("pair:${claim.claimant}", "mitosis", "Pair with ${claim.claimant.substringAfterLast(':').take(8)}?",
        "Check the other device shows this fingerprint:\n${claim.claimant}\nAllowing lets it read and drive this phone's conversations, run what they run, and start Orb here.", listOf("allow", "deny"), false), "this phone") { v ->
        c.v.send(if (v == "allow") "approve" else "deny")
    }
