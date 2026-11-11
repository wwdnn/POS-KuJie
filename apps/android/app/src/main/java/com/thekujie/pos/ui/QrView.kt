package com.thekujie.pos.ui

import android.content.Context
import android.graphics.Canvas
import android.graphics.Paint
import android.view.View
import com.thekujie.pos.domain.QrCode

/** Draws a QR matrix as vector squares with the 4-module quiet zone: sharp at any size, no bitmap to decode or keep. */
class QrView(context: Context, private val matrix: QrCode.Matrix) : View(context) {
    private val dark = Paint().apply { color = 0xFF000000.toInt(); style = Paint.Style.FILL }
    private val light = Paint().apply { color = 0xFFFFFFFF.toInt(); style = Paint.Style.FILL }

    init { importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_YES }

    override fun onDraw(canvas: Canvas) {
        val cells = matrix.size + 8
        val unit = minOf(width, height).toFloat() / cells
        canvas.drawRect(0f, 0f, width.toFloat(), height.toFloat(), light)
        for (y in 0 until matrix.size) for (x in 0 until matrix.size) {
            if (matrix[x, y]) canvas.drawRect((x + 4) * unit, (y + 4) * unit, (x + 5) * unit, (y + 5) * unit, dark)
        }
    }
}
