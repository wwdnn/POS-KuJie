package com.thekujie.pos.data.printer

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build

/**
 * BLUETOOTH_CONNECT runtime permission (API 31+, minSdk 26): pre-31 the legacy
 * BLUETOOTH permission is install-time. Pure predicate + request constant so the
 * controller and JVM tests never touch android.permission.
 */
object PrinterPermissions {
    const val REQUEST_CODE = 4759

    fun required(context: Context): Array<String> =
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) arrayOf(Manifest.permission.BLUETOOTH_CONNECT) else emptyArray()

    fun granted(context: Context): Boolean =
        required(context).all { context.checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED }
}
