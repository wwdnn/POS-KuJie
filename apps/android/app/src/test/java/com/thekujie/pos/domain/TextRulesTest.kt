package com.thekujie.pos.domain

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class TextRulesTest {
    private val nbsp = "\u00A0"
    private val nel = "\u0085"
    private val emoji = String(Character.toChars(0x1F600))

    @Test fun trimMatchesGoTrimSpace() {
        assertEquals("a b", TextRules.trim(" \t\n$nbsp$nel\u3000\u2003a b\u2028$nbsp "))
        assertEquals("", TextRules.trim("$nbsp$nbsp$nel"))
        assertEquals("\u200Bx", TextRules.trim("\u200Bx")) // zero-width space is not a space in Go either
    }

    @Test fun nbspOnlyLabelRejected() {
        assertNull(PosRules.customerLabel(nbsp + nbsp))
        assertNull(PosRules.customerLabel(nel))
        assertEquals("A1", PosRules.customerLabel("$nbsp A1 $nel"))
    }

    @Test fun labelLengthCountsCodePoints() {
        assertEquals(emoji.repeat(60), PosRules.customerLabel(emoji.repeat(60)))
        assertNull(PosRules.customerLabel(emoji.repeat(61)))
        assertEquals(emoji.repeat(60), TextRules.take(emoji.repeat(70), 60))
    }

    @Test fun takeAndChunkNeverSplitSurrogates() {
        assertEquals("a$emoji", TextRules.take("a" + emoji.repeat(5), 2))
        assertEquals(listOf("a$emoji", emoji + emoji, emoji), TextRules.chunk("a" + emoji.repeat(4), 2))
        assertEquals(listOf("ab", "c"), TextRules.chunk("abc", 2))
        assertEquals(emptyList(), TextRules.chunk("", 2))
    }

    @Test fun clipKeepsPairs() {
        assertNull(TextRules.clip("abc", 0, 3, 3))
        assertEquals("ab", TextRules.clip("abc", 0, 3, 2).toString())
        assertEquals(emoji, TextRules.clip(emoji + emoji, 0, 4, 1).toString())
        assertEquals("", TextRules.clip("abc", 0, 3, 0).toString())
    }

    @Test fun stripControlRemovesPrinterCommands() {
        assertEquals("Budi@!V", TextRules.stripControl("Bu\u001Bdi@\n\r\t\u001D!\u0000V\u0085\u2028"))
        assertEquals("ok $emoji", TextRules.stripControl("ok $emoji"))
    }
}
