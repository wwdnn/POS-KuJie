package com.thekujie.pos.application

import com.thekujie.pos.domain.QrisSetting

/** What the POS QRIS tab shows. Never blocks payment: every variant is display only. */
sealed interface QrisView {
    object Loading : QrisView
    data class Image(val path: String, val merchant: String) : QrisView
    data class Missing(val text: String) : QrisView
}

data class QrisPreviewState(val setting: QrisSetting? = null, val loading: Boolean = false)

object QrisPreviewRules {
    const val MISSING = "Gambar QRIS belum diatur, minta admin mengunggah di Pengaturan"

    /** Last known setting wins over a failed refresh (offline keeps the cached image); none known and still loading shows a spinner text. */
    fun view(s: QrisPreviewState): QrisView {
        val path = s.setting?.takeIf { it.configured }?.imagePath
        return when {
            path != null -> QrisView.Image(path, s.setting.merchantName)
            s.setting == null && s.loading -> QrisView.Loading
            else -> QrisView.Missing(MISSING)
        }
    }
}

/** Loads GET /staff/settings/qris for the pay dialog; the latest load wins (request-id guard). Bitmap decode/cache stays in the view's image loader. */
class QrisPreviewController(
    private val repo: BrandingRepository,
    runner: (() -> Unit) -> Unit = { it() },
) : Controller<QrisPreviewState>(QrisPreviewState(), runner) {
    private var seq = 0L

    fun load() {
        val id = synchronized(this) { ++seq }
        update { it.copy(loading = true) }
        background {
            val result = runCatching { repo.qris() }
            if (id == synchronized(this) { seq }) update { s -> s.copy(setting = result.getOrNull() ?: s.setting, loading = false) }
        }
    }
}
