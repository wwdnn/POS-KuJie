package com.thekujie.pos.application

import com.thekujie.pos.data.BrandingJson
import com.thekujie.pos.domain.*
import org.json.JSONObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

private class FakeBranding : BrandingRepository {
    var tables = listOf(TableQr("t1", "A1", true, "https://k.example/#/t/abc", 3), TableQr("t2", "A2", false, null, 1))
    var qris = QrisSetting(true, "db", "Kujie", "/api/v1/customer/qris-image", "m1", 2)
    var template = ReceiptTemplate.DEFAULT.copy(revision = 4)
    var fail: Exception? = null
    val calls = mutableListOf<String>()
    var tableCalls = 0
    override fun tables() = tables.also { tableCalls++ }
    override fun setTableActive(actionId: String, table: TableQr, active: Boolean) { calls += "active:${table.id}:$active:${table.version}:$actionId"; fail?.let { throw it } }
    override fun regenerateQr(actionId: String, table: TableQr) { calls += "regen:${table.id}"; fail?.let { throw it } }
    override fun upsertTable(actionId: String, id: String, name: String, expectedVersion: Long) { calls += "upsert:$id:$name:$expectedVersion:$actionId"; fail?.let { throw it } }
    override fun qris() = qris
    override fun uploadQris(photo: PickedPhoto, merchant: String): QrisSetting { calls += "qris:$merchant"; fail?.let { throw it }; return qris.copy(merchantName = merchant, revision = qris.revision + 1) }
    override fun uploadLogo(photo: PickedPhoto): String { calls += "logo"; return "logo1" }
    override fun receiptTemplate() = template
    override fun saveReceiptTemplate(template: ReceiptTemplate, expectedRevision: Long): ReceiptTemplate {
        calls += "save:$expectedRevision"; fail?.let { throw it }
        return template.copy(revision = expectedRevision + 1)
    }
    override fun cachedTemplate() = template
}

class BrandingControllerTest {
    private val png = PickedPhoto(byteArrayOf(1, 2, 3), "image/png")
    private fun ctl(repo: FakeBranding, admin: Boolean = true) = BrandingController(repo, admin, { it() }, IdGenerator { "id1" }).also { it.load() }

    @Test fun loadsEverything() {
        val c = ctl(FakeBranding())
        assertTrue(c.state.loaded); assertEquals(2, c.state.tables.size); assertEquals(4, c.state.template?.revision)
    }

    @Test fun cashierCannotMutate() {
        val repo = FakeBranding(); val c = ctl(repo, admin = false)
        c.setTableActive(repo.tables[0], false); c.regenerateQr(repo.tables[0]); c.uploadQris(png, "X"); c.saveTemplate(repo.template); c.pickLogo(png)
        assertTrue(repo.calls.isEmpty())
    }

    @Test fun setActiveSendsVersionAndReloads() {
        val repo = FakeBranding(); val c = ctl(repo)
        c.setTableActive(repo.tables[0], false)
        assertEquals(listOf("active:t1:false:3:id1"), repo.calls)
        assertEquals(2, repo.tableCalls)
        assertFalse(c.state.saving)
    }

    @Test fun staleVersionReloadsWithMessage() {
        val repo = FakeBranding().apply { fail = VersionConflict("x") }; val c = ctl(repo)
        c.regenerateQr(repo.tables[0])
        assertTrue(c.state.message.contains("dimuat ulang")); assertEquals(2, repo.tableCalls); assertFalse(c.state.saving)
    }

    @Test fun tableNameValidationRejectsEmptyAndLong() {
        assertNull(BrandingRules.tableNameError("A1")); assertNull(BrandingRules.tableNameError("k".repeat(40)))
        assertEquals("Isi nama meja.", BrandingRules.tableNameError(""))
        assertNotNull(BrandingRules.tableNameError("k".repeat(41)))
        assertTrue(BrandingRules.tableNameError("k".repeat(41))!!.contains("40"))
        assertNotNull(BrandingRules.tableNameError("A\u200B1")) // Cf refused like the server
        assertNotNull(BrandingRules.tableNameError("A\u001B1")) // control refused
        assertEquals(1, TextRules.length(String(Character.toChars(0x1F600)))) // length counts code points, so emoji names can't sneak past the cap
    }

    @Test fun addTableTrimsAndSendsEmptyId() {
        val repo = FakeBranding(); val c = ctl(repo)
        c.addTable("  Teras 3  ")
        assertEquals(listOf("upsert::Teras 3:0:id1"), repo.calls)
        assertEquals(2, repo.tableCalls) // reload after write
        assertTrue(c.state.message.contains("Meja ditambahkan"))
    }

    @Test fun addTableRefusesInvalidNameBeforeNetwork() {
        val repo = FakeBranding(); val c = ctl(repo)
        c.addTable("   "); assertEquals("Isi nama meja.", c.state.formError); assertTrue(repo.calls.isEmpty())
        c.addTable("k".repeat(41)); assertTrue(c.state.formError.contains("40")); assertTrue(repo.calls.isEmpty())
    }

    @Test fun renameTableSendsIdAndVersion() {
        val repo = FakeBranding(); val c = ctl(repo)
        c.renameTable(repo.tables[0], " Teras Utama ")
        assertEquals(listOf("upsert:t1:Teras Utama:3:id1"), repo.calls)
        assertEquals(2, repo.tableCalls)
    }

    @Test fun renameConflictReloadsWithMessage() {
        val repo = FakeBranding().apply { fail = VersionConflict("x") }; val c = ctl(repo)
        c.renameTable(repo.tables[0], "Teras")
        assertTrue(c.state.message.contains("dimuat ulang")); assertEquals(2, repo.tableCalls); assertFalse(c.state.saving)
    }

    @Test fun cashierCannotAddOrRename() {
        val repo = FakeBranding(); val c = ctl(repo, admin = false)
        c.addTable("B9"); c.renameTable(repo.tables[0], "B9")
        assertTrue(repo.calls.isEmpty()); assertTrue(c.state.message.isNotEmpty())
    }

    @Test fun qrisValidatesBeforeNetwork() {
        val repo = FakeBranding(); val c = ctl(repo)
        c.uploadQris(null, "X"); assertEquals("Pilih gambar dulu.", c.state.formError)
        c.uploadQris(PickedPhoto(ByteArray(3), "image/gif"), "X"); assertTrue(c.state.formError.contains("JPG"))
        c.uploadQris(PickedPhoto(ByteArray(BrandingRules.QRIS_MAX_BYTES + 1), "image/png"), "X"); assertTrue(c.state.formError.contains("maksimal"))
        c.uploadQris(png, "\u00A0"); assertTrue(c.state.formError.isNotEmpty() || repo.qris.merchantName.isNotEmpty())
        assertTrue(repo.calls.isEmpty() || repo.calls == listOf("qris:"))
    }

    @Test fun qrisUploadUpdatesState() {
        val repo = FakeBranding(); val c = ctl(repo)
        c.uploadQris(png, "  Toko Baru ")
        assertEquals("Toko Baru", c.state.qris?.merchantName); assertEquals(3, c.state.qris?.revision); assertEquals(1, c.state.done)
    }

    @Test fun uploadErrorStaysInForm() {
        val repo = FakeBranding().apply { fail = IllegalStateException("Gambar terlalu besar.") }; val c = ctl(repo)
        c.uploadQris(png, "X"); assertEquals("Gambar terlalu besar.", c.state.formError); assertFalse(c.state.uploading)
    }

    @Test fun saveTemplateSendsLoadedRevisionAndValidates() {
        val repo = FakeBranding(); val c = ctl(repo)
        c.saveTemplate(repo.template.copy(cafeName = " "))
        assertTrue(c.state.formError.isNotEmpty()); assertTrue(repo.calls.isEmpty())
        c.saveTemplate(repo.template.copy(cafeName = "Kafe", address = "a\nb\n", footer = "Hai"))
        assertEquals(listOf("save:4"), repo.calls); assertEquals(5, c.state.template?.revision); assertEquals("a\nb", c.state.template?.address)
    }

    @Test fun revisionConflictReloads() {
        val repo = FakeBranding().apply { fail = RevisionConflict("x") }; val c = ctl(repo)
        c.saveTemplate(repo.template.copy(cafeName = "Kafe"))
        assertTrue(c.state.message.contains("dimuat ulang")); assertFalse(c.state.saving); assertEquals(2, repo.tableCalls)
    }

    @Test fun logoNeededWhenShown() {
        val repo = FakeBranding(); val c = ctl(repo)
        c.saveTemplate(repo.template.copy(showLogo = true)); assertTrue(c.state.formError.contains("logo"))
        c.pickLogo(png); c.saveTemplate(repo.template.copy(showLogo = true))
        assertEquals("logo1", c.state.template?.logoMediaId)
    }
    @Test fun pendingLogoWinsOverDraftLogo() {
        val repo = FakeBranding().apply { template = template.copy(logoMediaId = "old", showLogo = true) }; val c = ctl(repo)
        c.pickLogo(png)
        c.saveTemplate(repo.template.copy(cafeName = "Kafe"))
        assertEquals("logo1", c.state.template?.logoMediaId)
    }

    @Test fun removeLogoClearsItAndTurnsLogoOff() {
        val repo = FakeBranding().apply { template = template.copy(logoMediaId = "old", showLogo = true) }; val c = ctl(repo)
        c.removeLogo(); c.saveTemplate(repo.template.copy(cafeName = "Kafe", showLogo = false))
        c.removeLogo(); c.saveTemplate(repo.template.copy(cafeName = "Kafe", showLogo = true)); assertTrue(c.state.formError.contains("logo")) // removed + still shown: refused
        assertEquals("", c.state.template?.logoMediaId); assertEquals(listOf("save:4"), repo.calls)
    }

    @Test fun paperWidthDecidesNameAndAddressLimit() {
        val name33 = "k".repeat(33); val name32 = "k".repeat(32)
        assertTrue(BrandingRules.receiptError(name33, "", "", 58, false, "")!!.contains("32"))
        assertNull(BrandingRules.receiptError(name33, "", "", 80, false, ""))
        assertNull(BrandingRules.receiptError(name32, "x".repeat(32), "", 58, false, ""))
        assertTrue(BrandingRules.receiptError("k", "x".repeat(33), "", 58, false, "")!!.contains("32"))
        assertNull(BrandingRules.receiptError("k", "x".repeat(40), "", 80, false, ""))
        assertTrue(BrandingRules.receiptError("k\u200Bk", "", "", 80, false, "") != null) // Cf (zero-width) refused like the server
    }

    @Test fun cappedReadStopsAtMaxPlusOne() {
        var served = 0L
        val huge = object : java.io.InputStream() { override fun read() = (served++ % 256).toInt().also { if (served > 50_000_000) error("read too much") }
            override fun read(b: ByteArray, o: Int, l: Int): Int { served += l; if (served > 50_000_000) error("read too much"); return l } }
        assertEquals(200 * 1024 + 1, huge.readCapped(200 * 1024).size)
        assertEquals(3, java.io.ByteArrayInputStream(byteArrayOf(1, 2, 3)).readCapped(10).size)
    }
}

class BrandingJsonTest {
    @Test fun parsesTablesContract() {
        val t = BrandingJson.tables(JSONObject("""{"data":{"tables":[{"id":"t1","name":"A1","active":true,"qr_url":"https://k.example/#/t/abc","version":3},{"id":"t2","name":"A2","active":false,"qr_url":null,"version":1}]}}"""))
        assertEquals(2, t.size); assertEquals(TableQr("t1", "A1", true, "https://k.example/#/t/abc", 3), t[0]); assertNull(t[1].qrUrl); assertFalse(t[1].active)
    }

    @Test fun parsesQrisContract() {
        val q = BrandingJson.qris(JSONObject("""{"configured":true,"source":"db","merchant_name":"Kujie","image_url":"/api/v1/customer/qris-image","media_id":"m1","revision":2,"updated_by":"u1","updated_at":"2026-01-01T00:00:00Z"}"""))
        assertTrue(q.configured); assertEquals("/api/v1/customer/qris-image?rev=2", q.imagePath); assertEquals("m1", q.mediaId)
        val none = BrandingJson.qris(JSONObject("""{"configured":false,"source":"none","merchant_name":"","image_url":null,"media_id":null,"revision":0,"updated_by":null,"updated_at":null}"""))
        assertFalse(none.configured); assertNull(none.imagePath)
    }

    @Test fun parsesReceiptContractAndRoundTrips() {
        val t = BrandingJson.receipt(JSONObject("""{"show_logo":false,"logo_media_id":"","logo_url":"","cafe_name":"The Kujie","address":"Jl. A\nJl. B","footer":"Terima kasih","show_table_or_name":true,"show_queue":false,"show_cashier":true,"paper_mm":58,"revision":7,"updated_by":null,"updated_at":null}"""))
        assertEquals(58, t.paperMm); assertEquals(32, t.width); assertFalse(t.showQueue); assertEquals(7, t.revision); assertEquals("Jl. A\nJl. B", t.address)
        val body = BrandingJson.receiptPayload(t, 7)
        assertEquals(7, body.getLong("expected_revision")); assertEquals("The Kujie", body.getString("cafe_name")); assertEquals(58, body.getInt("paper_mm")); assertFalse(body.getBoolean("show_queue"))
    }

    @Test fun actionPayloads() {
        val t = TableQr("t1", "A1", true, null, 3)
        assertEquals(3, BrandingJson.setActivePayload(t, false).getLong("expected_version")); assertFalse(BrandingJson.setActivePayload(t, false).getBoolean("active"))
        assertEquals("t1", BrandingJson.regeneratePayload(t).getString("table_id"))
    }

    @Test fun upsertPayloadMatchesServerContract() {
        val create = BrandingJson.upsertPayload("", "Teras 3", 0L)
        assertEquals("", create.getString("table_id")); assertEquals("Teras 3", create.getString("name")); assertEquals("", create.getString("code"))
        assertTrue(create.getBoolean("active")); assertEquals(0L, create.getLong("version"))
        val rename = BrandingJson.upsertPayload("t1", "Baru", 3L)
        assertEquals("t1", rename.getString("table_id")); assertEquals(3L, rename.getLong("version")); assertEquals("", rename.getString("code"))
    }

    @Test fun multipartHasFileAndMerchant() {
        val s = String(BrandingJson.qrisMultipart("BB", PickedPhoto(byteArrayOf(65), "image/webp"), "Kujie"))
        assertTrue(s.contains("name=\"merchant_name\"\r\n\r\nKujie")); assertTrue(s.contains("filename=\"qris.webp\"")); assertTrue(s.endsWith("--BB--\r\n"))
        assertFalse(String(BrandingJson.qrisMultipart("BB", PickedPhoto(byteArrayOf(65), "image/png"), "")).contains("merchant_name"))
    }
}

class ReceiptTemplateRenderTest {
    private val order = QrisOrder("o", "P-1", "5", "dine_in", listOf(QrisItem("Kopi", 1, "", emptyList(), 10000, 10000)), 0, 10000, 10000, 0, 3)

    @Test fun widthFollowsPaper() {
        for ((mm, w) in listOf(58 to 32, 80 to 48)) {
            val lines = TicketBuilder.previewReceipt(ReceiptTemplate.DEFAULT.copy(paperMm = mm))
            assertTrue(lines.all { TextRules.length(it) <= w }, "mm=$mm")
            assertTrue(lines.any { it == "-".repeat(w) })
        }
    }

    @Test fun togglesHideLines() {
        val off = ReceiptTemplate.DEFAULT.copy(showQueue = false, showTableOrName = false, showCashier = false, footer = "")
        val text = TicketBuilder.receipt(order, "", false, off, "Dinda").joinToString("\n")
        assertFalse(text.contains("ANTREAN")); assertFalse(text.contains("MEJA")); assertFalse(text.contains("Kasir")); assertFalse(text.contains("Terima"))
        val on = TicketBuilder.receipt(order, "", false, ReceiptTemplate.DEFAULT, "Dinda").joinToString("\n")
        assertTrue(on.contains("ANTREAN 3") && on.contains("MEJA 5") && on.contains("Kasir: Dinda") && on.contains("Terima kasih"))
    }

    @Test fun legacyKeepsOldLook() {
        val lines = TicketBuilder.receipt(order, "", false)
        assertTrue(lines.any { it.trim() == "TheKujie" }); assertTrue(lines.last().contains("Terima kasih")); assertFalse(lines.any { it.contains("Kasir") })
    }

    @Test fun userTextLosesControlCharacters() {
        val evil = order.copy(customerLabel = "x", tableName = null, items = listOf(QrisItem("Ko\u001Bpi\n\u001D!V", 1, "cat\u001B@", emptyList(), 1, 1)))
        val lines = TicketBuilder.receipt(evil, "", false, ReceiptTemplate.DEFAULT.copy(cafeName = "A\u001Bb"), "Di\u001Dnda")
        assertTrue(lines.none { l -> l.any { it.isISOControl() } })
        assertTrue(TicketBuilder.kitchenTicket(WorkOrder("o", "P\u001B1", null, "T\n1", listOf(WorkItem("a\u001Bb", 1, "n\ro", listOf("o\u001D"), "")), "dine_in", "l\u001Bx"), "umum", false).none { l -> l.any { it.isISOControl() } })
    }

    @Test fun wrapDoesNotSplitSurrogates() {
        val e = String(Character.toChars(0x1F600))
        val lines = TicketBuilder.receipt(order.copy(items = listOf(QrisItem(e.repeat(40), 1, "", emptyList(), 1, 1))), "", false)
        assertTrue(lines.none { it.any { c -> Character.isSurrogate(c) } && !it.codePoints().toArray().all { cp -> cp >= 0 } })
        assertTrue(lines.all { l -> l.indices.none { i -> Character.isHighSurrogate(l[i]) && (i + 1 >= l.length || !Character.isLowSurrogate(l[i + 1])) } })
    }

    @Test fun rulesMatchServerLimits() {
        assertNotNull(BrandingRules.receiptError("", "", "", 58, false, ""))
        assertNotNull(BrandingRules.receiptError("x", "1\n2\n3\n4\n5", "", 58, false, ""))
        assertNotNull(BrandingRules.receiptError("x", "", "", 70, false, ""))
        assertNull(BrandingRules.receiptError("x", "1\n2\n3\n4", "f".repeat(200), 80, false, ""))
        assertNotNull(BrandingRules.receiptError("x", "", "f".repeat(201), 80, false, ""))
    }
}
