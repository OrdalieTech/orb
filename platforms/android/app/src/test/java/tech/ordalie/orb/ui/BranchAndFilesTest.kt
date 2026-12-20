package tech.ordalie.orb.ui

import android.content.ComponentName
import android.content.Intent
import android.content.IntentFilter
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Column
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.test.core.app.ActivityScenario
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import java.io.File
import java.nio.file.Files
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowEnvironment
import org.robolectric.shadows.ShadowLooper
import tech.ordalie.orb.OrbApp
import tech.ordalie.orb.core.parseRow

@RunWith(AndroidJUnit4::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-xxhdpi")
class BranchAndFilesTest {
    @get:Rule val compose = createEmptyComposeRule()

    private val app get() = ApplicationProvider.getApplicationContext<OrbApp>()
    private val rt get() = app.runtime

    @Test
    fun parsesRowBranchFields() {
        val json = JSONObject()
            .put("k", "0.0")
            .put("kind", "you")
            .put("text", "hello")
            .put("entry_id", "e2")
            .put("branch", 2)
            .put("branches", JSONArray(listOf("e1", "e2", "e3")))
        val row = parseRow(json)
        assertEquals("e2", row.entryId)
        assertEquals(2, row.branch)
        assertEquals(listOf("e1", "e2", "e3"), row.branches)
    }

    @Test
    fun rendersBranchSwitcherInlineEditAndFileScreens() {
        val dir = Files.createTempDirectory("orb-branch-files").toFile()
        val log = File(dir, "intents.log").apply { writeText("") }
        // A tiny python3 stand-in for `orb app` that emits initial state+rows and answers fs.list / fs.read / edit.
        val script = """
            #!/usr/bin/python3
            import json, sys
            log_path = '${log.path}'
            def emit(obj):
                sys.stdout.write(json.dumps(obj) + "\n")
                sys.stdout.flush()
            emit({"t": "state", "self": "me", "up": True, "tabs": [{"id": "t1", "title": "Branch test", "peer": "me", "cwd": "/work", "online": True, "loaded": True}]})
            emit({"t": "rows", "tab": "t1", "at": 0, "rows": [
                {"k": "0.0", "kind": "you", "text": "hello world", "entry_id": "e2", "branch": 2, "branches": ["e1", "e2", "e3"]}
            ]})
            while True:
                line = sys.stdin.readline()
                if not line:
                    break
                line = line.strip()
                if not line:
                    continue
                with open(log_path, "a") as f:
                    f.write(line + "\n")
                msg = json.loads(line)
                req_id = msg.get("id")
                do = msg.get("do")
                if req_id is None:
                    continue
                if do == "fs.list":
                    emit({"id": req_id, "result": {
                        "path": "notes",
                        "parent": "",
                        "entries": [
                            {"name": "sub", "dir": True, "size": 0, "mod_time": 100},
                            {"name": "readme.md", "dir": False, "size": 42, "mod_time": 200}
                        ]
                    }})
                elif do == "fs.read":
                    emit({"id": req_id, "result": {
                        "path": "notes/readme.md",
                        "name": "readme.md",
                        "size": 12,
                        "mod_time": 200,
                        "binary": False,
                        "mime": "text/markdown",
                        "content": "# Hello Orb"
                    }})
                elif do == "edit":
                    emit({"id": req_id, "result": {"ok": True}})
                else:
                    emit({"id": req_id, "result": {}})
        """.trimIndent()
        File(dir, "liborb.so").apply { writeText(script); setExecutable(true) }
        app.applicationInfo.nativeLibraryDir = dir.path
        ShadowEnvironment.addExternalDir(File(dir, "storage").path)

        val bare = ComponentName(app, ComponentActivity::class.java)
        shadowOf(app.packageManager).apply {
            addActivityIfNotPresent(bare)
            addIntentFilterForActivity(bare, IntentFilter(Intent.ACTION_MAIN).apply { addCategory(Intent.CATEGORY_LAUNCHER) })
        }

        // Wait for initial state + rows
        val deadline = System.currentTimeMillis() + 10_000
        while (rt.view.rows["t1"]?.size != 1) {
            check(System.currentTimeMillis() < deadline) { "view never received initial row" }
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }

        // 1. Chat: branch switcher [‹] 2 / 3 [›] and inline edit
        val scenario = ActivityScenario.launch(ComponentActivity::class.java)
        scenario.onActivity {
            it.setContent {
                val scope = rememberCoroutineScope()
                val nav = remember { Nav(rt, scope) }
                val c = remember { Ctx(rt, nav, mutableStateListOf(), {}, app, null, {}, {}, {}) {} }
                OrbTheme { Column { rt.view.tab("t1")?.let { tab -> Chat(c, tab) } } }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("2 / 3").assertIsDisplayed()
        compose.onNodeWithContentDescription("next branch").performClick()
        compose.waitForIdle()

        // Tap edit -> inline edit box with save & cancel
        compose.onNodeWithText("Edit").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Save").assertIsDisplayed()
        compose.onNodeWithText("Cancel").assertIsDisplayed()
        compose.onNodeWithText("Save").performClick()
        compose.waitForIdle()

        // Wait briefly for intents to be written to log
        val logDeadline = System.currentTimeMillis() + 5_000
        while (System.currentTimeMillis() < logDeadline) {
            val content = log.readText()
            if (content.contains("\"do\":\"branch\"") && content.contains("\"entry_id\":\"e3\"") && content.contains("\"do\":\"edit\"")) break
            ShadowLooper.idleMainLooper()
            Thread.sleep(25)
        }
        val logged = log.readText()
        assertTrue("expected branch intent for e3, got: $logged", logged.contains("\"do\":\"branch\"") && logged.contains("\"entry_id\":\"e3\""))
        assertTrue("expected edit intent, got: $logged", logged.contains("\"do\":\"edit\""))

        // 2. FilesScreen (mitosis shared files)
        scenario.onActivity {
            it.setContent {
                val scope = rememberCoroutineScope()
                val nav = remember { Nav(rt, scope) }
                val c = remember { Ctx(rt, nav, mutableStateListOf(), {}, app, null, {}, {}, {}) {} }
                OrbTheme { Column { FilesScreen(c, "mitosis") } }
            }
        }
        val filesDeadline = System.currentTimeMillis() + 5_000
        while (System.currentTimeMillis() < filesDeadline) {
            ShadowLooper.idleMainLooper()
            compose.waitForIdle()
            if (runCatching { compose.onNodeWithText("readme.md").assertIsDisplayed() }.isSuccess) break
            Thread.sleep(25)
        }
        compose.onNodeWithText("shared files").assertIsDisplayed()
        compose.onNodeWithText("+ new").assertIsDisplayed()
        compose.onNodeWithText("sub/").assertIsDisplayed()
        compose.onNodeWithText("readme.md").assertIsDisplayed()

        // 3. FileScreen (editor)
        scenario.onActivity {
            it.setContent {
                val scope = rememberCoroutineScope()
                val nav = remember { Nav(rt, scope) }
                val c = remember { Ctx(rt, nav, mutableStateListOf(), {}, app, null, {}, {}, {}) {} }
                OrbTheme { Column { FileScreen(c, "mitosis", "notes/readme.md") } }
            }
        }
        val fileDeadline = System.currentTimeMillis() + 5_000
        while (System.currentTimeMillis() < fileDeadline) {
            ShadowLooper.idleMainLooper()
            compose.waitForIdle()
            if (runCatching { compose.onNodeWithText("# Hello Orb").assertIsDisplayed() }.isSuccess) break
            Thread.sleep(25)
        }
        // No save button: the header says how the file stands.
        compose.onNodeWithText("readme.md").assertIsDisplayed()
        compose.onNodeWithText("saved").assertIsDisplayed()
        compose.onAllNodesWithText("Save").assertCountEquals(0)
        compose.onNodeWithText("# Hello Orb").assertIsDisplayed()

        scenario.close()
        dir.deleteRecursively()
    }
}
