package com.thekujie.pos.ui

import kotlin.test.Test
import kotlin.test.assertEquals

class ImageSizingTest {
    @Test fun sampleSizeKeepsAtLeastTarget() {
        assertEquals(1, ImageSizing.sampleSize(300, 200, 160))
        assertEquals(4, ImageSizing.sampleSize(4000, 3000, 800))
        assertEquals(8, ImageSizing.sampleSize(4000, 3000, 500))
        assertEquals(1, ImageSizing.sampleSize(0, 0, 100))
    }
    @Test fun cacheBytesClamped() {
        assertEquals(20 * 1024 * 1024, ImageSizing.cacheBytes(512L * 1024 * 1024))
        assertEquals(16 * 1024 * 1024 / 8, ImageSizing.cacheBytes(16L * 1024 * 1024))
        assertEquals(1024 * 1024, ImageSizing.cacheBytes(4L * 1024 * 1024))
    }
    @Test fun bucketSeparatesSizes() {
        assertEquals(64, ImageSizing.bucket(44))
        assertEquals(512, ImageSizing.bucket(366))
        assertEquals(128, ImageSizing.bucket(128))
    }
}
