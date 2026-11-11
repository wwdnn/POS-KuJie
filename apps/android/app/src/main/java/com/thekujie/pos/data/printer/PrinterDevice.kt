package com.thekujie.pos.data.printer

import android.bluetooth.BluetoothAdapter
import com.thekujie.pos.application.PrinterLocator
import com.thekujie.pos.domain.PrinterRules
import com.thekujie.pos.domain.PrinterSnapshot

/** Finds the paired ECO80BT. Cheap binder calls only (no discovery, no connect), safe on the UI thread. */
class PrinterDevice(private val adapter: BluetoothAdapter?, private val granted: () -> Boolean) : PrinterLocator {
    override fun snapshot(): PrinterSnapshot {
        val ok = granted()
        val device = if (ok && adapter != null) try {
            adapter.bondedDevices?.firstOrNull { it.name?.contains("ECO80", ignoreCase = true) == true }
        } catch (e: SecurityException) { null } else null
        return PrinterRules.snapshot(adapter != null, adapter?.isEnabled == true, ok, device?.name, device?.address)
    }
}
