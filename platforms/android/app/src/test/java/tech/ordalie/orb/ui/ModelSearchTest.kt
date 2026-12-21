package tech.ordalie.orb.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import tech.ordalie.orb.core.Model
import tech.ordalie.orb.core.Tab

class ModelSearchTest {

    private val catalog = listOf(
        "anthropic/claude-opus-5-5",
        "anthropic/claude-sonnet-4-6",
        "anthropic/claude-haiku-4-5",
        "openai/gpt-5.4",
        "openai/gpt-5.4-mini",
        "openai-codex/gpt-6.2-sol",
        "google/gemini-4-neon",
        "google/gemini-2.5-pro",
        "deepseek/deepseek-r1",
    ).map(::model)

    private fun model(id: String) = Model(id, id.substringAfter('/'))
    private fun find(query: String, models: List<Model> = catalog) = fuzzyFilterModels(models, query).map { it.id }

    @Test
    fun blankQueryReturnsOriginalOrder() {
        assertEquals(catalog, fuzzyFilterModels(catalog, ""))
        assertEquals(catalog, fuzzyFilterModels(catalog, "   "))
    }

    @Test
    fun separatorNormalizedQueriesMatch() {
        assertEquals("anthropic/claude-opus-5-5", find("opus 55").first())
        assertEquals("anthropic/claude-opus-5-5", find("opus 5.5").first())
        assertEquals("anthropic/claude-opus-5-5", find("opus55").first())
    }

    @Test
    fun providerAndVersionTokensMatchInAnyOrder() {
        assertEquals("openai-codex/gpt-6.2-sol", find("codex 62").first())
        assertEquals("openai-codex/gpt-6.2-sol", find("62 codex").first())
    }

    @Test
    fun subsequenceShorthandsMatch() {
        assertEquals("openai-codex/gpt-6.2-sol", find("g62s").first())
        assertEquals("google/gemini-4-neon", find("gem 4 n").first())
        assertEquals("anthropic/claude-sonnet-4-6", find("cs46").first())
    }

    @Test
    fun providerAliasesExpand() {
        assertEquals("openai/gpt-5.4-mini", find("oai 54 mini").first())
        assertEquals("deepseek/deepseek-r1", find("ds r1").first())
        assertTrue(find("anth haiku").first() == "anthropic/claude-haiku-4-5")
    }

    @Test
    fun exactAndPrefixBeatScatteredSubsequence() {
        val models = listOf(
            "vendor/x-g-p-t-5-4-experimental",
            "openai/gpt-5.4-mini",
            "openai/gpt-5.4",
        ).map(::model)
        val ranked = find("gpt-5.4", models)
        assertEquals("openai/gpt-5.4", ranked[0])
        assertEquals("openai/gpt-5.4-mini", ranked[1])
        assertEquals("vendor/x-g-p-t-5-4-experimental", ranked[2])
    }

    @Test
    fun noMatchReturnsEmptyList() {
        assertTrue(fuzzyFilterModels(catalog, "zzzzzz-nonexistent").isEmpty())
    }

    private val shelf = listOf(
        Model("anthropic/opus", "Claude Opus 5.6", 55.0),
        Model("anthropic/claude-opus-4-8", "Claude Opus 4.8", 41.0, older = true),
        Model("openai/gpt-4o", "GPT-4o", older = true),
    )

    @Test
    fun olderModelsWaitUntilUnfoldedOrSearched() {
        fun ids(query: String = "", unfolded: Boolean = false, vararg keep: String?) = listedModels(shelf, query, unfolded, *keep).map { it.id }
        assertEquals(listOf("anthropic/opus"), ids())
        assertEquals(listOf("anthropic/opus", "openai/gpt-4o"), ids(keep = arrayOf("openai/gpt-4o", null)))
        assertEquals(shelf.map { it.id }, ids(unfolded = true))
        assertEquals(listOf("openai/gpt-4o"), ids("4o"))
    }

    @Test
    fun namesMatchAndEqualMatchesKeepTheirOrder() {
        assertEquals("anthropic/opus", find("opus 5.6", shelf).first())
        assertEquals(listOf("anthropic/claude-opus-4-8", "anthropic/opus"), find("claude", shelf.take(2).reversed()))
    }

    @Test
    fun aModelIsCalledByItsNameElseItsShortId() {
        assertEquals("Claude Opus 5.6", Tab(model = "anthropic/opus", models = shelf).modelName)
        assertEquals("gpt-9", Tab(model = "openai/gpt-9", models = shelf).modelName)
        assertEquals("", Tab().modelName)
    }
}
