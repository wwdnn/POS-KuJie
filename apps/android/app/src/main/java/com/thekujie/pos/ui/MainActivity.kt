package com.thekujie.pos.ui

import android.app.Activity
import android.content.Intent
import android.os.Bundle
import android.view.View
import android.widget.Button
import android.widget.TextView
import com.thekujie.pos.R
import com.thekujie.pos.application.IdGenerator
import com.thekujie.pos.application.MainController
import com.thekujie.pos.application.MainState
import com.thekujie.pos.application.PosCashController
import com.thekujie.pos.domain.SessionStatus
import android.widget.FrameLayout
import com.thekujie.pos.application.ShellController
import com.thekujie.pos.data.PosServices
import com.thekujie.pos.domain.Destination
import com.thekujie.pos.domain.ShellState
import com.thekujie.pos.domain.StaffRole
import com.thekujie.pos.domain.SessionRules
import android.text.Editable
import android.text.TextWatcher
import android.widget.EditText
import java.text.NumberFormat
import java.util.Locale
import java.util.UUID
import java.util.concurrent.Executors

/** One shell Activity: sidebar swaps the content panel, never stacks Activities. */
class MainActivity : Activity() {
    private val executor = Executors.newSingleThreadExecutor()
    private lateinit var controller: ShellController
    private lateinit var session: MainController
    private var pos: PosPanel? = null
    private var posController: PosCashController? = null
    private val rupiah = NumberFormat.getCurrencyInstance(Locale.forLanguageTag("id-ID"))

    private val nav = mapOf(
        Destination.POS to R.id.nav_pos, Destination.QUEUE to R.id.nav_queue, Destination.MENU to R.id.nav_menu,
        Destination.CASH to R.id.nav_cash, Destination.HISTORY to R.id.nav_history, Destination.SETTINGS to R.id.nav_settings,
    )

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)
        // Portrait layout is only the rotate guidance: nothing to wire.
        if (findViewById<View>(R.id.shell_root) == null) return
        val start = savedInstanceState?.getString(KEY_DESTINATION)?.let { runCatching { Destination.valueOf(it) }.getOrNull() }
        val repositories = PosServices.repositories(this)
        controller = ShellController(repositories.auth, repositories.sync, start ?: Destination.POS, executor.runner())
        nav.forEach { (destination, id) -> findViewById<View>(id).setOnClickListener { controller.select(destination) } }
        findViewById<View>(R.id.user_button).setOnClickListener { view ->
            android.widget.PopupMenu(this, view).apply {
                if (posController != null) menu.add(0, 1, 0, "Tutup sesi")
                menu.add(0, 2, 1, "Logout")
                setOnMenuItemClickListener { if (it.itemId == 1) posController?.startClosing() else controller.logout(); true }
            }.show()
        }
        session = MainController(repositories.auth, repositories.session, IdGenerator { UUID.randomUUID().toString() }, executor.runner())
        findViewById<View>(R.id.open_button).setOnClickListener { session.showOpening() }
        findViewById<View>(R.id.confirm_button).setOnClickListener {
            session.confirmOpening(cashText(), findViewById<EditText>(R.id.discrepancy_reason).text.toString())
        }
        findViewById<EditText>(R.id.opening_cash).addTextChangedListener(object : TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) = renderSession(session.state)
            override fun afterTextChanged(s: Editable?) {}
        })
        bind(controller, ::render)
        session.onState = { state -> runOnUiThread { if (!isFinishing && !isDestroyed) renderSession(state) } }
        refresh()
    }

    private fun refresh() { controller.refresh(); session.refresh() }

    private fun cashText() = findViewById<EditText>(R.id.opening_cash).text.toString()

    private fun renderSession(state: MainState) {
        fun show(id: Int, visible: Boolean) { findViewById<View>(id).visibility = if (visible) View.VISIBLE else View.GONE }
        val onPos = controller.state.destination == Destination.POS && controller.state.hasAccess
        val workspace = onPos && state.status == SessionStatus.AKTIF
        show(R.id.pos_host, workspace)
        show(R.id.panel_scroll, !workspace)
        if (workspace) startPos() else stopPos()
        show(R.id.session_box, onPos)
        findViewById<TextView>(R.id.session_status).text = SessionRules.label(state.status)
        findViewById<TextView>(R.id.session_error).text = state.message
        show(R.id.open_button, state.canOpen && !state.openingVisible)
        show(R.id.opening_panel, state.canOpen && state.openingVisible)
        findViewById<View>(R.id.confirm_button).isEnabled = !state.busy
        findViewById<TextView>(R.id.previous_balance).text = getString(R.string.previous_balance,
            state.previousClosingCash?.let(rupiah::format) ?: getString(R.string.unavailable))
        val preview = SessionRules.preview(cashText(), state.previousClosingCash)
        findViewById<TextView>(R.id.opening_summary).text = if (preview.cashRp == null) getString(R.string.opening_none)
            else getString(R.string.opening_summary, rupiah.format(preview.cashRp),
                preview.differenceRp?.let(rupiah::format) ?: getString(R.string.unavailable))
        show(R.id.discrepancy_reason, preview.needsReason)
    }

    /** Cashier workspace only while the session accepts orders; its controller lives as long as the workspace. */
    private fun startPos() {
        if (pos != null) return
        val repositories = PosServices.repositories(this)
        val posController = PosCashController(repositories.catalog, repositories.cash, repositories.session,
            IdGenerator { UUID.randomUUID().toString() }, executor.runner())
        val panel = PosPanel(this, posController, findViewById<FrameLayout>(R.id.pos_host))
        this.posController = posController; pos = panel
        bind(posController, panel::render)
        posController.load()
    }

    private fun stopPos() {
        posController?.onState = {}
        pos?.dismiss(); pos = null; posController = null
    }

    override fun onResume() {
        super.onResume()
        if (::controller.isInitialized) refresh()
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        if (::controller.isInitialized) outState.putString(KEY_DESTINATION, controller.state.destination.name)
    }

    private fun render(state: ShellState) {
        if (state.signedOut) { startActivity(Intent(this, LoginActivity::class.java)); finish(); return }
        nav.forEach { (destination, id) -> findViewById<View>(id).isSelected = destination == state.destination }
        findViewById<TextView>(R.id.user_avatar).text = state.staff?.name?.take(1)?.uppercase().orEmpty()
        findViewById<TextView>(R.id.user_name).text = state.staff?.name.orEmpty()
        findViewById<TextView>(R.id.user_role).text = state.staff?.let { getString(roleLabel(it.role)) }.orEmpty()
        val title = findViewById<TextView>(R.id.panel_title)
        val body = findViewById<TextView>(R.id.panel_body)
        val action = findViewById<Button>(R.id.panel_action)
        title.setText(titleOf(state.destination))
        action.visibility = View.GONE
        val action2 = findViewById<Button>(R.id.panel_action2)
        action2.visibility = View.GONE
        renderSession(session.state)
        if (!state.hasAccess) { body.setText(R.string.no_access); return }
        when (state.destination) {
            Destination.POS -> body.setText(R.string.pos_body)
            Destination.QUEUE -> {
                body.setText(R.string.queue_body)
                showAction(action, R.string.open_queue, WorkQueueActivity::class.java)
                showAction(action2, R.string.open_verification, QrisVerificationActivity::class.java)
            }
            else -> body.setText(R.string.soon)
        }
    }

    private fun showAction(button: Button, label: Int, target: Class<*>) {
        button.setText(label)
        button.visibility = View.VISIBLE
        button.setOnClickListener { startActivity(Intent(this, target)) }
    }

    private fun titleOf(destination: Destination) = when (destination) {
        Destination.POS -> R.string.nav_pos
        Destination.QUEUE -> R.string.nav_queue
        Destination.MENU -> R.string.nav_menu
        Destination.CASH -> R.string.nav_cash
        Destination.HISTORY -> R.string.nav_history
        Destination.SETTINGS -> R.string.nav_settings
    }

    private fun roleLabel(role: StaffRole) = when (role) {
        StaffRole.ADMIN -> R.string.role_admin
        StaffRole.KASIR -> R.string.role_cashier
        StaffRole.LAINNYA -> R.string.role_other
    }

    override fun onDestroy() {
        stopPos()
        executor.shutdown()
        super.onDestroy()
    }

    private companion object { const val KEY_DESTINATION = "destination" }
}
