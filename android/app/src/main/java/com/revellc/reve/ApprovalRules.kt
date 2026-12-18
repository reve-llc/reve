package com.revellc.reve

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

internal data class ApprovalRule(val id: String, val currency: String, val category: String, val limit: String)

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun ApprovalRulesScreen(model: WorkspaceModel) {
    TextButton(onClick = model::back) { Text("Back to spending") }
    Heading("Automatic approvals")
    val property = model.property
    if (property == null) {
        if (!model.busy && model.error == null) Text("No properties available.")
        if (model.error != null) TextButton(onClick = model::reload) { Text("Try again") }
        return
    }
    Choice("Property", property, model.properties, Property::name) {
        if (!model.busy) model.selectApprovalProperty(it.id)
    }
    var editingId by rememberSaveable { mutableStateOf<String?>(null) }
    var byCategory by rememberSaveable { mutableStateOf(false) }
    var currency by rememberSaveable { mutableStateOf("DOP") }
    var category by rememberSaveable { mutableStateOf("") }
    var limit by rememberSaveable { mutableStateOf("") }

    fun edit(rule: ApprovalRule?) {
        editingId = rule?.id
        byCategory = !rule?.category.isNullOrEmpty()
        currency = rule?.currency ?: "DOP"
        category = rule?.category.orEmpty()
        limit = rule?.limit.orEmpty()
    }

    model.approvalRules.forEach { rule ->
        val label = if (rule.category.isEmpty()) "General limit" else "${rule.category} category"
        Detail(label, "Below ${rule.limit} ${rule.currency}")
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedButton(enabled = !model.busy, onClick = { edit(rule) }) { Text("Edit rule") }
            OutlinedButton(enabled = !model.busy, onClick = {
                model.removeApprovalRule(rule.id) { if (editingId == rule.id) edit(null) }
            }) { Text("Remove rule") }
        }
    }
    Text("A category rule takes precedence over the general limit in the same currency. Requests below the selected limit are approved automatically.")
    val label: (Boolean) -> String = { if (it) "Category rule" else "General limit" }
    if (editingId == null) {
        Choice("Rule type", byCategory, listOf(false, true), label) { byCategory = it }
        Field("Currency code", currency, { currency = it.uppercase().take(3) })
        if (byCategory) Field("Category", category, { category = it.take(80) })
    } else {
        Detail("Rule type", label(byCategory))
        Detail("Currency code", currency)
        if (byCategory) Detail("Category", category)
    }
    Field("Limit", limit, { limit = it.take(19) }, KeyboardType.Decimal)
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Button(
            enabled = !model.busy && currency.length == 3 && limit.isNotBlank() && (!byCategory || category.isNotBlank()),
            onClick = {
                val draft = JSONObject().put("currency", currency.trim()).put("limit", limit.trim())
                    .put("category", if (byCategory) category.trim() else "")
                model.saveApprovalRule(draft) { edit(null) }
            }
        ) { Text("Save rule") }
        if (editingId != null) {
            OutlinedButton(enabled = !model.busy, onClick = { edit(null) }) { Text("Cancel editing") }
        }
    }
}
