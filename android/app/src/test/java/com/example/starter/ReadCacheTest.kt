package com.example.starter

import com.example.starter.data.CacheNotice
import com.example.starter.data.Note
import com.example.starter.data.ReadCache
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
    private val notes = listOf(Note("1", "Reunião", "Às 19h", OffsetDateTime.parse("2026-12-18T10:00:00-03:00")))

    @Test
    fun whatIsStoredIsWhatIsRead() {
        cache.store(notes)
        assertEquals(notes, cache.notes()?.notes)
    }

    @Test
    fun staleSnapshotIsNotServedAndNeitherIsOneFromTheFuture() {
        for (days in listOf(-8L, 8L)) {
            cache.store(notes, OffsetDateTime.now().plusDays(days))
            assertNull("retrato de $days dias", cache.notes())
        }
    }

    @Test
    fun corruptedFileReadsAsAbsent() {
        File(folder.root, ReadCache.NOTES_FILE).writeText("{pela metade")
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
        for ((hours, text) in listOf(1L to "hoje às 19h", 25L to "ontem às 19h", 49L to "em 20/09 às 19h")) {
            assertEquals(
                "Sem conexão — mostrando o que você viu $text",
                CacheNotice(offline = true, savedAt = now.minusHours(hours)).text(now),
            )
        }
    }
}
