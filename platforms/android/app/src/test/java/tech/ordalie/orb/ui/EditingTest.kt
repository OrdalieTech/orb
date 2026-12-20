package tech.ordalie.orb.ui

import androidx.compose.ui.unit.sp
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The editor's text work: a new file's name, ⏎ in lists and code, the keys over the keyboard. */
class EditingTest {
    @Test fun aNewFileIsNamedAfterItsFirstLine() {
        assertEquals("rate-limiter-notes.md", suggestName("# Rate limiter notes\n\nbody"))
        assertEquals("untitled.md", suggestName(""))
        assertEquals("untitled.md", suggestName("\n  \n"))
        assertEquals("buy-milk.md", suggestName("\n- [ ] Buy milk!"))
        assertEquals("cafe-creme-a-faire.md", suggestName("Café crème: à faire"))
        assertEquals("日本語のメモ.md", suggestName("日本語のメモ"))
        assertEquals("untitled.md", suggestName("### ---"))
    }

    @Test fun aLongFirstLineIsCutAtAWord() {
        val name = slug("the quick brown fox jumps over the lazy dog and keeps on running far away")
        assertEquals("the-quick-brown-fox-jumps-over-the-lazy-dog-and-keeps-on", name)
        assertTrue(name.length <= 60)
    }

    @Test fun aTakenNameGetsTheNextFreeNumberRegardlessOfCase() {
        assertEquals("notes.md", uniqueName("notes.md", listOf("other.md")))
        assertEquals("notes-2.md", uniqueName("notes.md", listOf("notes.md")))
        assertEquals("notes-3.md", uniqueName("notes.md", listOf("Notes.md", "NOTES-2.md")))
        assertEquals("Makefile-2", uniqueName("Makefile", listOf("Makefile")))
    }

    @Test fun aTypedNameWithASlashReachesASubfolder() {
        assertEquals("notes" to "a.md", draftTarget("notes", "", "a.md"))
        assertEquals("notes" to "plan.md", draftTarget("notes", " plan.md ", "a.md"))
        assertEquals("notes/ideas" to "b.md", draftTarget("notes", "ideas/b.md", "a.md"))
        assertEquals("notes/ideas" to "a.md", draftTarget("notes", "ideas/", "a.md"))
        assertEquals("ideas" to "b.md", draftTarget("", "/ideas/b.md", "a.md"))
        assertEquals("/Users/dev/x.md", joinPath("/Users/dev/", "x.md"))
    }

    @Test fun markdownAndTextEditAsProseEverythingElseAsCode() {
        assertTrue(isProse("notes.md"))
        assertTrue(isProse("TODO.TXT"))
        assertFalse(isProse("main.go"))
        assertFalse(isProse("Makefile"))
    }

    @Test fun aNewlineIsToldFromOtherTyping() {
        assertTrue(typedNewline(Edit("ab", 1), Edit("a\nb", 2)))
        assertTrue(typedNewline(Edit("abc", 1, 2), Edit("a\nc", 2)))
        assertFalse(typedNewline(Edit("ab", 1), Edit("axb", 2)))
        assertFalse(typedNewline(Edit("ab", 1), Edit("a\n\nb", 3)))
    }

    @Test fun keysTypedIntoAnOlderCopyLandInTheTextAsItIs() {
        // ⏎ carried the list on to "- "; "b" was typed into the field's copy without it.
        assertEquals(Edit("- a\n- b", 7), rebase(Edit("- a\n", 4), Edit("- a\nb", 5), Edit("- a\n- ", 6)))
        // A box ticked above the cursor; the key lands where it was typed, the cursor after it.
        assertEquals(Edit("- [x] t\nab", 10), rebase(Edit("- [ ] t\na", 9), Edit("- [ ] t\nab", 10), Edit("- [x] t\na", 9)))
        // Both changed the same text: what was typed replaces the selection as it is.
        assertEquals(Edit("newx", 4), rebase(Edit("old", 3), Edit("olx", 3), Edit("new", 3)))
        // Nothing changed meanwhile: the field's own edit.
        assertEquals(Edit("ab", 2), rebase(Edit("a", 1), Edit("ab", 2), Edit("a", 1)))
    }

    @Test fun enterContinuesAList() {
        assertEquals(Edit("- one\n- ", 8), continueList(Edit("- one", 5)))
        assertEquals(Edit("9. one\n10. ", 11), continueList(Edit("9. one", 6)))
        assertEquals(Edit("1) one\n2) ", 10), continueList(Edit("1) one", 6)))
        assertEquals(Edit("- [x] done\n- [ ] ", 17), continueList(Edit("- [x] done", 10)))
        assertEquals(Edit("  * nested\n  * ", 15), continueList(Edit("  * nested", 10)))
        assertEquals(Edit("- one\n- two", 8), continueList(Edit("- onetwo", 5)))
    }

    @Test fun enterOnAnEmptyItemEndsTheList() {
        assertEquals(Edit("- one\n", 6), continueList(Edit("- one\n- ", 8)))
        assertEquals(Edit("- [ ] a\n\nafter", 8), continueList(Edit("- [ ] a\n- [ ] \nafter", 14)))
    }

    @Test fun enterOutsideAListIsAPlainNewline() {
        assertNull(continueList(Edit("plain", 5)))
        assertNull(continueList(Edit("-dash", 5)))
        assertNull(continueList(Edit("**bold**", 8)))
        assertNull(continueList(Edit("  - x", 1)))
    }

    @Test fun enterInCodeKeepsTheIndentationAndOpensABlock() {
        assertEquals(Edit("    foo\n    ", 12), autoIndent(Edit("    foo", 7), "    "))
        assertEquals(Edit("if x {\n    ", 11), autoIndent(Edit("if x {", 6), "    "))
        assertEquals(Edit("f() {\n    \n}", 10), autoIndent(Edit("f() {}", 5), "    "))
        assertEquals(Edit("\tcase 1:\n\t\t", 11), autoIndent(Edit("\tcase 1:", 8), "\t"))
        assertEquals(Edit("  [\n    \n  ]", 8), autoIndent(Edit("  []", 3), "  "))
    }

    @Test fun theFilesOwnIndentationIsFound() {
        assertEquals("  ", indentUnit("a:\n  b:\n    c: 1\n"))
        assertEquals("\t", indentUnit("func f() {\n\tx()\n\tif y {\n\t\tz()\n\t}\n}\n"))
        assertEquals("    ", indentUnit("class A {\n    /**\n     * doc\n     */\n    fun f() {\n        x()\n    }\n}\n", "  "))
        assertEquals("  ", indentUnit("plain\ntext", "  "))
        assertEquals("    ", indentUnit(""))
    }

    @Test fun tabTypesTheIndentationOrIndentsWholeLines() {
        assertEquals(Edit("x  ", 3), indent(Edit("x", 1), "  ", lines = false))
        assertEquals(Edit("  - a", 5), indent(Edit("- a", 3), "  ", lines = true))
        assertEquals(Edit("  a\n  b\nc", 2, 7), indent(Edit("a\nb\nc", 0, 3), "  ", lines = false))
        assertEquals(Edit("\ta\n\tb", 1, 5), indent(Edit("a\nb", 0, 3), "\t", lines = false))
    }

    @Test fun shiftTabTakesOneStepOfIndentationAway() {
        assertEquals(Edit("  x", 3), outdent(Edit("    x", 5), "  "))
        assertEquals(Edit("x", 1), outdent(Edit("x", 1), "  "))
        assertEquals(Edit("x", 1), outdent(Edit("\tx", 2), "  "))
        assertEquals(Edit("x", 0), outdent(Edit("  x", 1), "    "))
        assertEquals(Edit("a\nb", 0, 3), outdent(Edit("  a\n  b", 0, 7), "  "))
    }

    @Test fun aTapOnATaskBoxTicksIt() {
        assertEquals("- [x] a", toggleTask("- [ ] a", 3))
        assertEquals("- [ ] a", toggleTask("- [X] a", 4))
        assertEquals("- [x] a", toggleTask("- [ ] a", 0))
        assertEquals("a\n  1. [x] b", toggleTask("a\n  1. [ ] b", 8))
        assertNull(toggleTask("- [ ] a", 7))
        assertNull(toggleTask("plain [ ] x", 7))
        assertNull(toggleTask("- plain", 1))
    }

    @Test fun theHashKeyCyclesHeadingLevels() {
        assertEquals(Edit("# Title", 7), heading(Edit("Title", 5)))
        assertEquals(Edit("## Title", 8), heading(Edit("# Title", 7)))
        assertEquals(Edit("T", 1), heading(Edit("###### T", 8)))
        assertEquals(Edit("a\n# b", 5), heading(Edit("a\nb", 3)))
    }

    @Test fun theMarkdownKeys() {
        assertEquals(Edit("- ", 2), dash(Edit("", 0)))
        assertEquals(Edit("a-", 2), dash(Edit("a", 1)))
        assertEquals(Edit("say `hi`", 5, 7), tick(Edit("say hi", 4, 6)))
        assertEquals(Edit("x`", 2), tick(Edit("x", 1)))
        assertEquals(Edit("- [ ] buy milk", 9), task(Edit("buy milk", 3)))
        assertEquals(Edit("  - [ ] buy", 10), task(Edit("  buy", 4)))
        assertEquals(Edit("- [ ] buy", 9), task(Edit("- buy", 5)))
        assertEquals(Edit("- [x] buy", 9), task(Edit("- [ ] buy", 9)))
        assertEquals(Edit("ab[]", 3), insert(Edit("ab", 2), "[]", back = 1))
        assertTrue(onListItem(Edit("x\n  2. b", 4)))
        assertFalse(onListItem(Edit("- a\nb", 5)))
    }

    @Test fun theArrowKeysMoveOrCollapse() {
        assertEquals(Edit("ab", 0), move(Edit("ab", 1), -1))
        assertEquals(Edit("ab", 2), move(Edit("ab", 2), 1))
        assertEquals(Edit("abc", 0), move(Edit("abc", 0, 2), -1))
        assertEquals(Edit("abc", 2), move(Edit("abc", 2, 0), 1))
    }

    @Test fun markdownIsStyledWithoutMovingAnyCharacter() {
        val text = "# Notes\nuse `x` and **y**\n```\ncode\n```"
        val styled = styleMarkdown(text, DarkPalette)
        // Only the newline after the heading is unseen: the heading's own paragraph breaks the line.
        assertEquals("# Notes​use `x` and **y**\n```\ncode\n```", styled.text)
        assertTrue(styled.spanStyles.any { it.item.fontSize == 22.sp && it.start == 0 && it.end == 7 })
        assertEquals(listOf(0 to 8), styled.paragraphStyles.map { it.start to it.end })
        assertTrue(styled.spanStyles.any { it.item.fontFamily == Mono && text.substring(it.start, it.end) == "`x`" })
        assertTrue(styled.spanStyles.any { it.item.fontFamily == Mono && text.substring(it.start, it.end) == "code" })
    }

    @Test fun aHeadingInTheMiddleTakesBothItsNewlines() {
        val styled = styleMarkdown("a\n\n## H\nb", DarkPalette)
        assertEquals("a\n​## H​b", styled.text)
        assertEquals(listOf(3 to 8), styled.paragraphStyles.map { it.start to it.end })
        assertEquals("# not a heading", styleMarkdown("```\n# not a heading\n```", DarkPalette).text.lines()[1])
    }

    @Test fun codeTabsAreDrawnFourCellsWide() {
        val styled = styleCode("\tx()\n\t\treturn", "go", DarkPalette)
        assertEquals(" x()\n  return", styled.text)
        assertEquals(listOf(0, 5, 6), styled.spanStyles.filter { it.item.textGeometricTransform?.scaleX == 4f }.map { it.start })
        assertTrue(styled.spanStyles.any { it.item.color == DarkPalette.kw && it.start == 7 })
        assertEquals("x", styleCode("x", "go", DarkPalette, limit = 0).text)
    }
}
