package com.thekujie.pos

import com.thekujie.pos.ui.PosTitle
import kotlin.test.Test
import kotlin.test.assertEquals

class ProjectSmokeTest {
    @Test
    fun projectNameIsStable() {
        assertEquals("The Kujie POS", PosTitle.text)
    }
}
