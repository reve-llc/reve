package com.revellc.reve

import androidx.compose.ui.res.stringResource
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
import androidx.compose.ui.platform.LocalConfiguration
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

@Composable
internal fun StayLink(model: WorkspaceModel, entry: JSONObject) {
    if (!entry.isNull("booking_stay_id")) {
        PhoneLink(stringResource(R.string.ui_view_reservation)) {
            model.open(Page.Stay(entry.getString("booking_stay_id")), rememberCurrent = true)
        }
    }
}

@Composable
private fun JSONObject.caption() = listOf(
    getString("unit"), getString("channel"), systemLabel(getString("state")),
    optString("guest"), optString("reference")
).filter(String::isNotBlank).joinToString(" · ")

@Composable
private fun stayDate(value: String): String {
    val date = runCatching { LocalDate.parse(value) }.getOrNull() ?: return value
    return date.format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM)
        .withLocale(LocalConfiguration.current.locales[0]))
}

@Composable
private fun JSONObject.dates() = stayDate(getString("arrival")) + " – " + stayDate(getString("departure"))

@Composable
private fun lineLabel(value: String): String {
    val date = value.substringBefore(" · ")
    val kind = value.substringAfter(" · ", "")
    if (kind.isEmpty()) return value
    val label = if (kind.startsWith("reversal of ")) {
        systemLabel("Reversal") + " · " + systemLabel(kind.removePrefix("reversal of "))
    } else systemLabel(kind)
    return stayDate(date) + " · " + label
}

@Composable
internal fun StayWorkspace(model: WorkspaceModel, page: Page) {
    PhoneBack(model, Page.Finance)
    val data = model.records ?: return
    if (page is Page.GuestMessages) {
        SectionHeading(data.getString("property"))
        Text(data.getString("guest") + " · " + data.getString("channel"))
        data.optString("replyReason").takeIf { it.isNotBlank() }?.let { PhoneNotice(systemLabel(it), NoticeKind.Blocked) }
        if (data.rows("messages").isEmpty()) Text(stringResource(R.string.ui_no_messages_yet))
        data.rows("messages").forEach { message ->
            Detail(message.getString("author") + " · " + systemLabel(message.getString("delivery")), message.getString("body"))
            Text(message.getString("sentAt"), style = MaterialTheme.typography.bodyMedium)
            HorizontalDivider()
        }
        if (data.optString("stayId").isNotBlank()) PhoneLink(stringResource(R.string.ui_view_reservation)) {
            model.open(Page.Stay(data.getString("stayId")), rememberCurrent = true)
        }
        return
    }
    val admin = data.getBoolean("admin")
    val stays = data.rows("stays")
    val info = stringResource(if (admin) R.string.ui_simulated_amounts else R.string.ui_simulated_amounts_your_share_only)
    if (page is Page.Stays) {
        val focus = LocalFocusManager.current
        var query by remember { mutableStateOf(page.query) }
        val search = {
            focus.clearFocus()
            model.searchStays(page.copy(query = query.trim()))
        }
        OutlinedTextField(query, { query = it }, Modifier.fillMaxWidth(), singleLine = true,
            label = { Text(stringResource(R.string.ui_search_stays)) },
            trailingIcon = { TextButton(onClick = search, modifier = Modifier.heightIn(min = 48.dp)) { Text(stringResource(R.string.ui_search)) } },
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
            keyboardActions = KeyboardActions(onSearch = { search() }))
        Text(info, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (stays.isEmpty()) Text(stringResource(R.string.ui_no_matching_stays_try_a_different_property_or_date))
        data.rows("receipts").forEach { receipt ->
            SectionHeading(stringResource(R.string.ui_received2) + receipt.getString("received"))
            Text(receipt.getString("date") + stringResource(R.string.ui_matching_stays))
            receipt.rows("shares").forEach { share ->
                val stay = stays.first { it.getString("id") == share.getString("stayId") }
                RecordRow(stay.getString("property") + " · " + share.getString("amount"), stay.dates()) {
                    model.open(Page.Stay(stay.getString("id")), rememberCurrent = true)
                }
            }
        }
        if (stays.isNotEmpty()) SectionHeading(stringResource(R.string.ui_reservations))
        stays.forEach { stay ->
            RecordRow(stay.getString("property") + " · " + stay.dates(), stay.caption() + if (stay.getBoolean("pending")) stringResource(R.string.ui_sync_pending) else "") {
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
    if (stay.getBoolean("pending")) PhoneNotice(stringResource(R.string.ui_sync_pending_refresh_before_relying_on_these_dates), NoticeKind.Info)
    Text(info, color = MaterialTheme.colorScheme.onSurfaceVariant)
    val cases = detail.rows("cases")
    if (page is Page.Stay && page.caseId != null) {
        val decision = cases.firstOrNull { it.getString("id") == page.caseId }
        if (decision == null) PhoneNotice(stringResource(R.string.ui_this_decision_is_no_longer_available), NoticeKind.Blocked)
        else CaseDecision(model, decision, admin)
        return
    }
    val stages = detail.rows("stages")
    if (stages.isEmpty()) PhoneNotice(stringResource(R.string.ui_no_matched_earnings_yet_ask_the_admin_to_check_the_booking), NoticeKind.Info)
    stages.forEach { stage ->
        SectionHeading(systemLabel(stage.getString("label")))
        Text(stage.getString("total"), style = MaterialTheme.typography.titleMedium)
        if (stage.has("net")) Detail(stringResource(R.string.ui_after_management_fees), stage.getString("net"))
        if (stage.has("outstanding")) PhoneNotice(stringResource(R.string.ui_unmatched) + stage.getString("outstanding") + stringResource(R.string.ui_check_the_payout_and_receipt), NoticeKind.Blocked)
        stage.rows("lines").forEach { line ->
            Detail(lineLabel(line.getString("label")), line.getString("amount"))
            if (line.has("reference")) Text(line.getString("reference"))
            if (line.has("net")) Text(stringResource(R.string.ui_fee3) + line.getString("fee") + stringResource(R.string.ui_owner_allocation2) + line.getString("net"))
            val case = cases.firstOrNull { it.getString("id") == line.optString("caseId") }
            if (case != null) PhoneLink(stringResource(R.string.ui_case_decision2) + systemLabel(case.getString("state"))) {
                model.open(Page.Stay(stay.getString("id"), case.getString("id")), rememberCurrent = true)
            }
            if (line.has("journalId")) PhoneLink(stringResource(R.string.ui_statement_entry)) {
                model.open(Page.StatementEntry(line.getString("journalId")), rememberCurrent = true)
            }
        }
        HorizontalDivider()
    }
    cases.forEach { case -> CaseDecision(model, case, admin) }
    val threads = detail.optJSONArray("threads")
    if (threads != null) repeat(threads.length()) { index ->
        PhoneLink(stringResource(R.string.ui_guest_conversation2) + (index + 1)) {
            model.open(Page.GuestMessages(threads.getString(index)), rememberCurrent = true)
        }
    } else if (admin) Text(stringResource(R.string.ui_no_verified_conversation_check_the_guest_inbox_on_the_web))
    detail.rows("jobs").forEach { job ->
        RecordRow(job.getString("title"), systemLabel(job.getString("state"))) {
            model.open(Page.JobDetails(job.getString("id")), rememberCurrent = true)
        }
    }
    SectionHeading(stringResource(R.string.ui_stay_history))
    detail.rows("history").forEach { event ->
        Detail(stringResource(R.string.ui_revision) + event.getInt("revision") + " · " + systemLabel(event.getString("kind")), event.dates())
    }
    PhoneLink(stringResource(R.string.ui_refresh)) { model.reload() }
}

@Composable
private fun CaseDecision(model: WorkspaceModel, case: JSONObject, admin: Boolean) {
    SectionHeading(systemLabel(case.getString("category")))
    Text(systemLabel(case.getString("remedy")) + " · " + systemLabel(case.getString("state")))
    if (case.has("approved")) Detail(stringResource(R.string.ui_approved), case.getString("approved"))
    Text(stringResource(R.string.ui_settlement) + systemLabel(case.getString("settlement")))
    case.rows("photos").forEachIndexed { index, photo ->
        val view = if (admin) "records" else "shared"
        val path = listOf(case.getString("id"), view, photo.getString("kind"), photo.getString("id")).joinToString("/")
        StayPhoto(model, path, index + 1)
    }
}

@Composable
private fun StayPhoto(model: WorkspaceModel, path: String, number: Int) {
    var visible by remember(path) { mutableStateOf(false) }
    Button(onClick = { visible = !visible }) { Text(if (visible) stringResource(R.string.ui_hide_photo, number) else stringResource(R.string.ui_view_photo, number)) }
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
        error -> PhoneNotice(stringResource(R.string.ui_photo_unavailable_check_access_and_refresh), NoticeKind.Blocked)
        image == null -> Text(stringResource(R.string.ui_loading_photo))
        else -> Image(checkNotNull(image).asImageBitmap(), stringResource(R.string.ui_case_photo, number), Modifier.fillMaxWidth().heightIn(max = 420.dp))
    }
}
