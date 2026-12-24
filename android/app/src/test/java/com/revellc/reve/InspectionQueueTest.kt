package com.revellc.reve

import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File
import java.io.IOException
import java.io.RandomAccessFile
import java.util.Base64

class InspectionQueueTest {
    @get:Rule val temp = TemporaryFolder()

    @Test fun onlyLargePhotosNeedReduction() {
        val photo = temp.newFile()
        val limit = 8L * 1024 * 1024
        RandomAccessFile(photo, "rw").use { it.setLength(limit) }
        assertEquals(limit, inspectionJpeg(photo) { error("Unexpected resize") }.size.toLong())
        photo.appendBytes(byteArrayOf(1))
        val reduced = byteArrayOf(1, 2, 3)
        assertArrayEquals(reduced, inspectionJpeg(photo) { reduced })
        assertThrows(IOException::class.java) { inspectionJpeg(photo) { it.readBytes() } }
    }

    @Test fun oldAcknowledgementCannotDeleteNewEvidence() {
        val pending = File(temp.root, "profile/inspection")
        val first = JSONObject().put("operation", "first")
        val second = JSONObject().put("operation", "second")
        val photo = temp.newFile()
        val bytes = byteArrayOf(0, 1, 2, 3)
        photo.writeBytes(bytes)
        saveFinding(pending, first, photo)
        assertFalse(photo.exists())
        val retry = JSONObject(pending.readText())
        assertArrayEquals(bytes, Base64.getDecoder().decode(retry.getString("photo")))
        assertThrows(IOException::class.java) { saveFinding(pending, second, null) }
        assertTrue(acknowledgeFinding(pending, first))
        saveFinding(pending, second, null)
        assertFalse(acknowledgeFinding(pending, retry))
        assertEquals("second", JSONObject(pending.readText()).getString("operation"))
        assertTrue(acknowledgeFinding(pending, second))
        assertFalse(acknowledgeFinding(pending, second))
        assertFalse(pending.exists())
    }

    @Test fun missingCaptureCannotQueueATextOnlyFinding() {
        val pending = File(temp.root, "draft")
        assertThrows(IOException::class.java) {
            saveFinding(pending, JSONObject().put("operation", "id"), File(temp.root, "missing"))
        }
        assertFalse(pending.exists())
    }
}
