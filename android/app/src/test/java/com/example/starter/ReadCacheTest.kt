package com.example.starter

import com.example.starter.data.CacheNotice
import com.example.starter.data.Note
import com.example.starter.data.ReadCache
import com.example.starter.data.UiText
import java.io.File
import java.time.OffsetDateTime
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

/** O retrato em disco (ADR 07): grava, lê, corrompe, expira e apaga de verdade. */
class ReadCacheTest {
    @get:Rule
    val folder = TemporaryFolder()

    private val cache by lazy { ReadCache(folder.root) }
    private val notes = listOf(Note(id = "1", title = "Meeting", body = "At 7 PM", createdAt = OffsetDateTime.parse("2026-12-18T10:00:00-03:00")))

    @Test
    fun whatIsStoredIsWhatIsRead() {
        cache.store(notes)
        assertEquals(notes, cache.notes()?.notes)
    }

    @Test
    fun staleSnapshotIsNotServedAndNeitherIsOneFromTheFuture() {
        for (days in listOf(-8L, 8L)) {
            cache.store(notes, OffsetDateTime.now().plusDays(days))
            assertNull("snapshot from $days days ago", cache.notes())
        }
    }

    @Test
    fun corruptedFileReadsAsAbsent() {
        File(folder.root, ReadCache.NOTES_FILE).writeText("{cut in half")
        assertNull(cache.notes())
    }

    @Test
    fun clearForgets() {
        cache.store(notes)
        cache.clear()
        assertNull(cache.notes())
    }

    @Test
    fun noticeSaysHowOldTheSnapshotIs() {
        val now = OffsetDateTime.parse("2026-09-22T20:00:00-03:00")
        val cases = listOf(1L to R.string.offline_today, 25L to R.string.offline_yesterday, 49L to R.string.offline_on_date)
        for ((hours, id) in cases) {
            val text = CacheNotice(offline = true, savedAt = now.minusHours(hours)).text(now)
            assertEquals(id, (text as UiText.Resource).id)
        }
    }
}
