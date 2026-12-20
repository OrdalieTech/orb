package tech.ordalie.orb.ui

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Test
import tech.ordalie.orb.core.parseRow

/** A turn of Orb's in tinted bubbles: one message's words share a bubble, anything wide or another message ends it. */
class BubblesTest {
    private fun md(k: String, type: String) = parseRow(JSONObject().put("k", k).put("kind", "md").put("block", JSONObject().put("type", type)))
    private fun row(k: String, kind: String) = parseRow(JSONObject().put("k", k).put("kind", kind))

    /** Each piece as its rows' keys, words marked `w:`, whole rows `-:`. */
    private fun shape(pieces: List<Piece>) = pieces.map { when (it) { is Piece.Words -> "w:" + it.rows.joinToString(",") { r -> r.key }; is Piece.Whole -> "-:" + it.row.key } }

    @Test fun consecutiveWordsOfOneMessageShareABubbleAndWideBlocksBreakOut() {
        val rows = listOf(md("5.0.0", "p"), md("5.0.1", "h"), md("5.0.2", "code"), md("5.0.3", "li"), md("5.0.4", "quote"), md("5.0.5", "table"), md("5.0.6", "p"))
        assertEquals(listOf("w:5.0.0,5.0.1", "-:5.0.2", "w:5.0.3,5.0.4", "-:5.0.5", "w:5.0.6"), shape(pieces(rows)))
    }

    @Test fun workLinesNotesAndOtherMessagesEndABubble() {
        val rows = listOf(md("5.0.0", "p"), row("run:5.1", "run"), md("6.0.0", "li"), md("6.0.1", "li"), md("7.0.0", "li"), row("8.0", "note"), md("9.0.0", "p"))
        assertEquals(listOf("w:5.0.0", "-:run:5.1", "w:6.0.0,6.0.1", "w:7.0.0", "-:8.0", "w:9.0.0"), shape(pieces(rows)))
    }

    @Test fun imagesDrawingsAndRulesStandAlone() {
        val rows = listOf(md("3.0.0", "image"), md("3.0.1", "art"), md("3.0.2", "rule"), md("3.0.3", "p"))
        assertEquals(listOf("-:3.0.0", "-:3.0.1", "-:3.0.2", "w:3.0.3"), shape(pieces(rows)))
    }

    @Test fun wordsWhoseKeysNameNoMessageShareABubble() {
        assertEquals(listOf("w:m1,m2,5.0.0"), shape(pieces(listOf(md("m1", "p"), md("m2", "p"), md("5.0.0", "li")))))
    }
}
