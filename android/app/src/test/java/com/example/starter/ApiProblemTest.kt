package com.example.starter

import com.example.starter.data.ApiProblem
import com.example.starter.data.ApiProblem.FieldError
import com.example.starter.data.UiText
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test

class ApiProblemTest {
    private val unknown = FieldError("unexpected property")

    @Test
    fun fieldTheServerDoesNotKnowIsNotThePersonsMistake() {
        assertEquals(UiText.Resource(R.string.server_outdated), ApiProblem(detail = "invalid", errors = listOf(unknown)).screenPhrase)
        assertEquals(UiText.Plain("invalid"), ApiProblem(detail = "invalid", errors = listOf(unknown, FieldError("too short"))).screenPhrase)
        assertEquals(UiText.Plain("invalid"), ApiProblem(detail = "invalid").screenPhrase)
    }

    /** Lido do JSON, como o app faz: montar o objeto à mão não prova que ele se lê. */
    @Test
    fun serverPhraseIsReadFromTheJson() {
        val json = Json { ignoreUnknownKeys = true }
        val body = """{"type":"/errors/wrong-password","title":"No permission","status":403,"detail":"wrong password"}"""
        val problem = json.decodeFromString<ApiProblem>(body)
        assertEquals("wrong_password", problem.code)
        assertEquals(UiText.Plain("wrong password"), problem.screenPhrase)
    }

    /**
     * Um `companion` privado num modelo esconde o leitor do JSON **só no aparelho**: na JVM o
     * teste de cima passa, e no app todo erro do servidor vira "sem servidor".
     */
    @Test
    fun modelsHaveNoPrivateCompanion() {
        val models = repoFile("android/app/src/main/java/com/example/starter/data/Models.kt")
        assertFalse("private companion" in models)
    }
}
