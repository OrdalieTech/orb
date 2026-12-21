package tech.ordalie.orb.ui

import android.content.ClipboardManager
import android.content.ComponentName
import android.content.Intent
import android.content.IntentFilter
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Column
import androidx.compose.runtime.*
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.test.core.app.ActivityScenario
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import java.io.File
import java.nio.file.Files
import kotlinx.coroutines.cancel
import org.json.JSONArray
import org.json.JSONObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowEnvironment
import org.robolectric.shadows.ShadowLooper
import tech.ordalie.orb.OrbApp

/**
 * A long press on any message opens its actions (DESIGN.md, "Message actions"): an answer's
 * paragraph, your message, a code block and a table each offer theirs, and each does what it says
 * to the clipboard, the composer or the share sheet; `Select text` lets the words be selected, and
 * a tap on a link still opens it.
 */
@RunWith(AndroidJUnit4::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-xxhdpi")
class MessageActionsTest {
    @get:Rule val compose = createEmptyComposeRule()

    private val dir = Files.createTempDirectory("orb-actions").toFile()
    private val feed = File(dir, "feed").apply { writeText("") }
    private val app get() = ApplicationProvider.getApplicationContext<OrbApp>()
    private val rt get() = app.runtime
    private lateinit var activity: ComponentActivity

    private fun say(o: JSONObject) = feed.appendText("$o\n")
    private fun until(what: String, ok: () -> Boolean) {
        val end = System.currentTimeMillis() + 10_000
        while (!ok()) {
            check(System.currentTimeMillis() < end) { what }
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }
        compose.waitForIdle()
    }

    private fun span(t: String, code: Boolean = false, href: String = "") = JSONObject().put("t", t).put("c", code).apply { if (href.isNotEmpty()) put("h", href) }
    private fun md(k: String, block: JSONObject) = JSONObject().put("k", k).put("kind", "md").put("block", block)
    private fun para(vararg spans: JSONObject) = JSONObject().put("type", "p").put("spans", JSONArray(spans.toList()))
    private fun cells(vararg texts: String) = JSONArray(texts.map { JSONArray().put(span(it)) })

    private val yours = "Make the token bucket lock-free."
    private val first = "The bucket packs tokens and the last refill into one word, so tryConsume never takes a lock."
    private val second = "Under 64 goroutines p99 went from 4.82 ms to 0.19 ms."
    private val code = "func (b *Bucket) Allow() bool { return b.tryConsume(1) }"

    @Before fun orb() {
        File(dir, "liborb.so").apply { writeText("#!/bin/sh\nexec /usr/bin/tail -f '${feed.path}'\n"); setExecutable(true) }
        app.applicationInfo.nativeLibraryDir = dir.path
        ShadowEnvironment.addExternalDir(File(dir, "storage").path)
        say(JSONObject().put("t", "state").put("self", "me").put("up", true).put("tabs", JSONArray()
            .put(JSONObject().put("id", "t1").put("title", "Rate limiter refactor").put("peer", "me").put("online", true).put("loaded", true))))
        say(JSONObject().put("t", "rows").put("tab", "t1").put("at", 0).put("rows", JSONArray()
            .put(JSONObject().put("k", "0").put("kind", "you").put("text", yours).put("entry_id", "e1"))
            .put(md("1.0.0", para(span("The bucket packs tokens and the last refill into one word, so "), span("tryConsume", code = true), span(" never takes a lock."))))
            .put(md("1.0.1", para(span(second))))
            .put(md("1.0.2", para(span("the benchmark notes", href = "https://example.com/notes"))))
            .put(md("1.0.3", JSONObject().put("type", "code").put("lang", "go").put("text", code)))
            .put(md("1.0.4", JSONObject().put("type", "table").put("rows", JSONArray().put(cells("tenants", "p99")).put(cells("64", "0.19 ms")))))))
        until("the view never got the conversation") { rt.view.rows["t1"]?.size == 6 }
        val bare = ComponentName(app, ComponentActivity::class.java)
        shadowOf(app.packageManager).apply { addActivityIfNotPresent(bare); addIntentFilterForActivity(bare, IntentFilter(Intent.ACTION_MAIN).apply { addCategory(Intent.CATEGORY_LAUNCHER) }) }
        ActivityScenario.launch(ComponentActivity::class.java).onActivity {
            activity = it
            it.setContent {
                val scope = rememberCoroutineScope()
                val nav = remember { Nav(rt, scope).apply { shown = "t1" } }
                val c = remember { Ctx(rt, nav, mutableStateListOf(), {}, app, null, {}, {}, {}) {} }
                OrbTheme { Column { rt.view.tab("t1")?.let { Chat(c, it) } } }
            }
        }
        compose.waitForIdle()
    }

    @After fun stop() {
        runCatching { rt.scope.cancel() }
        ProcessHandle.current().descendants().forEach { it.destroyForcibly() }
        dir.deleteRecursively()
    }

    /** A long press on the message words that say [text] (never the composer, which may hold them too). */
    private fun hold(text: String, substring: Boolean = true) {
        compose.onNode(hasText(text, substring) and !hasSetTextAction()).performScrollTo().performTouchInput { longClick() }
        compose.waitForIdle()
    }
    private fun pick(label: String) { compose.onNodeWithText(label).performClick(); compose.waitForIdle() }
    private fun offered(vararg labels: String) {
        compose.onNodeWithContentDescription("message actions").assertIsDisplayed()
        labels.forEach { compose.onNodeWithText(it).assertIsDisplayed() }
    }
    private fun clipboard() = app.getSystemService(ClipboardManager::class.java).primaryClip?.getItemAt(0)?.text?.toString()
    private fun composer() = compose.onNode(hasSetTextAction() and !hasContentDescription("edit message"))
    /** What a text field holds, as text (its styling aside). */
    private fun SemanticsNodeInteraction.held() = fetchSemanticsNode().config[SemanticsProperties.EditableText].text

    @Test fun anAnswersParagraphCopiesItselfOrTheWholeAnswer() {
        hold(second)
        offered("Copy", "Copy whole answer", "Select text", "Quote in reply", "Share…")
        pick("Copy")
        assertEquals(second, clipboard())
        compose.onNodeWithContentDescription("copied").assertIsDisplayed()
        compose.onAllNodesWithContentDescription("message actions").assertCountEquals(0)
        hold(second)
        pick("Copy whole answer")
        assertEquals(
            "The bucket packs tokens and the last refill into one word, so `tryConsume` never takes a lock.\n\n$second\n\n" +
                "[the benchmark notes](https://example.com/notes)\n\n```go\n$code\n```\n\n| tenants | p99 |\n| --- | --- |\n| 64 | 0.19 ms |",
            clipboard(),
        )
    }

    @Test fun quoteInReplyPutsTheParagraphInTheComposerFocused() {
        hold(first.take(30))
        pick("Quote in reply")
        assertEquals("> $first\n\n", composer().held())
        composer().assertIsFocused()
    }

    @Test fun yourMessageCopiesEditsAndGoesBackIntoTheComposer() {
        hold(yours)
        offered("Copy", "Edit and branch", "Copy into the composer", "Share…", "Select text")
        pick("Copy into the composer")
        assertEquals(yours, composer().held())
        hold(yours)
        pick("Copy")
        assertEquals(yours, clipboard())
        hold(yours)
        pick("Edit and branch")
        assertEquals(yours, compose.onNodeWithContentDescription("edit message").held())
    }

    @Test fun codeAndTablesCopyAsThemselves() {
        hold(code)
        offered("Copy code", "Share…")
        compose.onAllNodesWithText("Copy whole answer").assertCountEquals(0)
        pick("Copy code")
        assertEquals(code, clipboard())
        hold("0.19 ms", substring = false)
        offered("Copy table", "Share…")
        pick("Copy table")
        assertEquals("tenants\tp99\n64\t0.19 ms", clipboard())
    }

    @Test fun shareHandsTheParagraphToTheShareSheet() {
        hold(second)
        pick("Share…")
        val sent = shadowOf(activity).nextStartedActivity
        assertEquals(Intent.ACTION_CHOOSER, sent.action)
        @Suppress("DEPRECATION") val inner = sent.getParcelableExtra<Intent>(Intent.EXTRA_INTENT)!!
        assertEquals(second, inner.getStringExtra(Intent.EXTRA_TEXT))
    }

    /** Select text hands the bubble to the system's selection until Done; then a long press opens the menu again. */
    @Test fun selectTextHoldsTheMenuUntilDone() {
        hold(second)
        pick("Select text")
        compose.onNodeWithText("Done").assertIsDisplayed()
        compose.onAllNodesWithContentDescription("message actions").assertCountEquals(0)
        compose.onNodeWithText("Done").performClick()
        compose.waitForIdle()
        compose.onAllNodesWithText("Done").assertCountEquals(0)
        hold(second)
        offered("Copy")
    }

    @Test fun aTapOnALinkStillOpensIt() {
        compose.onNodeWithText("the benchmark notes").performScrollTo().performClick()
        compose.waitForIdle()
        val opened = shadowOf(activity).nextStartedActivity
        assertEquals(Intent.ACTION_VIEW, opened.action)
        assertEquals("https://example.com/notes", opened.dataString)
        compose.onAllNodesWithContentDescription("message actions").assertCountEquals(0)
    }
}
