package com.thekujie.pos.data

import com.thekujie.pos.domain.Catalog
import com.thekujie.pos.domain.LoginCredentials
import com.thekujie.pos.domain.ManagedUser
import com.thekujie.pos.domain.MasterRow
import com.thekujie.pos.domain.StaffRole
import com.thekujie.pos.domain.OpeningSummary
import com.thekujie.pos.domain.PushOutcome
import com.thekujie.pos.domain.QrisOrder
import com.thekujie.pos.domain.QrisRefund
import java.net.URLEncoder
import java.time.Instant
import org.json.JSONObject

sealed interface ActionResult {
    data class Opened(val session: OperationalSession) : ActionResult
    data object AlreadyOpen : ActionResult
    data class Failed(val message: String) : ActionResult
}

class StaffRemoteDataSource(internal val client: ApiClient) {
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

    /** Stop/resume orders need the session version, so read it fresh; a stale one is rejected by the server. */
    fun setOrdersAccepting(actionId: String, accepting: Boolean): String? {
        val raw = call("GET", "/operational-sessions/current") { it.getJSONObject("data") } ?: return "Sesi tidak ditemukan."
        val payload = JSONObject().put("session_id", raw.getString("session_id")).put("expected_version", raw.getLong("version"))
        val body = JSONObject().put("action_id", actionId).put("type", if (accepting) "session.stop_orders" else "session.resume_orders")
            .put("payload", payload).put("occurred_at", Instant.now().toString())
        return when (val r = client.call("POST", "/api/v1/staff/actions", body) { }) {
            is ApiResult.Success -> null
            is ApiResult.HttpError -> r.message
            is ApiResult.Conflict -> r.message
            else -> "Jaringan bermasalah."
        }
    }

    fun openSession(actionId: String, sessionId: String, physicalRp: Long, reason: String?): ActionResult {
        val payload = JSONObject().put("session_id", sessionId).put("cash_account_id", "drawer").put("physical_amount_rp", physicalRp)
        reason?.let { payload.put("difference_reason", it) }
        val body = JSONObject().put("action_id", actionId).put("type", "session.open")
            .put("payload", payload).put("occurred_at", Instant.now().toString())
        return when (val result = client.call("POST", "/api/v1/staff/actions", body) { session(it.getJSONObject("data"))!! }) {
            is ApiResult.Success -> ActionResult.Opened(result.value)
            is ApiResult.Conflict -> ActionResult.AlreadyOpen
            is ApiResult.HttpError -> ActionResult.Failed(result.message)
            else -> result.orThrow().let { ActionResult.Failed("Aksi gagal.") }
        }
    }

    /** Server truth per work group; the queue never derives progress from local guesses. */
    fun progress(orderId: String): List<com.thekujie.pos.domain.WorkGroupProgress> = call("GET", "/orders/$orderId/progress") { root ->
        val rows = root.getJSONObject("data").getJSONArray("items")
        (0 until rows.length()).map { rows.getJSONObject(it) }.map {
            val group = it.getString("group_id")
            com.thekujie.pos.domain.WorkGroupProgress(orderId, "", null, group, group, it.getInt("required_qty"), it.getInt("produced_qty"), it.getInt("delivered_qty"), it.getLong("version"))
        }
    }

    fun awaitingVerification(): List<QrisOrder> = orders("awaiting_verification")
    fun orders(status: String): List<QrisOrder> {
        val all = mutableListOf<QrisOrder>(); var cursor: String? = null
        do { val p = ordersPage(status, cursor, 100); all += p.orders; cursor = p.next } while (cursor != null)
        return all
    }
    /** One keyset page (server cap 100); [cursor] is the opaque next_cursor of the previous page. */
    fun ordersPage(status: String, cursor: String?, limit: Int): com.thekujie.pos.domain.ReservePage = call("GET",
        "/orders?status=$status&limit=$limit" + (cursor?.let { "&cursor=" + URLEncoder.encode(it, "UTF-8") } ?: "")) { root ->
        val data = root.getJSONObject("data")
        com.thekujie.pos.domain.ReservePage(QrisOrderParser.list(root), data.optString("next_cursor").takeIf { it.isNotBlank() && !data.isNull("next_cursor") })
    }
    fun order(code: String): QrisOrder = call("GET", "/orders/$code") { QrisOrderParser.order(it.getJSONObject("data")) }

    fun verifyQris(id: String, reference: String, amountRp: Long): QrisOrder = call("POST", "/orders/$id/verify-qris",
        JSONObject().put("provider_reference", reference).put("amount_rp", amountRp)) { QrisOrderParser.verified(it) }

    fun markNotFound(id: String): QrisOrder = call("POST", "/orders/$id/mark-not-found") { QrisOrderParser.updated(it) }
    /** `reserve.release` staff action; a repeat with the same order answers with the order as it is. */
    fun releaseReserve(id: String, expectedVersion: Long) {
        val body = JSONObject().put("action_id", java.util.UUID.randomUUID().toString()).put("type", "reserve.release")
            .put("payload", JSONObject().put("order_id", id).put("expected_version", expectedVersion)).put("occurred_at", Instant.now().toString())
        client.call("POST", "/api/v1/staff/actions", body) { }.orThrow()
    }
    fun cancelNotFound(id: String, reason: String): QrisOrder = call("POST", "/orders/$id/cancel-not-found", JSONObject().put("reason", reason)) { QrisOrderParser.updated(it) }
    fun latePayment(id: String, reference: String, amountRp: Long): QrisOrder = call("POST", "/orders/$id/late-payment", JSONObject().put("provider_reference", reference).put("amount_rp", amountRp)) { QrisOrderParser.verified(it) }
    fun linkDoublePayment(id: String, reference: String, amountRp: Long) { call("POST", "/orders/$id/link-double-payment", JSONObject().put("provider_reference", reference).put("amount_rp", amountRp)) { } }
    fun corrections(id: String): List<com.thekujie.pos.domain.OrderCorrection> = call("GET", "/orders/$id/corrections") { CorrectionParser.list(it) }
    fun addCorrection(id: String, reason: String, kind: String, amountRp: Long) { call("POST", "/orders/$id/corrections", JSONObject().put("reason", reason).put("kind", kind).put("amount_rp", amountRp).put("item_lines", "")) { } }
    fun refunds(id: String): List<QrisRefund> = call("GET", "/orders/$id/refunds") { QrisRefundParser.list(it) }
    fun completeRefund(id: String, method: String, ref: String, cashAccountId: String = ""): QrisRefund = call("POST", "/refunds/$id/complete", JSONObject().put("method", method).put("ref", ref).put("cash_account_id", cashAccountId)) { QrisRefundParser.completed(it) }

    fun settings(): SettingsDto = client.call("GET", "/api/v1/staff/settings", parse = ApiParsers::settings).orThrow()
    fun catalog(): Catalog = client.call("GET", "/api/v1/customer/catalog", authenticated = false, parse = ApiParsers::catalog).orThrow()
    fun closingCheck(sessionId: String): ClosingCheck = call("GET", "/operational-sessions/$sessionId/closing-check", parse = ApiParsers::closingCheck)
    fun drawerBalance(): Long = call("GET", "/cash-accounts") { ApiParsers.accountBalance(it, "drawer") }
    fun cashPlaces() = call("GET", "/cash-accounts", parse = ApiParsers::cashPlaces)
    fun transactions(query: String, refundOnly: Boolean, cursor: String?, limit: Int = 50) = call("GET",
        "/transactions?limit=$limit&q=${URLEncoder.encode(query, "UTF-8")}" + (if (refundOnly) "&refund=pending" else "") +
            (cursor?.let { "&cursor=" + URLEncoder.encode(it, "UTF-8") } ?: ""), parse = ApiParsers::transactions)
    /** Cashier: no dates (own open shift). Admin: WIB days `yyyy-MM-dd`, [to] inclusive. */
    fun cashRecap(from: String?, to: String?) = call("GET", "/cash-recap" + if (from != null && to != null) "?from=$from&to=$to" else "", parse = ApiParsers::cashRecap)
    /** `cash.create_account` staff action (admin only); [kind] is bank, wallet or cafe. */
    fun createCashAccount(id: String, name: String, kind: String, openingRp: Long) {
        val body = JSONObject().put("action_id", java.util.UUID.randomUUID().toString()).put("type", "cash.create_account")
            .put("payload", JSONObject().put("cash_account_id", id).put("name", name).put("kind", kind).put("opening_rp", openingRp)).put("occurred_at", Instant.now().toString())
        client.call("POST", "/api/v1/staff/actions", body) { }.orThrow()
    }
    fun cashMoves() = call("GET", "/cash-movements?limit=100", parse = ApiParsers::cashMoves)
    fun transferCash(transferId: String, source: String, dest: String, amountRp: Long, reason: String) {
        call("POST", "/cash-transfers", JSONObject().put("transfer_id", transferId).put("source_account_id", source)
            .put("destination_account_id", dest).put("amount_rp", amountRp).put("reason", reason)) { }
    }
    fun recordCashCount(accountId: String, physicalRp: Long, reason: String, countType: String = "closing", countId: String? = null): CashCount =
        call("POST", "/cash-counts", JSONObject().put("account_id", accountId).put("physical_amount_rp", physicalRp)
            .put("count_type", countType).put("difference_reason", reason).apply { countId?.let { put("count_id", it) } }, ApiParsers::cashCount)
    /** Raw result: the caller maps conflict (barriers), not-found (already closed) and unknown commit. */
    fun closeSession(sessionId: String, countId: String, paperDone: Boolean): ApiResult<Unit> =
        client.call("POST", "/api/v1/staff/operational-sessions/$sessionId/close",
            JSONObject().put("final_count_id", countId).put("declared_paper_entries_complete", paperDone)) { }

    fun syncPush(actions: org.json.JSONArray): List<PushOutcome> =
        client.call("POST", "/api/v1/sync/push", JSONObject().put("actions", actions), parse = ApiParsers::pushOutcomes).orThrow()
    /** Result keeps the raw [ApiResult] so the caller can tell "not sent" from "maybe applied". */
    fun cashSalePush(action: JSONObject): ApiResult<CashSaleResult> =
        client.call("POST", "/api/v1/sync/push", JSONObject().put("actions", org.json.JSONArray().put(action)), parse = ApiParsers::cashSale)
    fun syncChanges(cursor: String, limit: Int): SyncPage =
        client.call("GET", "/api/v1/sync/changes?cursor=${URLEncoder.encode(cursor, "UTF-8")}&limit=$limit", parse = ApiParsers::syncPage).orThrow()

    // ---------- Pengaturan (admin)

    fun adminUsers(): List<ManagedUser> = client.call("GET", "/api/v1/admin/users") { root ->
        rows(root.getJSONObject("data").getJSONArray("users")).map(::managed)
    }.orThrow()

    fun createUser(id: String, username: String, name: String, role: String, password: String) {
        client.call("POST", "/api/v1/admin/users", JSONObject().put("user_id", id).put("username", username)
            .put("name", name).put("role", role).put("password", password)) { }.orThrow()
    }

    fun updateUser(id: String, name: String?, role: String?, active: Boolean?) {
        val body = JSONObject().apply { name?.let { put("name", it) }; role?.let { put("role", it) }; active?.let { put("active", it) } }
        client.call("PATCH", "/api/v1/admin/users/${URLEncoder.encode(id, "UTF-8")}", body) { }.orThrow()
    }

    fun resetPassword(id: String, password: String) {
        client.call("POST", "/api/v1/admin/users/${URLEncoder.encode(id, "UTF-8")}/reset-password", JSONObject().put("password", password)) { }.orThrow()
    }

    fun adminCategories(): List<MasterRow> = client.call("GET", "/api/v1/admin/catalog/categories") { root ->
        rows(root.getJSONObject("data").getJSONArray("categories")).map {
            MasterRow(it.getString("category_id"), it.getString("name"), it.optBoolean("active", true), it.optLong("version"), it.optInt("display_order"))
        }
    }.orThrow()

    fun adminWorkGroups(): List<MasterRow> = client.call("GET", "/api/v1/admin/catalog/work-groups") { root ->
        rows(root.getJSONObject("data").getJSONArray("work_groups")).map {
            MasterRow(it.getString("group_id"), it.getString("name"), it.optBoolean("active", true), it.optLong("version"))
        }
    }.orThrow()

    /** `group.ticket_update` (admin): answers the stored template so the caller can cache the new revision. */
    fun ticketUpdate(actionId: String, template: com.thekujie.pos.domain.TicketTemplate, expectedRevision: Long): com.thekujie.pos.domain.TicketTemplate {
        val body = JSONObject().put("action_id", actionId).put("type", "group.ticket_update")
            .put("payload", TicketJson.payload(template, expectedRevision)).put("occurred_at", Instant.now().toString())
        return client.call("POST", "/api/v1/staff/actions", body) { root -> TicketJson.parse(root.optJSONObject("data") ?: root) }.orThrow()
    }

    /** Idempotent action envelope; same [actionId] and payload replays the first answer. */
    fun staffAction(actionId: String, type: String, payload: JSONObject) {
        val body = JSONObject().put("action_id", actionId).put("type", type).put("payload", payload).put("occurred_at", Instant.now().toString())
        client.call("POST", "/api/v1/staff/actions", body) { }.orThrow()
    }

    // ---------- reserve, paper numbers, quarantine

    fun reserves(query: String, cursor: String?, limit: Int = 100): com.thekujie.pos.domain.ReservePage = call("GET",
        "/reserves?limit=$limit" + (if (query.isBlank()) "" else "&q=" + URLEncoder.encode(query.trim(), "UTF-8")) +
            (cursor?.let { "&cursor=" + URLEncoder.encode(it, "UTF-8") } ?: "")) { root ->
        val data = root.getJSONObject("data")
        com.thekujie.pos.domain.ReservePage(QrisOrderParser.list(root), data.optString("next_cursor").takeIf { it.isNotBlank() && !data.isNull("next_cursor") })
    }

    /** `reserve.confirm` staff action; not part of the sync outbox. */
    fun confirmReserve(id: String, expectedVersion: Long, unavailable: List<String>) {
        staffAction(java.util.UUID.randomUUID().toString(), "reserve.confirm", JSONObject().put("order_id", id)
            .put("expected_version", expectedVersion).put("unavailable_item_ids", org.json.JSONArray(unavailable)))
    }

    fun paperNumberUsed(code: String): Boolean = call("GET", "/paper-numbers/" + URLEncoder.encode(code.trim(), "UTF-8").replace("+", "%20")) { root ->
        (root.optJSONObject("data") ?: root).optBoolean("used")
    }

    fun quarantine(status: String): List<com.thekujie.pos.domain.QuarantineItem> = call("GET", "/sync/quarantine?limit=100&status=" + URLEncoder.encode(status, "UTF-8")) { root ->
        val items = root.getJSONObject("data").getJSONArray("items")
        rows(items).map {
            val payload = it.optJSONObject("payload")
            com.thekujie.pos.domain.QuarantineItem(it.getString("action_id"), it.optString("type"), it.optString("reason"), it.optString("received_at"),
                it.optString("status"), it.optString("resolution_note"),
                payload?.let { p -> listOf("paper_code", "original_order_code", "order_id", "reason").map(p::optString).firstOrNull(String::isNotBlank) }.orEmpty())
        }
    }

    fun resolveQuarantine(actionId: String, decision: String, note: String) {
        staffAction(java.util.UUID.randomUUID().toString(), "sync.resolve_quarantine", JSONObject().put("action_id", actionId).put("decision", decision).put("note", note))
    }

    private fun rows(array: org.json.JSONArray) = (0 until array.length()).map { array.getJSONObject(it) }

    private fun managed(value: JSONObject) = ManagedUser(
        value.getString("user_id"), value.getString("username"), value.getString("name"),
        if (value.getString("role") == "admin") StaffRole.ADMIN else StaffRole.KASIR, value.optBoolean("active", true))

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
