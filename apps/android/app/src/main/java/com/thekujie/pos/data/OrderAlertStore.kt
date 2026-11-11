package com.thekujie.pos.data

import androidx.room.Dao
import androidx.room.Entity
import androidx.room.Insert
import androidx.room.OnConflictStrategy
import androidx.room.Query
import com.thekujie.pos.domain.AlertLedger
import com.thekujie.pos.domain.OrderAlertKind

/** FR121 dedup: one row per (order, kind) already alerted or deliberately skipped (history). */
@Entity(tableName = "order_alerts", primaryKeys = ["orderId", "kind"])
data class OrderAlertSeen(val orderId: String, val kind: String, val createdAt: Long)

@Dao
interface OrderAlertDao {
    @Insert(onConflict = OnConflictStrategy.IGNORE) fun insert(seen: OrderAlertSeen): Long
    @Query("DELETE FROM order_alerts WHERE createdAt < :before") fun purge(before: Long)
}

class RoomAlertLedger(private val dao: OrderAlertDao) : AlertLedger {
    override fun firstTime(orderId: String, kind: OrderAlertKind) = dao.insert(OrderAlertSeen(orderId, kind.key, System.currentTimeMillis())) != -1L
}
