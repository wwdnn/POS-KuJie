package com.thekujie.pos.domain

/** Closing form rules, copied from the mockup `saveclosing`/`finalclosing` handlers. */
object ClosingRules {
    fun parse(text: String): Long? = text.filter(Char::isDigit).takeIf { it.isNotEmpty() }?.toLongOrNull()

    /** "Sesuai", "+ Rp…" or "− Rp…". */
    fun delta(n: Long, money: (Long) -> String) = if (n == 0L) "Sesuai" else (if (n > 0) "+ " else "\u2212 ") + money(kotlin.math.abs(n))

    /** Null when the count may be saved. */
    fun validateCount(text: String, expectedRp: Long, note: String): String? {
        val amount = parse(text) ?: return "Isi hasil hitung fisik, termasuk Rp0 jika kosong."
        return if (amount != expectedRp && note.isBlank()) "Isi alasan selisih kas." else null
    }

    /** Null when closing may go to the server. Count rules first, then barriers, then paper notes. */
    fun validateFinal(text: String, expectedRp: Long, note: String, barriers: Int, paperDone: Boolean): String? =
        validateCount(text, expectedRp, note)
            ?: if (barriers > 0) "Tangani pesanan aktif sebelum closing."
            else if (!paperDone) "Hitung tersimpan. Closing menunggu catatan kertas, koneksi, dan sinkronisasi." else null
}
