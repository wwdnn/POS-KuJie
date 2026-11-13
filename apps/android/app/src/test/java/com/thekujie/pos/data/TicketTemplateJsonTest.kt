package com.thekujie.pos.data

import com.thekujie.pos.domain.TicketTemplate
import java.io.File
import org.json.JSONObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class TicketTemplateJsonTest {
    @Test fun changeLogEventParsedAndOthersIgnored() {
        val page = ApiParsers.syncPage(JSONObject("""{"data":{"epoch":"e","next_cursor":"c","has_more":false,"changes":[
            {"type":"ticket_template.upsert","data":{"group_id":"bar","title":"BAR","footer":"hai","revision":3}},
            {"type":"ticket_template.upsert","data":{"title":"broken"}},
            {"type":"future.thing","data":{}}]}}"""))
        assertEquals(listOf(TicketTemplate("bar", "BAR", "hai", 3)), page.templates)
        assertTrue(page.orders.isEmpty())
    }

    @Test fun actionPayloadCarriesExpectedRevision() {
        val p = TicketJson.payload(TicketTemplate("bar", "BAR", "f", 0), 4)
        assertEquals("bar", p.getString("group_id")); assertEquals("BAR", p.getString("title")); assertEquals("f", p.getString("footer")); assertEquals(4L, p.getLong("expected_revision"))
    }

    @Test fun schema8AddsTicketTemplatesOverSchema7() {
        val dir = "schemas/com.thekujie.pos.data.PosDatabase"
        val v8 = File("$dir/8.json").readText(); val v7 = File("$dir/7.json").readText()
        assertTrue("\"version\": 8" in v8)
        assertTrue(PosDatabase.TICKET_TEMPLATES_SQL.replace("`ticket_templates`", "`\${TABLE_NAME}`") in v8)
        assertTrue("ticket_templates" !in v7)
        assertEquals(7, PosDatabase.MIGRATION_7_8.startVersion); assertEquals(8, PosDatabase.MIGRATION_7_8.endVersion)
    }
}
