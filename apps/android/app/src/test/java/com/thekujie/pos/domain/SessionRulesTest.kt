package com.thekujie.pos.domain

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertFailsWith
import kotlin.test.assertNull
import kotlin.test.assertTrue

class SessionRulesTest {
    @Test fun loginRequiresBothFields() {
        assertEquals("Nama pengguna wajib diisi.", LoginValidator.error(LoginCredentials(" ", "x")))
        assertEquals("Kata sandi wajib diisi.", LoginValidator.error(LoginCredentials("kasir", "")))
        assertNull(LoginValidator.error(LoginCredentials("kasir", "rahasia")))
    }

    @Test fun allSessionStatesHaveLabelsAndOnlyAuthorizedStaffCanOpen() {
        assertEquals(5, SessionStatus.entries.map(SessionRules::label).distinct().size)
        assertEquals("Aktif menerima pesanan", SessionRules.label(SessionStatus.AKTIF))
        assertEquals(SessionStatus.AKTIF, SessionRules.transition(SessionStatus.BELUM_DIBUKA, SessionStatus.AKTIF))
        assertFailsWith<IllegalArgumentException> { SessionRules.transition(SessionStatus.BELUM_DIBUKA, SessionStatus.DITUTUP) }
        assertTrue(SessionRules.canOpen(SessionStatus.BELUM_DIBUKA, StaffRole.KASIR))
        assertTrue(SessionRules.canOpen(SessionStatus.BELUM_DIBUKA, StaffRole.ADMIN))
        assertFalse(SessionRules.canOpen(SessionStatus.BELUM_DIBUKA, StaffRole.LAINNYA))
        for (status in SessionStatus.entries - SessionStatus.BELUM_DIBUKA) {
            assertFalse(SessionRules.canOpen(status, StaffRole.ADMIN))
        }
    }

    @Test fun openingCashDifferenceRequiresReasonOnlyWhenDifferent() {
        assertEquals(-500L, SessionRules.opening(0, 500, "Laci kosong").difference)
        assertEquals(0L, SessionRules.opening(500, 500, null).difference)
        assertNull(SessionRules.opening(0, null, null).difference)
        assertFailsWith<IllegalArgumentException> { SessionRules.opening(0, 500, " ") }
        assertFailsWith<IllegalArgumentException> { SessionRules.opening(-1, null, null) }
    }
}
