package com.revellc.reve

import androidx.compose.ui.res.stringResource
import android.app.DatePickerDialog
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import org.json.JSONObject
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale
import java.util.UUID

internal data class ReceiptValues(val amount: String, val currency: String, val receivedDate: String, val reference: String)
internal data class IncomeRevision(val values: ReceiptValues, val actor: String, val reason: String, val recordedAt: String)
internal data class IncomeReceipt(
    val id: String,
    val propertyId: String,
    val propertyName: String,
    val version: Int,
    val values: ReceiptValues,
    val history: List<IncomeRevision>
)

internal sealed interface PropertyActivityEntry {
    data class Receipt(val id: String, val values: ReceiptValues, val version: Int) : PropertyActivityEntry
    data class CompletedService(val id: String, val title: String, val serviceType: String, val completedAt: String) : PropertyActivityEntry
}

internal fun JSONObject.readReceiptValues() = ReceiptValues(
    getString("amount"), getString("currency"), getString("receivedDate"), getString("reference")
)

private fun receivedDate(value: String): String =
    LocalDate.parse(value).format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM))

@Composable
internal fun PropertyActivityScreen(model: WorkspaceModel) {
    if (model.propertyActivity.isEmpty()) Text(stringResource(R.string.ui_received_income_and_completed_services_will_appear_here))
    model.propertyActivity.forEach { entry ->
        when (entry) {
            is PropertyActivityEntry.Receipt -> {
                val value = entry.values
                val corrected = if (entry.version > 1) " · ${stringResource(R.string.ui_corrected)}" else ""
                RecordRow(
                    "${value.amount} ${value.currency}",
                    "${stringResource(R.string.ui_income_received)} · ${receivedDate(value.receivedDate)}\n${value.reference}$corrected"
                ) { model.open(Page.IncomeDetails(entry.id), rememberCurrent = true) }
            }
            is PropertyActivityEntry.CompletedService -> {
                RecordRow(entry.title, stringResource(R.string.ui_completed3, systemLabel(serviceName(entry.serviceType)), scheduleDate(entry.completedAt))) {
                    model.open(Page.JobDetails(entry.id), rememberCurrent = true)
                }
            }
        }
    }
}

@Composable
internal fun NewIncomeReceiptScreen(model: WorkspaceModel) {
    TextButton(onClick = model::back) { Text(stringResource(R.string.ui_back)) }
    val property = model.property ?: return
    Text(property.name)
    IncomeForm(model) { draft -> model.recordIncome(property.id, draft) }
}

@Composable
internal fun IncomeDetailsScreen(model: WorkspaceModel) {
    TextButton(onClick = model::back) { Text(stringResource(R.string.ui_back)) }
    val record = model.incomeReceipt ?: return
    ChatAction(model, stringResource(R.string.ui_discuss_receipt), "property", "income", record.id)
    val values = record.values
    var editing by rememberSaveable(record.id, record.version) { mutableStateOf(false) }
    RecordRow(stringResource(R.string.ui_property), record.propertyName) {
        model.open(Page.PropertyDetails(record.propertyId), rememberCurrent = true)
    }
    Detail(stringResource(R.string.ui_amount_received), "${values.amount} ${values.currency}")
    Detail(stringResource(R.string.ui_received_date), receivedDate(values.receivedDate))
    Detail(stringResource(R.string.ui_reference), values.reference)
    if (model.account?.role == "manager") {
        if (editing) {
            SectionHeading(stringResource(R.string.ui_correct_receipt))
            IncomeForm(model, record) { draft -> model.correctIncome(record.id, draft) }
            TextButton(enabled = !model.busy, onClick = { editing = false }) { Text(stringResource(R.string.ui_cancel)) }
            if (model.incomeConflict) {
                TextButton(enabled = !model.busy, onClick = { editing = false; model.reload() }) { Text(stringResource(R.string.ui_reload_receipt)) }
            }
        } else {
            OutlinedButton(enabled = !model.busy, onClick = { editing = true }) { Text(stringResource(R.string.ui_correct_receipt)) }
        }
    }

    SectionHeading(stringResource(R.string.ui_receipt_history))
    record.history.forEachIndexed { index, revision ->
        val value = revision.values
        val kind = stringResource(if (index == 0) R.string.ui_recorded else R.string.ui_corrected)
        Detail(
            "$kind · ${revision.actor} · ${scheduleDate(revision.recordedAt)}",
            "${value.amount} ${value.currency} · ${receivedDate(value.receivedDate)} · ${value.reference}"
        )
        if (revision.reason.isNotEmpty()) Text(revision.reason)
    }
}

@Composable
private fun IncomeForm(model: WorkspaceModel, initial: IncomeReceipt? = null, save: (JSONObject) -> Unit) {
    val values = initial?.values
    val context = LocalContext.current
    var amount by rememberSaveable { mutableStateOf(values?.amount.orEmpty()) }
    var currency by rememberSaveable { mutableStateOf(values?.currency ?: "DOP") }
    var date by rememberSaveable { mutableStateOf(values?.receivedDate.orEmpty()) }
    var reference by rememberSaveable { mutableStateOf(values?.reference.orEmpty()) }
    var reason by rememberSaveable { mutableStateOf("") }
    var previousPayload by rememberSaveable { mutableStateOf("") }
    var operationId by rememberSaveable { mutableStateOf("") }

    OutlinedTextField(
        amount, { amount = it.take(19) }, label = { Text(stringResource(R.string.ui_amount_received)) }, enabled = !model.busy,
        modifier = Modifier.fillMaxWidth(), singleLine = true,
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal)
    )
    Field(stringResource(R.string.ui_currency_code), currency, { currency = it.take(3) }, enabled = !model.busy)
    OutlinedButton(enabled = !model.busy, onClick = {
        val selected = if (date.isEmpty()) LocalDate.now() else LocalDate.parse(date)
        DatePickerDialog(context, { _, year, month, day ->
            date = LocalDate.of(year, month + 1, day).toString()
        }, selected.year, selected.monthValue - 1, selected.dayOfMonth).show()
    }) {
        Text(if (date.isEmpty()) stringResource(R.string.ui_received_date) else stringResource(R.string.ui_received_date2, receivedDate(date)))
    }
    Field(stringResource(R.string.ui_reference), reference, { reference = it.take(200) }, enabled = !model.busy)
    if (initial != null) {
        OutlinedTextField(
            reason, { reason = it.take(2000) }, label = { Text(stringResource(R.string.ui_correction_reason)) }, enabled = !model.busy,
            modifier = Modifier.fillMaxWidth(), minLines = 2
        )
    }
    Button(
        enabled = !model.busy && amount.isNotBlank() && currency.isNotBlank() && date.isNotBlank()
            && reference.isNotBlank() && (initial == null || reason.isNotBlank()),
        onClick = {
            val draft = JSONObject().put("amount", amount.trim()).put("currency", currency.trim().uppercase(Locale.ROOT))
                .put("receivedDate", date).put("reference", reference.trim())
            if (initial != null) draft.put("expectedVersion", initial.version).put("reason", reason.trim())
            val payload = draft.toString()
            if (previousPayload != payload) {
                previousPayload = payload
                operationId = UUID.randomUUID().toString()
            }
            save(draft.put("operationId", operationId))
        }
    ) {
        Text(if (model.busy) stringResource(R.string.ui_saving) else if (initial == null) stringResource(R.string.ui_record_receipt) else stringResource(R.string.ui_save_correction))
    }
}
