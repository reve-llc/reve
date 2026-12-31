package com.revellc.reve

import androidx.compose.ui.res.stringResource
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

@Composable
internal fun approvalScope(category: String): String = if (category.isEmpty()) stringResource(R.string.ui_general_limit)
    else stringResource(R.string.ui_category_rule) + " · " + category

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun ApprovalRulesScreen(model: WorkspaceModel) {
    TextButton(onClick = model::back) { Text(stringResource(R.string.ui_back_to_spending)) }
    val property = model.property
    if (property == null) {
        if (!model.busy && model.error == null) Text(stringResource(R.string.ui_no_properties_available))
        if (model.error != null) TextButton(onClick = model::reload) { Text(stringResource(R.string.ui_try_again)) }
        return
    }
    Choice(stringResource(R.string.ui_property), property, model.properties, Property::name) {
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
        val label = approvalScope(rule.category)
        Detail(label, stringResource(R.string.ui_below, rule.limit, rule.currency))
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedButton(enabled = !model.busy, onClick = { edit(rule) }) { Text(stringResource(R.string.ui_edit_rule)) }
            OutlinedButton(enabled = !model.busy, onClick = {
                model.removeApprovalRule(rule.id) { if (editingId == rule.id) edit(null) }
            }) { Text(stringResource(R.string.ui_remove_rule)) }
        }
    }
    Text(stringResource(R.string.ui_a_category_rule_takes_precedence_over_the_general_limit_in_the_sa))
    val label: (Boolean) -> String = { if (it) "Category rule" else "General limit" }
    if (editingId == null) {
        Choice(stringResource(R.string.ui_rule_type), byCategory, listOf(false, true), label, true) { byCategory = it }
        Field(stringResource(R.string.ui_currency_code), currency, { currency = it.uppercase().take(3) })
        if (byCategory) Field(stringResource(R.string.ui_category), category, { category = it.take(80) })
    } else {
        Detail(stringResource(R.string.ui_rule_type), systemLabel(label(byCategory)))
        Detail(stringResource(R.string.ui_currency_code), currency)
        if (byCategory) Detail(stringResource(R.string.ui_category), category)
    }
    Field(stringResource(R.string.ui_limit), limit, { limit = it.take(19) }, KeyboardType.Decimal)
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Button(
            enabled = !model.busy && currency.length == 3 && limit.isNotBlank() && (!byCategory || category.isNotBlank()),
            onClick = {
                val draft = JSONObject().put("currency", currency.trim()).put("limit", limit.trim())
                    .put("category", if (byCategory) category.trim() else "")
                model.saveApprovalRule(draft) { edit(null) }
            }
        ) { Text(stringResource(R.string.ui_save_rule)) }
        if (editingId != null) {
            OutlinedButton(enabled = !model.busy, onClick = { edit(null) }) { Text(stringResource(R.string.ui_cancel_editing)) }
        }
    }
}
