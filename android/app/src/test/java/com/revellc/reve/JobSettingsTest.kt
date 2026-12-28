package com.revellc.reve

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class JobSettingsTest {
    @Test fun checklistChangesOmitUnchangedPropertyFields() {
        val policy = FulfillmentPolicy("capped_purchase", "Closet", listOf("soap"), "10.00", "USD")
        val old = PropertyChecklistSettings("Check", emptyList(), fulfillment = policy, accessInstructions = "Front door")
        val edited = old.copy(instructions = "Check the lights").changesFrom(old)
        assertEquals("Check the lights", edited.instructions)
        assertNull(edited.fulfillment)
        assertNull(edited.accessInstructions)

        val entry = old.copy(accessInstructions = "").changesFrom(old)
        assertEquals("", entry.accessInstructions)
        assertNull(entry.fulfillment)

        val storage = old.copy(fulfillment = FulfillmentPolicy()).changesFrom(old)
        assertEquals("storage_only", storage.fulfillment?.mode)
        assertNull(storage.accessInstructions)
    }

    @Test fun reviewKeepsItsOriginalReport() {
        val review = PendingOperation("job", 1, "resume", note = "Ready", reportId = "71")
        assertEquals(review, PendingOperation(review.json()))
        assertNull(PendingOperation(review.copy(reportId = null).json()).reportId)
    }
}
