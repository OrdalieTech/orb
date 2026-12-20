package tech.ordalie.orb.ui

import android.content.ComponentName
import android.content.Intent
import android.content.IntentFilter
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.runtime.*
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextRange
import androidx.test.core.app.ActivityScenario
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import java.io.File
import java.nio.file.Files
import java.util.concurrent.TimeUnit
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
 * Typing faster than the screen redraws loses nothing: a long Markdown text with headings, lists
 * of every kind that ⏎ carries on and ends, and code spans, typed one character per input event
 * with no frame between them, into a new draft and into an open file (also while its autosave is
 * on its way), is written exactly as typed. Styling never rewrites the text; only ⏎ in a list does.
 */
@RunWith(AndroidJUnit4::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-xxhdpi")
class EditorTypingTest {
    @get:Rule val compose = createEmptyComposeRule()

    private val dir = Files.createTempDirectory("orb-typing").toFile()
    private val log = File(dir, "intents.log").apply { writeText("") }
    /** Seconds the stand-in waits before it answers a write: an autosave on its way. */
    private val delay = File(dir, "delay").apply { writeText("0") }
    private val app get() = ApplicationProvider.getApplicationContext<OrbApp>()
    private val rt get() = app.runtime
    private lateinit var nav: Nav

    private fun until(what: String, ok: () -> Boolean) {
        val end = System.currentTimeMillis() + 15_000
        while (!ok()) {
            check(System.currentTimeMillis() < end) { what }
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }
        compose.waitForIdle()
    }

    @Before fun orb() {
        val script = """
            #!/usr/bin/python3
            import json, sys, threading, time
            lock = threading.Lock()
            mod = [100]
            def emit(obj):
                with lock:
                    sys.stdout.write(json.dumps(obj) + "\n")
                    sys.stdout.flush()
            emit({"t": "state", "self": "me", "up": True, "tabs": []})
            emit({"t": "home", "machines": [{"id": "me", "name": "This phone", "self": True, "connected": True}], "entries": []})
            for line in sys.stdin:
                with open('${log.path}', "a") as f:
                    f.write(line)
                msg = json.loads(line)
                rid, do = msg.get("id"), msg.get("do")
                if rid is None:
                    continue
                if do == "fs.read":
                    emit({"id": rid, "result": {"path": msg["path"], "name": "notes.md", "size": 12, "mod_time": 100, "binary": False, "mime": "text/markdown", "content": ${JSONObject.quote(ORIGINAL)}}})
                elif do == "fs.write":
                    def answer(rid=rid, path=msg["path"]):
                        time.sleep(float(open('${delay.path}').read() or "0"))
                        with lock:
                            mod[0] += 1
                            at = mod[0]
                        emit({"id": rid, "result": {"path": path, "mod_time": at}})
                    threading.Thread(target=answer).start()
                elif do == "fs.list":
                    emit({"id": rid, "result": {"path": msg.get("path", ""), "entries": []}})
                else:
                    emit({"id": rid, "result": {}})
        """.trimIndent()
        File(dir, "liborb.so").apply { writeText(script); setExecutable(true) }
        app.applicationInfo.nativeLibraryDir = dir.path
        ShadowEnvironment.addExternalDir(File(dir, "storage").path)
        until("the view never started") { rt.view.state.up }
    }

    @After fun stop() {
        runCatching { rt.scope.cancel() }
        ProcessHandle.current().descendants().forEach { it.destroyForcibly() }
        dir.deleteRecursively()
    }

    private fun draw(content: @Composable ColumnScope.(Ctx) -> Unit) {
        val bare = ComponentName(app, ComponentActivity::class.java)
        shadowOf(app.packageManager).apply { addActivityIfNotPresent(bare); addIntentFilterForActivity(bare, IntentFilter(Intent.ACTION_MAIN).apply { addCategory(Intent.CATEGORY_LAUNCHER) }) }
        ActivityScenario.launch(ComponentActivity::class.java).onActivity {
            it.setContent {
                val scope = rememberCoroutineScope()
                nav = remember { Nav(rt, scope) }
                val c = remember { Ctx(rt, nav, mutableStateListOf(), {}, app, null, {}, {}, {}) {} }
                OrbTheme { Column { content(c) } }
            }
        }
        compose.waitForIdle()
    }

    private val editor get() = compose.onNodeWithContentDescription("file editor")

    /** [text] typed one character per input event, as fast as events come: no frame, no recomposition between them. */
    private fun typeFast(text: String) {
        val insert = editor.fetchSemanticsNode().config[SemanticsActions.InsertTextAtCursor].action!!
        for (ch in text) insert(AnnotatedString(ch.toString()))
        compose.waitForIdle()
    }

    private fun shown() = editor.fetchSemanticsNode().config.getOrNull(SemanticsProperties.InputText)?.text
    private fun cursor() = editor.fetchSemanticsNode().config.getOrNull(SemanticsProperties.TextSelectionRange)

    /** What the editor last wrote, as the stand-in heard it. */
    private fun written() = log.readLines().map(::JSONObject).lastOrNull { it.optString("do") == "fs.write" }?.optString("content")

    @Test fun aDraftTypedFasterThanFramesIsWrittenExactly() {
        draw { NewFileScreen(it, "me", "notes") }
        editor.performSemanticsAction(SemanticsActions.RequestFocus)
        typeFast(TYPED)
        assertEquals(EXPECTED, shown())
        assertEquals(TextRange(EXPECTED.length), cursor())
        nav.onSave!!.invoke()
        until("the draft was never written") { written() != null }
        assertEquals(EXPECTED, written())
    }

    @Test fun anOpenFileTypedFasterThanFramesIsWrittenExactlyWhileItsAutosaveIsOnItsWay() {
        draw { FileScreen(it, "me", "notes/notes.md") }
        until("the file never opened") { compose.onAllNodesWithText("saved").fetchSemanticsNodes().isNotEmpty() }
        editor.performSemanticsAction(SemanticsActions.RequestFocus)
        editor.performTextInputSelection(TextRange(ORIGINAL.length))
        // Each answer to a write takes a second: the next chunk is typed while it is on its way.
        delay.writeText("1")
        val chunks = TYPED.chunked(TYPED.length / 4 + 1)
        chunks.forEach { chunk ->
            typeFast(chunk)
            // 800 ms after the last key, the autosave starts its write.
            ShadowLooper.idleMainLooper(900, TimeUnit.MILLISECONDS)
            compose.waitForIdle()
        }
        assertEquals(ORIGINAL + EXPECTED, shown())
        assertEquals(TextRange(ORIGINAL.length + EXPECTED.length), cursor())
        delay.writeText("0")
        nav.onSave!!.invoke()
        until("the last of it was never written") { written() == ORIGINAL + EXPECTED }
        // Autosaves went out while it was typed, each guarded by the time the one before answered with.
        val writes = log.readLines().map(::JSONObject).filter { it.optString("do") == "fs.write" }
        assertEquals("no autosave went out while typing: ${writes.size} writes", true, writes.size >= 3)
        assertEquals(100L, writes.first().optLong("mod_time"))
    }

    private companion object {
        const val ORIGINAL = "# Existing\n\n"

        /**
         * What a person types: ⏎ in a list carries the marker on (`- `, `2. `, `- [ ] `), so the next
         * item's text is typed alone; ⏎ on the empty item it leaves ends the list, and one more ⏎ a
         * blank line.
         */
        const val TYPED = "# Notes\n\nSome `code` and **bold** here.\n\n- a\nb\n\n\n1. one\ntwo\n\n\n- [ ] c\nd\n\n\n## Done\n\nUse `make check` before you merge."

        const val EXPECTED = "# Notes\n\nSome `code` and **bold** here.\n\n- a\n- b\n\n1. one\n2. two\n\n- [ ] c\n- [ ] d\n\n## Done\n\nUse `make check` before you merge."
    }
}
