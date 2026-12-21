package tech.ordalie.orb.ui

import android.content.ComponentName
import android.content.Intent
import android.content.IntentFilter
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.runtime.*
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.test.core.app.ActivityScenario
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import java.io.File
import java.nio.file.Files
import kotlinx.coroutines.cancel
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
 * A conversation is pushed over Home and goes back with the chevron, the system's back or a swipe
 * to the right that starts anywhere on it: clearly sideways, past a third of the width or flicked,
 * and never over something that scrolls sideways itself. Leftward swipes do nothing, there being no
 * paging between conversations, and vertical drags scroll. Pushed screens go back the same way. Only
 * the conversation on screen is shown to the view (DESIGN.md, "Phones and narrow Web").
 */
@RunWith(AndroidJUnit4::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-xxhdpi")
class PushBackTest {
    @get:Rule val compose = createEmptyComposeRule()

    private val dir = Files.createTempDirectory("orb-push").toFile()
    private val log = File(dir, "intents.log").apply { writeText("") }
    private val app get() = ApplicationProvider.getApplicationContext<OrbApp>()
    private val rt get() = app.runtime
    private lateinit var activity: ComponentActivity
    private var shortcut: (android.view.KeyEvent) -> Boolean = { false }

    private fun until(what: String, ok: () -> Boolean) {
        val end = System.currentTimeMillis() + 15_000
        while (!ok()) {
            check(System.currentTimeMillis() < end) { what }
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }
    }

    /** Two conversations loaded; opening a row answers with the first. */
    @Before fun orb() {
        val script = """
            #!/usr/bin/python3
            import json, sys
            def emit(obj):
                sys.stdout.write(json.dumps(obj) + "\n")
                sys.stdout.flush()
            def tab(id, title, busy=False):
                return dict(id=id, title=title, peer="me", where="This phone", cwd="/w/orb", online=True, loaded=True, busy=busy)
            def entry(key, title, tab):
                return dict(key=key, title=title, machine="me", where="This phone", folder="orb", cwd="/w/orb", modified=1797775800000, state="done", tab=tab)
            emit({"t": "state", "self": "me", "up": True, "tabs": [tab("t1", "Rate limiter refactor", True), tab("t2", "Payments latency spike")]})
            emit({"t": "home", "machines": [{"id": "me", "name": "This phone", "self": True, "connected": True}],
                  "entries": [entry("t:me|rl", "Rate limiter refactor", "t1"), entry("t:me|pay", "Payments latency spike", "t2")]})
            # More than a screen of answer, then a table too wide for the phone: it scrolls sideways.
            def cells(*texts):
                return [[{"t": t}] for t in texts]
            rows = [dict(k="%d.0" % i, kind="md", block=dict(type="p", spans=[{"t": "Paragraph %d: the bucket refills lazily on read, so a quiet tenant costs nothing until it comes back." % i}])) for i in range(30)]
            rows.append(dict(k="30.0", kind="md", block=dict(type="table", rows=[
                cells("tenants on the gateway", "mutex p50 per call", "mutex p99 per call", "bucket p50 per call", "bucket p99 per call", "allocations per call"),
                cells("64 tenants, steady load", "0.41 ms per call", "4.82 ms per call", "0.05 ms per call", "0.19 ms per call", "zero per call")])))
            emit({"t": "rows", "tab": "t1", "at": 0, "rows": rows})
            for line in sys.stdin:
                with open('${log.path}', "a") as f:
                    f.write(line)
                msg = json.loads(line)
                if msg.get("id") is not None:
                    emit({"id": msg["id"], "result": {"tab": "t1"} if msg.get("do") == "open" else {}})
        """.trimIndent()
        File(dir, "liborb.so").apply { writeText(script); setExecutable(true) }
        app.applicationInfo.nativeLibraryDir = dir.path
        ShadowEnvironment.addExternalDir(File(dir, "storage").path)
        until("the view never got its state") { rt.view.state.tabs.size == 2 && rt.view.home.entries.size == 2 }
        val bare = ComponentName(app, ComponentActivity::class.java)
        shadowOf(app.packageManager).apply { addActivityIfNotPresent(bare); addIntentFilterForActivity(bare, IntentFilter(Intent.ACTION_MAIN).apply { addCategory(Intent.CATEGORY_LAUNCHER) }) }
        ActivityScenario.launch(ComponentActivity::class.java).onActivity {
            activity = it
            it.setContent { OrbTheme { App(rt, mutableStateListOf(), {}, mutableStateOf(null)) { shortcut = it } } }
        }
        compose.waitForIdle()
    }

    @After fun stop() {
        runCatching { rt.scope.cancel() }
        ProcessHandle.current().descendants().forEach { it.destroyForcibly() }
        dir.deleteRecursively()
    }

    private fun onHome() = compose.onAllNodesWithContentDescription("new conversation").fetchSemanticsNodes().isNotEmpty()
    private fun inConversation() = compose.onAllNodesWithContentDescription("home").fetchSemanticsNodes().isNotEmpty() && !onHome()

    /** Waits for the view to be asked to follow [tabs] at full pace, and nothing else. */
    private fun followed(tabs: List<String>) = until("the view was not asked to follow $tabs: ${log.readText()}") {
        val show = log.readLines().map(::JSONObject).lastOrNull { it.optString("do") == "show" }?.getJSONArray("tabs")
        show != null && List(show.length()) { show.getString(it) } == tabs
    }

    private fun open() {
        compose.onNodeWithText("Rate limiter refactor").performClick()
        until("the conversation never opened") { compose.waitForIdle(); inConversation() }
    }

    /** A drag across the page, a third of the way down: over the answer's words, clear of the table. */
    private fun drag(from: Float, to: Float, ms: Long) = compose.onRoot().performTouchInput { swipe(Offset(from, height * 0.3f), Offset(to, height * 0.3f), ms) }
    private fun width() = compose.onRoot().fetchSemanticsNode().size.width.toFloat()
    private fun left(text: String) = compose.onNodeWithText(text).fetchSemanticsNode().boundsInRoot.left
    private fun top(text: String) = compose.onNodeWithText(text, substring = true).fetchSemanticsNode().boundsInRoot.top

    @Test fun aConversationIsPushedOverHomeAndOnlyItIsFollowed() {
        assertEquals(true, onHome())
        open()
        followed(listOf("t1"))
        compose.onNodeWithContentDescription("home").performClick()
        compose.waitForIdle()
        assertEquals(true, onHome())
        followed(emptyList())
    }

    @Test fun escStopsTheRunOfTheConversationOnScreen() {
        val esc = android.view.KeyEvent(android.view.KeyEvent.ACTION_DOWN, android.view.KeyEvent.KEYCODE_ESCAPE)
        assertEquals(true, shortcut(esc))
        open()
        assertEquals("esc on Home stopped a run", false, log.readText().contains("\"do\":\"abort\""))
        assertEquals(true, shortcut(esc))
        until("esc never stopped the run") { log.readText().contains("\"do\":\"abort\"") }
        assertEquals(true, inConversation())
    }

    @Test fun aLeftwardSwipeNeverPagesAndARightwardOneGoesBackFromMidScreen() {
        // On Home, leftward across a row: no page comes and the row does not open; it shows its keys
        // (DESIGN.md, "Row actions"), and a tap on it puts them away.
        compose.onNodeWithText("Rate limiter refactor").performTouchInput { swipe(Offset(width * 0.85f, centerY), Offset(width * 0.15f, centerY), 200) }
        compose.waitForIdle()
        Thread.sleep(300)
        ShadowLooper.idleMainLooper()
        assertEquals("a sideways swipe opened the row it crossed", false, log.readText().contains("\"do\":\"open\""))
        assertEquals(true, onHome())
        compose.onNodeWithContentDescription("archive conversation").assertIsDisplayed()
        compose.onNodeWithText("Rate limiter refactor").performClick()
        compose.waitForIdle()
        assertEquals("a tap on an open row opened it", false, log.readText().contains("\"do\":\"open\""))
        open()
        val w = width()
        drag(w * 0.8f, w * 0.1f, 200)
        compose.waitForIdle()
        assertEquals("a leftward swipe moved away from the conversation", true, inConversation())
        followed(listOf("t1"))
        // To the right from the middle of the page: Home.
        drag(w * 0.3f, w * 0.95f, 200)
        compose.waitForIdle()
        assertEquals(true, onHome())
    }

    @Test fun aSwipeBackGoesHomePastAThirdOrOnAFlick() {
        open()
        val w = width()
        // Short of a third, slowly: it springs back.
        drag(w * 0.4f, w * 0.65f, 800)
        compose.waitForIdle()
        assertEquals(true, inConversation())
        // Past a third: Home.
        drag(w * 0.2f, w * 0.8f, 600)
        compose.waitForIdle()
        assertEquals(true, onHome())
        // A short flick, well over 650 dp/s: Home too.
        open()
        drag(w * 0.4f, w * 0.55f, 40)
        compose.waitForIdle()
        assertEquals(true, onHome())
    }

    /** Over a table too wide for the phone, a swipe either way scrolls the table and never leaves. */
    @Test fun aSwipeOverSomethingThatScrollsSidewaysScrollsIt() {
        open()
        val cell = "mutex p50 per call"
        val at = left(cell)
        compose.onNodeWithText(cell).performTouchInput { swipe(center, center - Offset(width * 0.9f, 0f), 300) }
        compose.waitForIdle()
        val scrolled = left(cell)
        assertEquals("the table did not scroll", true, scrolled < at - 20f)
        compose.onNodeWithText(cell).performTouchInput { swipe(center, center + Offset(width * 0.9f, 0f), 300) }
        compose.waitForIdle()
        assertEquals("a swipe over the table left the conversation", true, inConversation())
        assertEquals("the table did not scroll back", true, left(cell) > scrolled + 20f)
    }

    /** A drag that is mostly vertical, even leaning right, scrolls the conversation and stays. */
    @Test fun aMostlyVerticalDragScrolls() {
        open()
        val line = "Paragraph 29"
        val before = top(line)
        compose.onRoot().performTouchInput { swipe(Offset(width * 0.3f, height * 0.3f), Offset(width * 0.45f, height * 0.7f), 300) }
        compose.waitForIdle()
        assertEquals("a vertical drag left the conversation", true, inConversation())
        assertEquals("the conversation did not scroll", true, top(line) > before + 50f)
    }

    @Test fun theSystemBackGoesHomeAndTheDraftWaits() {
        open()
        compose.onNode(hasSetTextAction()).performTextInput("half a thought")
        activity.onBackPressedDispatcher.onBackPressed()
        compose.waitForIdle()
        assertEquals(true, onHome())
        open()
        compose.onNode(hasSetTextAction()).assertTextContains("half a thought")
    }

    @Test fun aPushedScreenGoesBackTheSameWay() {
        compose.onNodeWithContentDescription("overview, usage and settings").performClick()
        compose.waitForIdle()
        compose.onAllNodesWithText("Settings").onFirst().performClick()
        compose.waitForIdle()
        assertEquals(false, onHome())
        val w = width()
        drag(w * 0.8f, w * 0.1f, 200)
        compose.waitForIdle()
        assertEquals("a leftward swipe left Settings", false, onHome())
        drag(w * 0.3f, w * 0.95f, 200)
        compose.waitForIdle()
        assertEquals(true, onHome())
    }
}
