package com.thekujie.pos.application

import com.thekujie.pos.domain.CashSaleDraft
import com.thekujie.pos.domain.queueCode
import com.thekujie.pos.domain.PosRules
import com.thekujie.pos.domain.VersionConflict
import com.thekujie.pos.domain.QrisItem
import com.thekujie.pos.domain.QrisOption
import com.thekujie.pos.domain.QrisOrder
import com.thekujie.pos.domain.WorkItem
import com.thekujie.pos.domain.WorkOrder
import com.thekujie.pos.domain.ClosingBarrier
import com.thekujie.pos.domain.ClosingDraft
import com.thekujie.pos.domain.CloseOutcome
import com.thekujie.pos.domain.ClosingRules
import com.thekujie.pos.domain.Catalog
import com.thekujie.pos.domain.OptionGroup
import com.thekujie.pos.domain.SaleLine
import com.thekujie.pos.domain.LoginCredentials
import com.thekujie.pos.domain.LoginValidator
import com.thekujie.pos.domain.MenuEntry
import com.thekujie.pos.domain.OpenOutcome
import com.thekujie.pos.domain.OpeningSummary
import com.thekujie.pos.domain.PosSettings
import com.thekujie.pos.domain.QrisRefund
import com.thekujie.pos.domain.SaleOutcome
import com.thekujie.pos.domain.SaleRejected
import com.thekujie.pos.domain.SessionInfo
import com.thekujie.pos.domain.SessionRules
import com.thekujie.pos.domain.SessionStatus
import com.thekujie.pos.domain.StaffRole
import com.thekujie.pos.domain.QueueEntry
import com.thekujie.pos.domain.QueueRules
import com.thekujie.pos.domain.WorkRules

// ---------- Login

data class LoginState(val busy: Boolean = false, val error: String = "", val signedIn: Boolean = false)

class LoginController(private val auth: AuthRepository, runner: (() -> Unit) -> Unit = { it() }) :
    Controller<LoginState>(LoginState(), runner) {

    fun submit(credentials: LoginCredentials) {
        LoginValidator.error(credentials)?.let { update { s -> s.copy(error = it) }; return }
        if (!claim({ it.busy }, { it.copy(busy = true, error = "") })) return
        background {
            val result = runCatching { auth.login(credentials) }
            update { result.fold({ _ -> LoginState(signedIn = true) }, { e -> LoginState(error = message(e, "Gagal masuk. Coba lagi.")) }) }
        }
    }
}

// ---------- Main / session

data class MainState(
    val loading: Boolean = true,
    val role: StaffRole = StaffRole.LAINNYA,
    val status: SessionStatus = SessionStatus.BELUM_DIBUKA,
    val previousClosingCash: Long? = null,
    val openingVisible: Boolean = false,
    val busy: Boolean = false,
    val message: String = "",
    val signedOut: Boolean = false,
) {
    val canOpen get() = SessionRules.canOpen(status, role)
    val counterVisible get() = SessionRules.canUseCounter(role)
}

class MainController(
    private val auth: AuthRepository,
    private val sessions: SessionRepository,
    private val ids: IdGenerator,
    runner: (() -> Unit) -> Unit = { it() },
) : Controller<MainState>(MainState(), runner) {
    /** Reused when the same opening is retried after an unknown result, so the server dedupes it. */
    private var attempt: Triple<OpeningSummary, String, String>? = null

    fun refresh() = background {
        val result = runCatching { auth.currentStaff() to sessions.current() }
        result.fold({ (staff, session) -> applyRefresh(staff?.role, session) },
            { e -> update { it.copy(loading = false, message = message(e, "Jaringan bermasalah. Coba lagi.")) } })
    }

    private fun applyRefresh(role: StaffRole?, session: SessionInfo?) = update {
        if (role == null) it.copy(loading = false, signedOut = true)
        else it.copy(
            loading = false, role = role, message = "",
            status = session?.status ?: SessionStatus.BELUM_DIBUKA,
            previousClosingCash = session?.takeIf { s -> s.status == SessionStatus.DITUTUP }?.closingCashRp,
        )
    }

    fun showOpening() = update { it.copy(openingVisible = true) }

    fun confirmOpening(cashText: String, reason: String) {
        val cash = cashText.toLongOrNull() ?: return update { it.copy(message = "Kas awal wajib diisi dengan angka, termasuk 0.") }
        val summary = try { SessionRules.opening(cash, state.previousClosingCash, reason) }
            catch (e: IllegalArgumentException) { return update { it.copy(message = e.message.orEmpty()) } }
        if (!claim({ it.busy }, { it.copy(busy = true, message = "Mengirim pembukaan sesi…") })) return
        val (actionId, sessionId) = attempt?.takeIf { it.first == summary }?.let { it.second to it.third }
            ?: (ids.next() to ids.next()).also { attempt = Triple(summary, it.first, it.second) }
        background {
            val result = runCatching { sessions.open(summary, actionId, sessionId) }
            result.fold({ outcome ->
                when (outcome) {
                    is OpenOutcome.Opened -> { attempt = null; update { it.copy(busy = false, openingVisible = false, message = "Sesi berhasil dibuka.") }; refresh() }
                    OpenOutcome.AlreadyOpen -> { attempt = null; update { it.copy(busy = false, message = "Sesi sudah dibuka oleh kasir lain. Muat status terbaru.") }; refresh() }
                    is OpenOutcome.Failed -> { attempt = null; update { it.copy(busy = false, message = outcome.message) } }
                }
            }, { e -> update { it.copy(busy = false, message = message(e, "Gagal membuka sesi.")) } })
        }
    }
}

// ---------- Cash POS

/** [stopFirst]: orders still accepted, so the mockup asks to stop them before the count form. */
data class ClosingStep(val sessionId: String, val barriers: List<ClosingBarrier>, val expectedRp: Long, val stopFirst: Boolean, val draft: ClosingDraft? = null)
data class ClosedSession(val code: String, val physicalRp: Long)

/** Item dialog draft: [index] is the cart line being edited, null for a new line. */
data class ItemDraft(val entry: MenuEntry, val picked: Set<String> = emptySet(), val notes: String = "", val qtyText: String = "1", val index: Int? = null) {
    /** Typed quantity; 0 when not a number. Valid range is 1..[MAX_QTY]. */
    val quantity get() = qtyText.toIntOrNull() ?: 0
    val quantityValid get() = quantity in 1..MAX_QTY
}

const val MAX_QTY = 999

/** Result screen after a sale: [queue] null when only stored locally. */
data class SaleResult(
    val queue: String?, val totalRp: Long, val tenderedRp: Long, val changeRp: Long,
    val method: String = "Tunai", val reference: String = "",
    /** Tickets and receipt are built from the cart, so printing needs no network. */
    val work: com.thekujie.pos.domain.WorkOrder? = null, val receipt: com.thekujie.pos.domain.QrisOrder? = null,
)

data class PosState(
    val catalog: Catalog = Catalog(emptyList(), emptyList(), emptyList()),
    val categoryId: String = "",
    val query: String = "",
    val settings: PosSettings = PosSettings("none", 0, 2000),
    val cart: List<PosRules.CartLine> = emptyList(),
    val takeaway: Boolean = false,
    val tenderedText: String = "",
    val item: ItemDraft? = null,
    val paying: Boolean = false,
    val busy: Boolean = false,
    val message: String = "",
    val closing: ClosingStep? = null,
    val closed: ClosedSession? = null,
    val closeBusy: Boolean = false,
    val page: Int = 0,
    val removing: Int? = null,
    val review: Boolean = false,
    val result: SaleResult? = null,
    val openingCashRp: Long = 0,
    val sessionCode: String = "",
    val accepting: Boolean = true,
    val method: String = "Tunai",
    val qrisRef: String = "",
    val qrisAmountText: String = "",
    val qrisChecked: Boolean = false,
    val payError: String = "",
    val customerLabel: String = "",
) {
    /** FR122: the sale cannot be paid until the counter order has its table number or customer name. */
    val labelOk get() = PosRules.customerLabel(customerLabel) != null
    private val rounding get() = PosRules.Rounding(settings.roundingMode, settings.roundingMultipleRp)
    val menu get() = catalog.items.filter { (categoryId.isEmpty() || it.categoryId == categoryId) && it.name.contains(query.trim(), ignoreCase = true) }
    val groupsOf: (MenuEntry) -> List<OptionGroup> = { e -> e.optionGroupIds.mapNotNull { id -> catalog.groups.find { it.id == id } } }
    val beforeRp get() = PosRules.cartTotal(cart, takeaway, settings.takeawayFeeRp)
    val totals get() = PosRules.round(beforeRp, rounding)
    val tenderedRp get() = tenderedText.toLongOrNull()
    val qrisAmountRp get() = qrisAmountText.toLongOrNull()
    /** Cash rounding applies to cash only; a QRIS charge is the exact cart total (FR102). */
    val dueRp get() = if (method == "QRIS") beforeRp else totals.afterRp
    val qris get() = PosRules.qrisCheck(dueRp, qrisAmountRp, qrisAmountText, qrisRef, qrisChecked)
    val changeRp get() = tenderedRp?.let { PosRules.change(totals.afterRp, it) }
    val roundingLabel get() = rounding
    val itemCount get() = cart.sumOf { it.quantity }
    /** Unit price of the open draft: base plus picked options. */
    val draftUnitRp get() = item?.let { d -> d.entry.priceRp + groupsOf(d.entry).flatMap { it.choices }.filter { it.id in d.picked }.sumOf { it.priceRp } } ?: 0L
}

class PosCashController(
    private val catalog: CatalogRepository,
    private val cash: CashRepository,
    private val sessions: SessionRepository,
    private val ids: IdGenerator,
    runner: (() -> Unit) -> Unit = { it() },
) : Controller<PosState>(PosState(), runner) {
    private var pending: CashSaleDraft? = null
    private var pendingQris: CashSaleDraft? = null
    private var sessionId: String? = null

    fun load() = background {
        val settings = runCatching { catalog.settings() }.getOrNull()
        val loaded = runCatching { catalog.catalog() }.getOrNull()
        val session = runCatching { sessions.current() }.getOrNull()
        update { it.copy(settings = settings ?: it.settings, catalog = loaded ?: it.catalog, openingCashRp = session?.openingCashRp ?: it.openingCashRp, sessionCode = session?.id.orEmpty(), accepting = session?.status != SessionStatus.BERHENTI_MENERIMA) }
    }

    fun selectCategory(id: String) = update { it.copy(categoryId = id, page = 0) }
    fun search(text: String) = update { it.copy(query = text, page = 0) }
    fun selectPage(page: Int) = update { it.copy(page = page.coerceAtLeast(0)) }

    /** Opens the item dialog for a new line. */
    fun openItem(entry: MenuEntry) = update { if (!entry.available) it.copy(message = "Menu tidak tersedia untuk pesanan baru.") else it.copy(item = ItemDraft(entry)) }

    fun editLine(index: Int) = update { s ->
        val line = s.cart.getOrNull(index) ?: return@update s
        val entry = s.catalog.items.find { it.id == line.menuId } ?: return@update s
        s.copy(item = ItemDraft(entry, line.optionIds.toSet(), line.notes, line.quantity.toString(), index))
    }

    fun closeItem() = update { it.copy(item = null) }
    fun setNotes(text: String) = update { s -> s.copy(item = s.item?.copy(notes = text)) }
    fun setDraftQuantity(delta: Int) = update { s -> s.copy(item = s.item?.let { it.copy(qtyText = ((it.qtyText.toIntOrNull() ?: 1) + delta).coerceIn(1, MAX_QTY).toString()) }) }
    fun typeDraftQuantity(text: String) = update { s -> s.copy(item = s.item?.copy(qtyText = text.filter(Char::isDigit).take(4))) }

    /** Radio groups (max 1) swap the pick; checkbox groups toggle and stop at max. */
    fun pick(group: OptionGroup, optionId: String) = update { s ->
        val d = s.item ?: return@update s
        val inGroup = group.choices.map { it.id }.toSet()
        val current = d.picked.intersect(inGroup)
        val next = when {
            optionId in current -> if (group.min >= 1 && group.max == 1) current else current - optionId
            group.max == 1 -> setOf(optionId)
            group.max > 0 && current.size >= group.max -> current
            else -> current + optionId
        }
        s.copy(item = d.copy(picked = d.picked - inGroup + next))
    }

    fun saveItem() = update { s ->
        val d = s.item ?: return@update s
        val groups = s.groupsOf(d.entry)
        if (!d.quantityValid) return@update s
        PosRules.brokenGroup(groups, d.picked)?.let { return@update s.copy(message = "Pilihan $it belum lengkap.") }
        val chosen = groups.flatMap { it.choices }.filter { it.id in d.picked }
        val line = PosRules.CartLine(d.entry.id, d.entry.name, s.draftUnitRp, d.quantity, chosen.map { it.id }, chosen.joinToString(" · ") { it.name }, d.notes.trim())
        val others = s.cart.filterIndexed { i, _ -> i != d.index }
        val merge = others.indexOfFirst { it.sameChoice(line) }
        val cart = when {
            d.index != null && merge < 0 -> s.cart.mapIndexed { i, old -> if (i == d.index) line else old }
            merge < 0 -> s.cart + line
            else -> {
                if (others[merge].quantity + line.quantity > MAX_QTY) return@update s.copy(message = "Jumlah maksimal per baris 999.")
                others.mapIndexed { i, old -> if (i == merge) old.copy(quantity = old.quantity + line.quantity) else old }
            }
        }
        s.copy(cart = cart, item = null, message = "")
    }

    /** Plus caps at 999; minus on 1 asks before removing the line. */
    fun step(index: Int, delta: Int) = update { s ->
        val line = s.cart.getOrNull(index) ?: return@update s
        if (line.quantity + delta < 1) return@update s.copy(removing = index)
        s.copy(cart = s.cart.mapIndexed { i, l -> if (i == index) l.copy(quantity = minOf(MAX_QTY, l.quantity + delta)) else l })
    }

    /** Typed cart quantity; anything outside 1..999 is rejected and the old value stays. */
    fun setLineQuantity(index: Int, text: String) = update { s ->
        val n = text.toIntOrNull()
        if (n == null || n !in 1..MAX_QTY) s.copy(message = "Jumlah harus bilangan bulat 1–999. Gunakan tombol − untuk menghapus item.", cart = s.cart.toList())
        else s.copy(cart = s.cart.mapIndexed { i, l -> if (i == index) l.copy(quantity = n) else l })
    }

    fun confirmRemove() = update { s -> s.copy(cart = s.cart.filterIndexed { i, _ -> i != s.removing }, removing = null) }
    fun cancelRemove() = update { it.copy(removing = null) }
    fun closeReview() = update { it.copy(review = false) }
    fun closeResult() = update { it.copy(result = null) }

    fun toggleTakeaway(takeaway: Boolean) = update { it.copy(takeaway = takeaway) }
    fun setCustomerLabel(text: String) = update { it.copy(customerLabel = com.thekujie.pos.domain.TextRules.take(text, PosRules.LABEL_MAX), message = "", payError = "") }
    fun setTendered(text: String) = update { it.copy(tenderedText = text) }
    /** Re-reads the catalog first: a sold-out or removed menu in the cart blocks payment until reviewed. */
    fun openPay() {
        if (!state.accepting) return update { it.copy(message = "Pemesanan sedang ditutup.") }
        if (state.cart.isEmpty()) return update { it.copy(message = "Keranjang masih kosong.") }
        background {
            val fresh = runCatching { catalog.catalog() }.getOrNull()
            update { s ->
                val live = (fresh ?: s.catalog).items.associateBy { it.id }
                if (s.cart.any { live[it.menuId]?.available != true }) s.copy(catalog = fresh ?: s.catalog, review = true)
                else s.copy(catalog = fresh ?: s.catalog, paying = true, message = "", method = "Tunai", payError = "")
            }
        }
    }
    fun closePay() = update { it.copy(paying = false, tenderedText = "", method = "Tunai", qrisRef = "", qrisAmountText = "", qrisChecked = false, payError = "") }
    fun setMethod(method: String) = update { it.copy(method = method, payError = "") }
    fun setQrisRef(text: String) = update { it.copy(qrisRef = text, payError = "") }
    fun setQrisAmount(text: String) = update { it.copy(qrisAmountText = text.filter(Char::isDigit).take(12), payError = "") }
    fun setQrisChecked(checked: Boolean) = update { it.copy(qrisChecked = checked, payError = "") }

    fun submit() {
        val s = state
        if (s.cart.isEmpty()) return update { it.copy(message = "Keranjang masih kosong.") }
        if (!s.labelOk) return update { it.copy(message = "Isi ${PosRules.labelTitle(s.takeaway).lowercase()} dulu.", payError = "Isi ${PosRules.labelTitle(s.takeaway).lowercase()} dulu.") }
        if (s.method == "QRIS") return submitQris(s)
        val tendered = s.tenderedRp
        if (tendered == null || !PosRules.tenderValid(s.totals.afterRp, tendered)) {
            return update { it.copy(message = "Uang diterima kurang dari total ${rupiah(s.totals.afterRp)}.") }
        }
        if (!claim({ it.busy }, { it.copy(busy = true, message = "Menyimpan penjualan tunai…") })) return
        val fresh = CashSaleDraft("", "", if (s.takeaway) "takeaway" else "dine_in",
            s.cart.map { SaleLine(it.menuId, it.quantity, it.optionIds, it.notes) }, s.beforeRp, tendered, com.thekujie.pos.domain.TextRules.trim(s.customerLabel))
        // Same content on retry keeps the IDs, so a lost response can never become a second sale.
        val draft = pending?.takeIf { it.sameContent(fresh.copy(actionId = it.actionId, orderId = it.orderId)) }
            ?: fresh.copy(actionId = ids.next(), orderId = "cash-" + ids.next()).also { pending = it }
        background {
            runCatching { cash.recordSale(draft) }.fold({ outcome ->
                pending = null
                val queue = (outcome as? SaleOutcome.Accepted)?.queueNumber?.let { n -> n.toString() }
                val number = (outcome as? SaleOutcome.Accepted)?.queueNumber
                val (work, receipt) = printable(s, draft.orderId, queue.orEmpty().ifEmpty { "Lokal" }, number, s.totals.afterRp)
                update { it.copy(busy = false, paying = false, cart = emptyList(), tenderedText = "", customerLabel = "", result = SaleResult(queue, s.totals.afterRp, tendered, tendered - s.totals.afterRp, work = work, receipt = receipt), message = when (outcome) {
                    is SaleOutcome.Accepted -> ""
                    SaleOutcome.Queued -> "Server tidak terjangkau. Penjualan disimpan lokal, akan disinkronkan." }) }
            }, { e ->
                if (e is SaleRejected) pending = null
                update { it.copy(busy = false, message = message(e, "Penjualan gagal.")) }
            })
        }
    }

    /** Counter QRIS (FR66-67): create the awaiting-payment order, then verify it. Same ids on retry, so no second order. */
    private fun submitQris(s: PosState) {
        val check = s.qris
        if (!check.ok) return update { it.copy(payError = check.error.ifEmpty { "Lengkapi pemeriksaan QRIS dulu." }) }
        val amount = s.qrisAmountRp ?: return
        if (!claim({ it.busy }, { it.copy(busy = true, payError = "") })) return
        val fresh = CashSaleDraft("", "", if (s.takeaway) "takeaway" else "dine_in",
            s.cart.map { SaleLine(it.menuId, it.quantity, it.optionIds, it.notes) }, s.beforeRp, amount, com.thekujie.pos.domain.TextRules.trim(s.customerLabel))
        val draft = pendingQris?.takeIf { it.sameContent(fresh.copy(actionId = it.actionId, orderId = it.orderId)) }
            ?: fresh.copy(actionId = ids.next(), orderId = "qris-" + ids.next()).also { pendingQris = it }
        val reference = s.qrisRef.trim()
        background {
            runCatching { cash.recordQris(draft, reference, amount) }.fold({ order ->
                pendingQris = null
                val queue = order.queueNumber?.let(::queueCode)
                val (work, receipt) = printable(s, order.id, order.code.ifEmpty { queue.orEmpty() }, order.queueNumber, s.beforeRp)
                update { it.copy(busy = false, paying = false, cart = emptyList(), customerLabel = "", method = "Tunai", qrisRef = "", qrisAmountText = "", qrisChecked = false, payError = "",
                    result = SaleResult(queue, s.beforeRp, amount, 0, "QRIS", reference, work, receipt)) }
            }, { e ->
                if (e is SaleRejected) pendingQris = null
                update { it.copy(busy = false, payError = message(e, "Pembayaran QRIS gagal.")) }
            })
        }
    }

    /** Kitchen order (one ticket per work group) and customer receipt for the sale just made. */
    private fun printable(s: PosState, orderId: String, code: String, queueNumber: Int?, paidRp: Long): Pair<WorkOrder, QrisOrder> {
        val menu = s.catalog.items.associateBy { it.id }
        val choices = s.catalog.groups.flatMap { it.choices }.associateBy { it.id }
        val picked = { l: PosRules.CartLine -> l.optionIds.mapNotNull { choices[it] } }
        val work = WorkOrder(orderId, code, queueNumber, null,
            s.cart.map { l -> WorkItem(l.name, l.quantity, l.notes, picked(l).map { it.name }, menu[l.menuId]?.workGroupId.orEmpty()) },
            if (s.takeaway) "takeaway" else "dine_in", com.thekujie.pos.domain.TextRules.trim(s.customerLabel))
        val fee = if (s.takeaway) s.settings.takeawayFeeRp else 0L
        val receipt = QrisOrder(orderId, code, null, work.serviceType,
            s.cart.map { l -> QrisItem(l.name, l.quantity, l.notes, picked(l).map { QrisOption(it.name, it.priceRp) }, l.unitPriceRp, l.lineTotalRp) },
            fee, paidRp, paidRp, 0, queueNumber, "queued", "paid", customerLabel = work.customerLabel)
        return work to receipt
    }

    private var closingRequest = 0

    /** Newest request wins: a slow earlier closing-check must not overwrite the dialog of a later one. */
    fun startClosing() = background {
        val request = synchronized(this) { ++closingRequest }
        val session = runCatching { sessions.current() }.getOrNull()
        if (session == null || session.status == SessionStatus.DITUTUP) return@background update { it.copy(message = "Tidak ada sesi aktif.") }
        sessionId = session.id
        if (session.status == SessionStatus.AKTIF) return@background update { it.copy(closing = ClosingStep(session.id, emptyList(), 0, true)) }
        val draft = runCatching { cash.closingDraft(session.id) }.getOrNull()
        runCatching { cash.closingCheck(session.id) }.fold(
            { check -> if (request == closingRequest) update { it.copy(closing = ClosingStep(session.id, check.barriers, check.expectedRp, false, draft)) } },
            { if (request == closingRequest) update { s -> s.copy(message = "Closing check gagal. Jaringan bermasalah.") } })
    }

    /** Toggles new orders on the server; the local flag flips only after the server accepts. */
    var onStopped: () -> Unit = {}
    fun confirmSwitch() {
        val stopping = state.accepting
        background {
            val error = runCatching { sessions.setOrdersAccepting(ids.next(), stopping) }.getOrElse { "Jaringan bermasalah." }
            update { it.copy(accepting = if (error == null) !stopping else it.accepting, message = error ?: if (stopping) "Pemesanan baru dihentikan." else "Pemesanan dibuka kembali.") }
            if (error == null) onStopped()
        }
    }

    fun dismissDialogs() = update { it.copy(closing = null) }
    fun dismissClosed() = update { it.copy(closed = null) }

    /** Mockup `saveclosing`: stores the count as a local draft (works offline); the server only sees it at final close. */
    fun saveCount(text: String, note: String) {
        val physical = ClosingRules.parse(text) ?: return
        val id = sessionId ?: return
        background {
            val saved = runCatching { cash.saveClosingDraft(draftFor(id, physical, note)) }.isSuccess
            update { it.copy(message = if (saved) "Hitung tersimpan di perangkat \u00b7 sesi belum ditutup." else "Gagal menyimpan draf hitung.") }
        }
    }

    /** Same count id while the amount is unchanged or was never sent; a changed, already-sent amount is a new count. */
    private fun draftFor(id: String, physical: Long, note: String): ClosingDraft {
        val old = runCatching { cash.closingDraft(id) }.getOrNull()
        val reuse = old != null && (!old.countSent || old.physicalRp == physical)
        return ClosingDraft(id, if (reuse) old!!.countId else ids.next(), physical, note, reuse && old!!.countSent)
    }

    /**
     * Mockup `finalclosing`. Online only. Double tap is dropped by [claim]; a retry reuses the draft's count id and
     * the server treats reaching Closed again as success, so the session closes exactly once.
     */
    fun finalClose(text: String, note: String, paperDone: Boolean) {
        val physical = ClosingRules.parse(text) ?: return
        val id = sessionId ?: return
        if (!claim({ it.closeBusy }, { it.copy(closeBusy = true) })) return
        background {
            val outcome = try {
                var draft = draftFor(id, physical, note)
                val maybeStored = draft.countSent
                // Persist "maybe sent" first: if the response is lost the retry must not assume the count is absent.
                draft = draft.copy(countSent = true).also { cash.saveClosingDraft(it) }
                val counted = runCatching { cash.recordCount(draft.countId, physical, note) }
                // A repeated id is rejected by the server insert; that only matters when the first send never landed.
                if (counted.isFailure && !maybeStored) throw counted.exceptionOrNull()!!
                cash.close(id, draft.countId, paperDone).also { r ->
                    // Count never landed and close says so: next try starts a fresh count instead of looping on a dead id.
                    if (r is CloseOutcome.Failed && counted.isFailure) cash.saveClosingDraft(draft.copy(countId = ids.next(), countSent = false))
                }
            } catch (e: Throwable) {
                CloseOutcome.Failed(message(e, "Gagal menutup sesi. Draf hitung tersimpan."))
            }
            when (outcome) {
                CloseOutcome.Closed -> {
                    runCatching { cash.clearClosingDraft(id) }
                    update { it.copy(closeBusy = false, closing = null, closed = ClosedSession(id, physical)) }
                }
                is CloseOutcome.Blocked -> update { s -> s.copy(closeBusy = false, message = "Masih ada ${outcome.barriers.size} pesanan aktif. Hitung tersimpan.",
                    closing = s.closing?.copy(barriers = outcome.barriers) ?: ClosingStep(id, outcome.barriers, 0, false)) }
                is CloseOutcome.Failed -> update { it.copy(closeBusy = false, message = outcome.message) }
            }
        }
    }

    private fun rupiah(value: Long) = "Rp" + "%,d".format(value).replace(',', '.')
}

// ---------- QRIS verification

// ---------- Work queue

data class QueueState(
    val entries: List<QueueEntry> = emptyList(),
    val selected: String? = null,
    /** Direct / table QRIS orders waiting for the cashier to check the money. */
    val incoming: List<QrisOrder> = emptyList(),
    /** Reserve column: paid reserve waiting for release first, then reserve waiting for the kitchen. */
    val reserves: List<QrisOrder> = emptyList(),
    val dockPage: Int = 0,
    val reservePage: Int = 0,
    val updatedAt: String = "",
    val loaded: Boolean = false,
    val busy: Boolean = false,
    val message: String = "",
    val handoff: QueueEntry? = null,
    val handoffGroup: String? = null,
    val finish: QueueEntry? = null,
    val finishGroup: String? = null,
    val problem: Boolean = false,
    val problemError: String = "",
    /** Popups: QRIS check, "Pembayaran belum ditemukan", reserve detail (FR24, FR66-FR70). */
    val verify: QrisOrder? = null,
    val missing: QrisOrder? = null,
    val reserve: QrisOrder? = null,
    val formError: String = "",
    /** FR25 list: paid reserves not yet released, searched on the server. */
    val reserveList: Boolean = false,
    /** The "Reserve (n)" popup: every reserve in the queue, one line each. */
    val reserveRowsOpen: Boolean = false,
    /** The "Perlu dicek (n)" popup: every direct order waiting for a payment check. */
    val checkRowsOpen: Boolean = false,
    val reserveQuery: String = "",
    val reserveRows: List<QrisOrder>? = null,
    val reserveNext: String? = null,
    /** Expired / written-off orders that can still receive a late payment (opened from "Pesanan kasir"). */
    val closedList: Boolean = false,
    val closedRows: List<QrisOrder>? = null,
    val late: QrisOrder? = null,
    /** Orders that can still receive a late payment (null until first load). */
    val lateCount: Int? = null,
    /** Server `created_at` per queued order (epoch ms) and the minute the list was built: waiting time on each row. */
    val created: Map<String, Long> = emptyMap(),
    val minute: Long = 0,
    /** Detail popup of [current] is open (tap on a card/row or a notification). */
    val detail: Boolean = false,
    /** Board shows rows instead of cards; the device remembers the choice. */
    val list: Boolean = false,
    /** Queued orders the server knows of; [entries] holds only the first [shown] of them. */
    val total: Int = 0,
    val shown: Int = QueueRules.FIRST_PAGE,
) {
    val current: QueueEntry? get() = entries.firstOrNull { it.order.id == selected } ?: entries.firstOrNull()
}

/** Runs [calls] side by side and returns their results in order. */
private fun par(calls: List<() -> Any?>): List<Any?> {
    val ex = java.util.concurrent.Executors.newFixedThreadPool(calls.size.coerceIn(1, 6))
    try { return calls.map { c -> ex.submit(java.util.concurrent.Callable { c() }) }.map { it.get() } } finally { ex.shutdown() }
}

class WorkQueueController(
    private val fulfillment: FulfillmentRepository,
    private val orders: OrderRepository,
    private val payments: PaymentRepository,
    private val clock: () -> String = { "" },
    runner: (() -> Unit) -> Unit = { it() },
    private val now: () -> Long = System::currentTimeMillis,
) : Controller<QueueState>(QueueState(), runner) {

    private class Snapshot(val entries: List<QueueEntry>, val incoming: List<QrisOrder>, val reserves: List<QrisOrder>, val late: Int?, val created: Map<String, Long>, val minute: Long, val total: Int)

    /**
     * Pull, then read server progress per order. Offline keeps the last known queue and says so.
     * A poll that finds the same data changes nothing, so the screen is not redrawn for it.
     */
    fun refresh(manual: Boolean = false, after: () -> Unit = {}) {
        background {
            runCatching {
                val old = state
                val queued = fulfillment.queuedOrders().sortedBy { it.queueNumber ?: Int.MAX_VALUE }
                // Only the first page gets a server progress call; the rest load on "Muat lebih banyak".
                val head = queued.take(old.shown)
                val job = { s: String, fallback: List<QrisOrder> -> { runCatching { orders.page(s).orders }.getOrDefault(fallback) } }
                val calls = listOf(
                    job("awaiting_verification", old.incoming + old.reserves.filter { it.orderStatus == "awaiting_verification" }),
                    { runCatching { orders.paidReserves().orders }.getOrDefault(old.reserves.filter { it.orderStatus == "reserve_paid" }) },
                    // FR19/FR20: reserve orders the kitchen has not confirmed yet come first.
                    job("awaiting_kitchen", old.reserves.filter { it.orderStatus == "awaiting_kitchen" }),
                    // ponytail: one extra list call per poll for created_at (the sync feed has none); upgrade: server adds created_at to order.upsert.
                    job("queued", emptyList()),
                    job("expired", emptyList()),
                    job("cancelled", emptyList()),
                )
                val progress = head.map { o -> { fulfillment.progress(o.id) } }
                val out = par(calls + progress)
                @Suppress("UNCHECKED_CAST") val lists = out.take(calls.size) as List<List<QrisOrder>>
                @Suppress("UNCHECKED_CAST") val groups = out.drop(calls.size) as List<List<com.thekujie.pos.domain.WorkGroupProgress>>
                val entries = withTaps(head.mapIndexed { i, o -> QueueRules.entry(o, groups[i]) }.filter { !it.complete })
                val created = lists[3].filter { it.createdAt > 0 }.associate { it.id to it.createdAt }.ifEmpty { old.created }
                // ponytail: late count is capped at one page (15); upgrade: server count endpoint.
                val late = lists[4].size + lists[5].count { it.paymentStatus == "not_found" }
                QueueRules.split(lists[0], lists[2], lists[1]).let { (direct, reserve) -> Snapshot(entries, direct, reserve, late, created, now() / 60_000, queued.size) }
            }.fold({ next ->
                val old = state
                if (old.loaded && !manual && old.entries == next.entries && old.incoming == next.incoming && old.reserves == next.reserves && old.lateCount == next.late && old.minute == next.minute && old.created == next.created && old.total == next.total) { applyFocus(); after(); return@fold }
                update { it.copy(entries = next.entries, incoming = next.incoming, reserves = next.reserves, lateCount = next.late, total = next.total, created = next.created, minute = next.minute, loaded = true, updatedAt = clock(),
                    selected = it.selected.takeIf { id -> next.entries.any { e -> e.order.id == id } } ?: next.entries.firstOrNull()?.order?.id,
                    detail = it.detail && next.entries.any { e -> e.order.id == it.selected },
                    dockPage = it.dockPage.coerceAtMost(lastPage(next.incoming.size)), reservePage = it.reservePage.coerceAtMost(lastPage(next.reserves.size)),
                    message = if (manual && it.message.isEmpty()) "Tampilan diperbarui." else it.message) }
                applyFocus(); after()
            }, { e -> if (!state.loaded || state.message.isEmpty()) update { it.copy(loaded = true, message = message(e, "Gagal memuat antrean.")) }; after() })
        }
    }

    /** Opens the detail popup of this order. */
    fun select(id: String) = update { it.copy(selected = id, detail = true) }
    fun closeDetail() = update { it.copy(detail = false) }
    /** "Muat lebih banyak": the next page of queued orders. */
    fun more() { update { it.copy(shown = it.shown + QueueRules.FIRST_PAGE) }; refresh(true) }
    fun setList(on: Boolean) = update { it.copy(list = on) }

    /** Notification tap: open this order (payment popup for a waiting one, selected row for a queued one) once it shows up in the lists. */
    @Volatile private var focusId: String? = null
    fun focus(id: String) { focusId = id; applyFocus(); refresh(true) }
    private fun applyFocus() {
        val id = focusId ?: return
        val s = state
        val waiting = (s.incoming + s.reserves).firstOrNull { it.id == id && it.orderStatus == "awaiting_verification" }
        val kitchen = s.reserves.firstOrNull { it.id == id && it.orderStatus == "awaiting_kitchen" }
        when {
            waiting != null -> { focusId = null; openVerify(waiting) }
            kitchen != null -> { focusId = null; openReserve(kitchen) }
            s.entries.any { it.order.id == id } -> { focusId = null; select(id) }
        }
    }
    fun page(delta: Int, reserve: Boolean = false) = update {
        if (reserve) it.copy(reservePage = (it.reservePage + delta).coerceIn(0, lastPage(it.reserves.size)))
        else it.copy(dockPage = (it.dockPage + delta).coerceIn(0, lastPage(it.incoming.size)))
    }
    fun clearMessage() = update { it.copy(message = "") }

    // ---------- incoming payment popups (mockup verifyOrder / claimmissing / reserve)

    fun openVerify(order: QrisOrder) = update { it.copy(verify = order, missing = null, reserve = null, formError = "") }
    fun openReserve(order: QrisOrder) = update { it.copy(reserve = order, verify = null, missing = null, formError = "") }
    fun closePopups() = update { it.copy(verify = null, missing = null, reserve = null, formError = "") }
    /** "Tidak ditemukan" in the QRIS popup opens the note popup for the same order. */
    fun claimMissing() { val order = state.verify ?: return; update { it.copy(missing = order, verify = null, formError = "") } }

    fun verify(reference: String, amountRp: Long, matched: Boolean) {
        val order = state.verify ?: return
        if (reference.isBlank() || amountRp <= 0 || !matched) return update { it.copy(formError = "Isi referensi, nominal, dan hasil pemeriksaan.") }
        pay { payments.verifyQris(order.id, reference.trim(), amountRp) }
    }

    /** "Simpan untuk diperiksa lagi": order stays, payment is marked not found (FR70). The note is checked here; the server keeps only the mark. */
    fun saveMissing(note: String) {
        val order = state.missing ?: return
        if (note.isBlank()) return update { it.copy(formError = "Isi alasan / catatan pemeriksaan.") }
        settle("Pembayaran ditandai belum ditemukan.") { if (order.paymentStatus == "not_found") order else payments.markNotFound(order.id) }
    }

    /** "Batal pesanan": reason required; money already received blocks it (FR70). Server needs the not-found mark first. */
    fun cancelMissing(note: String) {
        val order = state.missing ?: return
        if (note.isBlank()) return update { it.copy(formError = "Isi alasan / catatan pemeriksaan.") }
        if (order.paidRp > 0) return update { it.copy(formError = "Sudah ada uang diterima. Hubungi admin sebelum membatalkan.") }
        settle("Pesanan dibatalkan dengan alasan.") {
            val marked = if (order.paymentStatus == "not_found") order else payments.markNotFound(order.id)
            payments.cancelNotFound(marked.id, note.trim())
        }
    }

    /**
     * FR20: kitchen confirms availability; [unavailable] are item ids to drop. Online only (not via sync).
     * A stale version reloads the queue and says so; offline keeps the dialog open with the reason.
     */
    fun confirmReserve(unavailable: List<String>) {
        val order = state.reserve ?: return
        if (order.orderStatus != "awaiting_kitchen") return
        if (!claim({ it.busy }, { it.copy(busy = true, formError = "") })) return
        background {
            runCatching { payments.confirmReserve(order.id, order.version, unavailable) }.fold({
                update { it.copy(busy = false, reserve = null, message = if (unavailable.size >= order.items.size) "Semua item tidak tersedia · pesanan dibatalkan." else "Reserve dikonfirmasi · menunggu pembayaran.") }; refresh()
            }, { e ->
                if (e is VersionConflict) { update { it.copy(busy = false, reserve = null, message = "Pesanan berubah. Data dimuat ulang.") }; refresh(true) }
                else update { it.copy(busy = false, formError = message(e, "Gagal mengonfirmasi reserve.")) }
            })
        }
    }

    fun openClosedList() { update { it.copy(closedList = true, closedRows = null, late = null, formError = "") }; loadClosed() }
    fun closeClosedList() = update { it.copy(closedList = false, closedRows = null, late = null, formError = "") }
    fun loadClosed() = background {
        runCatching { orders.list("expired") + orders.list("cancelled").filter { it.paymentStatus == "not_found" } }.fold(
            { rows -> update { it.copy(closedRows = rows) } },
            { e -> update { it.copy(closedRows = it.closedRows ?: emptyList(), formError = message(e, "Gagal memuat pesanan.")) } })
    }
    fun openLate(order: QrisOrder) = update { it.copy(late = order, formError = "") }
    fun closeLate() = update { it.copy(late = null, formError = "") }

    /** Money that arrived after expiry or write-off: the server records it and owes all of it back as a pending refund. */
    fun latePayment(reference: String, amountRp: Long) {
        val order = state.late ?: return
        if (reference.isBlank() || amountRp <= 0) return update { it.copy(formError = "Isi referensi dan nominal.") }
        if (!claim({ it.busy }, { it.copy(busy = true, formError = "") })) return
        background {
            runCatching { payments.latePayment(order.id, reference.trim(), amountRp) }.fold({
                update { it.copy(busy = false, late = null, message = "Pembayaran terlambat tercatat · refund menunggu pengembalian di Riwayat.") }; loadClosed(); refresh()
            }, { e -> update { it.copy(busy = false, formError = message(e, "Aksi gagal.")) } })
        }
    }

    fun openReserveList() { update { it.copy(reserveList = true, reserveQuery = "", reserveRows = null, reserveNext = null, formError = "") }; searchReserves("") }
    fun openReserveRows() = update { it.copy(reserveRowsOpen = true) }
    fun closeReserveRows() = update { it.copy(reserveRowsOpen = false) }
    fun openCheckRows() = update { it.copy(checkRowsOpen = true) }
    fun closeCheckRows() = update { it.copy(checkRowsOpen = false) }
    fun closeReserveList() = update { it.copy(reserveList = false, reserveRows = null) }

    /** FR25: server-side search over paid unreleased reserves; [more] appends the next keyset page. */
    fun searchReserves(query: String, more: Boolean = false) {
        val cursor = if (more) state.reserveNext else null
        update { it.copy(reserveQuery = query.trim(), formError = "") }
        background {
            runCatching { orders.paidReserves(query.trim(), cursor) }.fold({ page ->
                if (state.reserveQuery == query.trim()) update { it.copy(reserveRows = (if (more) it.reserveRows.orEmpty() else emptyList()) + page.orders, reserveNext = page.next) }
            }, { e -> update { it.copy(reserveRows = it.reserveRows ?: emptyList(), formError = message(e, "Gagal memuat reserve.")) } })
        }
    }

    /** "Lepas ke antrean": paid reserve gets its queue number now (FR24, FR37). Stale version is rejected by the server. */
    fun releaseReserve() {
        val order = state.reserve ?: return
        if (order.orderStatus != "reserve_paid") return
        if (!claim({ it.busy }, { it.copy(busy = true, formError = "") })) return
        background {
            runCatching { payments.releaseReserve(order.id, order.version) }.fold({
                update { it.copy(busy = false, reserve = null, message = "Reserve dilepas dan nomor antrean diberikan.") }; refresh()
            }, { e -> update { it.copy(busy = false, formError = message(e, "Gagal melepas reserve.")) } })
        }
    }

    private fun pay(call: () -> QrisOrder) {
        if (!claim({ it.busy }, { it.copy(busy = true, formError = "") })) return
        background {
            runCatching(call).fold({ done ->
                if (done.remainingDueRp > 0) update { it.copy(busy = false, verify = done, message = "Pembayaran sebagian dicatat · belum masuk antrean.") }
                else update { it.copy(busy = false, verify = null, message = "Pembayaran lunas · antrean ${done.queueNumber?.let(::queueCode).orEmpty()}" +
                    (if (done.paidRp > done.totalDueRp) " · refund selisih menunggu." else ".")) }
                refresh()
            }, { e -> update { it.copy(busy = false, formError = referenceMessage(e)) } })
        }
    }

    private fun settle(done: String, call: () -> QrisOrder) {
        if (!claim({ it.busy }, { it.copy(busy = true, formError = "") })) return
        background {
            runCatching(call).fold({ update { it.copy(busy = false, missing = null, message = done) }; refresh() },
                { e -> update { it.copy(busy = false, formError = message(e, "Aksi gagal.")) } })
        }
    }

    /** Server rejects a reused reference with its own text; keep it, but fall back to the mockup wording. */
    private fun referenceMessage(e: Throwable) = message(e, "Aksi gagal.")

    /** Taps not yet sent / sent but not yet confirmed, per (order, group). They show at once and are sent as ONE call, so no tap is dropped while a save runs. */
    private val taps = HashMap<Pair<String, String>, Int>()
    private val inflight = HashMap<Pair<String, String>, Int>()

    private fun withTaps(entries: List<QueueEntry>): List<QueueEntry> = synchronized(taps) {
        (taps.keys + inflight.keys).fold(entries) { acc, k -> QueueRules.bump(acc, k.first, k.second, (taps[k] ?: 0) + (inflight[k] ?: 0)) }
    }

    /** One more portion made in [groupId]; the group total is what the server records. */
    fun make(order: String, groupId: String) {
        val g = state.entries.firstOrNull { it.order.id == order }?.groups?.firstOrNull { it.progress.groupId == groupId } ?: return
        val k = order to groupId
        synchronized(taps) {
            if (g.delivered || g.progress.producedQty + (taps[k] ?: 0) + (inflight[k] ?: 0) >= g.progress.totalQty) return
            taps[k] = (taps[k] ?: 0) + 1
        }
        update { it.copy(entries = QueueRules.bump(it.entries, order, groupId, 1)) }
        flushTaps()
    }

    private fun flushTaps() {
        if (!claim({ it.busy }, { it.copy(busy = true) })) return   // the running save calls this again when it ends
        background {
            val batch = synchronized(taps) { HashMap(taps).also { taps.clear(); inflight.putAll(it) } }
            batch.forEach { (k, n) ->
                val g = state.entries.firstOrNull { it.order.id == k.first }?.groups?.firstOrNull { it.progress.groupId == k.second }
                if (g != null && WorkRules.canRecordProduction(g.progress, n.coerceAtMost(g.progress.totalQty - g.progress.producedQty)))
                    runCatching { fulfillment.recordProduction(k.first, k.second, n.coerceAtMost(g.progress.totalQty - g.progress.producedQty), g.progress.version) }
                        .onFailure { e -> update { it.copy(message = message(e, "Aksi gagal.")) } }
            }
            refresh(true) {
                synchronized(taps) { inflight.clear() }
                update { it.copy(busy = false) }
                if (synchronized(taps) { taps.isNotEmpty() }) flushTaps()
            }
        }
    }
    fun askFinish(order: String, groupId: String) {
        val entry = state.entries.firstOrNull { it.order.id == order } ?: return
        update { it.copy(finish = entry, finishGroup = groupId) }
    }

    fun cancelFinish() = update { it.copy(finish = null, finishGroup = null) }

    fun confirmFinish() {
        val entry = state.finish ?: return
        val group = state.finishGroup ?: return
        produce(entry.order.id, group, null) { cancelFinish() }
    }

    private fun produce(order: String, groupId: String, quantity: Int?, done: () -> Unit = {}) {
        val group = state.entries.firstOrNull { it.order.id == order }?.groups?.firstOrNull { it.progress.groupId == groupId } ?: return done()
        val delta = quantity ?: (group.progress.totalQty - group.progress.producedQty)
        if (group.delivered || !WorkRules.canRecordProduction(group.progress, delta)) return done()
        act(done) { fulfillment.recordProduction(order, groupId, delta, group.progress.version) }
    }

    fun askHandoff(order: String, groupId: String) {
        val entry = state.entries.firstOrNull { it.order.id == order } ?: return
        val group = entry.groups.firstOrNull { it.progress.groupId == groupId } ?: return
        if (WorkRules.canDeliver(group.progress)) update { it.copy(handoff = entry, handoffGroup = groupId) }
    }

    fun cancelHandoff() = update { it.copy(handoff = null, handoffGroup = null) }

    fun confirmHandoff() {
        val entry = state.handoff ?: return
        val group = entry.groups.firstOrNull { it.progress.groupId == state.handoffGroup } ?: return
        if (WorkRules.canDeliver(group.progress)) act({ cancelHandoff() }) { fulfillment.recordDelivery(entry.order.id, group.progress.groupId, group.progress.version) } else cancelHandoff()
    }

    fun openProblem() = update { it.copy(problem = true, problemError = "") }
    fun closeProblem() = update { it.copy(problem = false, problemError = "") }

    fun saveProblem(note: String) {
        val order = state.current?.order ?: return
        if (note.isBlank()) return update { it.copy(problemError = "Isi masalah terlebih dahulu.") }
        background {
            runCatching { fulfillment.recordIssue(order.id, note.trim()) }.fold(
                { update { it.copy(problem = false, problemError = "", message = "Masalah dicatat · panggil admin.") } },
                { e -> update { it.copy(problemError = message(e, "Gagal menyimpan.")) } })
        }
    }

    /** Busy stays on until the queue is re-read, so the screen shows the new state the moment the spinner stops; [done] runs then (closes the confirm popup). */
    private fun act(done: () -> Unit = {}, block: () -> Unit) {
        if (!claim({ it.busy }, { it.copy(busy = true) })) return
        background {
            runCatching(block).onFailure { e -> update { it.copy(message = message(e, "Aksi gagal.")) } }
            refresh(true) { update { it.copy(busy = false) }; done() }
        }
    }

    companion object {
        const val DOCK_PAGE = 1
        fun lastPage(size: Int) = maxOf(0, (size - 1) / DOCK_PAGE)
    }
}

// ---------- Emergency note

data class EmergencyState(val busy: Boolean = false, val message: String = "")

class EmergencyNoteController(
    private val fulfillment: FulfillmentRepository,
    private val ids: IdGenerator,
    runner: (() -> Unit) -> Unit = { it() },
) : Controller<EmergencyState>(EmergencyState(), runner) {
    private var noteId: String? = null

    fun save(code: String, items: String) {
        if (code.isBlank() || items.isBlank()) return update { it.copy(message = "Kode pesanan asal dan rincian kejadian wajib diisi.") }
        if (!claim({ it.busy }, { it.copy(busy = true, message = "") })) return
        background {
            val id = noteId ?: ids.next().also { noteId = it }
            runCatching { fulfillment.recordEmergencyNote(id, code.trim(), items.trim()) }.fold(
                { noteId = null; update { EmergencyState(message = "Catatan darurat tersimpan.") } },
                { e -> update { EmergencyState(message = message(e, "Gagal menyimpan.")) } })
        }
    }
}
