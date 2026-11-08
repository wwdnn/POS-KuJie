package com.thekujie.pos.data

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Test

class SyncPageParserTest {
    @Test fun unknownChangeTypesAreIgnored() {
        val page = ApiParsers.syncPage(JSONObject("""{"data":{"epoch":"e1","next_cursor":"c","has_more":false,"changes":[{"type":"future.thing","data":{"x":1}}]}}"""))
        assertEquals(0, page.orders.size)
        assertEquals("c", page.nextCursor)
        assertEquals(false, page.hasMore)
    }
}
