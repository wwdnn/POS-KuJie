package com.thekujie.pos.ui

import kotlin.test.Test
import kotlin.test.assertEquals

class StagedTest {
    private val frames = ArrayDeque<() -> Unit>()
    private fun frame() = frames.removeFirst()()
    private val staged = Staged { frames.addLast(it) }

    @Test fun oneStepPerFrameInOrder() {
        val log = mutableListOf<Int>()
        staged.run(listOf({ log += 1 }, { log += 2 }, { log += 3 }))
        assertEquals(emptyList(), log)
        frame(); assertEquals(listOf(1), log)
        frame(); frame(); assertEquals(listOf(1, 2, 3), log)
        assertEquals(0, frames.size)
    }

    @Test fun cancelDropsRest() {
        val log = mutableListOf<Int>()
        staged.run(listOf({ log += 1 }, { log += 2 }))
        frame(); staged.cancel(); frame()
        assertEquals(listOf(1), log); assertEquals(0, staged.pending); assertEquals(0, frames.size)
    }

    @Test fun rerunReplacesAndRunsOnce() {
        val log = mutableListOf<Int>()
        staged.run(listOf({ log += 1 }, { log += 2 }))
        staged.run(listOf({ log += 9 }))
        while (frames.isNotEmpty()) frame()
        assertEquals(listOf(9), log)
    }

    @Test fun stepMayRerun() {
        val log = mutableListOf<Int>()
        staged.run(listOf({ log += 1; staged.run(listOf({ log += 5 }, { log += 6 })) }, { log += 2 }))
        while (frames.isNotEmpty()) frame()
        assertEquals(listOf(1, 5, 6), log)
    }
}
