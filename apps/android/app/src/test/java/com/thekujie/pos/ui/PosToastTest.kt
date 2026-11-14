package com.thekujie.pos.ui

import kotlin.test.Test
import kotlin.test.assertEquals

class PosToastTest {
    @Test fun failuresAndValidationAreError() {
        assertEquals(PosToast.Kind.ERROR, PosToast.kindOf("Gagal menyimpan PDF."))
        assertEquals(PosToast.Kind.ERROR, PosToast.kindOf("Isi nomor meja dulu."))
        assertEquals(PosToast.Kind.ERROR, PosToast.kindOf("Pilihan Gula belum lengkap."))
        assertEquals(PosToast.Kind.ERROR, PosToast.kindOf("Keranjang masih kosong."))
    }
    @Test fun cautionsAreWarning() {
        assertEquals(PosToast.Kind.WARNING, PosToast.kindOf("Masih offline. Data dipertahankan."))
        assertEquals(PosToast.Kind.WARNING, PosToast.kindOf("Tersimpan di perangkat, dikirim saat tersambung."))
        assertEquals(PosToast.Kind.WARNING, PosToast.kindOf("Pemesanan sedang ditutup."))
    }
    @Test fun everythingElseIsSuccess() {
        assertEquals(PosToast.Kind.SUCCESS, PosToast.kindOf("Template struk disimpan."))
        assertEquals(PosToast.Kind.SUCCESS, PosToast.kindOf("Pembayaran lunas · antrean A-001"))
    }
    @Test fun topInsetKeepsGapBelowStatusBar() {
        assertEquals(80, PosToast.topMarginPx(insetTop = 62, gapPx = 18))
        assertEquals(18, PosToast.topMarginPx(insetTop = -5, gapPx = 18))
    }
}
