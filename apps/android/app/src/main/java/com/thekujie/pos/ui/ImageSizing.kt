package com.thekujie.pos.ui

/** Pure sizing rules for the image loader (JVM-testable). */
object ImageSizing {
    private const val MAX_CACHE = 16 * 1024 * 1024

    /** Largest power of two that keeps the decoded long side >= [target]. */
    fun sampleSize(width: Int, height: Int, target: Int): Int {
        if (width <= 0 || height <= 0 || target <= 0) return 1
        var sample = 1
        while (maxOf(width, height) / (sample * 2) >= target) sample *= 2
        return sample
    }

    /** Cache bucket: target rounded up to a power of two, so a 44dp thumb and a 366px tile never share one bitmap. */
    fun bucket(target: Int): Int { var b = 64; while (b < target) b *= 2; return b }

    /** Byte budget: 1/8 of the heap, at most 16 MB, at least 1 MB. */
    fun cacheBytes(maxHeap: Long): Int = (maxHeap / 8).coerceIn(1L * 1024 * 1024, MAX_CACHE.toLong()).toInt()

    /** Photo-first card: 4:3 photo (max 168dp) + [TEXT_DP] name/price row, shrunk so two full rows fit the grid [areaDp] (never below 120dp); more rows scroll. */
    fun cardHeightDp(cardWidthDp: Float, areaDp: Float, gapDp: Int): Int {
        val natural = ((cardWidthDp - 2 * PAD_DP) * 3f / 4f).coerceAtMost(168f) + 2 * PAD_DP + TEXT_DP
        return minOf(natural.toInt(), maxOf(120, ((areaDp - gapDp) / 2f).toInt()))
    }
    /** Photo height inside a card of [cardDp]: whatever padding and the text row leave. */
    fun mediaHeightDp(cardDp: Int): Float = (cardDp - 2 * PAD_DP - TEXT_DP).toFloat()

    /** Keyboard leaves too little grid for a photo card: switch to one-line name/price rows. */
    fun compactGrid(areaDp: Float): Boolean = areaDp < MIN_PHOTO_AREA_DP

    /** Photo URL of the catalog item behind an order line; blank when the line has no menu id, the item is gone, or it has no photo. */
    fun photoUrl(items: List<com.thekujie.pos.domain.MenuEntry>, menuId: String, name: String = ""): String =
        // ponytail: the sync feed carries no menu_id; a line without one matches only an unambiguous name. Upgrade: server adds menu_id to order.upsert items.
        if (menuId.isEmpty()) items.filter { name.isNotBlank() && it.name == name }.singleOrNull()?.imageUrl.orEmpty() else items.firstOrNull { it.id == menuId }?.imageUrl.orEmpty()

    /** First letter for the neutral no-photo block. */
    fun initial(name: String): String = name.trim().firstOrNull { it.isLetterOrDigit() }?.uppercase() ?: "•"

    /** Money text size: [base] when [need] fits [avail], else shrunk to fit, never below 60% of [base]. */
    fun fitSize(base: Float, avail: Float, need: Float): Float =
        if (avail <= 0f || need <= avail) base else maxOf(base * 0.6f, base * avail / need * 0.98f)
    /** Pixels above a focused field that must stay visible so its label shows too (label line + gap). */
    fun labelReachPx(density: Float): Int = (18 * density).toInt()
    /** Air kept under a focused field so the footer divider never touches its border. */
    fun airBelowPx(density: Float): Int = (10 * density).toInt()
    const val LABEL_GAP_DP = 14
    const val AIR_DP = 12
    /**
     * Scroll offset that shows [labelTop]..[fieldBottom] (label + field) inside a [port]-tall viewport with [gap] above the label and [air] below the field.
     * Keeps [current] when it already satisfies both; when label and field cannot both fit, the field wins (bottom aligned).
     */
    fun focusScroll(current: Int, labelTop: Int, fieldBottom: Int, port: Int, maxScroll: Int, gap: Int, air: Int): Int {
        val top = labelTop - gap; val bottom = fieldBottom + air
        if (top >= current && bottom <= current + port) return current.coerceIn(0, maxScroll)
        // Too short for the full margins: split what is left evenly above and below (label + field wins over air).
        val slack = port - (fieldBottom - labelTop)
        val want = if (bottom - top <= port) top else if (slack >= 0) labelTop - slack / 2 else fieldBottom - port
        return want.coerceIn(0, maxScroll)
    }
    /** Lines a multi-line field may show: its own [maxLines] when [avail] px allow, else as many [lineHeight] rows as fit (at least 1). */
    fun fitLines(minLines: Int, maxLines: Int, avail: Int, lineHeight: Int): Int =
        maxOf(1, minOf(maxOf(minLines, maxLines), if (lineHeight <= 0) 1 else avail / lineHeight))
    /** Edit-form photo box: 4:3-ish, never above ~35% of the screen height, 90..150dp. */
    fun photoBoxDp(screenDp: Float): Int = (screenDp * 0.35f).toInt().coerceIn(90, 150)
    const val PAD_DP = 6
    const val MIN_PHOTO_AREA_DP = 130f
    const val TEXT_DP = 48
}
