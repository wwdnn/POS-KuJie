package com.thekujie.pos.data.printer

import android.bluetooth.BluetoothAdapter
import android.bluetooth.BluetoothSocket
import java.io.IOException
import java.util.UUID

/**
 * RFCOMM/SPP client for the ECO80BT using android.bluetooth only. All calls block, so the
 * factory is only ever invoked from the PrintController worker thread.
 */
class BluetoothPrinterTransport(private val socket: BluetoothSocket) : PrinterTransport {
    override fun write(bytes: ByteArray) = socket.outputStream.write(bytes)
    override fun flush() = socket.outputStream.flush()
    override fun close() = socket.close()
}

class BluetoothPrinterTransportFactory(
    private val adapter: BluetoothAdapter?,
    private val hasPermission: () -> Boolean,
) : PrinterTransportFactory {
    override fun open(address: String): PrinterTransport {
        if (!hasPermission()) throw IOException("Izin bluetooth belum diberikan")
        val adapter = adapter ?: throw IOException("Perangkat tidak memiliki Bluetooth")
        if (!adapter.isEnabled) throw IOException("Bluetooth belum aktif")
        if (!BluetoothAdapter.checkBluetoothAddress(address)) throw IOException("Printer ECO80BT belum dipasangkan")
        return try {
            val socket = adapter.getRemoteDevice(address).createRfcommSocketToServiceRecord(SPP)
            socket.connect()
            BluetoothPrinterTransport(socket)
        } catch (e: SecurityException) {
            throw IOException("Izin bluetooth belum diberikan", e)
        }
    }

    /** Paired device addresses, ECO80BT first; empty when Bluetooth/permission is unavailable. */
    fun pairedAddresses(): List<String> {
        if (!hasPermission()) return emptyList()
        return try {
            adapter?.bondedDevices
                ?.sortedByDescending { it.name?.contains("ECO80", ignoreCase = true) == true }
                ?.map { it.address }
                ?.toList()
                ?: emptyList()
        } catch (e: SecurityException) {
            emptyList()
        }
    }

    private companion object {
        /** Standard Serial Port Profile UUID, what ECO80BT exposes. */
        val SPP: UUID = UUID.fromString("00001101-0000-1000-8000-00805F9B34FB")
    }
}
