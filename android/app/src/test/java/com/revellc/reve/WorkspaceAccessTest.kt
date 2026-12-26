package com.revellc.reve

import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class WorkspaceAccessTest {
    private val access = WorkspaceAccess("""
        {"sections":["jobs","finance","inspections"],"favorites":["finance","jobs"],"profiles":[
          {"id":"worker","role":"worker","properties":["a"],"jobs":["assigned"],"conversations":["team"]},
          {"id":"manager","role":"manager","properties":["b"],"jobs":["other"],"conversations":["property"]},
          {"id":"owner","role":"owner","properties":["a","b"],"jobs":["assigned","other"],"spending":["pending"]},
          {"id":"inspector","role":"inspector","properties":["b"]}
        ]}
    """.trimIndent())
    private val login = Account("worker","Sample","worker").withAccess(access)

    @Test fun choosesActorForRecordAndOperation() {
        val examples = mapOf(
            Page.JobDetails("assigned") to "worker", Page.JobDetails("other") to "manager",
            Page.PropertyDetails("a") to "owner", Page.PropertyDetails("b") to "manager",
            Page.SpendingDetails("pending") to "owner", Page.NewSpendingRequest() to "manager",
            Page.ChatThread("team") to "worker", Page.ChatThread("property") to "manager",
            Page.Supplies to "manager", Page.Inspections to "inspector", Page.Notifications to "owner"
        )
        examples.forEach { (page, expected) -> assertEquals(expected, access.resolve(page, login)?.id) }
        assertEquals(listOf("finance","jobs"), access.favorites)
    }

    @Test fun offlineOriginMustStillBeLinkedEvenForTheLoginProfile() {
        assertTrue(login.includes("inspector"))
        assertFalse(login.includes("someone-else"))
        val revoked = login.withAccess(WorkspaceAccess("""{"profiles":[]}"""))
        assertFalse(revoked.includes("inspector"))
        assertFalse(revoked.includes("worker"))
    }

    @Test fun onlyPostStartStockUpdatesCanBeSavedOffline() {
        listOf("start", "claim", "assign", "confirm", "declare", "purchase", "authorize").forEach {
            assertFalse(offlineStockAction(it))
        }
        listOf("collect", "depart", "deliver", "place").forEach { assertTrue(offlineStockAction(it)) }
    }

    @Test fun mergedFindingsRetainTheirOwnActor() {
        fun queue() = JSONObject("""{"records":[{"id":"a","state":"assigned"},{"id":"b","state":"returned"}]}""")
        val rows = mergeInspections(access.actors.map { it to queue() }).rows("records")
        assertEquals(listOf("inspector","worker"), rows.map { it.getString("actorId") })
    }
}
