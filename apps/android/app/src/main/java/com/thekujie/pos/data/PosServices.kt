package com.thekujie.pos.data

import android.content.Context
import androidx.room.Room

object PosServices {
    private val remote: StaffRemoteDataSource = StaffRemoteDataSource()
    @Volatile private var repository: StaffRepository? = null

    fun repository(context: Context): StaffRepository = repository ?: synchronized(this) {
        repository ?: StaffRepository(remote, Room.databaseBuilder(context.applicationContext,
            PosDatabase::class.java, "the-kujie-pos.db").addMigrations(PosDatabase.MIGRATION_3_4).build()).also { repository = it }
    }
}
