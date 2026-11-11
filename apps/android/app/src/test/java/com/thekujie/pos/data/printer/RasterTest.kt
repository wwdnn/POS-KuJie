package com.thekujie.pos.data.printer

import com.thekujie.pos.domain.QrCode
import com.thekujie.pos.domain.TicketBuilder
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class RasterTest {
    @Test fun logoScalesToPaperAndHeaderIsGsV0() {
        val w = 800; val h = 100
        val r = Raster.fromArgb(IntArray(w * h) { 0xFF000000.toInt() }, w, h, Raster.DOTS_58, Raster.LOGO_MAX_HEIGHT)
        assertEquals(48, r.bytesPerRow); assertEquals(48, r.height); assertTrue(r.height <= Raster.LOGO_MAX_HEIGHT)
        val b = r.toEscPos()
        assertContentEquals(byteArrayOf(0x1D, 0x76, 0x30, 0, 48, 0, r.height.toByte(), 0), b.copyOfRange(0, 8))
        assertEquals(8 + 48 * r.height, b.size)
        assertTrue(r.data.all { it == 0xFF.toByte() || it.toInt() and 0xFF != 0 }) // solid black stays black
    }

    @Test fun whiteAndTransparentStayWhiteAndSmallLogoIsNotEnlarged() {
        val white = Raster.fromArgb(IntArray(16 * 8) { 0x00000000 }, 16, 8, Raster.DOTS_80, 160)
        assertEquals(2, white.bytesPerRow); assertEquals(8, white.height); assertTrue(white.data.all { it == 0.toByte() })
    }

    @Test fun qrRasterIsCrispAndFits() {
        val m = QrCode.encode("https://k.example/#/t/abc")
        val r = Raster.fromQr(m, 288)
        assertTrue(r.widthDots <= 288 + 7); assertEquals(r.height, (m.size + 4) * ((288) / (m.size + 4)))
        assertTrue(r.data.any { it != 0.toByte() })
    }

    @Test fun encoderSwapsMarkerForRasterAndDropsItWhenMissing() {
        val r = Raster(1, 2, byteArrayOf(0x55, 0x2A))
        val withLogo = EscPosEncoder().encode(listOf(TicketBuilder.LOGO, "Kafe")) { r }
        val without = EscPosEncoder().encode(listOf(TicketBuilder.LOGO, "Kafe")) { null }
        val gsv0 = byteArrayOf(0x1D, 0x76, 0x30, 0, 1, 0, 2, 0, 0x55, 0x2A)
        assertTrue(String(withLogo, Charsets.ISO_8859_1).contains(String(gsv0, Charsets.ISO_8859_1)))
        assertTrue(String(without, Charsets.ISO_8859_1).contains("Kafe")); assertEquals(withLogo.size - without.size, 10 + 3 + 3) // raster + ALIGN center + ALIGN back to left
    }

    @Test fun previewShowsLogoLineOnlyWhenActive() {
        val t = com.thekujie.pos.domain.ReceiptTemplate.DEFAULT.copy(showLogo = true, logoMediaId = "m")
        assertEquals(TicketBuilder.LOGO, TicketBuilder.previewReceipt(t).first())
        assertTrue(TicketBuilder.LOGO !in TicketBuilder.previewReceipt(t.copy(showLogo = false)))
    }
}
