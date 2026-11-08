package com.thekujie.pos.data

import com.thekujie.pos.domain.ActionEnvelope
import com.thekujie.pos.domain.LoginCredentials
import com.thekujie.pos.domain.OpeningSummary
import com.thekujie.pos.domain.PushOutcome
import java.net.URLEncoder
import java.time.Instant
import java.util.UUID
import org.json.JSONArray
import org.json.JSONObject

sealed interface ActionResult {
    data class Opened(val session: OperationalSession) : ActionResult
    data object AlreadyOpen : ActionResult
    data class Failed(val message: String) : ActionResult
}

class StaffRemoteDataSource(private val client: ApiClient) {
    private fun <T> call(method: String, path: String, body: JSONObject? = null, parse: (JSONObject) -> T): T =
        client.call(method, "/api/v1/staff$path", body, parse = parse).orThrow()

    fun login(credentials: LoginCredentials): StaffUser {
        val body = JSONObject().put("username", credentials.username).put("password", credentials.password)
        val (token, user) = client.call("POST", "/api/v1/staff/auth/login", body, authenticated = false) {
            val data = it.getJSONObject("data")
            data.getString("token") to user(data.getJSONObject("user"))
        }.orThrow()
        client.saveToken(token)
        return user
    }

    fun logout() {
        if (client.hasToken) client.call("POST", "/api/v1/staff/auth/logout") { }
        client.clearToken()
    }

    /** null when signed out or the token was rejected: caller shows the login screen. */
    fun me(): StaffUser? {
        if (!client.hasToken) return null
        return when (val result = client.call("GET", "/api/v1/staff/me") { user(it.getJSONObject("data")) }) {
            is ApiResult.Success -> result.value
            ApiResult.Unauthorized -> null
            else -> result.orThrow()
        }
    }

    fun currentSession(): OperationalSession? {
        if (!client.hasToken) return null
        return call("GET", "/operational-sessions/current") { session(it.getJSONObject("data")) }
    }

    fun sendAction(action: ActionEnvelope): ActionResult {
        val body = JSONObject()
            .put("action_id", action.action_id)
            .put("type", action.type)
            .put("payload", JSONObject(action.payload.mapValues { (key, value) ->
                if (key == "physical_amount_rp") value.toLong() else value
            }))
            .put("occurred_at", Instant.now().toString())
        return when (val result = client.call("POST", "/api/v1/staff/actions", body) { session(it.getJSONObject("data"))!! }) {
            is ApiResult.Success -> ActionResult.Opened(result.value)
            is ApiResult.Conflict -> ActionResult.AlreadyOpen
            is ApiResult.HttpError -> ActionResult.Failed(result.message)
            else -> result.orThrow().let { ActionResult.Failed("Aksi gagal.") }
        }
    }

    fun awaitingVerification(): List<QrisOrder> = orders("awaiting_verification")
    fun orders(status: String): List<QrisOrder> = call("GET", "/orders?status=$status") { QrisOrderParser.list(it) }
    fun order(code: String): QrisOrder = call("GET", "/orders/$code") { QrisOrderParser.order(it.getJSONObject("data")) }

    fun verifyQris(id: String, reference: String, amountRp: Long): QrisOrder = call("POST", "/orders/$id/verify-qris",
        JSONObject().put("provider_reference", reference).put("amount_rp", amountRp)) { QrisOrderParser.verified(it) }

    fun markNotFound(id: String): QrisOrder = call("POST", "/orders/$id/mark-not-found") { QrisOrderParser.updated(it) }
    fun cancelNotFound(id: String, reason: String): QrisOrder = call("POST", "/orders/$id/cancel-not-found", JSONObject().put("reason", reason)) { QrisOrderParser.updated(it) }
    fun latePayment(id: String, reference: String, amountRp: Long): QrisOrder = call("POST", "/orders/$id/late-payment", JSONObject().put("provider_reference", reference).put("amount_rp", amountRp)) { QrisOrderParser.verified(it) }
    fun linkDoublePayment(id: String, reference: String): QrisOrder = call("POST", "/orders/$id/link-double-payment", JSONObject().put("provider_reference", reference)) { QrisOrderParser.verified(it) }
    fun refunds(id: String): List<QrisRefund> = call("GET", "/orders/$id/refunds") { QrisRefundParser.list(it) }
    fun completeRefund(id: String, method: String, ref: String): QrisRefund = call("POST", "/refunds/$id/complete", JSONObject().put("method", method).put("ref", ref)) { QrisRefundParser.completed(it) }
    fun addCorrection(id: String, reason: String, kind: String, amountRp: Long, itemLines: String): QrisOrder = call("POST", "/orders/$id/corrections",
        JSONObject().put("reason", reason).put("kind", kind).put("amount_rp", amountRp).put("item_lines", itemLines)) { QrisOrderParser.updated(it) }
    fun progress(id: String): String = call("GET", "/orders/$id/progress") { it.getJSONObject("data").getJSONArray("items").toString() }

    fun settings(): SettingsDto = client.call("GET", "/api/v1/settings", parse = ApiParsers::settings).orThrow()
    fun catalog(): List<CatalogMenu> = client.call("GET", "/api/v1/customer/catalog", authenticated = false, parse = ApiParsers::catalog).orThrow()
    fun closingCheck(sessionId: String): ClosingCheck = call("GET", "/operational-sessions/$sessionId/closing-check", parse = ApiParsers::closingCheck)
    fun recordCashCount(body: JSONObject): CashCount = call("POST", "/cash-counts", body, ApiParsers::cashCount)
    fun closeSession(sessionId: String, body: JSONObject) { call("POST", "/operational-sessions/$sessionId/close", body) { } }

    fun syncPush(actions: org.json.JSONArray): List<PushOutcome> =
        client.call("POST", "/api/v1/sync/push", JSONObject().put("actions", actions), parse = ApiParsers::pushOutcomes).orThrow()
    fun cashSalePush(action: JSONObject): CashSaleResult =
        client.call("POST", "/api/v1/sync/push", JSONObject().put("actions", org.json.JSONArray().put(action)), parse = ApiParsers::cashSale).orThrow()
    fun syncChanges(cursor: String, limit: Int): SyncPage =
        client.call("GET", "/api/v1/sync/changes?cursor=${URLEncoder.encode(cursor, "UTF-8")}&limit=$limit", parse = ApiParsers::syncPage).orThrow()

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

    fun logout() = remote.logout()

    // P6: cashier POS cash sale, offline-first via outbox.
    fun cashSale(orderId: String, tableId: String?, serviceType: String, items: List<Pair<String, Int>>, acceptedTotalRp: Long, cashTenderedRp: Long, offline: Boolean): CashSaleResult {
        val payload = JSONObject()
            .put("order_id", orderId)
            .put("service_type", serviceType)
            .put("items", JSONArray(items.map { JSONObject().put("menu_id", it.first).put("quantity", it.second) }))
            .put("accepted_total_rp", acceptedTotalRp)
            .put("cash_tendered_rp", cashTenderedRp)
        tableId?.let { payload.put("table_id", it) }
        return if (offline) {
            syncEngine.enqueue("order.record_cash_sale", payload)
            CashSaleResult(true, null)
        } else {
            remote.cashSalePush(JSONObject()
                .put("action_id", UUID.randomUUID().toString())
                .put("type", "order.record_cash_sale")
                .put("occurred_at", Instant.now().toString())
                .put("payload", payload))
        }
    }

    fun settings(): SettingsDto = remote.settings()
    fun catalog(): List<CatalogMenu> = remote.catalog()
    fun closingCheck(sessionId: String): ClosingCheck = remote.closingCheck(sessionId)

    fun recordCashCount(accountId: String, physicalRp: Long, reason: String?): CashCount {
        val body = JSONObject().put("account_id", accountId).put("physical_amount_rp", physicalRp)
        reason?.let { body.put("difference_reason", it) }
        return remote.recordCashCount(body)
    }

    fun closeSession(sessionId: String, finalCountId: String) =
        remote.closeSession(sessionId, JSONObject().put("final_count_id", finalCountId).put("declared_paper_entries_complete", true))
}
