package com.revellc.reve

import androidx.compose.ui.res.stringResource
import android.content.Context
import android.util.Base64
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import java.text.NumberFormat
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.util.UUID

private const val openingTitle = "Start your working day"
private val workViews = listOf("Available work", "My work")
internal fun offlineStockAction(action: String) = action in setOf("collect", "depart", "deliver", "place")

private data class StockRecord(val actor: String, val path: String, val data: JSONObject) {
    val section = data.getString("section")
    val id = listOf(section, data.getString("subject"), data.getString("title"))
}

// Keep server-provided notes and names verbatim, even when they match a label.
@Composable
private fun JSONObject.stockDescription(key: String): String {
    val parts = rows(key + "Parts")
    if (parts.isEmpty()) return optString(key)
    val locale = LocalConfiguration.current.locales[0]
    return parts.map { part ->
        val raw = part.optString("number")
        val amount = raw.toBigDecimalOrNull()?.let {
            NumberFormat.getNumberInstance(locale).apply {
                minimumFractionDigits = it.scale()
            }.format(it)
        }.orEmpty()
        listOf(systemLabel(part.optString("label")), amount, part.optString("currency"), part.optString("text"))
            .filter { it.isNotEmpty() }.joinToString(" ")
    }.filter { it.isNotEmpty() }.joinToString(" · ")
}

@Composable
private fun stockLabel(value: String): String {
    val split = value.indexOf(" · ")
    return if (split < 0 || value == "Automatic purchase limit · 0 requires approval" || value == "Approved issue · keep together")
        systemLabel(value) else systemLabel(value.take(split)) + value.drop(split)
}

@Composable
private fun JSONObject.choiceName(name: String): String = when {
    optBoolean("systemChoices") -> systemLabel(name)
    getString("key") == "method" -> stockLabel(name)
    getString("key") == "actor" && " · " in name ->
        name.substringBeforeLast(" · ") + " · " + systemLabel(name.substringAfterLast(" · "))
    else -> name
}

@Composable
internal fun StockScreen(model: WorkspaceModel, job: String? = null, opening: Boolean = false) {
    val account = model.account ?: return
    val actors = if (job != null) listOf(account.id) else account.access?.actors
        ?.filter { it.role == "manager" || it.role == "worker" }?.map { it.id } ?: listOf(account.id)
    val scope = rememberCoroutineScope()
    val prefs = LocalContext.current.getSharedPreferences("stock", Context.MODE_PRIVATE)
    val pendingKey = actors.sorted().joinToString()
    val standalone = job == null && !opening
    var pending by remember(pendingKey) { mutableStateOf(if (standalone) prefs.getString(pendingKey, null) else null) }
    var discard by remember { mutableStateOf(false) }
    var reload by remember { mutableIntStateOf(0) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    var notice by remember { mutableStateOf("") }
    var section by rememberSaveable { mutableStateOf(workViews.first()) }
    var rows by remember { mutableStateOf<List<StockRecord>?>(null) }
    LaunchedEffect(actors, job, reload) {
        error = ""
        try {
            val paths = when {
                job != null -> listOf("/stock?job=$job")
                opening -> listOf("/workday")
                else -> listOf("/workday", "/fulfillment", "/stock", "/pocket-money")
            }
            val records = actors.flatMap { actor ->
                paths.flatMap { path ->
                    val list = JSONArray(model.stock(actor, path))
                    List(list.length()) { StockRecord(actor, path, list.getJSONObject(it)) }
                }
            }
            rows = records.groupBy { it.id }.values.map { group -> group.maxBy { it.data.rows("actions").size } }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = e.message ?: "Could not load supplies."
        }
    }
    val needsCash = rows.orEmpty().any { it.section == openingTitle }
    if (opening && !needsCash || job != null && error.isBlank() && rows.isNullOrEmpty()) return
    val view = when {
        needsCash -> openingTitle
        job != null -> "Visit stock"
        else -> section
    }
    fun send(actor: String, path: String, body: JSONObject) {
        busy = true
        notice = ""
        error = ""
        val action = body.getString("action")
        scope.launch {
            try {
                model.stock(actor, path, body)
                if (path == "/fulfillment" && pending != null) {
                    prefs.edit().remove(pendingKey).apply()
                    pending = null
                }
                if (action == "claim") section = "My work"
                notice = "Confirmed by Reve."
                reload++
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (e is IOException && e !is ApiError && offlineStockAction(action)) {
                    val draft = JSONObject().put("actor", actor).put("body", body).toString()
                    prefs.edit().putString(pendingKey, draft).apply()
                    pending = draft
                } else error = e.message ?: "Could not confirm this action."
            } finally {
                busy = false
            }
        }
    }
    if (standalone && !needsCash) {
        Choice(stringResource(R.string.ui_view2), section, (workViews + rows.orEmpty().map { it.section }).distinct(), { it }, true) { section = it }
    } else SectionHeading(systemLabel(view))
    if (standalone || error.isNotEmpty()) {
        TextButton(onClick = { reload++ }, enabled = !busy) { Text(stringResource(R.string.ui_refresh_supplies)) }
    }
    if (error.isNotEmpty()) PhoneNotice(systemLabel(error), NoticeKind.Blocked)
    if (notice.isNotEmpty()) PhoneNotice(systemLabel(notice), NoticeKind.Ready)
    if (busy || rows == null && error.isBlank()) LinearProgressIndicator(Modifier.fillMaxWidth())
    pending?.let { draft ->
        val saved = JSONObject(draft)
        val action = when (saved.getJSONObject("body").getString("action")) {
            "collect" -> "Collect"
            "depart" -> "In transit"
            "deliver" -> "Confirm delivery"
            else -> "Confirm placement"
        }
        PhoneNotice(stringResource(R.string.ui_saved_on_this_device_reconnect_to_confirm).trimEnd() + " " + systemLabel(action) + ".", NoticeKind.Info)
        Button(enabled = !busy, onClick = { send(saved.getString("actor"), "/fulfillment", saved.getJSONObject("body")) }) { Text(stringResource(R.string.ui_retry_sync)) }
        TextButton(enabled = !busy, onClick = {
            if (discard) {
                prefs.edit().remove(pendingKey).apply()
                pending = null
            }
            discard = !discard
        }) { Text(if (discard) stringResource(R.string.ui_confirm_discard) else stringResource(R.string.ui_discard_unsynced_action)) }
    }
    val shown = rows.orEmpty().filter { it.section == view }
    if (rows != null && shown.isEmpty()) Text(if (view == "My work") stringResource(R.string.ui_no_work_claimed_choose_available_work_to_claim_a_quantity) else stringResource(R.string.ui_no_outstanding_work_here))
    shown.forEach { row ->
        key(row.id, row.actor, row.data.getLong("revision")) {
            HorizontalDivider()
            val title = row.data.stockDescription("title")
            Text(title, style = MaterialTheme.typography.titleMedium)
            row.data.stockDescription("detail").takeIf { it.isNotEmpty() }?.let { Text(it) }
            row.data.optString("photo").takeIf { it.isNotEmpty() }?.let { photo ->
                var image by remember { mutableStateOf<android.graphics.Bitmap?>(null) }
                LaunchedEffect(photo) {
                    try { image = model.stockPhoto(row.actor, photo) } catch (_: IOException) { error = "Photo unavailable. Refresh to retry." }
                }
                image?.let { Image(it.asImageBitmap(), title, Modifier.fillMaxWidth().heightIn(max = 320.dp)) }
            }
            StockActions(row.data, !busy && (pending == null || needsCash)) { body -> send(row.actor, row.path, body) }
        }
    }
}

@Composable
private fun StockActions(row: JSONObject, enabled: Boolean, send: (JSONObject) -> Unit) {
    val actions = row.rows("actions")
    var selected by remember { mutableStateOf(actions.find { it.getString("action") == "count" }) }
    val values = remember { mutableStateMapOf<String, String>() }
    var operation by remember { mutableStateOf(UUID.randomUUID().toString()) }
    fun submit(a: JSONObject) {
        val input = JSONObject()
        a.rows("fields").forEach { f ->
            val name = f.getString("key")
            input.put(name, values[name] ?: f.getString("value"))
        }
        send(JSONObject().put("operationId", operation).put("company", row.getString("company"))
            .put("revision", row.getLong("revision")).put("subject", row.getString("subject"))
            .put("action", a.getString("action")).put("values", input))
    }
    val active = selected
    if (active == null) {
        actions.forEach { a ->
            OutlinedButton(enabled = enabled, onClick = {
                if (a.rows("fields").isEmpty()) submit(a) else selected = a
            }) { Text(stockLabel(a.getString("label"))) }
        }
        return
    }
    val fields = active.rows("fields")
    fun value(f: JSONObject) = values[f.getString("key")] ?: f.getString("value")
    fields.forEach { f ->
        val name = f.getString("key")
        key(name) {
            StockInput(f, value(f), enabled) {
                values[name] = it
                operation = UUID.randomUUID().toString()
            }
        }
    }
    Button(enabled = enabled && fields.all { it.optBoolean("optional") || value(it).isNotBlank() },
        onClick = { submit(active) }) { Text(stockLabel(active.getString("label"))) }
    if (active.getString("action") != "count") TextButton(enabled = enabled, onClick = {
        values.clear()
        selected = null
        operation = UUID.randomUUID().toString()
    }) { Text(stringResource(R.string.ui_cancel)) }
}

@Composable
private fun StockInput(f: JSONObject, value: String, enabled: Boolean, change: (String) -> Unit) {
    val label = when {
        f.has("labelParts") -> f.stockDescription("label")
        "-" in f.getString("key") -> f.getString("label")
        else -> stockLabel(f.getString("label"))
    }
    val choices = f.rows("choices")
    when (f.getString("type")) {
        "select" -> {
            val prompt = systemLabel("Choose")
            val names = choices.associate { it.getString("id") to f.choiceName(it.getString("name")) }
            Choice(label, value, names.keys.toList(), { id -> names[id] ?: prompt }, select = change)
        }
        "multi" -> {
            Text(label)
            val ids = value.split(",").filter { it.isNotBlank() }
            choices.forEach { c ->
                val id = c.getString("id")
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(id in ids, enabled = enabled, onCheckedChange = { checked ->
                        change((if (checked) ids + id else ids - id).joinToString(","))
                    })
                    Text(c.getString("name"))
                }
            }
        }
        "number" -> {
            Text(label)
            val n = value.toIntOrNull() ?: 0
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedButton(onClick = { change((n - 1).toString()) }, enabled = enabled && n > 0) { Text("−") }
                OutlinedTextField(value, change, Modifier.weight(1f), singleLine = true,
                    keyboardOptions = androidx.compose.foundation.text.KeyboardOptions(keyboardType = KeyboardType.Number))
                OutlinedButton(onClick = { change((n + 1).toString()) }, enabled = enabled && n < f.getInt("max")) { Text("+") }
            }
        }
        "photo" -> {
            val scope = rememberCoroutineScope()
            Text(if (value.isEmpty()) label else stringResource(R.string.ui_attached, label))
            LiveCapture("photo", label, enabled) { file ->
                scope.launch {
                    change(withContext(Dispatchers.IO) {
                        try { Base64.encodeToString(file.readBytes(), Base64.NO_WRAP) } finally { file.delete() }
                    })
                }
            }
        }
        else -> Field(label, value, change, enabled = enabled)
    }
}
