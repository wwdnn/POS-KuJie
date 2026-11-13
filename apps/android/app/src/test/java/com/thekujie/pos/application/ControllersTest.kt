package com.thekujie.pos.application

import com.thekujie.pos.data.ApiFailure
import com.thekujie.pos.data.ApiResult
import com.thekujie.pos.domain.*
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

private class Ids : IdGenerator { var n = 0; override fun next() = "id${++n}" }

private class FakeCash(var script: MutableList<() -> SaleOutcome>) : CashRepository {
    val drafts = mutableListOf<CashSaleDraft>()
    override fun recordSale(draft: CashSaleDraft): SaleOutcome { drafts += draft; return script.removeAt(0)() }
    var qrisScript: () -> QrisOrder = { QrisOrder("o1", "KJ-1", null, "dine_in", emptyList(), 0, 0, 0, 0, 7) }
    val qrisCalls = mutableListOf<Triple<String, String, Long>>()
    override fun recordQris(draft: CashSaleDraft, reference: String, amountRp: Long): QrisOrder { qrisCalls += Triple(draft.orderId, reference, amountRp); return qrisScript() }
    override fun closingCheck(sessionId: String) = ClosingStatus(listOf(ClosingBarrier("A-08", "Dine in"), ClosingBarrier("A-09", "Takeaway")), 383000)
    val counts = mutableListOf<String>()
    var countFails = false
    var closeResults = mutableListOf<CloseOutcome>()
    var saved: ClosingDraft? = null
    override fun recordCount(countId: String, physicalRp: Long, reason: String) { if (countFails) throw RuntimeException("net"); counts += countId }
    override fun close(sessionId: String, countId: String, paperDone: Boolean) = if (closeResults.isEmpty()) CloseOutcome.Closed else closeResults.removeAt(0)
    override fun closingDraft(sessionId: String) = saved
    override fun saveClosingDraft(draft: ClosingDraft) { saved = draft }
    override fun clearClosingDraft(sessionId: String) { saved = null }
}

private class FakeCatalog : CatalogRepository {
    override fun catalog() = Catalog(listOf(MenuCategory("c", "Kopi")), listOf(MenuEntry("m1", "Kopi", 20000, "c", "", listOf("g1"))), listOf(OptionGroup("g1", "Gula", 1, 1, listOf(OptionChoice("a", "Normal", 0), OptionChoice("b", "Less", 0))), OptionGroup("g2", "Tambahan", 0, 2, emptyList())))
    override fun settings() = PosSettings("up", 1000, 2000)
    override fun setAvailable(entry: MenuEntry, available: Boolean) = true
}

private class FakeSessions(var session: SessionInfo? = null, val open: () -> OpenOutcome = { OpenOutcome.Opened(SessionInfo("s", SessionStatus.AKTIF, 0, null)) }) : SessionRepository {
    val opens = mutableListOf<Pair<String, String>>()
    override fun current() = session
    var stopError: String? = null
    override fun setOrdersAccepting(actionId: String, accepting: Boolean): String? = stopError
    override fun open(summary: OpeningSummary, actionId: String, sessionId: String): OpenOutcome { opens += actionId to sessionId; return open() }
}

private class FakeAuth(var staff: Staff? = Staff("u", "k", "Kasir", StaffRole.KASIR), var fail: Boolean = false) : AuthRepository {
    override fun login(credentials: LoginCredentials): Staff = if (fail) error("Kata sandi salah.") else staff!!
    override fun currentStaff() = staff
    override fun logout() {}
}

private fun PosCashController.addKopi() { openItem(state.catalog.items[0]); pick(state.catalog.groups[0], "a"); saveItem() }

private class FakeFulfillment : FulfillmentRepository {
    val calls = mutableListOf<String>()
    val order = WorkOrder("o1", "P-1", 1, null, listOf(WorkItem("Kopi", 2, "", emptyList(), "bar")), "dine_in")
    override fun queuedOrders() = listOf(order)
    override fun progress(orderId: String) = listOf(WorkGroupProgress("o1", "P-1", 1, "bar", "Bar", 2, 0, 0, 3))
    override fun recordProduction(orderId: String, groupId: String, quantity: Int, expectedVersion: Long) { calls += "prod:$quantity:$expectedVersion" }
    override fun recordDelivery(orderId: String, groupId: String, expectedVersion: Long) {}
    override fun recordIssue(orderId: String, note: String) {}
    override fun recordDispatch(orderId: String, groupId: String, reprint: Boolean) {}
    override fun recordEmergencyNote(noteId: String, originalOrderCode: String, items: String) {}
}

private class NoOrders : OrderRepository {
    override fun list(status: String) = emptyList<QrisOrder>()
    override fun get(code: String): QrisOrder = error("unused")
}

private class NoPayments : PaymentRepository {
    override fun verifyQris(orderId: String, reference: String, amountRp: Long): QrisOrder = error("unused")
    override fun markNotFound(orderId: String): QrisOrder = error("unused")
    override fun releaseReserve(orderId: String, expectedVersion: Long) {}
    override fun cancelNotFound(orderId: String, reason: String): QrisOrder = error("unused")
    override fun latePayment(orderId: String, reference: String, amountRp: Long): QrisOrder = error("unused")
    override fun linkDoublePayment(orderId: String, reference: String): QrisOrder = error("unused")
    override fun refunds(orderId: String) = emptyList<QrisRefund>()
    override fun completeRefund(refundId: String, method: String, reference: String): QrisRefund = error("unused")
    override fun addCorrection(orderId: String, reason: String, kind: String, amountRp: Long, itemLines: String): QrisOrder = error("unused")
}

class ControllersTest {
    @Test
    fun finishAllNeedsConfirmation() {
        val f = FakeFulfillment()
        val c = WorkQueueController(f, NoOrders(), NoPayments())
        c.refresh()
        c.askFinish("o1", "bar")
        assertTrue(f.calls.isEmpty())
        c.cancelFinish()
        c.confirmFinish()
        assertTrue(f.calls.isEmpty())
        c.askFinish("o1", "bar"); c.confirmFinish()
        assertEquals(listOf("prod:2:3"), f.calls)
    }

    private fun stopped(cash: FakeCash, ids: Ids = Ids()) =
        PosCashController(FakeCatalog(), cash, FakeSessions(SessionInfo("s", SessionStatus.BERHENTI_MENERIMA, 0, null)), ids).apply { startClosing() }

    @Test fun closingLoadsBarriersAndSavedDraft() {
        val cash = FakeCash(mutableListOf()).apply { saved = ClosingDraft("s", "c9", 100, "hilang") }
        val c = stopped(cash)
        assertEquals(2, c.state.closing!!.barriers.size)
        assertEquals("c9", c.state.closing!!.draft!!.countId)
    }

    @Test fun saveCountOnlyStoresLocalDraft() {
        val cash = FakeCash(mutableListOf()); val c = stopped(cash)
        c.saveCount("1.000", "selisih")
        assertEquals(1000L, cash.saved!!.physicalRp)
        assertTrue(cash.counts.isEmpty())
    }

    @Test fun finalCloseClosesOnceAndClearsDraft() {
        val cash = FakeCash(mutableListOf()); val c = stopped(cash)
        c.finalClose("383.000", "", true)
        assertEquals(1, cash.counts.size)
        assertEquals("s", c.state.closed!!.code)
        assertNull(cash.saved)
        assertFalse(c.state.closeBusy)
    }

    @Test fun retryAfterLostResponseReusesCountId() {
        val cash = FakeCash(mutableListOf()).apply { closeResults = mutableListOf(CloseOutcome.Failed("net")) }
        val c = stopped(cash)
        c.finalClose("383.000", "", true)
        assertNull(c.state.closed)
        val first = cash.counts.single()
        cash.countFails = true // server already has the count: resend is rejected, close must still go ahead
        c.finalClose("383.000", "", true)
        assertEquals("s", c.state.closed!!.code)
        assertEquals(listOf(first), cash.counts)
    }

    @Test fun countFailureBeforeSendIsReported() {
        val cash = FakeCash(mutableListOf()).apply { countFails = true }
        val c = stopped(cash)
        c.finalClose("383.000", "", true)
        assertNull(c.state.closed)
        assertFalse(c.state.closeBusy)
    }

    @Test fun blockedCloseKeepsDraftAndUpdatesBarriers() {
        val cash = FakeCash(mutableListOf()).apply { closeResults = mutableListOf(CloseOutcome.Blocked(listOf(ClosingBarrier("A-08", "Dine in")))) }
        val c = stopped(cash)
        c.finalClose("383.000", "", true)
        assertNull(c.state.closed)
        assertEquals(1, c.state.closing!!.barriers.size)
        assertEquals(383000L, cash.saved!!.physicalRp)
    }

    @Test fun changedAmountAfterSendUsesNewCountId() {
        val cash = FakeCash(mutableListOf()).apply { closeResults = mutableListOf(CloseOutcome.Failed("net")) }
        val c = stopped(cash)
        c.finalClose("383.000", "", true)
        c.finalClose("380.000", "hitung ulang", true)
        assertEquals(2, cash.counts.size)
        assertTrue(cash.counts[0] != cash.counts[1])
    }

    private fun pos(cash: FakeCash, ids: Ids = Ids()) = PosCashController(FakeCatalog(), cash, FakeSessions(), ids).apply {
        load(); addKopi(); setTendered("50000"); setCustomerLabel("Meja 5")
    }

    @Test fun cashSaleKeepsActionIdWhenResendingSameCart() {
        val cash = FakeCash(mutableListOf({ throw RuntimeException("timeout") }, { SaleOutcome.Accepted(7) }))
        val c = pos(cash)
        c.submit()
        assertTrue(c.state.cart.isNotEmpty(), "failed sale keeps cart for retry")
        c.submit()
        assertEquals(2, cash.drafts.size)
        assertEquals(cash.drafts[0].actionId, cash.drafts[1].actionId)
        assertEquals(cash.drafts[0].orderId, cash.drafts[1].orderId)
        assertTrue(c.state.cart.isEmpty()); assertEquals("A-07", c.state.result?.queue)
    }

    private fun qrisReady(c: PosCashController, amount: String = "20000") {
        c.openPay(); c.setMethod("QRIS"); c.setQrisRef("SP-1"); c.setQrisAmount(amount); c.setQrisChecked(true)
    }

    @Test fun qrisRejectsShortOverAndMissingReference() {
        val cash = FakeCash(mutableListOf()); val c = pos(cash)
        qrisReady(c, "19000"); assertEquals("Kurang Rp1.000.", c.state.qris.error)
        c.setQrisAmount("21000"); assertEquals("Lebih Rp1.000. Perlu penanganan refund selisih.", c.state.qris.error)
        c.setQrisAmount("20000"); c.setQrisRef(" "); assertFalse(c.state.qris.ok)
        c.submit(); assertTrue(cash.qrisCalls.isEmpty(), "invalid form never reaches the server")
    }

    @Test fun qrisSuccessShowsQueueAndKeepsIdsOnRetry() {
        val cash = FakeCash(mutableListOf()).apply { qrisScript = { throw SaleRejected("Referensi ini sudah dipakai pesanan lain.") } }
        val c = pos(cash)
        qrisReady(c); c.submit()
        assertEquals("Referensi ini sudah dipakai pesanan lain.", c.state.payError); assertTrue(c.state.cart.isNotEmpty())
        cash.qrisScript = { QrisOrder("o1", "KJ-1", null, "dine_in", emptyList(), 0, 0, 0, 0, 7) }
        c.setQrisRef("SP-2"); c.submit()
        assertEquals("A-07", c.state.result?.queue); assertEquals("QRIS", c.state.result?.method); assertEquals("SP-2", c.state.result?.reference)
        assertTrue(c.state.cart.isEmpty()); assertEquals(2, cash.qrisCalls.size)
    }

    @Test fun changedCartGetsNewIdsAndRejectionDropsDraft() {
        val cash = FakeCash(mutableListOf({ throw SaleRejected("Total berubah") }, { SaleOutcome.Queued }))
        val c = pos(cash)
        c.submit(); c.addKopi(); c.setTendered("50000"); c.submit()
        assertNotEquals(cash.drafts[0].actionId, cash.drafts[1].actionId)
        assertEquals("Server tidak terjangkau. Penjualan disimpan lokal, akan disinkronkan.", c.state.message)
    }

    @Test fun missingLabelBlocksCashAndQrisThenSendsTrimmedLabel() {
        val cash = FakeCash(mutableListOf({ SaleOutcome.Accepted(1) }))
        val c = pos(cash); c.setCustomerLabel("   ")
        assertFalse(c.state.labelOk); c.submit()
        assertTrue(cash.drafts.isEmpty()); assertEquals("Isi nomor meja dulu.", c.state.message)
        c.toggleTakeaway(true); c.setCustomerLabel(""); c.submit()
        assertEquals("Isi nama pelanggan dulu.", c.state.message)
        qrisReady(c); c.setCustomerLabel(" "); c.submit()
        assertTrue(cash.qrisCalls.isEmpty() && cash.drafts.isEmpty())
        c.setCustomerLabel("  Budi  "); c.setMethod("Tunai"); c.setTendered("50000"); c.submit()
        assertEquals("Budi", cash.drafts.single().customerLabel); assertEquals("", c.state.customerLabel, "label resets after sale")
    }

    @Test fun labelIsCappedAt60AndRulesTrim() {
        val c = pos(FakeCash(mutableListOf()))
        c.setCustomerLabel("x".repeat(80)); assertEquals(60, c.state.customerLabel.length)
        assertEquals("a", PosRules.customerLabel("  a ")); assertNull(PosRules.customerLabel(" ")); assertNull(PosRules.customerLabel("x".repeat(61)))
        assertEquals("Nomor meja", PosRules.labelTitle(false)); assertEquals("Nama pelanggan", PosRules.labelTitle(true))
    }

    @Test fun shortTenderBlocksSubmitWithoutCallingRepository() {
        val cash = FakeCash(mutableListOf())
        val c = pos(cash); c.setTendered("1000"); c.submit()
        assertTrue(cash.drafts.isEmpty()); assertTrue(c.state.message.startsWith("Uang diterima kurang"))
    }

    @Test fun busyBlocksSecondSubmit() {
        val queue = mutableListOf<() -> Unit>()
        val cash = FakeCash(mutableListOf({ SaleOutcome.Queued }))
        val c = PosCashController(FakeCatalog(), cash, FakeSessions(), Ids(), runner = { queue += it })
        c.load(); queue.removeAt(0)(); c.addKopi(); c.setTendered("50000"); c.setCustomerLabel("Meja 5")
        c.submit(); c.submit()
        assertEquals(1, queue.size, "second tap ignored while first is in flight")
        queue.single()()
        assertFalse(c.state.busy)
    }

    @Test fun loginValidatesThenReportsServerError() {
        val c = LoginController(FakeAuth(fail = true))
        c.submit(LoginCredentials("", "x")); assertEquals("Nama pengguna wajib diisi.", c.state.error)
        c.submit(LoginCredentials("k", "x")); assertEquals("Kata sandi salah.", c.state.error); assertFalse(c.state.busy)
        val ok = LoginController(FakeAuth()); ok.submit(LoginCredentials("k", "x")); assertTrue(ok.state.signedIn)
    }

    @Test fun mainSignsOutWhenNoStaffAndHidesCounterForOtherRoles() {
        val out = MainController(FakeAuth(staff = null), FakeSessions(), Ids()); out.refresh()
        assertTrue(out.state.signedOut)
        val other = MainController(FakeAuth(Staff("u", "d", "Dapur", StaffRole.LAINNYA)), FakeSessions(), Ids()); other.refresh()
        assertFalse(other.state.counterVisible); assertFalse(other.state.canOpen)
    }

    @Test fun openingRetryReusesIdsAndRequiresReasonForDifference() {
        val closed = SessionInfo("s0", SessionStatus.DITUTUP, 0, 100000)
        val sessions = FakeSessions(closed, open = { throw RuntimeException("timeout") })
        val c = MainController(FakeAuth(), sessions, Ids()); c.refresh()
        c.confirmOpening("90000", ""); assertEquals("Alasan selisih wajib diisi.", c.state.message); assertTrue(sessions.opens.isEmpty())
        c.confirmOpening("90000", "salah hitung"); c.confirmOpening("90000", "salah hitung")
        assertEquals(sessions.opens[0], sessions.opens[1])
        assertEquals("timeout", c.state.message)
    }

    @Test fun zeroOpeningIsValidAndExistingSessionContinuesWithoutOpening() {
        val sessions = FakeSessions(null)
        val first = MainController(FakeAuth(), sessions, Ids()); first.refresh()
        first.confirmOpening("0", ""); assertEquals(1, sessions.opens.size)
        val active = FakeSessions(SessionInfo("s1", SessionStatus.AKTIF, 0, null))
        val resumed = MainController(FakeAuth(), active, Ids()); resumed.refresh()
        assertFalse(resumed.state.canOpen); assertTrue(resumed.state.counterVisible)
    }

    @Test fun loginNeverOpensASession() {
        val sessions = FakeSessions(null)
        LoginController(FakeAuth()).submit(LoginCredentials("kasir", "rahasia"))
        assertTrue(sessions.opens.isEmpty())
        assertTrue(SessionRules.canOpen(SessionStatus.BELUM_DIBUKA, StaffRole.KASIR))
        assertFalse(SessionRules.canOpen(SessionStatus.BELUM_DIBUKA, StaffRole.LAINNYA))
    }

    @Test fun apiFailureTypeCarriesResult() {
        assertTrue(ApiFailure(ApiResult.Unauthorized, "x").result is ApiResult.Unauthorized)
    }

    @Test fun requiredGroupBlocksSaveAndRadioSwapsPick() {
        val c = pos(FakeCash(mutableListOf()))
        val kopi = c.state.catalog.items[0]; val gula = c.state.catalog.groups[0]
        c.openItem(kopi); c.saveItem()
        assertEquals("Pilihan Gula belum lengkap.", c.state.message)
        c.pick(gula, "a"); c.pick(gula, "b")
        assertEquals(setOf("b"), c.state.item!!.picked)
        c.pick(gula, "b")
        assertEquals(setOf("b"), c.state.item!!.picked, "required radio cannot be cleared")
    }

    @Test fun sameChoiceMergesAndEditReplacesLine() {
        val c = pos(FakeCash(mutableListOf()))
        c.addKopi()
        assertEquals(1, c.state.cart.size); assertEquals(2, c.state.cart[0].quantity)
        c.editLine(0); c.pick(c.state.catalog.groups[0], "b"); c.setDraftQuantity(-1); c.saveItem()
        assertEquals(listOf("b"), c.state.cart[0].optionIds); assertEquals(1, c.state.cart[0].quantity)
        c.step(0, -1); assertEquals(1, c.state.cart.size); assertEquals(0, c.state.removing)
        c.confirmRemove(); assertTrue(c.state.cart.isEmpty())
        c.addKopi(); c.setLineQuantity(0, "1000"); assertEquals(1, c.state.cart[0].quantity)
        c.setLineQuantity(0, "999"); c.step(0, 1); assertEquals(999, c.state.cart[0].quantity)
    }

    @Test fun categoryAndSearchFilterMenu() {
        val c = pos(FakeCash(mutableListOf()))
        c.selectCategory("x"); assertTrue(c.state.menu.isEmpty())
        c.selectCategory("c"); c.search("kop"); assertEquals(1, c.state.menu.size)
    }

    @Test fun switchOrdersOnlyFlipsOnServerSuccess() {
        val sessions = FakeSessions(); sessions.stopError = "Sesi bukan aktif."
        val c = PosCashController(FakeCatalog(), FakeCash(mutableListOf()), sessions, Ids()).apply { load() }
        c.confirmSwitch(); assertTrue(c.state.accepting); assertEquals("Sesi bukan aktif.", c.state.message)
        sessions.stopError = null
        c.confirmSwitch(); assertFalse(c.state.accepting)
        c.confirmSwitch(); assertTrue(c.state.accepting); assertEquals("Pemesanan dibuka kembali.", c.state.message)
    }

    @Test fun closingRulesOrderCountThenBarriersThenPaper() {
        val m = { n: Long -> "Rp$n" }
        assertEquals("Sesuai", ClosingRules.delta(0, m))
        assertEquals("+ Rp5", ClosingRules.delta(5, m))
        assertEquals("\u2212 Rp5", ClosingRules.delta(-5, m))
        assertEquals(250000L, ClosingRules.parse("250.000"))
        assertEquals(null, ClosingRules.parse(""))
        assertTrue(ClosingRules.validateCount("", 100, "")!!.contains("Rp0"))
        assertTrue(ClosingRules.validateCount("90", 100, " ")!!.contains("alasan"))
        assertEquals(null, ClosingRules.validateCount("100", 100, ""))
        assertTrue(ClosingRules.validateFinal("100", 100, "", 2, true)!!.contains("pesanan aktif"))
        assertTrue(ClosingRules.validateFinal("100", 100, "", 0, false)!!.contains("kertas"))
        assertEquals(null, ClosingRules.validateFinal("100", 100, "", 0, true))
    }
}
