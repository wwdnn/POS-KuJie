package com.thekujie.pos.domain

import org.junit.Assert.assertEquals
import org.junit.Test

class QrSheetTest {
    @Test fun pagesAndSlotsFillRowByRow() {
        assertEquals(0, QrSheet.pageCount(0)); assertEquals(1, QrSheet.pageCount(6)); assertEquals(2, QrSheet.pageCount(7))
        assertEquals(QrSheet.Slot(0, 0, 0), QrSheet.slot(0)); assertEquals(QrSheet.Slot(0, 1, 0), QrSheet.slot(1))
        assertEquals(QrSheet.Slot(0, 1, 2), QrSheet.slot(5)); assertEquals(QrSheet.Slot(1, 0, 0), QrSheet.slot(6))
    }
}
