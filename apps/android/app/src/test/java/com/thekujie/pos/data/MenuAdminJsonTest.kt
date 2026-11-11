package com.thekujie.pos.data

import com.thekujie.pos.domain.*
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class MenuAdminJsonTest {
    @Test fun menuPayloadKeepsServerKeysAndOmitsAvailability() {
        val j = MenuAdminJson.menuPayload(MenuDraft("m", 3, " Kopi ", 15000, "c", "bar", listOf("g"), "med", "", 2, "d", true, false))
        assertEquals("Kopi", j.getString("name")); assertEquals(3, j.getLong("version")); assertEquals(1, j.getJSONArray("option_group_ids").length())
        assertTrue(j.optString("available").isEmpty())
    }

    @Test fun groupPayloadAndMultipart() {
        val j = MenuAdminJson.groupPayload(GroupDraft("g", 1, "Gula", true, 1, 1, listOf(OptionDraft("o1", "Normal", 0)), false))
        assertEquals("o1", j.getJSONArray("options").getJSONObject(0).getString("option_id"))
        val body = String(MenuAdminJson.multipart("B", PickedPhoto(byteArrayOf(1, 2), "image/png")), Charsets.ISO_8859_1)
        assertTrue(body.startsWith("--B\r\nContent-Disposition: form-data; name=\"file\"")); assertTrue(body.endsWith("\r\n--B--\r\n"))
    }
}
