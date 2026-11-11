package com.thekujie.pos.domain

/**
 * Code-point-safe text helpers. [trim] equals Go `strings.TrimSpace` (unicode.IsSpace: NBSP U+00A0 and NEL U+0085 are spaces),
 * so client and server agree on what "blank" means; lengths count code points like Go `utf8.RuneCountInString`.
 */
object TextRules {
    fun isSpace(cp: Int): Boolean = when (cp) {
        9, 10, 11, 12, 13, 32, 0x85, 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000 -> true
        else -> cp in 0x2000..0x200A
    }

    fun trim(s: String): String {
        var a = 0
        var b = s.length
        while (a < b) { val cp = s.codePointAt(a); if (!isSpace(cp)) break; a += Character.charCount(cp) }
        while (b > a) { val cp = s.codePointBefore(b); if (!isSpace(cp)) break; b -= Character.charCount(cp) }
        return s.substring(a, b)
    }

    fun length(s: CharSequence): Int = Character.codePointCount(s, 0, s.length)

    /** First [n] code points; never cuts a surrogate pair. */
    fun take(s: String, n: Int): String = when {
        n <= 0 -> ""
        length(s) <= n -> s
        else -> s.substring(0, s.offsetByCodePoints(0, n))
    }

    /** Pieces of at most [n] code points; empty text gives no piece. */
    fun chunk(s: String, n: Int): List<String> {
        require(n > 0)
        val out = ArrayList<String>()
        var i = 0
        while (i < s.length) { val end = s.offsetByCodePoints(i, minOf(n, s.codePointCount(i, s.length))); out += s.substring(i, end); i = end }
        return out
    }

    /** Printer-safe: drops every control character (ESC, GS, LF, TAB, C1...) and the Unicode line/paragraph separators. */
    fun stripControl(s: String): String {
        if (s.none { it.isISOControl() || it == '\u2028' || it == '\u2029' }) return s
        val out = StringBuilder(s.length)
        s.codePoints().forEach { if (!Character.isISOControl(it) && it != 0x2028 && it != 0x2029) out.appendCodePoint(it) }
        return out.toString()
    }

    /** InputFilter core: of [incoming] [start, end) keep what fits in [room] code points; null = keep all. Never splits a pair. */
    fun clip(incoming: CharSequence, start: Int, end: Int, room: Int): CharSequence? {
        if (room <= 0) return ""
        if (Character.codePointCount(incoming, start, end) <= room) return null
        return incoming.subSequence(start, Character.offsetByCodePoints(incoming, start, room))
    }
}
