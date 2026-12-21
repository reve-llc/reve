package com.revellc.reve

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.ui.Modifier
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.material3.Button
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import org.json.JSONObject
import java.util.UUID

internal data class SpendingRequest(
    val id: String,
    val propertyName: String,
    val category: String,
    val amount: String,
    val currency: String,
    val reason: String,
    val quote: String,
    val jobId: String,
    val jobTitle: String,
    val sourceClaimId: String,
    val status: String,
    val history: List<SpendingEvent>,
    val approvalEvaluation: ApprovalEvaluation?,
    val workerPurchase: Boolean
) {
    val displayAmount get() = "$amount $currency"
    val displayStatus get() = spendingStatus(if (approvalEvaluation?.outcome == "automatic") "automatically_approved" else status)
}

internal data class SpendingEvent(val kind: String, val actor: String, val note: String, val at: String)
internal data class ApprovalEvaluation(val category: String, val limit: String, val outcome: String)

private fun spendingStatus(status: String) = when (status) {
    "approved" -> "Approved"
    "declined" -> "Declined"
    "submitted" -> "Submitted"
    "automatically_approved" -> "Automatically approved"
    else -> "Awaiting approval"
}

@Composable
internal fun SpendingListScreen(model: WorkspaceModel) {
    Heading("Spending")
    if (model.account?.role == "manager") {
        TextButton(onClick = { model.open(Page.NewSpendingRequest(), rememberCurrent = true) }) {
            Text("New spending request")
        }
    }
    if (model.account?.role == "owner") {
        TextButton(onClick = { model.open(Page.ApprovalRules(), rememberCurrent = true) }) {
            Text("Automatic approvals")
        }
    }
    val requests = model.spendingRequests
    val ready = !model.busy && model.error == null
    if (model.account?.role == "owner") {
        SectionHeading("Approvals")
        SpendingRows(model, requests.filter { it.status == "pending" }, "No pending approvals.", ready)
        SectionHeading("Spending history")
        SpendingRows(model, requests.filter { it.status != "pending" }, "No spending decisions yet.", ready)
    } else {
        SpendingRows(model, requests, "No spending requests yet.", ready)
    }
}

@Composable
private fun SpendingRows(model: WorkspaceModel, requests: List<SpendingRequest>, empty: String, ready: Boolean) {
    if (requests.isEmpty() && ready) Text(empty)
    requests.forEach { request ->
        RecordRow("${request.displayAmount} · ${request.category}", "${request.propertyName} · ${request.displayStatus}") {
            model.open(Page.SpendingDetails(request.id), rememberCurrent = true)
        }
    }
}

@Composable
internal fun NewSpendingScreen(model: WorkspaceModel, target: Page.NewSpendingRequest) {
    TextButton(onClick = model::back) { Text("Back") }
    Heading("New spending request")
    val initial = target.propertyId?.let { id -> model.properties.find { it.id == id } }
    if (model.properties.isEmpty() || (target.sourceClaimId != null && initial == null)) {
        if (!model.busy && model.error == null) Text(
            if (target.sourceClaimId == null) "You need an assigned property to request spending." else "This claim is unavailable."
        )
        return
    }
    var selectedProperty by rememberSaveable { mutableStateOf(initial?.id ?: model.properties.first().id) }
    var selectedJob by rememberSaveable { mutableStateOf(target.jobId) }
    var category by rememberSaveable { mutableStateOf("") }
    var amount by rememberSaveable { mutableStateOf("") }
    var currency by rememberSaveable { mutableStateOf("DOP") }
    var reason by rememberSaveable { mutableStateOf("") }
    var quote by rememberSaveable { mutableStateOf("") }
    var previousPayload by rememberSaveable { mutableStateOf("") }
    var operationId by rememberSaveable { mutableStateOf("") }

    val property = model.properties.find { it.id == selectedProperty } ?: return
    if (target.sourceClaimId == null) {
        Choice("Property", property, model.properties, Property::name) {
            selectedProperty = it.id
            selectedJob = null
        }
    } else {
        Detail("Property", property.name)
    }
    Field("Category", category, { category = it.take(80) })
    Field("Amount", amount, { amount = it.take(19) }, KeyboardType.Decimal)
    Field("Currency code", currency, { currency = it.uppercase().take(3) })
    NotesField("Reason", reason) { reason = it.take(2000) }
    if (target.workerPurchase) Text("The worker can buy eligible items once this proposal is approved.")
    NotesField(if (target.repair) "Technician quote" else "Quote (optional)", quote) { quote = it.take(2000) }
    if (target.sourceClaimId == null) {
        val jobs = model.jobs.filter { it.propertyId == property.id }
        Choice("Related job (optional)", jobs.find { it.id == selectedJob }, listOf(null) + jobs,
            { it?.title ?: "No related job" }) { selectedJob = it?.id }
    } else {
        Text("Linked to the original worker claim.")
    }
    Button(enabled = !model.busy && category.isNotBlank() && amount.isNotBlank() &&
        currency.length == 3 && reason.isNotBlank() && (!target.repair || quote.isNotBlank()), onClick = {
        val draft = JSONObject().put("propertyId", property.id).put("jobId", selectedJob)
            .put("sourceClaimId", target.sourceClaimId).put("category", category.trim())
            .put("amount", amount.trim()).put("currency", currency.trim()).put("reason", reason.trim())
            .put("quote", quote.trim()).put("workerPurchase", target.workerPurchase)
        val payload = draft.toString()
        if (payload != previousPayload) {
            operationId = UUID.randomUUID().toString()
            previousPayload = payload
        }
        model.submitSpendingRequest(draft.put("operationId", operationId))
    }) { Text("Submit spending request") }
}

@Composable
internal fun SpendingDetailsScreen(model: WorkspaceModel) {
    PhoneBack(model, Page.Spending)
    Heading("Spending request")
    val request = model.spendingRequest ?: return
    Text(request.propertyName, color = MaterialTheme.colorScheme.onSurfaceVariant)
    Surface(
        color = MaterialTheme.colorScheme.surfaceContainerLow,
        shape = MaterialTheme.shapes.large,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant)
    ) {
        Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(request.displayAmount, style = MaterialTheme.typography.titleLarge)
            Text(request.displayStatus, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Detail("Category", request.category)
            Detail("Reason", request.reason)
        }
    }
    request.approvalEvaluation?.let {
        val threshold = if (it.outcome == "automatic") "Below" else "At or above"
        val scope = if (it.category.isEmpty()) "general" else "${it.category} category"
        Detail("Approval rule at submission", "$threshold the $scope limit of ${it.limit} ${request.currency}.")
    }
    if (request.workerPurchase) Detail("Fulfillment", "Worker purchase")
    if (request.quote.isNotBlank()) Detail("Quote", request.quote)
    if (request.jobId.isNotBlank()) {
        TextButton(onClick = { model.open(Page.JobDetails(request.jobId), rememberCurrent = true) }) {
            Text("Related job · ${request.jobTitle}")
        }
    }
    if (request.sourceClaimId.isNotBlank()) {
        TextButton(onClick = { model.open(Page.JobDetails(request.jobId, request.sourceClaimId), rememberCurrent = true) }) {
            Text("View original claim")
        }
    }
    if (model.account?.role == "owner" && request.status == "pending") SpendingDecisionButtons(model, request.id)
    ChatAction(model, "Discuss request", "property", "spending", request.id)
    SectionHeading("History")
    request.history.forEach { event ->
        Detail(spendingStatus(event.kind), "${event.actor} · ${scheduleDate(event.at)}")
        if (event.note.isNotBlank()) Text(event.note)
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SpendingDecisionButtons(model: WorkspaceModel, requestId: String) {
    var note by rememberSaveable { mutableStateOf("") }
    var previousPayload by rememberSaveable { mutableStateOf("") }
    var operationId by rememberSaveable { mutableStateOf("") }

    fun decide(decision: String) {
        val draft = JSONObject().put("decision", decision).put("note", note.trim())
        val payload = draft.toString()
        if (payload != previousPayload) {
            operationId = UUID.randomUUID().toString()
            previousPayload = payload
        }
        model.decideSpending(requestId, draft.put("operationId", operationId))
    }

    NotesField("Decision note (optional)", note) { note = it.take(2000) }
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Button(enabled = !model.busy, onClick = { decide("approved") }) { Text("Approve request") }
        OutlinedButton(
            enabled = !model.busy, border = controlBorder(!model.busy), onClick = { decide("declined") }
        ) { Text("Decline request") }
    }
}
