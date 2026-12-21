package com.revellc.reve

import android.app.TimePickerDialog
import androidx.activity.compose.BackHandler
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import org.json.JSONArray
import org.json.JSONObject
import java.time.DayOfWeek
import java.time.LocalTime
import java.time.ZoneId
import java.time.format.TextStyle
import java.util.Locale
import java.util.UUID
import kotlin.math.abs

private const val DEFAULT_PROFILE = "Default"
private const val TASK = "@task"
private val zones = ZoneId.getAvailableZoneIds().sorted()
private val triggers = mapOf("checkin" to "Guest check-in", "checkout" to "Guest checkout",
    "daily" to "Daily", "weekly" to "Weekly", "monthly" to "Monthly")
private val assignmentModes = mapOf("property" to "Property worker", "worker" to "Specific worker",
    "unassigned" to "Leave unassigned")

private fun JSONArray.objects() = List(length()) { getJSONObject(it) }
private fun id() = UUID.randomUUID().toString()
private fun weekday(day: Int) = DayOfWeek.of(day).getDisplayName(TextStyle.FULL, Locale.ENGLISH)
private fun localZone() = ZoneId.systemDefault().id.takeIf { it in zones } ?: "UTC"

internal data class JobProfile(
    val name: String, val revision: Int, val zone: String, val rules: List<JSONObject>
) {
    constructor(value: JSONObject) : this(value.getString("name"), value.getInt("revision"),
        value.optString("zone").ifBlank { localZone() }, value.getJSONArray("rules").objects())

    fun json(): JSONObject = JSONObject().put("name", name).put("revision", revision)
        .put("zone", zone).put("rules", JSONArray(rules))
}

private fun JSONObject.timing(): String {
    val time = optString("time")
    return when (val trigger = getString("trigger")) {
        "daily" -> "Every day at $time"
        "weekly" -> "Every ${weekday(getInt("day"))} at $time"
        "monthly" -> "Day ${getInt("day")} of each month at $time"
        else -> {
            val offset = optInt("offsetMinutes")
            val event = triggers.getValue(trigger).lowercase()
            when {
                offset < 0 -> "${-offset} min before $event"
                offset > 0 -> "$offset min after $event"
                else -> "At $event"
            }
        }
    }
}

@Composable
private fun ZoneField(zone: String, inherited: String? = null, change: (String) -> Unit) {
    var search by remember { mutableStateOf("") }
    var editing by remember { mutableStateOf(false) }
    val title = if (zone.isEmpty()) "Profile time zone · $inherited" else "Time zone · $zone"
    OutlinedButton(onClick = { editing = !editing }) { Text(title) }
    if (editing) {
        fun select(value: String) {
            change(value)
            editing = false
            search = ""
        }
        Field("Find a city or time zone", search, { search = it })
        if (inherited != null) TextButton(onClick = { select("") }) { Text("Use profile time zone") }
        TextButton(onClick = { select(localZone()) }) { Text("Use device time · ${localZone()}") }
        if (search.isNotBlank()) {
            val matches = zones.filter { it.contains(search.trim().replace(' ', '_'), ignoreCase = true) }
            if (matches.isEmpty()) Text("No time zones match. Try another city.")
            matches.take(8).forEach { TextButton(onClick = { select(it) }) { Text(it) } }
        }
    }
}

@Composable
internal fun JobProfilesScreen(model: WorkspaceModel) {
    if (model.profiles.isEmpty()) {
        PhoneBack(model, Page.More)
        return
    }
    var selected by remember { mutableStateOf(DEFAULT_PROFILE) }
    val current = model.profiles.find { it.name == selected }
    var creating by remember(model.profiles) { mutableStateOf(false) }
    if (creating || current == null) {
        fun cancel() {
            selected = DEFAULT_PROFILE
            creating = false
        }
        BackHandler { cancel() }
        PhoneBack(model, onBack = ::cancel)
        SectionHeading("New profile")
        var name by remember { mutableStateOf("") }
        var zone by remember { mutableStateOf(localZone()) }
        Field("Profile name", name, { name = it.take(80) })
        ZoneField(zone) { zone = it }
        val taken = model.profiles.any { it.name.equals(name.trim(), ignoreCase = true) }
        if (taken) Text("That profile already exists.")
        Button(enabled = !model.busy && !taken && name.isNotBlank(), onClick = {
            selected = name.trim()
            model.saveProfile(JobProfile(selected, 0, zone, emptyList()))
        }) { Text("Create profile") }
        TextButton(enabled = !model.busy, onClick = ::cancel) { Text("Cancel") }
        return
    }
    key(current) {
        var editing by remember { mutableStateOf<JSONObject?>(null) }
        val rule = editing
        if (rule != null) {
            BackHandler { editing = null }
            PhoneBack(model) { editing = null }
            RuleEditor(model, current, rule) { editing = null }
        } else {
            PhoneBack(model, Page.More)
            Choice("Profile", current, model.profiles.sortedBy { it.name != DEFAULT_PROFILE }, JobProfile::name) {
                selected = it.name
            }
            Text(if (current.name == DEFAULT_PROFILE) "Applies to every property without its own profile."
                else "Applies only to properties that use this profile.")
            var zone by remember { mutableStateOf(current.zone) }
            ZoneField(zone) { zone = it }
            if (zone != current.zone) {
                Button(enabled = !model.busy, onClick = { model.saveProfile(current.copy(zone = zone)) }) { Text("Save time zone") }
            } else {
                SectionHeading("Automatic jobs")
                if (current.rules.isEmpty()) Text("Add a rule to create jobs during a stay or on a repeating schedule.")
                current.rules.forEach { item ->
                    val who = when (item.getString("assignment")) {
                        "worker" -> model.workers.find { it.id == item.optString("workerId") }?.name ?: "Worker unavailable"
                        "property" -> "Property worker"
                        else -> "Unassigned"
                    }
                    val kind = if (item.optString("kind") == "task") "Task" else "Workflow"
                    RecordRow(item.getString("title"), "${item.timing()}\n$kind · $who") { editing = item }
                }
                Button(enabled = !model.busy && current.rules.size < 64, onClick = { editing = JSONObject() }) { Text("Add rule") }
                TextButton(onClick = { creating = true }) { Text("Create another profile") }
                PhoneLink("Property schedules and stays") { model.open(Page.Properties, rememberCurrent = true) }
            }
        }
    }
}

@Composable
private fun RuleEditor(model: WorkspaceModel, profile: JobProfile, rule: JSONObject, cancel: () -> Unit) {
    val existing = rule.has("id")
    var title by remember { mutableStateOf(rule.optString("title")) }
    var task by remember { mutableStateOf(rule.optString("kind") == "task" || model.templates.isEmpty()) }
    var instructions by remember { mutableStateOf(rule.optString("instructions")) }
    var template by remember { mutableStateOf(model.templates.find { it.templateId == rule.optString("templateId") } ?: model.templates.firstOrNull()) }
    var checkin by remember { mutableStateOf(rule.optString("checkinMode", "staffed")) }
    var checkout by remember { mutableStateOf(rule.optString("checkoutAccessMethod", "concierge")) }
    var trigger by remember { mutableStateOf(rule.optString("trigger", "checkout")) }
    val originalOffset = rule.optInt("offsetMinutes")
    var relation by remember { mutableStateOf(if (originalOffset == 0) "At" else if (originalOffset < 0) "Before" else "After") }
    var offset by remember { mutableStateOf(if (originalOffset == 0) "30" else abs(originalOffset).toString()) }
    var day by remember(trigger) { mutableStateOf(if (rule.optString("trigger") == trigger) rule.optInt("day", 1) else 1) }
    var time by remember { mutableStateOf(LocalTime.parse(rule.optString("time", "09:00"))) }
    var window by remember { mutableStateOf(rule.optInt("windowMinutes", 120).toString()) }
    var assignment by remember { mutableStateOf(rule.optString("assignment", "property")) }
    var worker by remember { mutableStateOf(model.workers.find { it.id == rule.optString("workerId") }) }
    val service = template?.serviceType.takeUnless { task }
    val guest = trigger == "checkin" || trigger == "checkout"
    val context = LocalContext.current
    SectionHeading(if (existing) "Edit rule · ${profile.name}" else "New rule · ${profile.name}")
    Field("Job title", title, { title = it.take(120) })
    Choice("Job type", task, listOf(false, true), { if (it) "Task" else "Workflow" }) { task = it }
    if (task) NotesField("Task instructions", instructions) { instructions = it.take(2000) }
    else if (template == null) PhoneLink("Create a workflow") { model.open(Page.ChecklistTemplates, rememberCurrent = true) }
    else Choice("Workflow", checkNotNull(template), model.templates, { "${serviceName(it.serviceType)} · ${it.title}" }) { template = it }
    if (service == "guest_checkin") Choice("Check-in", checkin, listOf("staffed", "self"), ::serviceName) { checkin = it }
    if (service == "guest_checkout") Choice("Access", checkout, listOf("concierge", "lockbox"), ::serviceName) { checkout = it }

    SectionHeading("When to create the job")
    Choice("Trigger", trigger, triggers.keys.toList(), triggers::getValue) { trigger = it }
    if (guest) {
        Choice("Timing", relation, listOf("Before", "At", "After"), { it }) { relation = it }
        if (relation != "At") Field("Minutes ${relation.lowercase()} ${triggers.getValue(trigger).lowercase()}", offset,
            { offset = it.filter(Char::isDigit).take(6) }, KeyboardType.Number)
    } else {
        if (trigger == "weekly") Choice("Weekday", day, (1..7).toList(), ::weekday) { day = it }
        if (trigger == "monthly") {
            Choice("Day of month", day, (1..31).toList(), Int::toString) { day = it }
            if (day > 28) Text("Shorter months use their last day.")
        }
        OutlinedButton(onClick = {
            TimePickerDialog(context, { _, hour, minute -> time = LocalTime.of(hour, minute) }, time.hour, time.minute, true).show()
        }) { Text("Local time · $time") }
    }
    Field("Access duration in minutes", window, { window = it.filter(Char::isDigit).take(5) }, KeyboardType.Number)
    Text("Access starts when the job is scheduled.")
    SectionHeading("Assignment")
    Choice("Assign to", assignment, assignmentModes.keys.toList(), assignmentModes::getValue) { assignment = it }
    if (assignment == "worker") Choice("Worker", worker, listOf(null) + model.workers, { it?.name ?: "Choose a worker" }) { worker = it }
    if (assignment != "unassigned") Text("Without an eligible worker, the job appears in Needs attention.")
    val validOffset = !guest || relation == "At" || offset.toIntOrNull() in 1..525600
    if (!validOffset) Text("Enter 1 to 525600 minutes.")
    if (window.toIntOrNull() !in 1..10080) Text("Enter 1 to 10080 minutes of access.")
    val ready = title.isNotBlank() && (task || template != null) && validOffset &&
        window.toIntOrNull() in 1..10080 && (assignment != "worker" || worker != null)
    Button(enabled = !model.busy && ready, onClick = {
        val saved = JSONObject().put("id", rule.optString("id", id())).put("title", title)
            .put("kind", if (task) "task" else "workflow").put("trigger", trigger)
            .put("assignment", assignment).put("windowMinutes", window.toInt())
        if (task) saved.put("instructions", instructions) else saved.put("templateId", template?.templateId)
        if (service == "guest_checkin") saved.put("checkinMode", checkin)
        if (service == "guest_checkout") saved.put("checkoutAccessMethod", checkout)
        if (assignment == "worker") saved.put("workerId", worker?.id)
        if (guest && relation != "At") saved.put("offsetMinutes", if (relation == "Before") -offset.toInt() else offset.toInt())
        if (!guest) saved.put("time", time.toString())
        if (trigger == "weekly" || trigger == "monthly") saved.put("day", day)
        model.saveProfile(profile.copy(rules = if (existing) profile.rules.map { if (it == rule) saved else it } else profile.rules + saved))
    }) { Text("Save rule") }
    TextButton(enabled = !model.busy, onClick = cancel) { Text("Cancel") }
    if (existing) {
        var confirm by remember { mutableStateOf(false) }
        TextButton(enabled = !model.busy, onClick = {
            if (confirm) model.saveProfile(profile.copy(rules = profile.rules - rule)) else confirm = true
        }) { Text(if (confirm) "Confirm removal from ${profile.name}" else "Remove rule") }
    }
}

private data class Stay(val id: String = id(), val checkin: String? = null, val checkout: String? = null) {
    val valid get() = checkin != null && checkout != null && apiInstant(checkout) > apiInstant(checkin)
    fun json() = JSONObject().put("id", id).put("checkin", checkin).put("checkout", checkout)
}

private data class Assignment(val worker: String = "", val workflow: String = "") {
    fun json() = JSONObject().put("workerId", worker).put("templateId", workflow)
}

@Composable
internal fun PropertyAutomationScreen(model: WorkspaceModel) {
    PhoneBack(model)
    val saved = model.automation ?: return
    val property = model.property ?: return
    key(saved) {
        var profile by remember { mutableStateOf(model.profiles.first { it.name == saved.optString("profile").ifBlank { DEFAULT_PROFILE } }) }
        var zone by remember { mutableStateOf(saved.optString("zone")) }
        val local = ZoneId.of(zone.ifBlank { profile.zone })
        var stays by remember { mutableStateOf(saved.getJSONArray("stays").objects().map {
            Stay(it.getString("id"), it.getString("checkin"), it.getString("checkout"))
        }) }
        var assignments by remember { mutableStateOf(saved.getJSONObject("assignments").let { data ->
            data.keys().asSequence().associateWith { service ->
                val item = data.getJSONObject(service)
                val worker = item.optString("workerId")
                Assignment(worker.takeIf { id -> model.workers.any { it.id == id } }.orEmpty(), item.optString("templateId"))
            }
        }) }
        SectionHeading(property.name)
        Choice("Profile", profile, model.profiles, JobProfile::name) { profile = it }
        Text(if (profile.name == DEFAULT_PROFILE) "Uses the default rules." else "Replaces the default rules for this property.")
        ZoneField(zone, profile.zone) { zone = it }
        if (profile.rules.isEmpty()) {
            PhoneLink("Set up job profiles") { model.open(Page.JobProfiles, rememberCurrent = true) }
        }
        SectionHeading("Guest stays")
        Text("Enter local dates and times for ${local.id}. Only future triggers create jobs.")
        stays.forEach { stay ->
            key(stay.id) {
                fun update(next: Stay) { stays = stays.map { if (it.id == stay.id) next else it } }
                HorizontalDivider()
                DateTimeField("Check-in", stay.checkin, { update(stay.copy(checkin = it)) }, local)
                DateTimeField("Checkout", stay.checkout, { update(stay.copy(checkout = it)) }, local)
                if (stay.checkin != null && stay.checkout != null && !stay.valid) {
                    PhoneNotice("Choose a checkout after check-in.", NoticeKind.Blocked)
                }
                TextButton(onClick = { stays = stays - stay }) { Text("Remove stay") }
            }
        }
        OutlinedButton(enabled = stays.size < 512, onClick = { stays = stays + Stay() }) { Text("Add stay") }
        val groups = profile.rules.groupBy { rule ->
            if (rule.optString("kind") == "task") TASK else model.templates.find { it.templateId == rule.optString("templateId") }?.serviceType
        }
        groups.forEach { (service, rules) ->
            if (service == null) return@forEach
            HorizontalDivider()
            SectionHeading(if (service == TASK) "Tasks" else serviceName(service))
            rules.forEach { Text("${it.getString("title")} · ${it.timing()}") }
            val assignment = assignments[service] ?: Assignment()
            if (rules.any { it.getString("assignment") == "property" }) {
                Choice("Property worker", assignment.worker, listOf("") + model.workers.map { it.id },
                    { id -> model.workers.find { it.id == id }?.name ?: "Unassigned" }) {
                    assignments = assignments + (service to assignment.copy(worker = it))
                }
                if (assignment.worker.isBlank()) Text("Jobs using the property worker will need manual assignment.")
            }
            if (service != TASK) {
                val options = model.templates.filter { it.serviceType == service }
                Choice("Workflow", assignment.workflow, listOf("") + options.map { it.templateId },
                    { id -> options.find { it.templateId == id }?.title ?: "Use profile workflow" }) {
                    assignments = assignments + (service to assignment.copy(workflow = it))
                }
            }
        }
        Button(enabled = !model.busy && stays.all { it.valid }, onClick = {
            val staff = JSONObject()
            assignments.forEach { (service, assignment) -> staff.put(service, assignment.json()) }
            model.saveAutomation(JSONObject().put("revision", saved.getInt("revision"))
                .put("profile", profile.name).put("zone", zone).put("assignments", staff)
                .put("stays", JSONArray(stays.map(Stay::json))))
        }) { Text("Save property schedule") }
    }
}
