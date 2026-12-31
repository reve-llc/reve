package com.revellc.reve

import androidx.compose.ui.res.stringResource
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter

private val dayLabel: DateTimeFormatter
    @Composable get() = DateTimeFormatter.ofPattern("EEEE, d MMMM", androidx.compose.ui.platform.LocalConfiguration.current.locales[0])
private val clockLabel get() = DateTimeFormatter.ofPattern("HH:mm")

private val Job.startTime: Instant?
    get() = (schedule?.scheduledAt ?: schedule?.dueAt)?.let(::apiInstant)

private fun Job.listStatus() = when {
    unassigned -> JobStatus.Unassigned
    workState == "completed" -> JobStatus.Complete
    workState == "exception" -> JobStatus.Exception
    entryGate?.state == "blocked" || workState == "blocked" -> JobStatus.Blocked
    workState == "flagged" -> JobStatus.Flagged
    entryGate?.state == "released" && checkinMode != null -> JobStatus.Ready
    workState == "in_progress" && startTime?.isAfter(Instant.now()) != true -> JobStatus.InProgress
    startTime == null -> JobStatus.Unscheduled
    else -> JobStatus.Scheduled
}

private enum class JobStatus(val label: String, val icon: Int) {
    Unassigned("Unassigned", R.drawable.workspace_blocked),
    Complete("Complete", R.drawable.workspace_check),
    Blocked("Blocked", R.drawable.workspace_blocked),
    Flagged("Flagged", R.drawable.workspace_blocked),
    Ready("Ready", R.drawable.workspace_check),
    InProgress("In progress", R.drawable.workspace_active),
    Unscheduled("Unscheduled", R.drawable.workspace_scheduled),
    Scheduled("Scheduled", R.drawable.workspace_scheduled),
    Exception("Exception", R.drawable.workspace_scheduled)
}

@Composable
private fun JobStatus.ink(): Color = when (this) {
    JobStatus.Complete, JobStatus.Ready -> LocalPhoneColors.current.ready
    JobStatus.Unassigned, JobStatus.Blocked, JobStatus.Flagged -> LocalPhoneColors.current.blocked
    JobStatus.InProgress -> MaterialTheme.colorScheme.primary
    else -> MaterialTheme.colorScheme.onSurfaceVariant
}

@Composable
private fun StatusText(status: JobStatus) {
    Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
        PhoneIcon(status.icon, 14, status.ink())
        Text(systemLabel(status.label), style = MaterialTheme.typography.labelMedium, color = status.ink())
    }
}

@Composable
internal fun PhoneLink(label: String, action: () -> Unit) {
    TextButton(onClick = action, modifier = Modifier.heightIn(min = 48.dp)) {
        Text(label, Modifier.weight(1f, fill = false).padding(end = 8.dp))
        PhoneIcon(R.drawable.workspace_arrow, 17)
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun JobsPage(model: WorkspaceModel, propertyName: String? = null) {
    val zone = ZoneId.systemDefault()
    val today = LocalDate.now(zone)
    val root = propertyName == null
    val role = model.account?.role
    var propertyId by rememberSaveable { mutableStateOf<String?>(null) }
    var attention by rememberSaveable { mutableStateOf(false) }
    var filterOpen by rememberSaveable { mutableStateOf(false) }

    if (!root) PhoneBack(model, Page.Properties)
    FlowRow(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalArrangement = Arrangement.spacedBy(8.dp)
    ) {
        Text(propertyName ?: dayLabel.format(today), Modifier.align(Alignment.CenterVertically),
            color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (root && model.account?.roles?.contains("manager") == true) {
            Button(onClick = { model.open(Page.ScheduleProperty, rememberCurrent = true) }) { Text(stringResource(R.string.ui_schedule_job)) }
        }
    }

    val downloaded = model.downloadedJobs.takeIf { root && role == "worker" }.orEmpty().associateBy(Job::id)
    val all = (model.jobs + downloaded.values).distinctBy(Job::id)
    if (root) {
        val properties = all.distinctBy(Job::propertyId).sortedBy(Job::propertyName)
        val selected = properties.firstOrNull { it.propertyId == propertyId }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Box {
                OutlinedButton(
                    onClick = { filterOpen = true },
                    modifier = Modifier.heightIn(min = 48.dp),
                    border = controlBorder(),
                    shape = filterShape
                ) {
                    Text(selected?.propertyName ?: stringResource(R.string.ui_all_properties), Modifier.widthIn(max = 172.dp))
                    Box(Modifier.padding(start = 8.dp)) { PhoneIcon(R.drawable.workspace_down, 16) }
                }
                DropdownMenu(expanded = filterOpen, onDismissRequest = { filterOpen = false }) {
                    DropdownMenuItem(text = { Text(stringResource(R.string.ui_all_properties)) }, onClick = { propertyId = null; filterOpen = false })
                    properties.forEach { property ->
                        DropdownMenuItem(
                            text = { Text(property.propertyName) },
                            onClick = { propertyId = property.propertyId; filterOpen = false }
                        )
                    }
                }
            }
            FilterChip(
                shape = filterShape,
                border = controlBorder(),
                selected = attention,
                onClick = { attention = !attention },
                label = { Text(stringResource(R.string.ui_needs_attention)) },
                modifier = Modifier.heightIn(min = 48.dp)
            )
        }
    }
    val activeFilter = propertyId?.takeIf { id -> all.any { it.propertyId == id } }
    val shown = all.filter { job ->
        (activeFilter == null || job.propertyId == activeFilter) &&
            (!attention || job.unassigned || job.openClaims > 0 || job.listStatus() in setOf(JobStatus.Blocked, JobStatus.Flagged))
    }
    if (root && model.usingDownloads) {
        PhoneNotice(stringResource(R.string.ui_showing_downloaded_jobs_reconnect_to_refresh_assignments), NoticeKind.Info)
        TextButton(onClick = model::reload, enabled = !model.busy) { Text(stringResource(R.string.ui_refresh_jobs)) }
    }
    if (shown.isEmpty() && !model.busy && model.error == null) {
        Text(when {
            model.usingDownloads && all.isEmpty() -> stringResource(R.string.ui_no_jobs_downloaded_connect_to_load_your_assignments)
            all.isEmpty() -> stringResource(R.string.ui_no_assigned_jobs_yet)
            else -> stringResource(R.string.ui_no_jobs_match_these_filters)
        })
        if (all.isNotEmpty() && root) {
            TextButton(onClick = { propertyId = null; attention = false }) { Text(stringResource(R.string.ui_clear_filters)) }
        }
    }
    val byDay = shown.sortedBy(Job::startTime).groupBy { it.startTime?.atZone(zone)?.toLocalDate() }
    val upcoming = byDay.keys.filterNotNull().filter { it >= today }.sorted()
    val earlier = byDay.keys.filterNotNull().filter { it < today }.sortedDescending()
    (upcoming + earlier + listOf(null)).forEach { day ->
        val jobs = byDay[day] ?: return@forEach
        Column {
            if (day != today || !root) {
                Text(day?.let(dayLabel::format) ?: stringResource(R.string.ui_unscheduled), Modifier.padding(bottom = 6.dp),
                    style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            HorizontalDivider()
            jobs.forEach { job ->
                val status = job.listStatus()
                val time = job.startTime?.let { clockLabel.withZone(zone).format(it) }
                val claims = job.openClaims.takeIf { it > 0 }?.let { androidx.compose.ui.res.pluralStringResource(R.plurals.open_claims, it, it) }
                PhoneJobRow(
                    job = job, time = time, status = status, showProperty = root,
                    context = listOfNotNull(stringResource(R.string.ui_task).takeIf { job.task }, stringResource(R.string.ui_automatic).takeIf { job.automatic }, stringResource(R.string.ui_downloaded).takeIf { job.id in downloaded }, claims).joinToString(" · "),
                    onOpen = {
                        val section = if (model.account?.access?.actor("worker")?.jobs?.contains(job.id) == true && job.checklist != null && job.checkinMode == null) {
                            JobSection.Checklist
                        } else JobSection.Overview
                        model.open(Page.JobDetails(job.id, section = section), rememberCurrent = true)
                    }
                )
                HorizontalDivider()
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PhoneJobRow(
    job: Job, time: String?, status: JobStatus, showProperty: Boolean, context: String, onOpen: () -> Unit
) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = 64.dp).clickable(role = Role.Button, onClick = onOpen)
            .padding(vertical = 8.dp, horizontal = 2.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        verticalAlignment = Alignment.CenterVertically
    ) {
        if (time != null) QueueTime(time)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(job.title, style = MaterialTheme.typography.titleMedium)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                if (showProperty) Text(job.propertyName, style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant)
                StatusText(status)
            }
            if (context.isNotBlank()) Text(context, style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        PhoneIcon(R.drawable.workspace_next, 16, MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
private fun QueueTime(time: String) {
    Text(
        time, Modifier.widthIn(min = 43.dp),
        style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.Bold,
        color = MaterialTheme.colorScheme.onSurfaceVariant
    )
}

@Composable
internal fun GuestHandoverScreen(model: WorkspaceModel) {
    PhoneBack(model)
    val checkin = model.handoverJobs.lastOrNull() ?: return
    val arrival = checkin.schedule?.guestArrivalAt?.let(::apiInstant) ?: checkin.startTime
    Text(listOfNotNull(checkin.propertyName, arrival?.let {
        stringResource(R.string.ui_arrival_at) + clockLabel.withZone(ZoneId.systemDefault()).format(it)
    }).joinToString(" · "), color = MaterialTheme.colorScheme.onSurfaceVariant)
    val gate = checkin.entryGate ?: return
    val blocked = gate.state == "blocked"
    val cleaning = model.handoverJobs.firstOrNull { it.id == gate.prerequisiteJobId }
    PhoneNotice(
        when {
            blocked && gate.requirement == "cleaning" && cleaning?.workState != "completed" ->
                stringResource(R.string.ui_check_in_is_blocked_until_cleaning_is_complete)
            blocked -> stringResource(R.string.ui_check_in_is_blocked_until_the_property_is_ready)
            gate.releasedBy == "exception" -> stringResource(R.string.ui_check_in_was_released_by_a_manager_exception)
            else -> stringResource(R.string.ui_cleaning_is_complete_check_in_can_proceed)
        },
        if (blocked) NoticeKind.Blocked else NoticeKind.Ready
    )
    val line = MaterialTheme.colorScheme.outlineVariant
    Column {
        HorizontalDivider()
        model.handoverJobs.forEachIndexed { index, job ->
            val status = job.listStatus()
            val linked = job.id != checkin.id
            val modifier = if (linked) Modifier.clickable(role = Role.Button) {
                val section = if (model.account?.role == "worker" && job.checklist != null) {
                    JobSection.Checklist
                } else JobSection.Overview
                model.open(Page.JobDetails(job.id, section = section), rememberCurrent = true)
            } else Modifier
            Row(
                modifier.fillMaxWidth().heightIn(min = 69.dp).drawBehind {
                    val x = 17.dp.toPx()
                    val center = size.height / 2f
                    val top = if (index == 0) center else 0f
                    val bottom = if (index == model.handoverJobs.lastIndex) center else size.height
                    drawLine(line, Offset(x, top), Offset(x, bottom), 1.dp.toPx())
                }.padding(vertical = 7.dp),
                horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically
            ) {
                Surface(shape = CircleShape, color = MaterialTheme.colorScheme.surfaceVariant) {
                    Box(Modifier.padding(8.dp)) { PhoneIcon(status.icon, 18, status.ink()) }
                }
                Column(Modifier.weight(1f)) {
                    Text(job.title, style = MaterialTheme.typography.titleMedium)
                    Text(systemLabel(status.label), style = MaterialTheme.typography.labelMedium, color = status.ink())
                }
                job.startTime?.let {
                    QueueTime(clockLabel.withZone(ZoneId.systemDefault()).format(it))
                }
                if (linked) PhoneIcon(R.drawable.workspace_next, 16, MaterialTheme.colorScheme.onSurfaceVariant)
                else Spacer(Modifier.width(16.dp))
            }
        }
    }
}

internal val Page.JobDetails.jobSection: JobSection
    get() = if (sourceClaimId != null) JobSection.Supplies else section

@Composable
internal fun FocusedJobScreen(model: WorkspaceModel, page: Page.JobDetails, guide: Walkthrough? = null) {
    if (guide == null) PhoneBack(model)
    val job = model.job ?: return
    val section = page.jobSection
    val chatKind = if ((model.work?.optString("state") ?: job.workState) == "completed") "service" else "job"
    val date = job.startTime?.let { scheduleDate(it.toString()) }
    val supporting = if (section == JobSection.Supplies || section == JobSection.Visit) job.title else job.propertyName
    Text(listOfNotNull(supporting, date).joinToString(" · "), color = MaterialTheme.colorScheme.onSurfaceVariant)
    if ((job.checkinMode != null || job.checkoutAccessMethod != null) && model.account?.role != "owner"
        && section in listOf(JobSection.Overview, JobSection.Checklist)) StockScreen(model, job.id)
    when (section) {
        JobSection.Overview -> JobOverview(model, job, chatKind)
        JobSection.Checklist -> JobWorkScreen(model, job, guide)
        JobSection.Supplies -> JobSuppliesScreen(model, job)
        JobSection.Visit -> JobVisitScreen(model)
    }
}

@Composable
private fun JobOverview(model: WorkspaceModel, job: Job, chatKind: String) {
    StatusText(job.listStatus())
    val gate = model.work?.readEntryGate() ?: job.entryGate
    if (gate?.state == "blocked") {
        val waiting = stringResource(if (gate.requirement == "cleaning") R.string.msg_guest_readiness else R.string.ui_guest_checkout)
        PhoneNotice(stringResource(R.string.ui_waiting_for, waiting), NoticeKind.Blocked)
    }
    if (job.checkinMode != null && gate != null) {
        Button(onClick = { model.open(Page.GuestHandover(job.id), rememberCurrent = true) }) {
            Text(stringResource(R.string.ui_view_guest_handover))
        }
    }
    if (job.unassigned && model.account?.role == "manager") {
        if (model.workers.isEmpty()) PhoneNotice(stringResource(R.string.ui_invite_a_worker_to_this_property_to_assign_the_job), NoticeKind.Blocked)
        else {
            var selected by remember { mutableStateOf<PropertyWorker?>(null) }
            val prompt = stringResource(R.string.ui_choose_a_worker)
            Choice(stringResource(R.string.ui_worker), selected, listOf(null) + model.workers, { it?.name ?: prompt }) { selected = it }
            Button(enabled = !model.busy && selected != null, onClick = { selected?.let(model::assignJob) }) { Text(stringResource(R.string.ui_assign_job)) }
        }
    } else Detail(stringResource(R.string.ui_assigned_worker), job.workerName)
    Detail(stringResource(R.string.ui_access_instructions), job.accessInstructions)
    if (job.checklist != null) {
        PhoneLink(if (job.task) stringResource(R.string.ui_task_and_evidence) else stringResource(R.string.ui_work_checklist)) { model.open(Page.JobDetails(job.id, section = JobSection.Checklist), rememberCurrent = true) }
    }
    if (model.work != null) {
        PhoneLink(stringResource(R.string.ui_visit)) { model.open(Page.JobDetails(job.id, section = JobSection.Visit), rememberCurrent = true) }
    }
    if (model.work?.has("supplies") == true) {
        PhoneLink(stringResource(R.string.ui_supplies_and_claims2)) { model.open(Page.JobDetails(job.id, section = JobSection.Supplies, review = model.account?.role == "manager"), rememberCurrent = true) }
    }
    if (model.account?.role == "worker" && model.account?.access?.actor("manager")?.jobs?.contains(job.id) == true) {
        PhoneLink(stringResource(R.string.ui_review_job_and_claims)) { model.open(Page.JobDetails(job.id, review = true), true) }
    }
    JobOfflineControls(model, job)
    if (!model.usingDownloads) {
        if (model.account?.role != "owner") ChatAction(model, stringResource(R.string.ui_open_job_chat), "job", chatKind, job.id)
        if (model.account?.role != "worker") {
            val label = if (model.account?.role == "manager") "Discuss with owner" else "Discuss job"
            ChatAction(model, systemLabel(label), "property", chatKind, job.id)
        }
        if (model.account?.role == "owner" || model.account?.role == "manager") {
            PhoneLink(stringResource(R.string.ui_find_linked_stays)) { model.open(Page.Stays(job = job.id), rememberCurrent = true) }
        }
        PhoneLink(stringResource(R.string.ui_property_details)) { model.open(Page.PropertyDetails(job.propertyId), rememberCurrent = true) }
    }
    job.sourceClaimJobId?.let { source ->
        PhoneLink(stringResource(R.string.ui_view_source_claim)) { model.open(Page.JobDetails(source, section = JobSection.Supplies), rememberCurrent = true) }
    }
    if (job.linkedCleaningJobs.isNotEmpty() || job.linkedCheckinJobs.isNotEmpty()) {
        SectionHeading(stringResource(R.string.ui_related_jobs))
        (job.linkedCleaningJobs + job.linkedCheckinJobs).distinctBy(LinkedTurnoverJob::id).forEach { linked ->
            PhoneLink(linked.title) { model.open(Page.JobDetails(linked.id), rememberCurrent = true) }
        }
    }
    JobPlanDetails(job)
}
