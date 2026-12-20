package tech.ordalie.orb.ui

import android.content.ComponentName
import android.content.Intent
import android.content.IntentFilter
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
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
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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
 * Conversations are never closed (docs/DECISIONS.md): the view keeps what is loaded, in its order,
 * and the app neither closes nor moves one. Its menus tidy the history instead, every running Orb
 * can be opened, and a row's news comes from its Home entry, loaded or not. Fed by a stand-in for
 * `orb app` that keeps every intent it hears.
 */
@RunWith(AndroidJUnit4::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-xxhdpi")
class NoCloseTest {
    @get:Rule val compose = createEmptyComposeRule()

    private val dir = Files.createTempDirectory("orb-no-close").toFile()
    private val log = File(dir, "intents.log").apply { writeText("") }
    private val app get() = ApplicationProvider.getApplicationContext<OrbApp>()
    private val rt get() = app.runtime
    private val picked = mutableListOf<Picker>()

    private fun until(what: String, ok: () -> Boolean) {
        val end = System.currentTimeMillis() + 10_000
        while (!ok()) {
            check(System.currentTimeMillis() < end) { what }
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }
        compose.waitForIdle()
    }

    /** Two conversations loaded (one working), one unloaded with news; one Orb running, the loaded one's. */
    @Before fun orb() {
        val script = """
            #!/usr/bin/python3
            import json, sys
            def emit(obj):
                sys.stdout.write(json.dumps(obj) + "\n")
                sys.stdout.flush()
            def tab(id, title, **more):
                return dict(id=id, title=title, peer="me", where="This phone", cwd="/w/orb", online=True, loaded=True, **more)
            def entry(key, title, state, tab="", unread=0, deletable=True):
                return dict(key=key, title=title, machine="me", where="This phone", folder="orb", cwd="/w/orb", modified=1797775800000, state=state, tab=tab, unread=unread, deletable=deletable)
            emit({"t": "state", "self": "me", "up": True, "tabs": [tab("t1", "Rate limiter refactor", busy=True), tab("t2", "Payments latency spike", unread=2)]})
            emit({"t": "home", "machines": [{"id": "me", "name": "This phone", "self": True, "connected": True, "running": [{"instance": "i-rl", "label": "Rate limiter refactor", "busy": True}]}],
                  "entries": [entry("t:me|rl", "Rate limiter refactor", "working", "t1"), entry("t:me|pay", "Payments latency spike", "done", "t2", 2),
                              entry("t:me|alp", "Alpine log parser", "failed", "", 1)]})
            while True:
                line = sys.stdin.readline()
                if not line:
                    break
                with open('${log.path}', "a") as f:
                    f.write(line)
                msg = json.loads(line)
                if msg.get("id") is not None:
                    emit({"id": msg["id"], "result": {"tab": "t1"} if msg.get("do") == "open" else {}})
        """.trimIndent()
        File(dir, "liborb.so").apply { writeText(script); setExecutable(true) }
        app.applicationInfo.nativeLibraryDir = dir.path
        ShadowEnvironment.addExternalDir(File(dir, "storage").path)
        until("the view never got its state") { rt.view.state.tabs.size == 2 && rt.view.home.entries.size == 3 }
    }

    @After fun stop() {
        runCatching { rt.scope.cancel() }
        ProcessHandle.current().descendants().forEach { it.destroyForcibly() }
        dir.deleteRecursively()
    }

    private lateinit var ctx: Ctx

    private fun draw(content: @Composable ColumnScope.(Ctx) -> Unit) {
        val bare = ComponentName(app, ComponentActivity::class.java)
        shadowOf(app.packageManager).apply { addActivityIfNotPresent(bare); addIntentFilterForActivity(bare, IntentFilter(Intent.ACTION_MAIN).apply { addCategory(Intent.CATEGORY_LAUNCHER) }) }
        ActivityScenario.launch(ComponentActivity::class.java).onActivity {
            it.setContent {
                val scope = rememberCoroutineScope()
                val nav = remember { Nav(rt, scope) }
                ctx = remember { Ctx(rt, nav, mutableStateListOf(), {}, app, null, {}, {}, { p -> picked += p }) {} }
                OrbTheme { Column { content(ctx) } }
            }
        }
        compose.waitForIdle()
    }

    /** Whether the app ever asked the view for [intent]. */
    private fun sent(intent: String) = log.readText().contains("\"do\":\"$intent\"")

    @Test fun entriesCarryTheirNewsAndNothingSaysOpen() {
        assertEquals(listOf(0, 2, 1), rt.view.home.entries.map { it.unread })
        assertEquals(listOf("t1", "t2", ""), rt.view.home.entries.map { it.tab })
        assertEquals("i-rl", rt.view.home.machines.single().running.single().instance)
    }

    @Test fun theOverviewNeitherClosesNorReorders() {
        draw { Overview(it) {} }
        compose.onNodeWithText("Payments latency spike").assertIsDisplayed()
        // Held, a row offers its history menu: no close among it.
        compose.onNodeWithText("Rate limiter refactor").performTouchInput { longClick() }
        compose.waitForIdle()
        assertEquals(listOf("rename", "archive", "delete forever"), picked.last().options)
        // Swiped aside or dragged, a row stays where the view put it.
        compose.onNodeWithText("Payments latency spike").performTouchInput { swipeLeft() }
        compose.onNodeWithText("Rate limiter refactor").performTouchInput { down(center); advanceEventTime(800); moveBy(androidx.compose.ui.geometry.Offset(0f, 300f)); up() }
        compose.waitForIdle()
        compose.onNodeWithText("Payments latency spike").assertIsDisplayed()
        assertEquals(listOf("Rate limiter refactor", "Payments latency spike"), compose.onAllNodes(hasText("Rate limiter refactor") or hasText("Payments latency spike")).fetchSemanticsNodes()
            .sortedBy { it.boundsInRoot.top }.map { it.config[SemanticsProperties.Text].first().text })
        ShadowLooper.idleMainLooper()
        assertFalse("the overview closed a conversation", sent("close"))
        assertFalse("the overview moved a conversation", sent("move"))
    }

    @Test fun aHistoryRowsMenuTidiesTheHistoryOnly() {
        draw { }
        ctx.threadMenu(rt.view.home.entries.first { it.key == "t:me|pay" })
        assertEquals(listOf("rename", "archive", "delete forever"), picked.last().options)
        ctx.tabMenu(rt.view.tab("t2")!!)
        assertEquals(listOf("rename", "archive", "delete forever"), picked.last().options)
    }

    @Test fun theDevicePickerOpensAnyRunningOrbEvenALoadedOne() {
        draw { }
        ctx.chooseWhere()
        val pk = picked.last()
        assertEquals(listOf("this phone", "open · Rate limiter refactor"), pk.options)
        pk.pick("open · Rate limiter refactor")
        until("the picker never opened the Orb") { log.readText().contains("\"do\":\"open\"") }
        assertEquals(true, log.readLines().any { it.contains("\"do\":\"open\"") && it.contains("\"key\":\"i:i-rl\"") })
    }

    @Test fun homeMarksNewsFromTheEntryLoadedOrNot() {
        draw { Home(it) }
        compose.onNode(SemanticsMatcher.expectValue(SemanticsProperties.StateDescription, "2 new") and hasText("Payments latency spike", substring = true)).assertExists()
        compose.onNode(SemanticsMatcher.expectValue(SemanticsProperties.StateDescription, "1 new") and hasText("Alpine log parser", substring = true)).assertExists()
        compose.onAllNodesWithText("open").assertCountEquals(0)
    }
}
