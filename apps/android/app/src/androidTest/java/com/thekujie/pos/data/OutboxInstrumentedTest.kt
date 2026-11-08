package com.thekujie.pos.data

import androidx.room.Room
import androidx.room.testing.MigrationTestHelper
import androidx.test.platform.app.InstrumentationRegistry
import androidx.sqlite.db.framework.FrameworkSQLiteOpenHelperFactory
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
}
