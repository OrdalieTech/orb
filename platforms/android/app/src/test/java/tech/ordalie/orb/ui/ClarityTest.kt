package tech.ordalie.orb.ui

import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import tech.ordalie.orb.core.Queued
import tech.ordalie.orb.core.LiveProc
import tech.ordalie.orb.core.Tab
import tech.ordalie.orb.core.parseRow
import tech.ordalie.orb.core.parseTab

/** What the live line says while a turn runs: the step in the present, waiting, and which work line it continues. */
class ClarityTest {
    private fun tool(id: String, verb: String, target: String, started: Long) = LiveProcess(id, "tool", verb, target, state = "running", started = started)
    private fun job(id: String, title: String, started: Long, state: String = "running") = LiveProcess(id, "job", "job", title, state = state, started = started)

    private fun row(key: String, kind: String) = parseRow(JSONObject().put("k", key).put("kind", kind))

    @Test fun theNewestToolIsTheStepInThePresentAndTheRestRunsBesideIt() {
        val procs = listOf(tool("a", "running", "go test ./...", 1_000), tool("b", "editing", "sidebar.go", 3_000), tool("c", "reading", "view.go", 2_000))
        val step = liveStep(Tab(busy = true), procs)
        assertEquals("editing sidebar.go", step.text)
        assertEquals("b", step.tool?.id)
        // Unknown start times: the last listed is the newest.
        assertEquals("reading view.go", liveStep(Tab(busy = true), procs.map { it.copy(started = 0) }).text)
    }

    @Test fun withNoToolItThinksOrWrites() {
        val jobs = listOf(job("j1", "go test -race ./...", 1_000), job("j2", "npm run build", 2_000))
        assertEquals(LiveStep("thinking"), liveStep(Tab(busy = true), jobs))
        assertEquals("writing", liveStep(Tab(busy = true, streaming = true), jobs).text)
    }

    @Test fun waitingNamesTheNewestBackgroundTask() {
        val step = liveStep(Tab(waiting = true), listOf(job("j1", "go test -race ./...", 1_000), job("j2", "npm run build", 5_000), tool("t", "reading", "x", 9_000)))
        assertEquals(LiveStep("waiting on npm run build", 5_000), step)
        assertEquals("waiting on background work", liveStep(Tab(waiting = true), emptyList()).text)
    }

    @Test fun theLiveLineContinuesTheLastWorkLineUntilSomethingFollowsIt() {
        val busy = Tab(busy = true)
        val run = row("run:1", "run")
        assertNull(liveOf(Tab(), listOf(run)))
        assertEquals("run:1", liveOf(busy, listOf(row("u", "you"), run))!!.group)
        assertNull(liveOf(busy, listOf(run, row("m", "md")))!!.group)
        assertNull(liveOf(Tab(busy = true, waiting = true), listOf(run))!!.group)
        assertNull(liveOf(busy, emptyList())!!.group)
        // A live subagent is a row of the list, so its exchange does not end the group.
        val sub = parseRow(JSONObject().put("k", "x").put("kind", "peer").put("exchange", JSONObject().put("dir", "out").put("scope", "subagent").put("who", "scout").put("live", true)))
        val live = liveOf(busy, listOf(run, sub))!!
        assertEquals("run:1", live.group)
        assertEquals(listOf("scout"), live.beside.map { it.verb })
    }

    @Test fun theLiveListLeavesOutWhatAnEarlierRunStarted() {
        fun proc(id: String, started: Long, state: String) = LiveProc(id = id, kind = "job", verb = "job", target = id, detail = "", state = state, started = started)
        val jobs = listOf(proc("live", 6_000, "running"), proc("ended", 5_000, "completed"), proc("old", 1_000, "completed"))
        assertEquals(listOf("ended", "live"), liveOf(Tab(busy = true, since = 4_000, processes = jobs), emptyList())!!.beside.map { it.id })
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
