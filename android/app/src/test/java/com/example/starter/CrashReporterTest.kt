package com.example.starter

import com.example.starter.data.AuthRepository
import com.example.starter.data.CrashReport
import com.example.starter.data.CrashReporter
import com.example.starter.data.Session
import com.example.starter.data.TokenVault
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

class CrashReporterTest {
    private object NoSession : TokenVault {
        override val accessToken: String? = null
        override val refreshToken: String? = null
        override fun store(session: Session) = Unit
        override fun clear() = Unit
    }

    @get:Rule
    val folder = TemporaryFolder()

    private val server = MockWebServer()
    private val file by lazy { folder.root.resolve("crash.json") }
    private val reporter by lazy { CrashReporter(file, "1.0 (1)", "Android 16") }

    @After
    fun stop() = server.shutdown()

    private fun send(status: Int) = runBlocking {
        server.enqueue(MockResponse().setResponseCode(status))
        reporter.sendPending(AuthRepository(NoSession, server.url("/").toString()))
    }

    @Test
    fun `the report has the cause and never the message`() {
        reporter.save(RuntimeException("outer", IllegalStateException("secret typed by someone")))
        assertFalse("secret" in file.readText())
        val report = Json.decodeFromString(CrashReport.serializer(), file.readText())
        assertEquals("java.lang.IllegalStateException", report.title)
        val lines = report.stack.lines()
        assertTrue(lines[0], lines[0].startsWith("com.example.starter.CrashReporterTest."))
        assertTrue(lines[0], Regex(""".* \(CrashReporterTest\.kt:\d+\)""").matches(lines[0]))
        assertTrue("only the app's lines have a number", lines.none { "(" in it && "com.example.starter" !in it })
    }

    @Test
    fun `a report waits for the server and leaves when delivered`() {
        reporter.save(IllegalStateException())
        send(503)
        assertTrue("the server was down and the report was lost", file.exists())
        send(204)
        assertFalse(file.exists())
        assertEquals("/v1/crashes", server.takeRequest(5, TimeUnit.SECONDS)!!.path)
    }
}
