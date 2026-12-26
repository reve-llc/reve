package com.revellc.reve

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

private fun money(value: Long, currency: String) = BigDecimal.valueOf(value, 2).toPlainString() + " " + currency

@Composable
internal fun FinanceScreen(model: WorkspaceModel, entry: String? = null) {
    if (entry == null) PhoneLink("Stay earnings") { model.open(Page.Stays(), rememberCurrent = true) }
    val data = model.records ?: return
    val entries = data.rows("entries")
    val bills = data.rows("bills").filterNot { it.optBoolean("simulated") }
    val agreements = data.rows("terms")
    val owner = model.account?.role == "owner"
    val names = data.rows("properties").associate { it.getString("id") to it.getString("name") }
    if (entry != null) {
        val selected = entries.firstOrNull { it.getString("id") == entry }
        if (selected == null) PhoneNotice("This entry is no longer available.", NoticeKind.Blocked)
        else {
            val currency = selected.getString("currency")
            SectionHeading(selected.getString("name"))
            Text("Simulated booking")
            Text(selected.getString("booked") + " · " + selected.getString("category"))
            Detail("Received", money(selected.getLong("bank"), currency))
            Detail("Fee", money(selected.getLong("fee"), currency))
            Detail("Owner allocation", money(selected.getLong("owner_delta"), currency))
            Text(selected.getString("reference"))
            val contract = agreements.firstOrNull { it.getString("id") == selected.getString("agreement") }
            if (contract != null) Detail("Agreement from " + contract.getString("effective"), contract.getJSONObject("terms").getString("support"))
            val discussion = selected.getJSONArray("discussion")
            repeat(discussion.length()) { Text(discussion.getString(it)) }
            StayLink(model, selected)
        }
        return
    }
    if (owner) agreements.filter { it.isNull("confirmed_at") }.forEach { a ->
        val terms = a.getJSONObject("terms")
        SectionHeading(names[a.getString("property_id")].orEmpty())
        Text("From " + a.getString("effective") + " · " + terms.getString("support"))
        if (terms.getBoolean("terminated")) Text("Terminate agreement")
        else {
            Text("Markup ${terms.getInt("markup") / 100.0}% · Management ${terms.getInt("management") / 100.0}%")
            Text("Approval above " + money(terms.getLong("limit"), a.getString("currency")))
        }
        Button(enabled = !model.busy, onClick = {
            model.submitRecord(JSONObject().put("action","confirm").put("property",a.getString("property_id")).put("id",a.getString("id")), true)
        }) { Text("Confirm agreement") }
    }
    if (entries.isEmpty() && bills.isEmpty()) Text("No financial entries yet.")
    (entries + bills).map { it.getString("currency") }.distinct().forEach { currency ->
        val rows = entries.filter { it.getString("currency") == currency }
        val due = bills.filter { it.getString("currency") == currency && it.getString("state") != "reconciled" }
        val outstanding = due.sumOf { it.getLong("charge") }
        SectionHeading("Available " + money(rows.sumOf { it.getLong("owner_delta") } - outstanding, currency))
        // Reversals retain the original kind and offset that same subtotal.
        fun subtotal(vararg kinds: String) = rows.filter { it.getString("kind") in kinds }.sumOf { it.getLong("bank") }
        val opening = subtotal("opening")
        val funding = subtotal("contribution", "distribution")
        val refunds = subtotal("refund")
        if (opening != 0L) Detail("Opening balance", money(opening, currency))
        if (funding != 0L) Detail("Owner transfers", money(funding, currency))
        if (refunds != 0L) Detail("Refunds", money(refunds, currency))
        Detail("Income after deductions", money(subtotal("income", "booking"), currency))
        Detail("Expenses", money(subtotal("expense", "reimbursement"), currency))
        Detail("Fees", money(rows.sumOf { it.getLong("fee") }, currency))
        Detail("Outstanding", money(outstanding, currency))
        due.forEach { b ->
            Text(names[b.getString("property_id")].orEmpty() + " · " + b.getString("supplier") + " · " + money(b.getLong("charge"),currency))
            if (owner && !b.getBoolean("owner_approved")) Button(enabled = !model.busy, onClick = {
                model.submitRecord(JSONObject().put("action","approve").put("id",b.getString("id")).put("property",b.getString("property_id")),true)
            }) { Text("Approve charge") }
        }
        rows.forEach { e -> key(e.getString("id")) {
            var open by remember { mutableStateOf(false) }
            RecordRow(e.getString("name") + " · " + money(e.getLong("owner_delta"),currency),
                e.getString("booked") + (if (e.isNull("booking_stay_id")) " · " else " · Simulated · ") + e.getString("category")) { open = !open }
            if (open) {
                StayLink(model, e)
                Text(e.getString("reference") + " · " + e.getString("evidence"))
                Text("Fee ${e.getInt("rate") / 100.0}% · " + money(e.getLong("fee"), currency))
                val contract = agreements.firstOrNull { it.getString("id") == e.getString("agreement") }
                if (contract != null) {
                    Text("Agreement from " + contract.getString("effective") + " · " + contract.getJSONObject("terms").getString("support"))
                }
                Text("Agreement " + e.getString("agreement"))
                val discussion = e.getJSONArray("discussion")
                repeat(discussion.length()) { Text(discussion.getString(it)) }
                var text by remember { mutableStateOf("") }
                OutlinedTextField(text, { text = it }, label = { Text("Discuss this entry") })
                Button(enabled = text.isNotBlank() && !model.busy, onClick = {
                    model.submitRecord(JSONObject().put("action","discuss").put("property",e.getString("property_id"))
                        .put("id",e.getString("id")).put("note",text),true)
                }) { Text("Send message") }
            }
        } }
    }
}

@Composable
internal fun InspectionScreen(model: WorkspaceModel) {
    val account = model.account ?: return
    if (account.role != "inspector") PhoneBack(model, Page.More)
    val data = model.records ?: return
    if (data.optBoolean("offline")) PhoneNotice("Offline · Showing saved assignments", NoticeKind.Info)
    val files = LocalContext.current.noBackupFilesDir
    fun pendingFile(row: JSONObject) = File(File(files, "findings-" + row.optString("actorId", account.id)), row.getString("id"))
    val assignments = data.rows("people")
    if ("manager" in account.roles && assignments.isNotEmpty() && model.page == Page.Inspections) {
        var selected by remember { mutableStateOf(assignments.first()) }
        var standards by remember { mutableStateOf("") }
        Choice("Job and inspector", selected, assignments, {
            it.getString("property") + " · " + it.getString("title") + " · " + it.getString("name")
        }) { selected = it }
        OutlinedTextField(standards, { standards = it }, label = { Text("Checklist and known issues") })
        Button(enabled = standards.isNotBlank() && !model.busy, onClick = {
            model.submitRecord(JSONObject().put("action","assign").put("required",true)
                .put("job",selected.getString("job")).put("inspector",selected.getString("id")).put("note",standards), actorId = account.access?.actor("manager")?.id)
        }) { Text("Assign required inspection") }
    }
    TextButton(onClick = model::reload, enabled = !model.busy) { Text("Refresh inspections") }
    val records = data.rows("records").filter {
        model.page != Page.Findings || it.rows("history").isNotEmpty() || pendingFile(it).exists()
    }
    if (records.isEmpty()) Text(if (model.page == Page.Findings) "No findings yet." else "No inspections assigned.")
    records.forEach { i -> key(i.getString("id"), i.optString("actorId")) {
        val state = i.getString("state")
        val id = i.getString("id")
        val pending = pendingFile(i)
        val role = i.optString("actorRole", account.role)
        val actor = i.optString("actorId", account.id)
        HorizontalDivider()
        SectionHeading(i.getString("property"))
        Text(i.getString("title") + " · " + state)
        Text(i.getString("standards"))
        if (i.getBoolean("required") && state != "passed") PhoneNotice("Required before check-in", NoticeKind.Blocked)
        i.rows("history").forEach { event ->
            Detail(event.getString("author") + " · " + event.getString("action") + " · " + event.getString("severity"), event.getString("note"))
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
                image?.let { Image(it.asImageBitmap(),"Inspection evidence",Modifier.fillMaxWidth().heightIn(max = 280.dp)) }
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
                    "Saved on this phone · " + draft.getString("action") + " · " + draft.getString("note"),
                    NoticeKind.Info
                )
                Button(enabled = !model.busy, onClick = { model.submitRecord(draft, saved = pending, actorId = actor) }) {
                    Text("Retry sync")
                }
            }
        } else {
            var text by remember { mutableStateOf("") }
            var severity by remember { mutableStateOf("minor") }
            var photo by remember { mutableStateOf<File?>(null) }
            val chat = model.page == Page.Chat
            OutlinedTextField(text, { text = it }, label = { Text(if (chat) "Inspection message" else "Finding or correction") })
            if (!chat) {
                Choice("Severity", severity, listOf("minor","major","critical"), { it }) { severity = it }
                LiveCapture("photo", i.getString("standards"), !model.busy) {
                    photo?.delete()
                    photo = it
                }
                photo?.let { ShotPreview(it, "photo", "Finding", Modifier.fillMaxWidth().heightIn(max = 220.dp)) }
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
                }) { Text(label) }
            }
        }
    } }
}
