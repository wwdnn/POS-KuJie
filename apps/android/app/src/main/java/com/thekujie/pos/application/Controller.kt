package com.thekujie.pos.application

/**
 * Owns one immutable screen state. Work runs on [runner] (a single background thread in the app,
 * inline in tests); the view subscribes through [onState] and only renders.
 */
abstract class Controller<S : Any>(initial: S, private val runner: (() -> Unit) -> Unit = { it() }) {
    @Volatile var state: S = initial
        private set
    @Volatile var onState: (S) -> Unit = {}

    protected fun set(next: S) { state = next; onState(next) }

    @Synchronized protected fun update(change: (S) -> S) = set(change(state))

    /** Atomically claim the busy slot; false means an identical request is already running. */
    @Synchronized protected fun claim(isBusy: (S) -> Boolean, markBusy: (S) -> S): Boolean {
        if (isBusy(state)) return false
        set(markBusy(state)); return true
    }

    protected fun background(block: () -> Unit) = runner(block)

    protected fun message(error: Throwable, fallback: String) = error.message?.takeIf { it.isNotBlank() } ?: fallback
}

fun interface IdGenerator { fun next(): String }
