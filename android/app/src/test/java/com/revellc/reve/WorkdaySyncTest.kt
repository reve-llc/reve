package com.revellc.reve

import org.junit.Assert.*
import org.junit.Test

class WorkdaySyncTest {
    @Test fun onlyTemporaryConflictsRetry() {
        assertTrue(ApiError(409, "Confirm cash", "workday_hold").retrySync())
        assertFalse(ApiError(409, "This visit has already been recorded.").retrySync())
        assertFalse(ApiError(403, "Access changed").retrySync())
        assertTrue(ApiError(503, "Try again later").retrySync())
    }

    @Test fun earlierWorkdayErrorsResumeWithTheOriginalVisit() {
        val arrival = PendingOperation("job", 1, "arrival", visitAt = "2026-05-01T12:00:00.123Z")
        for (reason in listOf(
            "Start your working day. Confirm pocket money online in Supplies before working.",
            "A cash difference needs independent Admin review before you continue."
        )) {
            assertTrue(ApiError(409, reason).retrySync())
            assertEquals(arrival, PendingOperation(arrival.copy(error = reason).json()))
        }
        val failed = arrival.copy(error = "This visit has already been recorded.")
        assertEquals(failed, PendingOperation(failed.json()))
    }
}
