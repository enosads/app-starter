package com.example.starter.data

import java.io.File
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import java.time.Duration
import java.time.OffsetDateTime
import java.time.format.TextStyle
import java.util.Locale
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

/**
 * O retrato em disco da última lista de avisos (ADR 07).
 *
 * **Não é banco, não é fila e não é histórico**: é o que a tela desenhou por último. Nada
 * aqui lança. Gêmeo do `ReadCache.swift`. Recebe um [File], e não um `Context`: é o que o
 * torna testável na JVM.
 */
class ReadCache(private val directory: File) {
    private val json = Json { ignoreUnknownKeys = true }

    @Serializable
    data class Notes(
        val version: Int,
        @Serializable(with = OffsetDateTimeSerializer::class)
        val savedAt: OffsetDateTime,
        val notes: List<Note>,
    )

    fun notes(): Notes? = runCatching {
        json.decodeFromString<Notes>(File(directory, NOTES_FILE).readText())
    }.getOrNull()?.takeIf { it.version == VERSION && isFresh(it.savedAt, OffsetDateTime.now()) }

    /** O cursor **não** atravessa o disco: sem rede não aparece "carregar mais". */
    fun store(notes: List<Note>, savedAt: OffsetDateTime = OffsetDateTime.now()) {
        runCatching {
            directory.mkdirs()
            val partial = File(directory, "$NOTES_FILE.tmp")
            partial.writeText(json.encodeToString(Notes(VERSION, savedAt, notes)))
            // App morto no meio da escrita não deixa arquivo pela metade.
            Files.move(
                partial.toPath(), File(directory, NOTES_FILE).toPath(),
                StandardCopyOption.REPLACE_EXISTING, StandardCopyOption.ATOMIC_MOVE,
            )
        }
    }

    /**
     * Chamada em **toda porta que deixa a conta**, e ao entrar. Sessão expirada não passa por
     * aqui: a tela não se esvazia atrás da folha de login (ADR 05).
     */
    fun clear() {
        runCatching { File(directory, NOTES_FILE).delete() }
    }

    companion object {
        /** A forma do que está em disco. Subir este número invalida o guardado. */
        const val VERSION = 1
        const val NOTES_FILE = "notes.json"
        private val maxAge: Duration = Duration.ofDays(7)

        /** **Valor absoluto**: um retrato do futuro é relógio que andou para trás. */
        fun isFresh(savedAt: OffsetDateTime, now: OffsetDateTime): Boolean =
            Duration.between(savedAt, now).abs() <= maxAge
    }
}

/** A faixa que diz que a tela mostra o retrato, e de quando. */
data class CacheNotice(val offline: Boolean, val savedAt: OffsetDateTime) {
    fun text(now: OffsetDateTime = OffsetDateTime.now()): String {
        val prefix = if (offline) "No connection" else "Could not refresh"
        return "$prefix — showing what you saw ${relativeTime(savedAt, now)}"
    }

    companion object {
        /** `today at 19:00`, `yesterday at 19:00`, `on Sep 20 at 19:00`. */
        fun relativeTime(instant: OffsetDateTime, now: OffsetDateTime): String {
            val local = instant.withOffsetSameInstant(now.offset)
            val day = when (local.toLocalDate()) {
                now.toLocalDate() -> "today"
                now.toLocalDate().minusDays(1) -> "yesterday"
                else -> "on ${local.month.getDisplayName(TextStyle.SHORT, Locale.ENGLISH)} ${local.dayOfMonth}"
            }
            return "$day at %02d:00".format(Locale.ENGLISH, local.hour)
        }
    }
}
