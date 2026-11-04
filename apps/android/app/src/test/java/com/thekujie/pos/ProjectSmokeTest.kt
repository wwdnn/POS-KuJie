package com.thekujie.pos

import kotlin.test.Test
import kotlin.test.assertEquals

class ProjectSmokeTest {
    @Test
    fun projectNameIsStable() {
        assertEquals("The Kujie POS", PosTitle.text)
    }
}
