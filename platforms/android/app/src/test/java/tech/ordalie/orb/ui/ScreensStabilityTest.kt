package tech.ordalie.orb.ui

import android.content.ComponentName
import android.content.Intent
import android.content.IntentFilter
import android.graphics.Bitmap
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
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
import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowEnvironment
import org.robolectric.shadows.ShadowLooper
import tech.ordalie.orb.OrbApp
import tech.ordalie.orb.core.Ask

/**
 * The screens a phone lives in, drawn whole on a 390dp-wide phone: Home with no, one or many
 * machines, a conversation streaming with its live activity, MCP servers that need signing in,
 * an approval with pages of evidence. The real screens and view client, fed by a stand-in for
 * `orb app` that says what the test writes and answers what the test set for each intent.
 */
@RunWith(AndroidJUnit4::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-xxhdpi") // Robolectric runs 36 on Java 21 only; the build uses 17
@GraphicsMode(GraphicsMode.Mode.NATIVE) // text measured as a phone measures it, so what overflows does here
class ScreensStabilityTest {
    @get:Rule val compose = createEmptyComposeRule()

    private val dir = Files.createTempDirectory("orb-screens").toFile()
    private val feed = File(dir, "feed").apply { writeText("") }
    private val asked = File(dir, "asked")
    private val app get() = ApplicationProvider.getApplicationContext<OrbApp>()
    private val rt get() = app.runtime
    private var activity: ComponentActivity? = null

    private fun say(o: JSONObject) = feed.appendText("$o\n")

    /** What the stand-in answers [intent] asked of [machine] (any machine when empty), [delay] seconds later. */
    private fun reply(intent: String, result: Any, machine: String = "", delay: Int = 0) {
        val name = if (machine.isEmpty()) intent else "$intent@$machine"
        File(dir, "reply").apply { mkdirs() }.resolve(name).writeText(result.toString())
        File(dir, "reply/$name.delay").apply { if (delay > 0) writeText("$delay") else delete() }
    }

    /** Every intent of [name] the app sent so far. */
    private fun sent(name: String) = asked.takeIf(File::exists)?.readLines().orEmpty().mapNotNull { runCatching { JSONObject(it) }.getOrNull() }.filter { it.optString("do") == name }

    private fun until(what: String, ok: () -> Boolean) {
        val end = System.currentTimeMillis() + 10_000
        while (!ok()) {
            check(System.currentTimeMillis() < end) { what }
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }
        compose.waitForIdle()
    }

    /** With ORB_SCREENS_PNG set to a folder, keeps a picture of what shows as [name].png. */
    private fun picture(name: String) = System.getenv("ORB_SCREENS_PNG")?.let { at ->
        File(at, "$name.png").outputStream().use { out -> compose.onRoot().captureToImage().asAndroidBitmap().compress(Bitmap.CompressFormat.PNG, 100, out) }
    }

    private fun shown(text: String, substring: Boolean = false) = runCatching { compose.onNodeWithText(text, substring).assertIsDisplayed() }.isSuccess
    private fun gone(text: String) = compose.onAllNodesWithText(text, substring = true).fetchSemanticsNodes().isEmpty()

    /** The stand-in for `orb app`: it says the feed as it grows, notes every intent, and answers each asked one. */
    private fun orb() {
        val script = listOf(
            "#!/bin/sh",
            "export PATH=/usr/bin:/bin",
            "d='${dir.path}'",
            "tail -f \"\$d/feed\" &",
            "while IFS= read -r line; do",
            "  printf '%s\\n' \"\$line\" >> \"\$d/asked\"",
            "  id=\$(printf '%s\\n' \"\$line\" | sed -n 's/.*\"id\":\"\\([^\"]*\\)\".*/\\1/p')",
            "  [ -n \"\$id\" ] || continue",
            "  verb=\$(printf '%s\\n' \"\$line\" | sed -n 's/.*\"do\":\"\\([^\"]*\\)\".*/\\1/p')",
            "  machine=\$(printf '%s\\n' \"\$line\" | sed -n 's/.*\"machine\":\"\\([^\"]*\\)\".*/\\1/p')",
            "  r=\"\$d/reply/\$verb@\$machine\"; [ -f \"\$r\" ] || r=\"\$d/reply/\$verb\"",
            "  ( [ -f \"\$r.delay\" ] && sleep \"\$(cat \"\$r.delay\")\"",
            "    if [ -f \"\$r\" ]; then printf '{\"id\":\"%s\",\"result\":%s}\\n' \"\$id\" \"\$(cat \"\$r\")\"; else printf '{\"id\":\"%s\",\"result\":null}\\n' \"\$id\"; fi ) &",
            "done",
        ).joinToString("\n", postfix = "\n")
        // Wherever the app looks for its core, which it may have read before this test began.
        val lib = app.applicationInfo.nativeLibraryDir?.let(::File) ?: dir.also { app.applicationInfo.nativeLibraryDir = it.path }
        File(lib.apply { mkdirs() }, "liborb.so").apply { writeText(script); setExecutable(true) }
        ShadowEnvironment.addExternalDir(File(dir, "storage").path) // the phone's storage, which the Linux asks about
    }

    /** Draws [content] in a bare activity, which the app's manifest does not declare. */
    private fun draw(content: @Composable () -> Unit) {
        val bare = ComponentName(app, ComponentActivity::class.java)
        shadowOf(app.packageManager).apply { addActivityIfNotPresent(bare); addIntentFilterForActivity(bare, IntentFilter(Intent.ACTION_MAIN).apply { addCategory(Intent.CATEGORY_LAUNCHER) }) }
        ActivityScenario.launch(ComponentActivity::class.java).onActivity { activity = it; it.setContent { OrbTheme { content() } } }
        compose.waitForIdle()
    }

    /** The view as the stand-in feeds it [state] and [home]. */
    private fun view(state: JSONObject, home: JSONObject? = null) {
        orb()
        say(state.put("t", "state"))
        home?.let { say(it.put("t", "home")) }
        until("the view never got its state") { rt.view.state.self.isNotEmpty() && (home == null || rt.view.home.machines.isNotEmpty()) }
    }

    /** The app's screen [content], over the view the stand-in fed [state] and [home]. */
    private fun screen(state: JSONObject? = null, home: JSONObject? = null, content: @Composable ColumnScope.(Ctx) -> Unit) {
        state?.let { view(it, home) }
        draw {
            val scope = rememberCoroutineScope()
            val nav = remember { Nav(rt, scope) }
            val c = remember { Ctx(rt, nav, mutableStateListOf(), {}, app, null, {}, {}, {}) {} }
            Column(Modifier.fillMaxSize()) { content(c) }
        }
    }

    private fun machine(id: String, name: String, self: Boolean = false, launch: Boolean = !self, running: Int = 0) =
        JSONObject().put("id", id).put("name", name).put("self", self).put("connected", true).put("launch", launch).put("hue", if (self) 0 else 1)
            .put("running", JSONArray().apply { repeat(running) { put(JSONObject().put("instance", "$id-$it").put("label", "run $it").put("busy", true)) } })
    private fun entry(key: String, title: String, machine: String) = JSONObject().put("key", key).put("title", title).put("machine", machine).put("cwd", "/w").put("modified", System.currentTimeMillis())
    private fun home(vararg machines: JSONObject, entries: JSONArray = JSONArray()) = JSONObject().put("machines", JSONArray().apply { machines.forEach(::put) }).put("entries", entries)
    private fun server(name: String, extra: JSONObject.() -> Unit = {}) = JSONObject().put("name", name).put("transport", "http").put("url", "https://$name.example").put("enabled", true).apply(extra)
    private fun servers(vararg s: JSONObject) = JSONObject().put("servers", JSONArray().apply { s.forEach(::put) }).put("errors", JSONArray())

    @After fun stop() {
        // Everything the stand-in started ends with the test, and the view never starts it again.
        runCatching { rt.scope.cancel() }
        ProcessHandle.current().descendants().forEach { it.destroyForcibly() }
        dir.deleteRecursively()
    }

    // Approvals

    @Test fun anApprovalWithPagesOfArgumentsKeepsItsChoicesOnScreen() {
        val args = (1..300).joinToString("\\n") { "line $it of the file the agent wants to write" }
        val ask = Ask("q", "permissions", "Permission requested for write\nWorking directory: /w\nArguments: {\"content\":\"$args\"}\nMatched default", "",
            listOf("y approve once", "s approve for this session", "n deny", "r deny with a reason"), false)
        val answers = mutableListOf<String?>()
        draw { Interrupt(ask) { answers += it } }
        assertTrue("the choices are on screen", shown("approve once"))
        assertTrue(shown("deny with a reason"))
        assertTrue(shown("later"))
        compose.onNodeWithText("approve once").performClick()
        assertEquals(listOf<String?>("y approve once"), answers)
    }

    @Test fun aDoubleTapAnswersOneQuestionOnly() {
        // The view moves to a questionnaire's next question at once: a second tap would answer it.
        val answers = mutableListOf<String?>()
        draw { Interrupt(Ask("q", "questions", "Which database?", "1 / 2", listOf("Postgres", "SQLite"), true)) { answers += it } }
        compose.onNodeWithText("Postgres").performClick()
        compose.onNodeWithText("Postgres").performClick()
        compose.waitForIdle()
        assertEquals(listOf<String?>("Postgres"), answers)
    }

    // MCP

    @Test fun mcpNeverShowsAnotherMachinesServers() {
        reply("mcp", servers(server("phone-only")), machine = "me")
        reply("mcp", servers(server("mac-only")), machine = "mac", delay = 2)
        screen(JSONObject().put("self", "me").put("up", true), home(machine("me", "Pixel", self = true), machine("mac", "MacBook"))) { McpScreen(it, "me") }
        until("the phone's servers never showed") { shown("phone-only") }

        // While the Mac answers, the phone's servers are not shown as the Mac's, where a tap would act on the Mac.
        compose.onNodeWithText("MacBook").performClick()
        compose.waitForIdle()
        assertTrue("the phone's servers stayed under the Mac's name", gone("phone-only"))
        until("the Mac's servers never showed") { shown("mac-only") }

        // A machine shown before, answering late, does not replace the one on screen.
        reply("mcp", servers(server("phone-only")), machine = "me", delay = 2)
        reply("mcp", servers(server("mac-only")), machine = "mac")
        compose.onNodeWithText("Pixel").performClick()
        compose.onNodeWithText("MacBook").performClick()
        until("the Mac's servers never came back") { shown("mac-only") }
        Thread.sleep(2500)
        ShadowLooper.idleMainLooper()
        compose.waitForIdle()
        assertTrue("the phone's late answer replaced the Mac's servers", gone("phone-only"))
        assertTrue(shown("mac-only"))
    }

    @Test fun mcpServersThatNeedSigningInSayItAndSignIn() {
        reply("mcp", servers(server("linear") { put("oauth", true).put("signed_in", false) }, server("github") { put("oauth", true).put("signed_in", true).put("synced", true) },
            server("files") { put("transport", "stdio").put("url", "").put("command", "npx").put("target", "npx -y files") }, server("old") { put("enabled", false) }))
        screen(JSONObject().put("self", "me").put("up", true), home(machine("me", "Pixel", self = true))) { McpScreen(it, "me") }
        until("the servers never showed") { shown("linear") }
        assertTrue(shown("Pixel · 3 of 4 on"))
        assertTrue(shown("sign in ›"))
        assertTrue(shown("https://github.example · signed in · synced"))
        assertTrue(shown("npx -y files · local · stdio"))
        assertTrue(shown("disabled", substring = true))
        compose.onNodeWithText("sign in ›").performClick()
        until("the sign-in never started") { sent("login").isNotEmpty() }
        assertEquals("mcp:linear", sent("login").single().optString("provider"))
        assertEquals("me", sent("login").single().optString("machine"))

        // The sign-in as the view runs it shows above the servers.
        say(JSONObject().put("t", "state").put("self", "me").put("up", true)
            .put("login", JSONObject().put("machine", "me").put("provider", "mcp:linear").put("state", "starting").put("detail", "asking linear…")))
        until("the sign-in never showed") { shown("asking linear…") }
        assertTrue(shown("sign in · linear"))
    }

    @Test fun backClosesAServersMenuBeforeTheScreen() {
        reply("mcp", servers(server("linear")))
        var left = false
        screen(JSONObject().put("self", "me").put("up", true), home(machine("me", "Pixel", self = true))) {
            BackHandler { left = true } // the app's, which leaves the screen
            McpScreen(it, "me")
        }
        until("the servers never showed") { shown("linear") }
        compose.onNodeWithContentDescription("more").performClick()
        until("the menu never opened") { shown("remove") }
        compose.runOnUiThread { activity!!.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertFalse("Back left the screen with its menu up", left)
        compose.mainClock.advanceTimeBy(500)
        assertTrue(gone("remove"))
        assertTrue(shown("linear"))
    }

    @Test fun mcpAddsAServerOnceHoweverOftenItIsTapped() {
        reply("mcp", servers())
        reply("mcp.add", JSONObject(), delay = 2)
        screen(JSONObject().put("self", "me").put("up", true), home(machine("me", "Pixel", self = true))) { McpScreen(it, "me") }
        until("the list never came") { shown("No MCP servers configured on Pixel.") }
        compose.onNodeWithText("add").performClick()
        compose.waitForIdle()
        val fields = compose.onAllNodes(hasSetTextAction())
        fields[0].performTextInput("linear")
        fields[1].performTextInput("https://mcp.linear.app/mcp")
        compose.onNodeWithText("add").performClick()
        compose.onNodeWithText("add").performClick()
        until("the server was never added") { sent("mcp.add").isNotEmpty() }
        Thread.sleep(300)
        assertEquals(1, sent("mcp.add").size)
    }

    // Providers

    @Test fun theAccountInUseCanBeChosenAgain() {
        // Sessions rotate across a provider's accounts: choosing the one in use pins them back to it.
        fun account(id: String, name: String, active: Boolean) = JSONObject().put("provider", "anthropic").put("provider_name", "Anthropic").put("id", id).put("name", name).put("active", active).put("plan", "max")
        reply("accounts", JSONArray().put(account("a1", "work", true)).put(account("a2", "personal", false)))
        reply("providers", JSONArray())
        reply("account", JSONObject())
        screen(JSONObject().put("self", "me").put("up", true), home(machine("me", "Pixel", self = true))) { ProvidersScreen(it, "me") }
        until("the accounts never showed") { shown("work") }
        compose.onNodeWithText("work").performClick()
        until("the account in use could not be chosen") { sent("account").isNotEmpty() }
        assertEquals("a1", sent("account").single().optString("account"))
    }

    // A machine's folder

    @Test fun aFolderNamesItsUntitledThreadsAndUnarchives() {
        reply("threads.archived", JSONObject().put("entries", JSONArray().put(entry("t:mac|old", "old plan", "mac")).put(entry("t:mac|x", "elsewhere", "mac").put("cwd", "/x"))), machine = "mac")
        reply("archive", JSONObject())
        screen(JSONObject().put("self", "me").put("up", true), home(machine("me", "Pixel", self = true), machine("mac", "MacBook"),
            entries = JSONArray().put(entry("t:mac|1", "", "mac")).put(entry("t:mac|2", "fix the build", "mac")))) { FolderScreen(it, "mac", "/w") }
        // Untitled, a thread reads as it does on Home, not as a blank row.
        assertTrue(shown("New session"))
        assertTrue(shown("Fix the build"))
        compose.onNodeWithText("Archived").performClick()
        until("the archived threads never came") { shown("Old plan") }
        assertTrue("another folder's thread showed", gone("Elsewhere"))
        compose.onNodeWithText("Old plan").performClick()
        until("it was never unarchived") { sent("archive").isNotEmpty() }
        assertEquals("t:mac|old", sent("archive").single().optString("key"))
        assertFalse(sent("archive").single().getBoolean("archived"))
        until("it stayed among the archived") { gone("Old plan") }
    }

    // Home

    @Test fun homeBeforeTheViewSaysAnything() {
        screen(JSONObject().put("self", "me").put("up", true).put("summary", "starting")) { Home(it) }
        assertTrue(shown("Reading conversations…"))
        assertTrue(compose.onAllNodesWithText("This phone").fetchSemanticsNodes().isNotEmpty())
        assertTrue(shown("pair a device"))
        assertTrue(shown("Message, or / for commands"))
    }

    @Test fun homeWithOnlyThisPhoneOffersToPair() {
        screen(JSONObject().put("self", "me").put("up", true).put("summary", "idle"),
            home(machine("me", "Pixel", self = true), entries = JSONArray().put(entry("t:me|1", "", "me")))) { Home(it) }
        assertTrue(shown("pair a device"))
        assertTrue(shown("New session"))
        compose.onNodeWithText("pair a device").performClick()
    }

    @Test fun homeWithManyMachinesListsEveryConversationInOneListAndSearchNarrowsIt() {
        val names = listOf("MacBook", "lab-3", "Fedora", "Chrome", "Firefox", "Safari")
        val entries = JSONArray()
        names.forEachIndexed { i, n -> entries.put(entry("t:m$i|1", "thread on $n", "m$i").put("where", n).put("folder", "w")) }
        screen(JSONObject().put("self", "me").put("up", true).put("summary", "2 working · on MacBook"),
            home(machine("me", "Pixel", self = true), *names.mapIndexed { i, n -> machine("m$i", n, running = if (i == 0) 2 else 0) }.toTypedArray(), entries = entries)) { c ->
            if (c.nav.stack.last() == Screen.Search) Search(c, c.nav::back, Modifier.fillMaxSize(), page = true) else Home(c)
        }
        picture("home-many")
        // One list, never grouped by device: each row names its device on its one line, and never its folder.
        names.forEach { compose.onNode(hasText("Thread on $it") and hasText(it)).assertExists() }
        compose.onAllNodesWithText(" · w", substring = true).assertCountEquals(0)
        assertTrue("the prompt box went off screen", shown("Message, or / for commands"))
        // Search pushes its page, the field focused: empty, a new conversation first, then every one.
        compose.onNodeWithContentDescription("search").performClick()
        compose.waitForIdle()
        compose.onNodeWithContentDescription("search conversations").assertIsFocused()
        assertTrue(shown("New conversation"))
        assertTrue(shown("Thread on MacBook"))
        compose.onNodeWithContentDescription("search conversations").performTextInput("lab-3")
        compose.waitForIdle()
        assertTrue(gone("Thread on MacBook"))
        assertTrue(gone("New conversation"))
        assertTrue(shown("Thread on lab-3"))
    }

    // A conversation

    @Test fun aStreamingConversationShowsItsLiveActivityAndSteers() {
        reply("send", JSONObject())
        view(JSONObject().put("self", "me").put("up", true).put("tabs", JSONArray().put(JSONObject().put("id", "t").put("peer", "me").put("online", true).put("loaded", true)
            .put("busy", true).put("streaming", true).put("model", "anthropic/claude-opus-5-5").put("context", 0.42).put("cost", 1.25)
            .put("usage", JSONObject().put("plan", "max").put("windows", JSONArray().put(JSONObject().put("name", "Sonnet 7d").put("left", 12.0).put("resets", System.currentTimeMillis() + 3_600_000)))))))
        say(JSONObject().put("t", "rows").put("tab", "t").put("at", 0).put("rows", JSONArray()
            .put(JSONObject().put("k", "0").put("kind", "you").put("text", "run the tests"))
            .put(JSONObject().put("k", "1").put("kind", "run").put("live", true).put("now", "make test")
                .put("say", JSONArray().put(JSONObject().put("t", "Read ")).put(JSONObject().put("t", "go.mod").put("c", true))).put("actions", JSONArray()
                .put(JSONObject().put("k", "1a").put("verb", "bash").put("did", "ran").put("target", "make test").put("live", true))
                .put(JSONObject().put("k", "1b").put("verb", "read").put("did", "read").put("target", "go.mod"))))))
        until("the rows never came") { rt.view.rows["t"]?.size == 2 }
        var tab by mutableStateOf(rt.view.tab("t")!!)
        screen { Chat(it, tab) }
        picture("chat-streaming")
        // The log's last line lists what is done, its open list the step under way, in the present; the composer steers and stops.
        assertTrue(shown("Read go.mod", substring = true))
        compose.onNodeWithText("running make test").assertIsDisplayed()
        assertTrue(shown("Steer, or / for commands"))
        compose.onAllNodesWithContentDescription("stop")[0].assertIsDisplayed()
        // Everything the composer's foot says fits a phone, the menu above included.
        compose.onNodeWithContentDescription("menu").assertIsDisplayed()
        assertTrue(shown("42%"))
        // Folded by hand, the line still says the step.
        compose.onNodeWithContentDescription("close steps").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("running make test").assertIsDisplayed()

        // Typed while it works, a message steers it.
        compose.onAllNodes(hasSetTextAction())[0].performTextInput("also run lint")
        compose.waitForIdle()
        assertTrue(shown("queue"))
        // The run still stops with a draft typed, which stays.
        compose.onNodeWithContentDescription("stop").performClick()
        until("the stop never went") { sent("abort").isNotEmpty() }
        assertTrue(shown("also run lint"))
        compose.onNodeWithContentDescription("steer").performClick()
        until("the steer never went") { sent("steer").isNotEmpty() }
        assertEquals("also run lint", sent("steer").single().optString("text"))

        // A question put off waits at the log's end.
        say(JSONObject().put("t", "state").put("self", "me").put("up", true).put("tabs", JSONArray().put(JSONObject().put("id", "t").put("peer", "me").put("online", true).put("loaded", true)
            .put("busy", true).put("ask", JSONObject().put("id", "a").put("owner", "permissions").put("title", "Permission requested for bash")))))
        until("the ask never came") { rt.view.tab("t")?.ask != null }
        tab = rt.view.tab("t")!!
        compose.waitForIdle()
        assertTrue(shown("Permission requested for bash"))
    }
}
