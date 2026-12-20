package tech.ordalie.orb.ui

import org.junit.Assert.assertEquals
import org.junit.Test

/** ⌘⇥ and its kin step through Home and the conversations the view keeps loaded, in its order; a swipe does not (PushBackTest). */
class TabManagementTest {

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
}
