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
import androidx.room.migration.Migration
import androidx.sqlite.db.SupportSQLiteDatabase

@Entity(tableName = "staff_users", indices = [Index(value = ["username"], unique = true)])
data class StaffUser(@PrimaryKey val id: String, val username: String, val displayName: String, val role: String)

@Entity(tableName = "operational_sessions")
data class OperationalSession(@PrimaryKey val id: String, val status: String, val openingCash: Long, val previousClosingCash: Long?, val discrepancyReason: String?, val openedByStaffId: String, val openedAt: Long, val closingCash: Long? = null)

@Entity(tableName = "menu_categories")
data class MenuCategory(@PrimaryKey val id: String, val name: String, val sortOrder: Int, val active: Boolean)

@Entity(tableName = "menu_items", indices = [Index("categoryId")])
data class MenuItem(@PrimaryKey val id: String, val categoryId: String, val name: String, val price: Long, val active: Boolean)

@Entity(tableName = "option_groups", indices = [Index("menuItemId")])
data class OptionGroup(@PrimaryKey val id: String, val menuItemId: String, val name: String, val minSelect: Int, val maxSelect: Int)

@Entity(tableName = "options", indices = [Index("groupId")])
data class Option(@PrimaryKey val id: String, val groupId: String, val name: String, val priceDelta: Long, val active: Boolean)

@Entity(tableName = "cash_accounts")
data class CashAccount(@PrimaryKey val id: String, val name: String, val balance: Long, val active: Boolean)

@Entity(tableName = "tables")
data class TableEntity(@PrimaryKey val id: String, val name: String, val active: Boolean, val sortOrder: Int)

@Dao
interface StaffDao {
    @Query("SELECT * FROM staff_users WHERE id = :id LIMIT 1") fun find(id: String): StaffUser?
    @Insert(onConflict = OnConflictStrategy.REPLACE) fun upsert(value: StaffUser)
}

@Dao
interface SessionDao {
    @Query("SELECT * FROM operational_sessions ORDER BY openedAt DESC LIMIT 1") fun latest(): OperationalSession?
    @Insert(onConflict = OnConflictStrategy.REPLACE) fun upsert(value: OperationalSession)
}

@Dao
interface MasterDataDao {
    @Query("SELECT * FROM menu_categories ORDER BY sortOrder") fun categories(): List<MenuCategory>
    @Query("SELECT * FROM menu_items WHERE active = 1 ORDER BY name") fun menuItems(): List<MenuItem>
    @Query("SELECT * FROM option_groups WHERE menuItemId = :itemId") fun optionGroups(itemId: String): List<OptionGroup>
    @Query("SELECT * FROM options WHERE groupId = :groupId AND active = 1") fun options(groupId: String): List<Option>
    @Query("SELECT * FROM cash_accounts WHERE active = 1 ORDER BY name") fun cashAccounts(): List<CashAccount>
    @Query("SELECT * FROM tables WHERE active = 1 ORDER BY sortOrder") fun tables(): List<TableEntity>
    @Insert(onConflict = OnConflictStrategy.REPLACE) fun upsertCategories(values: List<MenuCategory>)
    @Insert(onConflict = OnConflictStrategy.REPLACE) fun upsertItems(values: List<MenuItem>)
    @Insert(onConflict = OnConflictStrategy.REPLACE) fun upsertGroups(values: List<OptionGroup>)
    @Insert(onConflict = OnConflictStrategy.REPLACE) fun upsertOptions(values: List<Option>)
    @Insert(onConflict = OnConflictStrategy.REPLACE) fun upsertAccounts(values: List<CashAccount>)
    @Insert(onConflict = OnConflictStrategy.REPLACE) fun upsertTables(values: List<TableEntity>)
}

@Database(entities = [StaffUser::class, OperationalSession::class, MenuCategory::class, MenuItem::class, OptionGroup::class, Option::class, CashAccount::class, TableEntity::class, SyncOutbox::class, SyncState::class, LocalOrder::class, PrintTicket::class, Draft::class, DeviceCounter::class, OrderAlertSeen::class, TicketTemplateEntity::class], version = 8, exportSchema = true)
abstract class PosDatabase : RoomDatabase() {
    abstract fun staffDao(): StaffDao
    abstract fun sessionDao(): SessionDao
    abstract fun masterDataDao(): MasterDataDao
    abstract fun outboxDao(): OutboxDao
    abstract fun syncStateDao(): SyncStateDao
    abstract fun localOrderDao(): LocalOrderDao
    abstract fun printDao(): PrintDao
    abstract fun draftDao(): DraftDao
    abstract fun counterDao(): CounterDao
    abstract fun orderAlertDao(): OrderAlertDao
    abstract fun ticketTemplateDao(): TicketTemplateDao

    companion object {
        const val TICKET_TEMPLATES_SQL = "CREATE TABLE IF NOT EXISTS `ticket_templates` (`groupId` TEXT NOT NULL, `title` TEXT NOT NULL, `footer` TEXT NOT NULL, `revision` INTEGER NOT NULL, PRIMARY KEY(`groupId`))"

        /** v7 -> v8: per work group kitchen ticket template. New table only; filled by the next sync pull. */
        val MIGRATION_7_8 = object : Migration(7, 8) {
            override fun migrate(db: SupportSQLiteDatabase) { db.execSQL(TICKET_TEMPLATES_SQL) }
        }

        /** v6 -> v7: ledger rows become pending/delivered. Existing rows were already handled: delivered = 1. */
        val MIGRATION_6_7 = object : Migration(6, 7) {
            override fun migrate(db: SupportSQLiteDatabase) {
                db.execSQL("ALTER TABLE `order_alerts` ADD COLUMN `delivered` INTEGER NOT NULL DEFAULT 1")
                db.execSQL("ALTER TABLE `order_alerts` ADD COLUMN `code` TEXT NOT NULL DEFAULT ''")
                db.execSQL("ALTER TABLE `order_alerts` ADD COLUMN `tableName` TEXT")
            }
        }

        /** v5 -> v6: FR121 alert dedup ledger. New table only; no existing data touched. */
        val MIGRATION_5_6 = object : Migration(5, 6) {
            override fun migrate(db: SupportSQLiteDatabase) {
                db.execSQL("CREATE TABLE IF NOT EXISTS `order_alerts` (`orderId` TEXT NOT NULL, `kind` TEXT NOT NULL, `createdAt` INTEGER NOT NULL, PRIMARY KEY(`orderId`, `kind`))")
            }
        }

        /** v4 -> v5: FR122 label on the local order copy; old rows get ''. */
        val MIGRATION_4_5 = object : Migration(4, 5) {
            override fun migrate(db: SupportSQLiteDatabase) {
                db.execSQL("ALTER TABLE `local_orders` ADD COLUMN `customerLabel` TEXT NOT NULL DEFAULT ''")
            }
        }

        /** v3 -> v4: drafts + persistent device sequence, seeded from the highest outbox sequence. */
        val MIGRATION_3_4 = object : Migration(3, 4) {
            override fun migrate(db: SupportSQLiteDatabase) {
                db.execSQL("CREATE TABLE IF NOT EXISTS `drafts` (`id` TEXT NOT NULL, `kind` TEXT NOT NULL, `payloadJson` TEXT NOT NULL, `updatedAt` INTEGER NOT NULL, PRIMARY KEY(`id`))")
                db.execSQL("CREATE TABLE IF NOT EXISTS `device_counter` (`id` INTEGER NOT NULL, `value` INTEGER NOT NULL, PRIMARY KEY(`id`))")
                db.execSQL("INSERT INTO device_counter (id, value) SELECT 1, COALESCE(MAX(sequence), 0) FROM sync_outbox")
            }
        }
    }
}
