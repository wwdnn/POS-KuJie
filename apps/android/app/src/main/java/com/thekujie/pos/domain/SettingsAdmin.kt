package com.thekujie.pos.domain

data class ManagedUser(val id: String, val username: String, val name: String, val role: StaffRole, val active: Boolean)

/** Category or work group row as the admin endpoints return it, inactive ones included. */
data class MasterRow(val id: String, val name: String, val active: Boolean, val version: Long, val displayOrder: Int = 0)

/** Server refused an edit written against a stale [MasterRow.version]. */
class VersionConflict(message: String) : Exception(message)

/** Same limits the server enforces, so mistakes show before the round trip. */
object SettingsRules {
    private val username = Regex("^[a-z0-9][a-z0-9._-]{2,49}$")

    fun nameError(name: String, what: String): String? = when {
        name.isBlank() -> "Isi nama $what."
        name.length > 100 -> "Nama $what maksimal 100 karakter."
        else -> null
    }

    fun userError(creating: Boolean, name: String, user: String, password: String): String? {
        nameError(name, "lengkap")?.let { return it }
        if (!creating) return null
        if (!username.matches(user)) return "Username 3-50 karakter: huruf kecil, angka, titik, garis bawah atau strip."
        return passwordError(password)
    }

    fun passwordError(password: String): String? =
        if (password.toByteArray().size !in 8..72) "Kata sandi 8 sampai 72 karakter." else null

    /** Readable id from the name; [taken] ids get a numeric suffix, an unusable name falls back to [fallback]. */
    fun slug(name: String, taken: Set<String>, fallback: String): String {
        val base = name.lowercase().replace(Regex("[^a-z0-9]+"), "-").trim('-').take(40).ifEmpty { fallback }
        if (base !in taken) return base
        return generateSequence(2) { it + 1 }.map { "$base-$it" }.first { it !in taken }
    }
}
