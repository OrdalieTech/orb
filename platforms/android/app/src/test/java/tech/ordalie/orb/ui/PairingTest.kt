package tech.ordalie.orb.ui

import android.content.Intent
import android.graphics.Typeface
import android.net.Uri
import android.text.SpannableString
import android.text.style.StyleSpan
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.test.core.app.ActivityScenario
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import java.io.File
import java.nio.file.Files
import org.junit.After
import org.junit.Assert.*
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowEnvironment
import org.robolectric.shadows.ShadowLooper
import tech.ordalie.orb.MainActivity
import tech.ordalie.orb.OrbApp

/**
 * A code photographed with the phone's camera (an orb-mitosis: link) opens the app on its
 * invitation, and the pairing it starts ends with the Pair screen. The real activity, app and
 * view client, fed by a stand-in for `orb app` that reads any code as an invitation from one
 * computer, waits for that computer's yes once asked to join, and notes every intent it hears.
 */
@RunWith(AndroidJUnit4::class)
@Config(sdk = [35]) // Robolectric runs 36 on Java 21 only; the build uses 17
class PairingTest {
    @get:Rule val compose = createEmptyComposeRule()

    private val dir = Files.createTempDirectory("orb-pair").toFile()
    private val heard = File(dir, "heard").apply { writeText("") }
    private val app get() = ApplicationProvider.getApplicationContext<OrbApp>()
    private val code = "orb-mitosis:v1:eyJpbnZpdGF0aW9uX2lkIjoicGFpciJ9-_eyJ0b2tlbiI6Ii0_In0"

    @Before fun fakeOrb() {
        val expires = System.currentTimeMillis() / 1000 + 600
        File(dir, "liborb.so").apply {
            writeText("""
                #!/bin/sh
                PATH=/usr/bin:/bin
                state() { printf '{"t":"state","self":"orb:phone","up":true,"joining":"%s"}\n' "¤1"; }
                state ""
                while IFS= read -r line; do
                  printf '%s\n' "¤line" >> '${heard.path}'
                  id=¤(printf '%s' "¤line" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')
                  case "¤line" in *'"do":"invitation"'*) case "¤line" in *v1:old*)
                    printf '{"t":"reply","id":"%s","error":"invitation expired; create a new one on the other device"}\n' "¤id"; continue ;; esac ;; esac
                  case "¤line" in
                    *'"do":"invitation"'*) printf '{"t":"reply","id":"%s","result":{"peer":"orb:computer-7f3a","expires":$expires}}\n' "¤id"; continue ;;
                    *'"do":"join"'*) state waiting; continue ;;
                    *'"do":"join.cancel"'*) state "" ;;
                  esac
                  [ -n "¤id" ] && printf '{"t":"reply","id":"%s"}\n' "¤id"
                done
            """.trimIndent().replace('¤', '$') + "\n")
            setExecutable(true)
        }
        app.applicationInfo.nativeLibraryDir = dir.path
        ShadowEnvironment.addExternalDir(File(dir, "storage").path) // the phone's storage, which the Linux asks about
    }

    @After fun clean() { dir.deleteRecursively() }

    private fun until(what: String, ok: () -> Boolean) {
        val end = System.currentTimeMillis() + 10_000
        while (!ok()) {
            check(System.currentTimeMillis() < end) { what }
            ShadowLooper.idleMainLooper()
            compose.waitForIdle()
            Thread.sleep(20)
        }
    }
    private fun shows(text: String) = compose.onAllNodesWithText(text, substring = true).fetchSemanticsNodes().isNotEmpty()
    private fun photographed(code: String = this.code) = ActivityScenario.launch<MainActivity>(Intent(Intent.ACTION_VIEW, Uri.parse(code), app, MainActivity::class.java))

    @Test fun aPhotographedCodeReadsAsTheInvitationItIs() {
        photographed().use {
            // The card names the computer in full, which the field's "from" line does not.
            until("the invitation never showed as a card") { shows("orb:computer-7f3a") }
            assertTrue(shows("valid 9:5") || shows("valid 10:00"))
            // The view reads the code exactly as the camera handed it over, base64url's - and _ included.
            assertTrue(heard.readText().contains("\"text\":\"$code\""))
        }
    }

    @Test fun aCodeSharedAsStyledTextOpensItsInvitation() {
        val text = SpannableString("orb mitosis join $code").apply { setSpan(StyleSpan(Typeface.BOLD), 0, 3, 0) }
        val share = Intent(Intent.ACTION_SEND).setClass(app, MainActivity::class.java).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text)
        ActivityScenario.launch<MainActivity>(share).use {
            until("a code shared as styled text never opened its invitation") { shows("orb:computer-7f3a") }
        }
    }

    @Test fun anExpiredCodeSaysSoAsItArrives() {
        photographed("orb-mitosis:v1:old").use {
            until("an expired code waited for a tap on pair to say so") { shows("invitation expired") }
        }
    }

    @Test fun leavingThePairScreenCancelsItsPairing() {
        photographed().use { scenario ->
            until("the Pair screen never opened") { shows("Paste the code") || shows("orb:computer-7f3a") }
            compose.onNodeWithText("pair").performClick()
            until("the pairing never started") { shows("Approve on the computer") }
            // Back, as the screen's own ‹ does, gives the code up: the next code opens on a clean screen.
            scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }
            until("leaving the screen left its pairing running") { heard.readText().contains("\"do\":\"join.cancel\"") }
        }
    }

    @Test fun anInvitationIsTheCodeHoweverItIsWrapped() {
        assertTrue(isInvitation(code))
        assertTrue(isInvitation("  orb mitosis join $code\n"))
        assertTrue(isInvitation("https://ordalietech.github.io/orb/#$code"))
        assertTrue(isInvitation("""{"invitation_id":"pair","peer_id":"orb:computer-7f3a"}"""))
        assertFalse(isInvitation("ABCD-EFGH-JKMN")) // a short code is for a terminal's orb mitosis join
        assertFalse(isInvitation("https://example.com/menu"))
    }
}
