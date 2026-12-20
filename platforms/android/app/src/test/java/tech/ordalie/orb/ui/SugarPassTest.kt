package tech.ordalie.orb.ui

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.style.TextDecoration
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.annotation.Config
import tech.ordalie.orb.core.ExchangeChild
import tech.ordalie.orb.core.LiveProc
import tech.ordalie.orb.core.Reply
import tech.ordalie.orb.core.Span
import tech.ordalie.orb.core.Tab
import tech.ordalie.orb.core.parseFsFind
import tech.ordalie.orb.core.parseRow
import tech.ordalie.orb.core.parseTab

@RunWith(AndroidJUnit4::class)
@Config(sdk = [35])
class SugarPassTest {

    @Test
    fun detectFilePathRecognizesRealPathsAndRejectsNonPaths() {
        assertEquals("platforms/desktop/chat.go", detectFilePath("platforms/desktop/chat.go"))
        assertEquals("notes/todo.md", detectFilePath("notes/todo.md"))
        assertEquals("foo.kt", detectFilePath("foo.kt:42"))
        assertEquals("foo.kt", detectFilePath("foo.kt:42:10"))
        assertEquals("/abs/path/file.txt", detectFilePath("/abs/path/file.txt"))
        assertEquals("~/notes/plan.md", detectFilePath("~/notes/plan.md"))
        assertEquals("./local.json", detectFilePath("./local.json"))

        assertNull(detectFilePath("https://example.com/a/b.go"))
        assertNull(detectFilePath("http://localhost:8080/test"))
        assertNull(detectFilePath("mailto:test@example.com"))
        assertNull(detectFilePath("justAWord"))
        assertNull(detectFilePath("--verbose"))
        assertNull(detectFilePath("v1.2.3"))
        assertNull(detectFilePath("has spaces/file.kt"))
        assertNull(detectFilePath(""))
    }

    @Test
    fun numericColumnsMarkColumnsWhoseBodyCellsAllReadAsQuantities() {
        fun table(vararg rows: List<String>) = rows.map { r -> r.map { t -> if (t.isEmpty()) emptyList() else listOf(Span(t, bold = false, italic = false, code = false, strike = false, href = "")) } }
        assertEquals(listOf(false, true, true), numericColumns(table(
            listOf("", "before", "after"),
            listOf("p99, 64 goroutines", "4.82 ms", "0.19 ms"),
            listOf("throughput", "2.1M ops/s", "26.4M ops/s"),
            listOf("allocations per op", "2", "0"),
        )))
        assertEquals(listOf(false, true, true, true, true), numericColumns(table(
            listOf("metric", "share", "speedup", "cost", "delta"),
            listOf("a", "42%", "12.5x", "\$1,024.50", "-0.5"),
            listOf("b", "\u2014", "3\u00d7", "\$3", "+18"),
        )))
        assertEquals(listOf(false, false, false, false, false), numericColumns(table(
            listOf("name", "version", "date", "time", "note"),
            listOf("orb", "v1.2.3", "2025-04-12", "12:40", "4.82 ms then 0.19 ms"),
            listOf("pi", "1.8", "2025-04-13", "09:10", "fast"),
        )))
        assertEquals(listOf(false, false), numericColumns(table(listOf("only", "a header"))))
        assertEquals(emptyList<Boolean>(), numericColumns(emptyList()))
    }

    @Test
    fun markdownSpansAttachClickableFileLinks() {
        val clicked = mutableListOf<String>()
        val rendered = spans(
            spans = listOf(
                Span("See ", bold = false, italic = false, code = false, strike = false, href = ""),
                Span("platforms/android/App.kt:12", bold = false, italic = false, code = true, strike = false, href = ""),
                Span(" and ", bold = false, italic = false, code = false, strike = false, href = ""),
                Span("notAFile", bold = false, italic = false, code = true, strike = false, href = ""),
            ),
            code = Color.Gray,
            codeBg = Color.LightGray,
            onFile = { clicked += it },
        )
        val links = rendered.getLinkAnnotations(0, rendered.length)
        assertEquals(1, links.size)
        val link = links[0].item as LinkAnnotation.Clickable
        link.linkInteractionListener?.onClick(link)
        assertEquals(listOf("platforms/android/App.kt"), clicked)
    }

    @Test
    fun promptTokensStyleLiveMarkdown() {
        val recessed = Color(0xFFEEEEEE)
        val meta = Color(0xFF777777)
        val tokens = Tokens(fg = Color.Black, bg = Color.White, meta = meta, recessed = recessed)
        val input = "# Heading\n> quote line\n**bold** *italic* ~~strike~~ `code`"
        val out = tokens.filter(AnnotatedString(input)).text

        val styles = out.spanStyles
        assertTrue("expected bold span for heading", styles.any { it.start == 0 && it.end == 9 && it.item.fontWeight == Strong })
        assertTrue("expected italic+meta span for quote", styles.any { it.start == 10 && it.end == 22 && it.item.fontStyle == FontStyle.Italic && it.item.color == meta })
        assertTrue("expected bold span for **bold**", styles.any { it.item.fontWeight == Strong && out.substring(it.start, it.end) == "**bold**" })
        assertTrue("expected italic span for *italic*", styles.any { it.item.fontStyle == FontStyle.Italic && out.substring(it.start, it.end) == "*italic*" })
        assertTrue("expected strike span for ~~strike~~", styles.any { it.item.textDecoration == TextDecoration.LineThrough && out.substring(it.start, it.end) == "~~strike~~" })
        assertTrue("expected recessed bg for `code`", styles.any { it.item.background == recessed && out.substring(it.start, it.end) == "`code`" })
    }

    @Test
    fun parseFsFindParsesMatches() {
        val json = JSONObject()
            .put("root", "/work")
            .put(
                "matches",
                JSONArray()
                    .put(
                        JSONObject()
                            .put("path", "/work/src/Main.kt")
                            .put("rel", "src/Main.kt")
                            .put("name", "Main.kt")
                            .put("dir", false)
                            .put("size", 1024L)
                            .put("mod_time", 1700000000L),
                    )
                    .put(
                        JSONObject()
                            .put("path", "/work/src")
                            .put("rel", "src")
                            .put("name", "src")
                            .put("dir", true)
                            .put("size", 0L)
                            .put("mod_time", 1700000001L),
                    ),
            )
        val matches = parseFsFind(Reply(json, null))
        assertEquals(2, matches.size)
        assertEquals("/work/src/Main.kt", matches[0].path)
        assertEquals("src/Main.kt", matches[0].rel)
        assertEquals("Main.kt", matches[0].name)
        assertFalse(matches[0].dir)
        assertEquals(1024L, matches[0].size)
        assertEquals(1700000000L, matches[0].modTime)
        assertTrue(matches[1].dir)
    }

    @Test
    fun cleanCodeCopyTrimsBlankLinesWithoutBackticks() {
        val raw = "\n\n  val x = 1\n  val y = 2\n\n"
        assertEquals("val x = 1\n  val y = 2", cleanCodeCopy(raw))
        assertFalse(cleanCodeCopy(raw).contains("```"))
    }

    @Test
    fun releaseShouldRemindSnoozesAndResetsOnNewerRelease() {
        val now = 1_700_000_000_000L
        assertTrue(tech.ordalie.orb.core.Release.shouldRemind("0.31.1", "0.31.0", "", 0L, now))
        assertFalse(tech.ordalie.orb.core.Release.shouldRemind("0.31.1", "0.31.1", "", 0L, now))
        assertFalse(
            tech.ordalie.orb.core.Release.shouldRemind(
                "0.31.1",
                "0.31.0",
                "0.31.1",
                now + tech.ordalie.orb.core.Release.SNOOZE_MS,
                now + 1000L,
            ),
        )
        assertTrue(
            tech.ordalie.orb.core.Release.shouldRemind(
                "0.31.2",
                "0.31.0",
                "0.31.1",
                now + tech.ordalie.orb.core.Release.SNOOZE_MS,
                now + 1000L,
            ),
        )
        assertTrue(
            tech.ordalie.orb.core.Release.shouldRemind(
                "0.31.1",
                "0.31.0",
                "0.31.1",
                now + tech.ordalie.orb.core.Release.SNOOZE_MS,
                now + tech.ordalie.orb.core.Release.SNOOZE_MS + 1L,
            ),
        )
        assertEquals("0.31.2", tech.ordalie.orb.core.Release.newest("0.31.1", "0.31.2"))
    }

    @Test
    fun parseTabAndCollectTabActivityDecomposeParallelProcesses() {
        val json = JSONObject()
            .put("id", "tab-1")
            .put("title", "parallel work")
            .put("busy", true)
            .put(
                "processes",
                JSONArray()
                    .put(
                        JSONObject()
                            .put("id", "p1")
                            .put("kind", "scout")
                            .put("verb", "scout")
                            .put("target", "inspect Ghostty")
                            .put("detail", "reading src/terminal.zig")
                            .put("state", "running"),
                    )
                    .put(
                        JSONObject()
                            .put("id", "p2")
                            .put("kind", "scout")
                            .put("verb", "scout")
                            .put("target", "check Kitty protocol")
                            .put("detail", "searching kitty_graphics")
                            .put("state", "running"),
                    )
                    .put(
                        JSONObject()
                            .put("id", "p3")
                            .put("kind", "job")
                            .put("verb", "job")
                            .put("target", "go test ./...")
                            .put("detail", "running mitosis/view")
                            .put("state", "running"),
                    ),
            )

        val tab = parseTab(json)
        assertEquals(3, tab.processes.size)
        assertEquals(
            LiveProc("p1", "scout", "scout", "inspect Ghostty", "reading src/terminal.zig", "running"),
            tab.processes[0],
        )

        val snap = collectTabActivity(tab, emptyList())
        assertFalse(snap.isEmpty)
        assertEquals(3, snap.processes.size)
        assertEquals("scout", snap.processes[0].verb)
        assertEquals("inspect Ghostty", snap.processes[0].target)
        assertEquals("reading src/terminal.zig", snap.processes[0].detail)
        assertEquals("scout", snap.processes[1].verb)
        assertEquals("check Kitty protocol", snap.processes[1].target)
        assertEquals("job", snap.processes[2].verb)
        assertEquals("go test ./...", snap.processes[2].target)
        assertEquals("2 scouts · 1 job", snap.summary)
        assertFalse(snap.summary.contains("scout, scout"))

        val single = collectTabActivity(
            Tab(id = "tab-2", processes = listOf(tab.processes[0])),
            emptyList(),
        )
        assertEquals(1, single.processes.size)
        assertEquals("scout · inspect Ghostty", single.summary)
    }

    @Test
    fun bottomPullOverviewRequiresStartingAtBottomAndRespectsDeadzoneAndHysteresis() {
        val st = BottomPullOverviewState(deadzonePx = 28f, commitPx = 128f)

        // 1. Scrolling down a list and slamming into the bottom in the same swipe must NEVER arm.
        st.resetGesture()
        assertFalse(st.onPostScroll(consumedY = -60f, availableY = 0f, isUserInput = true, enabled = true))
        assertFalse(st.onPostScroll(consumedY = 0f, availableY = -200f, isUserInput = true, enabled = true))
        assertEquals(0f, st.dampedProgress(), 0.001f)
        assertFalse(st.armed)
        assertFalse(st.onRelease())

        // 2. Momentum fling (non-UserInput) at bottom must NEVER arm.
        st.resetGesture()
        assertFalse(st.onPostScroll(consumedY = 0f, availableY = -220f, isUserInput = false, enabled = true))
        assertEquals(0f, st.dampedProgress(), 0.001f)
        assertFalse(st.armed)

        // 3. Deliberate pull starting at bottom: deadzone stays 0, then shrinks, then arms with detent.
        st.resetGesture()
        assertFalse(st.onPostScroll(consumedY = 0f, availableY = -20f, isUserInput = true, enabled = true))
        assertEquals(0f, st.dampedProgress(), 0.001f)
        assertFalse(st.armed)

        assertFalse(st.onPostScroll(consumedY = 0f, availableY = -60f, isUserInput = true, enabled = true))
        assertTrue(st.dampedProgress() > 0.3f)
        assertFalse(st.armed)

        // Crossing 128px triggers the haptic detent exactly once.
        assertTrue(st.onPostScroll(consumedY = 0f, availableY = -60f, isUserInput = true, enabled = true))
        assertTrue(st.armed)
        assertFalse(st.onPostScroll(consumedY = 0f, availableY = -20f, isUserInput = true, enabled = true))

        // Pulling back down past hysteresis disarms cleanly so user can cancel.
        val unwound = st.onPreScroll(availableY = 60f, isUserInput = true)
        assertEquals(60f, unwound, 0.001f)
        assertFalse(st.armed)
        assertFalse(st.onRelease())

        // Fresh pull past threshold commits cleanly on release.
        st.resetGesture()
        assertTrue(st.onPostScroll(consumedY = 0f, availableY = -140f, isUserInput = true, enabled = true))
        assertTrue(st.onRelease())
        assertEquals(0f, st.rawPullPx, 0.001f)
    }

    @Test
    fun parseRowAndCollectTabActivityDecomposeStackedPeerChildrenWithStates() {
        val rowJson = JSONObject()
            .put("k", "peer-1")
            .put("kind", "peer")
            .put("live", true)
            .put(
                "exchange",
                JSONObject()
                    .put("dir", "out")
                    .put("scope", "subagent")
                    .put("who", "3 subagents")
                    .put("status", "1 running")
                    .put("live", true)
                    .put("failed", false)
                    .put(
                        "children",
                        JSONArray()
                            .put(
                                JSONObject()
                                    .put("agent", "scout")
                                    .put("prompt", "inspect Android LiveActivity")
                                    .put("step", "done reading LiveActivity.kt")
                                    .put("state", "completed")
                                    .put("error", false),
                            )
                            .put(
                                JSONObject()
                                    .put("agent", "worker")
                                    .put("prompt", "update Chat.kt peer card")
                                    .put("step", "editing PeerExchangeView")
                                    .put("state", "running")
                                    .put("error", false),
                            )
                            .put(
                                JSONObject()
                                    .put("agent", "worker")
                                    .put("prompt", "verify gradle build")
                                    .put("step", "ANDROID_HOME missing")
                                    .put("state", "failed")
                                    .put("error", true),
                            ),
                    ),
            )

        val row = parseRow(rowJson)
        val ex = requireNotNull(row.exchange)
        assertEquals(3, ex.children.size)
        assertEquals(
            ExchangeChild("scout", "inspect Android LiveActivity", "done reading LiveActivity.kt", "completed", false),
            ex.children[0],
        )
        assertEquals(
            ExchangeChild("worker", "update Chat.kt peer card", "editing PeerExchangeView", "running", false),
            ex.children[1],
        )
        assertEquals(
            ExchangeChild("worker", "verify gradle build", "ANDROID_HOME missing", "failed", true),
            ex.children[2],
        )

        val snap = collectTabActivity(Tab(id = "tab-stacked", busy = true), listOf(row))
        assertFalse(snap.isEmpty)
        assertEquals(3, snap.processes.size)
        assertEquals("scout", snap.processes[0].verb)
        assertEquals("inspect Android LiveActivity", snap.processes[0].target)
        assertEquals("done reading LiveActivity.kt", snap.processes[0].detail)
        assertEquals("completed", snap.processes[0].state)

        assertEquals("worker", snap.processes[1].verb)
        assertEquals("update Chat.kt peer card", snap.processes[1].target)
        assertEquals("editing PeerExchangeView", snap.processes[1].detail)
        assertEquals("running", snap.processes[1].state)

        assertEquals("worker", snap.processes[2].verb)
        assertEquals("verify gradle build", snap.processes[2].target)
        assertEquals("ANDROID_HOME missing", snap.processes[2].detail)
        assertEquals("failed", snap.processes[2].state)

        assertEquals("1 scout · 2 workers", snap.summary)
    }
}
