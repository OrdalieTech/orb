package tech.ordalie.orb.ui

import android.content.ComponentName
import android.content.Intent
import android.content.IntentFilter
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.runtime.*
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.test.core.app.ActivityScenario
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import java.io.File
import java.nio.file.Files
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowEnvironment
import org.robolectric.shadows.ShadowLooper
import tech.ordalie.orb.OrbApp

@RunWith(AndroidJUnit4::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-xxhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class DesignPassTest {
    @get:Rule val compose = createEmptyComposeRule()

    private val app get() = ApplicationProvider.getApplicationContext<OrbApp>()

    @Test
    fun eightDistinctHuesAndNames() {
        assertEquals(8, Hues.size)
        assertEquals(8, HueNames.size)
        assertEquals(8, Hues.map { it.first }.toSet().size)
        assertEquals(8, Hues.map { it.second }.toSet().size)
        assertTrue("cyan" in HueNames)
        assertEquals("42k", formatTokens(42_000L))
        assertEquals("42.1k", formatTokens(42_100L))
        assertEquals("1.2M", formatTokens(1_200_000L))
    }

    @Test
    fun tabParsesTokensAndSetHueSendsIntent() {
        val dir = Files.createTempDirectory("orb-design-hue").toFile()
        val feed = File(dir, "feed").apply { writeText("") }
        val sent = File(dir, "sent").apply { writeText("") }
        File(dir, "liborb.so").apply {
            writeText("#!/bin/sh\n/usr/bin/tail -f '${feed.path}' &\nwhile IFS= read -r line; do printf '%s\\n' \"\$line\" >> '${sent.path}'; done\n")
            setExecutable(true)
        }
        app.applicationInfo.nativeLibraryDir = dir.path
        ShadowEnvironment.addExternalDir(File(dir, "storage").path)
        val rt = app.runtime

        feed.appendText(
            JSONObject()
                .put("t", "home")
                .put(
                    "machines",
                    JSONArray()
                        .put(JSONObject().put("id", "me").put("name", "this phone").put("self", true).put("connected", true).put("hue", 5))
                        .put(JSONObject().put("id", "mac").put("name", "MacBook").put("self", false).put("connected", true).put("hue", 3)),
                )
                .put("entries", JSONArray())
                .toString() + "\n",
        )
        feed.appendText(
            JSONObject()
                .put("t", "state")
                .put("self", "me")
                .put("up", true)
                .put(
                    "tabs",
                    JSONArray().put(
                        JSONObject()
                            .put("id", "t1")
                            .put("title", "telemetry check")
                            .put("peer", "me")
                            .put("online", true)
                            .put("loaded", true)
                            .put("context", 0.42)
                            .put("tokens", 42_000L)
                            .put("context_window", 100_000L)
                            .put("cost", 0.14),
                    ),
                )
                .toString() + "\n",
        )

        val until = System.currentTimeMillis() + 10_000
        while (rt.view.state.tabs.isEmpty() || rt.view.home.machines.isEmpty()) {
            check(System.currentTimeMillis() < until) { "view never received state/home" }
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }

        val tab = rt.view.state.tabs.first()
        assertEquals(42_000L, tab.tokens)
        assertEquals(100_000L, tab.contextWindow)
        // Pinned hue on self (5) is respected.
        assertEquals(5, rt.view.hue("me"))
        assertEquals(3, rt.view.hue("mac"))

        rt.view.setHue("mac", 7)
        val sendUntil = System.currentTimeMillis() + 5_000
        while (!sent.readText().contains("\"do\":\"hue\"")) {
            check(System.currentTimeMillis() < sendUntil) { "setHue intent was never sent: ${sent.readText()}" }
            Thread.sleep(20)
        }
        val payload = sent.readText()
        assertTrue(payload.contains("\"machine\":\"mac\""))
        assertTrue(payload.contains("\"hue\":7"))
        dir.deleteRecursively()
    }

    @Test
    fun overviewPreservesTabOrderAcrossSixTabsAndRendersTelemetryAndLoaders() {
        val dir = Files.createTempDirectory("orb-design-overview").toFile()
        val feed = File(dir, "feed").apply { writeText("") }
        File(dir, "liborb.so").apply {
            writeText("#!/bin/sh\nexec /usr/bin/tail -f '${feed.path}'\n")
            setExecutable(true)
        }
        app.applicationInfo.nativeLibraryDir = dir.path
        ShadowEnvironment.addExternalDir(File(dir, "storage").path)
        val rt = app.runtime

        val titles = listOf("Alpha task", "Beta task", "Gamma task", "Delta task", "Epsilon task", "Zeta task")
        val tabsJson = JSONArray()
        titles.forEachIndexed { idx, title ->
            tabsJson.put(
                JSONObject()
                    .put("id", "tab-$idx")
                    .put("title", title)
                    .put("peer", "me")
                    .put("online", true)
                    .put("loaded", true)
                    .put("busy", idx == 0)
                    .put("context", if (idx == 0) 0.42 else 0.15)
                    .put("tokens", if (idx == 0) 42_000L else 12_500L)
                    .put("context_window", 100_000L)
                    .put("cost", if (idx == 0) 0.14 else 0.02),
            )
        }
        feed.appendText(JSONObject().put("t", "state").put("self", "me").put("up", true).put("tabs", tabsJson).toString() + "\n")

        val until = System.currentTimeMillis() + 10_000
        while (rt.view.state.tabs.size != 6) {
            check(System.currentTimeMillis() < until) { "view never received 6 tabs" }
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }

        val bare = ComponentName(app, ComponentActivity::class.java)
        shadowOf(app.packageManager).apply {
            addActivityIfNotPresent(bare)
            addIntentFilterForActivity(bare, IntentFilter(Intent.ACTION_MAIN).apply { addCategory(Intent.CATEGORY_LAUNCHER) })
        }
        ActivityScenario.launch(ComponentActivity::class.java).onActivity {
            it.setContent {
                val scope = rememberCoroutineScope()
                val nav = remember { Nav(rt, scope) }
                val c = remember { Ctx(rt, nav, mutableStateListOf(), {}, app, null, {}, {}, {}) {} }
                OrbTheme {
                    Column {
                        Row {
                            TelemetryLoader(p.fg)
                            MatrixPulse(p.fg)
                        }
                        Overview(c) {}
                    }
                }
            }
        }
        compose.waitForIdle()

        // All 6 tabs fit cleanly on 390x844 phone screen and preserve strict tab order.
        val bounds = titles.map { title ->
            val node = compose.onNodeWithText(title)
            node.assertIsDisplayed()
            node.fetchSemanticsNode().boundsInRoot
        }
        // Row 0: Alpha (left), Beta (right); Row 1: Gamma, Delta; Row 2: Epsilon, Zeta.
        assertTrue(bounds[0].left < bounds[1].left)
        assertTrue(bounds[0].top < bounds[2].top)
        assertTrue(bounds[2].top < bounds[4].top)
        compose.onNodeWithText("42k", substring = true).assertIsDisplayed()
        compose.onNodeWithText("$0.14", substring = true).assertIsDisplayed()
        compose.onNodeWithText("+ new").assertIsDisplayed()

        dir.deleteRecursively()
    }
}
