package tech.ordalie.orb.ui

import java.time.LocalDateTime
import java.time.ZoneId
import org.junit.Assert.assertEquals
import org.junit.Test
import tech.ordalie.orb.core.Entry

/** Home's date labels, by a row's latest activity in local time; and search, best matches first. */
class DateLabelTest {
    private val paris = ZoneId.of("Europe/Paris")
    private fun at(local: String) = LocalDateTime.parse(local).atZone(paris).toInstant().toEpochMilli()
    private fun label(modified: String, now: String, working: Boolean = false) = group(at(modified), working, at(now), paris)

    @Test fun midnightInLocalTimeSplitsTodayFromYesterday() {
        assertEquals("Today", label("2026-12-20T00:00:00", "2026-12-20T00:00:30"))
        assertEquals("Yesterday", label("2026-12-19T23:59:59", "2026-12-20T00:00:30"))
        assertEquals("Yesterday", label("2026-12-19T00:00:00", "2026-12-20T23:59:00"))
        assertEquals("Last 7 days", label("2026-12-18T23:59:59", "2026-12-20T00:00:30"))
        // 00:30 in Paris is still the 19th in UTC: the local day counts.
        assertEquals("Today", label("2026-12-20T00:30:00", "2026-12-20T09:00:00"))
    }

    @Test fun aWeekThenAMonthThenTheMonthsName() {
        val now = "2026-12-20T14:10:00"
        assertEquals("Last 7 days", label("2026-12-13T08:00:00", now))
        assertEquals("Last 30 days", label("2026-12-12T08:00:00", now))
        assertEquals("Last 30 days", label("2026-11-20T08:00:00", now))
        assertEquals("November", label("2026-11-19T08:00:00", now))
        assertEquals("January", label("2026-01-03T08:00:00", now))
        assertEquals("December 2025", label("2025-12-31T23:00:00", now))
    }

    @Test fun aNewYearNamesLastYearsMonthsWithTheirYear() {
        val now = "2027-01-01T00:10:00"
        assertEquals("Yesterday", label("2026-12-31T23:50:00", now))
        assertEquals("Last 30 days", label("2026-12-05T10:00:00", now))
        assertEquals("November 2026", label("2026-11-15T10:00:00", now))
    }

    @Test fun workingIsAlwaysTodayAndNeverMovedIsEarlier() {
        assertEquals("Today", label("2026-10-01T08:00:00", "2026-12-20T14:10:00", working = true))
        assertEquals("Today", group(0, true, at("2026-12-20T14:10:00"), paris))
        assertEquals("Earlier", group(0, false, at("2026-12-20T14:10:00"), paris))
    }

    /** A Home row's second line says only what is under way: the step, the question, the failure. */
    @Test fun aRowsSecondLineIsTheStepTheQuestionOrTheFailureAndNothingElse() {
        fun line(state: String, detail: String = "") = secondLine(Entry("k", "t", "mac", "/w", 0, false, state == "asking", "", false, true, state = state, detail = detail, folder = "acme-api"))
        assertEquals("Reading 4 files", line("working", "Reading 4 files"))
        assertEquals(null, line("working"))
        assertEquals("Run it on staging?", line("asking", "Run it on staging?"))
        assertEquals("Failed: jq exited 5", line("failed", "jq exited 5"))
        assertEquals("Failed", line("failed"))
        // At rest, not the last answer, nor the folder.
        assertEquals(null, line("done", "p99 4.82 ms → 0.19 ms"))
        assertEquals(null, line("idle"))
    }

    private fun entry(key: String, title: String, folder: String = "") =
        Entry(key, title, "mac", "/w/$folder", 0, false, false, "", false, false, where = "MacBook Pro", folder = folder)

    @Test fun searchPutsTheBestMatchesFirstThenKeepsTheViewsOrder() {
        val list = listOf(entry("a", "Fix the rate limiter", "api"), entry("b", "Rate limiter refactor"), entry("c", "Billing cleanup", "rate-cards"), entry("d", "Accelerate builds"), entry("e", "Other"))
        assertEquals(list, searchConversations(list, "  "))
        assertEquals(listOf("b", "a", "d", "c"), searchConversations(list, " Rate ").map { it.key })
        assertEquals(list.map { it.key }, searchConversations(list, "macbook").map { it.key })
    }
}
