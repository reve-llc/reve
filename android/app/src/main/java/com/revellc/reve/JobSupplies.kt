package com.revellc.reve

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import org.json.JSONArray
import org.json.JSONObject

private const val MAX_SUPPLY_QUANTITY = 10000

data class SupplyItem(val name: String, val quantity: Int, val storageLocation: String = "") {
    internal constructor(value: JSONObject) : this(
        value.getString("name"), value.getInt("quantity"), value.optString("storageLocation")
    )

    internal fun json() = JSONObject().put("name", name).put("quantity", quantity)
        .put("storageLocation", storageLocation.takeIf(String::isNotBlank))
}

internal data class SupplyDraft(val name: String = "", val quantity: String = "1", val location: String = "") {
    constructor(item: SupplyItem) : this(item.name, item.quantity.toString(), item.storageLocation)

    fun valid(storage: Boolean) = name.isNotBlank() && quantity.toIntOrNull() in 1..MAX_SUPPLY_QUANTITY &&
        (!storage || location.isNotBlank())

    fun item() = SupplyItem(name.trim(), quantity.toInt(), location.trim())
}

@Composable
internal fun SupplyRows(rows: List<SupplyDraft>, onChange: (List<SupplyDraft>) -> Unit, storage: Boolean = false) {
    rows.forEachIndexed { index, row ->
        fun update(value: SupplyDraft) = onChange(rows.mapIndexed { i, item -> if (i == index) value else item })
        Column(verticalArrangement = Arrangement.spacedBy(5.dp)) {
            Text("Supply item ${index + 1}", style = MaterialTheme.typography.titleSmall)
            Field("Item name", row.name, { update(row.copy(name = it.take(120))) })
            if (storage) Field("Storage location", row.location, { update(row.copy(location = it.take(160))) })
            Field(if (storage) "Required quantity" else "Quantity", row.quantity,
                { update(row.copy(quantity = it.filter(Char::isDigit).take(5))) }, KeyboardType.Number)
            if (storage || rows.size > 1) {
                TextButton(onClick = { onChange(rows.filterIndexed { i, _ -> i != index }) }) { Text("Remove item ${index + 1}") }
            }
        }
    }
    OutlinedButton(enabled = rows.size < 32, onClick = { onChange(rows + SupplyDraft()) }) { Text("Add supply item") }
}

@Composable
internal fun JobOfflineControls(model: WorkspaceModel, job: Job) {
    if (model.account?.role != "worker" || model.work == null) return
    var discardGroup by rememberSaveable(job.id) { mutableStateOf<WorkGroup?>(null) }
    if (model.downloadedJobs.any { it.id == job.id }) {
        Text(if (model.usingDownloads) "Using downloaded job" else "Downloaded for offline work")
    } else OutlinedButton(enabled = !model.busy, onClick = model::downloadJob) { Text("Download job") }

    val active = model.pendingWork.count { it.error == null }
    if (active > 0) {
        Text("$active pending sync")
        TextButton(onClick = model::retryWorkSync) { Text("Sync now") }
    }
    val failed = model.pendingWork.filter { it.error != null }.distinctBy { it.group }
    failed.forEach { operation ->
        Text(operation.error.orEmpty(), color = MaterialTheme.colorScheme.error)
        TextButton(onClick = { discardGroup = operation.group }) {
            Text("Discard unsynced ${discardDescription(operation.group)}")
        }
    }
    discardGroup?.let { group ->
        AlertDialog(
            onDismissRequest = { discardGroup = null },
            title = { Text("Discard unsynced changes?") },
            text = { Text("This removes unsynced ${discardDescription(group)} from this device.") },
            confirmButton = { Button(onClick = {
                model.discardUnsyncedWork(group)
                discardGroup = null
            }) { Text("Discard changes") } },
            dismissButton = { TextButton(onClick = { discardGroup = null }) { Text("Cancel") } }
        )
    }
}

private fun discardDescription(group: WorkGroup) = when (group) {
    WorkGroup.Checklist -> "checklist changes"
    WorkGroup.Supplies -> "supply and claim changes"
    WorkGroup.Arrival -> "arrival"
    WorkGroup.Departure -> "departure"
}

@Composable
internal fun JobSuppliesScreen(model: WorkspaceModel, job: Job) {
    val account = model.account ?: return
    val work = model.work ?: return
    val supplies = work.optJSONObject("supplies")
    val worker = account.role == "worker"
    val manager = account.role == "manager"
    val pending = model.pendingWork.filter { it.group == WorkGroup.Supplies }
    val editable = !model.busy && pending.none { it.error != null }
    if (job.pickList.isNotEmpty()) {
        val pickup = supplies?.optJSONObject("pickup")?.optJSONArray("picked")
        val queued = pending.firstOrNull { it.kind == "pickup" && it.error == null }?.supplyAction?.optJSONArray("picked")
        PickList(job, pickup, queued, worker && editable) { picked ->
            model.submitSupply("pickup", JSONObject().put("picked", JSONArray(picked)))
        }
    }
    if (!worker && !manager) return
    HorizontalDivider()
    SectionHeading("Worker claims")
    if (worker) {
        WorkerClaimForm(job.id, editable) { kind, payload -> model.submitSupply(kind, payload) }
        pending.filter { it.kind in listOf("supplies", "service") && it.error == null }.forEach { operation ->
            val action = operation.supplyAction
            Text("${claimName(operation.kind)} pending sync")
            SupplySummary(action?.optJSONArray("items"))
            action?.optString("note")?.takeIf(String::isNotBlank)?.let { Text(it) }
        }
    }
    val claims = supplies?.optJSONArray("claims")
    if (claims != null && claims.length() == 0 && pending.none { it.error == null && it.kind != "pickup" }) {
        Text("No claims for this job.")
    }
    if (claims != null) for (index in 0 until claims.length()) {
        ClaimRecord(model, job, claims.getJSONObject(index), manager)
    }
}

@Composable
private fun PickList(job: Job, pickup: JSONArray?, queued: JSONArray?, editable: Boolean, onConfirm: (List<Int>) -> Unit) {
    var quantities by remember(job.id, job.pickList) { mutableStateOf(List(job.pickList.size) { "" }) }
    val picked = pickup ?: queued
    HorizontalDivider()
    SectionHeading("Storage pick list")
    if (picked == null && editable) Text("Enter the quantities you picked up. Any shortage goes to your manager.")
    job.pickList.forEachIndexed { index, item ->
        Detail(item.name, "${item.storageLocation} · Required ${item.quantity}")
        if (picked != null) Text("Picked ${picked.getInt(index)}")
        else if (editable) Field("Picked quantity for ${item.name}", quantities[index], { quantity ->
            quantities = quantities.mapIndexed { i, previous -> if (i == index) quantity.filter(Char::isDigit).take(5) else previous }
        }, KeyboardType.Number)
    }
    if (queued != null) Text("Pickup pending sync")
    if (picked == null && editable) {
        val valid = quantities.indices.all { index -> quantities[index].toIntOrNull() in 0..job.pickList[index].quantity }
        Button(enabled = valid, onClick = { onConfirm(quantities.map(String::toInt)) }) { Text("Confirm pickup") }
    }
}

@Composable
private fun WorkerClaimForm(jobId: String, editable: Boolean, onSubmit: (String, JSONObject) -> Boolean) {
    var form by rememberSaveable(jobId) { mutableStateOf<String?>(null) }
    var note by rememberSaveable(jobId) { mutableStateOf("") }
    var items by remember(jobId) { mutableStateOf(listOf(SupplyDraft())) }

    OutlinedButton(enabled = editable, onClick = { form = "supplies"; note = "" }) { Text("Request supplies") }
    OutlinedButton(enabled = editable, onClick = { form = "service"; note = "" }) { Text("Request extra service") }
    val kind = form ?: return
    if (kind == "supplies") SupplyRows(items, { items = it })
    Field(if (kind == "service") "Service description" else "Notes (optional)", note, { note = it.take(2000) })
    val valid = if (kind == "service") note.isNotBlank() else items.all { it.valid(storage = false) }
    Button(enabled = editable && valid, onClick = {
        val payload = JSONObject().put("note", note.trim())
        if (kind == "supplies") payload.put("items", JSONArray(items.map { it.item().json() }))
        if (onSubmit(kind, payload)) {
            form = null
            note = ""
            items = listOf(SupplyDraft())
        }
    }) { Text("Send claim") }
    TextButton(onClick = { form = null }) { Text("Cancel") }
}

private fun claimName(kind: String) = if (kind == "supplies") "Supply claim" else "Extra service claim"

@Composable
private fun SupplySummary(items: JSONArray?) {
    if (items == null) return
    for (index in 0 until items.length()) {
        val item = SupplyItem(items.getJSONObject(index))
        val storage = item.storageLocation.takeIf(String::isNotBlank)?.let { " · $it" }.orEmpty()
        Text("${item.quantity} × ${item.name}$storage")
    }
}

@Composable
private fun ClaimRecord(model: WorkspaceModel, job: Job, claim: JSONObject, manager: Boolean) {
    val id = claim.getString("id")
    var resolving by rememberSaveable(id) { mutableStateOf(false) }
    var reason by rememberSaveable(id) { mutableStateOf("") }
    val resolvedAt = claim.cleanString("resolvedAt")
    val original = (model.page as? Page.JobDetails)?.sourceClaimId == id
    val focus = remember { BringIntoViewRequester() }
    LaunchedEffect(original) {
        if (original) focus.bringIntoView()
    }
    Column(Modifier.bringIntoViewRequester(focus), verticalArrangement = Arrangement.spacedBy(5.dp)) {
        Detail(claimName(claim.getString("kind")), "${claim.getString("worker")} · ${scheduleDate(claim.getString("createdAt"))}")
        SupplySummary(claim.optJSONArray("items"))
        claim.cleanString("note").takeIf(String::isNotBlank)?.let { Text(it) }
        val resolution = claim.cleanString("resolution")
        if (resolution.isBlank()) Text("Open")
        else {
            val status = when (resolution) {
                "resolved" -> "Resolved"
                "spending_request" -> "Spending request created"
                else -> "Follow-up job scheduled"
            }
            val resolvedBy = claim.cleanString("resolvedBy")
            Text(listOf(status, resolvedBy, resolvedAt.takeIf(String::isNotBlank)?.let(::scheduleDate).orEmpty())
                .filter(String::isNotBlank).joinToString(" · "))
            claim.cleanString("resolutionNote").takeIf(String::isNotBlank)?.let { Text(it) }
        }
        val followUp = claim.cleanString("followUpJobId")
        if (followUp.isNotBlank()) {
            TextButton(onClick = { model.open(Page.JobDetails(followUp), rememberCurrent = true) }) { Text("View follow-up job") }
        }
        val spendingRequest = claim.cleanString("spendingRequestId")
        if (spendingRequest.isNotBlank()) {
            TextButton(onClick = { model.open(Page.SpendingDetails(spendingRequest), rememberCurrent = true) }) {
                Text("View spending request")
            }
        }
        ChatAction(model, "Discuss claim", "job", "claim", id)
        if (manager && resolution.isBlank()) {
            OutlinedButton(enabled = !model.busy, onClick = { resolving = true }) { Text("Resolve claim") }
            TextButton(onClick = { model.open(Page.ScheduleJob(job.propertyId, id), rememberCurrent = true) }) {
                Text("Schedule follow-up")
            }
            TextButton(onClick = {
                model.open(Page.NewSpendingRequest(job.propertyId, job.id, id), rememberCurrent = true)
            }) { Text("Create spending request") }
            if (resolving) {
                Field("Resolution reason", reason, { reason = it.take(2000) })
                Button(enabled = !model.busy && reason.isNotBlank(), onClick = {
                    model.submitSupply("resolve", JSONObject().put("claimId", id).put("note", reason.trim()))
                }) { Text("Save resolution") }
                TextButton(onClick = { resolving = false }) { Text("Cancel") }
            }
        }
    }
}

private fun JSONObject.cleanString(key: String) = if (isNull(key)) "" else optString(key)
