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
    /**
     * Dense dialog mode: too little room for side-by-side field pairs. True when the system font is larger than ~1.15, or when the screen minus an
     * assumed keyboard ([IME_DP]) and footer ([FOOTER_DP]) cannot hold [rows] label+field rows scaled by [fontScale].
     */
    fun dense(fontScale: Float, screenDp: Float, rows: Int = 1): Boolean =
        fontScale > 1.15f || screenDp - IME_DP - FOOTER_DP < rows * ROW_DP * fontScale
    /** Header height to use: natural when the body keeps [minBody], else one title line when that keeps it, else 0 (hidden, never half cut). */
    fun headerHeight(room: Int, natural: Int, oneLine: Int, minBody: Int): Int = when {
        room - natural >= minBody -> natural
        room - minOf(natural, oneLine) >= minBody -> minOf(natural, oneLine)
        else -> 0
    }
    /** Smallest body that shows one label + field with [GAP_TOP_DP] above and [AIR_DP] below, at [fontScale]. */
    fun minBodyPx(density: Float, fontScale: Float): Int = ((LABEL_DP + FIELD_DP) * fontScale + GAP_TOP_DP + AIR_DP).times(density).toInt()
    /** Scroll offset for a view that is not an EditText (tick box): whole view visible with [gap] above and [air] below. */
    fun viewScroll(current: Int, top: Int, bottom: Int, port: Int, maxScroll: Int, gap: Int, air: Int): Int =
        focusScroll(current, top, bottom, port, maxScroll, gap, air)
    /** Line-height ratio for text: a large system font keeps rows from ballooning (1.5 -> 1.25 above 1.15x). */
    fun lineRatio(ratio: Float, fontScale: Float): Float = if (fontScale > 1.15f) minOf(ratio, 1.25f) else ratio
    /** Vertical padding of a pinned footer row when the keyboard leaves a short window: 5dp, 2dp at large fonts (button keeps its 48dp). */
    fun tightFooterPadDp(fontScale: Float): Float = if (fontScale > 1.15f) 2f else 5f
    /** Scroll hint rule: content taller than the scroll area, and not already at the bottom, shows the bottom fade. Returns 0f..1f strength (eases out over [fadePx] before the end). */
    fun scrollHint(contentH: Int, portH: Int, scrollY: Int, fadePx: Int): Float {
        val below = contentH - portH - scrollY
        return if (contentH <= portH || below <= 0 || fadePx <= 0) 0f else minOf(1f, below.toFloat() / fadePx)
    }
    /** Dense mode packs short field pairs side by side (large font or short screen); same rule as [dense] for one row. */
    /** Scroll-area height that never ends mid-row: when content overflows [port], the largest child bottom <= [port] (and >= [minKeep]); else [port]. */
    fun snapPort(port: Int, contentH: Int, bottoms: List<Int>, minKeep: Int): Int =
        if (contentH <= port) port else bottoms.filter { it <= port && it >= minKeep }.maxOrNull() ?: port
    /** Vertical gap between dialog rows: 6dp on a short landscape screen (< [SHORT_DP]), else [normal]. Keeps the last field clear of the footer without scrolling. */
    fun rowGapDp(screenDp: Float, normal: Int = 12): Int = if (screenDp < SHORT_DP) minOf(6, normal) else normal
    const val SHORT_DP = 460f
    const val IME_DP = 240f
    const val FOOTER_DP = 64f
    const val ROW_DP = 72f
    const val LABEL_DP = 17f
    const val FIELD_DP = 55f
    const val GAP_TOP_DP = 14f
    const val PAD_DP = 6
    const val MIN_PHOTO_AREA_DP = 130f
    const val TEXT_DP = 48
}
