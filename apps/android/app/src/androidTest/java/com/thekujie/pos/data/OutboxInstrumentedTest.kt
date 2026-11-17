package com.thekujie.pos.data

import androidx.room.Room
import androidx.room.testing.MigrationTestHelper
import androidx.test.platform.app.InstrumentationRegistry
import androidx.sqlite.db.framework.FrameworkSQLiteOpenHelperFactory
import java.net.ServerSocket
import org.json.JSONObject
import org.junit.Rule
import org.junit.Test
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull

class OutboxInstrumentedTest {
    @get:Rule val helper = MigrationTestHelper(
        InstrumentationRegistry.getInstrumentation(), PosDatabase::class.java, emptyList(), FrameworkSQLiteOpenHelperFactory())

    private fun db() = Room.inMemoryDatabaseBuilder(InstrumentationRegistry.getInstrumentation().targetContext, PosDatabase::class.java).build()

    @Test fun migration3to4KeepsOutboxAndSeedsSequence() {
        helper.createDatabase("mig", 3).apply {
            execSQL("INSERT INTO sync_outbox (actionId,type,sequence,payloadJson,dependsOn,createdAt,state) VALUES ('a','t',41,'{}','',1,'pending')")
            close()
        }
        val db = helper.runMigrationsAndValidate("mig", 4, true, PosDatabase.MIGRATION_3_4)
        db.query("SELECT value FROM device_counter WHERE id=1").use { it.moveToFirst(); assertEquals(41L, it.getLong(0)) }
        db.query("SELECT COUNT(*) FROM sync_outbox").use { it.moveToFirst(); assertEquals(1, it.getInt(0)) }
    }

    @Test fun hundredActionsKeepOrderAndRetryKeepsId() {
        val d = db(); val engine = SyncEngine(StaffRemoteDataSource(ApiClient("http://127.0.0.1:1", MemoryTokenStore())), d)
        repeat(100) { engine.enqueue("t", JSONObject(), actionId = "id$it", draft = Draft("d$it", "k", "{}", 0)) }
        engine.enqueue("t", JSONObject(), actionId = "id5")
        val rows = d.outboxDao().pending(200)
        assertEquals(100, rows.size)
        assertEquals((1L..100L).toList(), rows.map { it.sequence })
        assertNotNull(d.draftDao().find("d99"))
    }

    @Test fun pullStartsOverWhenServerRejectsTheCursor() {
        val order = """{"type":"order.upsert","data":{"order_id":"o1","order_code":"A-01","order_status":"queued","payment_status":"paid","service_type":"dine_in","queue_number":1,"items":[],"version":1}}"""
        val ok = """{"data":{"epoch":"new","next_cursor":"new:1","has_more":false,"changes":[$order]}}"""
        val gone = """{"code":"CURSOR_EXPIRED","detail":"x"}"""
        val server = ServerSocket(0)
        Thread {
            repeat(2) {
                server.accept().use { s ->
                    val head = s.getInputStream().bufferedReader().readLine().orEmpty()
                    val stale = "cursor=old" in head
                    val body = if (stale) gone else ok
                    s.getOutputStream().write("HTTP/1.1 ${if (stale) 409 else 200} X\r\nContent-Type: application/json\r\nContent-Length: ${body.length}\r\nConnection: close\r\n\r\n$body".toByteArray())
                }
            }
        }.start()
        val d = db(); val tokens = MemoryTokenStore().apply { put("t") }
        d.syncStateDao().put(SyncState(1, "old:9", "old"))
        SyncEngine(StaffRemoteDataSource(ApiClient("http://127.0.0.1:${server.localPort}", tokens)), d).pull()
        server.close()
        assertEquals("new:1", d.syncStateDao().get()?.cursor)
        assertNotNull(d.localOrderDao().find("o1"))
    }
}
