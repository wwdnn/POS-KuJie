package com.thekujie.pos.data.repository

import com.thekujie.pos.application.AuthRepository
import com.thekujie.pos.application.CashBookRepository
import com.thekujie.pos.application.CashRepository
import com.thekujie.pos.application.CatalogRepository
import com.thekujie.pos.application.FulfillmentRepository
import com.thekujie.pos.application.HistoryRepository
import com.thekujie.pos.application.OrderRepository
import com.thekujie.pos.application.PaymentRepository
import com.thekujie.pos.application.PrintRepository
import com.thekujie.pos.application.SessionRepository
import com.thekujie.pos.application.SettingsAdminRepository
import com.thekujie.pos.application.SyncRepository
import com.thekujie.pos.data.ActionResult
import com.thekujie.pos.data.ApiResult
import com.thekujie.pos.data.LocalOrder
import com.thekujie.pos.data.OperationalSession
import com.thekujie.pos.data.Draft
import com.thekujie.pos.data.PosDatabase
import com.thekujie.pos.data.PrintTicket
import com.thekujie.pos.data.ApiFailure
import com.thekujie.pos.data.StaffRemoteDataSource
import com.thekujie.pos.data.StaffUser
import com.thekujie.pos.data.SyncEngine
import com.thekujie.pos.data.TicketTemplateEntity
import com.thekujie.pos.domain.Catalog
import com.thekujie.pos.domain.CashSaleDraft
import com.thekujie.pos.domain.ClosingDraft
import com.thekujie.pos.domain.CloseOutcome
import com.thekujie.pos.domain.ClosingStatus
import com.thekujie.pos.domain.LoginCredentials
import com.thekujie.pos.domain.ManagedUser
import com.thekujie.pos.domain.MasterRow
import com.thekujie.pos.domain.VersionConflict
import com.thekujie.pos.domain.MenuEntry
import com.thekujie.pos.domain.OpenOutcome
import com.thekujie.pos.domain.OpeningSummary
import com.thekujie.pos.domain.PosSettings
import com.thekujie.pos.domain.QrisOrder
import com.thekujie.pos.domain.QrisRefund
import com.thekujie.pos.domain.SaleOutcome
import com.thekujie.pos.domain.SaleRejected
import com.thekujie.pos.domain.SessionInfo
import com.thekujie.pos.domain.SessionStatus
import com.thekujie.pos.domain.Staff
import com.thekujie.pos.domain.StaffRole
import com.thekujie.pos.domain.WorkGroupProgress
import com.thekujie.pos.domain.WorkItem
import com.thekujie.pos.domain.WorkOrder
import java.time.Instant
import java.util.UUID
import org.json.JSONArray
import org.json.JSONObject

private fun StaffUser.toStaff() = Staff(id, username, displayName, when (role.uppercase()) { "ADMIN" -> StaffRole.ADMIN; "CASHIER" -> StaffRole.KASIR; else -> StaffRole.LAINNYA })

private fun OperationalSession.toInfo() = SessionInfo(
    id, runCatching { SessionStatus.valueOf(status) }.getOrDefault(SessionStatus.BELUM_DIBUKA), openingCash, closingCash)

/** `itemsJson` is parsed here once; nothing above this layer sees JSON. */
internal fun LocalOrder.toWorkOrder(): WorkOrder {
    val rows = JSONArray(itemsJson)
    val items = (0 until rows.length()).map { rows.getJSONObject(it) }.map { row ->
        val options = row.optJSONArray("options")
        WorkItem(
            row.getString("name"), row.getInt("quantity"), row.optString("notes"),
            if (options == null) emptyList() else (0 until options.length()).map { options.getJSONObject(it).getString("name") },
            row.optString("work_group_id"),
        )
    }
    return WorkOrder(id, code, queueNumber, tableName, items, serviceType, customerLabel)
}

class AuthRepositoryImpl(private val remote: StaffRemoteDataSource, private val database: PosDatabase) : AuthRepository {
    override fun login(credentials: LoginCredentials): Staff =
        remote.login(credentials).also { database.staffDao().upsert(it) }.toStaff()
    override fun currentStaff(): Staff? = remote.me()?.toStaff()
    override fun logout() = remote.logout()
}

class SessionRepositoryImpl(private val remote: StaffRemoteDataSource, private val database: PosDatabase) : SessionRepository {
    /** No open session on the server: only a locally closed one is kept, it carries the previous closing cash. A stale open row must not win. */
    override fun current(): SessionInfo? =
        (remote.currentSession() ?: database.sessionDao().latest()?.takeIf { it.status == "DITUTUP" })?.toInfo()

    override fun setOrdersAccepting(actionId: String, accepting: Boolean): String? = remote.setOrdersAccepting(actionId, accepting)

    override fun open(summary: OpeningSummary, actionId: String, sessionId: String): OpenOutcome =
        when (val result = remote.openSession(actionId, sessionId, summary.openingCash, summary.reason)) {
            is ActionResult.Opened -> { database.sessionDao().upsert(result.session); OpenOutcome.Opened(result.session.toInfo()) }
            ActionResult.AlreadyOpen -> OpenOutcome.AlreadyOpen
            is ActionResult.Failed -> OpenOutcome.Failed(result.message)
        }
}

class CatalogRepositoryImpl(private val remote: StaffRemoteDataSource, private val engine: SyncEngine) : CatalogRepository {
    override fun catalog(): Catalog = remote.catalog()
    override fun setAvailable(entry: MenuEntry, available: Boolean): Boolean {
        val action = engine.enqueue("menu.set_availability", JSONObject().put("menu_id", entry.id).put("available", available).put("expected_version", entry.version))
        return runCatching { engine.push()[action.actionId]?.applied == true }.getOrDefault(false)
    }
    override fun settings(): PosSettings = remote.settings().let { PosSettings(it.cashRoundingMode, it.roundingMultipleRp, it.takeawayFeeRp) }
}

class HistoryRepositoryImpl(private val remote: StaffRemoteDataSource, private val engine: SyncEngine) : HistoryRepository {
    override fun recordIssue(orderId: String, note: String): Boolean {
        val action = engine.enqueue("order.record_issue", JSONObject().put("order_id", orderId).put("note", note))
        return runCatching { engine.push()[action.actionId]?.applied == true }.getOrDefault(false)
    }
    override fun page(query: String, refundOnly: Boolean, cursor: String?) = remote.transactions(query, refundOnly, cursor)
    override fun order(code: String) = remote.order(code)
    override fun refunds(orderId: String) = remote.refunds(orderId)
    override fun completeRefund(refundId: String, method: String, reference: String) {
        remote.completeRefund(refundId, method, reference, if (method == "cash") "drawer" else "")
    }
}

class CashBookRepositoryImpl(private val remote: StaffRemoteDataSource, private val engine: SyncEngine) : CashBookRepository {
    override fun places() = remote.cashPlaces()
    override fun moves() = remote.cashMoves()
    override fun record(accountId: String, direction: String, amountRp: Long, reason: String): Boolean {
        val action = engine.enqueue("cash.record_movement", JSONObject().put("account_id", accountId).put("direction", direction)
            .put("amount_rp", amountRp).put("reason", reason).put("occurred_at", Instant.now().toString()))
        return runCatching { engine.push()[action.actionId]?.applied == true }.getOrDefault(false)
    }
    override fun transfer(sourceId: String, destId: String, amountRp: Long, reason: String) =
        remote.transferCash(UUID.randomUUID().toString(), sourceId, destId, amountRp, reason)
    override fun count(accountId: String, physicalRp: Long, note: String) { remote.recordCashCount(accountId, physicalRp, note, "spot") }
    override fun recap(from: String?, to: String?) = remote.cashRecap(from, to)
    override fun createPlace(id: String, name: String, kind: String, openingRp: Long) = remote.createCashAccount(id, name, kind, openingRp)
}

class OrderRepositoryImpl(private val remote: StaffRemoteDataSource) : OrderRepository {
    override fun list(status: String): List<QrisOrder> = remote.orders(status)
    override fun get(code: String): QrisOrder = remote.order(code)
    override fun paidReserves(query: String, cursor: String?) = remote.reserves(query, cursor)
}

/** Maps transport failures of online-only actions to domain exceptions the controllers understand. */
internal fun <T> onlineOnly(offline: String, block: () -> T): T = try { block() } catch (e: ApiFailure) {
    when (val r = e.result) {
        is ApiResult.NetworkError, ApiResult.UnknownCommit -> throw com.thekujie.pos.domain.OfflineException(offline)
        is ApiResult.HttpError -> if (r.status == 403) throw SecurityException("Hanya admin yang boleh membuka ini.") else throw e
        is ApiResult.Conflict -> if (r.code == "VERSION_CONFLICT") throw VersionConflict(e.message ?: "Data berubah.") else throw e
        else -> throw e
    }
}

class QuarantineRepositoryImpl(private val remote: StaffRemoteDataSource, private val engine: SyncEngine) : com.thekujie.pos.application.QuarantineRepository {
    override fun list(status: String) = onlineOnly("Offline. Daftar karantina butuh koneksi ke server.") { remote.quarantine(status) }
        .also { rows -> if (status == "quarantined" && rows.size < 100) engine.settleQuarantine(stillOpen = rows.map { it.actionId }) }
    override fun resolve(actionId: String, decision: String, note: String) {
        onlineOnly("Offline. Keputusan butuh koneksi ke server.") { remote.resolveQuarantine(actionId, decision, note) }
        engine.settleQuarantine(decided = listOf(actionId))
    }
}

class PaymentRepositoryImpl(private val remote: StaffRemoteDataSource) : PaymentRepository {
    override fun verifyQris(orderId: String, reference: String, amountRp: Long) = remote.verifyQris(orderId, reference, amountRp)
    override fun markNotFound(orderId: String) = remote.markNotFound(orderId)
    override fun releaseReserve(orderId: String, expectedVersion: Long) = remote.releaseReserve(orderId, expectedVersion)
    override fun confirmReserve(orderId: String, expectedVersion: Long, unavailableItemIds: List<String>) =
        onlineOnly("Offline. Konfirmasi dapur butuh koneksi ke server.") { remote.confirmReserve(orderId, expectedVersion, unavailableItemIds) }
    override fun cancelNotFound(orderId: String, reason: String) = remote.cancelNotFound(orderId, reason)
    override fun latePayment(orderId: String, reference: String, amountRp: Long) = remote.latePayment(orderId, reference, amountRp)
    override fun linkDoublePayment(orderId: String, reference: String) = remote.linkDoublePayment(orderId, reference)
    override fun refunds(orderId: String): List<QrisRefund> = remote.refunds(orderId)
    override fun completeRefund(refundId: String, method: String, reference: String) = remote.completeRefund(refundId, method, reference)
    override fun addCorrection(orderId: String, reason: String, kind: String, amountRp: Long, itemLines: String) =
        remote.addCorrection(orderId, reason, kind, amountRp, itemLines)
}

class FulfillmentRepositoryImpl(private val engine: SyncEngine, private val database: PosDatabase, private val remote: StaffRemoteDataSource) : FulfillmentRepository {
    override fun queuedOrders(): List<WorkOrder> {
        runCatching { engine.pull() } // offline: the last pulled queue is still the truth we have
        return database.localOrderDao().all().filter { it.orderStatus == "queued" }.map { it.toWorkOrder() }
    }

    override fun progress(orderId: String): List<WorkGroupProgress> = runCatching { remote.progress(orderId) }.onFailure { android.util.Log.w("Queue", "progress $orderId", it) }.getOrDefault(emptyList())

    override fun recordProduction(orderId: String, groupId: String, quantity: Int, expectedVersion: Long) = send("work.record_production", JSONObject()
        .put("order_id", orderId).put("group_id", groupId).put("quantity_delta", quantity).put("expected_version", expectedVersion))

    override fun recordDelivery(orderId: String, groupId: String, expectedVersion: Long) = send("work.record_delivery", JSONObject()
        .put("order_id", orderId).put("group_id", groupId).put("expected_version", expectedVersion))

    /** ponytail: the server has no `order.record_issue` handler yet, so the row stays durable in the outbox and is not pushed. */
    override fun recordIssue(orderId: String, note: String) { engine.enqueue("order.record_issue", JSONObject().put("order_id", orderId).put("note", note)) }

    override fun recordDispatch(orderId: String, groupId: String, reprint: Boolean) = send("work.record_dispatch", JSONObject()
        .put("order_id", orderId).put("group_id", groupId).put("method", if (reprint) "manual" else "printed"))

    override fun recordEmergencyNote(noteId: String, originalOrderCode: String, items: String) = send("emergency.match_note", JSONObject()
        .put("note_id", noteId).put("original_order_code", originalOrderCode).put("items", items))

    /** The outbox row is durable once enqueued; a failed push is retried by the next sync. */
    private fun send(type: String, payload: JSONObject) {
        engine.enqueue(type, payload)
        runCatching { engine.push() }
    }
}

class CashRepositoryImpl(private val remote: StaffRemoteDataSource, private val engine: SyncEngine, private val database: PosDatabase) : CashRepository {
    override fun recordSale(draft: CashSaleDraft): SaleOutcome {
        val payload = JSONObject()
            .put("order_id", draft.orderId)
            .put("service_type", draft.serviceType)
            .put("customer_label", draft.customerLabel)
            .put("items", JSONArray(draft.items.map {
                JSONObject().put("menu_id", it.menuId).put("quantity", it.quantity)
                    .put("option_ids", JSONArray(it.optionIds)).put("notes", it.notes)
            }))
            .put("accepted_total_rp", draft.acceptedTotalRp)
            .put("cash_tendered_rp", draft.cashTenderedRp)
        val action = JSONObject().put("action_id", draft.actionId).put("type", TYPE)
            .put("occurred_at", Instant.now().toString()).put("payload", payload)
        return when (val result = remote.cashSalePush(action)) {
            is ApiResult.Success -> SaleOutcome.Accepted(result.value.queueNumber)
            // Not sent, or maybe applied: queue under the SAME action id so the server dedupes a replay.
            is ApiResult.NetworkError, ApiResult.UnknownCommit, is ApiResult.ParseError -> {
                engine.enqueue(TYPE, payload, actionId = draft.actionId)
                SaleOutcome.Queued
            }
            is ApiResult.HttpError -> throw SaleRejected(result.message)
            is ApiResult.Conflict -> throw SaleRejected(result.message)
            ApiResult.Unauthorized -> throw ApiFailure(result, "Sesi berakhir. Masuk lagi.")
        }
    }

    override fun recordQris(draft: CashSaleDraft, reference: String, amountRp: Long): QrisOrder {
        val payload = JSONObject().put("order_id", draft.orderId).put("service_type", draft.serviceType).put("customer_label", draft.customerLabel)
            .put("items", JSONArray(draft.items.map {
                JSONObject().put("menu_id", it.menuId).put("quantity", it.quantity).put("option_ids", JSONArray(it.optionIds)).put("notes", it.notes)
            })).put("accepted_total_rp", draft.acceptedTotalRp)
        try {
            remote.staffAction(draft.actionId, "order.create_qris_sale", payload)
        } catch (e: ApiFailure) {
            if (e.result is ApiResult.NetworkError) throw SaleRejected("QRIS menunggu koneksi. Gunakan tunai bila uang diterima.")
            throw e
        }
        return remote.verifyQris(draft.orderId, reference, amountRp)
    }

    override fun closingCheck(sessionId: String) = ClosingStatus(remote.closingCheck(sessionId).barriers, remote.drawerBalance())
    override fun recordCount(countId: String, physicalRp: Long, reason: String) { remote.recordCashCount("drawer", physicalRp, reason, countId = countId) }

    override fun close(sessionId: String, countId: String, paperDone: Boolean): CloseOutcome = when (val r = remote.closeSession(sessionId, countId, paperDone)) {
        is ApiResult.Success -> CloseOutcome.Closed
        is ApiResult.Conflict -> runCatching { remote.closingCheck(sessionId).barriers }.fold(
            { CloseOutcome.Blocked(it) }, { CloseOutcome.Failed("Closing ditolak. Muat ulang penghalang.") })
        // 404: no open session with this id any more. Closed (by a lost-response first try or another device) is success.
        is ApiResult.HttpError -> if (r.status == 404 && alreadyClosed(sessionId)) CloseOutcome.Closed else CloseOutcome.Failed(r.message)
        ApiResult.UnknownCommit -> if (alreadyClosed(sessionId)) CloseOutcome.Closed else CloseOutcome.Failed("Hasil closing belum pasti. Periksa lalu ulangi.")
        is ApiResult.NetworkError -> CloseOutcome.Failed("Jaringan bermasalah. Draf hitung tersimpan, ulangi saat tersambung.")
        is ApiResult.ParseError -> CloseOutcome.Failed("Respons server tidak dikenali.")
        ApiResult.Unauthorized -> throw ApiFailure(r, "Sesi berakhir. Masuk lagi.")
    }

    private fun alreadyClosed(sessionId: String) = runCatching { remote.currentSession()?.id != sessionId }.getOrDefault(false)

    override fun closingDraft(sessionId: String): ClosingDraft? = database.draftDao().find(draftId(sessionId))?.let {
        runCatching { JSONObject(it.payloadJson).let { j -> ClosingDraft(sessionId, j.getString("count_id"), j.getLong("physical_rp"), j.optString("note"), j.optBoolean("count_sent")) } }.getOrNull()
    }

    override fun saveClosingDraft(draft: ClosingDraft) = database.draftDao().put(Draft(draftId(draft.sessionId), "closing",
        JSONObject().put("count_id", draft.countId).put("physical_rp", draft.physicalRp).put("note", draft.note).put("count_sent", draft.countSent).toString(), System.currentTimeMillis()))

    override fun clearClosingDraft(sessionId: String) = database.draftDao().delete(draftId(sessionId))

    private fun draftId(sessionId: String) = "closing:$sessionId"

    private companion object { const val TYPE = "order.record_cash_sale" }
}

class PrintRepositoryImpl(private val database: PosDatabase) : PrintRepository {
    override fun queue(order: WorkOrder, group: WorkGroupProgress, lines: List<String>, reprint: Boolean) {
        database.printDao().insert(PrintTicket(
            id = "${order.id}/${group.groupId}" + if (reprint) "/r" else "",
            orderId = order.id, orderCode = order.code, queueNumber = order.queueNumber,
            groupId = group.groupId, groupName = group.groupName,
            linesJson = JSONArray(lines).toString(), reprint = reprint))
    }

    override fun markPrinted(order: WorkOrder, group: WorkGroupProgress) {
        database.printDao().markPrinted("${order.id}/${group.groupId}", System.currentTimeMillis())
    }
}

class SyncRepositoryImpl(private val engine: SyncEngine) : SyncRepository {
    override fun pull(): Int = engine.pull()
    override fun push() { engine.push() }
    override fun pendingCount(): Int = engine.pendingCount()
    override fun jobs() = engine.jobs()
    override fun conflictCount(): Int = engine.conflictCount()

    override fun recordPaper(noteId: String, code: String, amountRp: Long, method: String, time: String, note: String) {
        val number = code.trim()
        // A retry of the same note id is the same row. FR97: ask the server too; offline goes on and a duplicate is settled at sync as PAPER_NUMBER_USED.
        com.thekujie.pos.domain.PaperRules.duplicate(engine.has(noteId), engine.jobs(500).any { it.reason.startsWith("Perlu pencocokan") && it.ref.equals(number, ignoreCase = true) }) { engine.paperNumberUsed(number) }?.let { error(it) }
        engine.enqueue("emergency.match_note", JSONObject()
            .put("note_id", noteId).put("original_order_code", number).put("paper_code", number)
            .put("items", "$note · $method · Rp$amountRp · $time")
            .put("amount_rp", amountRp).put("method", method).put("occurred_time", time), actionId = noteId)
        runCatching { engine.push() }
    }
}

class SettingsAdminRepositoryImpl(private val remote: StaffRemoteDataSource, private val database: PosDatabase, private val engine: SyncEngine) : SettingsAdminRepository {
    private fun roleName(role: StaffRole) = if (role == StaffRole.ADMIN) "admin" else "cashier"

    /** Maps the server's VERSION_CONFLICT so the controller can tell "stale edit" from other failures. */
    private fun <T> versioned(block: () -> T): T = try { block() } catch (e: ApiFailure) {
        val result = e.result
        if (result is ApiResult.Conflict && result.code == "VERSION_CONFLICT") throw VersionConflict(e.message ?: "Data berubah.") else throw e
    }

    override fun users(): List<ManagedUser> = remote.adminUsers()
    override fun createUser(id: String, username: String, name: String, role: StaffRole, password: String) = remote.createUser(id, username, name, roleName(role), password)
    override fun updateUser(id: String, name: String?, role: StaffRole?, active: Boolean?) = remote.updateUser(id, name, role?.let(::roleName), active)
    override fun resetPassword(id: String, password: String) = remote.resetPassword(id, password)
    override fun categories(): List<MasterRow> = remote.adminCategories()
    override fun workGroups(): List<MasterRow> = remote.adminWorkGroups()

    override fun saveCategory(actionId: String, row: MasterRow) = versioned {
        remote.staffAction(actionId, "catalog.upsert_category", JSONObject().put("category_id", row.id).put("name", row.name)
            .put("display_order", row.displayOrder).put("active", row.active).put("version", row.version))
    }

    override fun saveWorkGroup(actionId: String, row: MasterRow) = versioned {
        remote.staffAction(actionId, "catalog.upsert_work_group", JSONObject().put("group_id", row.id).put("name", row.name)
            .put("active", row.active).put("version", row.version))
    }

    override fun ticketTemplates(): List<com.thekujie.pos.domain.TicketTemplate> {
        runCatching { engine.pull() }
        return database.ticketTemplateDao().all().map { it.toDomain() }
    }

    override fun saveTicketTemplate(actionId: String, template: com.thekujie.pos.domain.TicketTemplate, expectedRevision: Long) = versioned {
        val saved = remote.ticketUpdate(actionId, template, expectedRevision)
        database.ticketTemplateDao().upsert(TicketTemplateEntity(saved.groupId, saved.title, saved.footer, saved.revision))
    }

    override fun cachedTicketTemplate(groupId: String): com.thekujie.pos.domain.TicketTemplate? = database.ticketTemplateDao().find(groupId)?.toDomain()

    override fun updateRounding(actionId: String, mode: String, multipleRp: Long, takeawayFeeRp: Long) =
        remote.staffAction(actionId, "settings.update_rounding", JSONObject().put("cash_rounding_mode", mode)
            .put("rounding_multiple_rp", multipleRp).put("takeaway_fee_rp", takeawayFeeRp))
}
