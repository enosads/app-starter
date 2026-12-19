package com.example.starter

import com.example.starter.data.ApiException
import com.example.starter.data.AuthRepository
import com.example.starter.data.Session
import com.example.starter.data.TokenStoreException
import com.example.starter.data.TokenVault
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.yield
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okhttp3.mockwebserver.SocketPolicy
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Quando a sessão morre, e quando ela **não** morre (ADR 05). */
class ExpiredSessionTest {
    private class FakeVault(private val refuses: Boolean = false) : TokenVault {
        @Volatile override var accessToken: String? = "old"
        @Volatile override var refreshToken: String? = "r1"

        override fun store(session: Session) {
            if (refuses) throw TokenStoreException()
            accessToken = session.accessToken
            refreshToken = session.refreshToken
        }

        override fun clear() {
            accessToken = null
            refreshToken = null
        }
    }

    private val server = MockWebServer()
    private val refreshes = AtomicInteger()

    @After
    fun stop() = server.shutdown()

    /** `/v1/me` só aceita o token novo; a renovação responde o que o teste mandar. */
    private fun repository(vault: TokenVault, refresh: () -> MockResponse): AuthRepository {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse = when {
                request.path == "/v1/auth/refresh" -> {
                    refreshes.incrementAndGet()
                    refresh()
                }
                request.getHeader("Authorization") == "Bearer fresh" -> MockResponse().setBody(USER)
                else -> MockResponse().setResponseCode(401)
            }
        }
        return AuthRepository(vault, server.url("/").toString())
    }

    /** Chama `/v1/me` e devolve o erro, se houve, e quantas vezes a sessão foi dada por morta. */
    private fun outcome(repository: AuthRepository): Pair<ApiException?, Int> = runBlocking {
        var expirations = 0
        val listener = launch(start = CoroutineStart.UNDISPATCHED) {
            repository.sessionDidExpire.collect { expirations++ }
        }
        val failure = runCatching { repository.call { me() } }.exceptionOrNull() as ApiException?
        yield()
        listener.cancel()
        failure to expirations
    }

    private val renewed = MockResponse().setBody("""{"access_token":"fresh","refresh_token":"r2","user":$USER}""")

    @Test
    fun expiredAccessTokenIsRenewedAndTheCallRepeated() {
        val vault = FakeVault()
        assertEquals(null to 0, outcome(repository(vault) { renewed }))
        assertEquals("r2", vault.refreshToken)
    }

    @Test
    fun refusedRefreshExpiresTheSessionOnce() {
        val vault = FakeVault()
        val (_, expirations) = outcome(repository(vault) { MockResponse().setResponseCode(401) })
        assertEquals(1, expirations)
        assertNull(vault.refreshToken)
    }

    /** O erro caro: apagar a credencial porque o servidor tropeçou por um instante. */
    @Test
    fun serverErrorDuringRefreshKeepsTheSession() {
        val vault = FakeVault()
        val (failure, expirations) = outcome(repository(vault) { MockResponse().setResponseCode(500) })
        assertEquals("network", failure?.code)
        assertEquals(0, expirations)
        assertEquals("r1", vault.refreshToken)
    }

    @Test
    fun droppedConnectionDuringRefreshKeepsTheSession() {
        val vault = FakeVault()
        val (failure, expirations) = outcome(
            repository(vault) { MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AFTER_REQUEST) },
        )
        assertTrue("should be a network failure, and it was ${failure?.code}", failure?.offline == true)
        assertEquals(0, expirations)
        assertEquals("r1", vault.refreshToken)
    }

    @Test
    fun unreadableRefreshIsTransientAndDoesNotEscapeOkHttp() {
        val vault = FakeVault()
        val (failure, expirations) = outcome(repository(vault) { MockResponse().setBody("<html>") })
        assertEquals("network", failure?.code)
        assertEquals(0, expirations)
        assertEquals("r1", vault.refreshToken)
    }

    @Test
    fun sessionThatCannotBeSavedIsADeadSession() {
        val (_, expirations) = outcome(repository(FakeVault(refuses = true)) { renewed })
        assertEquals(1, expirations)
    }

    /** Duas renovações usariam o mesmo refresh token, e o servidor leria a segunda como roubo. */
    @Test
    fun simultaneousCallsShareOneRefresh() = runBlocking {
        val repository = repository(FakeVault()) { renewed.clone().setBodyDelay(200, TimeUnit.MILLISECONDS) }
        List(4) { async(Dispatchers.IO) { repository.call { me() } } }.awaitAll()
        assertEquals(1, refreshes.get())
    }

    private companion object {
        const val USER = """{"id":"1","name":"Ana","email":"ana@example.com","email_verified":false,"has_password":true,"roles":["publish"]}"""
    }
}
