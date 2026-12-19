package com.example.starter

import com.example.starter.data.ApiException
import com.example.starter.data.AuthRepository
import com.example.starter.data.PhotoChange
import com.example.starter.data.Session
import com.example.starter.data.TokenVault
import kotlinx.coroutines.runBlocking
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class EditProfileTest {
    private object Vault : TokenVault {
        override val accessToken = "a"
        override val refreshToken = "r"
        override fun store(session: Session) = Unit
        override fun clear() = Unit
    }

    private val server = MockWebServer()
    private val repository by lazy { AuthRepository(Vault, server.url("/").toString()) }

    @After
    fun stop() = server.shutdown()

    private fun enqueueUpload(storageStatus: Int) {
        server.enqueue(MockResponse().setBody("""{"uploads":[{"key":"signed","upload_url":"${server.url("/avatar.jpg")}"}]}"""))
        server.enqueue(MockResponse().setResponseCode(storageStatus))
    }

    /** O token é da API: mandá-lo ao armazenamento entregaria a sessão a outra empresa. */
    @Test
    fun thePhotoGoesToStorageWithoutTheToken() = runBlocking {
        enqueueUpload(200)
        server.enqueue(MockResponse().setBody(USER))
        repository.updateProfile("Ana", PhotoChange.Replace("jpeg".toByteArray()))

        assertEquals("Bearer a", server.takeRequest().getHeader("Authorization"))
        val upload = server.takeRequest()
        assertEquals("PUT /avatar.jpg", "${upload.method} ${upload.path}")
        assertNull(upload.getHeader("Authorization"))
        assertEquals("image/jpeg", upload.getHeader("Content-Type"))
        assertEquals("""{"name":"Ana","photo_key":"signed"}""", server.takeRequest().body.readUtf8())
    }

    @Test
    fun aFailedUploadDoesNotTouchTheProfile() = runBlocking {
        enqueueUpload(403)
        val failure = runCatching { repository.updateProfile("Ana", PhotoChange.Replace("jpeg".toByteArray())) }
        assertTrue(failure.exceptionOrNull() is ApiException)
        assertEquals(2, server.requestCount)
    }

    /** "Não mexi na foto" e "tirei a foto" são pedidos diferentes. */
    @Test
    fun keepingAndRemovingThePhotoAreDifferentRequests() = runBlocking {
        repeat(2) { server.enqueue(MockResponse().setBody(USER)) }
        repository.updateProfile("Ana", PhotoChange.Keep)
        repository.updateProfile("Ana", PhotoChange.Remove)
        assertEquals("""{"name":"Ana"}""", server.takeRequest().body.readUtf8())
        assertEquals("""{"name":"Ana","photo_key":""}""", server.takeRequest().body.readUtf8())
    }

    private companion object {
        const val USER = """{"id":"1","name":"Ana","email":"a@b.co","email_verified":true,"has_password":true,"roles":[]}"""
    }
}
