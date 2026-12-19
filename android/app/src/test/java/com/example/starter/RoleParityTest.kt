package com.example.starter

import com.example.starter.data.Role
import com.example.starter.data.can
import com.example.starter.data.User
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** As permissões do app são as do `parseRole` do backend (ADR 04). */
class RoleParityTest {
    @Test
    fun rolesMatchTheBackend() {
        val backend = Regex("""case sqlc\.Role(\w+):""").findAll(repoFile("backend/internal/api/admin.go"))
            .map { it.groupValues[1].replace(Regex("(?<=.)(?=\\p{Lu})"), "_").lowercase() }.toSet()
        assertTrue("the parser found no role in admin.go", backend.isNotEmpty())
        assertEquals(backend, Role.entries.map { it.wire }.toSet())
    }

    @Test
    fun adminContainsEveryPermission() {
        val admin = User(id = "1", name = "Ana", email = "ana@example.com", emailVerified = true, hasPassword = true, roles = listOf("admin"))
        assertTrue(Role.entries.all(admin::can))
        assertFalse(admin.copy(roles = listOf("publish")).can(Role.TESTS))
    }
}
