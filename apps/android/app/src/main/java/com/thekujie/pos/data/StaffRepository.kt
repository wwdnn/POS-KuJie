package com.thekujie.pos.data

import com.thekujie.pos.domain.ActionEnvelope
import com.thekujie.pos.domain.LoginCredentials
import com.thekujie.pos.domain.OpeningSummary
import com.thekujie.pos.domain.SessionStatus
import com.thekujie.pos.domain.StaffRole
import java.util.UUID

interface StaffRemoteDataSource {
    fun login(credentials: LoginCredentials): StaffUser
    fun me(): StaffUser?
    fun currentSession(): OperationalSession?
    fun sendAction(action: ActionEnvelope): ActionResult
}

sealed interface ActionResult {
    data class Opened(val session: OperationalSession) : ActionResult
    data object AlreadyOpen : ActionResult
    data class Failed(val message: String) : ActionResult
}

class StubStaffRemoteDataSource : StaffRemoteDataSource {
    private var staff: StaffUser? = null
    private var session: OperationalSession? = null

    // TODO: POST /api/v1/staff/auth/login.
    override fun login(credentials: LoginCredentials): StaffUser {
        if (credentials.username != "kasir" || credentials.password != "kasir") {
            throw IllegalArgumentException("Nama pengguna atau kata sandi salah.")
        }
        return StaffUser("stub-kasir", credentials.username, "Kasir", StaffRole.KASIR.name).also { staff = it }
    }

    // TODO: GET /api/v1/staff/me.
    override fun me(): StaffUser? = staff

    // TODO: GET /api/v1/staff/operational-sessions/current.
    override fun currentSession(): OperationalSession? = session

    // TODO: POST /api/v1/staff/actions with ActionEnvelope serialization and idempotency.
    @Synchronized override fun sendAction(action: ActionEnvelope): ActionResult {
        if (action.type != "OPEN_SESSION") return ActionResult.Failed("Aksi belum tersedia.")
        if (session != null && session?.status != SessionStatus.DITUTUP.name) return ActionResult.AlreadyOpen
        val actor = staff ?: return ActionResult.Failed("Silakan masuk kembali.")
        val cash = action.payload["opening_cash"]?.toLongOrNull() ?: return ActionResult.Failed("Kas awal tidak valid.")
        session = OperationalSession(UUID.randomUUID().toString(), SessionStatus.AKTIF.name, cash,
            action.payload["previous_closing_cash"]?.toLongOrNull(), action.payload["reason"], actor.id, System.currentTimeMillis())
        return ActionResult.Opened(session!!)
    }
}

class StaffRepository(private val remote: StaffRemoteDataSource, private val database: PosDatabase) {
    fun login(credentials: LoginCredentials): StaffUser = remote.login(credentials).also { database.staffDao().upsert(it) }
    fun currentStaff(): StaffUser? = remote.me()
    fun currentSession(): OperationalSession? = remote.currentSession() ?: database.sessionDao().latest()
    fun openSession(summary: OpeningSummary): ActionResult {
        val payload = mutableMapOf("opening_cash" to summary.openingCash.toString())
        summary.previousClosingCash?.let { payload["previous_closing_cash"] = it.toString() }
        summary.reason?.let { payload["reason"] = it }
        val result = remote.sendAction(ActionEnvelope(UUID.randomUUID().toString(), "OPEN_SESSION", payload))
        if (result is ActionResult.Opened) database.sessionDao().upsert(result.session)
        return result
    }
}
