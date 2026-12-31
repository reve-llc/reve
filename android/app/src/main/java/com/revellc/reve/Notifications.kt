package com.revellc.reve

import androidx.compose.ui.res.stringResource
import android.Manifest
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import androidx.compose.ui.platform.LocalContext
import org.json.JSONArray
import org.json.JSONObject

internal data class WorkspaceNotification(
    val id: String, val kind: String, val propertyName: String, val recordId: String,
    val title: String, val createdAt: String, val read: Boolean, val conversationId: String?
)

internal enum class ServiceAlerts(val key: String, val title: String) {
    None("none", "No services"),
    All("all", "All services"),
    Selected("selected", "Selected service types")
}

internal data class NotificationPreferences(
    val incomeEnabled: Boolean, val serviceMode: ServiceAlerts,
    val serviceTypes: List<String>, val availableServiceTypes: List<String>
)

@Composable
internal fun NotificationInbox(model: WorkspaceModel) {
    AndroidPushControl(model)
    if (!model.busy && model.error == null && model.notifications.isEmpty()) Text(stringResource(R.string.ui_no_notifications_yet))
    model.notifications.forEach { item ->
        val unread = if (item.read) "" else " · ${stringResource(R.string.ui_unread)}"
        RecordRow(systemLabel(item.title), "${item.propertyName} · ${scheduleDate(item.createdAt)}$unread") {
            model.open(Page.NotificationTarget(item.id), rememberCurrent = true)
        }
    }
}

@Composable
internal fun AndroidPushControl(model: WorkspaceModel) {
    val context = LocalContext.current
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted) model.enablePush() else model.pushPermissionDenied()
    }
    if (model.pushAvailable) {
        TextButton(enabled = !model.busy, onClick = {
            if (model.pushEnabled) {
                model.disablePush()
            } else if (Build.VERSION.SDK_INT >= 33 && !PushNotifications.allowed(context)) {
                permission.launch(Manifest.permission.POST_NOTIFICATIONS)
            } else {
                model.enablePush()
            }
        }) { Text(if (model.pushEnabled) stringResource(R.string.ui_turn_off_android_push) else stringResource(R.string.ui_enable_android_push)) }
    } else {
        Text(stringResource(R.string.ui_android_push_is_unavailable_in_this_build))
    }

}

@Composable
internal fun NotificationPreferenceScreen(model: WorkspaceModel) {
    TextButton(onClick = model::back) { Text(stringResource(R.string.ui_back_to_property)) }
    val property = model.property ?: return
    val preferences = model.notificationPreferences ?: return
    SectionHeading(property.name)
    var income by remember(preferences) { mutableStateOf(preferences.incomeEnabled) }
    var mode by remember(preferences) { mutableStateOf(preferences.serviceMode) }
    var selected by remember(preferences) { mutableStateOf(preferences.serviceTypes.toSet()) }
    AlertChoice(systemLabel("Income received"), income, enabled = !model.busy) { income = it }
    Choice(stringResource(R.string.ui_completed_services), mode, ServiceAlerts.entries.toList(), ServiceAlerts::title, true) { mode = it }
    if (mode == ServiceAlerts.Selected) {
        SectionHeading(stringResource(R.string.ui_service_types))
        preferences.availableServiceTypes.forEach { service ->
            AlertChoice(systemLabel(serviceName(service)), service in selected, enabled = !model.busy) {
                selected = if (it) selected + service else selected - service
            }
        }
    }
    Button(enabled = !model.busy && (mode != ServiceAlerts.Selected || selected.isNotEmpty()), onClick = {
        val services = if (mode == ServiceAlerts.Selected) selected.sorted() else emptyList()
        model.saveNotificationPreferences(JSONObject().put("incomeEnabled", income)
            .put("serviceMode", mode.key).put("serviceTypes", JSONArray(services)))
    }) { Text(stringResource(R.string.ui_save_preferences)) }
}

@Composable
private fun AlertChoice(label: String, checked: Boolean, enabled: Boolean, onChange: (Boolean) -> Unit) {
    Row(
        Modifier.fillMaxWidth().toggleable(checked, enabled = enabled, role = Role.Checkbox, onValueChange = onChange)
            .padding(horizontal = 4.dp, vertical = 14.dp),
        verticalAlignment = Alignment.CenterVertically
    ) {
        Checkbox(checked = checked, onCheckedChange = null, enabled = enabled)
        Text(label, Modifier.padding(start = 12.dp))
    }
}
