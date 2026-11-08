package com.thekujie.pos.data

import java.io.File
import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class ManifestTest {
    @Test fun releaseManifestDisablesCleartextAndBackup() {
        val main = File("src/main/AndroidManifest.xml").readText()
        assertFalse(main.contains("usesCleartextTraffic=\"true\""))
        assertTrue(main.contains("allowBackup=\"false\""))
        assertTrue(File("src/debug/AndroidManifest.xml").readText().contains("usesCleartextTraffic=\"true\""))
    }
}
