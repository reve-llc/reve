package com.revellc.reve

import android.net.Uri

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URI

private const val API_ROOT = "/api/v1"

data class Account(val id: String, val name: String, val role: String, val roles: List<String> = listOf(role), val access: WorkspaceAccess? = null) {
    val workspaceName: String get() = workspaceName(role)
}

internal fun workspaceName(role: String): String = when (role) {
    "manager" -> "Admin workspace"
    "inspector" -> "Inspector workspace"
    "owner" -> "Owner workspace"
    else -> "Worker workspace"
}

internal fun JSONObject.account(): Account {
    val role = getString("role")
    val roles = optJSONArray("roles")
    return Account(getString("id"), getString("name"), role,
        roles?.let { List(it.length(), it::getString) } ?: listOf(role), optString("access").takeIf { it.isNotBlank() }?.let(::WorkspaceAccess))
}

data class Property(val id: String, val name: String, val accessInstructions: String)
data class Job(
    val id: String,
    val title: String,
    val propertyId: String,
    val propertyName: String,
    val accessInstructions: String,
    val workerName: String,
    val schedule: JobSchedule?,
    val checklist: AssignedChecklist?,
    val workState: String?,
    val pickList: List<SupplyItem>,
    val openClaims: Int,
    val sourceClaimJobId: String?,
    val checkoutAccessMethod: String?,
    val checkinMode: String?,
    val entryGate: EntryGate?,
    val linkedCleaningJobs: List<LinkedTurnoverJob>,
    val linkedCheckinJobs: List<LinkedTurnoverJob>,
    val task: Boolean = false, val automatic: Boolean = false, val unassigned: Boolean = false
)
data class EntryGate(val state: String, val requirement: String, val releasedBy: String?, val prerequisiteJobId: String?)
data class LinkedTurnoverJob(val id: String, val title: String)

internal fun JSONObject.readEntryGate(): EntryGate? = optJSONObject("entryGate")?.let { gate ->
    EntryGate(gate.getString("state"), gate.optString("requirement", "checkout"), gate.optString("releasedBy").ifBlank { null },
        gate.optString("prerequisiteJobId").ifBlank { null })
}

data class SignIn(val account: Account, val token: String)
data class DeviceAccount(val id: String, val name: String, val role: String, val propertyId: String, val status: String)
data class Invitation(val token: String, val expiresAt: String, val account: DeviceAccount? = null)

private fun JSONObject.deviceAccount() = DeviceAccount(
    getString("id"), getString("name"), getString("role"), getString("propertyId"), getString("status")
)

class ApiError(val status: Int, message: String, val code: String? = null, val params: JSONObject? = null) : IOException(message)

class ReveApi(private val baseUrl: String = BuildConfig.API_URL, private val actor: String? = null) {
    internal suspend fun records(token: String, finance: Boolean, changes: JSONObject? = null) =
        JSONObject(request(if (finance) "/finance" else "/inspections", token,
            if (changes == null) "GET" else "POST", changes))

    private suspend fun request(
        path: String,
        token: String? = null,
        method: String = "GET",
        body: JSONObject? = null,
        upload: File? = null,
        download: File? = null,
        claimNote: String? = null,
        profile: String? = null,
        readImage: ((java.io.InputStream) -> Unit)? = null
    ): String = withContext(Dispatchers.IO) {
        if (baseUrl.isBlank()) {
            throw IOException("The workspace address is unavailable in this build.")
        }
        val target = URI(baseUrl + API_ROOT + path)
        val connection = target.toURL().openConnection() as HttpURLConnection
        try {
            connection.requestMethod = method
            connection.instanceFollowRedirects = false
            connection.connectTimeout = 10_000
            connection.readTimeout = 15_000
            connection.setRequestProperty("Accept", if (download == null && readImage == null) "application/json" else "*/*")
            if (actor != null && token != null && !path.startsWith("/session") && !path.startsWith("/workspace")) {
                connection.setRequestProperty("X-Reve-Context", actor)
                connection.setRequestProperty("X-Reve-Profile", actor)
            }
            profile?.let {
                connection.useCaches = false
                connection.setRequestProperty("X-Reve-Profile", it)
            }
            token?.let { connection.setRequestProperty("Authorization", "Bearer $it") }
            claimNote?.let { connection.setRequestProperty("X-Reve-Claim-Note", Uri.encode(it)) }
            if (body != null) {
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", "application/json")
                connection.outputStream.use { it.write(body.toString().toByteArray(Charsets.UTF_8)) }
            }
            if (upload != null) {
                connection.doOutput = true
                connection.readTimeout = 120_000
                connection.setRequestProperty("Content-Type", "application/octet-stream")
                connection.setFixedLengthStreamingMode(upload.length())
                upload.inputStream().use { source -> connection.outputStream.use { source.copyTo(it) } }
            }
            val status = connection.responseCode
            if (status !in 200..299) {
                val detail = connection.errorStream?.bufferedReader()?.use { it.readText() }
                val problem = runCatching { JSONObject(detail.orEmpty()) }.getOrNull()
                val message = problem?.optString("error")?.takeIf { it.isNotBlank() }
                val code = problem?.optString("code")
                val feedback = when (code) {
                    "invalid_credentials" -> "Incorrect email or password."
                    "not_found" -> "Record not found."
                    "workspace_changed" -> "Reload your current workspace."
                    "listing_changed" -> "The listing changed. Compare the latest revision before continuing."
                    else -> message ?: "Could not load this page. Try again."
                }
                throw ApiError(status, feedback, code, problem?.optJSONObject("params"))
            }
            when {
                status == 204 -> ""
                readImage != null -> {
                    connection.inputStream.use(readImage)
                    ""
                }
                download != null -> {
                    connection.inputStream.use { source -> download.outputStream().use { source.copyTo(it) } }
                    ""
                }
                else -> connection.inputStream.bufferedReader().use { it.readText() }
            }
        } finally {
            connection.disconnect()
        }
    }

    internal suspend fun stock(token: String, path: String, command: JSONObject?): String =
        request(path, token, if (command == null) "GET" else "POST", command)

    internal suspend fun stockPhoto(token: String, id: String): android.graphics.Bitmap {
        var image: android.graphics.Bitmap? = null
        request("/stock/photos/$id", token, readImage = { image = readPhoto(it) })
        return image ?: throw IOException("Could not read the photo.")
    }

    internal suspend fun bookings(token: String, profile: String, path: String) =
        JSONObject(request("/booking/$path", token, profile = profile))

    internal suspend fun casePhoto(token: String, profile: String, path: String): android.graphics.Bitmap {
        var bitmap: android.graphics.Bitmap? = null
        request("/booking/cases/$path", token, profile = profile, readImage = { stream ->
            bitmap = readPhoto(stream)
        })
        return bitmap ?: throw IOException("Could not read photo.")
    }

    suspend fun signIn(email: String, password: String): SignIn {
        val payload = JSONObject().put("email", email).put("password", password)
        val result = JSONObject(request("/native/session", method = "POST", body = payload))
        return SignIn(result.getJSONObject("user").account(), result.getString("token"))
    }

    suspend fun session(token: String): Account =
        JSONObject(request("/session", token)).getJSONObject("user").account()

    suspend fun access(token: String) = WorkspaceAccess(request("/workspace", token))

    suspend fun favorites(token: String, sections: List<String>) =
        WorkspaceAccess(request("/workspace/favorites", token, "PUT", JSONObject().put("favorites", JSONArray(sections))))

    suspend fun workspaceProperties(token: String) =
        JSONArray(request("/workspace/properties", token)).records { property(it) }

    suspend fun workspaceJobs(token: String) =
        JSONArray(request("/workspace/jobs", token)).records { job(it) }

    suspend fun signOut(token: String) {
        request("/session", token, method = "DELETE")
    }

    internal suspend fun conversations(token: String): List<Conversation> =
        JSONArray(request("/workspace/conversations", token)).records(::conversation)

    internal suspend fun conversation(token: String, id: String): Conversation =
        conversation(JSONObject(request("/conversations/$id", token)))

    internal suspend fun openChat(token: String, draft: JSONObject): Pair<Conversation, ChatReference?> {
        val response = JSONObject(request("/conversations", token, "POST", draft))
        return conversation(response.getJSONObject("conversation")) to response.optJSONObject("reference")?.let(::chatReference)
    }

    internal suspend fun chatMessages(token: String, id: String, before: Long? = null): ChatPage {
        val cursor = before?.let { "?before=$it" }.orEmpty()
        val response = JSONObject(request("/conversations/$id/messages$cursor", token))
        return ChatPage(response.getJSONArray("messages").records(::chatMessage), response.getBoolean("hasEarlier"))
    }

    internal suspend fun sendChatMessage(token: String, id: String, draft: JSONObject): ChatMessage =
        chatMessage(JSONObject(request("/conversations/$id/messages", token, "POST", draft)))

    internal suspend fun readChat(token: String, id: String, through: Long) {
        request("/conversations/$id/read", token, "PUT", JSONObject().put("through", through))
    }

    private fun conversation(value: JSONObject) = Conversation(
        value.getString("id"), value.getString("propertyName"), value.optString("jobId", "").ifBlank { null },
        value.getString("subject"), value.getInt("unreadCount")
    )

    private fun chatReference(value: JSONObject) = ChatReference(
        value.getString("kind"), value.getString("id"), value.getString("label"),
        value.optString("jobId", "").ifBlank { null }
    )

    private fun chatMessage(value: JSONObject) = ChatMessage(
        value.getString("id"), value.getLong("sequence"), value.getString("authorId"),
        value.getString("author"), value.getString("text"), value.getString("createdAt"),
        value.optJSONObject("reference")?.let(::chatReference)
    )

    internal suspend fun notifications(token: String): List<WorkspaceNotification> =
        JSONArray(request("/notifications", token)).records(::workspaceNotification)

    internal suspend fun notification(token: String, id: String): WorkspaceNotification =
        workspaceNotification(JSONObject(request("/notifications/$id", token)))

    internal suspend fun readNotification(token: String, id: String) {
        request("/notifications/$id/read", token, method = "PUT")
    }

    internal suspend fun notificationPreferences(token: String, propertyId: String): NotificationPreferences =
        notificationPreferences(JSONObject(request("/properties/$propertyId/notification-preferences", token)))

    internal suspend fun saveNotificationPreferences(
        token: String, propertyId: String, draft: JSONObject
    ): NotificationPreferences = notificationPreferences(JSONObject(
        request("/properties/$propertyId/notification-preferences", token, "PUT", draft)
    ))

    private fun workspaceNotification(value: JSONObject) = WorkspaceNotification(
        value.getString("id"), value.getString("kind"), value.getString("propertyName"),
        value.getString("recordId"), value.getString("title"), value.getString("createdAt"), value.has("readAt"),
        value.optString("conversationId", "").ifBlank { null }
    )

    private fun notificationPreferences(value: JSONObject) = NotificationPreferences(
        value.getBoolean("incomeEnabled"), ServiceAlerts.entries.first { it.key == value.getString("serviceMode") },
        value.getJSONArray("serviceTypes").let { types -> List(types.length(), types::getString) },
        value.getJSONArray("availableServiceTypes").let { types -> List(types.length(), types::getString) }
    )

    suspend fun registerPush(token: String, installationId: String) {
        request("/push-device", token, "PUT", JSONObject().put("installationId", installationId))
    }

    suspend fun removePush(token: String) {
        request("/push-device", token, method = "DELETE")
    }

    suspend fun join(code: String): SignIn {
        val result = JSONObject(request("/native/session/invitation", method = "POST", body = JSONObject().put("token", code)))
        return SignIn(result.getJSONObject("user").account(), result.getString("token"))
    }

    suspend fun deviceAccounts(token: String): List<DeviceAccount> =
        JSONArray(request("/device-accounts", token)).records { it.deviceAccount() }

    suspend fun createDevice(token: String, name: String, role: String, property: Property): Invitation {
        val body = JSONObject().put("name", name).put("role", role).put("propertyId", property.id)
        return deviceInvitation(request("/device-accounts", token, "POST", body))
    }

    suspend fun replaceDevice(token: String, id: String) =
        deviceInvitation(request("/device-accounts/$id/invitation", token, "POST"))

    private fun deviceInvitation(response: String): Invitation = JSONObject(response).run {
        Invitation(getString("token"), getString("expiresAt"), getJSONObject("account").deviceAccount())
    }

    suspend fun revokeDevice(token: String, id: String) {
        request("/device-accounts/$id/access", token, "DELETE")
    }

    suspend fun acceptInvitation(code: String, name: String, password: String) {
        val body = JSONObject().put("token", code).put("name", name).put("password", password)
        request("/invitations/accept", method = "POST", body = body)
    }

    suspend fun invite(token: String, email: String, role: String, property: Property): Invitation {
        val body = JSONObject().put("email", email).put("role", role).put("propertyId", property.id)
        val result = JSONObject(request("/invitations", token, "POST", body))
        return Invitation(result.getString("token"), result.getString("expiresAt"))
    }

    suspend fun properties(token: String): List<Property> =
        JSONArray(request("/properties", token)).records { property(it) }

    suspend fun property(token: String, id: String): Property =
        property(JSONObject(request("/properties/$id", token)))

    internal suspend fun propertyActivity(token: String, id: String): List<PropertyActivityEntry> =
        JSONArray(request("/properties/$id/activity", token)).records {
            when (it.getString("kind")) {
                "income_received" -> PropertyActivityEntry.Receipt(it.getString("id"), it.readReceiptValues(), it.getInt("version"))
                "service_completed" -> PropertyActivityEntry.CompletedService(
                    it.getString("id"), it.getString("title"), it.getString("serviceType"), it.getString("completedAt")
                )
                else -> throw IOException("Unknown property activity.")
            }
        }

    internal suspend fun incomeReceipt(token: String, id: String): IncomeReceipt =
        readIncomeReceipt(JSONObject(request("/income-receipts/$id", token)))

    internal suspend fun recordIncome(token: String, propertyId: String, draft: JSONObject): IncomeReceipt =
        readIncomeReceipt(JSONObject(request("/properties/$propertyId/income-receipts", token, "POST", draft)))

    internal suspend fun correctIncome(token: String, id: String, draft: JSONObject): IncomeReceipt =
        readIncomeReceipt(JSONObject(request("/income-receipts/$id/corrections", token, "POST", draft)))

    private fun readIncomeReceipt(value: JSONObject) = IncomeReceipt(
        value.getString("id"), value.getString("propertyId"), value.getString("propertyName"), value.getInt("version"),
        value.readReceiptValues(), value.getJSONArray("history").records {
            IncomeRevision(it.readReceiptValues(), it.getString("actor"), it.optString("reason"), it.getString("recordedAt"))
        }
    )

    suspend fun jobs(token: String, propertyId: String? = null): List<Job> {
        val query = propertyId?.let { "?propertyId=$it" }.orEmpty()
        return JSONArray(request("/jobs$query", token)).records { job(it) }
    }

    internal suspend fun spendingRequests(token: String): List<SpendingRequest> =
        JSONArray(request("/workspace/spending-requests", token)).records(::spendingRequest)

    internal suspend fun approvalRules(token: String, propertyId: String): List<ApprovalRule> =
        JSONArray(request("/properties/$propertyId/approval-rules", token)).records(::approvalRule)

    internal suspend fun saveApprovalRule(token: String, propertyId: String, draft: JSONObject): ApprovalRule =
        approvalRule(JSONObject(request("/properties/$propertyId/approval-rules", token, "PUT", draft)))

    internal suspend fun removeApprovalRule(token: String, propertyId: String, ruleId: String) {
        request("/properties/$propertyId/approval-rules/$ruleId", token, "DELETE")
    }

    private fun approvalRule(value: JSONObject) = ApprovalRule(
        value.getString("id"), value.getString("currency"), value.optString("category"), value.getString("limit")
    )

    internal suspend fun spendingRequest(token: String, id: String): SpendingRequest =
        spendingRequest(JSONObject(request("/spending-requests/$id", token)))

    internal suspend fun createSpendingRequest(token: String, body: JSONObject): SpendingRequest =
        spendingRequest(JSONObject(request("/spending-requests", token, "POST", body)))

    internal suspend fun decideSpending(token: String, id: String, body: JSONObject): SpendingRequest =
        spendingRequest(JSONObject(request("/spending-requests/$id/decision", token, "POST", body)))

    private fun spendingRequest(value: JSONObject) = SpendingRequest(
        value.getString("id"), value.getString("propertyName"), value.getString("category"),
        value.getString("amount"), value.getString("currency"), value.getString("reason"), value.optString("quote"),
        value.optString("jobId"), value.optString("jobTitle"), value.optString("sourceClaimId"), value.getString("status"),
        value.getJSONArray("history").records {
            SpendingEvent(it.getString("kind"), it.getString("actor"), it.optString("note"), it.getString("at"))
        },
        value.optJSONObject("approvalEvaluation")?.let {
            ApprovalEvaluation(it.optString("category"), it.getString("limit"), it.getString("outcome"))
        }, value.optBoolean("workerPurchase")
    )

    suspend fun jobRecord(token: String, id: String) =
        JSONObject(request("/jobs/$id", token))

    suspend fun workRecord(token: String, id: String) =
        JSONObject(request("/jobs/$id/work", token))

    internal suspend fun sendOperation(token: String, operation: PendingOperation, file: File? = null): JSONObject {
        val path = "/jobs/${operation.jobId}"
        operation.visitAt?.let { at ->
            val body = JSONObject().put("operationId", operation.id).put("kind", operation.kind).put("at", at)
            return JSONObject(request("$path/visit", token, "POST", body))
        }
        operation.supplyAction?.let { action ->
            if (operation.hasUpload) {
                val target = Uri.parse("$path/supplies/photo/${operation.id}").buildUpon()
                    .appendQueryParameter("kind", operation.kind)
                if (operation.kind == "receipt") {
                    listOf("claimId", "amount", "currency").forEach { key ->
                        target.appendQueryParameter(key, action.getString(key))
                    }
                    val quantities = action.getJSONArray("picked")
                    for (i in 0 until quantities.length()) target.appendQueryParameter("quantity", quantities.getInt(i).toString())
                } else {
                    target.appendQueryParameter("blocksReadiness", action.optBoolean("blocksReadiness").toString())
                }
                return JSONObject(request(target.build().toString(), token, "PUT", upload = requireNotNull(file),
                    claimNote = action.optString("note").takeIf(String::isNotBlank)))
            }
            val body = JSONObject(action.toString()).put("operationId", operation.id).put("kind", operation.kind)
            return JSONObject(request("$path/supplies", token, "POST", body))
        }
        if (operation.kind == "evidence" || operation.kind == "capture") {
            val target = "$path/work/evidence/${operation.id}?attempt=${operation.attempt}&step=${operation.step}"
            val advance = if (operation.kind == "capture") "&advance=true" else ""
            return JSONObject(request(target + advance, token, "PUT", upload = requireNotNull(file)))
        }
        val body = JSONObject().put("operationId", operation.id).put("attempt", operation.attempt)
            .put("kind", operation.kind).put("step", operation.step).put("note", operation.note).put("reportId", operation.reportId)
        return JSONObject(request("$path/work", token, "POST", body))
    }

    suspend fun selectReference(token: String, jobId: String, positions: List<String>): JSONObject =
        JSONObject(request("/jobs/$jobId/work/reference", token, "PUT", JSONObject().put("positions", JSONArray(positions))))

    suspend fun reference(token: String, jobId: String, mediaId: String, file: File) {
        request("/jobs/$jobId/work/reference/$mediaId", token, download = file)
    }

    suspend fun evidence(token: String, mediaId: String, file: File) {
        request("/media/$mediaId", token, download = file)
    }

    internal suspend fun profiles(token: String) =
        JSONArray(request("/job-profiles", token)).records(::JobProfile)

    internal suspend fun profileWorkers(token: String) =
        JSONArray(request("/job-profiles/workers", token)).records { PropertyWorker(it.getString("id"), it.getString("name")) }

    internal suspend fun saveProfile(token: String, profile: JobProfile) =
        JobProfile(JSONObject(request("/job-profiles", token, "PUT", profile.json())))

    internal suspend fun automation(token: String, id: String, body: JSONObject? = null) =
        JSONObject(request("/properties/$id/automation", token, if (body == null) "GET" else "PUT", body))

    internal suspend fun assign(token: String, id: String, worker: String) =
        job(JSONObject(request("/jobs/$id/assignment", token, "PUT", JSONObject().put("workerId", worker))))

    suspend fun templates(token: String): List<ChecklistVersion> =
        JSONArray(request("/checklist-templates", token)).records(::checklist)

    suspend fun saveTemplate(token: String, previous: ChecklistVersion?, title: String, service: String,
                             steps: List<ChecklistStep>): ChecklistVersion {
        val body = JSONObject().put("steps", JSONArray(steps.map(::stepRecord)))
        val path = if (previous == null) {
            body.put("title", title).put("serviceType", service)
            "/checklist-templates"
        } else {
            body.put("previousVersion", previous.version)
            "/checklist-templates/${previous.templateId}/versions"
        }
        return checklist(JSONObject(request(path, token, "POST", body)))
    }

    suspend fun propertyWorkers(token: String, propertyId: String): List<PropertyWorker> =
        JSONArray(request("/properties/$propertyId/workers", token)).records {
            PropertyWorker(it.getString("id"), it.getString("name"))
        }

    suspend fun propertySettings(token: String, propertyId: String, service: String): PropertyChecklistSettings =
        settings(JSONObject(request("/properties/$propertyId/checklist-settings/$service", token)))

    suspend fun savePropertySettings(token: String, propertyId: String, service: String,
                                     value: PropertyChecklistSettings): PropertyChecklistSettings {
        val body = JSONObject().put("instructions", value.instructions)
            .put("problemSpots", JSONArray(value.problemSpots))
            .put("evidenceSteps", JSONArray(value.evidenceSteps.map(::stepRecord)))
            .put("supplies", JSONArray(value.supplies.map(SupplyItem::json)))
            .put("fulfillment", value.fulfillment?.json())
            .put("accessInstructions", value.accessInstructions)
        return settings(JSONObject(request("/properties/$propertyId/checklist-settings/$service", token, "PUT", body)))
    }

    suspend fun scheduleJob(token: String, value: JobDraft): Job {
        val body = JSONObject().put("title", value.title).put("propertyId", value.propertyId)
            .put("workerId", value.workerId).put("checklistVersionId", value.checklistVersionId)
            .put("accessStart", value.accessStart).put("accessEnd", value.accessEnd)
            .put("sourceClaimId", value.sourceClaimId)
            .put("checkoutAccessMethod", value.checkoutAccessMethod)
            .put("checkinMode", value.checkinMode)
            .put("prerequisiteJobId", value.prerequisiteJobId)
        if (value.instructions != null) body.put("kind", "task").put("instructions", value.instructions)
        if (value.scheduledAt != null) body.put("scheduledAt", value.scheduledAt)
        else body.put("guestArrivalAt", value.guestArrivalAt).put("leadMinutes", value.leadMinutes)
        return job(JSONObject(request("/jobs", token, "POST", body)))
    }

    private fun property(value: JSONObject) = Property(
        value.getString("id"), value.getString("name"), value.getString("accessInstructions")
    )

    internal fun job(value: JSONObject) = Job(
        value.getString("id"), value.getString("title"), value.getString("propertyId"),
        value.getString("propertyName"), value.getString("accessInstructions"), value.getString("workerName"),
        value.optJSONObject("schedule")?.let { schedule ->
            JobSchedule(
                schedule.getString("accessStart"), schedule.getString("accessEnd"),
                schedule.optString("scheduledAt").ifBlank { null },
                schedule.optString("dueAt").ifBlank { null },
                schedule.optString("guestArrivalAt").ifBlank { null }
            )
        },
        value.optJSONObject("checklist")?.let { assigned ->
            AssignedChecklist(
                checklist(assigned), assigned.getString("propertyInstructions"),
                assigned.getJSONArray("problemSpots").strings()
            )
        },
        value.optString("workState").ifBlank { null },
        value.optJSONArray("pickList")?.records(::SupplyItem).orEmpty(),
        value.optInt("openClaims"),
        value.optString("sourceClaimJobId").ifBlank { null },
        value.optString("checkoutAccessMethod").ifBlank { null },
        value.optString("checkinMode").ifBlank { null },
        value.readEntryGate(),
        value.linkedJobs("linkedCleaningJobs"),
        value.linkedJobs("linkedCheckinJobs"), value.optString("kind") == "task",
        value.optBoolean("automatic"), value.optBoolean("unassigned")
    )

    private fun JSONObject.linkedJobs(key: String) = optJSONArray(key)?.records { link ->
        LinkedTurnoverJob(link.getString("id"), link.getString("title"))
    }.orEmpty()

    private fun checklist(value: JSONObject) = ChecklistVersion(
        value.getString("id"), value.getString("templateId"), value.getString("title"),
        value.getString("serviceType"), value.getInt("version"),
        value.getJSONArray("steps").records(::step)
    )

    private fun settings(value: JSONObject) = PropertyChecklistSettings(
        value.getString("instructions"), value.getJSONArray("problemSpots").strings(),
        value.optJSONArray("evidenceSteps")?.records(::step).orEmpty(),
        value.optJSONArray("supplies")?.records(::SupplyItem).orEmpty(),
        value.optJSONObject("fulfillment")?.let(::FulfillmentPolicy),
        value.optString("accessInstructions").takeUnless { value.isNull("accessInstructions") }
    )

    private fun step(value: JSONObject) = ChecklistStep(
        value.getString("title"), value.getString("instructions"),
        value.optJSONArray("requiredEvidence")?.strings().orEmpty(), value.optBoolean("preEntry"), value.optString("position")
    )

    private fun stepRecord(value: ChecklistStep) =
        JSONObject().put("title", value.title).put("instructions", value.instructions)
            .put("requiredEvidence", JSONArray(value.requiredEvidence)).put("preEntry", value.preEntry).put("position", value.position)

    private fun JSONArray.strings(): List<String> = List(length()) { getString(it) }

    private fun <T> JSONArray.records(decode: (JSONObject) -> T): List<T> =
        List(length()) { decode(getJSONObject(it)) }
}
