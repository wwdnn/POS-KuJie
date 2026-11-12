package com.thekujie.pos.domain

/** Table row of GET /staff/tables. [qrUrl] null: legacy table without a stored token, admin must regenerate. */
data class TableQr(val id: String, val name: String, val active: Boolean, val qrUrl: String?, val version: Long)

data class QrisSetting(
    val configured: Boolean, val source: String, val merchantName: String, val imageUrl: String?, val mediaId: String?,
    val revision: Long, val updatedBy: String? = null, val updatedAt: String? = null,
) {
    /** Image URL that changes with every revision, so the in-memory image cache never shows a replaced QRIS. */
    val imagePath: String? get() = imageUrl?.let { it + (if ('?' in it) "&" else "?") + "rev=$revision" }
}

/** Receipt template. [paperMm] 58 prints 32 characters per line, 80 prints 48. */
data class ReceiptTemplate(
    val showLogo: Boolean, val logoMediaId: String, val logoUrl: String, val cafeName: String, val address: String, val footer: String,
    val showTableOrName: Boolean, val showQueue: Boolean, val showCashier: Boolean, val paperMm: Int, val revision: Long,
    val updatedBy: String? = null, val updatedAt: String? = null,
) {
    val width: Int get() = if (paperMm == 80) 48 else 32

    companion object {
        /** Server default (revision 0). */
        val DEFAULT = ReceiptTemplate(false, "", "", "The Kujie", "", "Terima kasih", true, true, true, 80, 0)
        /** What the 58mm ECO80BT printed before templates existed; used when no template was ever fetched. */
        val LEGACY = DEFAULT.copy(cafeName = "TheKujie", showCashier = false, paperMm = 58)
    }
}

/** Server refused a template write made against a stale revision. */
class RevisionConflict(message: String) : Exception(message)

/** Same limits the server enforces (application/branding.go), counted in code points. */
object BrandingRules {
    const val CAFE_MAX = 40
    const val ADDRESS_ROWS = 4
    const val FOOTER_MAX = 200
    const val MERCHANT_MAX = 60
    const val TABLE_NAME_MAX = 40
    const val QRIS_MAX_BYTES = 2 * 1024 * 1024
    const val LOGO_MAX_BYTES = 200 * 1024

    private fun control(s: String, newline: Boolean) = s.codePoints().anyMatch {
        (Character.isISOControl(it) && !(newline && it == '\n'.code)) || Character.getType(it) == Character.FORMAT.toInt()
    }

    /** Characters per cafe name / address row: 32 on 58 mm paper, 40 on 80 mm. */
    fun lineMax(paperMm: Int) = if (paperMm == 58) 32 else CAFE_MAX

    fun receiptError(cafe: String, address: String, footer: String, paperMm: Int, showLogo: Boolean, logoMediaId: String): String? {
        if (paperMm != 58 && paperMm != 80) return "Pilih lebar kertas 58 atau 80 mm."
        val max = lineMax(paperMm)
        if (cafe.isEmpty() || TextRules.length(cafe) > max) return "Nama kafe 1 sampai $max karakter untuk kertas $paperMm mm."
        if (control(cafe, false)) return "Nama kafe tidak boleh berisi karakter kontrol atau karakter tak terlihat."
        if (control(address, true) || control(footer, true)) return "Alamat dan footer tidak boleh berisi karakter kontrol atau karakter tak terlihat."
        if (address.isNotEmpty()) {
            val rows = address.split("\n")
            if (rows.size > ADDRESS_ROWS) return "Alamat maksimal $ADDRESS_ROWS baris."
            if (rows.any { TextRules.length(it) > max }) return "Tiap baris alamat maksimal $max karakter untuk kertas $paperMm mm."
        }
        if (TextRules.length(footer) > FOOTER_MAX) return "Footer maksimal $FOOTER_MAX karakter."
        if (showLogo && logoMediaId.isEmpty()) return "Pilih logo dulu atau matikan logo."
        return null
    }

    /** Trims each address row and the whole field the way a person means it (no blank lines at the ends). */
    fun cleanAddress(raw: String): String = raw.replace("\r", "").split("\n").map(TextRules::trim).dropWhile { it.isEmpty() }.dropLastWhile { it.isEmpty() }.joinToString("\n")

    /** Table name 1..40 code points, already trimmed; the name is printed raw on QR labels so control/Cf chars are refused. */
    fun tableNameError(name: String): String? = when {
        name.isEmpty() -> "Isi nama meja."
        TextRules.length(name) > TABLE_NAME_MAX -> "Nama meja maksimal $TABLE_NAME_MAX karakter."
        control(name, false) -> "Nama meja tidak boleh berisi karakter kontrol atau karakter tak terlihat."
        else -> null
    }

    fun merchantError(merchant: String, existing: String): String? = when {
        merchant.isEmpty() && existing.isEmpty() -> "Isi nama merchant QRIS."
        merchant.isNotEmpty() && (TextRules.length(merchant) > MERCHANT_MAX || control(merchant, false)) -> "Nama merchant 1 sampai $MERCHANT_MAX karakter."
        else -> null
    }

    fun imageError(photo: PickedPhoto?, maxBytes: Int): String? = when {
        photo == null || photo.bytes.isEmpty() -> "Pilih gambar dulu."
        photo.mime !in MenuAdminRules.PHOTO_TYPES -> "Gunakan JPG, PNG, atau WebP."
        photo.bytes.size > maxBytes -> "Gambar maksimal ${maxBytes / 1024} KB."
        else -> null
    }

    /** Clear wording for upload failures by HTTP status; null keeps the server's own detail. */
    fun uploadFailure(status: Int): String? = when (status) {
        413 -> "Gambar terlalu besar. Maksimal 2 MB, 4096 px."
        415 -> "Format gambar tidak didukung. Gunakan JPG, PNG, atau WebP."
        else -> null
    }
}

/** Reads at most [max]+1 bytes so an oversized pick is rejected without ever filling memory. */
fun java.io.InputStream.readCapped(max: Int): ByteArray {
    val out = java.io.ByteArrayOutputStream(minOf(max + 1, 64 * 1024))
    val buf = ByteArray(8192)
    var left = max + 1
    while (left > 0) {
        val n = read(buf, 0, minOf(buf.size, left))
        if (n < 0) break
        out.write(buf, 0, n); left -= n
    }
    return out.toByteArray()
}
