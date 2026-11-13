package com.thekujie.pos.domain

/** Per work group kitchen ticket header ([title]) and optional last line ([footer]); [revision] is the server's optimistic lock. */
data class TicketTemplate(val groupId: String, val title: String, val footer: String, val revision: Long)

/** Same limits as the server `group.ticket_update`, counted in code points. */
object TicketRules {
    const val TITLE_MAX = 40
    const val FOOTER_MAX = 100

    private fun control(s: String) = s.codePoints().anyMatch { Character.isISOControl(it) || Character.getType(it) == Character.FORMAT.toInt() }

    fun clean(raw: String) = TextRules.trim(raw)

    /** Expects already [clean]ed input. */
    fun error(title: String, footer: String): String? = when {
        title.isEmpty() || TextRules.length(title) > TITLE_MAX -> "Judul tiket 1 sampai $TITLE_MAX karakter."
        control(title) -> "Judul tiket tidak boleh berisi karakter kontrol atau karakter tak terlihat."
        TextRules.length(footer) > FOOTER_MAX -> "Footer tiket maksimal $FOOTER_MAX karakter."
        control(footer) -> "Footer tiket tidak boleh berisi karakter kontrol atau karakter tak terlihat."
        else -> null
    }
}
