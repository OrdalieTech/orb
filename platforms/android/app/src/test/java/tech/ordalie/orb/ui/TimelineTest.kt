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

    @Test fun labelsThatDoNotFitStillMergeWithinTheTen() {
        val l = layTimeline(steps(36), x0 = 4f, end = 204f, lead = 28f) { 60f }
        assertTrue(l.segs.size < 10)
        assertEquals(10, l.segs.sumOf { it.count })
        assertEquals(32f, l.runIn!!, 0.01f)
    }
}
