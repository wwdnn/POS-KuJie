package com.thekujie.pos.application

import com.thekujie.pos.domain.*
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

private class FakeQuarantine(var fail: Throwable? = null) : QuarantineRepository {
    val calls = mutableListOf<String>()
    override fun list(status: String): List<QuarantineItem> {
        fail?.let { throw it }
        return listOf(QuarantineItem("a1", "payment.record", "CLOCK_AHEAD", "2026-11-13T10:00:00Z", status, "", "Rp10.000"))
    }
    override fun resolve(actionId: String, decision: String, note: String) { calls += "$actionId:$decision:$note" }
}

class Func4Test {
    @Test fun loadShowsItemsWithCause() {
        val c = QuarantineController(FakeQuarantine()); c.load()
        assertEquals("Jam perangkat lebih cepat dari server", c.state.items!!.single().reasonLabel)
    }

    @Test fun forbiddenIsShownNotSwallowed() {
        val c = QuarantineController(FakeQuarantine(SecurityException("Hanya admin yang boleh membuka ini."))); c.load()
        assertEquals("Hanya admin yang boleh membuka ini.", c.state.error)
        assertTrue(c.state.items!!.isEmpty())
    }

    @Test fun resolveSendsDecisionAndNote() {
        val r = FakeQuarantine(); val c = QuarantineController(r); c.load()
        c.resolve("a1", false, " salah jam ")
        assertEquals(listOf("a1:rejected:salah jam"), r.calls)
        assertTrue(!c.state.busy)
    }

    @Test fun unknownReasonKeepsCode() = assertEquals("Perlu diperiksa (X)", QuarantineRules.reasonLabel("X"))
}
