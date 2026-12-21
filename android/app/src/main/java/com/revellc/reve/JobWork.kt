package com.revellc.reve

import android.app.Activity
import android.content.ClipData
import android.content.Intent
import android.graphics.BitmapFactory
import android.net.Uri
import android.provider.MediaStore
import android.widget.MediaController
import android.widget.VideoView
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.FileProvider
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.io.IOException
import java.util.UUID

internal fun workStatus(state: String): String = when (state) {
    "blocked" -> "Blocked · manager review"
    "flagged" -> "Flagged · manager review"
    "completed" -> "Checklist completed"
    "exception" -> "Manager exception recorded"
    else -> "In progress"
}

private fun operationLabel(kind: String): String = when (kind) {
    "block" -> "Report blocker"
    "flag" -> "Flag for review"
    "resume" -> "Resume work"
    "rework" -> "Request rework"
    "exception" -> "Record exception"
    "exception_release" -> "Record exception and release cleaning"
    else -> kind
}

private fun JSONArray.entries() = List(length()) { getJSONObject(it) }

@Composable
internal fun JobWorkScreen(model: WorkspaceModel, job: Job) {
    val steps = job.checklist?.version?.steps ?: return
    val work = model.work ?: return
    val account = model.account ?: return
    val worker = account.role == "worker"
    val attempt = work.getInt("attempt")
    val state = work.getString("state")
    val done = work.getInt("completedSteps")
    val evidence = work.getJSONArray("evidence").entries()
    val history = work.getJSONArray("history").entries()
    val operations = model.pendingWork.filter { it.group == WorkGroup.Checklist }
    val failure = operations.firstOrNull { it.error != null }
    val pending = operations.filter { it.attempt == attempt }
    val localDone = done + pending.count { it.kind == "step" && it.step != null && it.step >= done }
    val pendingReview = pending.any { it.kind in setOf("block", "flag") }
    val gate = work.readEntryGate()
    val entryBlocked = gate?.state == "blocked"
    val workerActive = worker && state == "in_progress" && !pendingReview && failure == null
    val canEdit = workerActive && !entryBlocked
    var noteAction by rememberSaveable(job.id, attempt) { mutableStateOf<String?>(null) }
    var note by rememberSaveable(job.id, attempt) { mutableStateOf("") }
    var selectedEvidence by rememberSaveable(job.id) { mutableStateOf<String?>(null) }

    val cleaning = job.checklist.version.serviceType == "cleaning"
    SectionHeading(if (cleaning) "Cleaning checklist" else "Work checklist")
    Text("${localDone.coerceIn(0, steps.size)} of ${steps.size} complete", color = MaterialTheme.colorScheme.onSurfaceVariant)
    if (gate != null) {
        val prerequisiteLabel = if (gate.requirement == "cleaning") "cleaning" else "guest checkout"
        val entryStatus = when {
            entryBlocked -> "Entry blocked · awaiting $prerequisiteLabel"
            gate.releasedBy == "exception" -> "Entry released by manager exception"
            else -> "Entry released · $prerequisiteLabel verified"
        }
        PhoneNotice(entryStatus, if (entryBlocked) NoticeKind.Blocked else NoticeKind.Ready)
        gate.prerequisiteJobId?.let { prerequisite ->
            TextButton(onClick = { model.open(Page.JobDetails(prerequisite), rememberCurrent = true) }) {
                Text("View $prerequisiteLabel")
            }
        }
        if (entryBlocked) OutlinedButton(enabled = !model.busy, border = controlBorder(!model.busy), onClick = model::reload) { Text("Refresh checklist") }
    }
    val status = when (work.optString("checkinOutcome")) {
        "staffed_handoff" -> "Key handoff recorded"
        "ready_for_self_checkin" -> "Ready for self check-in"
        else -> if (job.checkoutAccessMethod != null && state == "completed") "Checkout verified" else workStatus(state)
    }
    Text(status, style = MaterialTheme.typography.titleMedium)
    work.optString("completedAt").takeIf { it.isNotBlank() }?.let { Text("Completed ${scheduleDate(it)}") }
    if (attempt > 1) Text("Attempt $attempt")
    if (worker) {
        when {
            failure != null -> PhoneNotice("Sync failed. Open Job details to review unsynced work.", NoticeKind.Blocked)
            pending.isNotEmpty() -> PhoneNotice("Saved on this phone. Waiting to sync.", NoticeKind.Info)
            model.usingDownloads -> PhoneNotice("Working from a downloaded checklist.", NoticeKind.Info)
        }
        if (pending.isNotEmpty() || failure != null) {
            PhoneLink("Review sync in job details") { model.open(Page.JobDetails(job.id), rememberCurrent = true) }
        }
    }

    steps.forEachIndexed { index, step ->
        val current = state == "in_progress" && index == localDone
        val locked = index > localDone
        val accepted = evidence.filter { it.getInt("attempt") == attempt && it.getInt("step") == index }
        val kinds = accepted.map { it.getString("kind") }.toSet()
        val waiting = pending.filter { it.kind == "evidence" && it.step == index }
        val waitingKinds = waiting.mapNotNull { it.evidenceKind }.toSet()
        Column(verticalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(vertical = 6.dp)) {
            Text("${index + 1}. ${step.title}", style = MaterialTheme.typography.titleSmall)
            when {
                index < done -> Text("Complete")
                index < localDone -> Text("Pending sync")
                locked -> Text("Available after the previous step")
            }
            if (!locked || !worker) {
                if (step.instructions.isNotBlank()) Text(step.instructions)
                if (step.preEntry) Text("Required before entry")
                if (step.requiredEvidence.isNotEmpty()) Text("Required evidence: ${step.requiredEvidence.joinToString()}")
            }
            accepted.forEach { item ->
                TextButton(onClick = { selectedEvidence = item.getString("mediaId") }) {
                    Text("View ${item.getString("kind")}")
                }
            }
            waiting.forEach { Text("${it.evidenceKind?.replaceFirstChar(Char::uppercaseChar)} pending sync") }
            if (current && canEdit) {
                val attachKinds = if (step.requiredEvidence.isEmpty()) listOf("photo", "video") else step.requiredEvidence
                val completeLabel = when (job.checkinMode.takeIf { index == steps.lastIndex }) {
                    "staffed" -> "Record key handoff"
                    "self" -> "Mark ready for self check-in"
                    else -> if (cleaning && index == steps.lastIndex) "Complete cleaning" else "Complete step"
                }
                EvidenceControls(model, job.id, index, attachKinds)
                Button(
                    enabled = !model.busy && step.requiredEvidence.all { it in kinds || it in waitingKinds },
                    onClick = { model.submitWork("step", index) }
                ) { Text(completeLabel) }
            }
        }
    }

    val actions = when {
        workerActive && localDone < steps.size -> listOf("block", "flag")
        account.role == "manager" && state in setOf("blocked", "flagged") -> buildList {
            addAll(listOf("resume", "rework", "exception"))
            if (job.checkoutAccessMethod != null) add("exception_release")
        }
        else -> emptyList()
    }
    actions.forEach { action ->
        OutlinedButton(enabled = !model.busy, border = controlBorder(!model.busy), onClick = { noteAction = action }) { Text(operationLabel(action)) }
    }

    val earlier = evidence.filter { it.getInt("attempt") != attempt }
    if (earlier.isNotEmpty()) SectionHeading("Evidence from earlier attempts")
    earlier.forEach { item ->
        TextButton(onClick = { selectedEvidence = item.getString("mediaId") }) {
            Text("View ${item.getString("kind")} · Attempt ${item.getInt("attempt")}, step ${item.getInt("step") + 1}")
        }
    }
    if (history.isNotEmpty()) SectionHeading("Work history")
    history.forEach { event ->
        val kind = when (event.getString("kind")) {
            "block" -> "Blocker reported"
            "flag" -> "Flagged for review"
            "resume" -> "Work resumed"
            "rework" -> "Rework requested"
            "exception_release" -> "Exception recorded and cleaning released"
            else -> "Exception recorded"
        }
        Detail("$kind · ${event.getString("actor")} · ${scheduleDate(event.getString("at"))}", event.getString("note"))
    }

    val action = noteAction
    if (action != null) AlertDialog(
        onDismissRequest = { noteAction = null; note = "" },
        title = { Text(operationLabel(action)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (action == "exception_release") Text("Confirm that the guest has left and cleaning can access the property.")
                OutlinedTextField(value = note, onValueChange = { note = it.take(2000) }, label = { Text("Reason") })
            }
        },
        confirmButton = {
            Button(enabled = note.isNotBlank() && !model.busy, onClick = {
                model.submitWork(action, note = note.trim())
                noteAction = null
                note = ""
            }) { Text(operationLabel(action)) }
        },
        dismissButton = { TextButton(onClick = { noteAction = null; note = "" }) { Text("Cancel") } }
    )
    val item = evidence.firstOrNull { it.getString("mediaId") == selectedEvidence }
    if (item != null) {
        EvidencePreview(model, item.getString("mediaId"), item.getString("kind") == "photo") { selectedEvidence = null }
    }
}

@Composable
private fun EvidenceControls(model: WorkspaceModel, jobId: String, step: Int, kinds: List<String>) {
    JobMediaControls(jobId, step.toString(), kinds, !model.busy) { kind, uri, capture ->
        model.attachWork(step, kind, uri, capture, jobId)
    }
}

@Composable
internal fun JobMediaControls(
    jobId: String, target: String, kinds: List<String>, enabled: Boolean,
    onMedia: (String, Uri, File?) -> Unit
) {
    val context = LocalContext.current
    var kind by rememberSaveable(jobId, target) { mutableStateOf<String?>(null) }
    var captureName by rememberSaveable(jobId, target) { mutableStateOf<String?>(null) }
    var captureError by rememberSaveable(jobId, target) { mutableStateOf<String?>(null) }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        kind?.let { format -> uri?.let { onMedia(format, it, null) } }
    }
    val camera = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { result ->
        val file = captureName?.let { File(File(context.cacheDir, "capture"), it) }
        val format = kind
        if (result.resultCode == Activity.RESULT_OK && file != null && format != null) {
            val uri = if (file.length() > 0) FileProvider.getUriForFile(context, "${context.packageName}.capture", file)
                else result.data?.data
            if (uri != null) onMedia(format, uri, file)
            else {
                file.delete()
                captureError = "The camera did not save a file."
            }
        } else file?.delete()
        captureName = null
    }

    kinds.forEach { format ->
        OutlinedButton(enabled = enabled, border = controlBorder(enabled), onClick = {
            val photo = format == "photo"
            val file = File(File(context.cacheDir, "capture").apply { mkdirs() },
                UUID.randomUUID().toString() + if (photo) ".jpg" else ".mp4")
            try {
                file.createNewFile()
                val uri = FileProvider.getUriForFile(context, "${context.packageName}.capture", file)
                val intent = Intent(if (photo) MediaStore.ACTION_IMAGE_CAPTURE else MediaStore.ACTION_VIDEO_CAPTURE)
                    .putExtra(MediaStore.EXTRA_OUTPUT, uri)
                    .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION)
                intent.clipData = ClipData.newRawUri("Evidence", uri)
                if (!photo) intent.putExtra(MediaStore.EXTRA_DURATION_LIMIT, 20)
                    .putExtra(MediaStore.EXTRA_SIZE_LIMIT, MAX_EVIDENCE_BYTES)
                kind = format
                captureName = file.name
                captureError = null
                camera.launch(intent)
            } catch (_: Exception) {
                file.delete()
                captureName = null
                captureError = "Camera unavailable. Choose a saved $format."
            }
        }) { Text(if (format == "photo") "Take photo" else "Record video") }
        TextButton(enabled = enabled, onClick = {
            kind = format
            captureError = null
            picker.launch(if (format == "photo") arrayOf("image/jpeg", "image/png") else arrayOf("video/mp4", "video/webm"))
        }) { Text("Choose $format") }
    }
    captureError?.let { Text(it, color = MaterialTheme.colorScheme.error) }
}

@Composable
internal fun EvidencePreview(model: WorkspaceModel, mediaId: String, photo: Boolean, close: () -> Unit) {
    val context = LocalContext.current
    var loadError by androidx.compose.runtime.remember(mediaId) { mutableStateOf(false) }
    var file by androidx.compose.runtime.remember(mediaId) { mutableStateOf<File?>(null) }
    var bitmap by androidx.compose.runtime.remember(mediaId) { mutableStateOf<android.graphics.Bitmap?>(null) }
    LaunchedEffect(mediaId) {
        val displayFile = File.createTempFile("private-evidence-", if (photo) ".image" else ".video", context.cacheDir)
        try {
            model.evidenceFile(mediaId, displayFile)
            if (photo) {
                bitmap = withContext(Dispatchers.IO) {
                    val size = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                    BitmapFactory.decodeFile(displayFile.path, size)
                    var sample = 1
                    while (maxOf(size.outWidth, size.outHeight) / sample > 2048) sample *= 2
                    BitmapFactory.decodeFile(displayFile.path, BitmapFactory.Options().apply { inSampleSize = sample })
                }
                loadError = bitmap == null
            } else file = displayFile
            kotlinx.coroutines.awaitCancellation()
        } catch (_: IOException) {
            loadError = true
        } finally {
            displayFile.delete()
        }
    }
    AlertDialog(
        onDismissRequest = close,
        title = { Text(if (photo) "Checklist photo" else "Checklist video") },
        text = {
            val picture = bitmap
            val video = file
            when {
                loadError -> Text("Could not open this evidence. Check your connection and try again.")
                picture != null -> Image(picture.asImageBitmap(), "Checklist photo")
                video != null -> AndroidView(
                    factory = { viewContext ->
                        VideoView(viewContext).apply {
                            setVideoPath(video.path)
                            setMediaController(MediaController(viewContext).also { it.setAnchorView(this) })
                            setOnPreparedListener { start() }
                        }
                    },
                    modifier = Modifier.fillMaxWidth().height(220.dp),
                    onRelease = { it.stopPlayback() }
                )
                else -> Text("Loading evidence…")
            }
        },
        confirmButton = { TextButton(onClick = close) { Text("Close") } }
    )
}
