package com.revellc.reve

import android.app.DatePickerDialog
import android.app.TimePickerDialog
import android.text.format.DateFormat
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import java.time.Instant
import java.time.LocalDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

data class ChecklistStep(val title: String = "", val instructions: String = "")
data class ChecklistVersion(
    val id: String, val templateId: String, val title: String, val serviceType: String,
    val version: Int, val steps: List<ChecklistStep>
)
data class PropertyWorker(val id: String, val name: String)
data class PropertyChecklistSettings(val instructions: String, val problemSpots: List<String>)
data class AssignedChecklist(
    val version: ChecklistVersion, val propertyInstructions: String, val problemSpots: List<String>
)
data class JobSchedule(
    val accessStart: String, val accessEnd: String, val scheduledAt: String?, val dueAt: String?,
    val guestArrivalAt: String?
)
data class JobDraft(
    val title: String, val propertyId: String, val workerId: String, val checklistVersionId: String,
    val accessStart: String, val accessEnd: String, val scheduledAt: String?,
    val guestArrivalAt: String?, val leadMinutes: Int?
)

private fun serviceName(value: String) = value.replace('_', ' ').replaceFirstChar { it.uppercase() }

private val localDateTimeFormat = DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.SHORT)

internal fun scheduleDate(time: String): String =
    localDateTimeFormat.withZone(ZoneId.systemDefault()).format(Instant.parse(time))

@Composable
internal fun ChecklistTemplatesScreen(model: WorkspaceModel) {
    var selectedId by remember { mutableStateOf<String?>(null) }
    val previous = model.templates.find { it.templateId == selectedId }
    TextButton(onClick = model::back) { Text("Jobs") }
    Heading("Checklist templates")
    model.templates.forEach { template ->
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(template.title, fontWeight = FontWeight.SemiBold)
            Text("${serviceName(template.serviceType)}, version ${template.version}")
            TextButton(enabled = !model.busy, onClick = { selectedId = template.templateId }) {
                Text("Update ${template.title}")
            }
        }
        HorizontalDivider()
    }
    if (previous != null) {
        TextButton(enabled = !model.busy, onClick = { selectedId = null }) { Text("New checklist template") }
    }
    key(previous?.id ?: model.publishedTemplateId) {
        ChecklistEditor(model, previous)
    }
}

private data class StepRow(val id: Int, val step: ChecklistStep)

@Composable
private fun ChecklistEditor(model: WorkspaceModel, previous: ChecklistVersion?) {
    var title by remember { mutableStateOf("") }
    var service by remember { mutableStateOf("") }
    var rows by remember { mutableStateOf(
        (previous?.steps ?: listOf(ChecklistStep())).mapIndexed { index, step -> StepRow(index, step) }
    ) }
    var nextId by remember { mutableStateOf(rows.size) }

    if (previous == null) {
        SectionHeading("New checklist template")
        Field("Checklist title", title, { title = it.take(120) })
        Field("Service type", service, { service = it.take(48) })
    } else {
        SectionHeading("Update ${previous.title}")
    }
    SectionHeading("Steps")
    rows.forEachIndexed { index, row ->
        key(row.id) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("Step ${index + 1}", fontWeight = FontWeight.SemiBold)
                Field("Step title", row.step.title, { value ->
                    rows = rows.map { if (it.id == row.id) it.copy(step = it.step.copy(title = value.take(120))) else it }
                })
                NotesField("Step instructions", row.step.instructions, { value ->
                    rows = rows.map { if (it.id == row.id) it.copy(step = it.step.copy(instructions = value.take(600))) else it }
                })
                if (rows.size > 1) TextButton(onClick = { rows = rows.filterNot { it.id == row.id } }) {
                    Text("Remove step ${index + 1}")
                }
            }
        }
    }
    OutlinedButton(enabled = rows.size < 32, onClick = { rows = rows + StepRow(nextId++, ChecklistStep()) }) { Text("Add step") }
    Button(
        enabled = !model.busy && rows.all { it.step.title.isNotBlank() } &&
            (previous != null || title.isNotBlank() && service.isNotBlank()),
        onClick = { model.saveTemplate(previous, title, service, rows.map { it.step }) }
    ) { Text(if (previous == null) "Create checklist template" else "Publish new version") }
}

@Composable
internal fun PropertyChecklistScreen(model: WorkspaceModel) {
    TextButton(onClick = model::back) { Text("Property") }
    Heading("Property checklist instructions")
    val property = model.property ?: return
    SectionHeading(property.name)
    val service = model.settingsService
    if (service == null) {
        TextButton(onClick = { model.open(Page.ChecklistTemplates, rememberCurrent = true) }) { Text("Create a checklist template") }
        return
    }
    Choice("Service type", service, model.templates.map { it.serviceType }.distinct(), ::serviceName) {
        model.selectChecklistService(property.id, it)
    }
    model.settings?.let { settings ->
        key(service, settings) { PropertyInstructionsForm(model, property.id, service, settings) }
    }
}

@Composable
private fun PropertyInstructionsForm(
    model: WorkspaceModel, propertyId: String, service: String, settings: PropertyChecklistSettings
) {
    var instructions by remember { mutableStateOf(settings.instructions) }
    var spots by remember { mutableStateOf(settings.problemSpots.joinToString("\n")) }

    NotesField("Instructions", instructions, { instructions = it.take(2000) })
    NotesField("Recurring problem spots (one per line)", spots, { spots = it })
    Button(enabled = !model.busy, onClick = {
        val entries = spots.lineSequence().map(String::trim).filter(String::isNotEmpty).toList()
        model.savePropertySettings(propertyId, service, PropertyChecklistSettings(instructions, entries))
    }) { Text("Save instructions") }
}

@Composable
internal fun ScheduleJobScreen(model: WorkspaceModel) {
    TextButton(onClick = model::back) { Text("Property") }
    Heading("Schedule a job")
    val property = model.property ?: return
    SectionHeading(property.name)
    if (model.workers.isEmpty()) {
        Text("Invite a worker to ${property.name} before scheduling a job.")
        return
    }
    if (model.templates.isEmpty()) {
        TextButton(onClick = { model.open(Page.ChecklistTemplates, rememberCurrent = true) }) { Text("Create a checklist template") }
        return
    }
    ScheduleJobForm(model, property, model.workers, model.templates)
}

@Composable
private fun ScheduleJobForm(
    model: WorkspaceModel, property: Property, workers: List<PropertyWorker>, templates: List<ChecklistVersion>
) {
    var title by remember { mutableStateOf("") }
    var worker by remember { mutableStateOf(workers.first()) }
    var template by remember { mutableStateOf(templates.first()) }
    var relative by remember { mutableStateOf(false) }
    var scheduledAt by remember { mutableStateOf<String?>(null) }
    var guestArrivalAt by remember { mutableStateOf<String?>(null) }
    var lead by remember { mutableStateOf("") }
    var accessStart by remember { mutableStateOf<String?>(null) }
    var accessEnd by remember { mutableStateOf<String?>(null) }
    val minutes = lead.toIntOrNull()
    val validTime = if (relative) guestArrivalAt != null && minutes != null && minutes > 0 else scheduledAt != null

    Field("Job title", title, { title = it.take(120) })
    Choice("Assigned worker", worker, workers, PropertyWorker::name, { worker = it })
    Choice("Checklist version", template, templates, { "${it.title}, version ${it.version}" }, { template = it })
    SectionHeading("Schedule")
    Text("Times use your device time zone (${ZoneId.systemDefault().id}).")
    Choice("Scheduling method", relative, listOf(false, true), { if (it) "Before guest arrival" else "Manual" }, { relative = it })
    if (relative) {
        DateTimeField("Guest arrival", guestArrivalAt, { guestArrivalAt = it })
        Field("Minutes before guest arrival", lead, { lead = it.filter(Char::isDigit).take(10) }, KeyboardType.Number)
    } else {
        DateTimeField("Scheduled time", scheduledAt, { scheduledAt = it })
    }
    DateTimeField("Access window start", accessStart, { accessStart = it })
    DateTimeField("Access window end", accessEnd, { accessEnd = it })
    Button(
        enabled = !model.busy && title.isNotBlank() && validTime && accessStart != null && accessEnd != null,
        onClick = {
            model.scheduleJob(JobDraft(
                title, property.id, worker.id, template.id, checkNotNull(accessStart), checkNotNull(accessEnd),
                scheduledAt.takeUnless { relative }, guestArrivalAt.takeIf { relative }, minutes.takeIf { relative }
            ))
        }
    ) { Text("Schedule job") }
}

@Composable
private fun DateTimeField(label: String, time: String?, onSelect: (String) -> Unit) {
    val context = LocalContext.current
    OutlinedButton(onClick = {
        val zone = ZoneId.systemDefault()
        val selected = time?.let { LocalDateTime.ofInstant(Instant.parse(it), zone) } ?: LocalDateTime.now(zone)
        DatePickerDialog(context, { _, year, month, day ->
            TimePickerDialog(context, { _, hour, minute ->
                val value = LocalDateTime.of(year, month + 1, day, hour, minute)
                onSelect(value.atZone(zone).toInstant().toString())
            }, selected.hour, selected.minute, DateFormat.is24HourFormat(context)).show()
        }, selected.year, selected.monthValue - 1, selected.dayOfMonth).show()
    }) {
        Text(if (time == null) label else "$label · ${scheduleDate(time)}")
    }
}

@Composable
private fun SectionHeading(text: String) {
    Text(text, Modifier.semantics { heading() }, style = MaterialTheme.typography.titleLarge)
}

@Composable
private fun NotesField(label: String, value: String, onChange: (String) -> Unit) {
    OutlinedTextField(
        value = value, onValueChange = onChange, label = { Text(label) },
        modifier = Modifier.fillMaxWidth(), minLines = 2
    )
}

@Composable
internal fun JobPlanDetails(job: Job) {
    val schedule = job.schedule ?: return
    val checklist = job.checklist ?: return
    val time = schedule.scheduledAt ?: checkNotNull(schedule.dueAt)
    SectionHeading("Schedule")
    Text("Device time (${ZoneId.systemDefault().id})")
    Detail(if (schedule.scheduledAt != null) "Scheduled time" else "Due time", scheduleDate(time))
    schedule.guestArrivalAt?.let { Detail("Guest arrival", scheduleDate(it)) }
    Detail("Access window", "${scheduleDate(schedule.accessStart)} – ${scheduleDate(schedule.accessEnd)}")
    SectionHeading("${checklist.version.title}, version ${checklist.version.version}")
    Text(serviceName(checklist.version.serviceType))
    if (checklist.propertyInstructions.isNotEmpty()) Detail("Property instructions", checklist.propertyInstructions)
    if (checklist.problemSpots.isNotEmpty()) {
        Text("Recurring problem spots", fontWeight = FontWeight.SemiBold)
        checklist.problemSpots.forEach { Text(it) }
    }
    checklist.version.steps.forEachIndexed { index, step ->
        val title = "${index + 1}. ${step.title}"
        if (step.instructions.isEmpty()) Text(title, fontWeight = FontWeight.SemiBold)
        else Detail(title, step.instructions)
    }
}
