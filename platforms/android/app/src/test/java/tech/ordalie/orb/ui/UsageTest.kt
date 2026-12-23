package tech.ordalie.orb.ui

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Test
import tech.ordalie.orb.core.*

class UsageTest {
    /** A conversation's account is its provider's active one, as web and desktop take it; a provider with none listed has none. */
    @Test fun theConversationsAccountIsItsProvidersActiveOne() {
        fun account(provider: String, id: String, active: Boolean = false) = Account(provider, provider, id, "$id@acme.dev", active, "max", emptyList())
        val listed = listOf(account("anthropic", "ops"), account("anthropic", "alex", active = true), account("openai-codex", "codex", active = true))
        assertEquals("alex", accountOf("anthropic", listed)?.id)
        assertEquals(null, accountOf("google", listed))
    }

    /** An account Orb left out says why and when it is tried again; a refused one draws no window and signs in again, unless it is the machine's own. */
    @Test fun aPausedAccountSaysWhy() {
        val now = System.currentTimeMillis()
        fun account(id: String, paused: String) = accounts(org.json.JSONArray("""[{"provider":"claude-sessions","id":"$id","paused":"$paused","due":${now + 3_600_000},"refusal":"login expired","windows":[{"name":"5h","left":42}]}]""")).single()
        val refused = account("dead", "refused")
        assertEquals(true, Regex("not connected, next try \\d\\d:\\d\\d").matches(pauseWords(refused, now)))
        assertEquals(true, Regex("limit reached, next try \\d\\d:\\d\\d").matches(pauseWords(account("spent", "limit"), now)))
        assertEquals("", pauseWords(account("fine", ""), now))
        assertEquals("login expired", refused.refusal)
        assertEquals(listOf(true, false, false), listOf(refused, account("ambient", "refused"), account("spent", "limit")).map { it.reconnects })
        assertEquals(listOf(0, 1), listOf(refused, account("spent", "limit")).map { it.drawn.size })
    }

    /** The composer's instrument belongs to the model's provider (DESIGN.md, "Plan or spend"): its own windows, its device's plan, else its device's spend. */
    @Test fun theInstrumentIsTheModelsProvidersPlanElseItsSpendNeverAnothers() {
        val plan = Usage("max", 1, listOf(Window("5h", 42.0, 0)))
        val own = Usage("pro", 2, listOf(Window("7d", 10.0, 0)))
        val m = Machine("me", "Pixel", true, true, "", false, 0, emptyList(), emptyList(),
            plans = mapOf("anthropic" to plan), spend = Spend(0, 0, mapOf("google" to 4.213, "anthropic" to 30.0, "groq" to 0.0)))
        assertEquals(Meter("anthropic", own), meter(own, "anthropic/claude-opus-5-5", m))
        assertEquals(Meter("anthropic", plan), meter(null, "anthropic/claude-opus-5-5", m))
        assertEquals(Meter("anthropic", plan), meter(Usage("max", 3, emptyList()), "anthropic/claude-opus-5-5", m))
        // An API key: the device's spend on that provider, never the plan of another.
        assertEquals(Meter("google", spent = 4.213), meter(null, "google/gemini-4-neon", m))
        // Nothing spent, nothing known, no provider: no instrument.
        assertEquals(null, meter(null, "groq/llama-5", m))
        assertEquals(null, meter(null, "openrouter/qwen-4", m))
        assertEquals(null, meter(null, "gemini-4-neon", m))
        assertEquals(null, meter(null, "google/gemini-4-neon", null))
        assertEquals("58%", Meter("anthropic", plan).word())
        assertEquals("$4.21", Meter("google", spent = 4.213).word())
    }

    @Test fun spendIsInCentsUnderAHundredDollarsThenWholeDollars() {
        assertEquals("<$0.01", dollars(0.004))
        assertEquals("$0.01", dollars(0.01))
        assertEquals("$4.21", dollars(4.213))
        assertEquals("$4.20", dollars(4.2))
        assertEquals("$99.99", dollars(99.99))
        assertEquals("$100", dollars(99.996))
        assertEquals("$128", dollars(128.4))
        assertEquals("$1285", dollars(1284.5))
    }

    @Test fun eachDevicesPlansAndSpendAreRead() {
        val home = parseHome(JSONObject("""{"machines":[
            {"id":"me","plans":{"anthropic":{"plan":"max","at":5,"windows":[{"name":"5h","left":42}]}},"spend":{"since":1,"at":2,"providers":{"google":4.21,"bad":"x"}}},
            {"id":"mac","plans":null,"spend":null}]}"""))
        val me = home.machines[0]
        assertEquals(Usage("max", 5, listOf(Window("5h", 42.0, 0))), me.plans["anthropic"])
        assertEquals(Spend(1, 2, mapOf("google" to 4.21)), me.spend)
        assertEquals(emptyMap<String, Usage>(), home.machines[1].plans)
        assertEquals(null, home.machines[1].spend)
    }
}
