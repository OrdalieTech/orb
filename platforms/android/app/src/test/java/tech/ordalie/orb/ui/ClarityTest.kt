package tech.ordalie.orb.ui

import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import tech.ordalie.orb.core.Queued
import tech.ordalie.orb.core.Tab
import tech.ordalie.orb.core.parseTab

/** What the dock says while a turn runs: the pill in the present, waiting, the process list over time, the new message chip. */
class ClarityTest {
    private fun tool(id: String, verb: String, target: String, started: Long) = LiveProcess(id, "tool", verb, target, state = "running", started = started)
    private fun job(id: String, title: String, started: Long, state: String = "running") = LiveProcess(id, "job", "job", title, state = state, started = started)

    @Test fun thePillNamesTheNewestToolInThePresentAndCountsTheRest() {
        val procs = listOf(tool("a", "running", "go test ./...", 1_000), tool("b", "editing", "sidebar.go", 3_000), tool("c", "reading", "view.go", 2_000))
        val step = pillStep(Tab(busy = true), procs)
        assertEquals("editing sidebar.go", step.text)
        assertEquals(2, step.more)
        assertEquals("b", step.named)
        // Unknown start times: the last listed is the newest.
        assertEquals("reading view.go", pillStep(Tab(busy = true), procs.map { it.copy(started = 0) }).text)
    }

    @Test fun withNoToolItThinksOrWritesAndNeverCountsVerbs() {
        val jobs = listOf(job("j1", "go test -race ./...", 1_000), job("j2", "npm run build", 2_000))
        assertEquals(PillStep("thinking", 2, null, 0), pillStep(Tab(busy = true), jobs))
        assertEquals("writing", pillStep(Tab(busy = true, streaming = true), jobs).text)
        // An older Orb that sends no processes: its own step.
        assertEquals("go test ./internal/gateway", pillStep(Tab(busy = true), emptyList(), "go test ./internal/gateway").text)
        // Finished ones never count.
        assertEquals(0, pillStep(Tab(busy = true), listOf(job("j3", "lint", 1_000, state = "completed"))).more)
        assertTrue(listOpensItself(jobs))
        assertFalse(listOpensItself(listOf(tool("a", "running", "make", 1))))
    }

    @Test fun waitingNamesTheNewestBackgroundTask() {
        val step = waitStep(listOf(job("j1", "go test -race ./...", 1_000), job("j2", "npm run build", 5_000), tool("t", "reading", "x", 9_000)))
        assertEquals("waiting on npm run build", step.text)
        assertEquals(1, step.more)
        assertEquals(5_000L, step.started)
        assertEquals("waiting on background work", waitStep(emptyList()).text)
    }

    @Test fun aFinishedProcessLingersAsDoneThenLeavesForGood() {
        val l = Lingering(keep = 2_000)
        val a = job("a", "go test", 0)
        val b = job("b", "build", 0)
        assertEquals(listOf("a", "b"), l.update(listOf(a, b), 0).map { it.id })
        // a leaves the view's list: it stays, done, newest last kept.
        val after = l.update(listOf(b), 500)
        assertEquals(listOf("a", "b"), after.map { it.id })
        assertEquals("completed", after.first().state)
        assertEquals(listOf("b"), l.update(listOf(b), 2_500).map { it.id })
        // One the view keeps listing as completed shows for a moment, then never again.
        val done = b.copy(state = "completed")
        assertEquals("completed", l.update(listOf(done), 3_000).single().state)
        assertTrue(l.update(listOf(done), 5_000).isEmpty())
        assertTrue(l.update(listOf(done), 9_000).isEmpty())
        // A new one goes last.
        assertEquals(listOf("c"), l.update(listOf(done, job("c", "lint", 0)), 9_500).map { it.id })
    }

    @Test fun theChipLeadsToTheFirstUnseenMessageAndCountsTheRest() {
        val one = (null as NewMessages?).plus("t1")
        assertEquals(NewMessages("t1", 1), one)
        assertEquals(NewMessages("t1", 2), one.plus("t2"))
        assertEquals("↓ New message", chipWords(1))
        assertEquals("↓ 2 new messages", chipWords(2))
    }

    @Test fun theViewSaysWhatWaitsAndWhenEachProcessStarted() {
        val tab = parseTab(JSONObject().put("id", "t").put("busy", true).put("waiting", true)
            .put("processes", JSONArray().put(JSONObject().put("id", "p").put("kind", "tool").put("verb", "running").put("target", "go test ./...").put("state", "running").put("started", 1_797_775_790_000L)))
            .put("queued", JSONArray().put(JSONObject().put("text", "and bench it")).put(JSONObject().put("text", "use 64 tenants").put("steer", true))))
        assertTrue(tab.waiting)
        assertEquals(1_797_775_790_000L, tab.processes.single().started)
        assertEquals(listOf(Queued("and bench it", false), Queued("use 64 tenants", true)), tab.queued)
        assertFalse(parseTab(JSONObject().put("id", "u")).waiting)
        assertNull(parseTab(JSONObject().put("id", "u")).queued.firstOrNull())
    }
}
