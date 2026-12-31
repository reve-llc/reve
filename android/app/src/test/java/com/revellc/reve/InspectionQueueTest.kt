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
import java.util.Locale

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

    @Test fun changingLocalePreservesPendingWorkOnDisk() {
        val original = Locale.getDefault()
        val step = PendingOperation("job", 1, "step", step = 2, evidenceKind = "photo", note = "Settings")
        val queue = temp.newFile().apply { writeText(step.json().toString()) }
        val finding = File(temp.root, "pending")
        val payload = JSONObject().put("operation", "id").put("severity", "major").put("note", "أصل")
        val photo = temp.newFile().apply { writeBytes(byteArrayOf(1, 2, 3)) }
        saveFinding(finding, payload, photo)
        try {
            for (tag in listOf("ar", "ja", "de", "zh-Hant")) {
                Locale.setDefault(Locale.forLanguageTag(tag))
                val restored = PendingOperation(JSONObject(queue.readText()))
                assertEquals(step, restored)
                assertTrue(restored.hasUpload)
                assertTrue(ApiError(409, "Hold", "workday_hold").retrySync())
                val saved = JSONObject(finding.readText())
                assertEquals("major", saved.getString("severity"))
                assertEquals("أصل", saved.getString("note"))
                assertArrayEquals(byteArrayOf(1, 2, 3), Base64.getDecoder().decode(saved.getString("photo")))
            }
            assertTrue(acknowledgeFinding(finding, payload))
        } finally {
            Locale.setDefault(original)
        }
    }

    @Test fun missingCaptureCannotQueueATextOnlyFinding() {
        val pending = File(temp.root, "draft")
        assertThrows(IOException::class.java) {
            saveFinding(pending, JSONObject().put("operation", "id"), File(temp.root, "missing"))
        }
        assertFalse(pending.exists())
    }
}
