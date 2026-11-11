package com.thekujie.pos.data

/** Minimal SSE line parser: `event:`/`data:` fields, blank line dispatches, `:` comments (heartbeat) ignored. */
class SseParser(private val onEvent: (event: String, data: String) -> Unit) {
    private var event = ""
    private val data = StringBuilder()

    fun line(line: String) {
        when {
            line.isEmpty() -> {
                if (event.isNotEmpty() || data.isNotEmpty()) onEvent(event.ifEmpty { "message" }, data.toString())
                event = ""; data.setLength(0)
            }
            line.startsWith(":") -> Unit
            line.startsWith("event:") -> event = line.substring(6).trim()
            line.startsWith("data:") -> { if (data.isNotEmpty()) data.append('\n'); data.append(line.substring(5).trim()) }
        }
    }
}
