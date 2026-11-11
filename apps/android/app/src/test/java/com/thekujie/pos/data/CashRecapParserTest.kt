package com.thekujie.pos.data

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import org.json.JSONObject

/** JSON shaped like handlers_cash.go cashRecap: counted_rp is null when never counted, timestamps are RFC3339. */
class CashRecapParserTest {
    @Test fun parsesServerShape() {
        val r = ApiParsers.cashRecap(JSONObject("""{"data":{"from":"2026-11-10T17:00:00Z","to":"2026-11-11T17:00:00Z","accounts":[
            {"account_id":"cafe","name":"Kas kafe","kind":"cafe","opening_rp":100,"in_rp":50,"out_rp":20,"expected_rp":130,"counted_rp":null,"difference_rp":0,"count_count":0,"movement_count":3},
            {"account_id":"drawer","name":"Laci","kind":"cafe","opening_rp":0,"in_rp":5,"out_rp":0,"expected_rp":5,"counted_rp":7,"difference_rp":2,"count_count":1,"movement_count":1}],
            "opening_rp":100,"in_rp":55,"out_rp":20,"expected_rp":135,"difference_rp":2}}"""))
        assertEquals(2, r.accounts.size)
        assertNull(r.accounts[0].countedRp)
        assertEquals(7L, r.accounts[1].countedRp)
        assertEquals(55L, r.inRp)
    }

    @Test fun emptyAccountsIsNotAnError() {
        assertEquals(0, ApiParsers.cashRecap(JSONObject("""{"data":{"from":"a","to":"b","accounts":null}}""")).accounts.size)
    }

    @Test fun differenceComparesCountWithExpected() {
        // Counted 1.000 when stored difference was 0; 1.000 moved in later, so expected is 2.000.
        val a = com.thekujie.pos.domain.CashRecapAccount("cafe", "Kas kafe", "cafe", 0, 2000, 0, 2000, 1000, 0)
        assertEquals(-1000L, com.thekujie.pos.domain.CashRules.recapDifference(a))
        assertEquals(5L, com.thekujie.pos.domain.CashRules.recapDifference(a.copy(countedRp = null, differenceRp = 5)))
    }
}
