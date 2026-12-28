package com.revellc.reve

import android.content.Context
import android.graphics.Bitmap
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.AtomicFile
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import androidx.work.workDataOf
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FileNotFoundException
import java.io.IOException
import java.security.KeyStore
import java.util.Base64
import java.util.UUID
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

internal const val MAX_EVIDENCE_BYTES = 32L * 1024 * 1024

// Inspection JSON embeds a JPEG. Checklist media uses a different upload endpoint.
private const val MAX_FINDING_BYTES = 8L * 1024 * 1024
private val findingLock = Any()

private fun reducedPhoto(photo: File): ByteArray {
    val image = readPhoto(photo) ?: throw IOException("Cannot decode inspection photo")
    try {
        val output = ByteArrayOutputStream()
        if (!image.compress(Bitmap.CompressFormat.JPEG, 92, output)) throw IOException("JPEG encoding failed")
        return output.toByteArray()
    } finally {
        image.recycle()
    }
}

internal fun inspectionJpeg(photo: File, reduce: (File) -> ByteArray = ::reducedPhoto): ByteArray {
    if (photo.length() == 0L) throw IOException("Missing inspection photo")
    val bytes = if (photo.length() <= MAX_FINDING_BYTES) photo.readBytes() else reduce(photo)
    if (bytes.size.toLong() !in 1..MAX_FINDING_BYTES) throw IOException("Photo exceeds upload limit")
    return bytes
}

internal fun saveFinding(file: File, change: JSONObject, photo: File?) {
    if (photo != null) change.put("photo", Base64.getEncoder().encodeToString(inspectionJpeg(photo)))
    synchronized(findingLock) {
        if (file.exists()) throw IOException("This inspection already has a pending finding")
        file.parentFile?.mkdirs()
        val temp = File(file.parentFile, file.name + ".tmp")
        try {
            temp.writeText(change.toString())
            if (!temp.renameTo(file)) throw IOException("Could not commit pending finding")
        } finally {
            temp.delete()
        }
    }
    photo?.delete()
}

// A retry and WorkManager can both finish after the next finding is saved.
internal fun acknowledgeFinding(file: File, change: JSONObject): Boolean = synchronized(findingLock) {
    if (file.exists() && JSONObject(file.readText()).getString("operation") == change.getString("operation")) {
        file.delete()
    } else false
}

// Previous versions persisted only the server message for a failed operation.
private val legacyWorkdayHolds = setOf(
    "Start your working day. Confirm pocket money online in Supplies before working.",
    "A cash difference needs independent Admin review before you continue."
)

internal fun ApiError.retrySync(): Boolean =
    status >= 500 || status in setOf(408, 425, 429) ||
        (status == 409 && (code == "workday_hold" || (code.isNullOrEmpty() && message in legacyWorkdayHolds)))

internal enum class WorkGroup { Checklist, Supplies, Arrival, Departure }

internal data class PendingOperation(
    val jobId: String,
    val attempt: Int,
    val kind: String,
    val step: Int? = null,
    val note: String? = null,
    val evidenceKind: String? = null,
    val id: String = UUID.randomUUID().toString(),
    val error: String? = null,
    val supplyAction: JSONObject? = null,
    val visitAt: String? = null,
    val reportId: String? = null
) {
    val hasUpload get() = evidenceKind != null

    val group: WorkGroup get() = when {
        supplyAction != null -> WorkGroup.Supplies
        visitAt == null -> WorkGroup.Checklist
        kind == VisitEvent.Arrival.kind -> WorkGroup.Arrival
        else -> WorkGroup.Departure
    }
    constructor(value: JSONObject) : this(
        value.getString("jobId"), value.getInt("attempt"), value.getString("kind"),
        value.optInt("step").takeIf { value.has("step") }, value.optString("note").ifBlank { null },
        value.optString("evidenceKind").ifBlank { null }, value.getString("id"),
        value.optString("error").takeUnless { it.isBlank() || it in legacyWorkdayHolds }, value.optJSONObject("supplyAction"),
        value.optString("visitAt").ifBlank { null }, value.optString("reportId").ifBlank { null }
    )

    fun json() = JSONObject().put("jobId", jobId).put("attempt", attempt).put("kind", kind)
        .put("step", step).put("note", note).put("evidenceKind", evidenceKind).put("id", id).put("error", error)
        .put("supplyAction", supplyAction).put("visitAt", visitAt).put("reportId", reportId)
}

internal data class DownloadedJob(val record: JSONObject, val work: JSONObject)

internal class OfflineWork(private val context: Context) {
    private val directory = File(context.noBackupFilesDir, "offline-work")
    private val sessionFile = AtomicFile(File(directory, "session"))

    private val pushSignOuts = File(directory, "push-sign-outs")

    fun session(): SignIn? = synchronized(lock) { readSession(sessionFile) }

    fun setSession(value: SignIn?) = synchronized(lock) {
        if (value == null) sessionFile.delete() else saveSession(sessionFile, value)
    }

    fun deferPushSignOut(value: SignIn) = synchronized(lock) {
        saveSession(AtomicFile(File(pushSignOuts, UUID.randomUUID().toString())), value)
    }

    fun pendingPushSignOuts(): List<Pair<String, SignIn>> = synchronized(lock) {
        pushSignOuts.listFiles().orEmpty().filter { notificationID.matches(it.name) }.mapNotNull { file ->
            val record = AtomicFile(file)
            val session = readSession(record)
            if (session == null) record.delete()
            session?.let { file.name to it }
        }
    }

    fun completePushSignOut(id: String) = synchronized(lock) {
        AtomicFile(File(pushSignOuts, id)).delete()
    }

    private fun readSession(file: AtomicFile): SignIn? {
        return try {
            val encrypted = file.readFully()
            val cipher = Cipher.getInstance("AES/GCM/NoPadding")
            cipher.init(Cipher.DECRYPT_MODE, sessionKey(), GCMParameterSpec(128, encrypted.copyOfRange(0, 12)))
            val value = JSONObject(cipher.doFinal(encrypted, 12, encrypted.size - 12).decodeToString())
            SignIn(value.account(), value.getString("token"))
        } catch (_: FileNotFoundException) {
            null
        } catch (_: Exception) {
            // The platform can invalidate a key. Same-account sign-in restores access to drafts.
            null
        }
    }

    private fun saveSession(file: AtomicFile, value: SignIn) {
        val payload = JSONObject().put("id", value.account.id).put("name", value.account.name)
            .put("role", value.account.role).put("roles", JSONArray(value.account.roles))
            .put("access", value.account.access?.snapshot).put("token", value.token).toString().encodeToByteArray()
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, sessionKey())
        file.commit(cipher.iv + cipher.doFinal(payload))
    }

    fun expire(expected: SignIn) = synchronized(lock) {
        if (session() == expected) {
            setSession(null)
            changes.value += 1
        }
    }

    private fun sessionKey(): SecretKey {
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        val existing = store.getKey(SESSION_KEY, null) as? SecretKey
        if (existing != null) return existing
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").run {
            init(KeyGenParameterSpec.Builder(SESSION_KEY, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build())
            generateKey()
        }
    }

    fun jobs(account: String): List<DownloadedJob> = synchronized(lock) {
        val records = state(account).getJSONObject("jobs")
        records.keys().asSequence().map { records.getJSONObject(it) }.filterNot { it.optBoolean("unavailable") }.map {
            DownloadedJob(it.getJSONObject("record"), it.getJSONObject("work"))
        }.toList()
    }

    fun reconcileAssignments(account: String, visible: Set<String>) = synchronized(lock) {
        val state = state(account)
        val jobs = state.getJSONObject("jobs")
        var changed = false
        for (id in jobs.keys()) {
            val job = jobs.getJSONObject(id)
            val revoked = id !in visible
            if (job.optBoolean("unavailable") != revoked) {
                job.put("unavailable", revoked)
                changed = true
            }
        }
        if (changed) save(account, state)
    }

    fun hideJob(account: String, id: String) = synchronized(lock) {
        val state = state(account)
        state.getJSONObject("jobs").optJSONObject(id)?.let {
            it.put("unavailable", true)
            save(account, state)
        }
    }

    fun visible(account: String, id: String): Boolean = synchronized(lock) {
        state(account).getJSONObject("jobs").optJSONObject(id)?.optBoolean("unavailable") != true
    }

    fun pending(account: String): List<PendingOperation> = synchronized(lock) {
        queue(state(account))
    }

    fun saveJob(account: String, record: JSONObject, work: JSONObject, expectedRevision: Int? = null) = synchronized(lock) {
        if (expectedRevision != null && changes.value != expectedRevision) return@synchronized
        val state = state(account)
        val jobs = state.getJSONObject("jobs")
        val job = record.getString("id")
        if (expectedRevision == null || jobs.has(job)) {
            jobs.put(job, JSONObject().put("record", record).put("work", work))
            save(account, state)
        }
    }

    fun append(account: String, operation: PendingOperation) = synchronized(lock) {
        if (session()?.account?.includes(account) != true) throw IOException("Sign in again to save this work.")
        val state = state(account)
        val job = state.getJSONObject("jobs").optJSONObject(operation.jobId)
        if (job == null || job.optBoolean("unavailable")) throw IOException("Download an available job before using offline work.")
        state.getJSONArray("queue").put(operation.json())
        save(account, state)
    }

    fun acknowledge(account: String, operation: PendingOperation, work: JSONObject) = synchronized(lock) {
        val state = state(account)
        val queue = queue(state)
        if (queue.none { it.id == operation.id }) return@synchronized
        state.getJSONObject("jobs").optJSONObject(operation.jobId)?.put("work", work)
        state.put("queue", JSONArray(queue.filter { it.id != operation.id }.map(PendingOperation::json)))
        save(account, state)
        if (operation.hasUpload) media(account, operation.id).delete()
    }

    fun reject(account: String, operation: PendingOperation, message: String) = synchronized(lock) {
        val state = state(account)
        val queue = queue(state).map { if (it.id == operation.id) it.copy(error = message) else it }
        state.put("queue", JSONArray(queue.map(PendingOperation::json)))
        save(account, state)
    }

    fun discardJobChanges(account: String, jobId: String, group: WorkGroup) = synchronized(lock) {
        val state = state(account)
        val queue = queue(state)
        val (discarded, retained) = queue.partition { it.jobId == jobId && it.group == group }
        if (discarded.none { it.error != null }) return@synchronized
        state.put("queue", JSONArray(retained.map(PendingOperation::json)))
        save(account, state)
        discarded.filter { it.hasUpload }.forEach { media(account, it.id).delete() }
    }

    fun media(account: String, id: String) = File(accountDirectory(account), UUID.fromString(id).toString())

    suspend fun stageEvidence(account: String, operation: PendingOperation, capture: File) = withContext(Dispatchers.IO) {
        val destination = media(account, operation.id)
        destination.parentFile?.mkdirs()
        try {
            val source = capture.inputStream()
            source.use { input ->
                destination.outputStream().use { output ->
                    val buffer = ByteArray(DEFAULT_BUFFER_SIZE)
                    var size = 0L
                    while (true) {
                        val count = input.read(buffer)
                        if (count < 0) break
                        size += count
                        if (size > MAX_EVIDENCE_BYTES) throw IOException("Evidence is limited to 32 MiB per file.")
                        output.write(buffer, 0, count)
                    }
                    if (size == 0L) throw IOException("The camera saved an empty file.")
                    output.fd.sync()
                }
            }
            append(account, operation)
        } catch (failure: Exception) {
            destination.delete()
            throw failure
        }
    }

    private fun queue(state: JSONObject): List<PendingOperation> = state.getJSONArray("queue").let { values ->
        List(values.length()) { PendingOperation(values.getJSONObject(it)) }
    }

    private fun accountDirectory(account: String) = File(directory, UUID.fromString(account).toString())

    private fun state(account: String): JSONObject = try {
        JSONObject(stateFile(account).readFully().decodeToString())
    } catch (_: FileNotFoundException) {
        JSONObject().put("jobs", JSONObject()).put("queue", JSONArray())
    }

    private fun stateFile(account: String) = AtomicFile(File(accountDirectory(account), "work.json"))

    private fun save(account: String, state: JSONObject) {
        stateFile(account).commit(state.toString().encodeToByteArray())
        changes.value += 1
    }

    private fun AtomicFile.commit(bytes: ByteArray) {
        val stream = startWrite()
        try {
            stream.write(bytes)
            finishWrite(stream)
        } catch (failure: Exception) {
            failWrite(stream)
            throw failure
        }
    }

    companion object {
        private const val SESSION_KEY = "reve-offline-session"
        private val lock = Any()
        val changes = MutableStateFlow(0)
    }
}

internal object WorkSync {
    val findingSynced = MutableSharedFlow<String>()

    private fun uniqueName(accountId: String) = "reve-work-$accountId"

    fun schedule(context: Context, accountId: String) {
        val request = OneTimeWorkRequestBuilder<JobSyncWorker>()
            .setInputData(workDataOf("account" to accountId))
            .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()).build()
        WorkManager.getInstance(context).enqueueUniqueWork(uniqueName(accountId), ExistingWorkPolicy.APPEND_OR_REPLACE, request)
    }

    fun cancel(context: Context, accountId: String) {
        WorkManager.getInstance(context).cancelUniqueWork(uniqueName(accountId))
    }
}

class JobSyncWorker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result = withContext(Dispatchers.IO) {
        val account = inputData.getString("account") ?: return@withContext Result.failure()
        val store = OfflineWork(applicationContext)
        val api = ReveApi(actor = account)
        val original = store.session()?.takeIf { it.account.includes(account) } ?: return@withContext Result.success()
        // Check the live link before reading local evidence. Each upload is checked again by the API.
        val live = try {
            api.access(original.token).actors.find { it.id == account } ?: return@withContext Result.success()
        } catch (failure: ApiError) {
            if (failure.status == 401) store.expire(original)
            return@withContext if (failure.status >= 500) Result.retry() else Result.success()
        } catch (_: IOException) {
            return@withContext Result.retry()
        }
        var retry = false
        val findings = File(applicationContext.noBackupFilesDir, "findings-" + account)
        for (pending in findings.listFiles().orEmpty().filter { it.isFile && !it.name.endsWith(".tmp") }) {
            val session = store.session()?.takeIf { it.token == original.token && it.account.includes(account) } ?: return@withContext Result.success()
            try {
                val change = JSONObject(pending.readText())
                api.records(session.token, false, change)
                if (acknowledgeFinding(pending, change)) WorkSync.findingSynced.emit(account)
            } catch (error: ApiError) {
                if (error.status == 401) {
                    store.expire(session)
                    return@withContext Result.success()
                }
                // Keep rejected evidence available to the original profile for review.
                if (error.retrySync()) retry = true
            } catch (_: IOException) {
                retry = true
            }
        }
        val queue = store.pending(account)
        val paused = queue.filter { it.error != null }.mapTo(mutableSetOf()) { it.jobId to it.group }
        for (operation in queue) {
            val session = store.session()?.takeIf { it.token == original.token && it.account.includes(account) } ?: return@withContext Result.success()
            if (live.role != "worker" || operation.jobId !in live.jobs) {
                store.hideJob(account, operation.jobId)
                store.reject(account, operation, "This job is no longer assigned to you.")
                continue
            }
            val lane = operation.jobId to operation.group
            if (lane in paused || !store.visible(account, operation.jobId)) continue
            try {
                val file = if (operation.hasUpload) store.media(account, operation.id) else null
                if (file != null && !file.isFile) {
                    store.reject(account, operation, "This evidence file is unavailable on this device.")
                    paused.add(lane)
                    continue
                }
                val work = api.sendOperation(session.token, operation, file)
                store.acknowledge(account, operation, work)
            } catch (failure: ApiError) {
                if (failure.status == 401) {
                    store.expire(session)
                    return@withContext Result.success()
                }
                if (failure.retrySync()) retry = true
                else {
                    if (failure.status in setOf(403, 404)) store.hideJob(account, operation.jobId)
                    store.reject(account, operation, failure.message ?: "This change could not be synced.")
                }
                paused.add(lane)
            } catch (_: IOException) {
                retry = true
                paused.add(lane)
            }
        }
        if (retry) Result.retry() else Result.success()
    }
}
