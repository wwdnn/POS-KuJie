package com.thekujie.pos.data.printer

import com.thekujie.pos.domain.TextRules
import com.thekujie.pos.domain.TicketBuilder
import java.io.ByteArrayOutputStream
import java.nio.charset.Charset

/**
 * Pure ESC/POS encoder for the 58mm ECO80BT: no Android imports, JVM-testable byte for byte.
 * Layout per line: alignment, weight, size, text bytes, LF. Ticket ends with 3 feeds and a
 * partial cut so the knife never lands on text.
 */
class EscPosEncoder(
    private val charset: Charset = Charsets.UTF_8,
) {
    data class Style(val center: Boolean = false, val bold: Boolean = false, val big: Boolean = false)

    /** [images] resolves an image marker line ([TicketBuilder.LOGO], `[QR:url]`) to a raster; null drops the line, the ticket still prints. */
    fun encode(lines: List<String>, styles: Map<Int, Style> = emptyMap(), images: (String) -> Raster? = { null }): ByteArray {
        styles.keys.forEach { require(it in lines.indices) { "style untuk baris $it di luar tiket" } }
        val out = ByteArrayOutputStream()
        out.write(INIT)
        var center = false
        var bold = false
        var big = false
        lines.forEachIndexed { i, line ->
            if (TicketBuilder.isImageMarker(line)) {
                images(line)?.let { r ->
                    if (!center) { out.write(ALIGN); out.write(1); center = true }
                    out.write(r.toEscPos())
                }
                return@forEachIndexed
            }
            val s = styles[i] ?: Style()
            if (s.center != center) { out.write(ALIGN); out.write(if (s.center) 1 else 0); center = s.center }
            if (s.bold != bold) { out.write(EMPHASIS); out.write(if (s.bold) 1 else 0); bold = s.bold }
            if (s.big != big) { out.write(SIZE); out.write(if (s.big) 0x11 else 0x00); big = s.big }
            // A user-typed label must never inject ESC/GS/LF commands: control characters are dropped before encoding.
            out.write(TextRules.stripControl(line).toByteArray(charset))
            out.write(LF)
        }
        out.write(LF); out.write(LF); out.write(LF)
        out.write(CUT)
        return out.toByteArray()
    }

    /**
     * Kitchen/queue ticket: the "ANTREAN n" line is the scannable headline (centered, big, bold),
     * a "*** CETAK ULANG ***" marker is centered and bold, the item lines stay plain left-aligned.
     */
    fun encodeTicket(lines: List<String>, images: (String) -> Raster? = { null }): ByteArray = encode(lines, ticketStyles(lines), images)

    fun ticketStyles(lines: List<String>): Map<Int, Style> = buildMap {
        lines.forEachIndexed { i, line ->
            when {
                line.startsWith("ANTREAN ") -> put(i, Style(center = true, bold = true, big = true))
                line.contains("CETAK ULANG") -> put(i, Style(center = true, bold = true))
                i > 0 && lines[i - 1].startsWith("[QR:") -> put(i, Style(center = true, bold = true))
            }
        }
    }

    // ponytail: single-line styles only; wrap >width and CP858 codepage table when receipts need them.
    private companion object {
        val INIT = byteArrayOf(0x1B, '@'.code.toByte())            // ESC @ : reset printer
        val ALIGN = byteArrayOf(0x1B, 'a'.code.toByte())           // ESC a n : 0 left, 1 center
        val EMPHASIS = byteArrayOf(0x1B, 'E'.code.toByte())        // ESC E n : bold on/off
        val SIZE = byteArrayOf(0x1D, '!'.code.toByte())            // GS ! n : 0x11 double w+h
        val CUT = byteArrayOf(0x1D, 'V'.code.toByte(), 'B'.code.toByte(), 0x00) // GS V B 0 : partial cut
        const val LF = 0x0A
    }
}
