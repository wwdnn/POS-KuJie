package com.thekujie.pos.ui

/** Pure sizing rules for the image loader (JVM-testable). */
object ImageSizing {
    private const val MAX_CACHE = 8 * 1024 * 1024

    /** Largest power of two that keeps the decoded long side >= [target]. */
    fun sampleSize(width: Int, height: Int, target: Int): Int {
        if (width <= 0 || height <= 0 || target <= 0) return 1
        var sample = 1
        while (maxOf(width, height) / (sample * 2) >= target) sample *= 2
        return sample
    }

    /** Byte budget: 1/16 of the heap, at most 8 MB, at least 1 MB. */
    fun cacheBytes(maxHeap: Long): Int = (maxHeap / 16).coerceIn(1L * 1024 * 1024, MAX_CACHE.toLong()).toInt()
}
