package com.thekujie.pos.data

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import org.json.JSONObject

class ApiParsersTest {
    @Test fun strictParsersRejectMissingFields() {
        assertFailsWith<Exception> { ApiParsers.cashCount(JSONObject("""{"data":{"other":1}}""")) }
    }
}
