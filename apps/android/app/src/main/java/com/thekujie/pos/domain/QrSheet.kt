package com.thekujie.pos.domain

/** Grid of table QR codes on a PDF page: [COLS] x [ROWS] cells, filled left to right, top to bottom. */
object QrSheet {
    const val COLS = 2
    const val ROWS = 3
    const val PER_PAGE = COLS * ROWS

    fun pageCount(items: Int) = (items + PER_PAGE - 1) / PER_PAGE

    data class Slot(val page: Int, val col: Int, val row: Int)

    fun slot(index: Int) = Slot(index / PER_PAGE, index % PER_PAGE % COLS, index % PER_PAGE / COLS)
}
