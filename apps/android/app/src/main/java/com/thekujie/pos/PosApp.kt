package com.thekujie.pos

import android.app.Application
import android.os.StrictMode

class PosApp : Application() {
    override fun onCreate() {
        super.onCreate()
        // Debug only: log (not crash) disk/network on the main thread and leaks.
        if (BuildConfig.DEBUG) {
            StrictMode.setThreadPolicy(StrictMode.ThreadPolicy.Builder().detectAll().penaltyLog().build())
            StrictMode.setVmPolicy(StrictMode.VmPolicy.Builder().detectLeakedClosableObjects().detectActivityLeaks().penaltyLog().build())
        }
    }
}
