package com.thekujie.pos.data.printer

import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue

class EscPosEncoderTest {
    private val enc = EscPosEncoder()

    private fun bytes(vararg i: Int) = i.map { it.toByte() }.toByteArray()

    @Test fun headerResetsAndEndsWithFeedAndCut() {
        val out = enc.encode(listOf("tes"))
        // ESC @ reset first
        assertContentEquals(bytes(0x1B, '@'.code), out.copyOfRange(0, 2))
        // text + LF
        val text = "tes".toByteArray()
        assertContentEquals(text, out.copyOfRange(2, 2 + text.size))
        assertEquals(0x0A, out[2 + text.size].toInt() and 0xFF)
        // tail: LF LF LF + GS V B 0 (partial cut)
        val tail = out.copyOfRange(out.size - 7, out.size)
        assertContentEquals(bytes(0x0A, 0x0A, 0x0A, 0x1D, 'V'.code, 'B'.code, 0x00), tail)
    }

    @Test fun centerAlignEmitsEscA1() {
        val out = enc.encode(listOf("x"), mapOf(0 to EscPosEncoder.Style(center = true)))
        assertTrue(out.containsAllBytes(bytes(0x1B, 'a'.code, 0x01)))
    }

    @Test fun boldEmitsEscE1AndOff() {
        val out = enc.encode(listOf("a", "b"), mapOf(0 to EscPosEncoder.Style(bold = true)))
        var i = 0
        var count = 0
        while (i < out.size - 2) {
            if (out[i] == 0x1B.toByte() && out[i + 1] == 'E'.code.toByte()) count++
            i++
        }
        assertEquals(2, count, "bold on + bold off must both be emitted")
    }

    @Test fun queueNumberLineIsCenteredBoldBig() {
        val lines = listOf("*** CETAK ULANG ***", "ANTREAN 12", "2x Es Kopi Susu")
        val styles = enc.ticketStyles(lines)
        assertEquals(EscPosEncoder.Style(center = true, bold = true), styles[0])
        assertEquals(EscPosEncoder.Style(center = true, bold = true, big = true), styles[1])
        assertEquals(null, styles[2])
        // big size command GS ! 0x11 present for the ANTREAN line
        val out = enc.encodeTicket(lines)
        assertTrue(out.containsAllBytes(bytes(0x1D, '!'.code, 0x11)))
    }

    @Test fun ticketBytesContainQueueAndReprintText() {
        val lines = listOf("*** CETAK ULANG ***", "ANTREAN 07", "== bar ==")
        val out = enc.encodeTicket(lines)
        val s = String(out, Charsets.UTF_8)
        assertTrue(s.contains("ANTREAN 07"))
        assertTrue(s.contains("CETAK ULANG"))
        assertTrue(s.contains("== bar =="))
    }

    @Test fun styleOutOfRangeRejected() {
        assertFailsWith<IllegalArgumentException> { enc.encode(listOf("a"), mapOf(5 to EscPosEncoder.Style())) }
    }

    @Test fun controlCharactersInTextNeverReachPrinter() {
        val out = enc.encode(listOf("a\u001B@b\u001DVc\nd"))
        // only the header ESC @ and the trailing GS V survive; user text is plain bytes
        assertContentEquals("a@bVcd".toByteArray(), out.copyOfRange(2, 2 + 6))
    }

    private fun ByteArray.containsAllBytes(needle: ByteArray): Boolean {
        var start = indexOf(needle[0])
        while (start >= 0) {
            if (start + needle.size <= size && copyOfRange(start, start + needle.size).contentEquals(needle)) return true
            start = drop(start + 1).toByteArray().indexOf(needle[0]).let { if (it < 0) -1 else it + start + 1 }
        }
        return false
    }
}
