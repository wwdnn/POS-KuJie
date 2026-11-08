package com.thekujie.pos.ui

import android.app.Activity
import com.thekujie.pos.application.Controller
import java.util.concurrent.ExecutorService

/** Render [controller] state on the UI thread; drops updates after the Activity is gone. */
fun <S : Any> Activity.bind(controller: Controller<S>, render: (S) -> Unit) {
    controller.onState = { state -> runOnUiThread { if (!isFinishing && !isDestroyed) render(state) } }
    render(controller.state)
}

fun ExecutorService.runner(): (() -> Unit) -> Unit = { block -> execute(block) }
