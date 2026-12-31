package com.revellc.reve

import androidx.compose.ui.res.stringResource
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
    val reportId = history.lastOrNull()?.optString("reportId")?.ifBlank { null }
    var reviewedReport by rememberSaveable(job.id, attempt, reportId) { mutableStateOf<String?>(null) }
    var noteAction by rememberSaveable(job.id, attempt, reportId) { mutableStateOf<String?>(null) }
    var note by rememberSaveable(job.id, attempt, reportId) { mutableStateOf("") }
    var selectedEvidence by rememberSaveable(job.id) { mutableStateOf<String?>(null) }

    val cleaning = job.checklist.version.serviceType == "cleaning"
    val reference = work.optJSONObject("reference")
    val current = guide?.step
    if (!worker && !job.task) {
        SectionHeading(if (cleaning) stringResource(R.string.ui_cleaning_checklist) else stringResource(R.string.ui_work_checklist))
        Text(stringResource(R.string.ui_step_progress, done, steps.size), color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
    if (gate != null) {
        val prerequisiteLabel = stringResource(if (gate.requirement == "cleaning") R.string.ui_cleaning else R.string.ui_guest_checkout)
        val entryStatus = when {
            entryBlocked -> stringResource(R.string.ui_gate_waiting, prerequisiteLabel)
            gate.releasedBy == "exception" -> stringResource(R.string.ui_entry_released_by_manager_exception)
            else -> stringResource(R.string.ui_gate_verified, prerequisiteLabel)
        }
        PhoneNotice(entryStatus, if (entryBlocked) NoticeKind.Blocked else NoticeKind.Ready)
        if (!worker) gate.prerequisiteJobId?.let { prerequisite ->
            TextButton(onClick = { model.open(Page.JobDetails(prerequisite), rememberCurrent = true) }) {
                Text(stringResource(R.string.ui_view, prerequisiteLabel))
            }
        }
        if (entryBlocked && !worker) OutlinedButton(enabled = !model.busy, border = controlBorder(!model.busy), onClick = model::reload) { Text(stringResource(R.string.ui_refresh_checklist)) }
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
    if (!worker || state != "in_progress") Text(systemLabel(status), style = MaterialTheme.typography.titleMedium)
    work.optString("completedAt").takeIf { it.isNotBlank() }?.let { Text(stringResource(R.string.ui_completed2, scheduleDate(it))) }
    if (attempt > 1) Text(stringResource(R.string.ui_attempt, attempt))
    if (worker) {
        when {
            failure != null -> PhoneNotice(stringResource(R.string.ui_sync_failed_open_job_options_then_job_details_to_review_unsynced), NoticeKind.Blocked)
            pending.isNotEmpty() -> PhoneNotice(
                if (job.task) stringResource(R.string.ui_task_update_saved_on_this_phone_waiting_for_confirmation)
                else if (current == null) stringResource(R.string.ui_all_steps_saved_on_this_phone_waiting_for_confirmation)
                else stringResource(R.string.ui_saved_on_this_phone_waiting_to_sync), NoticeKind.Info
            )
            model.usingDownloads -> PhoneNotice(stringResource(R.string.ui_working_from_a_downloaded_job), NoticeKind.Info)
        }
    }

    if (guide != null && current != null && guide.canEdit) WorkerStop(guide, current)
    if (!worker) {
        PhoneLink(stringResource(R.string.ui_job_details)) { model.open(Page.JobDetails(job.id), rememberCurrent = true) }
        if (!job.task && account.role == "manager" && state == "completed" && evidence.any { it.getInt("attempt") == attempt }) {
            ReferenceEditor(model, job.id, steps, reference)
        }
        if (job.task) {
            steps.firstOrNull()?.instructions?.takeIf { it.isNotBlank() }?.let { Detail(stringResource(R.string.ui_instructions), it) }
        } else steps.forEachIndexed { index, step ->
            HorizontalDivider()
            Text("${index + 1}. ${step.title}", style = MaterialTheme.typography.titleMedium)
            if (step.position.isNotBlank()) Detail(stringResource(R.string.ui_where_to_stand), step.position)
            if (step.instructions.isNotBlank()) Text(step.instructions)
            if (step.preEntry) Text(stringResource(R.string.ui_required_before_entry))
            if (step.requiredEvidence.isNotEmpty()) Text(stringResource(R.string.ui_required_evidence, step.requiredEvidence.map { systemLabel(it) }.joinToString()))
            Text(when {
                index < done -> stringResource(R.string.ui_complete)
                index == done && state == "in_progress" -> stringResource(R.string.ui_current_step)
                else -> stringResource(R.string.ui_pending)
            })
        }
    }

    val reviewControls: @Composable () -> Unit = {
        evidence.filter { it.getInt("attempt") == attempt }.forEach { item ->
            val title = steps[item.getInt("step")].title
            TextButton(onClick = { selectedEvidence = item.getString("mediaId") }) {
                Text(stringResource(R.string.ui_view, systemLabel(item.getString("kind"))) + " · $title")
            }
        }
        val actions = when {
            guide?.active == true && current != null -> listOf("block", "flag")
            account.role == "manager" && state in setOf("blocked", "flagged") -> buildList {
                addAll(listOf("resume", "rework"))
                val openRepair = work.optJSONObject("supplies")?.optJSONArray("claims")?.entries().orEmpty().any {
                    it.optBoolean("linked") && it.optBoolean("tracked") && it.optString("kind") == "repair" && it.isNull("resolution")
                }
                if (!openRepair) add("exception")
                if (job.checkoutAccessMethod != null) add("exception_release")
            }
            else -> emptyList()
        }
        actions.forEach { action ->
            OutlinedButton(enabled = !model.busy, border = controlBorder(!model.busy), onClick = {
                reviewedReport = if (worker) null else reportId
                noteAction = action
            }) { Text(systemLabel(operationLabel(action))) }
        }

        val earlier = evidence.filter { it.getInt("attempt") != attempt }
        if (earlier.isNotEmpty()) SectionHeading(stringResource(R.string.ui_evidence_from_earlier_attempts))
        earlier.forEach { item ->
            TextButton(onClick = { selectedEvidence = item.getString("mediaId") }) {
                val view = stringResource(R.string.ui_view, systemLabel(item.getString("kind")))
                val attemptLabel = stringResource(R.string.ui_attempt, item.getInt("attempt"))
                val step = if (job.task) null else stringResource(R.string.ui_step2, item.getInt("step") + 1)
                Text(listOfNotNull(view, attemptLabel, step).joinToString(" · "))
            }
        }
        if (history.isNotEmpty()) SectionHeading(stringResource(R.string.ui_work_history))
        history.forEach { event ->
            val kind = when (event.getString("kind")) {
                "block" -> "Blocker reported"
                "flag" -> "Flagged for review"
                "resume" -> "Work resumed"
                "rework" -> "Rework requested"
                "exception_release" -> "Exception recorded and cleaning released"
                else -> "Exception recorded"
            }
            Detail("${systemLabel(kind)} · ${event.getString("actor")} · ${scheduleDate(event.getString("at"))}", event.getString("note"))
        }
    }

    if (!worker) reviewControls()
    if (guide != null && guide.options) {
        ModalBottomSheet(onDismissRequest = { guide.options = false }) {
            Column(
                Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                SectionHeading(stringResource(R.string.ui_job_options))
                PhoneLink(stringResource(R.string.ui_job_details)) { model.open(Page.JobDetails(job.id), rememberCurrent = true) }
                gate?.prerequisiteJobId?.let { prerequisite ->
                    PhoneLink(if (gate.requirement == "cleaning") stringResource(R.string.ui_view_cleaning) else stringResource(R.string.ui_view_guest_checkout)) {
                        model.open(Page.JobDetails(prerequisite), rememberCurrent = true)
                    }
                }
                if (!model.usingDownloads) {
                    ChatAction(model, stringResource(R.string.ui_open_job_chat), "job", if (state == "completed") "service" else "job", job.id)
                }
                reviewControls()
            }
        }
    }

    val action = noteAction
    if (action != null) AlertDialog(
        onDismissRequest = { noteAction = null; note = "" },
        title = { Text(systemLabel(operationLabel(action))) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (action == "exception_release") Text(stringResource(R.string.ui_confirm_that_the_guest_has_left_and_cleaning_can_access_the_prope))
                OutlinedTextField(value = note, onValueChange = { note = it.take(2000) }, label = { Text(stringResource(R.string.ui_reason)) })
            }
        },
        confirmButton = {
            Button(enabled = note.isNotBlank() && !model.busy, onClick = {
                model.submitWork(action, note = note.trim(), reportId = reviewedReport)
                noteAction = null
                note = ""
            }) { Text(systemLabel(operationLabel(action))) }
        },
        dismissButton = { TextButton(onClick = { noteAction = null; note = "" }) { Text(stringResource(R.string.ui_cancel)) } }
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
    val index = done + pending.count { (it.kind == "step" || it.kind == "capture") && it.step != null && it.step >= done }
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
    private val explicitPosition = if (task) job?.title.orEmpty()
        else reference?.optJSONArray("positions")?.optString(index).orEmpty().ifBlank { step?.position.orEmpty() }
    val position: String
        @Composable get() = if (task || explicitPosition.isNotBlank()) explicitPosition
            else systemLabel(step?.defaultPosition().orEmpty())
    val captured = (work?.optJSONArray("evidence")?.entries().orEmpty()
        .filter { it.getInt("attempt") == attempt && it.getInt("step") == index }.map { it.getString("kind") } +
        pending.filter { it.kind == "evidence" && it.step == index }.mapNotNull { it.evidenceKind }).distinct()
    // Older downloads may still contain zero or two choices. Match migration 020.
    private val required = if (step?.preEntry == true) "photo" else step?.requiredEvidence?.firstOrNull() ?: "photo"
    val kind = (if (task) extra else required)?.takeUnless { it in captured }
    val exampleId = examples.firstOrNull { it.getString("kind") == kind }?.getString("mediaId")
    var options by mutableStateOf(false)
    var example by mutableStateOf<File?>(null)
    var failed by mutableStateOf(false)
    // Only a legacy upload can leave an accepted capture waiting for a step operation.
    val completeLabel = if (task) "Done" else "Continue"
}

@Composable
internal fun rememberWalkthrough(model: WorkspaceModel): Walkthrough? {
    val page = model.page as? Page.JobDetails ?: return null
    if (page.jobSection != JobSection.Checklist || model.account?.role != "worker") return null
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
                ) { Text(stringResource(R.string.ui_try_again)) }
                guide.blocked || guide.failed -> Button(enabled = !model.busy, modifier = Modifier.weight(1f), onClick = model::reload) {
                    Text(if (guide.failed) stringResource(R.string.ui_retry_reference) else stringResource(R.string.ui_refresh_checklist))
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
                    onClick = { model.submitWork("step", guide.index) }) { Text(systemLabel(guide.completeLabel)) }
            }
            val optionsLabel = stringResource(R.string.ui_job_options)
            if (model.work != null) IconButton(
                onClick = { guide.options = true },
                modifier = Modifier.semantics { contentDescription = optionsLabel }
            ) { PhoneIcon(R.drawable.workspace_more, 24, MaterialTheme.colorScheme.primary) }
        }
    }
}

@Composable
private fun WorkerStop(guide: Walkthrough, step: ChecklistStep) {
    if (guide.task) {
        if (step.instructions.isNotBlank()) Text(step.instructions)
        Text(stringResource(R.string.ui_photo_or_video_evidence_is_optional), color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (guide.captured.isNotEmpty()) Text(stringResource(R.string.ui_captured, guide.captured.map { systemLabel(it) }.joinToString()))
        if (guide.kind == null) {
            listOf("photo", "video").filterNot { it in guide.captured }.forEach { kind ->
                OutlinedButton(onClick = { guide.chooseExtra(kind) }) { Text(stringResource(R.string.ui_add, systemLabel(kind))) }
            }
        } else TextButton(onClick = { guide.chooseExtra(null) }) { Text(stringResource(R.string.ui_cancel_extra_capture)) }
        return
    }
    Text(stringResource(R.string.ui_step_of, guide.index + 1, guide.count), Modifier.semantics { liveRegion = LiveRegionMode.Polite },
        color = MaterialTheme.colorScheme.primary, style = MaterialTheme.typography.labelLarge)
    SectionHeading(step.title)
    if (step.preEntry) Text(stringResource(R.string.ui_before_entry), color = LocalPhoneColors.current.blocked)
    Detail(stringResource(R.string.ui_where_to_stand), guide.position)
    if (step.instructions.isNotBlank()) Text(step.instructions)
    if (guide.captured.isNotEmpty()) Text(stringResource(R.string.ui_captured, guide.captured.map { systemLabel(it) }.joinToString()))
    val kind = guide.kind
    if (kind != null) key(kind) {
        val file = guide.example
        when {
            guide.exampleId == null -> Text(stringResource(R.string.ui_no_reference_yet_follow_the_position_above, systemLabel(kind)))
            guide.failed -> Text(stringResource(R.string.ui_reference_unavailable_check_your_connection_and_try_again))
            file == null -> Text(stringResource(R.string.ui_loading_reference, systemLabel(kind)))
            else -> {
                Text(if (kind == "photo") stringResource(R.string.ui_match_this_photo) else stringResource(R.string.ui_match_this_video_tap_to_play),
                    style = MaterialTheme.typography.titleMedium)
                ShotPreview(file, kind, "${stringResource(R.string.ui_reference)} · ${systemLabel(kind)}", Modifier.fillMaxWidth().height(176.dp))
            }
        }
    }
}

@Composable
private fun ReferenceEditor(model: WorkspaceModel, jobId: String, steps: List<ChecklistStep>, reference: JSONObject?) {
    var editing by rememberSaveable(jobId) { mutableStateOf(false) }
    val source = reference?.optBoolean("isSource") == true
    if (source) {
        PhoneNotice(stringResource(R.string.ui_this_is_the_reference_walkthrough), NoticeKind.Info)
        return
    }
    if (!editing) {
        Button(onClick = { editing = true }) { Text(if (reference == null) stringResource(R.string.ui_set_as_reference) else stringResource(R.string.ui_replace_reference)) }
        return
    }
    var positions by rememberSaveable(jobId) { mutableStateOf(steps.mapIndexed { i, step -> reference?.optJSONArray("positions")?.optString(i).orEmpty().ifBlank { step.position } }) }
    Text(stringResource(R.string.ui_workers_assigned_this_property_and_checklist_will_see_the_last_ph))
    steps.forEachIndexed { index, step ->
        NotesField("${index + 1}. ${step.title} · ${stringResource(R.string.ui_where_to_stand)}", positions[index]) { text ->
            positions = positions.toMutableList().apply { set(index, text.take(300)) }
        }
    }
    Button(enabled = !model.busy && positions.all { it.isNotBlank() }, onClick = {
        model.selectReference(positions)
    }) { Text(if (reference == null) stringResource(R.string.ui_use_this_walkthrough) else stringResource(R.string.ui_confirm_replacement)) }
    TextButton(onClick = { editing = false }) { Text(stringResource(R.string.ui_cancel)) }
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
        title = { Text(if (photo) stringResource(R.string.ui_checklist_photo) else stringResource(R.string.ui_checklist_video)) },
        text = {
            val media = file
            when {
                loadError -> Text(stringResource(R.string.ui_could_not_open_this_evidence_check_your_connection_and_try_again))
                media != null -> ShotPreview(media, if (photo) "photo" else "video", stringResource(R.string.ui_checklist_evidence),
                    Modifier.fillMaxWidth().height(240.dp))
                else -> Text(stringResource(R.string.ui_loading_evidence))
            }
        },
        confirmButton = { TextButton(onClick = close) { Text(stringResource(R.string.ui_close)) } }
    )
}
