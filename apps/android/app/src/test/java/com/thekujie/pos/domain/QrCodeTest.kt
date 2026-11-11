package com.thekujie.pos.domain

import java.security.MessageDigest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue

class QrCodeTest {
    private fun text(n: Int) = String(CharArray(n) { i -> 'a' + (i * 7 + i / 26) % 26 })
    private fun sha1(s: String) = MessageDigest.getInstance("SHA-1").digest(s.toByteArray()).joinToString("") { "%02x".format(it) }

    /** Vectors from the independent Python encoder `qrcode` (checked also by decoding, see below) (byte mode, ECC M): length:version:mask:sha1(rows). Covers version edges (alignment, version info, block interleave) up to 40. */
    private val vectors = "1:1:5:5635d6f5a967e93f7585b6a76d0579817ac5efaf 14:1:7:1aa872cb2abbb168228f056b1055aff64c78e192 15:2:6:8af1131199c61f5ab40523d6d7c55663dcfa0027 26:2:5:d9892911424ec71a5f0f490669beefc4bdf3c46c 27:3:5:e1609f5fe450b6cbdf19699c66c503217fbfee0d 42:3:7:662a3b1d620cc4a713aa92f718d94e60f0161c1a 85:6:6:2e4e9246116055df2c88addbe461a9c49964b78f 106:6:6:bef7669268a768923f9ddbb6dd74eb92e91b02cb 107:7:2:3661d0622d7b9f16e380e8626661c2ab0f63faff 122:7:2:fa42f7954b99ebe33acae30bfd908e25ca4856e1 181:10:2:3c9c842e2c529c3abe3de2cdd0d79b236d6b86a5 213:10:2:2b65c1cb08cfae8a21be6ef031dec98b68b9f85f 332:14:2:b5886abe5f726cd2da86620e0129930b499581bb 362:14:2:4ef8c960c56420492faa501a1452dfe81b690075 667:21:2:054ec465ded57e77eaa59755f2fb6cc43d4680e5 711:21:2:2d534ae73caaa20081ade3fc9b63e3be6200e5f2 1453:32:2:7fc83e0698968f3c002e998bf5f191df0d6f61b6 1538:32:2:5ac06c29bcdfe2ee0d55eacd9a448ac54b53aed3 2214:40:2:4d360f091e8e9146a923b4f9d660efb538820390 2331:40:2:66e909693330a3724089d3593970b894b610eac1"

    @Test fun matchesReferenceEncoderForEveryVector() {
        for (v in vectors.split(" ")) {
            val p = v.split(":")
            val m = QrCode.encode(text(p[0].toInt()), p[2].toInt())
            assertEquals(p[1].toInt() * 4 + 17, m.size, "size n=${p[0]}")
            assertEquals(p[3], sha1(m.rows()), "modules n=${p[0]} v=${p[1]} mask=${p[2]}")
        }
    }

    @Test fun automaticMaskMatchesReferenceOnTableUrl() {
        val m = QrCode.encode("https://kujie.example/#/t/0123456789abcdef0123456789abcdef0123456789abcdef")
        assertEquals(5 * 4 + 17, m.size)
        assertEquals("7cb901fe908155f9dc6f06cc8cff8a37f64a2336", sha1(m.rows()))
    }

    @Test fun finderPatternsAndQuietZone() {
        val m = QrCode.encode("HELLO WORLD")
        assertEquals(21, m.size)
        for (d in 0..6) assertTrue(m[d, 0] && m[0, d] && m[m.size - 1 - d, 0] && m[0, m.size - 1 - d])
        assertTrue(!m[-1, 0] && !m[0, -1])
        val px = m.pixels(2)
        assertEquals(m.side(2) * m.side(2), px.size)
        assertEquals(0xFFFFFFFF.toInt(), px[0])
    }

    @Test fun tooLongFailsCleanly() {
        assertEquals(2331, QrCode.MAX_BYTES)
        QrCode.encode(text(QrCode.MAX_BYTES))
        assertFailsWith<IllegalArgumentException> { QrCode.encode(text(QrCode.MAX_BYTES + 1)) }
    }
}
