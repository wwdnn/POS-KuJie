package com.thekujie.pos.ui

import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.Typeface
import android.graphics.pdf.PdfDocument
import com.thekujie.pos.domain.QrCode
import com.thekujie.pos.domain.QrSheet
import java.io.OutputStream

/** A4 sheet(s), 2 x 3 tables per page: vector QR, table name, hint. Native [PdfDocument], no dependency. */
object TableQrPdf {
    private const val W = 595
    private const val H = 842
    private const val MARGIN = 36

    fun write(tables: List<Pair<String, QrCode.Matrix>>, out: OutputStream) {
        val doc = PdfDocument()
        val cellW = (W - 2 * MARGIN) / QrSheet.COLS
        val cellH = (H - 2 * MARGIN) / QrSheet.ROWS
        val qrSide = minOf(cellW, cellH) - 90
        val name = Paint(Paint.ANTI_ALIAS_FLAG).apply { textSize = 20f; typeface = Typeface.DEFAULT_BOLD; textAlign = Paint.Align.CENTER }
        val hint = Paint(Paint.ANTI_ALIAS_FLAG).apply { textSize = 10f; color = 0xFF555555.toInt(); textAlign = Paint.Align.CENTER }
        val ink = Paint().apply { color = 0xFF000000.toInt(); style = Paint.Style.FILL }
        var page: PdfDocument.Page? = null
        try {
            tables.forEachIndexed { i, (label, matrix) ->
                val slot = QrSheet.slot(i)
                if (slot.col == 0 && slot.row == 0) {
                    page?.let { doc.finishPage(it) }
                    page = doc.startPage(PdfDocument.PageInfo.Builder(W, H, slot.page + 1).create())
                }
                val c: Canvas = page!!.canvas
                val x = MARGIN + slot.col * cellW
                val y = MARGIN + slot.row * cellH
                val left = x + (cellW - qrSide) / 2f
                val top = y + 8f
                val quiet = 4
                val cell = qrSide / (matrix.size + 2f * quiet) // vector squares: sharp at any zoom, a few KB per code
                for (my in 0 until matrix.size) for (mx in 0 until matrix.size) if (matrix[mx, my]) {
                    val cx = left + (mx + quiet) * cell; val cy = top + (my + quiet) * cell
                    c.drawRect(cx, cy, cx + cell, cy + cell, ink)
                }
                c.drawText("MEJA " + label.take(24), x + cellW / 2f, y + qrSide + 38f, name)
                c.drawText("Pindai untuk memesan", x + cellW / 2f, y + qrSide + 56f, hint)
            }
            page?.let { doc.finishPage(it) }
            doc.writeTo(out)
        } finally { doc.close() }
    }
}
