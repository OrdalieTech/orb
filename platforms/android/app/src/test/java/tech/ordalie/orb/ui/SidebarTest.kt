package tech.ordalie.orb.ui

import android.content.ComponentName
import android.content.Intent
import android.content.IntentFilter
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.runtime.*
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
import org.junit.Assert.assertTrue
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
 * Home holds a month and reaches back a page at a time; search reaches everything; a left swipe on
 * a row archives it (with an undo) or deletes it, asked in place first (DESIGN.md, "Sidebar length",
 * "Row actions"). The real app against a stand-in for `orb app` that logs what it is asked.
 */
@RunWith(AndroidJUnit4::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-xxhdpi")
class SidebarTest {
    @get:Rule val compose = createEmptyComposeRule()

    private val dir = Files.createTempDirectory("orb-sidebar").toFile()
    private val log = File(dir, "intents.log").apply { writeText("") }
    private val app get() = ApplicationProvider.getApplicationContext<OrbApp>()
    private val rt get() = app.runtime
    private val now = System.currentTimeMillis()
    private val day = 86_400_000L

    private fun until(what: String, ok: () -> Boolean) {
        val end = System.currentTimeMillis() + 15_000
        while (!ok()) {
            check(System.currentTimeMillis() < end) { what }
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
            compose.waitForIdle()
        }
    }

    /** Three conversations of this month and 120 held back; `older` sends 100 of them, `search` finds one Home does not list. */
    @Before fun orb() {
        val script = """
            #!/usr/bin/python3
            import json, sys
            def emit(obj):
                sys.stdout.write(json.dumps(obj) + "\n")
                sys.stdout.flush()
            def entry(key, title, ago):
                return dict(key=key, title=title, machine="me", where="This phone", folder="orb", cwd="/w/orb", modified=$now - ago, state="done", deletable=True)
            machines = [{"id": "me", "name": "This phone", "self": True, "connected": True}]
            month = [entry("t:me|%d" % i, "Recent conversation %d" % i, i * $day) for i in range(3)]
            older = [entry("t:me|o%d" % i, "Older conversation %d" % i, (40 + i) * $day) for i in range(100)]
            # As the view does: an archived conversation leaves Home, an unarchived one comes back.
            state = {"older": False, "archived": set()}
            def home():
                entries = [e for e in month + (older if state["older"] else []) if e["key"] not in state["archived"]]
                emit({"t": "home", "machines": machines, "entries": entries, "older": 20 if state["older"] else 120})
            emit({"t": "state", "self": "me", "up": True, "tabs": []})
            home()
            for line in sys.stdin:
                with open('${log.path}', "a") as f:
                    f.write(line)
                msg = json.loads(line)
                if msg.get("do") == "older":
                    state["older"] = True
                    home()
                if msg.get("do") == "archive":
                    (state["archived"].add if msg.get("archived") else state["archived"].discard)(msg.get("key"))
                    home()
                if msg.get("id") is not None:
                    found = [entry("t:me|k8s", "Kubernetes upgrade plan", 400 * $day)] if msg.get("do") == "search" else {}
                    emit({"id": msg["id"], "result": found})
        """.trimIndent()
        File(dir, "liborb.so").apply { writeText(script); setExecutable(true) }
        app.applicationInfo.nativeLibraryDir = dir.path
        ShadowEnvironment.addExternalDir(File(dir, "storage").path)
        until("the view never got Home") { rt.view.home.entries.size == 3 }
        val bare = ComponentName(app, ComponentActivity::class.java)
        shadowOf(app.packageManager).apply { addActivityIfNotPresent(bare); addIntentFilterForActivity(bare, IntentFilter(Intent.ACTION_MAIN).apply { addCategory(Intent.CATEGORY_LAUNCHER) }) }
        ActivityScenario.launch(ComponentActivity::class.java).onActivity {
            it.setContent { OrbTheme { App(rt, mutableStateListOf(), {}, mutableStateOf(null)) {} } }
        }
        compose.waitForIdle()
    }

    @After fun stop() {
        runCatching { rt.scope.cancel() }
        ProcessHandle.current().descendants().forEach { it.destroyForcibly() }
        dir.deleteRecursively()
    }

    /** What the app asked for [intent], in order. */
    private fun sent(intent: String) = log.readLines().map(::JSONObject).filter { it.optString("do") == intent }
    private fun swipeOpen(title: String) {
        compose.onNodeWithText(title).performTouchInput { swipeLeft(startX = width * 0.9f, endX = width * 0.2f) }
        compose.waitForIdle()
    }
    private val list get() = compose.onNode(hasScrollToIndexAction())

    @Test fun theListHoldsAMonthAndReachesBackAPageAtATime() {
        // Three rows leave the end in view: reaching it asks for the next page at once.
        until("the next page was never asked for") { sent("older").isNotEmpty() }
        until("the next page never came") { rt.view.home.entries.size == 103 }
        // They land under their month labels, and the end says what is still held back.
        list.performScrollToNode(hasText("Older conversation 0"))
        compose.onNodeWithText(group(now - 40 * day, false, now)).assertExists()
        list.performScrollToNode(hasText("Older conversations · 20"))
        compose.onNodeWithText("Older conversations · 20").assertIsDisplayed()
    }

    @Test fun searchReachesWhatHomeDoesNotList() {
        compose.onNodeWithContentDescription("search").performClick()
        compose.waitForIdle()
        compose.onNodeWithContentDescription("search conversations").performTextInput("kubernetes")
        compose.mainClock.advanceTimeBy(200)
        until("the view was never searched") { sent("search").isNotEmpty() }
        assertEquals("kubernetes", sent("search").last().optString("text"))
        until("the match never showed") { compose.onAllNodesWithText("Kubernetes upgrade plan").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("Older").assertIsDisplayed()
    }

    @Test fun aLeftSwipeArchivesAtOnceWithAnUndo() {
        swipeOpen("Recent conversation 1")
        compose.onNodeWithContentDescription("delete conversation").assertIsDisplayed()
        compose.onNodeWithContentDescription("archive conversation").performClick()
        compose.waitForIdle()
        compose.onAllNodesWithText("Recent conversation 1").assertCountEquals(0)
        compose.onNodeWithText("Archived").assertIsDisplayed()
        until("the archive never went") { sent("archive").isNotEmpty() }
        assertEquals("t:me|1", sent("archive").last().optString("key"))
        assertEquals(true, sent("archive").last().optBoolean("archived"))
        compose.onNodeWithText("undo").performClick()
        until("the undo never went") { sent("archive").size == 2 }
        assertEquals(false, sent("archive").last().optBoolean("archived"))
        compose.onNodeWithText("Recent conversation 1").assertIsDisplayed()
    }

    /** Undone while another row stands open (the order held), the row comes back between its neighbours at once, not at the end. */
    @Test fun anUndoneArchiveComesBackToItsPlaceWhileTheListIsHeld() {
        swipeOpen("Recent conversation 1")
        compose.onNodeWithContentDescription("archive conversation").performClick()
        until("the view never dropped it") { rt.view.home.entries.none { it.key == "t:me|1" } }
        swipeOpen("Recent conversation 0")
        compose.onNodeWithText("undo").performClick()
        compose.waitForIdle()
        // At once, before the view lists it again.
        fun top(t: String) = compose.onNodeWithText(t).fetchSemanticsNode().boundsInRoot.top
        assertTrue("it did not come back between its neighbours", top("Recent conversation 0") < top("Recent conversation 1") && top("Recent conversation 1") < top("Recent conversation 2"))
        until("the view never listed it again") { rt.view.home.entries.any { it.key == "t:me|1" } }
        assertTrue("it moved once the view listed it again", top("Recent conversation 0") < top("Recent conversation 1") && top("Recent conversation 1") < top("Recent conversation 2"))
        // The other row still stands open: the order was held all along.
        compose.onNodeWithContentDescription("archive conversation").assertIsDisplayed()
    }

    @Test fun theUndoLastsFiveSeconds() {
        swipeOpen("Recent conversation 1")
        compose.onNodeWithContentDescription("archive conversation").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Archived").assertIsDisplayed()
        compose.mainClock.advanceTimeBy(4_000)
        compose.onNodeWithText("Archived").assertIsDisplayed()
        compose.mainClock.advanceTimeBy(1_500)
        compose.waitForIdle()
        compose.onAllNodesWithText("Archived").assertCountEquals(0)
    }

    @Test fun deleteAsksInPlaceAndOnlyTheSecondPressDeletes() {
        swipeOpen("Recent conversation 2")
        compose.onNodeWithContentDescription("delete conversation").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Delete forever?").assertIsDisplayed()
        Thread.sleep(200); ShadowLooper.idleMainLooper()
        assertTrue("it deleted without asking", sent("delete").isEmpty())
        compose.onNodeWithText("keep").performClick()
        compose.waitForIdle()
        compose.onAllNodesWithText("Delete forever?").assertCountEquals(0)
        compose.onNodeWithText("Recent conversation 2").assertIsDisplayed()
        swipeOpen("Recent conversation 2")
        compose.onNodeWithContentDescription("delete conversation").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("delete").performClick()
        until("the delete never went") { sent("delete").isNotEmpty() }
        assertEquals("t:me|2", sent("delete").single().optString("key"))
        compose.onAllNodesWithText("Recent conversation 2").assertCountEquals(0)
    }
}
