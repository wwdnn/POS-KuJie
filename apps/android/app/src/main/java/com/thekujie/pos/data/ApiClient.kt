package com.thekujie.pos.data

import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.util.UUID
import org.json.JSONObject

/** Bearer token persistence. Production impl is Keystore-backed ([SecureTokenStore]). */
interface TokenStore {
    fun get(): String?
    fun put(token: String)
    fun clear()
}

class MemoryTokenStore : TokenStore {
    @Volatile private var token: String? = null
    override fun get() = token
    override fun put(token: String) { this.token = token }
    override fun clear() { token = null }
}

sealed interface ApiResult<out T> {
    data class Success<T>(val value: T) : ApiResult<T>
    data class HttpError(val status: Int, val code: String, val message: String) : ApiResult<Nothing>
    data class Conflict(val code: String, val message: String) : ApiResult<Nothing>
    data class NetworkError(val cause: Throwable) : ApiResult<Nothing>
    data class ParseError(val cause: Throwable) : ApiResult<Nothing>
    /** Write was sent but no response arrived: it may or may not have been applied. */
    data object UnknownCommit : ApiResult<Nothing>
    data object Unauthorized : ApiResult<Nothing>
}

class ApiFailure(val result: ApiResult<*>, message: String) : Exception(message)

fun <T> ApiResult<T>.orThrow(): T = when (this) {
    is ApiResult.Success -> value
    is ApiResult.HttpError -> throw ApiFailure(this, message)
    is ApiResult.Conflict -> throw ApiFailure(this, message)
    is ApiResult.NetworkError -> throw ApiFailure(this, "Jaringan bermasalah. Periksa koneksi lalu coba lagi.")
    is ApiResult.ParseError -> throw ApiFailure(this, "Respons server tidak dikenali.").initCause(cause)
    ApiResult.UnknownCommit -> throw ApiFailure(this, "Hasil pengiriman belum pasti. Periksa dulu sebelum mengulang.")
    ApiResult.Unauthorized -> throw ApiFailure(this, "Sesi berakhir. Masuk lagi.")
}

/**
 * The only HTTP entry point. The server issues one opaque token without a refresh endpoint,
 * so a 401 clears the token once (serialized) and every caller sees [ApiResult.Unauthorized].
 */
class ApiClient(
    private val baseUrl: String,
    private val tokens: TokenStore,
    private val onSignedOut: () -> Unit = {},
    private val timeoutMs: Int = 10_000,
    /** Reads fail fast so the offline banner follows within one heartbeat; writes keep the long timeout (uploads). */
    private val readTimeoutMs: Int = 4_000,
) {
    private val lock = Any()

    val hasToken: Boolean get() = tokens.get() != null
    fun saveToken(token: String) = tokens.put(token)
    fun clearToken() { tokens.clear(); onSignedOut() }

    fun <T> call(
        method: String,
        path: String,
        body: JSONObject? = null,
        authenticated: Boolean = true,
        raw: ByteArray? = null,
        contentType: String = "application/json",
        parse: (JSONObject) -> T,
    ): ApiResult<T> {
        val sent = if (authenticated) tokens.get() else null
        if (authenticated && sent == null) return ApiResult.Unauthorized
        val connection = try { URL(baseUrl + path).openConnection() as HttpURLConnection } catch (e: IOException) { NetworkStatus.report(false); return ApiResult.NetworkError(e) }
        var written = false
        try {
            connection.requestMethod = method
            val quick = method == "GET"
            connection.connectTimeout = if (quick) readTimeoutMs else timeoutMs
            connection.readTimeout = if (quick) readTimeoutMs else timeoutMs
            connection.setRequestProperty("Accept", "application/json")
            if (quick) connection.setRequestProperty("Connection", "close") // a pooled socket can outlive the route and hide an outage
            connection.setRequestProperty("X-Request-Id", UUID.randomUUID().toString())
            sent?.let { connection.setRequestProperty("Authorization", "Bearer $it") }
            if (body != null || raw != null) {
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", contentType)
                connection.outputStream.use { it.write(raw ?: body.toString().toByteArray(Charsets.UTF_8)) }
            }
            written = method != "GET"
            val status = connection.responseCode
            NetworkStatus.report(true)
            val text = (if (status in 200..299) connection.inputStream else connection.errorStream)
                ?.bufferedReader()?.use { it.readText() }.orEmpty()
            if (status == 401 && sent != null) {
                synchronized(lock) {
                    if (tokens.get() == sent) { tokens.clear(); onSignedOut() }
                }
                return ApiResult.Unauthorized
            }
            if (status !in 200..299) return httpError(status, text)
            return try { ApiResult.Success(parse(JSONObject(text.ifBlank { "{}" }))) } catch (e: Exception) { ApiResult.ParseError(e) }
        } catch (e: IOException) {
            NetworkStatus.report(false)
            return if (written) ApiResult.UnknownCommit else ApiResult.NetworkError(e)
        } finally {
            connection.disconnect()
        }
    }

    /** Long-lived GET for SSE. Caller owns the connection (disconnect it). Null: no token. A 401 signs out like [call]. */
    fun openStream(path: String, readTimeoutMs: Int): HttpURLConnection? {
        val sent = tokens.get() ?: return null
        val connection = URL(baseUrl + path).openConnection() as HttpURLConnection
        connection.connectTimeout = timeoutMs
        connection.readTimeout = readTimeoutMs
        connection.setRequestProperty("Accept", "text/event-stream")
        connection.setRequestProperty("Authorization", "Bearer $sent")
        if (connection.responseCode == 401) {
            synchronized(lock) { if (tokens.get() == sent) { tokens.clear(); onSignedOut() } }
            connection.disconnect(); return null
        }
        return connection
    }

    private fun httpError(status: Int, text: String): ApiResult<Nothing> {
        val json = runCatching { JSONObject(text) }.getOrNull()
        val code = json?.optString("code").orEmpty()
        val message = when (code) {
            "QRIS_VERIFICATION_FAILED" -> "Verifikasi QRIS gagal. Referensi sudah dipakai atau pesanan sudah diverifikasi. Periksa mutasi dan coba lagi."
            "NOT_FOUND" -> "Pesanan tidak ditemukan. Muat ulang daftar pesanan."
            else -> json?.optString("detail", "Permintaan gagal.") ?: "Permintaan gagal."
        }
        return if (status == 409) ApiResult.Conflict(code, message) else ApiResult.HttpError(status, code, message)
    }
}
