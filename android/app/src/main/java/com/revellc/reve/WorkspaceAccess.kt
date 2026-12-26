package com.revellc.reve

import org.json.JSONObject

private fun JSONObject.strings(key: String): List<String> =
    optJSONArray(key)?.let { values -> List(values.length(), values::getString) }.orEmpty()

data class Actor(val id: String, val role: String, val properties: List<String>, val jobs: List<String>,
                 val conversations: List<String>, val spending: List<String>)

// Membership is a routing hint only. The server authorizes the actor and record on every request.
data class WorkspaceAccess(val snapshot: String) {
    private val json = JSONObject(snapshot)
    val sections = json.strings("sections")
    val favorites = json.strings("favorites")
    val actors = json.rows("profiles").map {
        Actor(it.getString("id"), it.getString("role"), it.strings("properties"), it.strings("jobs"),
            it.strings("conversations"), it.strings("spending"))
    }
    fun actor(role: String) = actors.find { it.role == role }

    fun resolve(page: Page, previous: Account): Actor? {
        val admin = actor("manager")
        val owner = actor("owner")
        val worker = actor("worker")
        val inspector = actor("inspector")
        fun property(id: String) = admin?.takeIf { id in it.properties } ?: owner?.takeIf { id in it.properties }
        fun job(id: String) = worker?.takeIf { id in it.jobs } ?: admin?.takeIf { id in it.jobs }
            ?: owner?.takeIf { id in it.jobs }
        val current = actors.find { it.id == previous.id }
        return when (page) {
            Page.Supplies -> admin ?: worker
            Page.Claims -> worker
            Page.Jobs -> worker ?: admin ?: owner
            is Page.JobDetails -> if (page.review) admin else job(page.id) ?: current
            is Page.GuestHandover -> job(page.checkinId)
            Page.Properties -> admin ?: owner
            is Page.PropertyDetails -> property(page.id)
            is Page.PropertyJobs -> property(page.id)
            is Page.PropertyActivity -> property(page.id)
            Page.Finance -> admin ?: owner
            Page.Statement, Page.Notifications, is Page.NotificationPreferences,
            is Page.NotificationTarget, is Page.ApprovalRules -> owner
            Page.Inspections, Page.Findings -> inspector ?: admin ?: worker ?: owner
            Page.Chat -> admin ?: worker ?: owner ?: inspector
            is Page.ChatThread -> listOfNotNull(worker, admin, owner).find { page.id in it.conversations } ?: current
            Page.Spending -> owner ?: admin
            is Page.SpendingDetails -> owner?.takeIf { page.id in it.spending } ?: admin ?: owner
            is Page.NewSpendingRequest, Page.JobProfiles, Page.ChecklistTemplates, Page.ScheduleProperty,
            is Page.ScheduleJob, is Page.PropertyChecklist, Page.Invitations, is Page.Automation,
            is Page.NewIncomeReceipt, is Page.GuestMessages -> admin
            is Page.Stays -> property(page.property) ?: current?.takeIf { it.role in listOf("manager","owner") } ?: admin ?: owner
            else -> current
        } ?: actors.firstOrNull()
    }
}

internal fun Account.withAccess(access: WorkspaceAccess) = copy(
    access = access, roles = access.actors.map { it.role }
)

internal fun Account.includes(profile: String): Boolean =
    access?.actors?.any { it.id == profile } ?: (id == profile)

internal val Account.ownerId get() = access?.actor("owner")?.id ?: id

// Keep one row per check. A return needs its worker, while an open or
// corrected assignment needs its inspector. An owner sees filtered history.
internal fun mergeInspections(queues: List<Pair<Actor, JSONObject>>): JSONObject {
    val result = JSONObject()
    val rows = linkedMapOf<String, JSONObject>()
    fun rank(row: JSONObject): Int {
        val reviewer = if (row.getString("state") == "returned") "worker" else "inspector"
        return when (row.getString("actorRole")) {
            reviewer -> 3
            "manager" -> 2
            "owner" -> 0
            else -> 1
        }
    }
    for ((actor, queue) in queues) {
        if (actor.role == "manager") result.put("people", queue.optJSONArray("people"))
        for (check in queue.rows("records")) {
            val id = check.getString("id")
            check.put("actorRole", actor.role).put("actorId", actor.id)
            val old = rows[id]
            if (old == null || rank(check) > rank(old)) rows[id] = check
        }
    }
    return result.put("records", org.json.JSONArray(rows.values))
}
