package tech.ordalie.orb.ui

import org.junit.Assert.assertEquals
import org.junit.Test
import tech.ordalie.orb.core.Account

class UsageTest {
    /** A conversation's account is its provider's active one, as web and desktop take it; a provider with none listed has none. */
    @Test fun theConversationsAccountIsItsProvidersActiveOne() {
        fun account(provider: String, id: String, active: Boolean = false) = Account(provider, provider, id, "$id@acme.dev", active, "max", emptyList())
        val listed = listOf(account("anthropic", "ops"), account("anthropic", "alex", active = true), account("openai-codex", "codex", active = true))
        assertEquals("alex", accountOf("anthropic", listed)?.id)
        assertEquals(null, accountOf("google", listed))
    }
}
