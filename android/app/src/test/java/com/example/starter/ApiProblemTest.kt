package com.example.starter

import com.example.starter.data.ApiProblem
import com.example.starter.data.ApiProblem.FieldError
import org.junit.Assert.assertEquals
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
}
