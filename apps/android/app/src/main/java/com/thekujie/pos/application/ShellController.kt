package com.thekujie.pos.application

import com.thekujie.pos.domain.Destination
import com.thekujie.pos.domain.ShellState

class ShellController(
    private val auth: AuthRepository,
    private val sync: SyncRepository,
    start: Destination = Destination.POS,
    runner: (() -> Unit) -> Unit = { it() },
) : Controller<ShellState>(ShellState(destination = start), runner) {

    fun select(destination: Destination) = update { it.copy(destination = destination) }

    /** Header data. A network failure only flips the connection chip; it never signs the user out. */
    fun refresh() = background {
        val pending = runCatching { sync.pendingCount() }.getOrDefault(0)
        runCatching { auth.currentStaff() }.fold(
            { staff -> update { if (staff == null) it.copy(signedOut = true) else it.copy(staff = staff, online = true, pendingSync = pending) } },
            { update { it.copy(online = false, pendingSync = pending) } },
        )
    }

    fun logout() = background {
        runCatching { auth.logout() }
        update { it.copy(signedOut = true) }
    }
}
