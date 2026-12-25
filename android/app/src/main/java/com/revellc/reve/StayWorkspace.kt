package com.revellc.reve

import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CancellationException
import org.json.JSONObject

@Composable
internal fun StayLink(model: WorkspaceModel, entry: JSONObject) {
    if (!entry.isNull("booking_stay_id")) {
        PhoneLink("View reservation") {
            model.open(Page.Stay(entry.getString("booking_stay_id")), rememberCurrent = true)
        }
    }
}

private fun JSONObject.caption() = listOf(
    getString("unit"), getString("channel"), getString("state").replace('_', ' '),
    optString("guest"), optString("reference")
).filter(String::isNotBlank).joinToString(" · ")

private fun JSONObject.dates() = getString("arrival") + " to " + getString("departure")

@Composable
internal fun StayWorkspace(model: WorkspaceModel, page: Page) {
    PhoneBack(model, Page.Finance)
    val data = model.records ?: return
    if (page is Page.GuestMessages) {
        SectionHeading(data.getString("property"))
        Text(data.getString("guest") + " · " + data.getString("channel"))
        data.optString("replyReason").takeIf { it.isNotBlank() }?.let { PhoneNotice(it, NoticeKind.Blocked) }
        if (data.rows("messages").isEmpty()) Text("No messages yet.")
        data.rows("messages").forEach { message ->
            Detail(message.getString("author") + " · " + message.getString("delivery"), message.getString("body"))
            Text(message.getString("sentAt"), style = MaterialTheme.typography.bodyMedium)
            HorizontalDivider()
        }
        if (data.optString("stayId").isNotBlank()) PhoneLink("View reservation") {
            model.open(Page.Stay(data.getString("stayId")), rememberCurrent = true)
        }
        return
    }
    val admin = data.getBoolean("admin")
    val stays = data.rows("stays")
    val info = if (admin) "Simulated amounts" else "Simulated amounts · Your share only"
    if (page is Page.Stays) {
        val focus = LocalFocusManager.current
        var query by remember { mutableStateOf(page.query) }
        val search = {
            focus.clearFocus()
            model.searchStays(page.copy(query = query.trim()))
        }
        OutlinedTextField(query, { query = it }, Modifier.fillMaxWidth(), singleLine = true,
            label = { Text("Search stays") },
            trailingIcon = { TextButton(onClick = search, modifier = Modifier.heightIn(min = 48.dp)) { Text("Search") } },
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
            keyboardActions = KeyboardActions(onSearch = { search() }))
        Text(info, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (stays.isEmpty()) Text("No matching stays. Try a different property or date.")
        data.rows("receipts").forEach { receipt ->
            SectionHeading("Received " + receipt.getString("received"))
            Text(receipt.getString("date") + " · Matching stays")
            receipt.rows("shares").forEach { share ->
                val stay = stays.first { it.getString("id") == share.getString("stayId") }
                RecordRow(stay.getString("property") + " · " + share.getString("amount"), stay.dates()) {
                    model.open(Page.Stay(stay.getString("id")), rememberCurrent = true)
                }
            }
        }
        if (stays.isNotEmpty()) SectionHeading("Reservations")
        stays.forEach { stay ->
            RecordRow(stay.getString("property") + " · " + stay.dates(), stay.caption() + if (stay.getBoolean("pending")) " · Sync pending" else "") {
                model.open(Page.Stay(stay.getString("id")), rememberCurrent = true)
            }
        }
        return
    }
    val stay = stays.single()
    val detail = data.getJSONObject("detail")
    SectionHeading(stay.getString("property"))
    Text(stay.dates())
    Text(stay.caption())
    if (stay.getBoolean("pending")) PhoneNotice("Sync pending. Refresh before relying on these dates.", NoticeKind.Info)
    Text(info, color = MaterialTheme.colorScheme.onSurfaceVariant)
    val cases = detail.rows("cases")
    if (page is Page.Stay && page.caseId != null) {
        val decision = cases.firstOrNull { it.getString("id") == page.caseId }
        if (decision == null) PhoneNotice("This decision is no longer available.", NoticeKind.Blocked)
        else CaseDecision(model, decision, admin)
        return
    }
    val stages = detail.rows("stages")
    if (stages.isEmpty()) PhoneNotice("No matched earnings yet. Ask the Admin to check the booking.", NoticeKind.Info)
    stages.forEach { stage ->
        SectionHeading(stage.getString("label"))
        Text(stage.getString("total"), style = MaterialTheme.typography.titleMedium)
        if (stage.has("net")) Detail("After management fees", stage.getString("net"))
        if (stage.has("outstanding")) PhoneNotice("Unmatched " + stage.getString("outstanding") + ". Check the payout and receipt.", NoticeKind.Blocked)
        stage.rows("lines").forEach { line ->
            Detail(line.getString("label"), line.getString("amount"))
            if (line.has("reference")) Text(line.getString("reference"))
            if (line.has("net")) Text("Fee " + line.getString("fee") + " · Owner allocation " + line.getString("net"))
            val case = cases.firstOrNull { it.getString("id") == line.optString("caseId") }
            if (case != null) PhoneLink("Case decision · " + case.getString("state")) {
                model.open(Page.Stay(stay.getString("id"), case.getString("id")), rememberCurrent = true)
            }
            if (line.has("journalId")) PhoneLink("Statement entry") {
                model.open(Page.StatementEntry(line.getString("journalId")), rememberCurrent = true)
            }
        }
        HorizontalDivider()
    }
    cases.forEach { case -> CaseDecision(model, case, admin) }
    val threads = detail.optJSONArray("threads")
    if (threads != null) repeat(threads.length()) { index ->
        PhoneLink("Guest conversation " + (index + 1)) {
            model.open(Page.GuestMessages(threads.getString(index)), rememberCurrent = true)
        }
    } else if (admin) Text("No verified conversation. Check the guest inbox on the web.")
    detail.rows("jobs").forEach { job ->
        RecordRow(job.getString("title"), job.getString("state").replace('_', ' ')) {
            model.open(Page.JobDetails(job.getString("id")), rememberCurrent = true)
        }
    }
    SectionHeading("Stay history")
    detail.rows("history").forEach { event ->
        Detail("Revision " + event.getInt("revision") + " · " + event.getString("kind").replace('_', ' '), event.dates())
    }
    PhoneLink("Refresh") { model.reload() }
}

@Composable
private fun CaseDecision(model: WorkspaceModel, case: JSONObject, admin: Boolean) {
    SectionHeading(case.getString("category").replace('_', ' ').replaceFirstChar { it.uppercase() })
    Text(case.getString("remedy").replace('_', ' ') + " · " + case.getString("state"))
    if (case.has("approved")) Detail("Approved", case.getString("approved"))
    Text("Settlement · " + case.getString("settlement"))
    case.rows("photos").forEachIndexed { index, photo ->
        val view = if (admin) "records" else "shared"
        val path = listOf(case.getString("id"), view, photo.getString("kind"), photo.getString("id")).joinToString("/")
        StayPhoto(model, path, index + 1)
    }
}

@Composable
private fun StayPhoto(model: WorkspaceModel, path: String, number: Int) {
    var visible by remember(path) { mutableStateOf(false) }
    Button(onClick = { visible = !visible }) { Text(if (visible) "Hide photo $number" else "View photo $number") }
    if (!visible) return
    var image by remember(path) { mutableStateOf<android.graphics.Bitmap?>(null) }
    var error by remember(path) { mutableStateOf(false) }
    LaunchedEffect(path) {
        try {
            image = model.casePhoto(path)
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            error = true
        }
    }
    when {
        error -> PhoneNotice("Photo unavailable. Check access and refresh.", NoticeKind.Blocked)
        image == null -> Text("Loading photo…")
        else -> Image(checkNotNull(image).asImageBitmap(), "Case photo $number", Modifier.fillMaxWidth().heightIn(max = 420.dp))
    }
}
