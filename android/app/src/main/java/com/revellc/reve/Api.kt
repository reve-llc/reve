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
    val workerName: String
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

    private fun property(value: JSONObject) = Property(
        value.getString("id"), value.getString("name"), value.getString("accessInstructions")
    )

    private fun job(value: JSONObject) = Job(
        value.getString("id"), value.getString("title"), value.getString("propertyId"),
        value.getString("propertyName"), value.getString("accessInstructions"), value.getString("workerName")
    )

    private fun <T> JSONArray.records(decode: (JSONObject) -> T): List<T> =
        List(length()) { decode(getJSONObject(it)) }
}
