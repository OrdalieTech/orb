package tech.ordalie.orb.ui

import android.content.ComponentName
import android.content.Intent
import android.content.IntentFilter
import android.graphics.Bitmap
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.unit.dp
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
import org.junit.Assert.assertTrue
import org.junit.Before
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
import tech.ordalie.orb.core.Tab

/**
 * The redesigned screens on a 412x915dp phone (a few on a 1280x800dp tablet), dark and light, fed the design prototype's
 * synthetic conversations (never anyone's data) by a stand-in for `orb app`, at a pinned clock.
 * With ORB_SCREENS_PNG set to a folder each scene is kept there as <scene>-<theme>.png.
 */
@RunWith(AndroidJUnit4::class)
@Config(sdk = [35], qualifiers = "w412dp-h915dp-xxhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ScreenshotsTest {
    @get:Rule val compose = createEmptyComposeRule()

    private val dir = Files.createTempDirectory("orb-shots").toFile()
    private val feed = File(dir, "feed").apply { writeText("") }
    private val app get() = ApplicationProvider.getApplicationContext<OrbApp>()
    private val rt get() = app.runtime
    private var dark by mutableStateOf(true)
    private var reduced = false

    /** What the stand-in answers `fs.read` with: the one picture file a scene shows. */
    private val picture = File(dir, "picture.json")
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

    /** Keeps a picture of what shows, in both themes, as [scene]-dark.png and [scene]-light.png. */
    private fun shoot(scene: String, settle: Long = 1_000, between: () -> Unit = {}) {
        val at = System.getenv("ORB_SCREENS_PNG")
        for (theme in listOf("dark", "light")) {
            dark = theme == "dark"
            compose.waitForIdle()
            between()
            compose.mainClock.advanceTimeBy(settle)
            compose.waitForIdle()
            if (at != null) File(at, "$scene-$theme.png").outputStream().use { out ->
                compose.onRoot().captureToImage().asAndroidBitmap().compress(Bitmap.CompressFormat.PNG, 100, out)
            }
        }
    }

    /**
     * The stand-in for `orb app`: it says the feed as it grows, reads [picture] for any file, finds
     * every file it is asked to write changed since (a conflict, as a device says it), and answers
     * every other intent with nothing.
     */
    private fun orb() {
        val script = listOf(
            "#!/bin/sh",
            "export PATH=/usr/bin:/bin",
            "tail -f --pid=\$\$ '${feed.path}' &",
            "while IFS= read -r line; do",
            "  id=\$(printf '%s\\n' \"\$line\" | sed -n 's/.*\"id\":\"\\([^\"]*\\)\".*/\\1/p')",
            "  [ -z \"\$id\" ] && continue",
            "  intent=\$(printf '%s\\n' \"\$line\" | sed -n 's/.*\"do\":\"\\([^\"]*\\)\".*/\\1/p')",
            "  case \"\$line\" in",
            "    *'\"do\":\"fs.read\"'*) printf '{\"id\":\"%s\",\"result\":%s}\\n' \"\$id\" \"\$(cat '${picture.path}' 2>/dev/null || echo null)\" ;;",
            "    *'\"do\":\"fs.write\"'*) printf '{\"id\":\"%s\",\"error\":{\"code\":\"conflict\",\"message\":\"conflict\"}}\\n' \"\$id\" ;;",
            "    *) if [ -f '${dir.path}/answer-'\"\$intent\"'.json' ]; then printf '{\"id\":\"%s\",\"result\":%s}\\n' \"\$id\" \"\$(cat '${dir.path}/answer-'\"\$intent\"'.json')\"; else printf '{\"id\":\"%s\",\"result\":null}\\n' \"\$id\"; fi ;;",
            "  esac",
            "done",
        ).joinToString("\n", postfix = "\n")
        val lib = app.applicationInfo.nativeLibraryDir?.let(::File) ?: dir.also { app.applicationInfo.nativeLibraryDir = it.path }
        File(lib.apply { mkdirs() }, "liborb.so").apply { writeText(script); setExecutable(true) }
        ShadowEnvironment.addExternalDir(File(dir, "storage").path)
    }

    private lateinit var nav: Nav

    /** Draws [content] over the view the stand-in fed, in the theme of the moment. */
    private fun draw(fresh: Tab? = null, content: @Composable ColumnScope.(Ctx) -> Unit) {
        val bare = ComponentName(app, ComponentActivity::class.java)
        shadowOf(app.packageManager).apply { addActivityIfNotPresent(bare); addIntentFilterForActivity(bare, IntentFilter(Intent.ACTION_MAIN).apply { addCategory(Intent.CATEGORY_LAUNCHER) }) }
        ActivityScenario.launch(ComponentActivity::class.java).onActivity {
            it.setContent {
                OrbTheme(dark = dark, reduced = reduced) {
                    val scope = rememberCoroutineScope()
                    nav = remember { Nav(rt, scope) }
                    val c = remember { Ctx(rt, nav, mutableStateListOf(), {}, app, fresh, {}, {}, {}) {} }
                    Column(Modifier.fillMaxSize().background(p.panel)) { content(c) }
                }
            }
        }
        compose.waitForIdle()
    }

    // The prototype's world: four devices, six conversations and one from yesterday, then older ones.

    // Each device's plan for anthropic, as the view reads it from the conversations there.
    private fun machine(id: String, name: String, hue: Int, self: Boolean = false) =
        JSONObject().put("id", id).put("name", name).put("self", self).put("connected", true).put("launch", !self).put("hue", hue).put("version", "0.35.1")
            .put("plans", JSONObject().put("anthropic", usage))
            .put("folders", JSONArray().put(JSONObject().put("cwd", "/Users/dev/acme-api").put("threads", 4).put("modified", NOW - 720_000)))

    /** A Home row as the view sends it: [tab] while it keeps the conversation loaded, [unread] the answers that finished out of sight. */
    private fun entry(key: String, title: String, machine: String, where: String, hue: Int, folder: String, ago: Long, state: String, detail: String = "", tab: String = "", since: Long = 0, unread: Int = 0) =
        JSONObject().put("key", key).put("title", title).put("machine", machine).put("where", where).put("hue", hue).put("cwd", "/w/$folder").put("folder", folder)
            .put("modified", NOW - ago).put("state", state).put("detail", detail).put("tab", tab)
            .put("live", state == "working").put("asks", state == "asking").put("deletable", true).apply { if (since > 0) put("since", since); if (unread > 0) put("unread", unread) }

    /** Characters per second, a sample per ten seconds: a seeded walk, gone flat at the end for a row that stopped. */
    private fun trace(seed: Int, flatFrom: Int = 60): JSONObject {
        var s = (seed * 9301L + 49297) % 233280
        var v = 0.4
        val cps = JSONArray()
        for (i in 0 until 60) {
            s = (s * 9301L + 49297) % 233280
            v = (v + (s / 233280.0 - 0.5) * 0.35).coerceIn(0.06, 0.95)
            cps.put(if (i >= flatFrom) 0 else (v * 140).toInt().coerceAtLeast(1))
        }
        return JSONObject().put("at", NOW - NOW % 10_000).put("cps", cps)
    }

    private val usage = JSONObject().put("plan", "max").put("at", NOW - 120_000).put("windows", JSONArray()
        .put(JSONObject().put("name", "5h").put("left", 42.0).put("resets", NOW + 13_320_000).put("span", 18_000_000))
        .put(JSONObject().put("name", "7d").put("left", 77.0).put("resets", NOW + 3 * 86_400_000L + 68_400_000L).put("span", 604_800_000)))

    private fun tab(id: String, title: String, peer: String, where: String, folder: String) = JSONObject().put("id", id).put("title", title).put("peer", peer).put("where", where)
        .put("cwd", "/Users/dev/$folder").put("online", true).put("loaded", true).put("model", "anthropic/claude-opus-5-5").put("thinking", "high")
        .put("levels", JSONArray(listOf("low", "medium", "high", "xhigh"))).put("models", JSONArray(MODELS))
        .put("usage", usage).put("context_window", 200_000)

    private val chief get() = tab("t-cos", "Chief of staff", "me", "This phone", "personal").put("busy", true).put("since", NOW - 4_000).put("cost", 0.08)
        .put("context", 0.12).put("tokens", 24_000).put("trace", trace(9))

    private val tabs get() = JSONArray()
        .put(chief)
        .put(tab("t-pg", "Postgres index migration", "mac", "MacBook Pro", "acme-api").put("busy", true).put("since", NOW - 231_000).put("cost", 0.96).put("context", 0.31).put("tokens", 62_000)
            .put("trace", trace(11, flatFrom = 33)).put("ask", JSONObject().put("id", "q").put("owner", "questions").put("title", QUESTION).put("choices", JSONArray(CHOICES)).put("free", true)))
        .put(tab("t-pay", "Payments latency spike", "prod", "prod-eu-1", "payments").put("busy", true).put("since", NOW - 760_000).put("cost", 2.40).put("context", 0.61).put("tokens", 122_000).put("trace", trace(3)))
        .put(tab("t-csm", "CSM", "me", "This phone", "orb-main").put("busy", true).put("since", NOW - 242_000).put("cost", 0.31).put("context", 0.18).put("tokens", 36_000).put("trace", trace(7)))
        .put(tab("t-alp", "Alpine log parser", "iphone", "iPhone", "workspace").put("cost", 0.32).put("context", 0.18).put("tokens", 36_000).put("trace", trace(2, flatFrom = 41)))
        .put(tab("t-rl", "Rate limiter refactor", "mac", "MacBook Pro", "acme-api").put("cost", 1.84).put("context", 0.42).put("tokens", 84_000))
        .put(tab("t-pen", "Update Penpot on lab-3", "me", "This phone", "ops").put("cost", 0.58).put("context", 0.27).put("tokens", 54_000).put("trace", trace(4, flatFrom = 22)))

    /** Another agent's conversation started these. */
    private val started get() = JSONObject().put("key", "t:mac|rl").put("who", "mac · Rate limiter refactor")

    private val home get() = JSONObject()
        .put("machines", JSONArray().put(machine("me", "This phone", 0, self = true)).put(machine("mac", "MacBook Pro", 1)).put(machine("prod", "prod-eu-1", 2)).put(machine("iphone", "iPhone", 3)))
        // In the view's order: working ones first, newest run first, then the rest by latest activity.
        .put("entries", JSONArray()
            .put(entry("t:me|cos", "Chief of staff", "me", "This phone", 0, "personal", 4_000, "working", "writing", "t-cos", NOW - 4_000))
            .put(entry("t:me|csm", "CSM", "me", "This phone", 0, "orb-main", 8_000, "working", "Reading 4 files in platforms/desktop", "t-csm", NOW - 242_000).put("from", started))
            .put(entry("t:prod|pay", "Payments latency spike", "prod", "prod-eu-1", 2, "payments", 5_000, "working", "go test -race ./internal/payments", "t-pay", NOW - 760_000))
            .put(entry("t:mac|pg", "Postgres index migration", "mac", "MacBook Pro", 1, "acme-api", 20_000, "asking", "Run the migration on staging now?", "t-pg"))
            .put(entry("t:mac|rl", "Rate limiter refactor", "mac", "MacBook Pro", 1, "acme-api", 720_000, "done", "p99 4.82 ms → 0.19 ms, 42 tests pass under -race", "t-rl", unread = 2))
            .put(entry("t:me|pen", "Update Penpot on lab-3", "me", "This phone", 0, "ops", 3_700_000, "done", "Penpot stopped, OpenPencil Cloud serving design.ordalie.tech", "t-pen").put("from", started))
            .put(entry("t:iphone|alp", "Alpine log parser", "iphone", "iPhone", 3, "workspace", 7_400_000, "failed", "jq exited 5 on a malformed line at 12,480", "t-alp"))
            .put(entry("t:mac|dt", "Design token alignment", "mac", "MacBook Pro", 1, "orb-main", 86_400_000 + 3_600_000, "done", unread = 1))
            .put(entry("t:prod|tc", "Tailcat relay timeouts", "prod", "prod-eu-1", 2, "edge", 4 * DAY, "done", "Raised the idle timeout to 90 s; no drops in 6 h"))
            .put(entry("t:mac|csv", "Invoice export to CSV", "mac", "MacBook Pro", 1, "acme-api", 18 * DAY, "done"))
            .put(entry("t:iphone|fonts", "Penpot font licences", "iphone", "iPhone", 3, "design", 34 * DAY, "done"))
            .put(entry("t:me|k8s", "Kubernetes 1.31 upgrade plan", "me", "This phone", 0, "ops", 445 * DAY, "done")))

    /** The world as the view says it, with [tabs] open. */
    private fun world(tabs: JSONArray = this.tabs) {
        orb()
        say(JSONObject().put("t", "state").put("self", "me").put("up", true).put("summary", "3 devices").put("tabs", tabs))
        say(home.put("t", "home"))
        until("the view never got its state") { rt.view.state.tabs.size == tabs.length() && rt.view.home.entries.isNotEmpty() }
    }

    @Before fun pin() { Clock.now = { NOW } }

    @After fun stop() {
        Clock.now = System::currentTimeMillis
        Doc.held.clear()
        runCatching { rt.scope.cancel() }
        ProcessHandle.current().descendants().forEach { it.destroyForcibly() }
        dir.deleteRecursively()
    }

    private val fresh = Tab(peer = "me", where = "This phone", model = "anthropic/claude-opus-5-5", thinking = "high", levels = listOf("low", "medium", "high", "xhigh"), models = listOf("anthropic/claude-opus-5-5"))

    /** Lists say how a conversation stands in words and ink: no stamp in front of any row. */
    private fun noStamps() = Mark.entries.forEach { compose.onAllNodesWithContentDescription(it.word).assertCountEquals(0) }

    @Test fun home() {
        world()
        draw(fresh) { Home(it) }
        assertTrue(compose.onAllNodesWithText("Postgres index migration").fetchSemanticsNodes().isNotEmpty())
        noStamps()
        // News marks a row whether the view keeps it loaded or not; no row says it is open.
        compose.onNode(SemanticsMatcher.expectValue(SemanticsProperties.StateDescription, "2 new")).assertExists()
        compose.onNode(SemanticsMatcher.expectValue(SemanticsProperties.StateDescription, "1 new")).assertExists()
        compose.onAllNodesWithText("open").assertCountEquals(0)
        // One line each: no starter, no folder, no device for this phone; a second line only for the step under way.
        assertEquals("mac · Rate limiter refactor", rt.view.home.entries.first { it.key == "t:me|pen" }.from?.who)
        compose.onAllNodesWithText("from mac", substring = true).assertCountEquals(0)
        compose.onAllNodesWithText("acme-api", substring = true).assertCountEquals(0)
        compose.onNodeWithText("Reading 4 files in platforms/desktop").assertIsDisplayed()
        // Under date labels, the working ones always under Today.
        compose.onNodeWithText("Today").assertIsDisplayed()
        shoot("home")
        // Further down: yesterday, the last week, the last month, then months, with the year once it is another.
        val list = compose.onNode(hasScrollToIndexAction())
        listOf("Yesterday", "Last 7 days", "Last 30 days", "November", "October 2025").forEach { list.performScrollToNode(hasText(it)); compose.onNodeWithText(it).assertIsDisplayed() }
        list.performScrollToNode(hasText("Kubernetes 1.31 upgrade plan"))
        compose.waitForIdle()
        shoot("home-older")
    }

    /** Home holds a month: its end says how many older conversations wait, and reaching it asks for them. */
    @Test fun homeOlderRow() {
        world()
        say(home.put("t", "home").put("older", 412))
        until("the count never came") { rt.view.home.older == 412 }
        draw(fresh) { Home(it) }
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText("Older conversations · 412"))
        compose.waitForIdle()
        compose.onNodeWithText("Older conversations · 412").assertIsDisplayed()
        shoot("home-older-row")
    }

    /** A row swiped left: archive and delete behind it; delete asks in place; archive leaves with an undo. */
    @Test fun rowActions() {
        world()
        draw(fresh) { Home(it) }
        fun swipe(title: String) { compose.onNodeWithText(title).performTouchInput { swipeLeft(startX = width * 0.9f, endX = width * 0.2f) }; compose.waitForIdle() }
        swipe("Rate limiter refactor")
        compose.onNodeWithContentDescription("delete conversation").assertIsDisplayed()
        shoot("row-swiped")
        compose.onNodeWithContentDescription("delete conversation").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Delete forever?").assertIsDisplayed()
        shoot("row-delete")
        compose.onNodeWithText("keep").performClick()
        compose.waitForIdle()
        swipe("Update Penpot on lab-3")
        compose.onNodeWithContentDescription("archive conversation").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Archived").assertIsDisplayed()
        // Both pictures within the 5 s the undo stays.
        shoot("row-archived", settle = 300)
    }

    /** With a pointer over a row on a wide screen, its keys take its age's place. */
    @Config(qualifiers = WIDE)
    @Test fun rowHover() {
        world()
        draw(fresh) { c -> Column(Modifier.fillMaxSize().background(p.side).wrapContentWidth().widthIn(max = ReadingWidth)) { Home(c) } }
        compose.onNodeWithText("Rate limiter refactor").performMouseInput { moveTo(center) }
        compose.waitForIdle()
        compose.onNodeWithContentDescription("archive conversation").assertIsDisplayed()
        shoot("row-hover") { compose.onNodeWithText("Rate limiter refactor").performMouseInput { moveTo(center) } }
    }

    /**
     * Answers that finished out of sight (DESIGN.md, "Finished answers"): the `active` dot after the
     * age, the age in full ink, the title semibold; the question, with an answer unread too, keeps
     * its red `now` and no dot.
     */
    private fun unread(scene: String, side: Boolean) {
        world()
        val h = home.put("t", "home")
        h.getJSONArray("entries").let { for (i in 0 until it.length()) it.getJSONObject(i).run { if (getString("key") == "t:mac|pg") put("unread", 1) } }
        say(h)
        until("the unread question never came") { rt.view.home.entries.first { it.key == "t:mac|pg" }.unread == 1 }
        draw(fresh) { c -> if (side) Column(Modifier.fillMaxSize().background(p.side).wrapContentWidth().widthIn(max = ReadingWidth)) { Home(c) } else Home(c) }
        compose.onNode(SemanticsMatcher.expectValue(SemanticsProperties.StateDescription, "2 new")).assertIsDisplayed()
        compose.onNodeWithText("now").assertIsDisplayed()
        shoot(scene)
    }

    @Test fun unread() = unread("unread", side = false)

    @Config(qualifiers = WIDE)
    @Test fun unreadWide() = unread("unread-wide", side = true)

    /**
     * The sidebar's one-line rows (DESIGN.md, "Sidebar"), on a phone 48 tall for the finger and 66
     * with a second line, wide 34 and 52: the title never wrapped, another device's name in `faint`
     * before the age (cut past 84), a second line only working, asking or failed; a long title and
     * a long device name among them, and the steps and failure worded as the view words them.
     */
    private fun oneLine(scene: String, side: Boolean, line: Float, two: Float) {
        world()
        val h = home.put("t", "home")
        val was = h.getJSONArray("entries")
        val entries = JSONArray()
        val worded = mapOf("t:me|csm" to "reading 4 files in platforms/desktop", "t:prod|pay" to "running go test -race ./internal/payments", "t:iphone|alp" to "401 · invalid api key")
        for (i in 0 until was.length()) {
            entries.put(was.getJSONObject(i).apply { worded[getString("key")]?.let { put("detail", it) } })
            if (was.getJSONObject(i).getString("key") == "t:mac|rl") entries
                .put(entry("t:mac|bill", "Migrate the nightly billing export from cron to the event pipeline, with a backfill for November", "mac", "MacBook Pro", 1, "billing", 1_500_000, "done"))
                .put(entry("t:ci|flaky", "Flaky integration tests on the large runners", "ci", "ci-runner-eu-west-3-large-02", 2, "acme-api", 2_400_000, "done"))
        }
        say(h.put("entries", entries))
        until("the long rows never came") { rt.view.home.entries.any { it.key == "t:ci|flaky" } }
        draw(fresh) { c -> if (side) Column(Modifier.fillMaxSize().background(p.side).wrapContentWidth().widthIn(max = ReadingWidth)) { Home(c) } else Home(c) }
        fun height(title: String) = with(compose.density) { compose.onNode(hasClickAction() and hasText(title)).fetchSemanticsNode().size.height.toDp().value }
        assertEquals(line, height("Rate limiter refactor"), 0.5f)
        assertEquals(line, height("Flaky integration tests on the large runners"), 0.5f)
        assertEquals(two, height("Chief of staff"), 0.5f)
        assertEquals(two, height("Postgres index migration"), 0.5f)
        assertEquals(two, height("Alpine log parser"), 0.5f)
        // Another device's name before the age, this phone's never; the failure in place of the folder.
        compose.onNode(hasClickAction() and hasText("Rate limiter refactor")).assert(hasText("MacBook Pro"))
        compose.onNode(hasClickAction() and hasText("Chief of staff")).assert(hasText("This phone").not())
        compose.onNodeWithText("Failed: 401 · invalid api key").assertIsDisplayed()
        compose.onNodeWithText("running go test -race ./internal/payments").assertIsDisplayed()
        compose.onAllNodesWithText("billing", substring = true).assertCountEquals(1)
        shoot(scene)
    }

    @Test fun oneLine() = oneLine("one-line", side = false, line = 48f, two = 66f)

    @Config(qualifiers = WIDE)
    @Test fun oneLineWide() = oneLine("one-line-wide", side = true, line = 34f, two = 52f)

    /** Search reaches past Home's month: what the view finds that Home does not list comes under Older. */
    @Test fun searchOlder() {
        answer("search", JSONArray()
            .put(entry("t:mac|rl", "Rate limiter refactor", "mac", "MacBook Pro", 1, "acme-api", 720_000, "done", tab = "t-rl"))
            .put(entry("t:mac|cards", "Rate card migration", "mac", "MacBook Pro", 1, "billing", 120 * DAY, "done", "Moved the per-tenant rate cards to the new schema")))
        world()
        draw { c -> Search(c, {}, Modifier.fillMaxSize(), page = true) }
        compose.onNodeWithContentDescription("search conversations").performTextInput("rate")
        compose.mainClock.advanceTimeBy(200)
        until("the view's matches never came") { compose.onAllNodesWithText("Rate card migration").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("Older").assertIsDisplayed()
        shoot("search-older")
    }

    /** Search as Home's button pushes it: the field focused; empty, a new conversation first, then every one under the date labels; typed, the best matches first. */
    @Test fun search() {
        world()
        draw { c -> Search(c, {}, Modifier.fillMaxSize(), page = true) }
        compose.onNodeWithContentDescription("search conversations").assertIsFocused()
        compose.onNodeWithText("New conversation").assertIsDisplayed()
        compose.onNodeWithText("Today").assertIsDisplayed()
        shoot("search")
        compose.onNodeWithContentDescription("search conversations").performTextInput("rate")
        compose.waitForIdle()
        compose.onAllNodesWithText("New conversation").assertCountEquals(0)
        compose.onNodeWithText("Rate limiter refactor").assertIsDisplayed()
        assertTrue(compose.onAllNodesWithText("Rate limiter refactor").fetchSemanticsNodes().first().boundsInRoot.top <
            compose.onNodeWithText("CSM").fetchSemanticsNode().boundsInRoot.top)
        compose.onAllNodesWithText("Postgres index migration").assertCountEquals(0)
        shoot("search-filtered")
    }

    /** The roster under its activity field: three working traces in amber, the one asking in the ink, two at rest in faint, on one scale. */
    private fun overview(scene: String) {
        world()
        draw { c -> c.nav.pick = "t-pay"; Overview(c) {} }
        noStamps()
        compose.onNodeWithText("Run the migration on staging now?").assertIsDisplayed()
        compose.onNodeWithText("now").assertIsDisplayed()
        shoot(scene)
    }

    @Test fun overview() = overview("overview")

    @Config(qualifiers = WIDE)
    @Test fun overviewWide() = overview("overview-wide")

    /** What the stand-in answers [intent] with, as the view would. */
    private fun answer(intent: String, result: Any) = File(dir, "answer-$intent.json").writeText(result.toString())

    private fun window(name: String, used: Int, span: Long) = JSONObject().put("name", name).put("left", 100 - used).put("span", span).put("resets", NOW + span / 3)
    private fun account(provider: String, name: String, id: String, label: String, active: Boolean, plan: String, vararg windows: JSONObject) =
        JSONObject().put("provider", provider).put("provider_name", name).put("id", id).put("name", label).put("active", active).put("plan", plan).put("windows", JSONArray(windows.toList()))
    private fun provider(id: String, name: String, ready: Boolean, models: Int = 0, holds: String = "", account: Boolean = true) = JSONObject().put("id", id).put("name", name)
        .put("ready", ready).put("models", models).put("holds", holds).put("methods", JSONArray().put(JSONObject().put("auth", if (account) "oauth" else "api_key").put("label", name).put("account", account)))
    private fun plugin(name: String, on: Boolean, about: String, vararg choices: JSONObject) = JSONObject().put("name", name).put("on", on).put("about", about).put("choices", JSONArray(choices.toList()))
    private fun server(name: String, url: String, oauth: Boolean = false, signedIn: Boolean = false) =
        JSONObject().put("name", name).put("transport", "http").put("url", url).put("target", url).put("enabled", true).put("oauth", oauth).put("signed_in", signedIn)

    /** The prototype's settings: two providers signed in, three accounts, 14 of 17 plugins on, an MCP server waiting for its sign-in. */
    private fun settingsWorld() {
        answer("models", JSONObject().put("default", "anthropic/claude-sonnet-5").put("thinking", "high").put("levels", JSONArray(listOf("low", "medium", "high", "xhigh"))).put("models", JSONArray(MODELS)))
        answer("accounts", JSONArray()
            .put(account("anthropic", "Anthropic", "a1", "alex@acme.dev", true, "max", window("5h", 42, 18_000_000), window("7d", 23, 604_800_000)))
            .put(account("anthropic", "Anthropic", "a2", "ops@acme.dev", false, "max", window("5h", 8, 18_000_000), window("7d", 61, 604_800_000)))
            .put(account("openai-codex", "OpenAI Codex", "o1", "alex@acme.dev", true, "pro", window("5h", 67, 18_000_000))))
        answer("providers", JSONArray()
            .put(provider("anthropic", "Anthropic", true, 3, "Claude Max · 2 accounts"))
            .put(provider("openai-codex", "OpenAI Codex", true, 2, "ChatGPT Pro"))
            .put(provider("google", "Google Gemini", false))
            .put(provider("github-copilot", "GitHub Copilot", false))
            .put(provider("groq", "Groq", false, account = false))
            .put(provider("openrouter", "OpenRouter", false, account = false)))
        answer("plugins", JSONArray().apply {
            put(plugin("tasks", true, "The task list beside a conversation."))
            put(plugin("titles", true, "Names a conversation from its first answer.", JSONObject().put("key", "length").put("values", JSONArray(listOf("short", "long"))).put("value", "short")))
            put(plugin("memory", true, "What Orb keeps between conversations.", JSONObject().put("key", "scope").put("values", JSONArray(listOf("folder", "machine", "all"))).put("value", "machine")))
            listOf("questions", "notes", "web", "browser", "files", "git", "tests", "diffs", "images", "voice", "schedule").forEach { put(plugin(it, true, "")) }
            listOf("telemetry", "translate", "review").forEach { put(plugin(it, false, "")) }
        })
        answer("mcp", JSONObject().put("servers", JSONArray().put(server("linear", "https://mcp.linear.app", oauth = true, signedIn = true))
            .put(server("posthog", "https://mcp.posthog.com")).put(server("figma", "https://mcp.figma.com", oauth = true))))
        world()
    }

    /** The nav: each section with its icon, and its count or state (the MCP server waiting for a sign-in in red ink). */
    @Test fun settingsNav() {
        settingsWorld()
        draw(fresh) { SettingsScreen(it) }
        // Every count it checks comes on its own (the MCP one with the servers' answer): wait for all of them.
        until("the counts never came") { listOf("14", "2", "1").all { compose.onAllNodesWithText(it).fetchSemanticsNodes().isNotEmpty() } }
        compose.onNodeWithText("58%").assertIsDisplayed()
        compose.onNodeWithText("1").assertIsDisplayed()
        // Machines is part of Mitosis now, its count with it.
        compose.onNodeWithText("4 devices").assertIsDisplayed()
        compose.onAllNodesWithText("Machines").assertCountEquals(0)
        Section.entries.forEach { compose.onNodeWithText(it.word).assertIsDisplayed() }
        shoot("settings-nav")
    }

    @Test fun settingsGeneral() {
        settingsWorld()
        draw { SettingsSectionScreen(it, Section.General) }
        until("the default model never came") { compose.onAllNodesWithText("claude-sonnet-5").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("high").assertIsDisplayed()
        shoot("settings-general")
    }

    /** The other pages, kept as pictures to look at: Mitosis (every device, then sync, pairing and shared files), Plugins, Shortcuts, MCP. */
    @Test fun settingsPages() {
        settingsWorld()
        var page by mutableStateOf<@Composable ColumnScope.(Ctx) -> Unit>({ MitosisScreen(it) })
        draw { c -> page(c) }
        compose.onNodeWithText("MacBook Pro").assertIsDisplayed()
        compose.onNodeWithText("This phone").assertIsDisplayed()
        compose.onNodeWithText("Scan its code").assertExists()
        compose.onNodeWithText("Shared files").assertExists()
        shoot("settings-mitosis")
        page = { PluginsScreen(it, "me") }
        until("the plugins never came") { compose.onAllNodesWithText("memory").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("machine").assertIsDisplayed()
        shoot("settings-plugins")
        page = { SettingsSectionScreen(it, Section.Shortcuts) }
        compose.waitForIdle()
        shoot("settings-shortcuts")
        page = { McpScreen(it, "me") }
        until("the servers never came") { compose.onAllNodesWithText("figma").fetchSemanticsNodes().isNotEmpty() }
        shoot("settings-mcp")
    }

    @Test fun settingsProviders() {
        settingsWorld()
        draw { ProvidersScreen(it, "me") }
        until("the accounts never came") { compose.onAllNodesWithText("ops@acme.dev").fetchSemanticsNodes().isNotEmpty() && compose.onAllNodesWithText("Groq").fetchSemanticsNodes().isNotEmpty() }
        compose.onAllNodesWithText("in use").assertCountEquals(2)
        shoot("settings-providers")
    }

    /** The model selector over a conversation: typing filters, providers with their 5-hour window used, the current one ticked, the default marked. */
    @Test fun modelSheet() {
        settingsWorld()
        val rows = JSONArray().put(you("u1", "Make the token bucket lock-free under 64 goroutines and keep p99 under 0.5 ms.")).put(md("m1", packed))
        say(JSONObject().put("t", "rows").put("tab", "t-rl").put("at", 0).put("rows", rows))
        until("the rows never came") { rt.view.rows["t-rl"]?.size == rows.length() }
        draw { c -> ModelOverChat(c, rt.view.tab("t-rl")!!) }
        until("the windows never came") { compose.onAllNodesWithText("5h 67%").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("filter 6 models").assertIsDisplayed()
        compose.onNodeWithText("5h 42%").assertIsDisplayed()
        compose.onNodeWithText("default").assertIsDisplayed()
        compose.onNodeWithText("providers ›").assertIsDisplayed()
        shoot("model-sheet")
    }

    @Test fun new() {
        world()
        draw(fresh.copy(peer = "mac", where = "MacBook Pro")) { c -> c.nav.target = "mac" to "/Users/dev/acme-api"; NewScreen(c) }
        compose.onAllNodes(hasSetTextAction())[0].performTextInput("Profile the gateway under 64 tenants")
        shoot("new")
    }

    /** ⇥ has moved through the route to the model: amber, in its tilted orbit, the hops stepping back from it. */
    @Test fun newFocused() {
        world()
        draw(fresh.copy(peer = "mac", where = "MacBook Pro")) { c -> c.nav.target = "mac" to "/Users/dev/acme-api"; c.nav.keyed = true; c.nav.stop = 2; NewScreen(c) }
        shoot("new-focus")
    }

    /** The benchmark's chart as a PNG: four slow grey bars, then four fast blue ones. */
    private fun chart(): ByteArray {
        val bitmap = Bitmap.createBitmap(960, 540, Bitmap.Config.ARGB_8888)
        android.graphics.Canvas(bitmap).apply {
            drawColor(0xFFF3F3F2.toInt())
            val ink = android.graphics.Paint().apply { color = 0xFF686866.toInt(); strokeWidth = 3f }
            drawLine(80f, 460f, 900f, 460f, ink)
            drawLine(80f, 60f, 80f, 460f, ink)
            val bar = android.graphics.Paint().apply { isAntiAlias = true }
            listOf(380f, 360f, 330f, 300f, 60f, 52f, 46f, 40f).forEachIndexed { i, h ->
                bar.color = if (i < 4) 0xFF85827B.toInt() else 0xFF2563BE.toInt()
                drawRect(120f + i * 96f, 460f - h, 180f + i * 96f, 460f, bar)
            }
        }
        return java.io.ByteArrayOutputStream().also { bitmap.compress(Bitmap.CompressFormat.PNG, 100, it) }.toByteArray()
    }

    /** An image in what Orb wrote: its file read through the conversation's device, its alt under it. */
    @Test fun image() {
        val png = chart()
        picture.writeText(JSONObject().put("path", "/Users/dev/acme-api/bench/p99.png").put("name", "p99.png").put("size", png.size).put("binary", true)
            .put("mime", "image/png").put("content", java.util.Base64.getEncoder().encodeToString(png)).toString())
        rateLimiter(JSONArray()
            .put(you("u1", "Benchmark the bucket against the mutex under 64 goroutines and plot p99."))
            .put(md("m1", para(span("p99 per call, before and after, from "), span("bench/p99.png", code = true), span(":"))))
            .put(md("m2", JSONObject().put("type", "image").put("src", "bench/p99.png").put("text", "p99 under 64 goroutines, mutex then lock-free")))
            .put(md("m3", para(span("The lock-free bucket holds p99 under 0.2 ms at every step; the mutex climbs past 4 ms.")))))
        draw { Chat(it, rt.view.tab("t-rl")!!) }
        until("the picture never came") { cachedPicture("file:mac:/Users/dev/acme-api/bench/p99.png", 1024) != null }
        compose.onNodeWithContentDescription("p99 under 64 goroutines, mutex then lock-free").assertIsDisplayed()
        shoot("image")
    }

    /** The chart opened and double-tapped on its fast bars: 2.5× there, over the veil, its zoom at the bottom right. */
    @Test fun imageZoomed() {
        answer("image", JSONObject().put("data", java.util.Base64.getEncoder().encodeToString(chart())))
        world()
        draw { c -> Viewer(ImageGallery("t-rl", listOf("bench/p99.png"), 0), c) {} }
        until("the picture never came") { cachedPicture("bench/p99.png", 2048) != null }
        compose.onAllNodesWithText("250%").assertCountEquals(0)
        compose.onRoot().performTouchInput { doubleClick(Offset(centerX + width * 0.25f, centerY)) }
        compose.mainClock.advanceTimeBy(400)
        compose.waitForIdle()
        compose.onNodeWithText("250%").assertIsDisplayed()
        shoot("image-zoomed")
    }

    @Test fun question() {
        world()
        draw { Interrupt(Ask("q", "questions", QUESTION, "", CHOICES, true), "MacBook Pro · Postgres index migration") {} }
        shoot("question")
    }

    private fun act(k: String, verb: String, did: String, target: String, result: String = "", ms: Long? = null, live: Boolean = false, started: Long = 0, failed: Boolean = false) =
        JSONObject().put("k", k).put("verb", verb).put("did", did).put("target", target).put("result", result).put("live", live).put("failed", failed)
            .apply { ms?.let { put("ms", it) }; if (started > 0) put("started", started) }

    /** A sentence as the view words it: parts in backticks name a file or command. */
    private fun words(vararg parts: String) = JSONArray().apply {
        parts.forEach { if (it.startsWith("`")) put(JSONObject().put("t", it.trim('`')).put("c", true)) else put(JSONObject().put("t", it)) }
    }

    private fun run(k: String, say: JSONArray, vararg actions: JSONObject, passed: Int = 0, failed: Int = 0, open: Boolean = false, ms: Long = 0, now: String = "") =
        JSONObject().put("k", k).put("kind", "run").put("say", say).put("actions", JSONArray(actions.toList())).apply {
            if (passed > 0) put("passed", passed); if (failed > 0) put("failed", failed); if (open) put("open", true); if (ms > 0) put("ms", ms)
            if (now.isNotEmpty()) put("now", now).put("live", true)
        }

    private fun you(k: String, text: String) = JSONObject().put("k", k).put("kind", "you").put("text", text)
    private fun md(k: String, block: JSONObject) = JSONObject().put("k", k).put("kind", "md").put("block", block)
    private fun span(t: String, code: Boolean = false, bold: Boolean = false) = JSONObject().put("t", t).put("c", code).put("b", bold)
    private fun para(vararg spans: JSONObject) = JSONObject().put("type", "p").put("spans", JSONArray(spans.toList()))

    /** The second turn under way: three reads and two edits done, the gateway's tests running. */
    private val gateway get() = run("run:9", words("Read 3 files, edited 2 files"),
        act("b1", "read", "read", "internal/gateway/middleware.go", "212 ln", 150),
        act("b2", "read", "read", "internal/gateway/limits.go", "64 ln", 120),
        act("b3", "read", "read", "internal/ratelimit/bucket.go", "186 ln", 130),
        act("b4", "edit", "edited", "internal/gateway/middleware.go", "+21 -4", 1_300),
        act("b5", "edit", "edited", "internal/gateway/limits.go", "+9 -2", 800),
        act("b6", "bash", "ran", "go test -race ./internal/gateway", live = true, started = NOW - 6_000),
        ms = 2_500, now = "go test -race ./internal/gateway")

    private val packed = para(span("Packed the token count and the last refill into one atomic word, so "), span("tryConsume", code = true),
        span(" is a single compare-and-swap loop with no mutex. Under 64 goroutines p99 went from 4.82 ms to 0.19 ms, with zero allocations per call."))

    /** The rate limiter conversation on its own, its second turn under way, with [rows] as the view sends them. */
    private fun rateLimiter(rows: JSONArray) {
        val rl = tab("t-rl", "Rate limiter refactor", "mac", "MacBook Pro", "acme-api").put("busy", true).put("since", NOW - 42_000).put("cost", 1.84)
            .put("context", 0.42).put("tokens", 84_000).put("trace", trace(5))
        world(JSONArray().put(rl))
        say(JSONObject().put("t", "rows").put("tab", "t-rl").put("at", 0).put("rows", rows))
        until("the rows never came") { rt.view.rows["t-rl"]?.size == rows.length() }
    }

    /** Its first turn's tests failed once, then passed: the group opened by itself on its steps. */
    private fun conversation() = rateLimiter(JSONArray()
        .put(you("u1", "Make the token bucket lock-free under 64 goroutines and keep p99 under 0.5 ms."))
        .put(run("run:1", words("Read ", "`bucket.go`", ", edited ", "`bucket.go`", ", ran tests twice"),
            act("a1", "read", "read", "internal/ratelimit/bucket.go", "148 ln", 200),
            act("a2", "edit", "edited", "internal/ratelimit/bucket.go", "+38 -12", 1_400),
            act("a3", "bash", "ran", "go test -race ./internal/ratelimit", "exit 1", 3_200, failed = true),
            act("a4", "edit", "edited", "internal/ratelimit/bucket.go", "+4 -1", 300),
            act("a5", "bash", "ran", "go test -race ./internal/ratelimit", "41 ln", 9_800),
            passed = 42, open = true, ms = 14_900))
        .put(md("m1", packed))
        .put(md("m2", JSONObject().put("type", "code").put("lang", "go").put("text", CODE)))
        .put(md("m3", para(span("Want me to wire the same bucket into the gateway middleware?"))))
        .put(you("u2", "Yes, and benchmark it with 64 tenants."))
        .put(gateway))

    @Test fun conversation_() {
        conversation()
        draw { Chat(it, rt.view.tab("t-rl")!!) }
        // A failed step opened its group by itself: 失敗 on that step, 承認 for the run that passed after.
        compose.onNode(hasScrollToIndexAction()).performScrollToIndex(0)
        compose.waitForIdle()
        compose.onNodeWithText("42\u00A0passed${GAP}14.9s", substring = true).assertIsDisplayed()
        compose.onAllNodesWithContentDescription(Mark.Failed.word).assertCountEquals(1)
        compose.onAllNodesWithContentDescription(Mark.Approved.word).assertCountEquals(1)
        compose.onAllNodesWithText("exit 1").assertCountEquals(1)
        shoot("conversation")
    }

    /** As the prototype's run, its table left out to fit a phone: a collapsed line that passed, an opened list with its timeline, then a running line. */
    @Test fun conversationSteps() {
        rateLimiter(JSONArray()
            .put(you("u1", "Make the token bucket lock-free under 64 goroutines and keep p99 under 0.5 ms."))
            .put(run("run:1", words("Read 3 files, edited ", "`bucket.go`", ", ran tests twice"),
                act("a1", "read", "read", "internal/ratelimit/bucket.go", "148 ln", 200),
                act("a2", "read", "read", "internal/ratelimit/refill.go", "61 ln", 100),
                act("a3", "read", "read", "internal/ratelimit/bucket_test.go", "214 ln", 100),
                act("a4", "edit", "edited", "internal/ratelimit/bucket.go", "+38 -12", 1_400),
                act("a5", "bash", "ran", "go test -race ./internal/ratelimit", "41 ln", 4_600),
                act("a6", "bash", "ran", "go test -race -count=3 ./internal/ratelimit", "43 ln", 5_000),
                passed = 42, ms = 11_400))
            .put(md("m1", packed))
            .put(run("run:2", words("Read ", "`bench_test.go`", ", edited ", "`bench_test.go`", ", ran the benchmark"),
                act("c0", "thought", "thought", "Measure before wiring it in", ms = 2_100),
                act("c1", "read", "read", "internal/ratelimit/bench_test.go", "64 ln", 600),
                act("c2", "edit", "edited", "internal/ratelimit/bench_test.go", "+18 -2", 1_400),
                act("c3", "bash", "ran", "go test -bench . -benchmem ./internal/ratelimit", "9 ln", 4_100),
                ms = 8_200))
            .put(md("m3", para(span("Want me to wire the same bucket into the gateway middleware?"))))
            .put(you("u2", "Yes, and benchmark it with 64 tenants."))
            .put(gateway))
        draw { Chat(it, rt.view.tab("t-rl")!!) }
        compose.onNode(hasScrollToIndexAction()).performScrollToIndex(1)
        compose.waitForIdle()
        // Collapsed, a group says its sentence and outcome; 承認 waits in its opened list.
        compose.onNodeWithText("Read 3 files, edited bucket.go, ran tests twice${GAP}42\u00A0passed${GAP}11.4s", substring = true).assertExists()
        compose.onAllNodesWithContentDescription(Mark.Approved.word).assertCountEquals(0)
        compose.onAllNodesWithText("go test -race -count=3 ./internal/ratelimit").assertCountEquals(0)
        // Live, the line lists what is done; the running pill carries the step under way, once.
        compose.onNodeWithText("Read 3 files, edited 2 files${GAP}›").assertExists()
        compose.onAllNodesWithText("running go test -race ./internal/gateway").assertCountEquals(1)
        compose.onAllNodesWithText("2.5s", substring = true).assertCountEquals(0)
        compose.onAllNodesWithContentDescription("open steps")[1].performScrollTo().performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Measure before wiring it in").assertExists()
        compose.onNode(hasScrollToIndexAction()).performScrollToIndex(1)
        compose.waitForIdle()
        shoot("conversation-steps")
    }

    private fun proc(id: String, kind: String, verb: String, target: String, started: Long, state: String = "running", detail: String = "") =
        JSONObject().put("id", id).put("kind", kind).put("verb", verb).put("target", target).put("state", state).put("started", started).apply { if (detail.isNotEmpty()) put("detail", detail) }

    /** The gateway rollout on the Mac, under way for 1:35. */
    private fun gateway(extra: JSONObject.() -> Unit) = tab("t-gw", "Gateway rollout", "mac", "MacBook Pro", "acme-api").put("busy", true).put("since", NOW - 95_000)
        .put("cost", 0.74).put("context", 0.36).put("tokens", 72_000).put("trace", trace(5)).apply(extra)

    private val rollout get() = JSONArray()
        .put(you("u1", "Roll the lock-free bucket out to the gateway and race it with 64 tenants."))
        .put(run("run:1", words("Read ", "`middleware.go`", ", edited ", "`limits.go`"),
            act("g1", "read", "read", "internal/gateway/middleware.go", "212 ln", 400),
            act("g2", "edit", "edited", "internal/gateway/limits.go", "+9 -2", 1_200), ms = 1_600))
        .put(md("m1", para(span("The bucket is wired into the middleware; the tenant key now reaches "), span("limits.go", code = true), span("."))))

    private fun gatewayWorld(tab: JSONObject, rows: JSONArray = rollout) {
        world(JSONArray().put(tab))
        say(JSONObject().put("t", "rows").put("tab", "t-gw").put("at", 0).put("rows", rows))
        until("the rows never came") { rt.view.rows["t-gw"]?.size == rows.length() }
    }

    /** Two tools at once: the pill names the newest in the present and counts the other; a tap opens the list. */
    @Test fun pillRunning() {
        gatewayWorld(gateway {
            put("processes", JSONArray()
                .put(proc("t1", "tool", "running", "go test -race ./internal/gateway", NOW - 40_000))
                .put(proc("t2", "tool", "editing", "internal/gateway/limits.go", NOW - 6_000)))
        })
        draw { Chat(it, rt.view.tab("t-gw")!!) }
        compose.onNodeWithText("editing internal/gateway/limits.go").assertIsDisplayed()
        compose.onNodeWithText("+1").assertIsDisplayed()
        // Parallel tools alone keep the list folded.
        compose.onAllNodesWithContentDescription("running go test -race ./internal/gateway, working").assertCountEquals(0)
        shoot("pill-running")
        compose.onNodeWithContentDescription("processes").performClick()
        compose.waitForIdle()
        compose.onNodeWithContentDescription("running go test -race ./internal/gateway, working").assertIsDisplayed()
        shoot("pill-running-list")
    }

    /**
     * It answered and waits on its background work: 待機, `waiting on` the newest task, its time in
     * meta; the list shows by itself, a finished build still there as done; two messages wait to land.
     */
    @Test fun waiting() {
        gatewayWorld(gateway {
            put("waiting", true)
            put("processes", JSONArray()
                .put(proc("j1", "job", "job", "go test -race -count=50 ./...", NOW - 95_000, detail = "ok internal/ratelimit 41.2s"))
                .put(proc("s1", "subagent", "scout", "inspect the desktop gateway", NOW - 40_000, detail = "reading middleware.go"))
                .put(proc("j2", "job", "job", "npm run build", NOW - 70_000, state = "completed")))
            put("queued", JSONArray()
                .put(JSONObject().put("text", "Then bench the mutex version for comparison."))
                .put(JSONObject().put("text", "Use 64 tenants, not 16.").put("steer", true)))
        })
        draw { Chat(it, rt.view.tab("t-gw")!!) }
        compose.onNodeWithText("waiting on inspect the desktop gateway").assertIsDisplayed()
        compose.onNodeWithContentDescription("job go test -race -count=50 ./..., working").assertIsDisplayed()
        compose.onNodeWithContentDescription("job npm run build, done").assertIsDisplayed()
        compose.onNodeWithText("steering").assertIsDisplayed()
        compose.onNodeWithText("Then bench the mutex version for comparison.").assertIsDisplayed()
        // Both pictures within the 1.5 s the finished build stays.
        shoot("waiting", settle = 500)
    }

    /**
     * The agent finishes a long answer whose start is above the screen: `↓ New message` in the
     * pill's place, the band of the reader's last message under the header; a tap brings the
     * answer's first line under the header and the chip goes.
     */
    @Test fun newMessageChip() {
        val rows = JSONArray().put(you("u1", "Wire the bucket into the gateway, then tell me what changed and why."))
            .put(run("run:1", words("Read ", "`middleware.go`", ", edited ", "`limits.go`"),
                act("g1", "read", "read", "internal/gateway/middleware.go", "212 ln", 400),
                act("g2", "edit", "edited", "internal/gateway/limits.go", "+9 -2", 1_200), ms = 1_600))
        (1..12).forEach { i -> rows.put(md("m$i", para(span("Change $i: the tenant key travels with the request, so the bucket for that tenant is found in one lookup and refilled on read, never on a timer."))))  }
        gatewayWorld(gateway {}, rows)
        draw { Chat(it, rt.view.tab("t-gw")!!) }
        compose.onAllNodesWithText(chipWords(1)).assertCountEquals(0)
        say(JSONObject().put("t", "state").put("self", "me").put("up", true).put("summary", "3 devices").put("tabs", JSONArray().put(gateway { put("busy", false) })))
        until("the run never ended") { rt.view.tab("t-gw")?.busy == false }
        compose.onNodeWithText(chipWords(1)).assertIsDisplayed()
        compose.onNodeWithContentDescription("your last message").assertIsDisplayed()
        shoot("chip")
        compose.onNodeWithText(chipWords(1)).performClick()
        compose.mainClock.advanceTimeBy(400)
        compose.waitForIdle()
        compose.onNodeWithText("Read middleware.go, edited limits.go", substring = true).assertIsDisplayed()
        compose.onAllNodesWithText(chipWords(1)).assertCountEquals(0)
    }

    // The dock floats over the log's bottom (DESIGN.md, "Conversation"): no band of its own.

    /** A long answer to scroll under the dock: the work line, thirty paragraphs, then with [code] a code block last. */
    private fun story(code: Boolean = false) = JSONArray().put(you("u1", "Wire the bucket into the gateway, then tell me what changed and why."))
        .put(run("run:1", words("Read ", "`middleware.go`", ", edited ", "`limits.go`"),
            act("g1", "read", "read", "internal/gateway/middleware.go", "212 ln", 400),
            act("g2", "edit", "edited", "internal/gateway/limits.go", "+9 -2", 1_200), ms = 1_600))
        .apply {
            (1..30).forEach { i -> put(md("m$i", para(span("Change $i: the tenant key travels with the request, so the bucket for that tenant is found in one lookup and refilled on read, never on a timer.")))) }
            if (code) put(md("code", JSONObject().put("type", "code").put("lang", "go").put("text", CODE)))
        }

    private val logList get() = compose.onNode(hasScrollToIndexAction())
    private fun top(m: SemanticsNodeInteraction) = m.fetchSemanticsNode().boundsInRoot.top
    private fun bottom(m: SemanticsNodeInteraction) = m.fetchSemanticsNode().boundsInRoot.bottom
    private fun px(dp: Float) = with(compose.density) { dp.dp.toPx() }

    /**
     * Drags the log back by about [by] dp as a reader's finger would (so it stops following), held
     * still before lifting so nothing flings: what was above the dock slides under it.
     */
    private fun back(by: Float) {
        logList.performTouchInput {
            down(center)
            // Past the touch slop first, which a scroll does not count.
            moveBy(Offset(0f, viewConfiguration.touchSlop))
            repeat(10) { moveBy(Offset(0f, px(by) / 10)) }
            advanceEventTime(500)
            up()
        }
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
    }

    /** Drags the log until the middle of the words saying [text] sits under the middle of [over]. */
    private fun under(text: String, over: SemanticsNodeInteraction) {
        val by = over.fetchSemanticsNode().boundsInRoot.center.y - compose.onNodeWithText(text, substring = true).fetchSemanticsNode().boundsInRoot.center.y
        back(with(compose.density) { by.toDp().value })
    }

    /** At rest at the end, the last line clears what floats by 12; the log itself runs on under it, to the composer. */
    private fun clears(last: String, floating: SemanticsNodeInteraction) {
        assertTrue("the last line hides under the dock", bottom(compose.onNodeWithText(last, substring = true)) + px(12f) <= top(floating) + 1f)
        assertTrue("the log stops above the dock, in a band", bottom(logList) > bottom(floating))
    }

    /** The new message chip floats over a code block, then over text, casting its shadow; no band, no straight cut. */
    private fun floatChip(scene: String) {
        gatewayWorld(gateway {}, story(code = true))
        draw { Chat(it, rt.view.tab("t-gw")!!) }
        say(JSONObject().put("t", "state").put("self", "me").put("up", true).put("summary", "3 devices").put("tabs", JSONArray().put(gateway { put("busy", false) })))
        until("the run never ended") { rt.view.tab("t-gw")?.busy == false }
        val chip = compose.onNodeWithText(chipWords(1))
        chip.assertIsDisplayed()
        assertTrue("the log stops above the chip, in a band", bottom(logList) > bottom(chip))
        // Never both: the chip has taken the pill's place.
        compose.onAllNodesWithContentDescription("processes").assertCountEquals(0)
        under("tryConsume(now, n int64)", chip)
        chip.assertIsDisplayed()
        shoot("$scene-code")
        under("Change 29:", chip)
        chip.assertIsDisplayed()
        shoot("$scene-text")
    }

    @Test fun floatChip() = floatChip("float-chip")

    @Config(qualifiers = WIDE)
    @Test fun floatChipWide() = floatChip("float-chip-wide")

    /**
     * The pill while the answer streams: at rest the last line clears it, and the log runs on under
     * it. Opening the list at the end keeps the end in view; opened while reading up, it moves nothing.
     */
    private fun floatPill(scene: String) {
        gatewayWorld(gateway {
            put("streaming", true)
            put("processes", JSONArray()
                .put(proc("t1", "tool", "running", "go test -race ./internal/gateway", NOW - 40_000))
                .put(proc("t2", "tool", "editing", "internal/gateway/limits.go", NOW - 6_000)))
        }, story())
        draw { Chat(it, rt.view.tab("t-gw")!!) }
        val pill = compose.onNodeWithContentDescription("processes")
        clears("Change 30:", pill)
        // The dock grows under a reader at the end: the end stays in view, clear of it.
        pill.performClick()
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
        val row = compose.onNodeWithContentDescription("running go test -race ./internal/gateway, working")
        row.assertIsDisplayed()
        clears("Change 30:", row)
        shoot("$scene-list")
        // Read up, the dock folds without moving what is read.
        back(120f)
        val read = compose.onNodeWithText("Change 28:", substring = true)
        val at = top(read)
        pill.performClick()
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
        assertEquals("the log moved as the dock folded", at, top(read), 1f)
        shoot(scene)
    }

    @Test fun floatPill() = floatPill("float-pill")

    @Config(qualifiers = WIDE)
    @Test fun floatPillWide() = floatPill("float-pill-wide")

    /** The process list and the queued rows over the log while the turn waits on its background work, each with its shadow. */
    private fun floatQueued(scene: String) {
        gatewayWorld(gateway {
            put("waiting", true)
            put("processes", JSONArray()
                .put(proc("j1", "job", "job", "go test -race -count=50 ./...", NOW - 95_000, detail = "ok internal/ratelimit 41.2s"))
                .put(proc("s1", "subagent", "scout", "inspect the desktop gateway", NOW - 40_000, detail = "reading middleware.go")))
            put("queued", JSONArray()
                .put(JSONObject().put("text", "Then bench the mutex version for comparison."))
                .put(JSONObject().put("text", "Use 64 tenants, not 16.").put("steer", true)))
        }, story())
        draw { Chat(it, rt.view.tab("t-gw")!!) }
        val first = compose.onNodeWithContentDescription("job go test -race -count=50 ./..., working")
        first.assertIsDisplayed()
        clears("Change 30:", first)
        back(140f)
        compose.onNodeWithText("steering").assertIsDisplayed()
        shoot(scene)
    }

    @Test fun floatQueued() = floatQueued("float-queued")

    @Config(qualifiers = WIDE)
    @Test fun floatQueuedWide() = floatQueued("float-queued-wide")

    /** The keyboard open (its room taken under the composer): the pill still floats 6 over the composer, the last line still clears it. */
    @Test fun floatKeyboard() {
        gatewayWorld(gateway { put("streaming", true) }, story())
        draw { c -> Chat(c, rt.view.tab("t-gw")!!); Box(Modifier.fillMaxWidth().height(280.dp).background(p.recessed)) }
        val pill = compose.onNodeWithContentDescription("processes")
        clears("Change 30:", pill)
        back(90f)
        shoot("float-keyboard")
    }

    /**
     * The top of the log: with your last message scrolled above it, the opaque band of it under the
     * header, its hairline, the log fading under it over 12; a tap brings the message under the
     * header and the band fades out in 120 ms, leaving the header alone.
     */
    @Test fun band() {
        gatewayWorld(gateway { put("busy", false) }, story())
        draw { Chat(it, rt.view.tab("t-gw")!!) }
        val band = compose.onNodeWithContentDescription("your last message")
        band.assertIsDisplayed()
        back(40f)
        shoot("band")
        band.performClick()
        compose.mainClock.advanceTimeBy(240 + 200)
        compose.waitForIdle()
        compose.onAllNodesWithContentDescription("your last message").assertCountEquals(0)
        compose.onNodeWithText("Wire the bucket into the gateway, then tell me what changed and why.").assertIsDisplayed()
        shoot("band-off")
    }

    /** A long press on the message words that say [text] (never a text field, which may hold them too). */
    private fun hold(text: String, substring: Boolean = true) {
        compose.onNode(hasText(text, substring) and !hasSetTextAction()).performScrollTo().performTouchInput { longClick() }
        compose.waitForIdle()
    }

    /** Each kind of message held: an answer's paragraph, your message, a code block, a table; each opens its own menu. */
    @Test fun messageMenus() {
        fun row(vararg cells: String) = JSONArray(cells.map { t -> JSONArray().put(span(t)) })
        rateLimiter(JSONArray()
            .put(you("u1", "Make the token bucket lock-free under 64 goroutines and keep p99 under 0.5 ms.").put("entry_id", "e1"))
            .put(md("m1", packed))
            .put(md("m2", JSONObject().put("type", "code").put("lang", "go").put("text", CODE)))
            .put(md("m3", JSONObject().put("type", "table").put("rows", JSONArray()
                .put(row("", "before", "after")).put(row("p99, 64 goroutines", "4.82 ms", "0.19 ms")).put(row("allocations per op", "2", "0")))))
            .put(md("m4", para(span("Want me to wire the same bucket into the gateway middleware?")))))
        draw { Chat(it, rt.view.tab("t-rl")!!) }
        // A tap on the log by its left edge: the menu opens at the finger, well right of it.
        fun close() { compose.onRoot().performTouchInput { click(Offset(width * 0.04f, height * 0.2f)) }; compose.waitForIdle(); compose.onAllNodesWithContentDescription("message actions").assertCountEquals(0) }
        hold("Packed the token count")
        compose.onNodeWithText("Quote in reply").assertIsDisplayed()
        shoot("menu-answer")
        close()
        hold("Make the token bucket lock-free")
        compose.onNodeWithText("Edit and branch").assertIsDisplayed()
        shoot("menu-yours")
        close()
        compose.onAllNodesWithContentDescription("edit message").assertCountEquals(0)
        hold("func (b *Bucket) tryConsume")
        compose.onNodeWithText("Copy code").assertIsDisplayed()
        shoot("menu-code")
        close()
        hold("allocations per op", substring = false)
        compose.onNodeWithText("Copy table").assertIsDisplayed()
        compose.onNodeWithText("Copy table").performClick()
        compose.waitForIdle()
        compose.onNodeWithContentDescription("copied").assertIsDisplayed()
        // Both pictures within the 1.2 s it says so.
        shoot("menu-copied", settle = 300)
        hold("allocations per op", substring = false)
        shoot("menu-table")
    }

    /** The pill keeps its width while its step changes, the new step flying into the fixed slot; `+1` stays inside it. */
    @Test fun pillKeepsItsWidth() {
        gatewayWorld(gateway { put("processes", JSONArray().put(proc("t1", "tool", "reading", "limits.go", NOW - 3_000))) })
        draw { Chat(it, rt.view.tab("t-gw")!!) }
        compose.onNodeWithText("reading limits.go").assertIsDisplayed()
        val before = compose.onNodeWithContentDescription("processes").fetchSemanticsNode().size.width
        shoot("pill")
        say(JSONObject().put("t", "state").put("self", "me").put("up", true).put("summary", "3 devices").put("tabs", JSONArray().put(gateway {
            put("processes", JSONArray()
                .put(proc("t1", "tool", "running", "go test -race -count=20 ./internal/gateway/... ./internal/ratelimit/...", NOW - 9_000))
                .put(proc("t2", "tool", "editing", "internal/gateway/middleware_test.go", NOW - 2_000)))
        })))
        until("the step never changed") { rt.view.tab("t-gw")?.processes?.size == 2 }
        compose.mainClock.advanceTimeBy(400)
        compose.waitForIdle()
        compose.onNodeWithText("editing internal/gateway/middleware_test.go").assertExists()
        compose.onNodeWithText("+1").assertIsDisplayed()
        assertEquals("the pill changed width with its step", before, compose.onNodeWithContentDescription("processes").fetchSemanticsNode().size.width)
        shoot("pill-next")
    }

    private fun exchange(k: String, dir: String, who: String, peer: String, session: String, text: String, status: String) = JSONObject().put("k", k).put("kind", "peer")
        .put("exchange", JSONObject().put("dir", dir).put("scope", "peer").put("who", who).put("peer", peer).put("session", session).put("text", text).put("status", status))

    /**
     * A conversation another agent started: `↳ Rate limiter refactor` after its device and folder;
     * the message that started it links back (`starter ›`) and the one it sent on links ahead (`open ›`).
     * A tap on the starter opens it.
     */
    @Test fun relations() {
        world()
        val rows = JSONArray()
            .put(exchange("x1", "in", "mac · Rate limiter refactor", "mac", "rl", "Read the desktop gateway's middleware and list what the lock-free bucket needs there.", "received"))
            .put(md("m1", para(span("The desktop gateway takes the bucket as is; only "), span("limits.go", code = true), span(" needs the tenant key passed through."))))
            .put(exchange("x2", "out", "prod-eu-1 · Payments latency spike", "prod", "pay", "Is p99 on the payments gateway still above 0.5 ms with the new bucket?", "answered"))
        say(JSONObject().put("t", "rows").put("tab", "t-csm").put("at", 0).put("rows", rows))
        until("the rows never came") { rt.view.rows["t-csm"]?.size == rows.length() }
        answer("open", JSONObject().put("tab", "t-rl"))
        draw { Chat(it, rt.view.tab("t-csm")!!) }
        compose.onNodeWithText("↳ Rate limiter refactor").assertIsDisplayed()
        compose.onNodeWithText("starter").assertIsDisplayed()
        compose.onNodeWithText("open").assertIsDisplayed()
        shoot("relations")
        compose.onNodeWithText("↳ Rate limiter refactor").performClick()
        until("the starter never opened") { nav.shown == "t-rl" }
    }

    /** The benchmark's table as the prototype sets it: flat on the pane, quantities right-aligned in Term Curly with their header. */
    @Test fun table() {
        fun row(vararg cells: String) = JSONArray(cells.map { t -> JSONArray().apply { if (t.isNotEmpty()) put(span(t)) } })
        rateLimiter(JSONArray()
            .put(you("u1", "Make the token bucket lock-free under 64 goroutines and keep p99 under 0.5 ms."))
            .put(md("m1", packed))
            .put(run("run:2", words("Read ", "`bench_test.go`", ", edited ", "`bench_test.go`", ", ran the benchmark"),
                act("c1", "read", "read", "internal/ratelimit/bench_test.go", "64 ln", 600),
                act("c2", "edit", "edited", "internal/ratelimit/bench_test.go", "+18 -2", 1_400),
                act("c3", "bash", "ran", "go test -bench . -benchmem ./internal/ratelimit", "9 ln", 4_100),
                ms = 6_100))
            .put(md("m2", JSONObject().put("type", "table").put("rows", JSONArray()
                .put(row("", "before", "after"))
                .put(row("p99, 64 goroutines", "4.82 ms", "0.19 ms"))
                .put(row("throughput", "2.1M ops/s", "26.4M ops/s"))
                .put(row("allocations per op", "2", "0")))))
            .put(md("m3", para(span("Want me to wire the same bucket into the gateway middleware?")))))
        draw { Chat(it, rt.view.tab("t-rl")!!) }
        compose.onNode(hasScrollToIndexAction()).performScrollToIndex(1)
        compose.waitForIdle()
        compose.onNodeWithText("26.4M ops/s").assertIsDisplayed()
        compose.onNodeWithText("allocations per op").assertIsDisplayed()
        shoot("table")
    }

    /** A gateway bot's conversation in the same layout: the view names no bot, so the header keeps its device and folder. */
    @Test fun bot() {
        world(JSONArray().put(chief))
        fun li(bold: String, rest: String, code: String = "", after: String = "") = md("li-$bold", JSONObject().put("type", "li").put("mark", "·").put("spans", JSONArray()
            .put(span(bold, bold = true)).put(span(rest)).apply { if (code.isNotEmpty()) put(span(code, code = true)).put(span(after)) }))
        val rows = JSONArray()
            .put(you("u1", "Remind me of my coding rules before I start the Folio sprint."))
            .put(run("run:1", words("Read 2 files"),
                act("n1", "read", "read", "notes/coding-rules.md", "38 ln", 500),
                act("n2", "read", "read", "notes/folio.md", "12 ln", 300),
                ms = 800))
            .put(md("m1", para(span("Here are the rules you set for yourself."))))
            .put(md("m2", JSONObject().put("type", "h").put("level", 3).put("spans", JSONArray().put(span("Coding methodology")))))
            .put(li("Minimal code:", " nothing grows without a reason, no complexity for later."))
            .put(li("Fix at the source:", " no workaround unless it's an emergency."))
            .put(li("One paradigm:", " reuse the low-level pieces instead of keeping two in parallel."))
            .put(li("Strict merges:", " no force-push, nothing merges until ", "make check", " and every review comment are green."))
            .put(you("u2", "What's on my plate today?"))
        say(JSONObject().put("t", "rows").put("tab", "t-cos").put("at", 0).put("rows", rows))
        until("the rows never came") { rt.view.rows["t-cos"]?.size == rows.length() }
        draw { Chat(it, rt.view.tab("t-cos")!!) }
        compose.onNodeWithText("Read 2 files${GAP}0.8s${GAP}›").assertExists()
        compose.onNodeWithText("This phone · personal").assertExists()
        compose.onNodeWithText("writing").assertExists()
        shoot("bot")
    }

    /**
     * A step list opens over 180 ms, its height easing while what it holds is clipped; under reduced
     * motion it is whole on the next frame. Returns the shown and whole heights of its last row, 48 ms in.
     */
    private fun opening(): Pair<Float, Float> {
        rateLimiter(JSONArray()
            .put(you("u1", "Check the gateway builds."))
            .put(run("run:1", words("Read ", "`limits.go`", ", ran ", "`go vet ./...`"),
                act("a1", "read", "read", "internal/gateway/limits.go", "64 ln", 120),
                act("a2", "bash", "ran", "go vet ./...", "done", 900),
                ms = 1_020)))
        draw { Chat(it, rt.view.tab("t-rl")!!) }
        compose.mainClock.autoAdvance = false
        compose.onNodeWithContentDescription("open steps").performClick()
        compose.mainClock.advanceTimeBy(48)
        val last = compose.onNodeWithText("go vet ./...").fetchSemanticsNode()
        return last.boundsInRoot.height to last.size.height.toFloat()
    }

    @Test fun stepListEasesOpen() {
        val (shown, whole) = opening()
        assertTrue("the list was whole 48 ms in: $shown of $whole", shown < whole)
        compose.mainClock.advanceTimeBy(400)
        assertTrue(compose.onNodeWithText("go vet ./...").fetchSemanticsNode().let { it.boundsInRoot.height == it.size.height.toFloat() })
    }

    @Test fun stepListCutsOpenUnderReducedMotion() {
        reduced = true
        val (shown, whole) = opening()
        assertTrue("the list still moved 48 ms in: $shown of $whole", whole > 0 && shown == whole)
    }

    /**
     * An opened run whose step under way has taken 6.5 times the median of the finished ones (7.8 s
     * against 1.2 s): its segment has climbed 6 of its 8, the amber dot riding its end.
     */
    private fun overrun(scene: String) {
        rateLimiter(JSONArray()
            .put(you("u1", "Wire the bucket into the gateway and race it with 64 tenants."))
            .put(run("run:3", words("Read 2 files, edited ", "`middleware.go`", ", ran ", "`go vet`"),
                act("d1", "read", "read", "internal/gateway/middleware.go", "212 ln", 400),
                act("d2", "read", "read", "internal/gateway/limits.go", "64 ln", 300),
                act("d3", "edit", "edited", "internal/gateway/middleware.go", "+21 -4", 1_200),
                act("d4", "bash", "ran", "go vet ./internal/gateway", "done", 2_900),
                act("d5", "bash", "ran", "go test -race -count=20 ./internal/gateway", live = true, started = NOW - 7_800),
                open = true, now = "go test -race -count=20 ./internal/gateway")))
        draw { Chat(it, rt.view.tab("t-rl")!!) }
        compose.onNodeWithContentDescription("run timeline", substring = true).assertExists()
        compose.onNodeWithText("internal/gateway/limits.go").assertExists()
        shoot(scene)
    }

    @Test fun conversationOverrun() = overrun("conversation-overrun")

    @Config(qualifiers = WIDE)
    @Test fun conversationOverrunWide() = overrun("conversation-overrun-wide")

    /** A long run opened: its timeline draws the last ten steps after a dashed run-in; the step list folds all but the last eight behind a line. */
    @Test fun conversationLong() {
        val kinds = listOf(listOf("read", "read", "src/auth/refresh.ts", "120 ln"), listOf("edit", "edited", "src/auth/refresh.ts", "+6 -2"), listOf("bash", "ran", "vitest run src/auth", "18 passed"))
        val steps = (0 until 36).map { i -> kinds[i % 3].let { (verb, did, target, result) -> act("l$i", verb, did, target, result, 300L + (i * 37) % 400 + if (verb == "bash") 2_800 else 0) } }
        rateLimiter(JSONArray()
            .put(you("u1", "Make sure OAuth refresh token rotation cancels duplicate concurrent refreshes cleanly."))
            .put(run("run:1", words("Read ", "`refresh.ts`", " 12 times, edited it 12 times, ran tests 12 times"), *steps.toTypedArray(), passed = 18, open = true, ms = 48_200))
            .put(md("m1", para(span("Coalesced in-flight refreshes per account, 18 of 18 tests pass. Parallel tabs no longer invalidate each other's rotated token.")))))
        draw { Chat(it, rt.view.tab("t-rl")!!) }
        compose.onNode(hasScrollToIndexAction()).performScrollToIndex(0)
        compose.waitForIdle()
        compose.onNodeWithContentDescription("run timeline", substring = true).assertExists()
        // The list folds the earlier steps behind one line; a tap shows every one of them.
        compose.onNodeWithText("28 earlier steps").assertExists()
        compose.onAllNodesWithText("vitest run src/auth").assertCountEquals(3)
        shoot("conversation-long")
    }

    /** Every connected account: the conversation's first (its provider's active one, with the tab's own windows), then the others as rows. */
    /** Every account of the Mac, one of them with no window read. */
    private val macAccounts get() = JSONArray()
        .put(account("anthropic", "Anthropic", "a1", "alex@acme.dev", true, "max", window("5h", 58, 18_000_000), window("7d", 23, 604_800_000)))
        .put(account("anthropic", "Anthropic", "a2", "alex@personal.dev", false, "pro", window("5h", 12, 18_000_000), window("7d", 40, 604_800_000)))
        .put(account("openai-codex", "OpenAI Codex", "o1", "alex@acme.dev", false, "pro", window("5h", 67, 18_000_000), window("7d", 31, 604_800_000)))
        .put(account("google", "Google", "g1", "alex@acme.dev", false, "AI Pro", window("24h", 22, 86_400_000)))
        .put(account("google", "Google", "g2", "alex@personal.dev", false, ""))

    @Test fun usage() {
        conversation()
        answer("accounts", macAccounts)
        draw { c -> UsageOverChat(c, rt.view.tab("t-rl")!!) }
        until("the accounts never came") { compose.onAllNodesWithText("Google · AI Pro").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("Anthropic · Max").assertIsDisplayed()
        compose.onNodeWithText("alex@acme.dev · this conversation's provider").assertIsDisplayed()
        compose.onNodeWithText("5 accounts on 3 providers", substring = true).assertIsDisplayed()
        // The conversation's own account is not listed again; no context here.
        compose.onAllNodesWithText("Context belongs", substring = true, useUnmergedTree = true).assertCountEquals(0)
        compose.onAllNodesWithText("Anthropic · Max", useUnmergedTree = true).assertCountEquals(1)
        compose.onAllNodesWithText("% context", substring = true).assertCountEquals(0)
        shoot("usage")
        // The sheet is one pressable node; its rows are found in the unmerged tree.
        compose.onNodeWithText("no limits reported", useUnmergedTree = true).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("67%", useUnmergedTree = true).assertIsDisplayed()
        shoot("usage-accounts")
    }

    /** Usage opens on what was read last, at once, even while its machine does not answer again. */
    @Test fun usageOpensOnTheLastRead() {
        conversation()
        answer("accounts", macAccounts)
        var open by mutableStateOf(true)
        draw { c -> if (open) UsageOverChat(c, rt.view.tab("t-rl")!!) else Chat(c, rt.view.tab("t-rl")!!) }
        until("the accounts never came") { compose.onAllNodesWithText("Google · AI Pro", useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty() }
        open = false
        compose.waitForIdle()
        File(dir, "answer-accounts.json").delete()
        open = true
        compose.waitForIdle()
        compose.onNodeWithText("Google · AI Pro", useUnmergedTree = true).assertExists()
        compose.onNodeWithText("5 accounts on 3 providers", substring = true, useUnmergedTree = true).assertExists()
    }

    /**
     * A conversation on Google by API key (DESIGN.md, "Plan or spend"), beside one on an Anthropic
     * plan: its device spent $4.21 on google this week, $128.40 on openrouter, $31.20 on anthropic
     * and under a cent on groq.
     */
    private fun gemini() {
        val gem = tab("t-gem", "Gateway load test", "me", "This phone", "acme-api").put("model", "google/gemini-4-neon")
            .put("models", JSONArray(listOf("google/gemini-4-neon"))).put("context", 0.18).put("tokens", 36_000).apply { remove("usage") }
        world(JSONArray().put(chief).put(gem))
        val h = home.put("t", "home")
        h.getJSONArray("machines").getJSONObject(0).put("spend", JSONObject().put("since", NOW - 7 * DAY).put("at", NOW - 60_000)
            .put("providers", JSONObject().put("google", 4.213).put("openrouter", 128.4).put("anthropic", 31.2).put("groq", 0.004)))
        say(h)
        val rows = JSONArray().put(you("u1", "Load test the gateway at 64 tenants.")).put(md("m1", para(span("Done: p99 0.21 ms at 64 tenants, no errors over 10 minutes."))))
        say(JSONObject().put("t", "rows").put("tab", "t-gem").put("at", 0).put("rows", rows))
        until("the spend and the rows never came") { rt.view.machine("me")?.spend != null && rt.view.rows["t-gem"]?.size == 2 }
    }

    private val spentOnGoogle = "$4.21 on google this week, on this phone"

    /** On an API key the composer says the week's spend, not another provider's plan. */
    @Test fun spend() {
        gemini()
        draw { Chat(it, rt.view.tab("t-gem")!!) }
        compose.onNodeWithContentDescription(spentOnGoogle).assertIsDisplayed()
        compose.onAllNodesWithText("58%").assertCountEquals(0)
        shoot("spend")
    }

    /** Home's route on the same model: the same spend, never the plan of the conversation that read one last. */
    @Test fun spendHome() {
        gemini()
        draw(fresh.copy(model = "google/gemini-4-neon", models = listOf("google/gemini-4-neon"))) { Home(it) }
        compose.onNodeWithContentDescription(spentOnGoogle).assertIsDisplayed()
        compose.onAllNodesWithText("58%").assertCountEquals(0)
        shoot("spend-home")
    }

    /**
     * Usage shows spend on the account it belongs to, in place of `no limits reported`: the
     * conversation's own in Thin numerals with no orbits, another's as `$128 this week`; only a
     * provider with spend and no account listed gets its own `groq · API key` row. Anthropic has a
     * plan, so its spend shows nowhere; no provider shows twice.
     */
    @Test fun spendUsage() {
        gemini()
        answer("accounts", JSONArray()
            .put(account("google", "Google", "g1", "alex@acme.dev", true, ""))
            .put(account("anthropic", "Anthropic", "a1", "alex@acme.dev", true, "max", window("5h", 58, 18_000_000), window("7d", 23, 604_800_000)))
            .put(account("openrouter", "OpenRouter", "r1", "keys@acme.dev", true, ""))
            .put(account("openai-codex", "OpenAI Codex", "o1", "alex@acme.dev", true, "pro", window("5h", 67, 18_000_000))))
        draw { c -> UsageOverChat(c, rt.view.tab("t-gem")!!) }
        // Accounts listings outlive a test (Usage opens on what was read last): wait for this one's own.
        until("the accounts never came") { compose.onAllNodesWithText("keys@acme.dev", useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty() }
        // The sheet's numeral, and the composer's under the sheet.
        compose.onAllNodesWithText("$4.21", useUnmergedTree = true).assertCountEquals(2)
        compose.onNodeWithText("spent on google this week, on this phone", useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithText("$128 this week", useUnmergedTree = true).assertExists()
        compose.onNodeWithText("groq · API key", useUnmergedTree = true).assertExists()
        compose.onNodeWithText("<$0.01 this week", useUnmergedTree = true).assertExists()
        listOf("google", "openrouter", "anthropic").forEach { compose.onAllNodesWithText("$it · API key", useUnmergedTree = true).assertCountEquals(0) }
        compose.onAllNodesWithText("no limits reported", useUnmergedTree = true).assertCountEquals(0)
        shoot("spend-usage")
        compose.onNodeWithText("groq · API key", useUnmergedTree = true).performScrollTo()
        shoot("spend-usage-accounts")
    }

    /** Keeps a picture of what shows in the light theme only, as [scene].png. */
    private fun shootLight(scene: String) {
        dark = false
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(1_000)
        compose.waitForIdle()
        System.getenv("ORB_SCREENS_PNG")?.let { at -> File(at, "$scene.png").outputStream().use { out -> compose.onRoot().captureToImage().asAndroidBitmap().compress(Bitmap.CompressFormat.PNG, 100, out) } }
    }

    /** Every screen at one size, light, as sweep-<size>-<screen>.png, to check nothing is cut or overflows. */
    private fun sweep(size: String) {
        dark = false
        settingsWorld()
        file("/Users/dev/acme-api/internal/ratelimit/bucket.go", GO)
        say(JSONObject().put("t", "state").put("self", "me").put("up", true).put("summary", "3 devices").put("tabs", JSONArray().apply {
            for (i in 0 until tabs.length()) put(tabs.getJSONObject(i).let { t ->
                if (t.getString("id") != "t-pay") t else t.put("processes", JSONArray()
                    .put(proc("t1", "tool", "running", "go test -race ./internal/payments", NOW - 30_000))
                    .put(proc("j1", "job", "job", "pprof capture on prod-eu-1", NOW - 160_000, detail = "38 of 60 s")))
                    .put("queued", JSONArray().put(JSONObject().put("text", "Compare with yesterday's profile too.")))
            })
        }))
        until("the processes never came") { rt.view.tab("t-pay")?.processes?.isNotEmpty() == true }
        say(JSONObject().put("t", "rows").put("tab", "t-pay").put("at", 0).put("rows", rollout))
        until("the rows never came") { rt.view.rows["t-pay"]?.isNotEmpty() == true }
        var page by mutableStateOf<@Composable ColumnScope.(Ctx) -> Unit>({ Home(it) })
        // As the app holds its screens: at a reading width, centred; sheets and the takeover cover it all.
        var capped by mutableStateOf(true)
        var side by mutableStateOf(false)
        draw(fresh) { c -> Column(Modifier.fillMaxSize().background(if (side) p.side else p.panel).then(if (capped) Modifier.wrapContentWidth().widthIn(max = ReadingWidth) else Modifier)) { page(c) } }
        fun shot(name: String, show: @Composable ColumnScope.(Ctx) -> Unit, cap: Boolean = true, ready: () -> Boolean = { true }) {
            capped = cap
            side = name == "home"
            page = show
            compose.waitForIdle()
            until("$name never showed") { ready() }
            shootLight("sweep-$size-$name")
        }
        fun has(text: String) = compose.onAllNodesWithText(text, substring = true, useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()
        shot("home", { Home(it) })
        shot("search", { Search(it, {}, Modifier.fillMaxSize(), page = true) })
        shot("new", { c -> c.nav.target = "mac" to "/Users/dev/acme-api"; NewScreen(c) })
        shot("overview", { c -> Overview(c) {} })
        shot("conversation", { c -> Chat(c, rt.view.tab("t-pay")!!) })
        shot("usage", { c -> UsageOverChat(c, rt.view.tab("t-pay")!!) }, cap = false) { has("ops@acme.dev") }
        shot("model", { c -> ModelOverChat(c, rt.view.tab("t-pay")!!) }, cap = false) { has("filter") }
        shot("settings", { SettingsScreen(it) }) { has("Shortcuts") }
        shot("providers", { ProvidersScreen(it, "me") }) { has("ops@acme.dev") }
        shot("mitosis", { MitosisScreen(it) }) { has("MacBook Pro") }
        shot("question", { Interrupt(Ask("q", "questions", QUESTION, "", CHOICES, true), "MacBook Pro · Postgres index migration") {} }, cap = false)
        shot("file", { FileScreen(it, "mac", "/Users/dev/acme-api/internal/ratelimit/bucket.go") }) { has("tryConsume") }
    }

    @Config(qualifiers = "w360dp-h780dp-xxhdpi")
    @Test fun sweep360() = sweep("360")

    @Config(qualifiers = "w390dp-h844dp-xxhdpi")
    @Test fun sweep390() = sweep("390")

    @Config(qualifiers = "w430dp-h932dp-xxhdpi")
    @Test fun sweep430() = sweep("430")

    @Config(qualifiers = WIDE)
    @Test fun sweepTablet() = sweep("1280")

    /** A text file on the Mac, as `fs.read` answers it. */
    private fun file(path: String, content: String) = picture.writeText(JSONObject().put("path", path).put("name", path.substringAfterLast('/'))
        .put("size", content.length).put("mod_time", NOW - 600_000).put("binary", false).put("mime", "text/plain").put("content", content).toString())

    private val editor get() = compose.onNodeWithContentDescription("file editor")

    /** `+ new` in a folder of the Mac: the editor at once, named from its first line; ⏎ carried the list on. */
    @Test fun filesNew() {
        world()
        draw { NewFileScreen(it, "mac", "/Users/dev/acme-api/notes") }
        editor.assertIsFocused()
        editor.performTextInput("# Rate limiter notes\n\nWhat the bucket has to hold with 64 tenants on one gateway.\n\n- p99 under 0.5 ms")
        editor.performTextInput("\n")
        editor.performTextInput("no mutex on the hot path")
        editor.performTextInput("\n")
        compose.waitForIdle()
        val typed = "# Rate limiter notes\n\nWhat the bucket has to hold with 64 tenants on one gateway.\n\n- p99 under 0.5 ms\n- no mutex on the hot path\n- "
        editor.assert(SemanticsMatcher.expectValue(SemanticsProperties.InputText, AnnotatedString(typed)))
        compose.onNodeWithText("rate-limiter-notes.md").assertIsDisplayed()
        compose.onNodeWithContentDescription("done").assertIsDisplayed()
        compose.onAllNodesWithText("saved").assertCountEquals(0)
        shoot("files-new")
    }

    /** A Markdown file being written: headings at their sizes, code in Term Curly, a ticked task, the keys over the keyboard. */
    @Test fun filesEditMarkdown() {
        world()
        file("/Users/dev/acme-api/notes/rate-limiter.md", MARKDOWN)
        draw { FileScreen(it, "mac", "/Users/dev/acme-api/notes/rate-limiter.md") }
        until("the file never opened") { compose.onAllNodesWithText("saved").fetchSemanticsNodes().isNotEmpty() }
        editor.performSemanticsAction(SemanticsActions.RequestFocus)
        compose.waitForIdle()
        compose.onNodeWithContentDescription("done").assertIsDisplayed()
        shoot("files-edit-markdown")
    }

    /** Code: Term Curly 13 with its line numbers, a long line wrapping under its own number. */
    @Test fun filesEditCode() {
        world()
        file("/Users/dev/acme-api/internal/ratelimit/bucket.go", GO)
        draw { FileScreen(it, "mac", "/Users/dev/acme-api/internal/ratelimit/bucket.go") }
        until("the file never opened") { compose.onAllNodesWithText("saved").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("bucket.go").assertIsDisplayed()
        shoot("files-edit-code")
    }

    /** The file changed on the Mac since it was opened: the edit is kept, nothing is overwritten, the header asks. */
    @Test fun filesConflict() {
        world()
        file("/Users/dev/acme-api/notes/rate-limiter.md", MARKDOWN)
        draw { FileScreen(it, "mac", "/Users/dev/acme-api/notes/rate-limiter.md") }
        until("the file never opened") { compose.onAllNodesWithText("saved").fetchSemanticsNodes().isNotEmpty() }
        editor.performTextInputSelection(androidx.compose.ui.text.TextRange(MARKDOWN.indexOf("low half.") + "low half.".length))
        editor.performTextInput(" Refill lazily, on the next read.")
        compose.onNodeWithText("saving").assertIsDisplayed()
        nav.onSave!!.invoke()
        until("the conflict never showed") { compose.onAllNodesWithText("keep mine").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("changed on MacBook Pro: ").assertIsDisplayed()
        compose.onAllNodesWithText("saved").assertCountEquals(0)
        editor.performSemanticsAction(SemanticsActions.RequestFocus)
        shoot("files-conflict")
    }

    private companion object {
        /** 2026-12-20 14:10 UTC. */
        const val NOW = 1_797_775_800_000L
        const val DAY = 86_400_000L
        /** A tablet in landscape, past the 760 where the wide layout starts. */
        const val WIDE = "w1280dp-h800dp-xhdpi"
        const val QUESTION = "Run the migration on staging now?\nCREATE INDEX CONCURRENTLY invoices_paid_idx ON invoices (paid_at) WHERE status = 'paid'; about 4.2M rows, no table lock."
        val CHOICES = listOf("Run it on staging", "Show me the plan first", "Not now")
        val MODELS = listOf("anthropic/claude-opus-5-5", "anthropic/claude-sonnet-5", "anthropic/claude-haiku-5", "openai-codex/gpt-5.5", "openai-codex/gpt-5.5-mini", "google/gemini-3-pro")
        val CODE = """
            func (b *Bucket) tryConsume(now, n int64) bool {
                for {
                    cur := b.state.Load()
                    next, ok := refill(cur, now, n, b.cap)
                    if !ok { return false }
                    if b.state.CompareAndSwap(cur, next) { return true }
                }
            }
        """.trimIndent()
        val MARKDOWN = """
            # Rate limiter notes

            One token bucket per tenant, packed into a single `atomic.Uint64`: tokens in the high half, the last refill in the low half.

            ## Before it ships

            - [x] p99 under 0.5 ms with 64 goroutines
            - [x] zero allocations per call
            - [ ] wire it into the gateway middleware
            - [ ] benchmark with **64 tenants**

            Benchmarked on the M3: 4.82 ms before, 0.19 ms after.

            ```
            go test -bench . -benchmem ./internal/ratelimit
            ```
        """.trimIndent()
        val GO = """
            package ratelimit

            import (
            	"sync/atomic"
            	"time"
            )

            // Bucket holds tokens and the last refill in one word, so tryConsume never takes a lock.
            type Bucket struct {
            	state atomic.Uint64
            	cap   int64
            	rate  int64 // tokens per second
            }

            func (b *Bucket) tryConsume(now, n int64) bool {
            	for {
            		cur := b.state.Load()
            		next, ok := refill(cur, now, n, b.cap)
            		if !ok {
            			return false
            		}
            		if b.state.CompareAndSwap(cur, next) {
            			return true
            		}
            	}
            }

            func (b *Bucket) Allow() bool { return b.tryConsume(time.Now().UnixNano(), 1) }
        """.trimIndent()
    }
}

/** A conversation with the model selector up over it, as its model chip opens it. */
@Composable
private fun ModelOverChat(c: Ctx, t: Tab) = Box(Modifier.fillMaxSize()) {
    Column(Modifier.fillMaxSize()) { Chat(c, t) }
    AnimatedVisibility(true) { ModelSheet(t, c) {} }
}

/** A conversation with Usage open over it, as the composer's instruments open it. */
@Composable
private fun UsageOverChat(c: Ctx, t: Tab) = Box(Modifier.fillMaxSize()) {
    Column(Modifier.fillMaxSize()) { Chat(c, t) }
    AnimatedVisibility(true) { UsageSheet(t, c) {} }
}
