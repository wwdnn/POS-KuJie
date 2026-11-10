package com.thekujie.pos.data

import android.content.Context
import androidx.room.Room
import com.thekujie.pos.BuildConfig
import com.thekujie.pos.application.AuthRepository
import com.thekujie.pos.application.CashBookRepository
import com.thekujie.pos.application.CashRepository
import com.thekujie.pos.application.CatalogRepository
import com.thekujie.pos.application.FulfillmentRepository
import com.thekujie.pos.application.HistoryRepository
import com.thekujie.pos.application.OrderRepository
import com.thekujie.pos.application.PaymentRepository
import com.thekujie.pos.application.PrintRepository
import com.thekujie.pos.application.SessionRepository
import com.thekujie.pos.application.SyncRepository
import com.thekujie.pos.data.repository.AuthRepositoryImpl
import com.thekujie.pos.data.repository.CashBookRepositoryImpl
import com.thekujie.pos.data.repository.CashRepositoryImpl
import com.thekujie.pos.data.repository.CatalogRepositoryImpl
import com.thekujie.pos.data.repository.FulfillmentRepositoryImpl
import com.thekujie.pos.data.repository.HistoryRepositoryImpl
import com.thekujie.pos.data.repository.OrderRepositoryImpl
import com.thekujie.pos.data.repository.PaymentRepositoryImpl
import com.thekujie.pos.data.repository.PrintRepositoryImpl
import com.thekujie.pos.data.repository.SessionRepositoryImpl
import com.thekujie.pos.data.repository.SyncRepositoryImpl

class Repositories(remote: StaffRemoteDataSource, database: PosDatabase) {
    private val engine = SyncEngine(remote, database)
    val auth: AuthRepository = AuthRepositoryImpl(remote, database)
    val session: SessionRepository = SessionRepositoryImpl(remote, database)
    val catalog: CatalogRepository = CatalogRepositoryImpl(remote, engine)
    val orders: OrderRepository = OrderRepositoryImpl(remote)
    val payments: PaymentRepository = PaymentRepositoryImpl(remote)
    val fulfillment: FulfillmentRepository = FulfillmentRepositoryImpl(engine, database, remote)
    val cash: CashRepository = CashRepositoryImpl(remote, engine)
    val cashBook: CashBookRepository = CashBookRepositoryImpl(remote, engine)
    val history: HistoryRepository = HistoryRepositoryImpl(remote)
    val print: PrintRepository = PrintRepositoryImpl(database)
    val sync: SyncRepository = SyncRepositoryImpl(engine)
}

object PosServices {
    @Volatile private var repositories: Repositories? = null

    fun repositories(context: Context): Repositories = repositories ?: synchronized(this) {
        repositories ?: Repositories(
            StaffRemoteDataSource(ApiClient(BuildConfig.API_BASE_URL, SecureTokenStore(context))),
            Room.databaseBuilder(context.applicationContext, PosDatabase::class.java, "the-kujie-pos.db")
                .addMigrations(PosDatabase.MIGRATION_3_4).build(),
        ).also { repositories = it }
    }
}
