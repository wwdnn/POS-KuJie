package com.thekujie.pos.data

import androidx.room.Dao
import androidx.room.Database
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

@Dao
interface OutboxDao {
    @Query("SELECT * FROM sync_outbox WHERE state = 'pending' ORDER BY sequence LIMIT :limit") fun pending(limit: Int): List<SyncOutbox>
    @Query("SELECT COUNT(*) FROM sync_outbox WHERE state = 'pending'") fun pendingCount(): Int
    @Query("DELETE FROM sync_outbox WHERE actionId IN (:ids)") fun delete(ids: List<String>)
    @Query("DELETE FROM sync_outbox WHERE state = 'archived' AND createdAt < :before") fun purgeArchived(before: Long)
    @Insert(onConflict = OnConflictStrategy.REPLACE) fun insert(action: SyncOutbox)
    @Query("UPDATE sync_outbox SET state = 'archived' WHERE actionId IN (:ids)") fun archive(ids: List<String>)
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
