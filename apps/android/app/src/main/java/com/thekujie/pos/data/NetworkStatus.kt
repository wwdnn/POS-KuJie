package com.thekujie.pos.data

/**
 * Last known reachability of the server, fed by the requests the app already makes (no extra polling).
 * A network failure flips it off; any HTTP answer, even an error status, flips it back on.
 */
object NetworkStatus {
    @Volatile var online: Boolean = true
        private set
    @Volatile var onChange: (Boolean) -> Unit = {}

    fun report(reachable: Boolean) {
        if (online == reachable) return
        online = reachable
        onChange(reachable)
    }
}
