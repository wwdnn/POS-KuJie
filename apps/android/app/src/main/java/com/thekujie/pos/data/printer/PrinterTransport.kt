package com.thekujie.pos.data.printer

import java.io.IOException

/**
 * One ESC/POS link to the printer. Interface so JVM tests substitute a fake; the real one is a
 * Bluetooth RFCOMM/SPP socket in [BluetoothPrinterTransport].
 */
interface PrinterTransport : AutoCloseable {
    /** @throws IOException on any link failure */
    fun write(bytes: ByteArray)

    /** @throws IOException if buffered bytes did not reach the printer */
    fun flush()
}

/** Opens a link; failing to connect is a FAILED attempt (nothing was written yet). */
fun interface PrinterTransportFactory {
    /** @throws IOException when the printer is unreachable, unpaired, or permission is missing */
    fun open(address: String): PrinterTransport
}

/** Outcome of one attempt; the split drives the whole retry policy. */
sealed interface AttemptResult {
    /** All bytes written, flushed, and the socket closed without error. */
    data object Success : AttemptResult

    /** Failed BEFORE any byte was written (connect/permission). Safe to auto-retry. */
    data class Failed(val error: String) : AttemptResult

    /** Failed during/after write: paper state unknown, NEVER auto-retry. */
    data class Unknown(val error: String) : AttemptResult
}
