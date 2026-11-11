package com.thekujie.pos.data.printer

import android.content.Context
import android.graphics.BitmapFactory
import com.thekujie.pos.BuildConfig
import com.thekujie.pos.data.PosServices
import com.thekujie.pos.domain.QrCode
import com.thekujie.pos.domain.TicketBuilder
import com.thekujie.pos.domain.readCapped
import java.net.URL

/**
 * Resolves image marker lines at print time, on the printer worker. Any failure (offline, bad image) returns null:
 * the ticket prints without the image, a missing logo never fails a receipt.
 */
class PrintImages(private val context: Context) {
    fun resolve(marker: String): Raster? {
        val template = PosServices.repositories(context).branding.cachedTemplate()
        val dots = Raster.dots(template.paperMm)
        return when {
            marker == TicketBuilder.LOGO -> logo(template.logoMediaId, dots)
            marker.startsWith("[QR:") -> Raster.fromQr(QrCode.encode(marker.removePrefix("[QR:").removeSuffix("]")), dots * 3 / 4)
            else -> null
        }
    }

    // ponytail: thumb (160 px) is the smallest variant and prints ~40% of a 58 mm line; switch to card.jpg for a wider logo.
    private fun logo(mediaId: String, dots: Int): Raster? {
        if (mediaId.isBlank()) return null
        val url = BuildConfig.API_BASE_URL.trimEnd('/') + "/media/" + mediaId + "/thumb.jpg"
        val bytes = URL(url).openConnection().apply { connectTimeout = 4_000; readTimeout = 4_000 }.getInputStream().use { it.readCapped(MAX_BYTES) }
        if (bytes.size > MAX_BYTES) return null
        val bmp = BitmapFactory.decodeByteArray(bytes, 0, bytes.size) ?: return null
        val px = IntArray(bmp.width * bmp.height).also { bmp.getPixels(it, 0, bmp.width, 0, 0, bmp.width, bmp.height) }
        return Raster.fromArgb(px, bmp.width, bmp.height, dots, Raster.LOGO_MAX_HEIGHT)
    }

    private companion object { const val MAX_BYTES = 256 * 1024 }
}
