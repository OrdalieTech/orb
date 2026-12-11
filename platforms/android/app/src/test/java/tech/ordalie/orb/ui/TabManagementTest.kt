package tech.ordalie.orb.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class TabManagementTest {

    @Test
    fun reorderItemsPreservesInvariantsAcrossSixtyFourTabs() {
        val tabs = (0 until 64).map { "tab-$it" }

        // Move near-end tab to front.
        val movedFront = reorderItems(tabs, 60, 0)
        assertEquals(64, movedFront.size)
        assertEquals("tab-60", movedFront.first())
        assertEquals("tab-0", movedFront[1])
        assertEquals(tabs.toSet(), movedFront.toSet())

        // Move front tab to end.
        val movedEnd = reorderItems(tabs, 0, 63)
        assertEquals(64, movedEnd.size)
        assertEquals("tab-0", movedEnd.last())
        assertEquals("tab-1", movedEnd.first())
        assertEquals(tabs.toSet(), movedEnd.toSet())

        // No-op on same index or out-of-bounds indices.
        assertEquals(tabs, reorderItems(tabs, 12, 12))
        assertEquals(tabs, reorderItems(tabs, -1, 5))
        assertEquals(tabs, reorderItems(tabs, 5, 64))
    }

    @Test
    fun clampTabIndexHandlesEmptyAndHighTabCounts() {
        assertEquals(-1, clampTabIndex(0, 0))
        assertEquals(-1, clampTabIndex(-3, 0))
        assertEquals(0, clampTabIndex(-1, 1))
        assertEquals(0, clampTabIndex(5, 1))
        assertEquals(0, clampTabIndex(-10, 64))
        assertEquals(42, clampTabIndex(42, 64))
        assertEquals(63, clampTabIndex(99, 64))
    }

    @Test
    fun stepPageIndexWrapsAcrossHomeAndSixtyTabs() {
        // 60 tabs -> 61 pages (0 = Home, 1..60 = tabs).
        assertEquals(1, stepPageIndex(0, 1, 60))
        assertEquals(60, stepPageIndex(0, -1, 60))
        assertEquals(0, stepPageIndex(60, 1, 60))
        assertEquals(59, stepPageIndex(60, -1, 60))
        // Zero tabs -> always stays on Home (0).
        assertEquals(0, stepPageIndex(0, 1, 0))
        assertEquals(0, stepPageIndex(0, -1, 0))
    }

    @Test
    fun closeAndReopenInvariantsAcrossManyTabs() {
        val tabs = (0 until 55).map { "t-$it" }

        // Closing first tab focuses next tab.
        assertEquals("t-1", nextTabAfterClose(tabs, 0))
        // Closing middle tab focuses next tab.
        assertEquals("t-28", nextTabAfterClose(tabs, 27))
        // Closing last tab focuses previous tab.
        assertEquals("t-53", nextTabAfterClose(tabs, 54))
        // Closing only tab returns null (Home).
        assertNull(nextTabAfterClose(listOf("only"), 0))
        // Out-of-bounds close index returns null safely.
        assertNull(nextTabAfterClose(tabs, -1))
        assertNull(nextTabAfterClose(tabs, 55))

        // Reopen index clamps safely even if many other tabs were closed since.
        assertEquals(54, clampReopenIndex(54, 54))
        assertEquals(10, clampReopenIndex(54, 10))
        assertEquals(0, clampReopenIndex(-1, 10))
        assertEquals(0, clampReopenIndex(5, 0))
    }
}
