package com.thekujie.pos.data

import androidx.room.ColumnInfo
import androidx.room.Dao
import androidx.room.Entity
import androidx.room.Insert
import androidx.room.OnConflictStrategy
import androidx.room.Query
import com.thekujie.pos.domain.AlertLedger
import com.thekujie.pos.domain.OrderAlert
import com.thekujie.pos.domain.OrderAlertKind

/** FR121 ledger: one row per (order, kind). [delivered] 0 = still owed to the cashier, 1 = notified or deliberately skipped (history). */
@Entity(tableName = "order_alerts", primaryKeys = ["orderId", "kind"])
data class OrderAlertSeen(
    val orderId: String, val kind: String, val createdAt: Long,
    @ColumnInfo(defaultValue = "1") val delivered: Int = 1,
    @ColumnInfo(defaultValue = "''") val code: String = "",
    val tableName: String? = null,
)

@Dao
interface OrderAlertDao {
    @Insert(onConflict = OnConflictStrategy.IGNORE) fun insert(seen: OrderAlertSeen): Long
    @Query("UPDATE order_alerts SET delivered = 1 WHERE orderId = :orderId AND kind = :kind") fun markDelivered(orderId: String, kind: String)
    @Query("SELECT * FROM order_alerts WHERE delivered = 0 ORDER BY createdAt, orderId") fun pending(): List<OrderAlertSeen>
    @Query("DELETE FROM order_alerts WHERE delivered = 1 AND createdAt < :before") fun purge(before: Long)
}

class RoomAlertLedger(private val dao: OrderAlertDao) : AlertLedger {
    override fun firstTime(orderId: String, kind: OrderAlertKind, code: String, tableName: String?) =
        dao.insert(OrderAlertSeen(orderId, kind.key, System.currentTimeMillis(), 0, code, tableName)) != -1L
    override fun silence(orderId: String, kind: OrderAlertKind) = dao.markDelivered(orderId, kind.key)
    override fun pending() = dao.pending().mapNotNull { r -> OrderAlertKind.entries.firstOrNull { it.key == r.kind }?.let { OrderAlert(r.orderId, r.code, it, r.tableName) } }
    override fun delivered(alerts: List<OrderAlert>) = alerts.forEach { dao.markDelivered(it.orderId, it.kind.key) }
    override fun purge(before: Long) = dao.purge(before)
}
