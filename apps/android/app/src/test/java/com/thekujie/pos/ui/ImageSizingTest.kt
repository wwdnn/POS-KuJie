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
    @Test fun photoUrlMatchesByMenuIdOnly() {
        val items = listOf(com.thekujie.pos.domain.MenuEntry("m1", "Kopi", 1, imageUrl = "/media/m1"), com.thekujie.pos.domain.MenuEntry("m2", "Teh", 1))
        assertEquals("/media/m1", ImageSizing.photoUrl(items, "m1"))
        assertEquals("", ImageSizing.photoUrl(items, "m2"))   // no photo
        assertEquals("", ImageSizing.photoUrl(items, "gone")) // deleted menu
        assertEquals("", ImageSizing.photoUrl(items, ""))     // no id and no name: nothing
        assertEquals("/media/m1", ImageSizing.photoUrl(items, "", "Kopi"))   // sync lines have no id: unique name matches
        assertEquals("", ImageSizing.photoUrl(items + items, "", "Kopi"))    // ambiguous name: no guess
        assertEquals("", ImageSizing.photoUrl(items, "", "Es Kopi"))
    }
    @Test fun focusInsetRules() {
        assertEquals(18 * 2, ImageSizing.labelReachPx(2f)); assertEquals(20, ImageSizing.airBelowPx(2f))   // label line stays above a focused field
        assertEquals(90, ImageSizing.photoBoxDp(200f))       // short screen floor
        assertEquals(143, ImageSizing.photoBoxDp(411f))      // ~35% of a 411dp phone
        assertEquals(150, ImageSizing.photoBoxDp(1000f))     // cap
    }
    @Test fun focusScrollRules() {
        // viewport 250, label at 400, field bottom 520, gap 16, air 24: label gap above and air below both hold.
        assertEquals(384, ImageSizing.focusScroll(0, 400, 520, 250, 900, 16, 24))
        assertEquals(384, ImageSizing.focusScroll(384, 400, 520, 250, 900, 16, 24))
        assertEquals(300, ImageSizing.focusScroll(300, 400, 520, 250, 900, 16, 24))    // already satisfied: stay put
        assertEquals(0, ImageSizing.focusScroll(500, 10, 100, 250, 900, 16, 24))       // clamp low
        assertEquals(900, ImageSizing.focusScroll(0, 1500, 1600, 250, 900, 16, 24))    // clamp high
        assertEquals(350 - 100, ImageSizing.focusScroll(0, 100, 350, 100, 900, 16, 24))   // label+field taller than viewport: field wins
        assertEquals(100 - 6, ImageSizing.focusScroll(0, 100, 340, 252, 900, 21, 31))   // margins do not fit: 6px slack each side
    }
    @Test fun fitLinesRules() {
        assertEquals(3, ImageSizing.fitLines(3, Int.MAX_VALUE, 500, 40).coerceAtMost(3))   // roomy: at least the declared 3 allowed
        assertEquals(2, ImageSizing.fitLines(3, 3, 100, 40))    // squeezed: 2 rows fit
        assertEquals(1, ImageSizing.fitLines(3, 3, 10, 40))     // never below 1
    }
    @Test fun scrollHintRules() {
        assertEquals(0f, ImageSizing.scrollHint(500, 600, 0, 48), 0f)   // fits: no hint
        assertEquals(1f, ImageSizing.scrollHint(900, 600, 0, 48), 0f)   // much below: full
        assertEquals(0.5f, ImageSizing.scrollHint(648, 600, 24, 48), 0.001f)
        assertEquals(0f, ImageSizing.scrollHint(900, 600, 300, 48), 0f) // at bottom: gone
    }
    @Test fun snapPortEndsBetweenRows() {
        assertEquals(600, ImageSizing.snapPort(600, 500, listOf(100, 300), 50))        // fits: untouched
        assertEquals(560, ImageSizing.snapPort(600, 900, listOf(200, 560, 640), 50))   // cut moves up to the last whole row
        assertEquals(600, ImageSizing.snapPort(600, 900, listOf(20, 640), 50))         // nothing usable: keep
    }
    @Test fun denseModeRules() {
        assertEquals(false, ImageSizing.dense(1.0f, 411f))      // phone landscape, one row: 107dp left >= 72
        assertEquals(true, ImageSizing.dense(1.3f, 411f))       // large font alone forces one column
        assertEquals(true, ImageSizing.dense(1.0f, 411f, 2))    // two rows need 144dp > 107
        assertEquals(false, ImageSizing.dense(1.0f, 800f, 3))   // tablet: roomy
        assertEquals(true, ImageSizing.dense(1.0f, 300f))       // tiny screen: 300-304 < 72
    }
    @Test fun headerNeverHalfCut() {
        assertEquals(120, ImageSizing.headerHeight(400, 120, 90, 150))   // room: natural
        assertEquals(90, ImageSizing.headerHeight(245, 120, 90, 150))    // one line keeps the body
        assertEquals(0, ImageSizing.headerHeight(200, 120, 90, 150))     // hidden, not cut
        assertEquals(60, ImageSizing.headerHeight(215, 60, 90, 150))     // natural already under one line
    }
    @Test fun minBodyScalesWithFont() {
        assertEquals(((17f + 55f) * 1f + 14f + 12f).times(2.625f).toInt(), ImageSizing.minBodyPx(2.625f, 1f))
        assert(ImageSizing.minBodyPx(2.625f, 1.3f) > ImageSizing.minBodyPx(2.625f, 1f))
    }
}
