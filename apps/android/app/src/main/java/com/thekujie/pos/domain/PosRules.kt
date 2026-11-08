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

    fun tenderValid(afterRp: Long, tenderedRp: Long): Boolean = tenderedRp >= afterRp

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
