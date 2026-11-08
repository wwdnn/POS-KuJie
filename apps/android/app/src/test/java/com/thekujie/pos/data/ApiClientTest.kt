package com.thekujie.pos.data

import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import org.json.JSONObject

class ApiClientTest {
    /** Minimal HTTP/1.1 stub on a raw socket; the android.jar classpath hides com.sun.net.httpserver. */
    class Stub(val status: Int, val body: String, val hits: AtomicInteger) {
        val socket = java.net.ServerSocket(0, 50, java.net.InetAddress.getByName("127.0.0.1"))
        private val pool = Executors.newCachedThreadPool()
        val url = "http://127.0.0.1:${socket.localPort}"
        init {
            pool.execute { while (!socket.isClosed) { val c = runCatching { socket.accept() }.getOrNull() ?: break; pool.execute { serve(c) } } }
        }
        private fun serve(c: java.net.Socket) = c.use {
            val input = it.getInputStream().bufferedReader()
            var length = 0
            while (true) { val line = input.readLine(); if (line.isNullOrEmpty()) break
                if (line.startsWith("Content-Length", true)) length = line.substringAfter(':').trim().toInt() }
            if (length > 0) input.skip(length.toLong())
            hits.incrementAndGet()
            val bytes = body.toByteArray()
            it.getOutputStream().apply { write("HTTP/1.1 $status X\r\nContent-Length: ${bytes.size}\r\nConnection: close\r\n\r\n".toByteArray()); write(bytes); flush() }
        }
        fun stop(@Suppress("UNUSED_PARAMETER") delay: Int) { socket.close(); pool.shutdownNow() }
    }

    private fun server(status: Int, body: String = "{}", hits: AtomicInteger = AtomicInteger()): Pair<Stub, String> =
        Stub(status, body, hits).let { it to it.url }

    @Test fun mapsSuccessConflictAndParseError() {
        val (s1, u1) = server(200, """{"data":{"n":7}}""")
        val ok = ApiClient(u1, MemoryTokenStore().apply { put("t") }).call("GET", "/x") { it.getJSONObject("data").getInt("n") }
        assertEquals(ApiResult.Success(7), ok); s1.stop(0)
        val (s2, u2) = server(409, """{"code":"X","detail":"dup"}""")
        assertIs<ApiResult.Conflict>(ApiClient(u2, MemoryTokenStore().apply { put("t") }).call("POST", "/x", JSONObject("{}")) { 1 }); s2.stop(0)
        val (s3, u3) = server(200, "not json")
        assertIs<ApiResult.ParseError>(ApiClient(u3, MemoryTokenStore().apply { put("t") }).call("GET", "/x") { 1 }); s3.stop(0)
    }

    @Test fun concurrent401ClearsTokenAndSignsOutOnce() {
        val (s, url) = server(401)
        val store = MemoryTokenStore().apply { put("old") }
        val signedOut = AtomicInteger()
        val client = ApiClient(url, store, onSignedOut = { signedOut.incrementAndGet() })
        val pool = Executors.newFixedThreadPool(8); val start = CountDownLatch(1)
        val results = (1..8).map { pool.submit<ApiResult<Int>> { start.await(); client.call("GET", "/x") { 1 } } }
        start.countDown()
        results.forEach { assertEquals(ApiResult.Unauthorized, it.get()) }
        assertEquals(1, signedOut.get()); assertFalse(client.hasToken)
        pool.shutdown(); s.stop(0)
    }

    @Test fun noTokenMeansUnauthorizedWithoutNetwork() {
        val hits = AtomicInteger(); val (s, url) = server(200, "{}", hits)
        assertEquals(ApiResult.Unauthorized, ApiClient(url, MemoryTokenStore()).call("GET", "/x") { 1 })
        assertEquals(0, hits.get()); s.stop(0)
    }

    @Test fun writeWithoutResponseIsUnknownCommitReadIsNetworkError() {
        val s = java.net.ServerSocket(0)
        Thread { while (true) runCatching { s.accept().close() } }.apply { isDaemon = true }.start()
        val client = ApiClient("http://127.0.0.1:${s.localPort}", MemoryTokenStore().apply { put("t") }, timeoutMs = 1000)
        assertEquals(ApiResult.UnknownCommit, client.call("POST", "/x", JSONObject("{}")) { 1 })
        assertIs<ApiResult.NetworkError>(client.call("GET", "/x") { 1 }); s.close()
    }
}
