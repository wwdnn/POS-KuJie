package com.thekujie.pos.data

import com.thekujie.pos.domain.ActionEnvelope
import com.thekujie.pos.BuildConfig
import com.thekujie.pos.domain.LoginCredentials
import com.thekujie.pos.domain.OpeningSummary
import java.net.HttpURLConnection
import java.net.URL
import java.time.Instant
import java.util.UUID
import org.json.JSONArray
import org.json.JSONObject

sealed interface ActionResult {
    data class Opened(val session: OperationalSession) : ActionResult
    data object AlreadyOpen : ActionResult
    data class Failed(val message: String) : ActionResult
}

class StaffRemoteDataSource {
    companion object {
        private val BASE_URL = BuildConfig.API_BASE_URL + "/api/v1/staff"
    }

    private var token: String? = null

    fun login(credentials: LoginCredentials): StaffUser {
        val body = JSONObject()
            .put("username", credentials.username)
            .put("password", credentials.password)
        val data = request("POST", "/auth/login", body).getJSONObject("data")
        token = data.getString("token")
        return user(data.getJSONObject("user"))
    }

    fun me(): StaffUser? {
        if (token == null) return null
        return user(request("GET", "/me").getJSONObject("data"))
    }

    fun currentSession(): OperationalSession? {
        if (token == null) return null
        return session(request("GET", "/operational-sessions/current").getJSONObject("data"))
    }

    fun sendAction(action: ActionEnvelope): ActionResult {
        val body = JSONObject()
            .put("action_id", action.action_id)
            .put("type", action.type)
            .put("payload", JSONObject(action.payload.mapValues { (key, value) ->
                if (key == "physical_amount_rp") value.toLong() else value
            }))
            .put("occurred_at", Instant.now().toString())
        return try {
            ActionResult.Opened(session(request("POST", "/actions", body).getJSONObject("data"))!!)
        } catch (error: ApiException) {
            if (error.status == 409) ActionResult.AlreadyOpen else ActionResult.Failed(error.message ?: "Aksi gagal.")
        }
    }

    fun awaitingVerification(): List<QrisOrder> = QrisOrderParser.list(request("GET", "/orders?status=awaiting_verification"))

    fun orders(status: String): List<QrisOrder> = QrisOrderParser.list(request("GET", "/orders?status=$status"))

    fun order(code: String): QrisOrder = QrisOrderParser.order(request("GET", "/orders/$code").getJSONObject("data"))

    fun verifyQris(id: String, reference: String, amountRp: Long): QrisOrder = QrisOrderParser.verified(
        request("POST", "/orders/$id/verify-qris", JSONObject()
            .put("provider_reference", reference).put("amount_rp", amountRp))
    )

    fun markNotFound(id: String): QrisOrder = QrisOrderParser.updated(request("POST", "/orders/$id/mark-not-found"))
    fun cancelNotFound(id: String, reason: String): QrisOrder = QrisOrderParser.updated(request("POST", "/orders/$id/cancel-not-found", JSONObject().put("reason", reason)))
    fun latePayment(id: String, reference: String, amountRp: Long): QrisOrder = QrisOrderParser.verified(request("POST", "/orders/$id/late-payment", JSONObject().put("provider_reference", reference).put("amount_rp", amountRp)))
    fun linkDoublePayment(id: String, reference: String): QrisOrder = QrisOrderParser.verified(request("POST", "/orders/$id/link-double-payment", JSONObject().put("provider_reference", reference)))
    fun refunds(id: String): List<QrisRefund> = QrisRefundParser.list(request("GET", "/orders/$id/refunds"))
    fun completeRefund(id: String, method: String, ref: String): QrisRefund = QrisRefundParser.completed(request("POST", "/refunds/$id/complete", JSONObject().put("method", method).put("ref", ref)))
    fun addCorrection(id: String, reason: String, kind: String, amountRp: Long, itemLines: String): QrisOrder = QrisOrderParser.updated(request("POST", "/orders/$id/corrections", JSONObject().put("reason", reason).put("kind", kind).put("amount_rp", amountRp).put("item_lines", itemLines)))
    fun progress(id: String): JSONArray = request("GET", "/orders/$id/progress").getJSONObject("data").getJSONArray("items")
    fun syncPush(batch: JSONObject): JSONObject = request("POST", "/../sync/push", batch)
    fun syncChanges(cursor: String, limit: Int): JSONObject = request("GET", "/../sync/changes?cursor=$cursor&limit=$limit")

    private fun user(value: JSONObject): StaffUser = StaffUser(
        value.getString("user_id"),
        value.getString("username"),
        value.getString("name"),
        value.getString("role").uppercase()
    )

    private fun session(value: JSONObject): OperationalSession? {
        if (value.optString("status") == "not_open") return null
        val status = when (value.getString("status")) {
            "active_accepting" -> "AKTIF"
            "stopped_accepting" -> "BERHENTI_MENERIMA"
            "pending_close" -> "CLOSING_TERTUNDA"
            "closed" -> "DITUTUP"
            else -> "BELUM_DIBUKA"
        }
        return OperationalSession(
            value.getString("session_id"), status, value.getLong("physical_amount_rp"),
            null, value.optString("difference_reason"), "",
            Instant.parse(value.getString("opened_at")).toEpochMilli()
        )
    }

    fun request(method: String, path: String, body: JSONObject? = null): JSONObject {
        val connection = (URL(BASE_URL + path).openConnection() as HttpURLConnection)
        try {
            connection.requestMethod = method
            connection.connectTimeout = 10000
            connection.readTimeout = 10000
            connection.setRequestProperty("Accept", "application/json")
            token?.let { connection.setRequestProperty("Authorization", "Bearer $it") }
            if (body != null) {
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", "application/json")
                connection.outputStream.use { it.write(body.toString().toByteArray(Charsets.UTF_8)) }
            }
            val status = connection.responseCode
            val stream = if (status in 200..299) connection.inputStream else connection.errorStream
            val response = stream?.bufferedReader()?.use { it.readText() }.orEmpty()
            val json = JSONObject(response)
            if (status !in 200..299) {
                val message = when (json.optString("code")) {
                    "QRIS_VERIFICATION_FAILED" -> "Verifikasi QRIS gagal. Referensi sudah dipakai atau pesanan sudah diverifikasi. Periksa mutasi dan coba lagi."
                    "NOT_FOUND" -> "Pesanan tidak ditemukan. Muat ulang daftar pesanan."
                    else -> json.optString("detail", "Permintaan gagal.")
                }
                throw ApiException(status, message)
            }
            return json
        } catch (error: ApiException) {
            throw error
        } catch (error: Exception) {
            throw IllegalStateException("Jaringan bermasalah. Periksa koneksi lalu coba lagi.", error)
        } finally {
            connection.disconnect()
        }
    }

    private class ApiException(val status: Int, message: String) : Exception(message)
}

class StaffRepository(private val remote: StaffRemoteDataSource, private val database: PosDatabase) {
    private val syncEngine = SyncEngine(remote, database)
    fun syncEngine(): SyncEngine = syncEngine
    fun localOrders(): List<LocalOrder> = database.localOrderDao().all()
    fun queueTicket(order: LocalOrder, group: com.thekujie.pos.domain.WorkGroupProgress, lines: List<String>, reprint: Boolean) {
        database.printDao().insert(PrintTicket(
            id = "${order.id}/${group.groupId}" + if (reprint) "/r" else "",
            orderId = order.id, orderCode = order.code, queueNumber = order.queueNumber,
            groupId = group.groupId, groupName = group.groupName,
            linesJson = JSONArray(lines).toString(), reprint = reprint))
    }
    fun markPrinted(order: LocalOrder, group: com.thekujie.pos.domain.WorkGroupProgress) {
        database.printDao().markPrinted("${order.id}/${group.groupId}", System.currentTimeMillis())
    }
    fun login(credentials: LoginCredentials): StaffUser = remote.login(credentials).also { database.staffDao().upsert(it) }
    fun currentStaff(): StaffUser? = remote.me()
    fun currentSession(): OperationalSession? = remote.currentSession() ?: database.sessionDao().latest()
    fun awaitingVerification(): List<QrisOrder> = remote.awaitingVerification()
    fun orders(status: String): List<QrisOrder> = remote.orders(status)
    fun order(code: String): QrisOrder = remote.order(code)
    fun verifyQris(id: String, reference: String, amountRp: Long): QrisOrder = remote.verifyQris(id, reference, amountRp)
    fun markNotFound(id: String): QrisOrder = remote.markNotFound(id)
    fun cancelNotFound(id: String, reason: String): QrisOrder = remote.cancelNotFound(id, reason)
    fun latePayment(id: String, reference: String, amountRp: Long): QrisOrder = remote.latePayment(id, reference, amountRp)
    fun linkDoublePayment(id: String, reference: String): QrisOrder = remote.linkDoublePayment(id, reference)
    fun refunds(id: String): List<QrisRefund> = remote.refunds(id)
    fun completeRefund(id: String, method: String, ref: String): QrisRefund = remote.completeRefund(id, method, ref)
    fun addCorrection(id: String, reason: String, kind: String, amountRp: Long, itemLines: String): QrisOrder = remote.addCorrection(id, reason, kind, amountRp, itemLines)

    fun openSession(summary: OpeningSummary): ActionResult {
        val payload = mutableMapOf(
            "session_id" to UUID.randomUUID().toString(),
            "physical_amount_rp" to summary.openingCash.toString()
        )
        summary.reason?.let { payload["difference_reason"] = it }
        val result = remote.sendAction(ActionEnvelope(UUID.randomUUID().toString(), "session.open", payload))
        if (result is ActionResult.Opened) database.sessionDao().upsert(result.session)
        return result
    }

    // P6: cashier POS cash sale, offline-first via outbox.
    fun cashSale(orderId: String, tableId: String?, serviceType: String, items: List<Pair<String, Int>>, acceptedTotalRp: Long, cashTenderedRp: Long, offline: Boolean): JSONObject {
        val payload = JSONObject()
            .put("order_id", orderId)
            .put("service_type", serviceType)
            .put("items", JSONArray(items.map { JSONObject().put("menu_id", it.first).put("quantity", it.second) }))
            .put("accepted_total_rp", acceptedTotalRp)
            .put("cash_tendered_rp", cashTenderedRp)
        tableId?.let { payload.put("table_id", it) }
        return if (offline) {
            syncEngine.enqueue("order.record_cash_sale", payload)
            JSONObject().put("queued", true)
        } else {
            val batch = JSONObject().put("actions", JSONArray().put(JSONObject()
                .put("action_id", UUID.randomUUID().toString())
                .put("type", "order.record_cash_sale")
                .put("occurred_at", Instant.now().toString())
                .put("payload", payload)))
            remote.syncPush(batch).getJSONObject("data").getJSONArray("results").getJSONObject(0)
        }
    }

    fun settings(): JSONObject = remote.request("GET", "/../settings").getJSONObject("data")

    fun closingCheck(sessionId: String): JSONObject = remote.request("GET", "/operational-sessions/$sessionId/closing-check").getJSONObject("data")

    fun recordCashCount(accountId: String, physicalRp: Long, reason: String?): JSONObject {
        val body = JSONObject().put("account_id", accountId).put("physical_amount_rp", physicalRp)
        reason?.let { body.put("difference_reason", it) }
        return remote.request("POST", "/cash-counts", body).getJSONObject("data")
    }

    fun closeSession(sessionId: String, finalCountId: String): JSONObject =
        remote.request("POST", "/operational-sessions/$sessionId/close",
            JSONObject().put("final_count_id", finalCountId).put("declared_paper_entries_complete", true))
            .getJSONObject("data")
}
