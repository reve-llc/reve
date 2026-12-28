package com.revellc.reve

import android.app.DatePickerDialog
import android.app.TimePickerDialog
import android.text.format.DateFormat
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import org.json.JSONArray
import org.json.JSONObject
import java.time.Instant
import java.time.LocalDateTime
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

data class ChecklistStep(
    val title: String = "", val instructions: String = "",
    val requiredEvidence: List<String> = listOf("photo"), val preEntry: Boolean = false, val position: String = ""
)
data class ChecklistVersion(
    val id: String, val templateId: String, val title: String, val serviceType: String,
    val version: Int, val steps: List<ChecklistStep>
)
data class PropertyWorker(val id: String, val name: String)
data class PropertyChecklistSettings(
    val instructions: String, val problemSpots: List<String>, val evidenceSteps: List<ChecklistStep> = emptyList(),
    val supplies: List<SupplyItem> = emptyList(), val fulfillment: FulfillmentPolicy? = null, val accessInstructions: String? = null
)
// Every service form edits the same property-wide policy and entry text.
internal fun PropertyChecklistSettings.changesFrom(original: PropertyChecklistSettings) = copy(
    fulfillment = fulfillment.takeUnless { it == (original.fulfillment ?: FulfillmentPolicy()) },
    accessInstructions = accessInstructions.takeUnless { it == original.accessInstructions.orEmpty() }
)

data class FulfillmentPolicy(
    val mode: String = "storage_only", val storage: String = "", val eligibleItems: List<String> = emptyList(),
    val cap: String = "", val currency: String = ""
) {
    constructor(value: JSONObject) : this(
        value.getString("mode"), value.optString("storage"),
        value.optJSONArray("eligibleItems")?.let { items -> List(items.length()) { items.getString(it) } }.orEmpty(),
        value.optString("cap"), value.optString("currency")
    )
    fun json() = JSONObject().put("mode", mode).put("storage", storage)
        .put("eligibleItems", JSONArray(eligibleItems)).put("cap", cap).put("currency", currency)
}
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
    val guestArrivalAt: String?, val leadMinutes: Int?, val sourceClaimId: String? = null,
    val checkoutAccessMethod: String? = null, val prerequisiteJobId: String? = null, val checkinMode: String? = null,
    val instructions: String? = null
)

internal fun serviceName(value: String) =
    if (value == "guest_checkin") "Guest check-in" else value.replace('_', ' ').replaceFirstChar { it.uppercase() }

private val localDateTimeFormat = DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.SHORT)

// Older Android versions only accept Z in Instant.parse. The API also sends numeric offsets.
internal fun apiInstant(time: String): Instant = OffsetDateTime.parse(time).toInstant()

internal fun scheduleDate(time: String): String =
    localDateTimeFormat.withZone(ZoneId.systemDefault()).format(apiInstant(time))

@Composable
internal fun ChecklistTemplatesScreen(model: WorkspaceModel) {
    var selectedId by remember { mutableStateOf<String?>(null) }
    val previous = model.templates.find { it.templateId == selectedId }
    PhoneBack(model, Page.More)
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
    var steps by remember { mutableStateOf(previous?.steps ?: listOf(ChecklistStep())) }

    if (previous == null) {
        SectionHeading("New checklist template")
        Field("Checklist title", title, { title = it.take(120) })
        Field("Service type", service, { service = it.take(48) })
    } else {
        SectionHeading("Update ${previous.title}")
    }
    SectionHeading("Steps")
    ChecklistStepsEditor(steps, minimum = 1, maximum = 32) { steps = it }
    Button(
        enabled = !model.busy && steps.all { it.title.isNotBlank() } &&
            (previous != null || title.isNotBlank() && service.isNotBlank()),
        onClick = { model.saveTemplate(previous, title, service, steps) }
    ) { Text(if (previous == null) "Create checklist template" else "Publish new version") }
}

@Composable
private fun ChecklistStepsEditor(
    steps: List<ChecklistStep>, minimum: Int, maximum: Int, change: (List<ChecklistStep>) -> Unit
) {
    var rows by remember { mutableStateOf(steps.mapIndexed { index, step -> StepRow(index, step) }) }
    var nextId by remember { mutableStateOf(rows.size) }

    fun update(next: List<StepRow>) {
        rows = next
        change(next.map { it.step })
    }

    rows.forEachIndexed { index, row ->
        key(row.id) {
            val step = row.step
            fun edit(value: ChecklistStep) = update(rows.map { if (it.id == row.id) it.copy(step = value) else it })
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("Step ${index + 1}", fontWeight = FontWeight.SemiBold)
                Field("Step title", step.title, { edit(step.copy(title = it.take(120))) })
                NotesField("Where to stand and what to frame", step.position) { edit(step.copy(position = it.take(300))) }
                NotesField("Step instructions", step.instructions) { edit(step.copy(instructions = it.take(600))) }
                Choice("Capture", step.requiredEvidence.firstOrNull() ?: "photo",
                    if (step.preEntry) listOf("photo") else listOf("photo", "video"), ::serviceName) { kind ->
                    edit(step.copy(requiredEvidence = listOf(kind)))
                }
                if (index == 0) EvidenceCheckbox("Exterior photo before entry", step.preEntry) { checked ->
                    edit(step.copy(preEntry = checked, requiredEvidence = listOf("photo")))
                }
                if (rows.size > minimum) TextButton(onClick = { update(rows.filterNot { it.id == row.id }) }) {
                    Text("Remove step ${index + 1}")
                }
            }
        }
    }
    OutlinedButton(enabled = rows.size < maximum, onClick = { update(rows + StepRow(nextId++, ChecklistStep())) }) {
        Text("Add step")
    }
}

@Composable
private fun EvidenceCheckbox(label: String, checked: Boolean, enabled: Boolean = true, change: (Boolean) -> Unit) {
    Row(
        modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp)
            .toggleable(checked, enabled = enabled, role = Role.Checkbox, onValueChange = change),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp)
    ) {
        Checkbox(checked = checked, enabled = enabled, onCheckedChange = null)
        Text(label)
    }
}

@Composable
internal fun PropertyChecklistScreen(model: WorkspaceModel) {
    TextButton(onClick = model::back) { Text("Property") }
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
    var entry by remember { mutableStateOf(settings.accessInstructions.orEmpty()) }
    var spots by remember { mutableStateOf(settings.problemSpots.joinToString("\n")) }
    var evidenceSteps by remember { mutableStateOf(settings.evidenceSteps) }
    var supplies by remember { mutableStateOf(settings.supplies.map(::SupplyDraft)) }
    val policy = settings.fulfillment ?: FulfillmentPolicy()
    var mode by remember { mutableStateOf(policy.mode) }
    var storage by remember { mutableStateOf(policy.storage) }
    var eligible by remember { mutableStateOf(policy.eligibleItems.joinToString("\n")) }
    var cap by remember { mutableStateOf(policy.cap) }
    var currency by remember { mutableStateOf(policy.currency) }
    val capped = mode == "capped_purchase"

    NotesField("Property entry instructions", entry, { entry = it.take(2000) })
    NotesField("Checklist instructions", instructions, { instructions = it.take(2000) })
    NotesField("Recurring problem spots (one per line)", spots, { spots = it })
    SectionHeading("Property evidence steps")
    ChecklistStepsEditor(evidenceSteps, minimum = 0, maximum = 32) { evidenceSteps = it }
    SectionHeading("Storage pick list")
    SupplyRows(supplies, { supplies = it }, storage = true)
    SectionHeading("Supply fulfillment for this property")
    Choice("Fulfillment policy", mode, listOf("storage_only", "capped_purchase"),
        { if (it == "storage_only") "Storage only" else "Storage + capped purchases" }) { mode = it }
    Field("Default storage for unlisted items", storage, { storage = it.take(160) })
    if (capped) {
        NotesField("Eligible items (one item name per line)", eligible) { eligible = it }
        Field("Purchase cap per shortage claim", cap, { cap = it.take(19) }, KeyboardType.Decimal)
        Field("Currency code", currency, { currency = it.uppercase().take(3) })
    }
    Button(enabled = !model.busy && evidenceSteps.all { it.title.isNotBlank() } &&
        supplies.all { it.valid(storage = true) } && (!capped || (eligible.isNotBlank() && cap.isNotBlank() && currency.length == 3)),
        onClick = {
            val entries = spots.lineSequence().map(String::trim).filter(String::isNotEmpty).toList()
            val items = if (capped) eligible.lineSequence().map(String::trim).filter(String::isNotEmpty).toList() else emptyList()
            val fulfillment = FulfillmentPolicy(mode, storage, items, if (capped) cap else "", if (capped) currency else "")
            model.savePropertySettings(propertyId, service,
                PropertyChecklistSettings(instructions, entries, evidenceSteps, supplies.map(SupplyDraft::item),
                    fulfillment, entry).changesFrom(settings))
        }) { Text("Save property settings") }
}

@Composable
internal fun ScheduleJobScreen(model: WorkspaceModel) {
    val sourceClaimId = (model.page as? Page.ScheduleJob)?.sourceClaimId
    PhoneBack(model)
    val property = model.property ?: return
    SectionHeading(property.name)
    if (model.workers.isEmpty()) {
        Text("Invite a worker to ${property.name} before scheduling a job.")
        return
    }
    var task by remember { mutableStateOf(model.templates.isEmpty() && sourceClaimId == null) }
    if (sourceClaimId == null) Choice("Job type", task, listOf(false, true), { if (it) "Task" else "Workflow" }) { task = it }
    if (!task && model.templates.isEmpty()) {
        TextButton(onClick = { model.open(Page.ChecklistTemplates, rememberCurrent = true) }) { Text("Create a checklist template") }
        return
    }
    ScheduleJobForm(model, property, model.workers, model.templates, sourceClaimId, task)
}

@Composable
private fun ScheduleJobForm(
    model: WorkspaceModel, property: Property, workers: List<PropertyWorker>, templates: List<ChecklistVersion>,
    sourceClaimId: String?, task: Boolean
) {
    var instructions by remember { mutableStateOf("") }
    var title by remember { mutableStateOf("") }
    var worker by remember { mutableStateOf(workers.first()) }
    var selected by remember { mutableStateOf(templates.firstOrNull()) }
    val template = selected.takeUnless { task }
    var checkoutAccess by remember { mutableStateOf<String?>(null) }
    var checkinMode by remember(template?.serviceType) { mutableStateOf<String?>(null) }
    var prerequisite by remember(template?.serviceType) { mutableStateOf<Job?>(null) }
    var relative by remember { mutableStateOf(false) }
    var scheduledAt by remember { mutableStateOf<String?>(null) }
    var guestArrivalAt by remember { mutableStateOf<String?>(null) }
    var lead by remember { mutableStateOf("") }
    var accessStart by remember { mutableStateOf<String?>(null) }
    var accessEnd by remember { mutableStateOf<String?>(null) }
    val minutes = lead.toIntOrNull()
    val validTime = if (relative) guestArrivalAt != null && minutes != null && minutes > 0 else scheduledAt != null
    val isCheckout = template?.serviceType == "guest_checkout"
    val isCheckin = template?.serviceType == "guest_checkin"
    val isCleaning = template?.serviceType == "cleaning"
    val prerequisiteJobs = when (template?.serviceType) {
        "cleaning" -> model.jobs.filter { it.checkoutAccessMethod != null }
        "guest_checkin" -> model.jobs.filter { it.checklist?.version?.serviceType == "cleaning" }
        else -> emptyList()
    }

    Field("Job title", title, { title = it.take(120) })
    Choice("Assigned worker", worker, workers, PropertyWorker::name, { worker = it })
    if (task) {
        NotesField("Task instructions", instructions) { instructions = it.take(2000) }
        Text("Workers can add a live photo or video before marking the task done.")
    } else Choice("Workflow", checkNotNull(template), templates, { "${it.title}, version ${it.version}" }) { selected = it }
    if (isCheckout) {
        Choice("Checkout access method", checkoutAccess, listOf(null, "concierge", "lockbox"),
            { it?.let(::serviceName) ?: "Choose an access method" }, { checkoutAccess = it })
    }
    if (isCheckin) {
        Choice("Check-in mode", checkinMode, listOf(null, "staffed", "self"), {
            when (it) {
                "staffed" -> "Staffed check-in"
                "self" -> "Self check-in"
                else -> "Choose a check-in mode"
            }
        }, { checkinMode = it })
    }
    if (prerequisiteJobs.isNotEmpty()) {
        val prerequisiteLabel = if (isCleaning) "Guest checkout prerequisite" else "Cleaning prerequisite"
        val standaloneLabel = if (isCleaning) "None · standalone cleaning" else "None · standalone check-in"
        Choice(prerequisiteLabel, prerequisite, listOf(null) + prerequisiteJobs, { job ->
            if (job == null) standaloneLabel
            else {
                val time = job.schedule?.let { it.scheduledAt ?: it.dueAt }
                listOfNotNull(job.title, time?.let(::scheduleDate)).joinToString(" · ")
            }
        }, { prerequisite = it })
    }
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
        enabled = !model.busy && title.isNotBlank() && validTime && accessStart != null && accessEnd != null &&
            (!isCheckout || checkoutAccess != null) && (!isCheckin || checkinMode != null),
        onClick = {
            model.scheduleJob(JobDraft(
                title, property.id, worker.id, template?.id.orEmpty(), checkNotNull(accessStart), checkNotNull(accessEnd),
                scheduledAt.takeUnless { relative }, guestArrivalAt.takeIf { relative }, minutes.takeIf { relative },
                sourceClaimId, checkoutAccess.takeIf { isCheckout }, prerequisite?.id, checkinMode.takeIf { isCheckin },
                instructions.takeIf { task }
            ))
        }
    ) { Text(if (sourceClaimId == null) "Schedule job" else "Schedule follow-up") }
}

@Composable
internal fun DateTimeField(label: String, time: String?, onSelect: (String) -> Unit, zone: ZoneId = ZoneId.systemDefault()) {
    val context = LocalContext.current
    OutlinedButton(onClick = {
        val selected = time?.let { LocalDateTime.ofInstant(apiInstant(it), zone) } ?: LocalDateTime.now(zone)
        DatePickerDialog(context, { _, year, month, day ->
            TimePickerDialog(context, { _, hour, minute ->
                val value = LocalDateTime.of(year, month + 1, day, hour, minute)
                onSelect(value.atZone(zone).toInstant().toString())
            }, selected.hour, selected.minute, DateFormat.is24HourFormat(context)).show()
        }, selected.year, selected.monthValue - 1, selected.dayOfMonth).show()
    }) {
        Text(if (time == null) label else "$label · ${localDateTimeFormat.withZone(zone).format(apiInstant(time))}")
    }
}

@Composable
internal fun SectionHeading(text: String) {
    Text(text, Modifier.semantics { heading() }, style = MaterialTheme.typography.titleLarge)
}

@Composable
internal fun NotesField(label: String, value: String, onChange: (String) -> Unit) {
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
    if (job.task) {
        checklist.version.steps.firstOrNull()?.instructions?.takeIf { it.isNotBlank() }?.let { Detail("Instructions", it) }
        return
    }
    SectionHeading("${checklist.version.title}, version ${checklist.version.version}")
    Text(serviceName(checklist.version.serviceType))
    if (checklist.propertyInstructions.isNotEmpty()) Detail("Property instructions", checklist.propertyInstructions)
    if (checklist.problemSpots.isNotEmpty()) {
        Text("Recurring problem spots", fontWeight = FontWeight.SemiBold)
        checklist.problemSpots.forEach { Text(it) }
    }

}
