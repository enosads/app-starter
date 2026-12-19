package com.example.starter.data

import java.io.File
import kotlinx.serialization.json.Json

/**
 * Conta ao servidor que o app caiu (ADR 16). Na queda só se escreve num arquivo: o processo está
 * morrendo, e não dá tempo de falar com a rede. O envio é na abertura seguinte.
 */
class CrashReporter(private val file: File, private val version: String, private val system: String) {
    /** O sistema continua com a vez dele: é quem fecha o app e conta ao Google Play. */
    fun install() {
        val system = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { thread, error ->
            runCatching { save(error) }
            system?.uncaughtException(thread, error)
        }
    }

    fun save(error: Throwable) = file.writeText(Json.encodeToString(CrashReport.serializer(), report(error)))

    suspend fun sendPending(repository: AuthRepository) {
        if (!file.exists()) return
        val report = runCatching { Json.decodeFromString(CrashReport.serializer(), file.readText()) }.getOrNull()
        try {
            if (report != null) repository.call { reportCrash(report) }
            file.delete()
        } catch (_: ApiException) {
            // Fica para a próxima abertura.
        }
    }

    /**
     * Sem a mensagem do erro, que pode levar o que a pessoa digitou. Só a linha do app leva o número:
     * o do sistema muda a cada versão do Android, e separaria a mesma falha em várias.
     */
    private fun report(error: Throwable): CrashReport {
        val cause = generateSequence(error) { it.cause }.take(10).last()
        return CrashReport(
            platform = "android",
            appVersion = version,
            system = system,
            title = cause.javaClass.name.take(200),
            stack = cause.stackTrace.take(100).joinToString("\n") {
                val name = "${it.className}.${it.methodName}"
                if (it.className.startsWith(APP_PACKAGE)) "$name (${it.fileName}:${it.lineNumber})" else name
            }.take(20_000),
        )
    }

    private companion object {
        val APP_PACKAGE: String = CrashReporter::class.java.name.substringBefore(".data.")
    }
}
