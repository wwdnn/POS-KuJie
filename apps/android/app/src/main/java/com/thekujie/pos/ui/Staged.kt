package com.thekujie.pos.ui

import android.view.Choreographer

/** Runs [run] steps one per frame (via [post]); [cancel] drops the rest. Main thread only. */
class Staged(private val post: (() -> Unit) -> Unit = { r -> Choreographer.getInstance().postFrameCallback { r() } }) {
    private val queue = ArrayDeque<() -> Unit>()
    private var token = 0
    val pending get() = queue.size

    fun run(steps: List<() -> Unit>) { cancel(); queue.addAll(steps); next() }
    fun cancel() { token++; queue.clear() }

    private fun next() {
        if (queue.isEmpty()) return
        val t = token
        post { if (t == token) { queue.removeFirstOrNull()?.invoke(); if (t == token) next() } }
    }
}
