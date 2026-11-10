package com.thekujie.pos.ui

import android.widget.EditText
import androidx.test.platform.app.InstrumentationRegistry
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class DebouncedSearchInstrumentedTest {
    @Test fun cancelDropsPendingSearch() {
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        val field = EditText(instrumentation.targetContext)
        val changed = CountDownLatch(1)
        instrumentation.runOnMainSync {
            val cancel = field.onDebouncedTextChange(150) { changed.countDown() }
            field.setText("nasi")
            cancel()
        }
        assertFalse(changed.await(300, TimeUnit.MILLISECONDS))
    }

    @Test fun waitsForTypingPauseAndKeepsFocus() {
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        val field = object : EditText(instrumentation.targetContext) {
            var focusClears = 0
            override fun clearFocus() { focusClears++; super.clearFocus() }
        }
        val values = mutableListOf<String>()
        val changed = CountDownLatch(1)

        instrumentation.runOnMainSync {
            field.onDebouncedTextChange(150) { values += it; changed.countDown() }
            field.setText("n")
            field.setText("na")
            field.setText("nasi")
        }

        assertFalse(changed.await(100, TimeUnit.MILLISECONDS))
        assertTrue(changed.await(300, TimeUnit.MILLISECONDS))
        instrumentation.runOnMainSync {
            assertEquals(listOf("nasi"), values)
            assertEquals(0, field.focusClears)
        }
    }
}
