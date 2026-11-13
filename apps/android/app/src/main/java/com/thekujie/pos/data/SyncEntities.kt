package com.thekujie.pos.data

import androidx.room.Dao
import androidx.room.Database
import androidx.room.ColumnInfo
import androidx.room.Entity
import androidx.room.Index
import androidx.room.Insert
import androidx.room.OnConflictStrategy
import androidx.room.PrimaryKey
import androidx.room.Query
import androidx.room.RoomDatabase
import com.thekujie.pos.domain.PendingAction

@Entity(tableName = "sync_outbox", indices = [Index("sequence")])
data class SyncOutbox(
    @PrimaryKey val actionId: String,
    val type: String,
    val sequence: Long,
    val payloadJson: String,
    val dependsOn: String,
    val createdAt: Long,
    val state: String = "pending",
) {
    fun toPending(): PendingAction = PendingAction(actionId, type, sequence, payloadJson, dependsOn.split(",").filter { it.isNotBlank() }, createdAt)
}

@Entity(tableName = "sync_state")
data class SyncState(@PrimaryKey val id: Int, val cursor: String, val epoch: String)

@Entity(tableName = "local_orders")
data class LocalOrder(
    @PrimaryKey val id: String,
    val code: String,
    val tableName: String?,
    val serviceType: String,
    val queueNumber: Int?,
    val orderStatus: String,
    val paymentStatus: String,
    val itemsJson: String,
    val version: Long,
    val updatedAt: Long,
    @ColumnInfo(defaultValue = "''") val customerLabel: String = "",
)

@Entity(tableName = "print_queue")
data class PrintTicket(
    @PrimaryKey val id: String,
    val orderId: String,
    val orderCode: String,
    val queueNumber: Int?,
    val groupId: String,
    val groupName: String,
    val linesJson: String,
    val reprint: Boolean = false,
    val createdAt: Long = System.currentTimeMillis(),
    val printedAt: Long? = null,
)

@Entity(tableName = "drafts")
data class Draft(@PrimaryKey val id: String, val kind: String, val payloadJson: String, val updatedAt: Long)

@Entity(tableName = "device_counter")
data class DeviceCounter(@PrimaryKey val id: Int, val value: Long)

@Dao
interface DraftDao {
    @Insert(onConflict = OnConflictStrategy.REPLACE) fun put(draft: Draft)
    @Query("SELECT * FROM drafts WHERE id = :id") fun find(id: String): Draft?
    @Query("DELETE FROM drafts WHERE id = :id") fun delete(id: String)
}

@Dao
interface CounterDao {
    @Insert(onConflict = OnConflictStrategy.IGNORE) fun seed(row: DeviceCounter)
    @Query("UPDATE device_counter SET value = value + 1 WHERE id = 1") fun bump()
    @Query("SELECT value FROM device_counter WHERE id = 1") fun value(): Long
}

@Dao
interface OutboxDao {
    @Query("SELECT * FROM sync_outbox WHERE state = 'pending' ORDER BY sequence LIMIT :limit") fun pending(limit: Int): List<SyncOutbox>
    @Query("SELECT COUNT(*) FROM sync_outbox WHERE state = 'pending'") fun pendingCount(): Int
    @Query("DELETE FROM sync_outbox WHERE state = 'archived' AND type != 'emergency.match_note' AND createdAt < :before") fun purgeArchived(before: Long)
    @Insert(onConflict = OnConflictStrategy.IGNORE) fun insert(action: SyncOutbox): Long
    @Query("SELECT * FROM sync_outbox WHERE actionId = :id") fun find(id: String): SyncOutbox?
    @Query("UPDATE sync_outbox SET state = 'archived' WHERE actionId IN (:ids)") fun archive(ids: List<String>)
    @Query("UPDATE sync_outbox SET state = :state WHERE actionId = :id") fun mark(id: String, state: String)
    @Query("SELECT actionId FROM sync_outbox WHERE state = 'quarantined'") fun quarantinedIds(): List<String>
    @Query("SELECT * FROM sync_outbox ORDER BY sequence DESC LIMIT :limit") fun recent(limit: Int): List<SyncOutbox>
    /** FR96: conflicts and rejects stay until an admin handles them; a paper note stays until matched. */
    @Query("SELECT COUNT(*) FROM sync_outbox WHERE state IN ('conflict','rejected','quarantined','paper_used') OR (type = 'emergency.match_note' AND state = 'archived')") fun conflictCount(): Int
}

@Dao
interface SyncStateDao {
    @Query("SELECT * FROM sync_state WHERE id = 1") fun get(): SyncState?
    @Insert(onConflict = OnConflictStrategy.REPLACE) fun put(state: SyncState)
}

@Dao
interface LocalOrderDao {
    @Query("SELECT * FROM local_orders ORDER BY queueNumber") fun all(): List<LocalOrder>
    @Query("SELECT * FROM local_orders WHERE id = :id LIMIT 1") fun find(id: String): LocalOrder?
    @Insert(onConflict = OnConflictStrategy.REPLACE) fun upsert(order: LocalOrder)
    @Query("DELETE FROM local_orders WHERE orderStatus IN ('expired','cancelled')") fun dropDead()
}

@Dao
interface PrintDao {
    @Query("SELECT * FROM print_queue WHERE printedAt IS NULL ORDER BY createdAt") fun unprinted(): List<PrintTicket>
    @Query("SELECT * FROM print_queue ORDER BY createdAt DESC LIMIT 50") fun recent(): List<PrintTicket>
    @Insert(onConflict = OnConflictStrategy.REPLACE) fun insert(ticket: PrintTicket)
    @Query("UPDATE print_queue SET printedAt = :at WHERE id = :id") fun markPrinted(id: String, at: Long)
    @Query("UPDATE print_queue SET reprint = 1 WHERE id = :id") fun markReprint(id: String)
}

@Entity(tableName = "ticket_templates")
data class TicketTemplateEntity(@PrimaryKey val groupId: String, val title: String, val footer: String, val revision: Long) {
    fun toDomain() = com.thekujie.pos.domain.TicketTemplate(groupId, title, footer, revision)
}

@Dao
interface TicketTemplateDao {
    @Query("SELECT * FROM ticket_templates WHERE groupId = :groupId LIMIT 1") fun find(groupId: String): TicketTemplateEntity?
    @Query("SELECT * FROM ticket_templates") fun all(): List<TicketTemplateEntity>
    @Insert(onConflict = OnConflictStrategy.REPLACE) fun upsert(value: TicketTemplateEntity)
}

/** Wire shapes of `ticket_template.upsert` (change_log) and `group.ticket_update` (action). Pure so JVM tests pin them. */
object TicketJson {
    fun parse(o: org.json.JSONObject): com.thekujie.pos.domain.TicketTemplate =
        com.thekujie.pos.domain.TicketTemplate(o.getString("group_id"), o.optString("title"), o.optString("footer"), o.optLong("revision"))

    fun payload(t: com.thekujie.pos.domain.TicketTemplate, expectedRevision: Long): org.json.JSONObject =
        org.json.JSONObject().put("group_id", t.groupId).put("title", t.title).put("footer", t.footer).put("expected_revision", expectedRevision)
}
