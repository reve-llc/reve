package com.revellc.reve

import androidx.compose.ui.res.stringResource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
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
import androidx.compose.ui.Alignment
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
            Text(stringResource(R.string.ui_supply_item, index + 1), style = MaterialTheme.typography.titleSmall)
            Field(stringResource(R.string.ui_item_name), row.name, { update(row.copy(name = it.take(120))) })
            if (storage) Field(stringResource(R.string.ui_storage_location), row.location, { update(row.copy(location = it.take(160))) })
            Field(if (storage) stringResource(R.string.ui_required_quantity) else stringResource(R.string.ui_quantity), row.quantity,
                { update(row.copy(quantity = it.filter(Char::isDigit).take(5))) }, KeyboardType.Number)
            if (storage || rows.size > 1) {
                TextButton(onClick = { onChange(rows.filterIndexed { i, _ -> i != index }) }) { Text(stringResource(R.string.ui_remove_item, index + 1)) }
            }
        }
    }
    OutlinedButton(enabled = rows.size < 32, onClick = { onChange(rows + SupplyDraft()) }) { Text(stringResource(R.string.ui_add_supply_item)) }
}

@Composable
internal fun JobOfflineControls(model: WorkspaceModel, job: Job) {
    if (model.account?.role != "worker" || model.work == null) return
    var discardGroup by rememberSaveable(job.id) { mutableStateOf<WorkGroup?>(null) }
    if (model.downloadedJobs.any { it.id == job.id }) {
        Text(if (model.usingDownloads) stringResource(R.string.ui_using_downloaded_job) else stringResource(R.string.ui_downloaded_for_offline_work))
        if (!model.usingDownloads && model.work?.has("reference") == true) {
            TextButton(enabled = !model.busy, onClick = model::downloadJob) { Text(stringResource(R.string.ui_download_reference_examples)) }
        }
    } else OutlinedButton(enabled = !model.busy, onClick = model::downloadJob) { Text(stringResource(R.string.ui_download_job)) }

    val active = model.pendingWork.count { it.error == null }
    if (active > 0) {
        Text(stringResource(R.string.ui_pending_sync, active))
        TextButton(onClick = model::retryWorkSync) { Text(stringResource(R.string.ui_sync_now)) }
    }
    val failed = model.pendingWork.filter { it.error != null }.distinctBy { it.group }
    failed.forEach { operation ->
        Text(systemLabel(operation.error.orEmpty()), color = MaterialTheme.colorScheme.error)
        TextButton(onClick = { discardGroup = operation.group }) {
            Text(stringResource(R.string.ui_discard_unsynced, discardDescription(operation.group)))
        }
    }
    discardGroup?.let { group ->
        AlertDialog(
            onDismissRequest = { discardGroup = null },
            title = { Text(stringResource(R.string.ui_discard_unsynced_changes)) },
            text = { Text(stringResource(R.string.ui_this_removes_unsynced_from_this_device, discardDescription(group))) },
            confirmButton = { Button(onClick = {
                model.discardUnsyncedWork(group)
                discardGroup = null
            }) { Text(stringResource(R.string.ui_discard_changes)) } },
            dismissButton = { TextButton(onClick = { discardGroup = null }) { Text(stringResource(R.string.ui_cancel)) } }
        )
    }
}

@Composable
private fun discardDescription(group: WorkGroup) = stringResource(when (group) {
    WorkGroup.Checklist -> R.string.ui_checklist_changes
    WorkGroup.Supplies -> R.string.ui_supply_and_claim_changes
    WorkGroup.Arrival -> R.string.ui_arrival
    WorkGroup.Departure -> R.string.ui_departure
})

@Composable
internal fun JobSuppliesScreen(model: WorkspaceModel, job: Job) {
    val work = model.work ?: return
    val role = model.account?.role ?: return
    val supplies = work.optJSONObject("supplies") ?: return
    val pending = model.pendingWork.filter { it.group == WorkGroup.Supplies }
    val editable = !model.busy && pending.none { it.error != null }
    val canDeliver = work.readEntryGate()?.state != "blocked"
    if (job.pickList.isNotEmpty()) {
        val pickup = supplies.optJSONObject("pickup")
        val queuedPickup = pending.firstOrNull { it.kind == "pickup" && it.error == null }?.supplyAction
        val picked = pickup?.optJSONArray("picked") ?: queuedPickup?.optJSONArray("picked")
        val delivered = pickup?.optJSONArray("delivered")
        HorizontalDivider()
        SectionHeading(stringResource(R.string.ui_storage_pick_list))
        job.pickList.forEachIndexed { index, item ->
            Detail(item.name, stringResource(R.string.ui_required2, item.storageLocation, item.quantity))
            if (picked != null) Text(stringResource(R.string.ui_picked_delivered, picked.getInt(index), delivered.quantity(index)))
        }
        if (queuedPickup != null) Text(stringResource(R.string.ui_pickup_pending_sync))
        if (role == "worker" && picked == null) {
            var blocks by rememberSaveable(job.id) { mutableStateOf(false) }
            ReadinessCheck(blocks) { blocks = it }
            QuantityFields(job.id, job.pickList, job.pickList.map(SupplyItem::quantity),
                "Picked", "Confirm pickup", editable, initialPickup = true) { values ->
                model.submitSupply("pickup", JSONObject().put("picked", JSONArray(values)).put("blocksReadiness", blocks))
            }
        }
        if (role == "worker" && picked != null && canDeliver && pending.none { it.kind == "delivery" }) {
            QuantityFields(job.id, job.pickList, job.pickList.indices.map { picked.quantity(it) - delivered.quantity(it) },
                "Delivered", "Confirm storage delivery", editable) { values ->
                model.submitSupply("delivery", JSONObject().put("picked", JSONArray(values)))
            }
        }
    }
    if (role !in listOf("worker", "manager")) return
    HorizontalDivider()
    SectionHeading(stringResource(R.string.ui_worker_claims))
    if (role == "worker") {
        WorkerClaimForm(model, job.id, editable)
        pending.filter { it.error == null && it.kind in listOf("supplies", "repair", "service") }.forEach { operation ->
            Text(stringResource(R.string.ui_pending_sync, systemLabel(claimName(operation.kind))))
            operation.supplyAction?.optJSONArray("items")?.let { values ->
                for (index in 0 until values.length()) {
                    val item = SupplyItem(values.getJSONObject(index))
                    Text("${item.quantity} × ${item.name}")
                }
            }
            operation.supplyAction?.optString("note")?.takeIf(String::isNotBlank)?.let { Text(it) }
        }
    }
    val claims = supplies.optJSONArray("claims") ?: return
    if (claims.length() == 0 && pending.none { it.kind in listOf("supplies", "repair", "service") && it.error == null }) {
        Text(stringResource(R.string.ui_no_claims_for_this_job))
    }
    for (index in 0 until claims.length()) {
        ClaimRecord(model, job, claims.getJSONObject(index), role, supplies.optString("mode"),
            pending, editable, canDeliver, work.optString("state") == "completed")
    }
}

@Composable
private fun ReadinessCheck(blocks: Boolean, onChange: (Boolean) -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Checkbox(checked = blocks, onCheckedChange = onChange)
        Text(stringResource(R.string.ui_this_prevents_guest_readiness))
    }
}

@Composable
private fun QuantityFields(
    id: String, items: List<SupplyItem>, limits: List<Int>, label: String, action: String, editable: Boolean,
    initialPickup: Boolean = false, onSubmit: (List<Int>) -> Boolean
) {
    if (!initialPickup && limits.none { it > 0 }) return
    val defaults = List(items.size) { if (initialPickup) "" else "0" }
    var quantities by remember(id, action, limits) { mutableStateOf(defaults) }
    items.forEachIndexed { index, item ->
        if (limits[index] > 0) {
            Field("${systemLabel(label)} · ${item.name} (≤ ${limits[index]})", quantities[index], { quantity ->
                quantities = quantities.mapIndexed { i, previous -> if (i == index) quantity.filter(Char::isDigit).take(5) else previous }
            }, KeyboardType.Number)
        }
    }
    val valid = quantities.indices.all { quantities[it].toIntOrNull() in 0..limits[it] } &&
        (initialPickup || quantities.any { (it.toIntOrNull() ?: 0) > 0 })
    OutlinedButton(enabled = editable && valid, onClick = {
        if (onSubmit(quantities.map(String::toInt))) quantities = defaults
    }) { Text(systemLabel(action)) }
}

@Composable
private fun WorkerClaimForm(model: WorkspaceModel, jobId: String, editable: Boolean) {
    var form by rememberSaveable(jobId) { mutableStateOf<String?>(null) }
    var note by rememberSaveable(jobId) { mutableStateOf("") }
    var blocks by rememberSaveable(jobId) { mutableStateOf(false) }
    var items by remember(jobId) { mutableStateOf(listOf(SupplyDraft())) }

    fun choose(kind: String?) {
        form = kind
        note = ""
        blocks = false
        items = listOf(SupplyDraft())
    }
    OutlinedButton(enabled = editable, onClick = { choose("supplies") }) { Text(stringResource(R.string.ui_request_supplies)) }
    OutlinedButton(enabled = editable, onClick = { choose("repair") }) { Text(stringResource(R.string.ui_report_a_repair)) }
    OutlinedButton(enabled = editable, onClick = { choose("service") }) { Text(stringResource(R.string.ui_request_extra_service)) }
    val kind = form ?: return
    if (kind == "supplies") SupplyRows(items, { items = it })
    val description = when (kind) {
        "service" -> "Service description"
        "repair" -> "Repair description"
        else -> "Notes (optional)"
    }
    Field(systemLabel(description), note, { note = it.take(2000) })
    if (kind != "service") ReadinessCheck(blocks) { blocks = it }
    fun payload() = JSONObject().put("note", note.trim()).put("blocksReadiness", blocks).apply {
        if (kind == "supplies") put("items", JSONArray(items.map { it.item().json() }))
    }
    val valid = if (kind == "supplies") items.all { it.valid(storage = false) } else note.isNotBlank()
    Button(enabled = editable && valid, onClick = {
        if (model.submitSupply(kind, payload())) choose(null)
    }) { Text(if (kind == "repair") stringResource(R.string.ui_send_without_a_photo) else stringResource(R.string.ui_send_claim)) }
    if (kind == "repair") {
        Text(stringResource(R.string.ui_adding_a_photo_sends_the_repair_request))
        LiveCapture("photo", systemLabel("Stand back so the damage and its location are both visible."), editable && valid) { capture ->
            model.attachClaimPhoto(kind, payload(), capture, jobId)
            choose(null)
        }
    }
    TextButton(onClick = { choose(null) }) { Text(stringResource(R.string.ui_cancel)) }
}

private fun claimName(kind: String) = when (kind) {
    "supplies" -> "Supply claim"
    "repair" -> "Repair request"
    else -> "Extra service claim"
}

@Composable
private fun ClaimRecord(
    model: WorkspaceModel, job: Job, claim: JSONObject, role: String, mode: String, pending: List<PendingOperation>,
    editable: Boolean, canDeliver: Boolean, completed: Boolean
) {
    val id = claim.getString("id")
    val kind = claim.getString("kind")
    var resolving by rememberSaveable(id) { mutableStateOf(false) }
    var reason by rememberSaveable(id) { mutableStateOf("") }
    val manager = role == "manager"
    val source = !claim.optBoolean("linked")
    val tracked = claim.optBoolean("tracked")
    val original = (model.page as? Page.JobDetails)?.sourceClaimId == id
    val focus = remember { BringIntoViewRequester() }
    LaunchedEffect(original) {
        if (original) focus.bringIntoView()
    }
    val resolution = claim.cleanString("resolution")
    val followUp = claim.cleanString("followUpJobId")
    val spendStatus = claim.cleanString("spendingStatus")
    val spending = claim.cleanString("spendingRequestId")
    val purchase = claim.optJSONObject("purchase")
    val reimbursement = claim.optJSONObject("reimbursement")
    val items = claim.getJSONArray("items").let { values -> List(values.length()) { SupplyItem(values.getJSONObject(it)) } }
    val picked = claim.optJSONArray("picked")
    val purchased = claim.optJSONArray("purchased")
    val delivered = claim.optJSONArray("delivered")
    val ownPending = pending.filter { it.supplyAction?.optString("claimId") == id }
    fun action(kind: String, quantities: List<Int>? = null): Boolean {
        val payload = JSONObject().put("claimId", id)
        if (quantities != null) payload.put("picked", JSONArray(quantities))
        return model.submitSupply(kind, payload)
    }

    Column(Modifier.bringIntoViewRequester(focus), verticalArrangement = Arrangement.spacedBy(5.dp)) {
        Detail(systemLabel(claimName(kind)), "${claim.getString("worker")} · ${scheduleDate(claim.getString("createdAt"))}")
        items.forEachIndexed { index, item ->
            val storage = item.storageLocation.takeIf(String::isNotBlank)?.let { " · $it" }.orEmpty()
            Text("${item.quantity} × ${item.name}$storage")
            if (tracked) {
                val purchasedText = if (purchased.quantity(index) > 0) " · ${stringResource(R.string.ui_purchased)} ${purchased.quantity(index)}" else ""
                Text("${systemLabel("Picked")} ${picked.quantity(index)}$purchasedText · ${systemLabel("Delivered")} ${delivered.quantity(index)}")
            }
        }
        claim.cleanString("note").takeIf(String::isNotBlank)?.let { Text(it) }
        ClaimPhoto(model, claim.cleanString("problemPhotoId"), "View problem photo")
        if (resolution.isBlank()) {
            Text(if (claim.optBoolean("blocksReadiness")) stringResource(R.string.ui_open_blocks_guest_readiness) else stringResource(R.string.ui_open))
        } else {
            val status = when (resolution) {
                "resolved" -> "Resolved"
                "spending_request" -> "Spending request created"
                else -> "Follow-up job scheduled"
            }
            val resolvedAt = claim.cleanString("resolvedAt").takeIf(String::isNotBlank)?.let { scheduleDate(it) }.orEmpty()
            Text(listOf(systemLabel(status), claim.cleanString("resolvedBy"), resolvedAt).filter(String::isNotBlank).joinToString(" · "))
            claim.cleanString("resolutionNote").takeIf(String::isNotBlank)?.let { Text(it) }
        }
        val spendingText = when (spendStatus) {
            "pending" -> "Awaiting spending approval"
            "approved" -> "Spending approved"
            "declined" -> "Spending declined"
            else -> ""
        }
        if (spendingText.isNotEmpty()) Text(systemLabel(spendingText))
        if (followUp.isNotBlank() && source) {
            TextButton(onClick = { model.open(Page.JobDetails(followUp), rememberCurrent = true) }) { Text(stringResource(R.string.ui_view_follow_up_job)) }
        }
        if (spending.isNotBlank()) {
            TextButton(onClick = { model.open(Page.SpendingDetails(spending), rememberCurrent = true) }) { Text(stringResource(R.string.ui_view_spending_request)) }
        }
        if (source) ChatAction(model, stringResource(R.string.ui_discuss_claim), "job", "claim", id)
        if (purchase?.optString("status") == "authorized" && reimbursement == null) {
            Text(stringResource(R.string.ui_purchase_authorized_up_to, purchase.getString("limit"), purchase.getString("currency")))
        }
        if (purchase?.optString("status") == "unavailable" && reimbursement == null) {
            Text(stringResource(R.string.ui_worker_purchase_unavailable_check_with_your_manager))
        }
        if (reimbursement != null) {
            val paid = reimbursement.cleanString("paidAt")
            val reviewed = reimbursement.cleanString("reviewedAt").isNotEmpty()
            val status = if (paid.isNotEmpty()) "${stringResource(R.string.ui_repaid)} ${scheduleDate(paid)}"
                else systemLabel(if (reviewed) "Awaiting repayment" else "Receipt awaiting review")
            Text("${reimbursement.getString("amount")} ${reimbursement.getString("currency")} · $status")
            ClaimPhoto(model, reimbursement.cleanString("receiptId"), "View receipt photo")
            if (manager && source && paid.isEmpty()) {
                OutlinedButton(enabled = editable, onClick = { action(if (reviewed) "record_repayment" else "review_receipt") }) {
                    Text(if (reviewed) stringResource(R.string.ui_record_repayment_made) else stringResource(R.string.ui_mark_receipt_reviewed))
                }
            }
        }
        if (claim.optBoolean("inventoryLinked") && resolution.isBlank()) {
            Text(stringResource(R.string.ui_handled_in_supplies))
        } else if (manager && source && resolution.isBlank() && followUp.isBlank()) {
            if (!tracked) OutlinedButton(enabled = editable, onClick = { resolving = true }) { Text(stringResource(R.string.ui_resolve_claim)) }
            if (spendStatus.isBlank() || spendStatus == "approved" || purchase != null) {
                TextButton(onClick = { model.open(Page.ScheduleJob(job.propertyId, id), rememberCurrent = true) }) {
                    Text(if (kind == "repair") stringResource(R.string.ui_schedule_technician) else if (tracked) stringResource(R.string.ui_schedule_storage_replenishment) else stringResource(R.string.ui_schedule_follow_up))
                }
            }
            if (spendStatus.isBlank() || spendStatus == "declined") {
                TextButton(onClick = {
                    model.open(Page.NewSpendingRequest(job.propertyId, job.id, id, repair = kind == "repair"), rememberCurrent = true)
                }) { Text(stringResource(R.string.ui_create_spending_request)) }
                if (tracked && kind == "supplies" && mode == "capped_purchase") {
                    if (claim.optBoolean("storageShort")) {
                        TextButton(onClick = {
                            model.open(Page.NewSpendingRequest(job.propertyId, job.id, id, workerPurchase = true), rememberCurrent = true)
                        }) { Text(stringResource(R.string.ui_authorize_worker_purchase)) }
                    } else OutlinedButton(enabled = editable, onClick = { action("storage_short") }) { Text(stringResource(R.string.ui_confirm_storage_shortage)) }
                }
            }
            if (resolving) {
                Field(stringResource(R.string.ui_resolution_reason), reason, { reason = it.take(2000) })
                Button(enabled = editable && reason.isNotBlank(), onClick = {
                    model.submitSupply("resolve", JSONObject().put("claimId", id).put("note", reason.trim()))
                }) { Text(stringResource(R.string.ui_save_resolution)) }
                TextButton(onClick = { resolving = false }) { Text(stringResource(R.string.ui_cancel)) }
            }
        }
        if (role == "worker" && resolution.isBlank() && tracked && claim.optBoolean("assignedHere")) {
            if (kind == "repair" && !source) {
                Button(enabled = editable && completed && ownPending.none { it.kind == "repair_complete" },
                    onClick = { action("repair_complete") }) { Text(stringResource(R.string.ui_confirm_repair_completed)) }
            }
            if (kind == "supplies") {
                val queuedPickup = ownPending.firstOrNull { it.kind == "claim_pickup" }?.supplyAction?.optJSONArray("picked")
                val queuedPurchase = ownPending.firstOrNull { it.kind == "receipt" }?.supplyAction?.optJSONArray("picked")
                if (!source && queuedPickup == null) {
                    QuantityFields(id, items, items.indices.map { items[it].quantity - picked.quantity(it) - purchased.quantity(it) },
                        "Picked", "Confirm replenishment pickup", editable) { action("claim_pickup", it) }
                }
                if (purchase?.optString("status") == "authorized" && reimbursement == null && queuedPurchase == null) {
                    ReceiptForm(model, job.id, id, items, purchase, editable)
                }
                if ((canDeliver || claim.optBoolean("deliveryAllowed")) && ownPending.none { it.kind == "claim_delivery" }) {
                    val limits = items.indices.map {
                        picked.quantity(it) + purchased.quantity(it) + queuedPickup.quantity(it) + queuedPurchase.quantity(it) - delivered.quantity(it)
                    }
                    QuantityFields(id, items, limits, "Delivered", "Confirm delivery", editable) { action("claim_delivery", it) }
                }
            }
        }
        if (ownPending.any { it.error == null }) Text(stringResource(R.string.ui_updates_pending_sync))
    }
}

@Composable
private fun ReceiptForm(
    model: WorkspaceModel, job: String, claim: String, items: List<SupplyItem>, purchase: JSONObject, editable: Boolean
) {
    var amount by rememberSaveable(claim) { mutableStateOf("") }
    var quantities by remember(claim) { mutableStateOf(List(items.size) { "0" }) }
    val currency = purchase.getString("currency")
    val eligible = purchase.getJSONArray("eligible")
    items.forEachIndexed { index, item ->
        if (eligible.optBoolean(index)) {
            Field(stringResource(R.string.ui_purchased_up_to, item.name, item.quantity), quantities[index], { quantity ->
                quantities = quantities.mapIndexed { i, previous -> if (i == index) quantity.filter(Char::isDigit).take(5) else previous }
            }, KeyboardType.Number)
        }
    }
    Field(stringResource(R.string.ui_receipt_total_in, currency), amount, { amount = it.take(19) }, KeyboardType.Decimal)
    val valid = quantities.indices.all { quantities[it].toIntOrNull() in 0..items[it].quantity } &&
        quantities.any { (it.toIntOrNull() ?: 0) > 0 } && amount.isNotBlank()
    Text(stringResource(R.string.ui_add_the_receipt_photo_to_send_the_purchase_for_review))
    LiveCapture("photo", systemLabel("Hold the phone directly above the receipt. Include all four corners."), editable && valid) { capture ->
        val payload = JSONObject().put("claimId", claim).put("amount", amount.trim()).put("currency", currency)
            .put("picked", JSONArray(quantities.map(String::toInt)))
        model.attachClaimPhoto("receipt", payload, capture, job)
    }
}

@Composable
private fun ClaimPhoto(model: WorkspaceModel, id: String, label: String) {
    if (id.isBlank()) return
    var preview by rememberSaveable(id) { mutableStateOf(false) }
    TextButton(onClick = { preview = true }) { Text(systemLabel(label)) }
    if (preview) EvidencePreview(model, id, photo = true) { preview = false }
}

private fun JSONObject.cleanString(key: String) = if (isNull(key)) "" else optString(key)
private fun JSONArray?.quantity(index: Int) = this?.optInt(index) ?: 0
