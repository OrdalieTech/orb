package tech.ordalie.orb.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The run timeline draws at most its last 10 steps; a longer run arrives from the left as a dashed run-in. */
class TimelineTest {
    private val verbs = listOf("read", "edited", "ran")

    /** [n] finished steps, neighbours never doing the same thing, so none merge; [live] makes the last one run. */
    private fun steps(n: Int, live: Boolean = false) = List(n) { i -> Segment(verbs[i % 3], 1_000L + i * 10, live && i == n - 1) }

    /** Every label 20 wide over 1,000: room for all, so the layout shows exactly what it keeps. */
    private fun lay(raw: List<Segment>) = layTimeline(raw, x0 = 4f, end = 1_004f, lead = 28f) { 20f }

    @Test fun tenStepsOrFewerDrawAsBefore() {
        for (n in listOf(1, 9, 10)) {
            val l = lay(steps(n))
            assertEquals(steps(n), l.segs)
            assertNull(l.runIn)
            assertEquals(4f, l.xs.first())
            assertEquals(1_004f, l.xs.last(), 0.01f)
        }
    }

    @Test fun aLongRunShowsItsLastTenAfterADashedRunIn() {
        val all = steps(36)
        val l = lay(all)
        assertEquals(all.takeLast(10), l.segs)
        assertEquals(11, l.xs.size)
        // The run-in takes its 28 from the left; the ten steps share what remains.
        assertEquals(32f, l.runIn!!, 0.01f)
        assertEquals(32f, l.xs.first(), 0.01f)
        assertEquals(1_004f, l.xs.last(), 0.01f)
        assertTrue(l.xs.zipWithNext().all { (a, b) -> b - a >= 20f })
    }

    @Test fun aLiveLastStepStillGrowsInAmber() {
        val l = lay(steps(36, live = true))
        assertTrue(l.segs.last().live)
        assertEquals(DarkPalette.amber, timelineInk(l.segs.last(), DarkPalette))
        assertEquals(DarkPalette.meta, timelineInk(l.segs.first(), DarkPalette))
    }

    /** Flat up to twice the median of the finished steps, then climbing evenly to 8 at eight times, and no higher. */
    @Test fun aRunningStepClimbsOnceItOutlastsTheFinishedOnes() {
        // Finished 100, 200, 300 and 400: the median taken is the upper middle one, 300.
        fun rise(ms: Long) = overrun(listOf(100L, 200L, 300L, 400L).map { Segment("read", it, false) } + Segment("ran", ms, true))
        assertEquals(0f, rise(300), 0f)
        assertEquals(0f, rise(600), 0f)
        assertEquals(4f, rise(1_500), 1e-4f)
        assertEquals(8f, rise(2_400), 1e-4f)
        assertEquals(8f, rise(60_000), 0f)
        // Nothing finished to compare with, or nothing running: the line stays flat.
        assertEquals(0f, overrun(listOf(Segment("ran", 60_000, true))), 0f)
        assertEquals(0f, overrun(listOf(Segment("read", 100, false), Segment("ran", 60_000, false))), 0f)
    }

    @Test fun labelsThatDoNotFitStillMergeWithinTheTen() {
        val l = layTimeline(steps(36), x0 = 4f, end = 204f, lead = 28f) { 60f }
        assertTrue(l.segs.size < 10)
        assertEquals(10, l.segs.sumOf { it.count })
        assertEquals(32f, l.runIn!!, 0.01f)
    }
}
