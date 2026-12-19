package com.example.starter

import com.example.starter.data.AuthRepository
import com.example.starter.data.Feature
import com.example.starter.data.Flags
import com.example.starter.data.Role
import com.example.starter.data.Session
import com.example.starter.data.TokenVault
import com.example.starter.data.UiText
import com.example.starter.ui.AdminViewModel
import com.example.starter.ui.isOn
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Before
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class AdminTest {
    private object Vault : TokenVault {
        override val accessToken = "a"
        override val refreshToken = "r"
        override fun store(session: Session) = Unit
        override fun clear() = Unit
    }

    private val server = MockWebServer()
    private val model by lazy { AdminViewModel(AuthRepository(Vault, server.url("/").toString())) }

    @Before
    fun start() = Dispatchers.setMain(Dispatchers.Unconfined)

    @After
    fun stop() {
        Dispatchers.resetMain()
        server.shutdown()
    }

    private fun account(roles: String) = """{"id":"1","name":"Maria","email":"m@example.com","roles":[$roles]}"""

    private fun reply(body: String, status: Int = 200) = server.enqueue(MockResponse().setResponseCode(status).setBody(body))

    private fun request() = server.takeRequest(5, TimeUnit.SECONDS)!!.let { "${it.method} ${it.path}" }

    private fun waitFor(condition: () -> Boolean) {
        val end = System.currentTimeMillis() + 5_000
        while (!condition()) {
            check(System.currentTimeMillis() < end) { "it did not happen in 5 seconds" }
            Thread.sleep(5)
        }
    }

    @Test
    fun thePermissionShownIsTheOneTheServerConfirmed() {
        reply("""{"accounts":[${account("")}]}""")
        model.search("")
        waitFor { model.loaded }
        request()

        reply(account("\"publish\""))
        model.change(Role.PUBLISH, model.accounts.first(), granted = true)
        waitFor { model.accounts.first().roles == listOf("publish") }
        assertEquals("PUT /v1/admin/users/1/roles/publish", request())

        reply("""{"detail":"refused"}""", status = 422)
        model.change(Role.PUBLISH, model.accounts.first(), granted = false)
        waitFor { model.error != null }
        assertEquals(UiText.Plain("refused"), model.error)
        assertEquals("DELETE /v1/admin/users/1/roles/publish", request())
        assertEquals(listOf("publish"), model.accounts.first().roles)
    }

    /** "Carregar mais" continua a busca que está na tela. */
    @Test
    fun loadingMoreKeepsTheSearch() {
        repeat(2) { reply("""{"accounts":[${account("")}],"next_cursor":"c1"}""") }
        model.search("ma")
        waitFor { model.loaded }
        model.loadMore()
        waitFor { model.accounts.size == 2 }
        assertEquals("GET /v1/admin/users?query=ma", request())
        assertEquals("GET /v1/admin/users?query=ma&cursor=c1", request())
    }

    /** A bandeira que ninguém gravou aparece com o valor de fábrica, que é o que as pessoas veem. */
    @Test
    fun anUnsetFeatureShowsTheFactoryValue() {
        for ((key, factory) in Flags.factoryDefaults) {
            assertEquals(factory, Feature(key).isOn)
            assertEquals(!factory, Feature(key, enabled = !factory).isOn)
        }
        assertFalse(Feature("from_the_future").isOn)
    }
}
