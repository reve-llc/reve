package com.revellc.reve

import androidx.compose.ui.res.stringResource
import androidx.compose.ui.platform.LocalConfiguration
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
private fun weekday(day: Int, locale: Locale) = DayOfWeek.of(day).getDisplayName(TextStyle.FULL, locale)

@Composable
private fun profileLabel(): (JobProfile) -> String {
    val default = stringResource(R.string.ui_default)
    return { if (it.name == DEFAULT_PROFILE) default else it.name }
}

private fun localZone() = ZoneId.systemDefault().id.takeIf { it in zones } ?: "UTC"

internal data class JobProfile(
    val name: String, val revision: Int, val zone: String, val rules: List<JSONObject>
) {
    constructor(value: JSONObject) : this(value.getString("name"), value.getInt("revision"),
        value.optString("zone").ifBlank { localZone() }, value.getJSONArray("rules").objects())

    fun json(): JSONObject = JSONObject().put("name", name).put("revision", revision)
        .put("zone", zone).put("rules", JSONArray(rules))
}

@Composable
private fun JSONObject.timing(): String {
    val time = optString("time")
    return when (val trigger = getString("trigger")) {
        "daily" -> stringResource(R.string.ui_daily_at, time)
        "weekly" -> stringResource(R.string.ui_weekly_at, weekday(getInt("day"), LocalConfiguration.current.locales[0]), time)
        "monthly" -> stringResource(R.string.ui_monthly_at, getInt("day"), time)
        else -> {
            val offset = optInt("offsetMinutes")
            val event = systemLabel(triggers.getValue(trigger))
            when {
                offset < 0 -> stringResource(R.string.ui_minutes_before, -offset, event)
                offset > 0 -> stringResource(R.string.ui_minutes_after, offset, event)
                else -> event
            }
        }
    }
}

@Composable
private fun ZoneField(zone: String, inherited: String? = null, change: (String) -> Unit) {
    var search by remember { mutableStateOf("") }
    var editing by remember { mutableStateOf(false) }
    val timeZone = stringResource(R.string.ui_time_zone)
    val title = if (zone.isEmpty()) "${stringResource(R.string.ui_profile)} · $timeZone · $inherited" else "$timeZone · $zone"
    OutlinedButton(onClick = { editing = !editing }) { Text(title) }
    if (editing) {
        fun select(value: String) {
            change(value)
            editing = false
            search = ""
        }
        Field(stringResource(R.string.ui_find_a_city_or_time_zone), search, { search = it })
        if (inherited != null) TextButton(onClick = { select("") }) { Text(stringResource(R.string.ui_use_profile_time_zone)) }
        TextButton(onClick = { select(localZone()) }) { Text(stringResource(R.string.ui_use_device_time, localZone())) }
        if (search.isNotBlank()) {
            val matches = zones.filter { it.contains(search.trim().replace(' ', '_'), ignoreCase = true) }
            if (matches.isEmpty()) Text(stringResource(R.string.ui_no_time_zones_match_try_another_city))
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
        SectionHeading(stringResource(R.string.ui_new_profile))
        var name by remember { mutableStateOf("") }
        var zone by remember { mutableStateOf(localZone()) }
        Field(stringResource(R.string.ui_profile_name), name, { name = it.take(80) })
        ZoneField(zone) { zone = it }
        val taken = model.profiles.any { it.name.equals(name.trim(), ignoreCase = true) }
        if (taken) Text(stringResource(R.string.ui_that_profile_already_exists))
        Button(enabled = !model.busy && !taken && name.isNotBlank(), onClick = {
            selected = name.trim()
            model.saveProfile(JobProfile(selected, 0, zone, emptyList()))
        }) { Text(stringResource(R.string.ui_create_profile)) }
        TextButton(enabled = !model.busy, onClick = ::cancel) { Text(stringResource(R.string.ui_cancel)) }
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
            Choice(stringResource(R.string.ui_profile), current, model.profiles.sortedBy { it.name != DEFAULT_PROFILE }, profileLabel()) {
                selected = it.name
            }
            Text(if (current.name == DEFAULT_PROFILE) stringResource(R.string.ui_applies_to_every_property_without_its_own_profile)
                else stringResource(R.string.ui_applies_only_to_properties_that_use_this_profile))
            var zone by remember { mutableStateOf(current.zone) }
            ZoneField(zone) { zone = it }
            if (zone != current.zone) {
                Button(enabled = !model.busy, onClick = { model.saveProfile(current.copy(zone = zone)) }) { Text(stringResource(R.string.ui_save_time_zone)) }
            } else {
                SectionHeading(stringResource(R.string.ui_automatic_jobs))
                if (current.rules.isEmpty()) Text(stringResource(R.string.ui_add_a_rule_to_create_jobs_during_a_stay_or_on_a_repeating_schedul))
                current.rules.forEach { item ->
                    val who = when (item.getString("assignment")) {
                        "worker" -> model.workers.find { it.id == item.optString("workerId") }?.name ?: stringResource(R.string.ui_worker_unavailable)
                        "property" -> stringResource(R.string.ui_property_worker)
                        else -> stringResource(R.string.ui_unassigned)
                    }
                    val kind = stringResource(if (item.optString("kind") == "task") R.string.ui_task else R.string.ui_workflow)
                    RecordRow(item.getString("title"), "${item.timing()}\n$kind · $who") { editing = item }
                }
                Button(enabled = !model.busy && current.rules.size < 64, onClick = { editing = JSONObject() }) { Text(stringResource(R.string.ui_add_rule)) }
                TextButton(onClick = { creating = true }) { Text(stringResource(R.string.ui_create_another_profile)) }
                PhoneLink(stringResource(R.string.ui_property_schedules_and_stays)) { model.open(Page.Properties, rememberCurrent = true) }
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
    val profileName = profileLabel()(profile)
    SectionHeading(if (existing) stringResource(R.string.ui_edit_rule2, profileName) else stringResource(R.string.ui_new_rule, profileName))
    Field(stringResource(R.string.ui_job_title), title, { title = it.take(120) })
    Choice(stringResource(R.string.ui_job_type), task, listOf(false, true), { if (it) "Task" else "Workflow" }, true) { task = it }
    if (task) NotesField(stringResource(R.string.ui_task_instructions), instructions) { instructions = it.take(2000) }
    else if (template == null) PhoneLink(stringResource(R.string.ui_create_a_workflow)) { model.open(Page.ChecklistTemplates, rememberCurrent = true) }
    else {
        val services = model.templates.associate { it.serviceType to systemLabel(serviceName(it.serviceType)) }
        Choice(stringResource(R.string.ui_workflow), checkNotNull(template), model.templates,
            { "${services.getValue(it.serviceType)} · ${it.title}" }) { template = it }
    }
    if (service == "guest_checkin") Choice(stringResource(R.string.ui_check_in), checkin, listOf("staffed", "self"), ::serviceName, true) { checkin = it }
    if (service == "guest_checkout") Choice(stringResource(R.string.ui_access), checkout, listOf("concierge", "lockbox"), ::serviceName, true) { checkout = it }

    SectionHeading(stringResource(R.string.ui_when_to_create_the_job))
    Choice(stringResource(R.string.ui_trigger), trigger, triggers.keys.toList(), triggers::getValue, true) { trigger = it }
    if (guest) {
        Choice(stringResource(R.string.ui_timing), relation, listOf("Before", "At", "After"), { it }, true) { relation = it }
        if (relation != "At") Field(stringResource(R.string.ui_minutes, systemLabel(relation), systemLabel(triggers.getValue(trigger))), offset,
            { offset = it.filter(Char::isDigit).take(6) }, KeyboardType.Number)
    } else {
        if (trigger == "weekly") {
            val locale = LocalConfiguration.current.locales[0]
            Choice(stringResource(R.string.ui_weekday), day, (1..7).toList(), { weekday(it, locale) }) { day = it }
        }
        if (trigger == "monthly") {
            Choice(stringResource(R.string.ui_day_of_month), day, (1..31).toList(), Int::toString) { day = it }
            if (day > 28) Text(stringResource(R.string.ui_shorter_months_use_their_last_day))
        }
        OutlinedButton(onClick = {
            TimePickerDialog(context, { _, hour, minute -> time = LocalTime.of(hour, minute) }, time.hour, time.minute, true).show()
        }) { Text(stringResource(R.string.ui_local_time, time)) }
    }
    Field(stringResource(R.string.ui_access_duration_in_minutes), window, { window = it.filter(Char::isDigit).take(5) }, KeyboardType.Number)
    Text(stringResource(R.string.ui_access_starts_when_the_job_is_scheduled))
    SectionHeading(stringResource(R.string.ui_assignment))
    Choice(stringResource(R.string.ui_assign_to), assignment, assignmentModes.keys.toList(), assignmentModes::getValue, true) { assignment = it }
    val prompt = stringResource(R.string.ui_choose_a_worker)
    if (assignment == "worker") Choice(stringResource(R.string.ui_worker), worker, listOf(null) + model.workers, { it?.name ?: prompt }) { worker = it }
    if (assignment != "unassigned") Text(stringResource(R.string.ui_without_an_eligible_worker_the_job_appears_in_needs_attention))
    val validOffset = !guest || relation == "At" || offset.toIntOrNull() in 1..525600
    if (!validOffset) Text(stringResource(R.string.ui_enter_1_to_525600_minutes))
    if (window.toIntOrNull() !in 1..10080) Text(stringResource(R.string.ui_enter_1_to_10080_minutes_of_access))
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
    }) { Text(stringResource(R.string.ui_save_rule)) }
    TextButton(enabled = !model.busy, onClick = cancel) { Text(stringResource(R.string.ui_cancel)) }
    if (existing) {
        var confirm by remember { mutableStateOf(false) }
        TextButton(enabled = !model.busy, onClick = {
            if (confirm) model.saveProfile(profile.copy(rules = profile.rules - rule)) else confirm = true
        }) { Text(if (confirm) stringResource(R.string.ui_confirm_removal_from, profileName) else stringResource(R.string.ui_remove_rule)) }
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
        Choice(stringResource(R.string.ui_profile), profile, model.profiles, profileLabel()) { profile = it }
        Text(if (profile.name == DEFAULT_PROFILE) stringResource(R.string.ui_uses_the_default_rules) else stringResource(R.string.ui_replaces_the_default_rules_for_this_property))
        ZoneField(zone, profile.zone) { zone = it }
        if (profile.rules.isEmpty()) {
            PhoneLink(stringResource(R.string.ui_set_up_job_profiles)) { model.open(Page.JobProfiles, rememberCurrent = true) }
        }
        SectionHeading(stringResource(R.string.ui_guest_stays))
        Text(stringResource(R.string.ui_enter_local_dates_and_times_for_only_future_triggers_create_jobs, local.id))
        stays.forEach { stay ->
            key(stay.id) {
                fun update(next: Stay) { stays = stays.map { if (it.id == stay.id) next else it } }
                HorizontalDivider()
                DateTimeField(stringResource(R.string.ui_check_in), stay.checkin, { update(stay.copy(checkin = it)) }, local)
                DateTimeField(stringResource(R.string.ui_checkout), stay.checkout, { update(stay.copy(checkout = it)) }, local)
                if (stay.checkin != null && stay.checkout != null && !stay.valid) {
                    PhoneNotice(stringResource(R.string.ui_choose_a_checkout_after_check_in), NoticeKind.Blocked)
                }
                TextButton(onClick = { stays = stays - stay }) { Text(stringResource(R.string.ui_remove_stay)) }
            }
        }
        OutlinedButton(enabled = stays.size < 512, onClick = { stays = stays + Stay() }) { Text(stringResource(R.string.ui_add_stay)) }
        val groups = profile.rules.groupBy { rule ->
            if (rule.optString("kind") == "task") TASK else model.templates.find { it.templateId == rule.optString("templateId") }?.serviceType
        }
        groups.forEach { (service, rules) ->
            if (service == null) return@forEach
            HorizontalDivider()
            SectionHeading(if (service == TASK) stringResource(R.string.ui_tasks) else systemLabel(serviceName(service)))
            rules.forEach { Text("${it.getString("title")} · ${it.timing()}") }
            val assignment = assignments[service] ?: Assignment()
            if (rules.any { it.getString("assignment") == "property" }) {
                val unassigned = stringResource(R.string.ui_unassigned)
                Choice(stringResource(R.string.ui_property_worker), assignment.worker, listOf("") + model.workers.map { it.id },
                    { id -> model.workers.find { it.id == id }?.name ?: unassigned }) {
                    assignments = assignments + (service to assignment.copy(worker = it))
                }
                if (assignment.worker.isBlank()) Text(stringResource(R.string.ui_jobs_using_the_property_worker_will_need_manual_assignment))
            }
            if (service != TASK) {
                val options = model.templates.filter { it.serviceType == service }
                val useProfile = stringResource(R.string.ui_use_profile_workflow)
                Choice(stringResource(R.string.ui_workflow), assignment.workflow, listOf("") + options.map { it.templateId },
                    { id -> options.find { it.templateId == id }?.title ?: useProfile }) {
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
        }) { Text(stringResource(R.string.ui_save_property_schedule)) }
    }
}
