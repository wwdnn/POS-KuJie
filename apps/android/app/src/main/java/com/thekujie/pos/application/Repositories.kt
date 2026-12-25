package com.thekujie.pos.application

import com.thekujie.pos.domain.ClosingDraft
import com.thekujie.pos.domain.ClosingStatus
import com.thekujie.pos.domain.CloseOutcome
import com.thekujie.pos.domain.Catalog
import com.thekujie.pos.domain.CashSaleDraft
import com.thekujie.pos.domain.LoginCredentials
import com.thekujie.pos.domain.ManagedUser
import com.thekujie.pos.domain.MasterRow
import com.thekujie.pos.domain.StaffRole
import com.thekujie.pos.domain.MenuEntry
import com.thekujie.pos.domain.OpenOutcome
import com.thekujie.pos.domain.OpeningSummary
import com.thekujie.pos.domain.PosSettings
import com.thekujie.pos.domain.QrisOrder
import com.thekujie.pos.domain.QrisRefund
import com.thekujie.pos.domain.SaleOutcome
import com.thekujie.pos.domain.SessionInfo
import com.thekujie.pos.domain.Staff
import com.thekujie.pos.domain.WorkGroupProgress
import com.thekujie.pos.domain.WorkOrder

/** Feature repository contracts. All calls block; controllers decide the thread. Failures throw. */
interface AuthRepository {
    fun login(credentials: LoginCredentials): Staff
    /** null when signed out or the server rejected the token. */
    fun currentStaff(): Staff?
    fun logout()
}

interface SessionRepository {
    /** Server session, else the last local one (carries the previous closing cash); null on a fresh install. */
    fun current(): SessionInfo?
    fun open(summary: OpeningSummary, actionId: String, sessionId: String): OpenOutcome
    /** null on success, else the user-facing reason. */
    fun setOrdersAccepting(actionId: String, accepting: Boolean): String?
}

interface CatalogRepository {
    fun catalog(): Catalog
    fun settings(): PosSettings
    /** Queues the change under one action id and tries to send it; true when the server applied it. */
    fun setAvailable(entry: MenuEntry, available: Boolean): Boolean
}

interface OrderRepository {
    fun list(status: String): List<QrisOrder>
    fun get(code: String): QrisOrder
    /** One keyset page of [status], oldest first; [ReservePage.next] is null on the last page. Default reads the whole list. */
    fun page(status: String, cursor: String? = null, limit: Int = 15): com.thekujie.pos.domain.ReservePage = com.thekujie.pos.domain.ReservePage(list(status), null)
    /** FR25: paid reserve not yet released, oldest first; [query] filters on the server. Default reads the status list. */
    fun paidReserves(query: String = "", cursor: String? = null): com.thekujie.pos.domain.ReservePage = com.thekujie.pos.domain.ReservePage(list("reserve_paid"), null)
}

interface PaymentRepository {
    fun verifyQris(orderId: String, reference: String, amountRp: Long): QrisOrder
    fun markNotFound(orderId: String): QrisOrder
    /** Paid reserve waits for staff; release gives the queue number (FR24, FR37). */
    fun releaseReserve(orderId: String, expectedVersion: Long)
    /** FR20 `reserve.confirm`, online only. Throws OfflineException without a connection, VersionConflict on a stale version. */
    fun confirmReserve(orderId: String, expectedVersion: Long, unavailableItemIds: List<String>) { error("Belum tersedia.") }
    fun cancelNotFound(orderId: String, reason: String): QrisOrder
    fun latePayment(orderId: String, reference: String, amountRp: Long): QrisOrder
}

interface FulfillmentRepository {
    fun queuedOrders(): List<WorkOrder>
    /** Server truth per group (produced, delivered, version); empty when unreachable. */
    fun progress(orderId: String): List<WorkGroupProgress>
    fun recordProduction(orderId: String, groupId: String, quantity: Int, expectedVersion: Long)
    fun recordDelivery(orderId: String, groupId: String, expectedVersion: Long)
    fun recordIssue(orderId: String, note: String)
    fun recordDispatch(orderId: String, groupId: String, reprint: Boolean)
    fun recordEmergencyNote(noteId: String, originalOrderCode: String, items: String)
}

interface CashRepository {
    /** Online first; network failure or unknown commit falls back to the outbox with the same action ID. */
    fun recordSale(draft: CashSaleDraft): SaleOutcome
    /** Counter QRIS: create the order, then verify the reference. Online only; throws a cashier-readable message. Same ids on retry. */
    fun recordQris(draft: CashSaleDraft, reference: String, amountRp: Long): QrisOrder
    fun closingCheck(sessionId: String): ClosingStatus
    /** Throws on failure. A retry of an already-stored [countId] fails on the server; callers go on to [close]. */
    fun recordCount(countId: String, physicalRp: Long, reason: String)
    /** Convergent: [CloseOutcome.Closed] also when the session was already closed by this or another device. */
    fun close(sessionId: String, countId: String, paperDone: Boolean): CloseOutcome
    fun closingDraft(sessionId: String): ClosingDraft?
    fun saveClosingDraft(draft: ClosingDraft)
    fun clearClosingDraft(sessionId: String)
}

/** Cash page: ledger reads, manual movements (outbox), transfers and spot counts (online only, two sides commit together). */
interface HistoryRepository {
    fun page(query: String, refundOnly: Boolean, cursor: String?): com.thekujie.pos.domain.TransactionPage
    fun order(code: String): QrisOrder
    fun refunds(orderId: String): List<QrisRefund>
    fun corrections(orderId: String): List<com.thekujie.pos.domain.OrderCorrection>
    /** Second transfer for an already paid order: the server records it and owes all of it back as a refund. */
    fun linkDoublePayment(orderId: String, reference: String, amountRp: Long)
    /** Admin only (server answers 403 otherwise): adds a linked record, the order and its payments stay untouched. */
    fun addCorrection(orderId: String, reason: String, kind: String, amountRp: Long)
    /** [method] is "cash" (paid out of the drawer) or "qris" (transfer, needs a reference). */
    fun completeRefund(refundId: String, method: String, reference: String)
    /** Queues `order.record_issue` through the outbox (works offline); true when the server already applied it. */
    fun recordIssue(orderId: String, note: String): Boolean
}

interface CashBookRepository {
    fun places(): List<com.thekujie.pos.domain.CashPlace>
    fun moves(): List<com.thekujie.pos.domain.CashMove>
    /** Queues under one action id and tries to send; true when the server applied it. */
    fun record(accountId: String, direction: String, amountRp: Long, reason: String): Boolean
    fun transfer(sourceId: String, destId: String, amountRp: Long, reason: String)
    fun count(accountId: String, physicalRp: Long, note: String)
    /** Cashier: [from]/[to] null (own open shift). Admin: WIB days, [to] inclusive. */
    fun recap(from: String?, to: String?): com.thekujie.pos.domain.CashRecap
    /** Admin only; [id] is the idempotency key of the new place. */
    fun createPlace(id: String, name: String, kind: String, openingRp: Long)
}

interface PrintRepository {
    fun queue(order: WorkOrder, group: WorkGroupProgress, lines: List<String>, reprint: Boolean)
    fun markPrinted(order: WorkOrder, group: WorkGroupProgress)
}

interface SyncRepository {
    fun pull(): Int
    fun push()
    fun pendingCount(): Int
    /** Newest first. Default empty so fakes that only count keep compiling. */
    fun jobs(): List<com.thekujie.pos.domain.SyncJob> = emptyList()
    fun conflictCount(): Int = 0
    /** FR97: queue a paper-path note for matching; throws "Nomor kertas sudah dicatat." on a repeated number. */
    fun recordPaper(noteId: String, code: String, amountRp: Long, method: String, time: String, note: String) { error("Belum tersedia.") }
}

/** FR96: admin-only review of actions the server quarantined. Online only. */
interface QuarantineRepository {
    fun list(status: String): List<com.thekujie.pos.domain.QuarantineItem>
    /** [decision] is "approved" or "rejected". */
    fun resolve(actionId: String, decision: String, note: String)
}

/** Admin-only Pengaturan writes. Failures throw; a stale version throws [com.thekujie.pos.domain.VersionConflict]. */
interface SettingsAdminRepository {
    fun users(): List<ManagedUser>
    fun createUser(id: String, username: String, name: String, role: StaffRole, password: String)
    /** Null fields stay unchanged. */
    fun updateUser(id: String, name: String?, role: StaffRole?, active: Boolean?)
    fun resetPassword(id: String, password: String)
    fun categories(): List<MasterRow>
    fun workGroups(): List<MasterRow>
    /** [actionId] is the idempotency key; [MasterRow.version] is the one the editor read (0 for new). */
    fun saveCategory(actionId: String, row: MasterRow)
    fun saveWorkGroup(actionId: String, row: MasterRow)
    fun updateRounding(actionId: String, mode: String, multipleRp: Long, takeawayFeeRp: Long)
    /** Synced templates (pulls first, offline keeps the last ones). */
    fun ticketTemplates(): List<com.thekujie.pos.domain.TicketTemplate> = emptyList()
    /** Stale [expectedRevision] throws [VersionConflict]. */
    fun saveTicketTemplate(actionId: String, template: com.thekujie.pos.domain.TicketTemplate, expectedRevision: Long) {}
    /** What printing uses; never touches the network. */
    fun cachedTicketTemplate(groupId: String): com.thekujie.pos.domain.TicketTemplate? = null
}
