package com.thekujie.pos.application

import com.thekujie.pos.domain.*
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

private class FakeQrisRepo(var qris: QrisSetting? = null, var fail: Boolean = false) : BrandingRepository {
    override fun qris(): QrisSetting { if (fail) throw java.io.IOException("offline"); return qris!! }
    override fun tables() = emptyList<TableQr>()
    override fun setTableActive(actionId: String, table: TableQr, active: Boolean) = Unit
    override fun regenerateQr(actionId: String, table: TableQr) = Unit
    override fun upsertTable(actionId: String, id: String, name: String, expectedVersion: Long) = Unit
    override fun uploadQris(photo: PickedPhoto, merchant: String) = error("unused")
    override fun uploadLogo(photo: PickedPhoto) = error("unused")
    override fun receiptTemplate() = ReceiptTemplate.DEFAULT
    override fun saveReceiptTemplate(template: ReceiptTemplate, expectedRevision: Long) = template
    override fun cachedTemplate() = ReceiptTemplate.DEFAULT
}

class QrisPreviewControllerTest {
    private val ok = QrisSetting(true, "db", "Kujie", "/api/v1/customer/qris-image", "m1", 3)

    @Test fun configuredShowsImageWithRevision() {
        val c = QrisPreviewController(FakeQrisRepo(ok)).also { it.load() }
        assertEquals(QrisView.Image("/api/v1/customer/qris-image?rev=3", "Kujie"), QrisPreviewRules.view(c.state))
    }

    @Test fun notConfiguredShowsHint() {
        val c = QrisPreviewController(FakeQrisRepo(QrisSetting(false, "none", "", null, null, 0))).also { it.load() }
        assertEquals(QrisView.Missing(QrisPreviewRules.MISSING), QrisPreviewRules.view(c.state))
    }

    @Test fun offlineFirstLoadShowsHintThenKeepsCachedOnFailure() {
        val repo = FakeQrisRepo(fail = true)
        val c = QrisPreviewController(repo).also { it.load() }
        assertTrue(QrisPreviewRules.view(c.state) is QrisView.Missing)
        repo.fail = false; repo.qris = ok; c.load()
        repo.fail = true; c.load()
        assertTrue(QrisPreviewRules.view(c.state) is QrisView.Image)
    }

    @Test fun loadingBeforeFirstResult() {
        assertEquals(QrisView.Loading, QrisPreviewRules.view(QrisPreviewState(loading = true)))
    }

    @Test fun staleLoadIgnored() {
        val queue = ArrayDeque<() -> Unit>()
        val repo = FakeQrisRepo(ok)
        val c = QrisPreviewController(repo) { queue.add(it) }
        c.load(); c.load()
        queue.removeFirst()()   // first load runs after second started: must be dropped
        assertTrue(c.state.loading)
        queue.removeFirst()()
        assertEquals(ok, c.state.setting)
    }
}
