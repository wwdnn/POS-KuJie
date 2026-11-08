package com.thekujie.pos.application

import com.thekujie.pos.domain.Destination
import com.thekujie.pos.domain.Staff
import com.thekujie.pos.domain.StaffRole
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

private class Auth(var staff: Staff?, var fail: Boolean = false) : AuthRepository {
    var loggedOut = false
    override fun login(credentials: com.thekujie.pos.domain.LoginCredentials) = staff!!
    override fun currentStaff(): Staff? = if (fail) error("offline") else staff
    override fun logout() { loggedOut = true }
}

private class Sync(var pending: Int = 0) : SyncRepository {
    override fun pull() = 0
    override fun push() {}
    override fun pendingCount() = pending
}

class ShellControllerTest {
    private val cashier = Staff("u", "k", "Kasir", StaffRole.KASIR)

    @Test fun selectKeepsDestinationAndStartsAtRestoredOne() {
        val c = ShellController(Auth(cashier), Sync(), Destination.CASH)
        assertEquals(Destination.CASH, c.state.destination)
        c.select(Destination.QUEUE)
        assertEquals(Destination.QUEUE, c.state.destination)
    }

    @Test fun refreshFillsHeaderAndPending() {
        val c = ShellController(Auth(cashier), Sync(3)); c.refresh()
        assertEquals(cashier, c.state.staff); assertEquals(3, c.state.pendingSync); assertTrue(c.state.online)
    }

    @Test fun networkFailureGoesOfflineWithoutSignOut() {
        val c = ShellController(Auth(cashier, fail = true), Sync(1)); c.refresh()
        assertFalse(c.state.online); assertFalse(c.state.signedOut); assertEquals(1, c.state.pendingSync)
    }

    @Test fun rejectedTokenSignsOut() {
        val c = ShellController(Auth(null), Sync()); c.refresh()
        assertTrue(c.state.signedOut)
    }

    @Test fun otherRolesHaveNoAccessAndLogoutClearsSession() {
        val auth = Auth(Staff("u", "d", "Dapur", StaffRole.LAINNYA))
        val c = ShellController(auth, Sync()); c.refresh()
        assertFalse(c.state.hasAccess)
        c.logout()
        assertTrue(auth.loggedOut); assertTrue(c.state.signedOut)
    }
}
