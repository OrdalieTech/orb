package tech.ordalie.orb.ui

import android.content.ComponentName
import android.content.Intent
import android.content.IntentFilter
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Column
import androidx.compose.runtime.*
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
 * Loading earlier messages never moves what is on screen (DESIGN.md, "Earlier messages"): the
 * control waits, unpressable, while older rows are asked for; they arrive above, the turn that was
 * on screen staying where it was; with nothing after 10 s, the control can be pressed again.
 */
@RunWith(AndroidJUnit4::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-xxhdpi")
class EarlierMessagesTest {
    @get:Rule val compose = createEmptyComposeRule()

    private val dir = Files.createTempDirectory("orb-earlier").toFile()
    private val feed = File(dir, "feed").apply { writeText("") }
    private val app get() = ApplicationProvider.getApplicationContext<OrbApp>()
    private val rt get() = app.runtime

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

    /** Messages [from] to [to] of the session, a question and its answer each, keyed by their place in it as the view keys them. */
    private fun messages(from: Int, to: Int) = JSONArray().apply {
        for (m in from until to step 2) {
            put(JSONObject().put("k", "$m.0").put("kind", "you").put("text", "Question $m about the gateway"))
            put(JSONObject().put("k", "${m + 1}.0").put("kind", "md").put("block", JSONObject().put("type", "p").put("spans", JSONArray()
                .put(JSONObject().put("t", "Answer ${m + 1}: the bucket refills lazily on read, so a tenant that stays quiet costs nothing until it comes back.")))))
        }
    }

    @Before fun orb() {
        File(dir, "liborb.so").apply { writeText("#!/bin/sh\nexec /usr/bin/tail -f '${feed.path}'\n"); setExecutable(true) }
        app.applicationInfo.nativeLibraryDir = dir.path
        ShadowEnvironment.addExternalDir(File(dir, "storage").path)
        say(JSONObject().put("t", "state").put("self", "me").put("up", true).put("tabs", JSONArray()
            .put(JSONObject().put("id", "t1").put("title", "Rate limiter refactor").put("peer", "me").put("online", true).put("loaded", true).put("earlier", true))))
        // As the view loads a window of a long conversation: more than a screen of it, so nothing has to stretch to fill one.
        say(JSONObject().put("t", "rows").put("tab", "t1").put("at", 0).put("rows", messages(40, 80)))
        until("the view never got the conversation") { rt.view.rows["t1"]?.size == 40 }
        val bare = ComponentName(app, ComponentActivity::class.java)
        shadowOf(app.packageManager).apply { addActivityIfNotPresent(bare); addIntentFilterForActivity(bare, IntentFilter(Intent.ACTION_MAIN).apply { addCategory(Intent.CATEGORY_LAUNCHER) }) }
        ActivityScenario.launch(ComponentActivity::class.java).onActivity {
            it.setContent {
                val scope = rememberCoroutineScope()
                val nav = remember { Nav(rt, scope) }
                val c = remember { Ctx(rt, nav, mutableStateListOf(), {}, app, null, {}, {}, {}) {} }
                OrbTheme { Column { rt.view.tab("t1")?.let { Chat(c, it) } } }
            }
        }
        compose.waitForIdle()
        // Read up to the top, where the control waits.
        compose.onNode(hasScrollToIndexAction()).performScrollToIndex(0)
        compose.waitForIdle()
    }

    @After fun stop() {
        runCatching { rt.scope.cancel() }
        ProcessHandle.current().descendants().forEach { it.destroyForcibly() }
        dir.deleteRecursively()
    }

    private fun top(text: String) = compose.onNodeWithText(text, substring = true).fetchSemanticsNode().boundsInRoot.top

    @Test fun olderMessagesArriveAboveWithoutMovingWhatIsOnScreen() {
        val first = top("Question 40")
        val second = top("Answer 41")
        compose.onNodeWithText("Earlier messages").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Loading earlier messages").assertIsDisplayed().assertIsNotEnabled()
        // The view sends the conversation again from its new start: twenty older messages above.
        say(JSONObject().put("t", "rows").put("tab", "t1").put("at", 0).put("rows", JSONArray().apply {
            val older = messages(20, 40); for (i in 0 until older.length()) put(older.get(i))
            val shown = messages(40, 80); for (i in 0 until shown.length()) put(shown.get(i))
        }))
        until("the older rows never came") { rt.view.rows["t1"]?.size == 60 }
        compose.waitForIdle()
        assertEquals(first, top("Question 40"), 0.5f)
        assertEquals(second, top("Answer 41"), 0.5f)
        compose.onAllNodesWithText("Loading earlier messages").assertCountEquals(0)
        // What came is there, above: scrolling up a little reaches the newest of it.
        compose.onNode(hasScrollToIndexAction()).performTouchInput { swipeDown(startY = centerY - 200f, endY = centerY) }
        compose.waitForIdle()
        compose.onNodeWithText("Answer 39", substring = true).assertExists()
    }

    /** The row being read, wherever it sits on screen, stays exactly where it was while a page loads above it. */
    @Test fun aChosenRowKeepsItsPlaceOnScreenWhileAPageLoads() {
        // The lowest of these the screen shows whole: well under the top, where nothing pins it by itself.
        val chosen = listOf("Answer 45", "Question 44", "Answer 43", "Question 42", "Answer 41").first { text ->
            runCatching { compose.onNodeWithText(text, substring = true).assertIsDisplayed() }.isSuccess
        }
        val before = compose.onNodeWithText(chosen, substring = true).fetchSemanticsNode().boundsInRoot
        compose.onNodeWithText("Earlier messages").performClick()
        compose.waitForIdle()
        say(JSONObject().put("t", "rows").put("tab", "t1").put("at", 0).put("rows", JSONArray().apply {
            val older = messages(20, 40); for (i in 0 until older.length()) put(older.get(i))
            val shown = messages(40, 80); for (i in 0 until shown.length()) put(shown.get(i))
        }))
        until("the older rows never came") { rt.view.rows["t1"]?.size == 60 }
        compose.waitForIdle()
        val after = compose.onNodeWithText(chosen, substring = true).fetchSemanticsNode().boundsInRoot
        assertEquals("$chosen moved", before.top, after.top, 0.5f)
        assertEquals("$chosen moved", before.left, after.left, 0.5f)
    }

    @Test fun nothingAfterTenSecondsLetsItBePressedAgain() {
        compose.onNodeWithText("Earlier messages").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Loading earlier messages").assertIsNotEnabled()
        compose.mainClock.advanceTimeBy(9_000)
        compose.onNodeWithText("Loading earlier messages").assertIsNotEnabled()
        compose.mainClock.advanceTimeBy(1_100)
        compose.waitForIdle()
        compose.onNodeWithText("Earlier messages").assertIsDisplayed().assertIsEnabled()
    }
}
