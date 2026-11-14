package com.thekujie.pos.domain

/** Pure cashier POS rules: rounding, tender validation, change (FR102). */
object PosRules {
    data class Rounding(val mode: String, val multipleRp: Long) {
        val active get() = mode != "none" && multipleRp > 0
    }

    data class Totals(val beforeRp: Long, val deltaRp: Long, val afterRp: Long)

    fun round(totalRp: Long, rounding: Rounding): Totals {
        if (!rounding.active || totalRp <= 0) return Totals(totalRp, 0, totalRp)
        val after = when (rounding.mode) {
            "up" -> ((totalRp + rounding.multipleRp - 1) / rounding.multipleRp) * rounding.multipleRp
            "down" -> (totalRp / rounding.multipleRp) * rounding.multipleRp
            else -> totalRp
        }
        return Totals(totalRp, after - totalRp, after)
    }

    fun change(afterRp: Long, tenderedRp: Long): Long? =
        if (tenderedRp < afterRp) null else tenderedRp - afterRp

    data class QrisCheck(val error: String, val ok: Boolean)

    private fun rp(value: Long) = "Rp" + "%,d".format(value).replace(',', '.')

    /** Counter QRIS (FR66-67): the received amount must equal the total exactly; short or over is shown, never sent. */
    fun qrisCheck(dueRp: Long, amountRp: Long?, raw: String, reference: String, checked: Boolean): QrisCheck {
        val valid = amountRp != null && amountRp > 0
        val error = when {
            raw.isNotEmpty() && !valid -> "Nominal harus lebih dari Rp0."
            valid && amountRp!! < dueRp -> "Kurang ${rp(dueRp - amountRp)}."
            valid && amountRp!! > dueRp -> "Lebih ${rp(amountRp - dueRp)}. Perlu penanganan refund selisih."
            else -> ""
        }
        return QrisCheck(error, valid && amountRp == dueRp && reference.isNotBlank() && checked)
    }

    const val LABEL_MAX = 60

    /** FR122: one required field, trimmed, 1..60 characters. Null when the cashier must still fill it. */
    fun customerLabel(raw: String): String? = TextRules.trim(raw).takeIf { it.isNotEmpty() && TextRules.length(it) <= LABEL_MAX }

    fun labelTitle(takeaway: Boolean) = if (takeaway) "Nama pelanggan" else "Nomor meja"

    fun tenderValid(afterRp: Long, tenderedRp: Long): Boolean = tenderedRp >= afterRp

    /** Change to hand back: tendered minus due when covered (0 = exact), null while short or nothing typed. */
    fun changeFor(tenderedRp: Long, dueRp: Long): Long? = if (tenderedRp > 0 && tenderedRp >= dueRp) tenderedRp - dueRp else null

    /** Quick cash chips: exact, then next 20k/50k/100k ceilings, deduped. */
    fun quickAmounts(dueRp: Long): List<Long> = listOf(dueRp, ceilTo(dueRp, 20000), ceilTo(dueRp, 50000), ceilTo(dueRp, 100000)).distinct()

    fun ceilTo(value: Long, step: Long) = (value + step - 1) / step * step

    /** [unitPriceRp] already includes the picked options; [optionLabel] is the cashier-facing summary. */
    data class CartLine(
        val menuId: String, val name: String, val unitPriceRp: Long, val quantity: Int,
        val optionIds: List<String> = emptyList(), val optionLabel: String = "", val notes: String = "",
    ) {
        val lineTotalRp get() = unitPriceRp * quantity
        /** Same dish with same choices merges into one line. */
        fun sameChoice(o: CartLine) = menuId == o.menuId && optionIds.toSet() == o.optionIds.toSet() && notes == o.notes
    }

    /** Null when the picks satisfy every group's min/max, else the first broken group name. */
    fun brokenGroup(groups: List<OptionGroup>, picked: Set<String>): String? = groups.firstOrNull { g ->
        val n = g.choices.count { it.id in picked }
        n < g.min || (g.max > 0 && n > g.max)
    }?.name

    fun cartTotal(lines: List<CartLine>, takeaway: Boolean, takeawayFeeRp: Long): Long =
        lines.sumOf { it.lineTotalRp } + if (takeaway) takeawayFeeRp else 0

    /** Closing barrier copy (FR73): active orders the cashier must handle first. */
    fun barrierText(activeCount: Int): String = when (activeCount) {
        0 -> "Semua pesanan sudah ditangani. Closing bisa dilanjutkan."
        1 -> "Masih ada 1 pesanan aktif. Selesaikan dulu sebelum closing."
        else -> "Masih ada $activeCount pesanan aktif. Selesaikan dulu sebelum closing."
    }
}
