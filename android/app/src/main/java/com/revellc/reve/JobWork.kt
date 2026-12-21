package com.revellc.reve

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import java.io.File
import java.io.IOException
import org.json.JSONArray
import org.json.JSONObject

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

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun JobWorkScreen(model: WorkspaceModel, job: Job, guide: Walkthrough?) {
    val steps = job.checklist?.version?.steps ?: return
    val work = model.work ?: return
    val account = model.account ?: return
    val worker = account.role == "worker"
    val attempt = work.getInt("attempt")
    val state = work.getString("state")
    val done = work.getInt("completedSteps")
    val evidence = work.getJSONArray("evidence").entries()
    val history = work.getJSONArray("history").entries()
    val failure = guide?.failure
    val pending = guide?.pending.orEmpty()
    val gate = work.readEntryGate()
    val entryBlocked = gate?.state == "blocked"
    var noteAction by rememberSaveable(job.id, attempt) { mutableStateOf<String?>(null) }
    var note by rememberSaveable(job.id, attempt) { mutableStateOf("") }
    var selectedEvidence by rememberSaveable(job.id) { mutableStateOf<String?>(null) }

    val cleaning = job.checklist.version.serviceType == "cleaning"
    val reference = work.optJSONObject("reference")
    val current = guide?.step
    if (!worker && !job.task) {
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
        if (!worker) gate.prerequisiteJobId?.let { prerequisite ->
            TextButton(onClick = { model.open(Page.JobDetails(prerequisite), rememberCurrent = true) }) {
                Text("View $prerequisiteLabel")
            }
        }
        if (entryBlocked && !worker) OutlinedButton(enabled = !model.busy, border = controlBorder(!model.busy), onClick = model::reload) { Text("Refresh checklist") }
    }
    val status = when (work.optString("checkinOutcome")) {
        "staffed_handoff" -> "Key handoff recorded"
        "ready_for_self_checkin" -> "Ready for self check-in"
        else -> when {
            job.task && state == "completed" -> "Task completed"
            job.checkoutAccessMethod != null && state == "completed" -> "Checkout verified"
            else -> workStatus(state)
        }
    }
    if (!worker || state != "in_progress") Text(status, style = MaterialTheme.typography.titleMedium)
    work.optString("completedAt").takeIf { it.isNotBlank() }?.let { Text("Completed ${scheduleDate(it)}") }
    if (attempt > 1) Text("Attempt $attempt")
    if (worker) {
        when {
            failure != null -> PhoneNotice("Sync failed. Open Job options, then Job details to review unsynced work.", NoticeKind.Blocked)
            pending.isNotEmpty() -> PhoneNotice(
                if (job.task) "Task update saved on this phone. Waiting for confirmation."
                else if (current == null) "All steps saved on this phone. Waiting for confirmation."
                else "Saved on this phone. Waiting to sync.", NoticeKind.Info
            )
            model.usingDownloads -> PhoneNotice("Working from a downloaded job.", NoticeKind.Info)
        }
    }

    if (guide != null && current != null && guide.canEdit) WorkerStop(guide, current)
    if (!worker) {
        PhoneLink("Job details") { model.open(Page.JobDetails(job.id), rememberCurrent = true) }
        if (!job.task && account.role == "manager" && state == "completed" && evidence.any { it.getInt("attempt") == attempt }) {
            ReferenceEditor(model, job.id, steps, reference)
        }
        if (job.task) {
            steps.firstOrNull()?.instructions?.takeIf { it.isNotBlank() }?.let { Detail("Instructions", it) }
        } else steps.forEachIndexed { index, step ->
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

    val reviewControls: @Composable () -> Unit = {
        evidence.filter { it.getInt("attempt") == attempt }.forEach { item ->
            val title = steps[item.getInt("step")].title
            TextButton(onClick = { selectedEvidence = item.getString("mediaId") }) {
                Text("View ${item.getString("kind")} · $title")
            }
        }
        val actions = when {
            guide?.active == true && current != null -> listOf("block", "flag")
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
                val suffix = if (job.task) "" else ", step ${item.getInt("step") + 1}"
                Text("View ${item.getString("kind")} · Attempt ${item.getInt("attempt")}$suffix")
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

    if (!worker) reviewControls()
    if (guide != null && guide.options) {
        ModalBottomSheet(onDismissRequest = { guide.options = false }) {
            Column(
                Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                SectionHeading("Job options")
                if (!guide.task && guide.canEdit && guide.required.isEmpty()) {
                    if (guide.kind != null) {
                        TextButton(onClick = { guide.chooseExtra(null) }) { Text("Cancel extra capture") }
                    } else {
                        listOf("photo", "video").filterNot { it in guide.captured }.forEach { kind ->
                            TextButton(onClick = { guide.chooseExtra(kind) }) { Text("Add $kind") }
                        }
                    }
                }
                PhoneLink("Job details") { model.open(Page.JobDetails(job.id), rememberCurrent = true) }
                gate?.prerequisiteJobId?.let { prerequisite ->
                    PhoneLink(if (gate.requirement == "cleaning") "View cleaning" else "View guest checkout") {
                        model.open(Page.JobDetails(prerequisite), rememberCurrent = true)
                    }
                }
                if (!model.usingDownloads) {
                    ChatAction(model, "Open job chat", "job", if (state == "completed") "service" else "job", job.id)
                }
                reviewControls()
            }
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

// The step and the bottom bar must agree even while local captures are syncing.
internal class Walkthrough(
    val page: Page.JobDetails, job: Job?, work: JSONObject?, operations: List<PendingOperation>,
    extra: String?, val chooseExtra: (String?) -> Unit
) {
    val attempt = work?.optInt("attempt") ?: 0
    private val done = work?.optInt("completedSteps") ?: 0
    val failure = operations.firstOrNull { it.error != null }
    val pending = operations.filter { it.attempt == attempt }
    val index = done + pending.count { it.kind == "step" && it.step != null && it.step >= done }
    val active = work?.optString("state") == "in_progress" && failure == null &&
        pending.none { it.kind in setOf("block", "flag") }
    val blocked = work?.readEntryGate()?.state == "blocked"
    private val version = job?.checklist?.version
    val task = job?.task == true
    val count = version?.steps?.size ?: 0
    val step = version?.steps?.getOrNull(index)
    val canEdit = active && !blocked && step != null
    private val reference = work?.optJSONObject("reference")
    private val examples = reference?.optJSONArray("examples")?.entries().orEmpty().filter { it.getInt("step") == index }
    val position = if (task) job?.title.orEmpty() else reference?.optJSONArray("positions")?.optString(index).orEmpty().ifBlank { step?.defaultPosition().orEmpty() }
    val captured = (work?.optJSONArray("evidence")?.entries().orEmpty()
        .filter { it.getInt("attempt") == attempt && it.getInt("step") == index }.map { it.getString("kind") } +
        pending.filter { it.kind == "evidence" && it.step == index }.mapNotNull { it.evidenceKind }).distinct()
    val required = (step?.requiredEvidence.orEmpty() + examples.map { it.getString("kind") }).distinct()
    val kind = required.firstOrNull { it !in captured } ?: extra?.takeIf { required.isEmpty() && it !in captured }
    val exampleId = examples.firstOrNull { it.getString("kind") == kind }?.getString("mediaId")
    var options by mutableStateOf(false)
    var example by mutableStateOf<File?>(null)
    var failed by mutableStateOf(false)
    val completeLabel = when {
        task -> "Done"
        index + 1 < count -> "Complete step and continue"
        job?.checkinMode == "staffed" -> "Record key handoff"
        job?.checkinMode == "self" -> "Mark ready for self check-in"
        version?.serviceType == "cleaning" -> "Complete cleaning"
        else -> "Finish walkthrough"
    }
}

@Composable
internal fun rememberWalkthrough(model: WorkspaceModel): Walkthrough? {
    val page = model.page as? Page.JobDetails ?: return null
    if (page.jobSection != JobSection.Checklist || model.account?.role != "worker" || model.switchingRole) return null
    val work = model.work
    val operations = model.pendingWork.filter { it.group == WorkGroup.Checklist }
    val attempt = work?.optInt("attempt")
    val done = work?.optInt("completedSteps")
    val extra = remember(page, attempt, done, operations.count { it.kind == "step" }) { mutableStateOf<String?>(null) }
    val guide = remember(page, model.job, work, operations, extra.value) {
        Walkthrough(page, model.job, work, operations, extra.value) { extra.value = it }
    }
    LaunchedEffect(guide) {
        val media = guide.exampleId ?: return@LaunchedEffect
        if (!guide.canEdit) return@LaunchedEffect
        try {
            guide.example = model.referenceFile(page.id, media)
        } catch (_: IOException) {
            guide.failed = true
        }
    }
    return guide
}

@Composable
internal fun WalkthroughActions(model: WorkspaceModel, guide: Walkthrough) {
    Column(Modifier.fillMaxWidth().navigationBarsPadding().imePadding(), horizontalAlignment = Alignment.CenterHorizontally) {
        HorizontalDivider()
        Row(
            Modifier.widthIn(max = phoneWidth).fillMaxWidth().padding(horizontal = screenInset(), vertical = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically
        ) {
            PhoneBack(model)
            val kind = guide.kind
            when {
                model.work == null && model.error != null -> Button(
                    enabled = !model.busy, modifier = Modifier.weight(1f), onClick = model::reload
                ) { Text("Try again") }
                guide.blocked || guide.failed -> Button(enabled = !model.busy, modifier = Modifier.weight(1f), onClick = model::reload) {
                    Text(if (guide.failed) "Retry reference" else "Refresh checklist")
                }
                !guide.canEdit -> Spacer(Modifier.weight(1f))
                kind != null -> key(guide.page, guide.attempt, guide.index, kind) {
                    Column(Modifier.weight(1f)) {
                        LiveCapture(kind, guide.position, !model.busy && (guide.exampleId == null || guide.example != null), guide.example) {
                            model.attachWork(guide.index, kind, it, guide.page.id, guide.attempt)
                        }
                    }
                }
                else -> Button(enabled = !model.busy, modifier = Modifier.weight(1f),
                    onClick = { model.submitWork("step", guide.index) }) { Text(guide.completeLabel) }
            }
            if (model.work != null) IconButton(
                onClick = { guide.options = true },
                modifier = Modifier.semantics { contentDescription = "Job options" }
            ) { PhoneIcon(R.drawable.workspace_more, 24, MaterialTheme.colorScheme.primary) }
        }
    }
}

@Composable
private fun WorkerStop(guide: Walkthrough, step: ChecklistStep) {
    if (guide.task) {
        if (step.instructions.isNotBlank()) Text(step.instructions)
        Text("Photo or video evidence is optional.", color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (guide.captured.isNotEmpty()) Text("Captured · ${guide.captured.joinToString()}")
        if (guide.kind == null) {
            listOf("photo", "video").filterNot { it in guide.captured }.forEach { kind ->
                OutlinedButton(onClick = { guide.chooseExtra(kind) }) { Text("Add $kind") }
            }
        } else TextButton(onClick = { guide.chooseExtra(null) }) { Text("Cancel extra capture") }
        return
    }
    Text("Step ${guide.index + 1} of ${guide.count}", Modifier.semantics { liveRegion = LiveRegionMode.Polite },
        color = MaterialTheme.colorScheme.primary, style = MaterialTheme.typography.labelLarge)
    SectionHeading(step.title)
    if (step.preEntry) Text("Before entry", color = LocalPhoneColors.current.blocked)
    Detail("Where to stand", guide.position)
    if (step.instructions.isNotBlank()) Text(step.instructions)
    if (guide.captured.isNotEmpty()) Text("Captured · ${guide.captured.joinToString()}")
    val kind = guide.kind
    if (kind != null) key(kind) {
        val file = guide.example
        when {
            guide.exampleId == null -> Text("No reference $kind yet. Follow the position above.")
            guide.failed -> Text("Reference unavailable. Check your connection and try again.")
            file == null -> Text("Loading reference $kind…")
            else -> {
                Text(if (kind == "photo") "Match this photo" else "Match this video · Tap to play",
                    style = MaterialTheme.typography.titleMedium)
                ShotPreview(file, kind, "Reference $kind", Modifier.fillMaxWidth().height(176.dp))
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
