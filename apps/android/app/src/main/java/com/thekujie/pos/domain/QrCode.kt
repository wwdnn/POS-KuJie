package com.thekujie.pos.domain

/**
 * Small QR Code encoder (ISO/IEC 18004): byte mode (UTF-8), error correction M, versions 1..40, best of 8 masks.
 * Pure, no dependency; checked against an independent encoder in QrCodeTest.
 * ponytail: byte mode + ECC M only (a table URL is short ASCII); add other modes/levels when a second use appears.
 */
object QrCode {
    class Matrix(val size: Int, private val dark: BooleanArray) {
        operator fun get(x: Int, y: Int) = x in 0 until size && y in 0 until size && dark[y * size + x]

        /** Side in pixels once drawn with [scale] px per module and [quiet] modules of white border. */
        fun side(scale: Int, quiet: Int = 4) = (size + 2 * quiet) * scale

        /** ARGB pixels, row-major, [side] x [side]. */
        fun pixels(scale: Int, quiet: Int = 4, on: Int = 0xFF000000.toInt(), off: Int = 0xFFFFFFFF.toInt()): IntArray {
            val side = side(scale, quiet)
            return IntArray(side * side) { i -> if (get((i % side) / scale - quiet, (i / side) / scale - quiet)) on else off }
        }

        fun rows(): String = (0 until size).joinToString("\n") { y -> (0 until size).joinToString("") { x -> if (get(x, y)) "1" else "0" } }
    }

    private val ECC_PER_BLOCK = intArrayOf(-1, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26, 30, 22, 22, 24, 24, 28, 28, 26, 26, 26, 26, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28)
    private val BLOCKS = intArrayOf(-1, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5, 5, 8, 9, 9, 10, 10, 11, 13, 14, 16, 17, 17, 18, 20, 21, 23, 25, 26, 28, 29, 31, 33, 35, 37, 38, 40, 43, 45, 47, 49)

    private fun rawModules(v: Int): Int {
        var r = (16 * v + 128) * v + 64
        if (v >= 2) { val n = v / 7 + 2; r -= (25 * n - 10) * n - 55; if (v >= 7) r -= 36 }
        return r
    }

    private fun dataCodewords(v: Int) = rawModules(v) / 8 - ECC_PER_BLOCK[v] * BLOCKS[v]

    /** Largest UTF-8 payload one symbol holds. */
    val MAX_BYTES: Int = dataCodewords(40) - 3

    /** [mask] -1 picks the lowest-penalty mask; 0..7 forces one (tests). Throws IllegalArgumentException when [text] is too long. */
    fun encode(text: String, mask: Int = -1): Matrix {
        val bytes = text.toByteArray(Charsets.UTF_8)
        val version = (1..40).firstOrNull { 4 + (if (it <= 9) 8 else 16) + bytes.size * 8 <= dataCodewords(it) * 8 }
            ?: throw IllegalArgumentException("Teks terlalu panjang untuk QR.")
        val bits = ArrayList<Boolean>()
        fun put(value: Int, n: Int) { for (i in n - 1 downTo 0) bits += ((value ushr i) and 1) == 1 }
        put(4, 4); put(bytes.size, if (version <= 9) 8 else 16); bytes.forEach { put(it.toInt() and 0xFF, 8) }
        val cap = dataCodewords(version) * 8
        put(0, minOf(4, cap - bits.size)); while (bits.size % 8 != 0) bits += false
        var pad = 0xEC
        while (bits.size < cap) { put(pad, 8); pad = pad xor (0xEC xor 0x11) }
        val data = ByteArray(bits.size / 8) { i -> var b = 0; for (j in 0..7) b = (b shl 1) or (if (bits[i * 8 + j]) 1 else 0); b.toByte() }
        return Builder(version).build(interleave(data, version), mask)
    }

    private fun interleave(data: ByteArray, v: Int): ByteArray {
        val blocks = BLOCKS[v]; val eccLen = ECC_PER_BLOCK[v]; val raw = rawModules(v) / 8
        val shortBlocks = blocks - raw % blocks; val shortLen = raw / blocks
        val divisor = divisor(eccLen)
        val parts = ArrayList<ByteArray>(); val eccs = ArrayList<ByteArray>()
        var k = 0
        for (i in 0 until blocks) {
            val len = shortLen - eccLen + (if (i < shortBlocks) 0 else 1)
            val block = data.copyOfRange(k, k + len); k += len
            parts += block; eccs += remainder(block, divisor)
        }
        val out = ByteArray(raw); var n = 0
        for (i in 0 until shortLen - eccLen + 1) for (j in 0 until blocks) if (i != shortLen - eccLen || j >= shortBlocks) out[n++] = parts[j][i]
        for (i in 0 until eccLen) for (j in 0 until blocks) out[n++] = eccs[j][i]
        return out
    }

    private fun mul(x: Int, y: Int): Int {
        var z = 0
        for (i in 7 downTo 0) { z = (z shl 1) xor ((z ushr 7) * 0x11D); z = z xor (((y ushr i) and 1) * x) }
        return z
    }

    private fun divisor(degree: Int): IntArray {
        val r = IntArray(degree); r[degree - 1] = 1
        var root = 1
        repeat(degree) {
            for (j in r.indices) { r[j] = mul(r[j], root); if (j + 1 < r.size) r[j] = r[j] xor r[j + 1] }
            root = mul(root, 2)
        }
        return r
    }

    private fun remainder(data: ByteArray, div: IntArray): ByteArray {
        val r = IntArray(div.size)
        for (b in data) {
            val f = (b.toInt() and 0xFF) xor r[0]
            for (i in 0 until r.size - 1) r[i] = r[i + 1]
            r[r.size - 1] = 0
            for (i in r.indices) r[i] = r[i] xor mul(div[i], f)
        }
        return ByteArray(r.size) { r[it].toByte() }
    }

    private class Builder(val version: Int) {
        val size = version * 4 + 17
        val m = BooleanArray(size * size)
        val fn = BooleanArray(size * size)

        fun set(x: Int, y: Int, v: Boolean) { m[y * size + x] = v; fn[y * size + x] = true }
        fun bit(v: Int, i: Int) = ((v ushr i) and 1) == 1

        fun build(codewords: ByteArray, forced: Int): Matrix {
            for (i in 0 until size) { set(6, i, i % 2 == 0); set(i, 6, i % 2 == 0) }
            finder(3, 3); finder(size - 4, 3); finder(3, size - 4)
            val pos = alignment()
            for (i in pos.indices) for (j in pos.indices) {
                if ((i == 0 && j == 0) || (i == 0 && j == pos.size - 1) || (i == pos.size - 1 && j == 0)) continue
                for (dy in -2..2) for (dx in -2..2) set(pos[i] + dx, pos[j] + dy, maxOf(Math.abs(dx), Math.abs(dy)) != 1)
            }
            formatBits(0); versionBits()
            place(codewords)
            var best = forced; var low = Int.MAX_VALUE
            if (forced !in 0..7) for (k in 0..7) {
                applyMask(k); formatBits(k)
                val p = penalty()
                if (p < low) { best = k; low = p }
                applyMask(k)
            }
            applyMask(best); formatBits(best)
            return Matrix(size, m.copyOf())
        }

        fun finder(x: Int, y: Int) {
            for (dy in -4..4) for (dx in -4..4) {
                val d = maxOf(Math.abs(dx), Math.abs(dy)); val xx = x + dx; val yy = y + dy
                if (xx in 0 until size && yy in 0 until size) set(xx, yy, d != 2 && d != 4)
            }
        }

        fun alignment(): IntArray {
            if (version == 1) return IntArray(0)
            val n = version / 7 + 2
            val step = if (version == 32) 26 else (version * 4 + n * 2 + 1) / (n * 2 - 2) * 2
            val r = IntArray(n); r[0] = 6
            var p = size - 7
            for (i in n - 1 downTo 1) { r[i] = p; p -= step }
            return r
        }

        fun formatBits(mask: Int) {
            var rem = mask // ECC M indicator is 00
            repeat(10) { rem = (rem shl 1) xor ((rem ushr 9) * 0x537) }
            val bits = ((mask shl 10) or rem) xor 0x5412
            for (i in 0..5) set(8, i, bit(bits, i))
            set(8, 7, bit(bits, 6)); set(8, 8, bit(bits, 7)); set(7, 8, bit(bits, 8))
            for (i in 9..14) set(14 - i, 8, bit(bits, i))
            for (i in 0..7) set(size - 1 - i, 8, bit(bits, i))
            for (i in 8..14) set(8, size - 15 + i, bit(bits, i))
            set(8, size - 8, true)
        }

        fun versionBits() {
            if (version < 7) return
            var rem = version
            repeat(12) { rem = (rem shl 1) xor ((rem ushr 11) * 0x1F25) }
            val bits = (version shl 12) or rem
            for (i in 0..17) { val b = bit(bits, i); val a = size - 11 + i % 3; val c = i / 3; set(a, c, b); set(c, a, b) }
        }

        fun place(cw: ByteArray) {
            var i = 0
            var right = size - 1
            while (right >= 1) {
                if (right == 6) right = 5
                for (vert in 0 until size) for (j in 0..1) {
                    val x = right - j
                    val y = if (((right + 1) and 2) == 0) size - 1 - vert else vert
                    if (!fn[y * size + x] && i < cw.size * 8) { m[y * size + x] = bit(cw[i ushr 3].toInt(), 7 - (i and 7)); i++ }
                }
                right -= 2
            }
        }

        fun applyMask(k: Int) {
            for (y in 0 until size) for (x in 0 until size) {
                val inv = when (k) {
                    0 -> (x + y) % 2 == 0; 1 -> y % 2 == 0; 2 -> x % 3 == 0; 3 -> (x + y) % 3 == 0
                    4 -> (x / 3 + y / 2) % 2 == 0; 5 -> x * y % 2 + x * y % 3 == 0
                    6 -> (x * y % 2 + x * y % 3) % 2 == 0; else -> ((x + y) % 2 + x * y % 3) % 2 == 0
                }
                if (!fn[y * size + x] && inv) m[y * size + x] = !m[y * size + x]
            }
        }

        fun penalty(): Int {
            var r = 0
            for (pass in 0..1) for (a in 0 until size) {
                var color = false; var run = 0; val h = IntArray(7)
                for (b in 0 until size) {
                    val c = if (pass == 0) m[a * size + b] else m[b * size + a]
                    if (c == color) { run++; if (run == 5) r += 3 else if (run > 5) r++ }
                    else { history(run, h); if (!color) r += patterns(h) * 3; color = c; run = 1 }
                }
                if (color) { history(run, h); run = 0 }
                run += size; history(run, h); r += patterns(h) * 3
            }
            for (y in 0 until size - 1) for (x in 0 until size - 1) {
                val c = m[y * size + x]
                if (c == m[y * size + x + 1] && c == m[(y + 1) * size + x] && c == m[(y + 1) * size + x + 1]) r += 3
            }
            val dark = m.count { it }; val total = size * size
            return r + ((Math.abs(dark * 20 - total * 10) + total - 1) / total - 1) * 10
        }

        fun history(run: Int, h: IntArray) {
            var len = run
            if (h[0] == 0) len += size
            for (i in 5 downTo 0) h[i + 1] = h[i]
            h[0] = len
        }

        fun patterns(h: IntArray): Int {
            val n = h[1]
            val core = n > 0 && h[2] == n && h[3] == n * 3 && h[4] == n && h[5] == n
            return (if (core && h[0] >= n * 4 && h[6] >= n) 1 else 0) + (if (core && h[6] >= n * 4 && h[0] >= n) 1 else 0)
        }
    }
}
