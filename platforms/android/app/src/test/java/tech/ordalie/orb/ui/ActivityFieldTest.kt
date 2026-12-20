package tech.ordalie.orb.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import tech.ordalie.orb.core.Tab
import tech.ordalie.orb.core.Trace

/** Overview's activity field shows only while a listed conversation has a trace, each drawn in its conversation's tone. */
class ActivityFieldTest {
    private val trace = Trace(1_000, listOf(3, 9, 4))

    @Test fun noTraceNoField() {
        assertTrue(fieldTraces(emptyList()).isEmpty())
        assertTrue(fieldTraces(listOf(Tab(id = "a") to "working", Tab(id = "b", trace = Trace(1_000, emptyList())) to "asking")).isEmpty())
    }

    @Test fun everyTracedConversationInItsTone() {
        val drawn = fieldTraces(listOf(Tab(id = "a", trace = trace) to "working", Tab(id = "b") to "asking", Tab(id = "c", trace = trace) to "done"))
        assertEquals(listOf(trace to "working", trace to "done"), drawn)
        assertEquals(listOf(DarkPalette.amber, DarkPalette.fg, DarkPalette.faint, DarkPalette.faint), listOf("working", "asking", "done", "failed").map { traceInk(it, DarkPalette) })
    }
}
