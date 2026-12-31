package com.revellc.reve

import androidx.compose.ui.res.stringResource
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
    SectionHeading(stringResource(R.string.ui_visit))
    VisitEvent.entries.forEach { event ->
        val saved = visit?.optString(event.kind)?.takeIf(String::isNotBlank)
        val pending = model.pendingWork.firstOrNull { it.kind == event.kind && it.visitAt != null }
        val at = saved ?: pending?.visitAt
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(systemLabel(event.title), style = MaterialTheme.typography.titleSmall)
            if (at != null) {
                Text(scheduleDate(at))
                if (worker) {
                    Text(when {
                        saved != null -> stringResource(R.string.ui_synced)
                        pending?.error != null -> stringResource(R.string.ui_sync_failed)
                        else -> stringResource(R.string.ui_pending_sync2)
                    })
                }
            } else if (worker) {
                OutlinedButton(enabled = !model.busy, onClick = { model.recordVisit(event) }) { Text(systemLabel(event.action)) }
            } else {
                Text(stringResource(R.string.ui_not_recorded))
            }
        }
    }
}
