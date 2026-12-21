package com.revellc.reve

import androidx.compose.runtime.key
import androidx.compose.runtime.remember
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.io.IOException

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
    val reference = work.optJSONObject("reference")
    val current = steps.getOrNull(localDone)
    if (!worker) {
        SectionHeading(if (cleaning) "Cleaning checklist" else "Work checklist")
        Text("$done of ${steps.size} complete", color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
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
    if (!worker || state != "in_progress") Text(status, style = MaterialTheme.typography.titleMedium)
    work.optString("completedAt").takeIf { it.isNotBlank() }?.let { Text("Completed ${scheduleDate(it)}") }
    if (attempt > 1) Text("Attempt $attempt")
    if (worker) {
        when {
            failure != null -> PhoneNotice("Sync failed. Open Job details to review unsynced work.", NoticeKind.Blocked)
            pending.isNotEmpty() -> PhoneNotice(
                if (current == null) "All steps saved on this phone. Waiting for confirmation."
                else "Saved on this phone. Waiting to sync.", NoticeKind.Info
            )
            model.usingDownloads -> PhoneNotice("Working from a downloaded checklist.", NoticeKind.Info)
        }
        if (failure != null) {
            PhoneLink("Review sync in job details") { model.open(Page.JobDetails(job.id), rememberCurrent = true) }
        }
    }

    var options by rememberSaveable(job.id, attempt, localDone) { mutableStateOf(false) }
    if (worker && current != null && canEdit) {
        val completeLabel = when (job.checkinMode.takeIf { localDone == steps.lastIndex }) {
            "staffed" -> "Record key handoff"
            "self" -> "Mark ready for self check-in"
            else -> when {
                localDone < steps.lastIndex -> "Complete step and continue"
                cleaning -> "Complete cleaning"
                else -> "Finish walkthrough"
            }
        }
        key(job.id, attempt, localDone) {
            val received = evidence.filter { it.getInt("attempt") == attempt && it.getInt("step") == localDone }
            val queued = pending.filter { it.kind == "evidence" && it.step == localDone }
            val captured = received.map { it.getString("kind") } + queued.mapNotNull { it.evidenceKind }
            WorkerStop(model, job.id, attempt, localDone, steps.size, current, reference, captured, completeLabel)
        }
    }
    if (worker) {
        TextButton(onClick = { options = !options }) { Text(if (options) "Hide options" else "Job options") }
        if (options) {
            PhoneLink("Job details") { model.open(Page.JobDetails(job.id), rememberCurrent = true) }
            if (!model.usingDownloads) {
                ChatAction(model, "Open job chat", "job", if (state == "completed") "service" else "job", job.id)
            }
        }
    } else {
        PhoneLink("Job details") { model.open(Page.JobDetails(job.id), rememberCurrent = true) }
        if (account.role == "manager" && state == "completed" && evidence.any { it.getInt("attempt") == attempt }) {
            ReferenceEditor(model, job.id, steps, reference)
        }
        steps.forEachIndexed { index, step ->
            HorizontalDivider()
            Text("${index + 1}. ${step.title}", style = MaterialTheme.typography.titleMedium)
            if (step.position.isNotBlank()) Detail("Where to stand", step.position)
            if (step.instructions.isNotBlank()) Text(step.instructions)
            if (step.preEntry) Text("Required before entry")
            if (step.requiredEvidence.isNotEmpty()) Text("Required evidence: ${step.requiredEvidence.joinToString()}")
            Text(when {
                index < done -> "Complete"
                index == done && state == "in_progress" -> "Current step"
                else -> "Pending"
            })
        }
    }

    if (!worker || options) {
        evidence.filter { it.getInt("attempt") == attempt }.forEach { item ->
            val title = steps[item.getInt("step")].title
            TextButton(onClick = { selectedEvidence = item.getString("mediaId") }) {
                Text("View ${item.getString("kind")} · $title")
            }
        }
    }
    val actions = when {
        workerActive && options && localDone < steps.size -> listOf("block", "flag")
        account.role == "manager" && state in setOf("blocked", "flagged") -> buildList {
            addAll(listOf("resume", "rework", "exception"))
            if (job.checkoutAccessMethod != null) add("exception_release")
        }
        else -> emptyList()
    }
    actions.forEach { action ->
        OutlinedButton(enabled = !model.busy, border = controlBorder(!model.busy), onClick = { noteAction = action }) { Text(operationLabel(action)) }
    }

    if (!worker || options) {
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

private fun ChecklistStep.defaultPosition(): String = position.ifBlank {
    if (preEntry) "Stay outside the entrance. Face the door and include the entire doorway."
    else "Stand facing the area named in this step. Step back until the whole area fits in view."
}

@Composable
private fun WorkerStop(
    model: WorkspaceModel, jobId: String, attempt: Int, index: Int, count: Int, step: ChecklistStep,
    reference: JSONObject?, captured: List<String>, completeLabel: String
) {
    val examples = reference?.optJSONArray("examples")?.entries().orEmpty().filter { it.getInt("step") == index }
    val position = reference?.optJSONArray("positions")?.optString(index).orEmpty().ifBlank { step.defaultPosition() }
    val required = (step.requiredEvidence + examples.map { it.getString("kind") }).distinct()
    val next = required.firstOrNull { it !in captured }
    var extra by remember { mutableStateOf<String?>(null) }
    val kind = next ?: extra?.takeUnless { it in captured }
    Text("Step ${index + 1} of $count", Modifier.semantics { liveRegion = LiveRegionMode.Polite },
        color = MaterialTheme.colorScheme.primary, style = MaterialTheme.typography.labelLarge)
    SectionHeading(step.title)
    if (step.preEntry) Text("Before entry", color = LocalPhoneColors.current.blocked)
    Detail("Where to stand", position)
    if (step.instructions.isNotBlank()) Text(step.instructions)
    if (captured.isNotEmpty()) Text("Captured · ${captured.distinct().joinToString()}")
    if (kind != null) key(kind) {
        val exampleId = examples.firstOrNull { it.getString("kind") == kind }?.getString("mediaId")
        var example by remember(exampleId) { mutableStateOf<File?>(null) }
        var failed by remember(exampleId) { mutableStateOf(false) }
        LaunchedEffect(exampleId) {
            if (exampleId == null) return@LaunchedEffect
            failed = false
            try {
                example = model.referenceFile(jobId, exampleId)
            } catch (_: IOException) {
                failed = true
            }
        }
        when {
            exampleId == null -> Text("No reference $kind yet. Follow the position above.")
            failed -> TextButton(onClick = { model.reload() }) { Text("Reference unavailable · Retry") }
            example == null -> Text("Loading reference $kind…")
            else -> {
                Text(if (kind == "photo") "Match this photo" else "Match this video · Tap to play",
                    style = MaterialTheme.typography.titleMedium)
                ShotPreview(checkNotNull(example), kind, "Reference $kind", Modifier.fillMaxWidth().height(176.dp))
            }
        }
        LiveCapture(kind, position, !model.busy && (exampleId == null || example != null), example) {
            model.attachWork(index, kind, it, jobId, attempt)
        }
        if (next == null) TextButton(onClick = { extra = null }) { Text("Cancel extra capture") }
    } else {
        Button(enabled = !model.busy, modifier = Modifier.fillMaxWidth(),
            onClick = { model.submitWork("step", index) }) { Text(completeLabel) }
        if (required.isEmpty()) {
            var expanded by remember { mutableStateOf(false) }
            val optional = listOf("photo", "video").filterNot { it in captured }
            if (optional.isNotEmpty()) {
                TextButton(onClick = { expanded = !expanded }) { Text("Add evidence") }
                if (expanded) optional.forEach { format ->
                    TextButton(onClick = { extra = format; expanded = false }) { Text("Add $format") }
                }
            }
        }
    }
}

@Composable
private fun ReferenceEditor(model: WorkspaceModel, jobId: String, steps: List<ChecklistStep>, reference: JSONObject?) {
    var editing by rememberSaveable(jobId) { mutableStateOf(false) }
    val source = reference?.optBoolean("isSource") == true
    if (source) {
        PhoneNotice("This is the reference walkthrough.", NoticeKind.Info)
        return
    }
    if (!editing) {
        Button(onClick = { editing = true }) { Text(if (reference == null) "Set as reference" else "Replace reference") }
        return
    }
    var positions by rememberSaveable(jobId) { mutableStateOf(steps.mapIndexed { i, step -> reference?.optJSONArray("positions")?.optString(i).orEmpty().ifBlank { step.position } }) }
    Text("Workers assigned this property and checklist will see the last photo and video from each step. Check them for private details before sharing.")
    steps.forEachIndexed { index, step ->
        NotesField("${index + 1}. ${step.title} · Where to stand", positions[index]) { text ->
            positions = positions.toMutableList().apply { set(index, text.take(300)) }
        }
    }
    Button(enabled = !model.busy && positions.all { it.isNotBlank() }, onClick = {
        model.selectReference(positions)
    }) { Text(if (reference == null) "Use this walkthrough" else "Confirm replacement") }
    TextButton(onClick = { editing = false }) { Text("Cancel") }
}

@Composable
internal fun EvidencePreview(model: WorkspaceModel, mediaId: String, photo: Boolean, close: () -> Unit) {
    val context = LocalContext.current
    var loadError by remember(mediaId) { mutableStateOf(false) }
    var file by remember(mediaId) { mutableStateOf<File?>(null) }
    LaunchedEffect(mediaId) {
        val displayFile = File.createTempFile("private-evidence-", if (photo) ".image" else ".video", context.cacheDir)
        try {
            model.evidenceFile(mediaId, displayFile)
            file = displayFile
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
            val media = file
            when {
                loadError -> Text("Could not open this evidence. Check your connection and try again.")
                media != null -> ShotPreview(media, if (photo) "photo" else "video", "Checklist evidence",
                    Modifier.fillMaxWidth().height(240.dp))
                else -> Text("Loading evidence…")
            }
        },
        confirmButton = { TextButton(onClick = close) { Text("Close") } }
    )
}
