package com.thekujie.pos.data

/**
 * Last known reachability of the server, fed by the requests the app already makes (no extra polling).
 * A network failure flips it off; any HTTP answer, even an error status, flips it back on.
 */
object NetworkStatus {
    @Volatile var online: Boolean = true
        private set
    @Volatile var onChange: (Boolean) -> Unit = {}

    /** Failures in a row; two flip offline so one dropped request does not flash the banner. */
    @Volatile private var failures = 0
    const val FAILURES_TO_OFFLINE = 2

    @Synchronized fun report(reachable: Boolean) {
        failures = if (reachable) 0 else failures + 1
        val next = reachable || failures < FAILURES_TO_OFFLINE
        if (online == next) return
        online = next
        onChange(next)
    }
}
