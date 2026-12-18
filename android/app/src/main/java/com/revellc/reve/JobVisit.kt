package com.revellc.reve

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.unit.dp

internal enum class VisitEvent(val kind: String, val title: String, val action: String) {
    Arrival("arrival", "Arrival", "Record arrival"),
    Departure("departure", "Departure", "Record departure")
}

@Composable
internal fun JobVisitScreen(model: WorkspaceModel) {
    val work = model.work ?: return
    val worker = model.account?.role == "worker"
    val visit = work.optJSONObject("visit")

    HorizontalDivider()
    SectionHeading("Visit")
    VisitEvent.entries.forEach { event ->
        val saved = visit?.optString(event.kind)?.takeIf(String::isNotBlank)
        val pending = model.pendingWork.firstOrNull { it.kind == event.kind && it.visitAt != null }
        val at = saved ?: pending?.visitAt
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(event.title, style = MaterialTheme.typography.titleSmall)
            if (at != null) {
                Text(scheduleDate(at))
                if (worker) {
                    Text(when {
                        saved != null -> "Synced"
                        pending?.error != null -> "Sync failed"
                        else -> "Pending sync"
                    })
                }
            } else if (worker) {
                OutlinedButton(enabled = !model.busy, onClick = { model.recordVisit(event) }) { Text(event.action) }
            } else {
                Text("Not recorded")
            }
        }
    }
}
