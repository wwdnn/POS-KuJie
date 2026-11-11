package com.thekujie.pos.data.printer

import com.thekujie.pos.domain.PrintJob
import com.thekujie.pos.domain.PrintJobKind
import com.thekujie.pos.domain.PrintJobRules
import com.thekujie.pos.domain.PrintJobState
import java.io.File

/**
 * Crash-safe JSONL job queue: load-all, mutate in memory, atomic write (tmp + rename).
 * Hand-rolled JSON (org.json's no-arg constructor is absent from the mockable android jar
 * on the JVM, and the store only needs flat string/int/bool/null fields). Every state
 * transition lands on disk before the pipeline moves on, so a restart shows exact attempts
 * and states. Room integration (T059 DB step) will wrap the same shape.
 */
class PrintJobStore(file: File) {
    private val store: File = file.apply { parentFile?.mkdirs() }

    @Synchronized
    fun save(job: PrintJob) {
        val all = (loadAll().filterNot { it.id == job.id } + job).sortedBy { it.createdAt }
        val tmp = File(store.parentFile, store.name + ".tmp")
        tmp.writeText(all.joinToString("\n") { it.encode() })
        if (!tmp.renameTo(store)) {
            store.delete()
            check(tmp.renameTo(store)) { "Gagal menyimpan print job" }
        }
    }

    @Synchronized
    fun find(id: String): PrintJob? = loadAll().firstOrNull { it.id == id }

    @Synchronized
    fun all(): List<PrintJob> = loadAll()

    /** Jobs left PRINTING by a dead process become UNKNOWN (paper state unknowable). */
    @Synchronized
    fun recoverInterrupted(now: Long): List<PrintJob> =
        loadAll().filter { it.state == PrintJobState.PRINTING }.onEach { save(PrintJobRules.interrupted(it, now)) }

    private fun loadAll(): List<PrintJob> =
        store.takeIf { it.isFile }?.readLines()?.mapNotNull { it.takeIf(String::isNotBlank)?.let(::decode) }
            ?: emptyList()

    private fun PrintJob.encode(): String = mapOf(
        "id" to quote(id), "requestId" to quote(requestId), "kind" to quote(kind.name),
        "lines" to lines.joinToString(",", "[", "]") { quote(it) },
        "queueNumber" to (queueNumber?.toString() ?: "null"), "printerAddress" to quote(printerAddress),
        "state" to quote(state.name), "attempts" to attempts.toString(), "maxAttempts" to maxAttempts.toString(),
        "reprint" to reprint.toString(), "originalJobId" to (originalJobId?.let(::quote) ?: "null"),
        "createdAt" to createdAt.toString(), "updatedAt" to updatedAt.toString(),
        "lastError" to (lastError?.let(::quote) ?: "null"),
        "orderId" to (orderId?.let(::quote) ?: "null"), "groupId" to (groupId?.let(::quote) ?: "null"),
        "manualReceiver" to (manualReceiver?.let(::quote) ?: "null"), "manualStaff" to (manualStaff?.let(::quote) ?: "null"),
        "manualAt" to (manualAt?.toString() ?: "null"),
    ).entries.joinToString(",", "{", "}") { (k, v) -> quote(k) + ":" + v }

    private fun decode(line: String): PrintJob? = try {
        val fields = splitJson(line).associate { (k, v) -> k to v }
        fun str(key: String) = unquote(fields.getValue(key))
        fun int(key: String, fallback: Int = 0) = fields[key]?.takeIf { it != "null" }?.toInt() ?: fallback
        // Epoch millis overflow Int: read as Long or every real job would fail to decode.
        fun long(key: String) = fields.getValue(key).toLong()
        fun nullableInt(key: String) = fields[key]?.takeIf { it != "null" }?.toInt()
        fun nullableStr(key: String) = fields[key]?.takeIf { it != "null" }?.let(::unquote)
        PrintJob(
            id = str("id"), requestId = str("requestId"),
            kind = enumOrNull<PrintJobKind>(str("kind")) ?: PrintJobKind.KITCHEN_TICKET,
            lines = arrayValues(fields.getValue("lines")).map(::unquote),
            queueNumber = nullableInt("queueNumber"),
            printerAddress = str("printerAddress"),
            state = enumOrNull<PrintJobState>(str("state")) ?: PrintJobState.PENDING,
            attempts = int("attempts"), maxAttempts = int("maxAttempts", 3),
            reprint = fields.getValue("reprint") == "true",
            originalJobId = nullableStr("originalJobId"),
            createdAt = long("createdAt"), updatedAt = long("updatedAt"),
            lastError = nullableStr("lastError"),
            orderId = nullableStr("orderId"), groupId = nullableStr("groupId"),
            manualReceiver = nullableStr("manualReceiver"), manualStaff = nullableStr("manualStaff"),
            manualAt = fields["manualAt"]?.takeIf { it != "null" }?.toLong(),
        )
    } catch (e: Exception) {
        null // ponytail: count + log corrupt lines when a logger exists
    }

    private inline fun <reified T : Enum<T>> enumOrNull(name: String): T? =
        enumValues<T>().firstOrNull { it.name == name }

    private fun quote(raw: String): String {
        val sb = StringBuilder("\"")
        for (c in raw) when (c) {
            '\\' -> sb.append("\\\\")
            '"' -> sb.append("\\\"")
            '\n' -> sb.append("\\n")
            '\r' -> sb.append("\\r")
            '\t' -> sb.append("\\t")
            else -> if (c < ' ') sb.append("\\u%04x".format(c.code)) else sb.append(c)
        }
        return sb.append('"').toString()
    }

    private fun unquote(quoted: String): String {
        val body = quoted.substring(1, quoted.length - 1)
        val sb = StringBuilder(body.length)
        var i = 0
        while (i < body.length) {
            val c = body[i]
            if (c != '\\') { sb.append(c); i++; continue }
            when (body[++i]) {
                'n' -> sb.append('\n'); 'r' -> sb.append('\r'); 't' -> sb.append('\t')
                'u' -> { sb.append(body.substring(i + 1, i + 5).toInt(16).toChar()); i += 4 }
                else -> sb.append(body[i])
            }
            i++
        }
        return sb.toString()
    }

    /** Split on separators that sit outside quoted strings; returns trimmed parts. */
    private fun splitJson(text: String): List<Pair<String, String>> {
        // Drop the outermost {..}/[..] so its braces do not shield the top-level commas.
        val body = text.trim().let { if ((it.startsWith("{") && it.endsWith("}")) || (it.startsWith("[") && it.endsWith("]"))) it.substring(1, it.length - 1) else it }
        val parts = mutableListOf<String>()
        val cur = StringBuilder()
        var inString = false
        var depth = 0
        body.forEach { c ->
            when {
                inString -> { cur.append(c); if (c == '"') inString = false }
                c == '"' -> { inString = true; cur.append(c) }
                c == '[' || c == '{' -> { depth++; cur.append(c) }
                c == ']' || c == '}' -> { depth--; cur.append(c) }
                c == ',' && depth == 0 -> { parts += cur.toString().trim(); cur.setLength(0) }
                else -> cur.append(c)
            }
        }
        parts += cur.toString().trim()
        return parts.mapNotNull { p ->
            val i = p.indexOf(':')
            if (i <= 0) null else unquote(p.substring(0, i)) to p.substring(i + 1).trim()
        }
    }

    /** Values of a JSON string array: split at top level WITHOUT key:value mapping. */
    private fun arrayValues(text: String): List<String> {
        val body = text.trim().let { if (it.startsWith("[") && it.endsWith("]")) it.substring(1, it.length - 1) else it }
        val parts = mutableListOf<String>()
        val cur = StringBuilder()
        var inString = false
        body.forEach { c ->
            when {
                inString -> { cur.append(c); if (c == '"') inString = false }
                c == '"' -> { inString = true; cur.append(c) }
                c == ',' -> { parts += cur.toString().trim(); cur.setLength(0) }
                else -> cur.append(c)
            }
        }
        parts += cur.toString().trim()
        return parts.filter { it.isNotEmpty() }
    }
}
