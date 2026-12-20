package tech.ordalie.orb.ui

import org.junit.Assert.assertEquals
import org.junit.Test

/** How the route shares its width among its stops, and how high its hops rise. */
class RouteTest {
    private fun widths(slots: List<RouteSlot>) = slots.map { it.width }
    private fun gaps(slots: List<RouteSlot>) = slots.zipWithNext { a, b -> b.left - (a.left + a.width) }

    @Test fun stopsThatFitTheirShareStandOnAnEqualPitch() {
        val slots = routeSlots(listOf(80f, 60f, 110f, 54f), 600f, 12f, 56f)
        assertEquals(listOf(75f, 225f, 375f, 525f), slots.map { it.centre })
        assertEquals(listOf(150f, 150f, 150f, 150f), widths(slots))
    }

    @Test fun oneStopWiderThanItsShareGivesEveryStopItsNaturalWidth() {
        // The spec's estimate on a 390 phone: about 321 of 358, nothing cut.
        val slots = routeSlots(listOf(86f, 62f, 118f, 55f), 358f, 12f, 56f)
        assertEquals(listOf(86f, 62f, 118f, 55f), widths(slots))
        gaps(slots).forEach { assertEquals(37f / 3, it, 1e-3f) }
        assertEquals(358f, slots.last().left + slots.last().width, 1e-3f)
    }

    @Test fun gapsNeverGoUnderTheirMinimumTheModelGivesWayInstead() {
        // 340 of natural widths and three gaps of 12 overflow 370 by 6: the model gives them up, nobody else.
        val slots = routeSlots(listOf(90f, 70f, 120f, 60f), 370f, 12f, 56f)
        assertEquals(listOf(90f, 70f, 114f, 60f), widths(slots))
        gaps(slots).forEach { assertEquals(12f, it, 1e-3f) }
    }

    @Test fun theModelGivesWayFirstThenTheFolder() {
        val slots = routeSlots(listOf(100f, 100f, 200f, 70f), 360f, 12f, 56f)
        assertEquals(listOf(100f, 98f, 56f, 70f), widths(slots))
        gaps(slots).forEach { assertEquals(12f, it, 1e-3f) }
    }

    @Test fun everyStopShrinksToItsFloorInOrderBeforeTheReasoningDoes() {
        val slots = routeSlots(listOf(150f, 150f, 150f, 150f), 300f, 12f, 56f)
        assertEquals(listOf(56f, 56f, 56f, 96f), widths(slots))
        assertEquals(300f, slots.last().left + slots.last().width, 1e-3f)
    }

    @Test fun withoutReasoningThreeStopsShareTheWidth() {
        assertEquals(listOf(100f, 100f, 76f), widths(routeSlots(listOf(100f, 100f, 200f), 300f, 12f, 56f)))
        assertEquals(listOf(50f, 150f, 250f), routeSlots(listOf(60f, 40f, 90f), 300f, 12f, 56f).map { it.centre })
    }

    @Test fun aHopRisesFivePercentOfItsSpanBetweenFourAndEight() {
        assertEquals(4f, hopHeight(40f, 4f, 8f), 1e-4f)
        assertEquals(5f, hopHeight(100f, 4f, 8f), 1e-4f)
        assertEquals(8f, hopHeight(400f, 4f, 8f), 1e-4f)
    }
}
