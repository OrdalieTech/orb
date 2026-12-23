package tech.ordalie.orb.ui

import tech.ordalie.orb.core.Model

private val MODEL_SEARCH_ALIASES = mapOf(
    "oai" to listOf("openai"),
    "anth" to listOf("anthropic"),
    "gem" to listOf("gemini"),
    "ds" to listOf("deepseek"),
)

private fun isSeparator(c: Char): Boolean = c == '-' || c == '_' || c == '.' || c == '/' || c == ':' || c.isWhitespace()

private fun normalizeModelText(text: String): String = buildString(text.length) {
    for (c in text) {
        if (!isSeparator(c)) append(c.lowercaseChar())
    }
}

private fun isWordBoundary(text: String, index: Int): Boolean =
    index == 0 || isSeparator(text[index - 1])

/**
 * Computes an ordered-subsequence score for [needle] inside [haystack], or null if not a subsequence.
 * Prefers word-boundary hits, consecutive runs, and earlier matches.
 */
private fun subsequenceScore(needle: String, haystack: String, baseScore: Int): Int? {
    if (needle.isEmpty()) return baseScore
    var ni = 0
    var score = baseScore
    var lastMatch = -2
    var firstMatch = -1
    for (hi in haystack.indices) {
        if (haystack[hi] == needle[ni]) {
            if (firstMatch < 0) firstMatch = hi
            if (hi == lastMatch + 1) score += 22
            if (isWordBoundary(haystack, hi)) score += 30
            lastMatch = hi
            ni++
            if (ni == needle.length) break
        }
    }
    if (ni < needle.length) return null
    val span = (lastMatch - firstMatch + 1).coerceAtLeast(needle.length)
    val gapPenalty = (span - needle.length) * 3
    val startPenalty = firstMatch.coerceAtMost(20)
    return (score - gapPenalty - startPenalty).coerceAtLeast(1)
}

private fun scoreTokenVariant(
    token: String,
    shortLower: String,
    shortNorm: String,
    fullLower: String,
    fullNorm: String,
): Int? {
    val normToken = normalizeModelText(token)
    if (normToken.isEmpty()) return null

    if (shortLower == token || shortNorm == normToken) return 1000
    if (shortLower.startsWith(token)) return 760
    if (shortNorm.startsWith(normToken)) return 720

    val shortIdx = shortLower.indexOf(token)
    if (shortIdx >= 0) {
        val boundaryBonus = if (isWordBoundary(shortLower, shortIdx)) 120 else 0
        return 460 + boundaryBonus - shortIdx.coerceAtMost(30)
    }

    val shortNormIdx = shortNorm.indexOf(normToken)
    if (shortNormIdx >= 0) {
        return 380 - shortNormIdx.coerceAtMost(30)
    }

    val fullIdx = fullLower.indexOf(token)
    if (fullIdx >= 0) {
        val boundaryBonus = if (isWordBoundary(fullLower, fullIdx)) 80 else 0
        return 260 + boundaryBonus - fullIdx.coerceAtMost(30)
    }

    val fullNormIdx = fullNorm.indexOf(normToken)
    if (fullNormIdx >= 0) {
        return 210 - fullNormIdx.coerceAtMost(30)
    }

    subsequenceScore(token, shortLower, 150)?.let { return it }
    subsequenceScore(normToken, shortNorm, 120)?.let { return it }
    subsequenceScore(token, fullLower, 90)?.let { return it }
    return subsequenceScore(normToken, fullNorm, 60)
}

/**
 * What the selector lists: a search looks through every model; with none, the older ones wait
 * until they are [unfolded], except those to [keep] (the current one, the default one).
 */
internal fun listedModels(models: List<Model>, query: String, unfolded: Boolean, vararg keep: String?): List<Model> =
    if (query.isNotBlank()) fuzzyFilterModels(models, query) else models.filter { unfolded || !it.older || it.id in keep }

/**
 * Ranked fuzzy filter for LLM models, by id (`provider/model`) and name; equal matches keep their order.
 *
 * Splits [query] on whitespace with AND semantics (every token must match, in any order),
 * matching both raw `provider/model` + optional provider display name and a separator-normalized
 * form, with shorthand aliases (`oai`, `anth`, `gem`, `ds`).
 */
fun fuzzyFilterModels(
    models: List<Model>,
    query: String,
    providerNames: Map<String, String> = emptyMap(),
): List<Model> {
    val trimmed = query.trim().lowercase()
    if (trimmed.isEmpty()) return models
    val tokens = trimmed.split(Regex("\\s+")).filter { it.isNotEmpty() }
    if (tokens.isEmpty()) return models
    val fullQueryNorm = normalizeModelText(trimmed)

    val scored = ArrayList<Pair<Model, Int>>(models.size)
    for (model in models) {
        val id = model.id
        val provider = id.substringBefore('/', "")
        val providerName = providerNames[provider].orEmpty()
        // Its id and its name each count as its short name.
        val shorts = listOf(id.substringAfter('/'), model.name).map { it.lowercase() }.map { it to normalizeModelText(it) }
        val fullLower = if (providerName.isNotEmpty()) "$id $providerName".lowercase() else id.lowercase()
        val fullNorm = normalizeModelText(fullLower)

        fun best(token: String) = shorts.mapNotNull { (lower, norm) -> scoreTokenVariant(token, lower, norm, fullLower, fullNorm) }.maxOrNull()

        var total = 0
        var matchedAll = true
        for (tok in tokens) {
            var top: Int? = best(tok)
            MODEL_SEARCH_ALIASES[tok]?.forEach { alias ->
                val aliasScore = best(alias)
                if (aliasScore != null && (top == null || aliasScore > top)) {
                    top = aliasScore
                }
            }
            if (top == null) {
                matchedAll = false
                break
            }
            total += top
        }
        if (!matchedAll) continue

        // Bonus when the full query itself is an exact or prefix match on the short model name.
        if (shorts.any { (lower, norm) -> lower == trimmed || norm == fullQueryNorm }) total += 500
        else if (shorts.any { (lower, norm) -> lower.startsWith(trimmed) || norm.startsWith(fullQueryNorm) }) total += 200

        scored += model to total
    }

    return scored.sortedByDescending { it.second }.map { it.first }
}
