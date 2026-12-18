package com.revellc.reve

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URI

private const val API_ROOT = "/api/v1"

data class Account(val name: String, val role: String) {
    val workspaceName: String
        get() = when (role) {
            "manager" -> "Manager workspace"
            "owner" -> "Owner workspace"
            else -> "Worker workspace"
        }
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
    val checklist: AssignedChecklist?
)
data class SignIn(val account: Account, val token: String)
data class Invitation(val token: String, val expiresAt: String)

class ApiError(val status: Int, message: String) : IOException(message)

class ReveApi(private val baseUrl: String = BuildConfig.API_URL) {
    private suspend fun request(
        path: String,
        token: String? = null,
        method: String = "GET",
        body: JSONObject? = null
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
            connection.setRequestProperty("Accept", "application/json")
            token?.let { connection.setRequestProperty("Authorization", "Bearer $it") }
            if (body != null) {
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", "application/json")
                connection.outputStream.use { it.write(body.toString().toByteArray(Charsets.UTF_8)) }
            }
            val status = connection.responseCode
            if (status !in 200..299) {
                val detail = connection.errorStream?.bufferedReader()?.use { it.readText() }
                val message = runCatching { JSONObject(detail.orEmpty()).getString("error") }.getOrNull()
                throw ApiError(status, message ?: "Could not load this page. Try again.")
            }
            if (status == 204) "" else connection.inputStream.bufferedReader().use { it.readText() }
        } finally {
            connection.disconnect()
        }
    }

    suspend fun signIn(email: String, password: String): SignIn {
        val payload = JSONObject().put("email", email).put("password", password)
        val result = JSONObject(request("/native/session", method = "POST", body = payload))
        val user = result.getJSONObject("user")
        return SignIn(Account(user.getString("name"), user.getString("role")), result.getString("token"))
    }

    suspend fun signOut(token: String) {
        request("/session", token, method = "DELETE")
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

    suspend fun jobs(token: String, propertyId: String? = null): List<Job> {
        val query = propertyId?.let { "?propertyId=$it" }.orEmpty()
        return JSONArray(request("/jobs$query", token)).records { job(it) }
    }

    suspend fun job(token: String, id: String): Job =
        job(JSONObject(request("/jobs/$id", token)))

    suspend fun templates(token: String): List<ChecklistVersion> =
        JSONArray(request("/checklist-templates", token)).records(::checklist)

    suspend fun saveTemplate(token: String, previous: ChecklistVersion?, title: String, service: String,
                             steps: List<ChecklistStep>): ChecklistVersion {
        val body = JSONObject().put("steps", JSONArray(steps.map { step ->
            JSONObject().put("title", step.title).put("instructions", step.instructions)
        }))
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
        return settings(JSONObject(request("/properties/$propertyId/checklist-settings/$service", token, "PUT", body)))
    }

    suspend fun scheduleJob(token: String, value: JobDraft): Job {
        val body = JSONObject().put("title", value.title).put("propertyId", value.propertyId)
            .put("workerId", value.workerId).put("checklistVersionId", value.checklistVersionId)
            .put("accessStart", value.accessStart).put("accessEnd", value.accessEnd)
        if (value.scheduledAt != null) body.put("scheduledAt", value.scheduledAt)
        else body.put("guestArrivalAt", value.guestArrivalAt).put("leadMinutes", value.leadMinutes)
        return job(JSONObject(request("/jobs", token, "POST", body)))
    }

    private fun property(value: JSONObject) = Property(
        value.getString("id"), value.getString("name"), value.getString("accessInstructions")
    )

    private fun job(value: JSONObject) = Job(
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
        }
    )

    private fun checklist(value: JSONObject) = ChecklistVersion(
        value.getString("id"), value.getString("templateId"), value.getString("title"),
        value.getString("serviceType"), value.getInt("version"),
        value.getJSONArray("steps").records { ChecklistStep(it.getString("title"), it.getString("instructions")) }
    )

    private fun settings(value: JSONObject) = PropertyChecklistSettings(
        value.getString("instructions"), value.getJSONArray("problemSpots").strings()
    )

    private fun JSONArray.strings(): List<String> = List(length()) { getString(it) }

    private fun <T> JSONArray.records(decode: (JSONObject) -> T): List<T> =
        List(length()) { decode(getJSONObject(it)) }
}
