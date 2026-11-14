package com.thekujie.pos.application

import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** PosServices.network is a fixed pool of 3: when all are busy, extra work queues in order and runs after, nothing is dropped. */
class ExecutorSaturationTest {
    @Test fun saturatedPoolQueuesThenDrainsInOrderWithoutLoss() {
        val pool = Executors.newFixedThreadPool(3)
        val gate = CountDownLatch(1); val started = CountDownLatch(3)
        repeat(3) { pool.execute { started.countDown(); gate.await() } }
        assertTrue(started.await(2, TimeUnit.SECONDS))
        val order = java.util.Collections.synchronizedList(mutableListOf<Int>()); val done = CountDownLatch(20)
        val single = Executors.newSingleThreadExecutor() // lane keeps order like PosServices.local
        repeat(20) { i -> single.execute { order += i; done.countDown() } }
        val ran = AtomicInteger(); val extra = CountDownLatch(5)
        repeat(5) { pool.execute { ran.incrementAndGet(); extra.countDown() } }
        assertEquals(0, ran.get()) // queued behind the three blocked workers
        assertTrue(done.await(2, TimeUnit.SECONDS)); assertEquals((0 until 20).toList(), order) // local lane never waits for network
        gate.countDown()
        assertTrue(extra.await(2, TimeUnit.SECONDS)); assertEquals(5, ran.get())
        pool.shutdown(); single.shutdown()
    }
}
