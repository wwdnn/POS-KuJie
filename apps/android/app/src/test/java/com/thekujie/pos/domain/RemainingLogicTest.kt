package com.thekujie.pos.domain

import com.thekujie.pos.data.ApiParsers
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import org.json.JSONObject

/** Pure-logic gaps: group/option validation, cash recap totals, broken JSON. */
class RemainingLogicTest {
    private fun group(required: Boolean = false, min: Int = 0, max: Int = 1, vararg names: String) =
        GroupDraft("g", 0, "Gula", required, min, max, names.mapIndexed { i, n -> OptionDraft("o$i", n, 0) }, true)

    @Test fun groupValidation() {
        assertNull(MenuAdminRules.groupError(group(false, 0, 1, "Normal", "Less")))
        assertNotNull(MenuAdminRules.groupError(group(false, 0, 1, "Normal", "normal"))) // duplicate, case-insensitive
        assertNotNull(MenuAdminRules.groupError(group(false, 0, 1, "Normal", " "))) // blank option
        assertNotNull(MenuAdminRules.groupError(group(true, 0, 1, "A", "B"))) // required needs min >= 1
        assertNotNull(MenuAdminRules.groupError(group(false, 1, 1, "A", "B"))) // optional needs min 0
        assertNotNull(MenuAdminRules.groupError(group(false, 0, 3, "A", "B"))) // max above option count
        assertNotNull(MenuAdminRules.groupError(group(false, 0, 1, "A").copy(name = " ")))
        val many = (1..21).map { "o$it" }.toTypedArray()
        assertNotNull(MenuAdminRules.groupError(group(false, 0, 1, *many)))
    }

    @Test fun recapTotalsPerPlaceAndAll() {
        val a = CashRecapAccount("cafe", "Kas kafe", "cafe", 0, 50, 20, 30, null, 0)
        val b = CashRecapAccount("drawer", "Laci", "cafe", 0, 5, 1, 4, 4, 0)
        val r = CashRecap("f", "t", 0, 55, 21, 34, 0, listOf(a, b))
        assertEquals(55L to 21L, CashRules.recapTotals(r, "all"))
        assertEquals(5L to 1L, CashRules.recapTotals(r, "drawer"))
        assertEquals(0L to 0L, CashRules.recapTotals(r, "none"))
    }

    @Test fun brokenJsonThrowsInsteadOfPartialData() {
        assertFailsWith<Exception> { ApiParsers.cashRecap(JSONObject("""{"data":{"accounts":[{"name":"x"}]}}""")) } // account_id missing
        assertFailsWith<Exception> { JSONObject("{\"data\":") }
    }
}
