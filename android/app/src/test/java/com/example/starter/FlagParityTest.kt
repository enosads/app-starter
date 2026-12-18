package com.example.starter

import com.example.starter.data.Flags
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * As três listas de bandeiras, comparadas: `Flags.kt`, `Flags.swift` e `features.go`.
 *
 * Chave que só o servidor conhece é uma bandeira que ninguém lê; chave que só o app conhece é
 * um interruptor que responde 422; e valor de fábrica diferente é o recurso que existe ou não
 * conforme o telefone.
 */
class FlagParityTest {
    @Test
    fun bothAppsShipTheSameDefaults() {
        assertEquals(swiftFlags(repoFile("ios/App/Sources/Core/Flags.swift")), Flags.factoryDefaults)
    }

    @Test
    fun backendKnowsTheSameKeys() {
        assertEquals(goFlags(repoFile("backend/internal/api/features.go")), Flags.factoryDefaults.keys)
    }

    /** Com as listas vazias a paridade passaria de graça: os parsers se provam sozinhos. */
    @Test
    fun parsersFindWhatIsThere() {
        val swift = """
            static let factoryDefaults: [String: Bool] = [
                // um comentário, com "aspas"
                "coral": true,
                "cantina": false,
            ]
        """.trimIndent()
        assertEquals(mapOf("coral" to true, "cantina" to false), swiftFlags(swift))
        assertEquals(setOf("coral", "cantina"), goFlags("var knownFlags = []string{\n\t\"coral\",\n\t\"cantina\",\n}"))
    }

    private fun swiftFlags(source: String): Map<String, Boolean> {
        val block = block(source, """static let factoryDefaults: \[String: Bool\] = \[(.*?)\n\s*\]""", "factoryDefaults do Swift")
        return Regex(""""(\w+)"\s*:\s*(true|false)\b""").findAll(block)
            .associate { it.groupValues[1] to it.groupValues[2].toBoolean() }
    }

    private fun goFlags(source: String): Set<String> {
        val block = block(source, """var knownFlags = \[\]string\{(.*?)\n\}""", "knownFlags do Go")
        return Regex(""""(\w+)"""").findAll(block).map { it.groupValues[1] }.toSet()
    }

    private fun block(source: String, pattern: String, what: String): String =
        Regex(pattern, RegexOption.DOT_MATCHES_ALL).find(source)?.groupValues?.get(1)
            ?: error("não achei o $what: se ele mudou de forma, este teste muda junto")
}
