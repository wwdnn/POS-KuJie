package com.thekujie.pos.data

import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Test

class SecureTokenStoreTest {
    private val ctx = InstrumentationRegistry.getInstrumentation().targetContext
    private fun store() = SecureTokenStore(ctx, "test_key", "test_token")

    @Test fun roundTripSurvivesNewInstanceAndPrefsHoldNoPlaintext() {
        store().apply { clear(); put("super-secret-token") }
        assertEquals("super-secret-token", store().get())
        val raw = ctx.getSharedPreferences("test_token", 0).all.values.joinToString()
        assertFalse(raw.contains("super-secret-token"))
    }

    @Test fun corruptedCiphertextForcesLogout() {
        val s = store().apply { clear(); put("t") }
        ctx.getSharedPreferences("test_token", 0).edit().putString("ct", "AAAA").commit()
        assertNull(s.get()); assertNull(store().get())
    }
}
