package com.thekujie.pos.data

import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class NetworkStatusTest {
    @AfterTest fun reset() { NetworkStatus.report(true); NetworkStatus.onChange = {} }

    @Test fun twoFailuresInARowGoOfflineOneSuccessRecovers() {
        val seen = mutableListOf<Boolean>(); NetworkStatus.onChange = { seen += it }
        NetworkStatus.report(false); assertTrue(NetworkStatus.online)
        NetworkStatus.report(true); NetworkStatus.report(false); assertTrue(NetworkStatus.online) // streak was reset
        NetworkStatus.report(false); assertFalse(NetworkStatus.online)
        NetworkStatus.report(false); NetworkStatus.report(true); assertTrue(NetworkStatus.online)
        assertEquals(listOf(false, true), seen)
    }

    @Test fun refusedGetsFlipOfflineAfterTwoThenAnyAnswerRecovers() {
        val dead = java.net.ServerSocket(0).also { it.close() } // port that refuses
        val client = ApiClient("http://127.0.0.1:${dead.localPort}", MemoryTokenStore().apply { put("t") })
        client.call("GET", "/x") { 1 }; assertTrue(NetworkStatus.online)
        client.call("GET", "/x") { 1 }; assertFalse(NetworkStatus.online)
        val s = java.net.ServerSocket(0)
        Thread { runCatching { s.accept().use { c -> c.getInputStream().read(ByteArray(512)); c.getOutputStream().write("HTTP/1.1 500 X\r\nContent-Length: 0\r\nConnection: close\r\n\r\n".toByteArray()) } } }.apply { isDaemon = true }.start()
        ApiClient("http://127.0.0.1:${s.localPort}", MemoryTokenStore().apply { put("t") }).call("GET", "/x") { 1 }
        assertTrue(NetworkStatus.online); s.close() // even an error status proves the server is reachable
    }

    @Test fun readTimeoutIsShortForGetsSoTheBannerIsQuick() {
        val s = java.net.ServerSocket(0) // accepts, never answers
        val client = ApiClient("http://127.0.0.1:${s.localPort}", MemoryTokenStore().apply { put("t") }, timeoutMs = 10_000, readTimeoutMs = 300)
        val t = System.currentTimeMillis(); client.call("GET", "/x") { 1 }
        assertTrue(System.currentTimeMillis() - t < 3000); s.close()
    }
}
