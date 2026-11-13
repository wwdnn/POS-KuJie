package com.thekujie.pos.ui

/** Pure sizing rules for the image loader (JVM-testable). */
object ImageSizing {
    private const val MAX_CACHE = 16 * 1024 * 1024

    /** Largest power of two that keeps the decoded long side >= [target]. */
    fun sampleSize(width: Int, height: Int, target: Int): Int {
        if (width <= 0 || height <= 0 || target <= 0) return 1
        var sample = 1
        while (maxOf(width, height) / (sample * 2) >= target) sample *= 2
        return sample
    }

    /** Cache bucket: target rounded up to a power of two, so a 44dp thumb and a 366px tile never share one bitmap. */
    fun bucket(target: Int): Int { var b = 64; while (b < target) b *= 2; return b }

    /** Byte budget: 1/8 of the heap, at most 16 MB, at least 1 MB. */
    fun cacheBytes(maxHeap: Long): Int = (maxHeap / 8).coerceIn(1L * 1024 * 1024, MAX_CACHE.toLong()).toInt()

    /** Photo-first card: 4:3 media (max 168dp) + [CHROME_DP] padding + [TEXT_DP] name/price block below the photo; shrinks so two rows always fit [areaDp]. */
    fun cardHeightDp(cardWidthDp: Float, areaDp: Float, gapDp: Int): Int {
        val media = minOf((cardWidthDp - 8f) * 3f / 4f, 168f)
        val natural = media + CHROME_DP + TEXT_DP
        return minOf(natural, (areaDp - gapDp) / 2f).toInt()
    }
    /** Money text size: [base] when [need] fits [avail], else shrunk to fit, never below 60% of [base]. */
    fun fitSize(base: Float, avail: Float, need: Float): Float =
        if (avail <= 0f || need <= avail) base else maxOf(base * 0.6f, base * avail / need * 0.98f)
    const val CHROME_DP = 8
    const val TEXT_DP = 38
}
