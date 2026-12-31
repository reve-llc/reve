package com.revellc.reve

import androidx.compose.ui.res.stringResource
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Matrix
import android.util.Base64
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.exifinterface.media.ExifInterface
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.io.File
import java.math.BigDecimal

internal fun JSONObject.rows(name: String): List<JSONObject> {
    val rows = optJSONArray(name) ?: return emptyList()
    return List(rows.length()) { rows.getJSONObject(it) }
}

@Composable
private fun money(value: Long, currency: String): String {
    val locale = androidx.compose.ui.platform.LocalConfiguration.current.locales[0]
    val number = java.text.NumberFormat.getNumberInstance(locale).apply {
        minimumFractionDigits = 2
        maximumFractionDigits = 2
    }
    return number.format(BigDecimal.valueOf(value, 2)) + " " + currency
}

@Composable
internal fun FinanceScreen(model: WorkspaceModel, entry: String? = null) {
    if (entry == null) PhoneLink(stringResource(R.string.ui_stay_earnings)) { model.open(Page.Stays(), rememberCurrent = true) }
    val data = model.records ?: return
    val entries = data.rows("entries")
    val bills = data.rows("bills").filterNot { it.optBoolean("simulated") }
    val agreements = data.rows("terms")
    val owner = model.account?.role == "owner"
    val names = data.rows("properties").associate { it.getString("id") to it.getString("name") }
    if (entry != null) {
        val selected = entries.firstOrNull { it.getString("id") == entry }
        if (selected == null) PhoneNotice(stringResource(R.string.ui_this_entry_is_no_longer_available), NoticeKind.Blocked)
        else {
            val currency = selected.getString("currency")
            SectionHeading(selected.getString("name"))
            Text(stringResource(R.string.ui_simulated_booking))
            Text(selected.getString("booked") + " · " + selected.getString("category"))
            Detail(stringResource(R.string.ui_received), money(selected.getLong("bank"), currency))
            Detail(stringResource(R.string.ui_fee), money(selected.getLong("fee"), currency))
            Detail(stringResource(R.string.ui_owner_allocation), money(selected.getLong("owner_delta"), currency))
            Text(selected.getString("reference"))
            val contract = agreements.firstOrNull { it.getString("id") == selected.getString("agreement") }
            if (contract != null) Detail(stringResource(R.string.ui_agreement_from) + contract.getString("effective"), contract.getJSONObject("terms").getString("support"))
            val discussion = selected.getJSONArray("discussion")
            repeat(discussion.length()) { Text(discussion.getString(it)) }
            StayLink(model, selected)
        }
        return
    }
    if (owner) agreements.filter { it.isNull("confirmed_at") }.forEach { a ->
        val terms = a.getJSONObject("terms")
        SectionHeading(names[a.getString("property_id")].orEmpty())
        Text(stringResource(R.string.ui_from) + a.getString("effective") + " · " + terms.getString("support"))
        if (terms.getBoolean("terminated")) Text(stringResource(R.string.ui_terminate_agreement))
        else {
            Text(stringResource(R.string.ui_markup_management, terms.getInt("markup") / 100.0, terms.getInt("management") / 100.0))
            Text(stringResource(R.string.ui_approval_above) + money(terms.getLong("limit"), a.getString("currency")))
        }
        Button(enabled = !model.busy, onClick = {
            model.submitRecord(JSONObject().put("action","confirm").put("property",a.getString("property_id")).put("id",a.getString("id")), true)
        }) { Text(stringResource(R.string.ui_confirm_agreement)) }
    }
    if (entries.isEmpty() && bills.isEmpty()) Text(stringResource(R.string.ui_no_financial_entries_yet))
    (entries + bills).map { it.getString("currency") }.distinct().forEach { currency ->
        val rows = entries.filter { it.getString("currency") == currency }
        val due = bills.filter { it.getString("currency") == currency && it.getString("state") != "reconciled" }
        val outstanding = due.sumOf { it.getLong("charge") }
        SectionHeading(stringResource(R.string.ui_available) + money(rows.sumOf { it.getLong("owner_delta") } - outstanding, currency))
        // Reversals retain the original kind and offset that same subtotal.
        fun subtotal(vararg kinds: String) = rows.filter { it.getString("kind") in kinds }.sumOf { it.getLong("bank") }
        val opening = subtotal("opening")
        val funding = subtotal("contribution", "distribution")
        val refunds = subtotal("refund")
        if (opening != 0L) Detail(stringResource(R.string.ui_opening_balance), money(opening, currency))
        if (funding != 0L) Detail(stringResource(R.string.ui_owner_transfers), money(funding, currency))
        if (refunds != 0L) Detail(stringResource(R.string.ui_refunds), money(refunds, currency))
        Detail(stringResource(R.string.ui_income_after_deductions), money(subtotal("income", "booking"), currency))
        Detail(stringResource(R.string.ui_expenses), money(subtotal("expense", "reimbursement"), currency))
        Detail(stringResource(R.string.ui_fees), money(rows.sumOf { it.getLong("fee") }, currency))
        Detail(stringResource(R.string.ui_outstanding), money(outstanding, currency))
        due.forEach { b ->
            Text(names[b.getString("property_id")].orEmpty() + " · " + b.getString("supplier") + " · " + money(b.getLong("charge"),currency))
            if (owner && !b.getBoolean("owner_approved")) Button(enabled = !model.busy, onClick = {
                model.submitRecord(JSONObject().put("action","approve").put("id",b.getString("id")).put("property",b.getString("property_id")),true)
            }) { Text(stringResource(R.string.ui_approve_charge)) }
        }
        rows.forEach { e -> key(e.getString("id")) {
            var open by remember { mutableStateOf(false) }
            RecordRow(e.getString("name") + " · " + money(e.getLong("owner_delta"),currency),
                e.getString("booked") + (if (e.isNull("booking_stay_id")) " · " else stringResource(R.string.ui_simulated)) + e.getString("category")) { open = !open }
            if (open) {
                StayLink(model, e)
                Text(e.getString("reference") + " · " + e.getString("evidence"))
                Text(stringResource(R.string.ui_fee2, e.getInt("rate") / 100.0) + money(e.getLong("fee"), currency))
                val contract = agreements.firstOrNull { it.getString("id") == e.getString("agreement") }
                if (contract != null) {
                    Text(stringResource(R.string.ui_agreement_from) + contract.getString("effective") + " · " + contract.getJSONObject("terms").getString("support"))
                }
                Text(stringResource(R.string.ui_agreement) + e.getString("agreement"))
                val discussion = e.getJSONArray("discussion")
                repeat(discussion.length()) { Text(discussion.getString(it)) }
                var text by remember { mutableStateOf("") }
                OutlinedTextField(text, { text = it }, label = { Text(stringResource(R.string.ui_discuss_this_entry)) })
                Button(enabled = text.isNotBlank() && !model.busy, onClick = {
                    model.submitRecord(JSONObject().put("action","discuss").put("property",e.getString("property_id"))
                        .put("id",e.getString("id")).put("note",text),true)
                }) { Text(stringResource(R.string.ui_send_message)) }
            }
        } }
    }
}

@Composable
internal fun InspectionScreen(model: WorkspaceModel) {
    val account = model.account ?: return
    if (account.role != "inspector") PhoneBack(model, Page.More)
    val data = model.records ?: return
    if (data.optBoolean("offline")) PhoneNotice(stringResource(R.string.ui_saved_assignments_offline), NoticeKind.Info)
    val files = LocalContext.current.noBackupFilesDir
    fun pendingFile(row: JSONObject) = File(File(files, "findings-" + row.optString("actorId", account.id)), row.getString("id"))
    val assignments = data.rows("people")
    if ("manager" in account.roles && assignments.isNotEmpty() && model.page == Page.Inspections) {
        var selected by remember { mutableStateOf(assignments.first()) }
        var standards by remember { mutableStateOf("") }
        Choice(stringResource(R.string.ui_job_and_inspector), selected, assignments, {
            it.getString("property") + " · " + it.getString("title") + " · " + it.getString("name")
        }) { selected = it }
        OutlinedTextField(standards, { standards = it }, label = { Text(stringResource(R.string.ui_checklist_and_known_issues)) })
        Button(enabled = standards.isNotBlank() && !model.busy, onClick = {
            model.submitRecord(JSONObject().put("action","assign").put("required",true)
                .put("job",selected.getString("job")).put("inspector",selected.getString("id")).put("note",standards), actorId = account.access?.actor("manager")?.id)
        }) { Text(stringResource(R.string.ui_assign_required_inspection)) }
    }
    TextButton(onClick = model::reload, enabled = !model.busy) { Text(stringResource(R.string.ui_refresh_inspections)) }
    val records = data.rows("records").filter {
        model.page != Page.Findings || it.rows("history").isNotEmpty() || pendingFile(it).exists()
    }
    if (records.isEmpty()) Text(if (model.page == Page.Findings) stringResource(R.string.ui_no_findings_yet) else stringResource(R.string.ui_no_inspections_assigned))
    records.forEach { i -> key(i.getString("id"), i.optString("actorId")) {
        val state = i.getString("state")
        val id = i.getString("id")
        val pending = pendingFile(i)
        val role = i.optString("actorRole", account.role)
        val actor = i.optString("actorId", account.id)
        HorizontalDivider()
        SectionHeading(i.getString("property"))
        Text(i.getString("title") + " · " + systemLabel(state))
        Text(i.getString("standards"))
        if (i.getBoolean("required") && state != "passed") PhoneNotice(stringResource(R.string.ui_required_before_check_in), NoticeKind.Blocked)
        i.rows("history").forEach { event ->
            Detail(event.getString("author") + " · " + systemLabel(event.getString("action")) + " · " + systemLabel(event.getString("severity")), event.getString("note"))
            if (!event.isNull("photo")) {
                val image by produceState<Bitmap?>(null, event) {
                    value = withContext(Dispatchers.Default) {
                        val bytes = Base64.decode(event.getString("photo"), Base64.DEFAULT)
                        val options = BitmapFactory.Options().apply { inSampleSize = 4 }
                        val decoded = BitmapFactory.decodeByteArray(bytes, 0, bytes.size, options)
                            ?: return@withContext null
                        val rotation = runCatching {
                            bytes.inputStream().use { ExifInterface(it).rotationDegrees }
                        }.getOrDefault(0)
                        if (rotation == 0) decoded else Bitmap.createBitmap(
                            decoded, 0, 0, decoded.width, decoded.height,
                            Matrix().apply { postRotate(rotation.toFloat()) }, true
                        )
                    }
                }
                image?.let { Image(it.asImageBitmap(),stringResource(R.string.ui_inspection_evidence),Modifier.fillMaxWidth().heightIn(max = 280.dp)) }
            }
        }
        if (pending.isFile) {
            val draft = produceState<JSONObject?>(null, pending) {
                value = withContext(Dispatchers.IO) {
                    runCatching { JSONObject(pending.readText()) }.getOrNull()
                }
            }.value
            if (draft != null) {
                PhoneNotice(
                    systemLabel("Saved on this phone") + " · " + systemLabel(draft.getString("action")) + " · " + draft.getString("note"),
                    NoticeKind.Info
                )
                Button(enabled = !model.busy, onClick = { model.submitRecord(draft, saved = pending, actorId = actor) }) {
                    Text(stringResource(R.string.ui_retry_sync))
                }
            }
        } else {
            var text by remember { mutableStateOf("") }
            var severity by remember { mutableStateOf("minor") }
            var photo by remember { mutableStateOf<File?>(null) }
            val chat = model.page == Page.Chat
            OutlinedTextField(text, { text = it }, label = { Text(if (chat) stringResource(R.string.ui_inspection_message) else stringResource(R.string.ui_finding_or_correction)) })
            if (!chat) {
                Choice(stringResource(R.string.ui_severity), severity, listOf("minor","major","critical"), { it }, true) { severity = it }
                LiveCapture("photo", i.getString("standards"), !model.busy) {
                    photo?.delete()
                    photo = it
                }
                photo?.let { ShotPreview(it, "photo", stringResource(R.string.ui_finding), Modifier.fillMaxWidth().heightIn(max = 220.dp)) }
            }
            val actions = when {
                role == "owner" -> emptyList()
                chat -> listOf("message" to "Send message")
                role == "inspector" && state in listOf("assigned","corrected") ->
                    listOf("passed" to "Pass inspection","returned" to "Request correction")
                role == "worker" && state == "returned" -> listOf("corrected" to "Request verification")
                else -> listOf("message" to "Send message")
            }
            (actions + ("maintenance" to "Report maintenance")).forEach { (action,label) ->
                Button(enabled = !model.busy && text.isNotBlank(), onClick = {
                    val change = JSONObject().put("action", action).put("id", id)
                        .put("note", text).put("severity", severity)
                    model.submitRecord(change, saved = pending, photo = photo, actorId = actor)
                }) { Text(systemLabel(label)) }
            }
        }
    } }
}
