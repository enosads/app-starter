package com.example.starter

import com.example.starter.data.TokenCipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class TokenCipherTest {
    private val key: SecretKey = KeyGenerator.getInstance("AES").apply { init(256) }.generateKey()

    @Test
    fun whatIsSealedOpensAndDoesNotShowTheToken() {
        val sealed = TokenCipher.seal(key, "token-123")
        assertFalse("token" in sealed)
        assertEquals("token-123", TokenCipher.open(key, sealed))
        assertNotEquals("the same token sealed twice repeats the IV", sealed, TokenCipher.seal(key, "token-123"))
    }

    @Test
    fun changedTextDoesNotOpen() {
        val sealed = TokenCipher.seal(key, "token-123")
        val changed = sealed.dropLast(4) + if (sealed.endsWith("AAA=")) "BBB=" else "AAA="
        assertThrows(Exception::class.java) { TokenCipher.open(key, changed) }
    }
}
