package com.thekujie.pos.ui

import android.app.Activity
import android.content.Intent
import android.os.Bundle
import android.view.View
import android.widget.Button
import android.widget.TextView
import com.thekujie.pos.R
import com.thekujie.pos.application.ShellController
import com.thekujie.pos.data.PosServices
import com.thekujie.pos.domain.Destination
import com.thekujie.pos.domain.ShellState
import com.thekujie.pos.domain.StaffRole
import java.util.concurrent.Executors

/** One shell Activity: sidebar swaps the content panel, never stacks Activities. */
class MainActivity : Activity() {
    private val executor = Executors.newSingleThreadExecutor()
    private lateinit var controller: ShellController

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
        findViewById<View>(R.id.logout_button).setOnClickListener { controller.logout() }
        bind(controller, ::render)
        controller.refresh()
    }

    override fun onResume() {
        super.onResume()
        if (::controller.isInitialized) controller.refresh()
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        if (::controller.isInitialized) outState.putString(KEY_DESTINATION, controller.state.destination.name)
    }

    private fun render(state: ShellState) {
        if (state.signedOut) { startActivity(Intent(this, LoginActivity::class.java)); finish(); return }
        nav.forEach { (destination, id) -> findViewById<View>(id).isSelected = destination == state.destination }
        findViewById<TextView>(R.id.conn_chip).setText(if (state.online) R.string.conn_online else R.string.conn_offline)
        findViewById<TextView>(R.id.sync_chip).text =
            if (state.pendingSync == 0) getString(R.string.sync_clean) else getString(R.string.sync_pending, state.pendingSync)
        findViewById<TextView>(R.id.user_label).text = state.staff?.let { "${it.name} · ${getString(roleLabel(it.role))}" }.orEmpty()
        val title = findViewById<TextView>(R.id.panel_title)
        val body = findViewById<TextView>(R.id.panel_body)
        val action = findViewById<Button>(R.id.panel_action)
        title.setText(titleOf(state.destination))
        action.visibility = View.GONE
        if (!state.hasAccess) { body.setText(R.string.no_access); return }
        when (state.destination) {
            Destination.POS -> { body.setText(R.string.pos_body); showAction(action, R.string.open_legacy, LegacyMainActivity::class.java) }
            Destination.QUEUE -> { body.setText(R.string.queue_body); showAction(action, R.string.open_queue, WorkQueueActivity::class.java) }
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
        executor.shutdown()
        super.onDestroy()
    }

    private companion object { const val KEY_DESTINATION = "destination" }
}
