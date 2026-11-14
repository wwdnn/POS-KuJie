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
        assertEquals(16 * 1024 * 1024, ImageSizing.cacheBytes(512L * 1024 * 1024))
        assertEquals(16 * 1024 * 1024 / 8, ImageSizing.cacheBytes(16L * 1024 * 1024))
        assertEquals(1024 * 1024, ImageSizing.cacheBytes(4L * 1024 * 1024))
    }
    @Test fun bucketSeparatesSizes() {
        assertEquals(64, ImageSizing.bucket(44))
        assertEquals(512, ImageSizing.bucket(366))
        assertEquals(128, ImageSizing.bucket(128))
    }
    @Test fun fitSizeShrinksLongMoneyButNotBelowSixtyPercent() {
        assertEquals(17f, ImageSizing.fitSize(17f, 100f, 90f), 0f)
        assertEquals(17f, ImageSizing.fitSize(17f, 0f, 500f), 0f)
        assertEquals(17f * 100f / 125f * 0.98f, ImageSizing.fitSize(17f, 100f, 125f), 0.001f)
        assertEquals(17f * 0.6f, ImageSizing.fitSize(17f, 10f, 500f), 0.001f)
    }
    @Test fun cardShrinksSoTwoRowsFitAndNeverExceedsNatural() {
        // roomy grid: natural 4:3 card = (156-12)*3/4 + 12 + 48
        assertEquals(168, ImageSizing.cardHeightDp(156f, 600f, 8))
        // 277dp grid: two rows of 134dp + gap fit
        val h = ImageSizing.cardHeightDp(156f, 277f, 8)
        assertEquals(134, h)
        assert(2 * h + 8 <= 277)
        assertEquals(h - 12 - ImageSizing.TEXT_DP, ImageSizing.mediaHeightDp(h).toInt())
        // never below 120dp
        assertEquals(120, ImageSizing.cardHeightDp(156f, 100f, 8))
    }
    @Test fun compactOnlyWhenKeyboardLeavesLittleGrid() {
        assertEquals(false, ImageSizing.compactGrid(213f))
        assertEquals(true, ImageSizing.compactGrid(60f))
    }
    @Test fun initialSkipsSymbolsAndBlank() {
        assertEquals("E", ImageSizing.initial("es kopi"))
        assertEquals("2", ImageSizing.initial("  2 porsi"))
        assertEquals("•", ImageSizing.initial(" "))
    }
}
