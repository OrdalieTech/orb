package tech.ordalie.orb.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import tech.ordalie.orb.core.Entry
import tech.ordalie.orb.core.Exchange
import tech.ordalie.orb.core.Origin

/** How a conversation names the one that started it, and which exchanges link to the conversation on their other end. */
class RelationsTest {
    private fun entry(key: String, title: String) = Entry(key, title, "mac", "/w", 0, false, false, "", false, false)

    @Test fun theStarterGoesByItsCurrentTitleWhileHomeListsIt() {
        val home = listOf(entry("t:mac|pg", "postgres index migration"), entry("t:mac|rl", "rate limiter refactor"))
        assertEquals("Rate limiter refactor", starterName(Origin("t:mac|rl", "mac · Rate limiter"), home))
    }

    @Test fun elseByTheTitlePartOfWhoStartedIt() {
        assertEquals("Better-orb", starterName(Origin("t:mac|gone", "mac · Better-orb"), listOf(entry("t:mac|rl", "x"))))
        // An empty key matches nothing, even a row with none.
        assertEquals("Better-orb", starterName(Origin("", "mac · Better-orb"), listOf(entry("", "x"))))
        assertEquals("Notes · draft 2", starterName(Origin("", "mac · Notes · draft 2"), emptyList()))
        assertEquals("Better-orb", starterName(Origin("", "Better-orb"), emptyList()))
    }

    private fun exchange(dir: String, scope: String, peer: String, session: String) = Exchange(dir, scope, "mac · Rate limiter refactor", peer, session, "", "", "", "", false, false)

    @Test fun onlyAnExchangeWithAConversationOnItsOtherEndLinks() {
        assertEquals("t:mac|rl", relationKey(exchange("in", "peer", "mac", "rl")))
        assertEquals("t:prod|pay", relationKey(exchange("out", "peer", "prod", "pay")))
        assertNull(relationKey(exchange("out", "subagent", "mac", "rl")))
        assertNull(relationKey(exchange("in", "peer", "mac", "")))
        assertNull(relationKey(exchange("in", "peer", "", "rl")))
    }
}
