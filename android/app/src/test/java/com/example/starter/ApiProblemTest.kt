package com.example.starter

import com.example.starter.data.ApiProblem
import com.example.starter.data.ApiProblem.FieldError
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Test

class ApiProblemTest {
    private val unknown = FieldError("unexpected property")

    @Test
    fun fieldTheServerDoesNotKnowIsNotThePersonsMistake() {
        assertNotEquals("invalid", ApiProblem(detail = "invalid", errors = listOf(unknown)).screenPhrase)
        assertEquals("invalid", ApiProblem(detail = "invalid", errors = listOf(unknown, FieldError("too short"))).screenPhrase)
        assertEquals("invalid", ApiProblem(detail = "invalid").screenPhrase)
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
