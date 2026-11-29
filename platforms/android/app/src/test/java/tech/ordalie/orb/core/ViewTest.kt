package tech.ordalie.orb.core

import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import java.io.File
import java.nio.file.Files
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowEnvironment
import org.robolectric.shadows.ShadowLooper
import tech.ordalie.orb.OrbApp

/**
 * What `orb app` says is read field by field: a field missing, null (a Go nil slice or pointer) or
 * unknown to this app reads as empty, never as a crash, so an older or newer Orb on the other end
 * of the pipe still draws.
 */
@RunWith(AndroidJUnit4::class)
@Config(sdk = [35])
class ViewTest {
    @Test fun repliesWithMissingNullOrExtraFieldsReadAsEmpty() {
        val p = providers(JSONArray("""[{"id":"anthropic","methods":null,"later":{"x":1}},{},null,7]"""))
        assertEquals(listOf("anthropic", ""), p.map { it.id })
        assertTrue(p[0].methods.isEmpty())
        assertEquals(listOf("x", ""), accounts(JSONArray("""[{"provider":"x","windows":null},{"windows":[{}]}]""")).map { it.provider })
        assertTrue(plugins(JSONArray("""[{"name":"tasks","choices":[{"key":"k","values":null}]}]""")).single().choices.single().values.isEmpty())
        assertTrue(completions(null).isEmpty())
        assertEquals(emptyList<MCPServer>() to emptyList<String>(), parseMCPServers(Reply(JSONObject("""{"servers":null,"errors":null}"""), null)))
        assertEquals(emptyList<MCPServer>() to emptyList<String>(), parseMCPServers(Reply(null, "refused")))
    }

    @Test fun messagesWithMissingNullOrExtraFieldsReadAsEmpty() {
        val dir = Files.createTempDirectory("orb-view").toFile()
        val feed = File(dir, "feed")
        feed.writeText(listOf(
            """{"t":"state","self":"me","up":true,"tabs":[{"id":"a","online":true,"levels":null,"usage":{"windows":null},"ask":null,"commands":null,"slots":[{"key":"k","lines":null}],"later":[1]},{}],"claim":null,"login":{"prompt":null},"commands":null}""",
            """{"t":"home","machines":[{"id":"me","self":true,"running":null,"folders":null},null],"entries":null}""",
            """{"t":"rows","tab":"a","rows":[{"k":"0","kind":"md","block":{"type":"table","spans":null,"blocks":null,"rows":[null,[null]]}},{"k":"1","kind":"run","actions":null,"exchange":null}]}""",
            """{"t":"rows","tab":"a","at":9,"rows":null}""",
            """{"t":"later","what":"a message this app does not know"}""",
        ).joinToString("\n", postfix = "\n"))
        File(dir, "liborb.so").apply { writeText("#!/bin/sh\n/bin/cat '${feed.path}'\nexec /bin/cat >/dev/null\n"); setExecutable(true) }
        val app = ApplicationProvider.getApplicationContext<OrbApp>()
        app.applicationInfo.nativeLibraryDir = dir.path
        ShadowEnvironment.addExternalDir(File(dir, "storage").path)
        val view = app.runtime.view
        val until = System.currentTimeMillis() + 10_000
        while (view.home.machines.isEmpty() || view.rows["a"]?.size != 2) {
            check(System.currentTimeMillis() < until) { "the view never read what the pipe said" }
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }
        val a = view.tab("a")!!
        assertTrue(a.levels.isEmpty() && a.commands.isEmpty() && a.ask == null)
        assertTrue(a.usage!!.windows.isEmpty())
        assertTrue(a.slots.single().lines.isEmpty())
        assertEquals(listOf("a", ""), view.state.tabs.map { it.id })
        assertNull(view.state.claim)
        assertNull(view.state.login!!.prompt)
        assertTrue(view.home.machines.single().running.isEmpty())
        assertEquals(listOf("md", "run"), view.rows["a"]!!.map { it.kind })
        assertEquals(2, view.rows["a"]!![0].block!!.rows.size)
        dir.deleteRecursively()
    }
}
