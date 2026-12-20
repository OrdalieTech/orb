package tech.ordalie.orb.ui

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** How an open file is written: 800 ms after the last edit and when left, never over a change made elsewhere. */
@OptIn(ExperimentalCoroutinesApi::class)
class DocTest {
    /** A device's disk: one file per path, its modification time bumped by each write; a write guarded by another time is a conflict, as the host says it. */
    private class FakeDisk(files: Map<String, String> = emptyMap()) : Disk {
        val files = files.mapValuesTo(HashMap()) { it.value to 100L }
        val writes = mutableListOf<Triple<String, String, Long>>()
        val folders = HashMap<String, List<String>>()
        var gate: CompletableDeferred<Unit>? = null

        /** Someone on the Mac changes [path]. */
        fun change(path: String, text: String) { files[path] = text to files.getValue(path).second + 50 }
        override suspend fun names(dir: String) = folders[dir].orEmpty()
        override suspend fun read(path: String) = files[path] to null
        override suspend fun write(path: String, content: String, modTime: Long): Pair<Long?, String?> {
            writes += Triple(path, content, modTime)
            gate?.await()
            val now = files[path]
            if (modTime != 0L && now != null && now.second != modTime) return null to "conflict"
            val next = (now?.second ?: 100L) + 1
            files[path] = content to next
            return next to null
        }
    }

    @After fun forget() = Doc.held.clear()

    @Test fun anOpenFileIsWritten800msAfterTheLastEdit() = runTest {
        val disk = FakeDisk(mapOf("notes/a.md" to "a"))
        val doc = Doc(this, disk, "mac", "notes", "notes/a.md", 100, "a")
        doc.typed("ab")
        advanceTimeBy(500)
        doc.typed("abc")
        advanceTimeBy(799)
        assertTrue(disk.writes.isEmpty())
        assertEquals(Kept.Saving, doc.kept)
        advanceTimeBy(2)
        assertEquals(listOf(Triple("notes/a.md", "abc", 100L)), disk.writes)
        assertEquals(Kept.Saved, doc.kept)
        // The next write is guarded by the time of its own last one, so it is no conflict.
        doc.typed("abcd")
        advanceUntilIdle()
        assertEquals(Triple("notes/a.md", "abcd", 101L), disk.writes.last())
        assertEquals("abcd" to 102L, disk.files["notes/a.md"])
        assertEquals(Kept.Saved, doc.kept)
    }

    @Test fun editsBackToWhatIsWrittenWriteNothing() = runTest {
        val disk = FakeDisk(mapOf("a.md" to "a"))
        val doc = Doc(this, disk, "mac", "", "a.md", 100, "a")
        doc.typed("ab")
        doc.typed("a")
        advanceUntilIdle()
        assertTrue(disk.writes.isEmpty())
        assertEquals(Kept.Saved, doc.kept)
    }

    @Test fun leavingWritesAtOnce() = runTest {
        val disk = FakeDisk(mapOf("a.md" to "a"))
        val doc = Doc(this, disk, "mac", "", "a.md", 100, "a")
        doc.typed("ab")
        doc.leave("ab").join()
        assertEquals(listOf(Triple("a.md", "ab", 100L)), disk.writes)
        advanceUntilIdle()
        assertEquals(1, disk.writes.size)
        assertNull(Doc.held[Doc.key("mac", "a.md", "")])
    }

    @Test fun aWriteUnderWayFinishesSoItsTimeGuardsTheNext() = runTest {
        val disk = FakeDisk(mapOf("a.md" to "a"))
        val doc = Doc(this, disk, "mac", "", "a.md", 100, "a")
        disk.gate = CompletableDeferred()
        doc.typed("ab")
        advanceTimeBy(801)
        assertEquals(1, disk.writes.size)
        doc.typed("abc") // while "ab" is on its way
        disk.gate!!.complete(Unit)
        advanceUntilIdle()
        assertEquals(listOf("ab" to 100L, "abc" to 101L), disk.writes.map { it.second to it.third })
        assertEquals(Kept.Saved, doc.kept)
    }

    @Test fun aFileChangedElsewhereIsNeverOverwrittenUntilKeepMine() = runTest {
        val disk = FakeDisk(mapOf("a.md" to "a"))
        val doc = Doc(this, disk, "mac", "", "a.md", 100, "a")
        disk.change("a.md", "theirs")
        doc.typed("mine")
        advanceUntilIdle()
        assertEquals(Kept.Changed, doc.kept)
        assertEquals("theirs", disk.files.getValue("a.md").first)
        // No more tries while it stands, typing or leaving.
        doc.typed("mine!")
        advanceUntilIdle()
        doc.leave("mine!").join()
        assertEquals(1, disk.writes.size)
        assertEquals("mine!" to 100L, Doc.held[Doc.key("mac", "a.md", "")])
        doc.keepMine("mine!").join()
        assertEquals(Triple("a.md", "mine!", 0L), disk.writes.last())
        assertEquals("mine!", disk.files.getValue("a.md").first)
        assertEquals(Kept.Saved, doc.kept)
    }

    @Test fun reloadTakesTheirsAndItsTimeGuardsTheNextWrite() = runTest {
        val disk = FakeDisk(mapOf("a.md" to "a"))
        val doc = Doc(this, disk, "mac", "", "a.md", 100, "a")
        disk.change("a.md", "theirs")
        doc.typed("mine")
        advanceUntilIdle()
        assertEquals(Kept.Changed, doc.kept)
        assertEquals("theirs", doc.reload())
        assertEquals(Kept.Saved, doc.kept)
        doc.typed("theirs, then mine")
        advanceUntilIdle()
        assertEquals(Triple("a.md", "theirs, then mine", 150L), disk.writes.last())
        assertEquals(Kept.Saved, doc.kept)
    }

    @Test fun aRefusedWriteSaysWhyAndTriesAgainOnTheNextEdit() = runTest {
        val disk = object : Disk {
            var refuse = true
            val writes = mutableListOf<String>()
            override suspend fun names(dir: String) = emptyList<String>()
            override suspend fun read(path: String) = null to "no"
            override suspend fun write(path: String, content: String, modTime: Long): Pair<Long?, String?> {
                writes += content
                return if (refuse) null to "MacBook Pro does not let this phone write a file" else 7L to null
            }
        }
        val doc = Doc(this, disk, "mac", "", "a.md", 100, "a")
        doc.typed("b")
        advanceUntilIdle()
        assertEquals(Kept.Failed, doc.kept)
        assertEquals("MacBook Pro does not let this phone write a file", doc.problem)
        disk.refuse = false
        doc.typed("bc")
        advanceUntilIdle()
        assertEquals(listOf("b", "bc"), disk.writes)
        assertEquals(Kept.Saved, doc.kept)
        assertEquals("", doc.problem)
    }

    @Test fun aDraftWaitsToBeLeftThenTakesItsFreeSuggestedName() = runTest {
        val disk = FakeDisk(mapOf("notes/rate-limiter-notes.md" to "older"))
        disk.folders["notes"] = listOf("rate-limiter-notes.md")
        val doc = Doc(this, disk, "mac", "notes", null)
        val text = "# Rate limiter notes\n"
        doc.typed(text)
        advanceUntilIdle()
        assertTrue(disk.writes.isEmpty())
        assertEquals(Kept.Draft, doc.kept)
        doc.leave(text).join()
        assertEquals(listOf(Triple("notes/rate-limiter-notes-2.md", text, 0L)), disk.writes)
        assertEquals("notes/rate-limiter-notes-2.md", doc.path)
        assertEquals(Kept.Saved, doc.kept)
        // From then on it is an open file, written as one.
        doc.typed("$text\nmore")
        advanceUntilIdle()
        assertEquals(Triple("notes/rate-limiter-notes-2.md", "$text\nmore", 101L), disk.writes.last())
    }

    @Test fun aDraftGoesWhereItsTypedNameSays() = runTest {
        val disk = FakeDisk()
        val doc = Doc(this, disk, "mac", "notes", null)
        doc.leave("hello", "ideas/later.md").join()
        assertEquals("notes/ideas/later.md", disk.writes.single().first)
    }

    @Test fun anEmptyDraftLeavesNothing() = runTest {
        val disk = FakeDisk()
        val doc = Doc(this, disk, "mac", "notes", null)
        doc.leave(" \n\n").join()
        assertTrue(disk.writes.isEmpty())
        assertEquals(Kept.Draft, doc.kept)
        assertTrue(Doc.held.isEmpty())
    }

    @Test fun aDraftThatCouldNotBeWrittenIsHeldForItsFolder() = runTest {
        val disk = object : Disk {
            override suspend fun names(dir: String) = emptyList<String>()
            override suspend fun read(path: String) = null to "no"
            override suspend fun write(path: String, content: String, modTime: Long) = null to "open notes/x.md: no such file or directory"
        }
        val doc = Doc(this, disk, "mac", "notes", null)
        doc.leave("an idea").join()
        assertEquals(Kept.Failed, doc.kept)
        assertNull(doc.path)
        assertEquals("an idea" to 0L, Doc.held[Doc.key("mac", null, "notes")])
    }
}
