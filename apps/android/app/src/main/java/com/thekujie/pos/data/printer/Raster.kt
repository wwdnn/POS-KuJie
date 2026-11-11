package com.thekujie.pos.data.printer

import com.thekujie.pos.domain.QrCode

/** 1-bit image for ESC/POS `GS v 0`: [bytesPerRow] bytes per row, MSB = leftmost dot, bit 1 = black. Pure, no Android. */
class Raster(val bytesPerRow: Int, val height: Int, val data: ByteArray) {
    val widthDots get() = bytesPerRow * 8

    /** `GS v 0 m xL xH yL yH` + data, normal density. */
    fun toEscPos(): ByteArray =
        byteArrayOf(0x1D, 'v'.code.toByte(), '0'.code.toByte(), 0, (bytesPerRow and 0xFF).toByte(), (bytesPerRow shr 8).toByte(), (height and 0xFF).toByte(), (height shr 8).toByte()) + data

    companion object {
        const val DOTS_58 = 384
        const val DOTS_80 = 576
        const val LOGO_MAX_HEIGHT = 160
        fun dots(paperMm: Int) = if (paperMm == 80) DOTS_80 else DOTS_58

        /**
         * [argb] (row-major, [w] x [h]) box-averaged down to fit [maxWidth] x [maxHeight] (never enlarged, aspect kept),
         * alpha composited on white, Floyd-Steinberg dithered. Width pads to a whole byte with white.
         */
        fun fromArgb(argb: IntArray, w: Int, h: Int, maxWidth: Int, maxHeight: Int): Raster {
            require(w > 0 && h > 0 && argb.size >= w * h && maxWidth >= 8 && maxHeight > 0)
            val scale = minOf(1.0, maxWidth.toDouble() / w, maxHeight.toDouble() / h)
            val tw = maxOf(1, (w * scale).toInt()); val th = maxOf(1, (h * scale).toInt())
            val gray = FloatArray(tw * th)
            for (y in 0 until th) {
                val y0 = y * h / th; val y1 = maxOf(y0 + 1, (y + 1) * h / th)
                for (x in 0 until tw) {
                    val x0 = x * w / tw; val x1 = maxOf(x0 + 1, (x + 1) * w / tw)
                    var sum = 0f; var n = 0
                    for (yy in y0 until y1) for (xx in x0 until x1) {
                        val p = argb[yy * w + xx]
                        val a = (p ushr 24) / 255f
                        val l = (0.299f * ((p shr 16) and 0xFF) + 0.587f * ((p shr 8) and 0xFF) + 0.114f * (p and 0xFF))
                        sum += l * a + 255f * (1 - a); n++
                    }
                    gray[y * tw + x] = sum / n
                }
            }
            val bpr = (tw + 7) / 8
            val out = ByteArray(bpr * th)
            for (y in 0 until th) for (x in 0 until tw) {
                val old = gray[y * tw + x]; val black = old < 128f
                val err = old - if (black) 0f else 255f
                if (x + 1 < tw) gray[y * tw + x + 1] += err * 7 / 16
                if (y + 1 < th) {
                    if (x > 0) gray[(y + 1) * tw + x - 1] += err * 3 / 16
                    gray[(y + 1) * tw + x] += err * 5 / 16
                    if (x + 1 < tw) gray[(y + 1) * tw + x + 1] += err / 16
                }
                if (black) out[y * bpr + x / 8] = (out[y * bpr + x / 8].toInt() or (0x80 shr (x % 8))).toByte()
            }
            return Raster(bpr, th, out)
        }

        /** Crisp QR: whole dots per module, 2-module quiet zone, as wide as fits [maxWidth]. */
        fun fromQr(matrix: QrCode.Matrix, maxWidth: Int, quiet: Int = 2): Raster {
            val modules = matrix.size + 2 * quiet
            val scale = maxOf(1, maxWidth / modules)
            val side = modules * scale
            val bpr = (side + 7) / 8
            val out = ByteArray(bpr * side)
            for (y in 0 until side) for (x in 0 until side) {
                if (matrix[x / scale - quiet, y / scale - quiet]) out[y * bpr + x / 8] = (out[y * bpr + x / 8].toInt() or (0x80 shr (x % 8))).toByte()
            }
            return Raster(bpr, side, out)
        }
    }
}
