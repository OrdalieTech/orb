package tech.ordalie.orb.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** A list never reorders under a finger: held while touched, 1.5 s after, then at most once every 2 s. */
class HeldOrderTest {
    private val abc = listOf("a", "b", "c")
    private val cab = listOf("c", "a", "b")
    private val bca = listOf("b", "c", "a")

    /** A held order that has shown [abc] and was last touched (finger lifted) at [at]. */
    private fun touchedAt(at: Long) = HeldOrder<String>().apply { order(abc, 0, holding = false); order(abc, at, holding = true); order(abc, at, holding = false) }

    @Test fun theFirstOrderShowsAsItIs() {
        val h = HeldOrder<String>()
        assertEquals(abc, h.order(abc, 0, holding = false))
        assertNull(h.wait(0))
    }

    @Test fun itHoldsWhileAFingerIsDownHoweverLong() {
        val h = HeldOrder<String>().apply { order(abc, 0, holding = false) }
        assertEquals(abc, h.order(cab, 100, holding = true))
        assertEquals(abc, h.order(cab, 60_000, holding = true))
    }

    @Test fun itGivesWayOneAndAHalfSecondsAfterTheLastTouch() {
        val h = HeldOrder<String>().apply { order(abc, 0, holding = false); order(abc, 1_000, holding = true) }
        // Lifted at 2 s, after a long hold: the wait starts then, not when the finger came down.
        assertEquals(abc, h.order(cab, 2_000, holding = false))
        assertEquals(1_500L, h.wait(2_000))
        assertEquals(abc, h.order(cab, 3_499, holding = false))
        assertEquals(cab, h.order(cab, 3_500, holding = false))
        assertNull(h.wait(3_500))
    }

    @Test fun changesApplyAtMostOnceEveryTwoSeconds() {
        val h = touchedAt(1_000)
        assertEquals(cab, h.order(cab, 2_500, holding = false))
        assertEquals(cab, h.order(bca, 3_000, holding = false))
        assertEquals(1_500L, h.wait(3_000))
        assertEquals(cab, h.order(bca, 4_499, holding = false))
        assertEquals(bca, h.order(bca, 4_500, holding = false))
    }

    @Test fun aRemovedConversationGoesAtOnceEvenWhileHeld() {
        val h = HeldOrder<String>().apply { order(abc, 0, holding = false) }
        assertEquals(listOf("a", "c"), h.order(listOf("c", "a"), 100, holding = true))
    }

    @Test fun aNewConversationWaitsAtTheEndOfTheHeldOrderThenTakesItsPlace() {
        val h = HeldOrder<String>().apply { order(abc, 0, holding = false) }
        val dabc = listOf("d", "a", "b", "c")
        assertEquals(abc + "d", h.order(dabc, 100, holding = true))
        assertEquals(abc + "d", h.order(dabc, 200, holding = false))
        assertEquals(dabc, h.order(dabc, 1_700, holding = false))
    }

    @Test fun keepKeepsTheShownOrderOfWhatStaysThenAddsWhatIsNew() {
        assertEquals(listOf("b", "a", "d"), HeldOrder.keep(listOf("b", "c", "a"), listOf("a", "d", "b")))
        assertEquals(listOf("x"), HeldOrder.keep(emptyList(), listOf("x")))
    }
}
