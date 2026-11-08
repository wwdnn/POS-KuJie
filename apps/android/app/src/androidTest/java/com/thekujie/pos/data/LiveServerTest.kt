package com.thekujie.pos.data

import androidx.room.Room
import androidx.test.platform.app.InstrumentationRegistry
import com.thekujie.pos.domain.CashSaleDraft
import com.thekujie.pos.domain.SaleLine
import com.thekujie.pos.domain.LoginCredentials
import com.thekujie.pos.domain.OpeningSummary
import com.thekujie.pos.domain.OpenOutcome
import com.thekujie.pos.domain.SaleOutcome
import com.thekujie.pos.domain.SessionStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import java.util.UUID

/**
 * Real device stack (repositories + Room) against a seeded dev server. Opt-in:
 * `-Pandroid.testInstrumentationRunnerArguments.liveServer=http://127.0.0.1:8081`
 * with `adb reverse` to the server. Skipped in the normal hermetic gate.
 */
class LiveServerTest {
    private val args = InstrumentationRegistry.getArguments()

    @Test fun cashierSellsAgainstRealServerAndSyncPullsIt() {
        val base = args.getString("liveServer"); assumeTrue(base != null)
        val password = args.getString("livePassword"); assumeTrue(password != null)
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val database = Room.inMemoryDatabaseBuilder(context, PosDatabase::class.java).build()
        val repositories = Repositories(StaffRemoteDataSource(ApiClient(base!!, MemoryTokenStore())), database)

        assertEquals("cashier", repositories.auth.login(LoginCredentials("cashier", password!!)).username)
        val catalog = repositories.catalog.catalog()
        val menu = catalog.items
        val americano = menu.first { it.name == "Americano" }
        assertEquals(18000L, americano.priceRp)
        assertTrue(repositories.catalog.settings().takeawayFeeRp >= 0)

        if (repositories.session.current()?.status != SessionStatus.AKTIF) {
            val opened = repositories.session.open(OpeningSummary(0, null, null, null), UUID.randomUUID().toString(), UUID.randomUUID().toString())
            assertTrue(opened is OpenOutcome.Opened)
        }
        assertEquals(SessionStatus.AKTIF, repositories.session.current()?.status)

        val draft = CashSaleDraft(UUID.randomUUID().toString(), UUID.randomUUID().toString(), "takeaway",
            listOf(SaleLine(americano.id, 1, emptyList(), "")), americano.priceRp + repositories.catalog.settings().takeawayFeeRp, 50000)
        val first = repositories.cash.recordSale(draft)
        assertTrue("sale outcome $first", first is SaleOutcome.Accepted)
        // Same action id again (lost-response retry) must dedupe, not create a second order.
        assertTrue(repositories.cash.recordSale(draft) is SaleOutcome.Accepted)

        // Latte with a required radio pick plus a priced add-on: server must accept the option-aware total.
        val latte = menu.first { it.id == "latte" }
        assertTrue(catalog.groups.any { it.id == "gula" && it.required })
        val withOptions = CashSaleDraft(UUID.randomUUID().toString(), UUID.randomUUID().toString(), "dine_in",
            listOf(SaleLine(latte.id, 2, listOf("gula-less", "extra-shot"), "tanpa es")), 2 * (latte.priceRp + 5000), 100000)
        assertTrue(repositories.cash.recordSale(withOptions) is SaleOutcome.Accepted)

        repositories.sync.pull()
        val queued = repositories.fulfillment.queuedOrders()
        assertTrue("pulled order in local queue", queued.any { it.id == draft.orderId })
        assertEquals(0, repositories.sync.pendingCount())
    }
}
