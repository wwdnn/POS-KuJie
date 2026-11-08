package com.thekujie.pos.domain

/** Sidebar destinations, in display order. */
enum class Destination { POS, QUEUE, MENU, CASH, HISTORY, SETTINGS }

data class ShellState(
    val destination: Destination = Destination.POS,
    val staff: Staff? = null,
    val online: Boolean = true,
    val pendingSync: Int = 0,
    val signedOut: Boolean = false,
) {
    /** Role gate: only counter roles get the workspace; other accounts see a notice. */
    val hasAccess get() = staff?.let { SessionRules.canUseCounter(it.role) } ?: true
}
