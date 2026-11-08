package com.thekujie.pos.data

import android.content.Context
import androidx.room.Room
import com.thekujie.pos.BuildConfig

object PosServices {
    @Volatile private var repository: StaffRepository? = null

    fun repository(context: Context): StaffRepository = repository ?: synchronized(this) {
        repository ?: StaffRepository(StaffRemoteDataSource(ApiClient(BuildConfig.API_BASE_URL, SecureTokenStore(context))), Room.databaseBuilder(context.applicationContext,
            PosDatabase::class.java, "the-kujie-pos.db").addMigrations(PosDatabase.MIGRATION_3_4).build()).also { repository = it }
    }
}
