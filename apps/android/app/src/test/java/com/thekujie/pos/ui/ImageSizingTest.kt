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
    @Test fun cardHeightIsFourThreeWhenRoomAndTwoRowsWhenNot() {
        // roomy: 150dp-wide card -> 4:3 media (106dp) + padding + text block, capped by two-row fit
        assertEquals(152, ImageSizing.cardHeightDp(150f, 400f, 8))
        // 411dp window: area 210dp -> two full rows win
        assertEquals(101, ImageSizing.cardHeightDp(150f, 210f, 8))
        // media never exceeds the mockup 168dp cap
        assertEquals(168 + ImageSizing.CHROME_DP + ImageSizing.TEXT_DP, ImageSizing.cardHeightDp(400f, 2000f, 8))
    }
}
