package com.revellc.reve

import android.net.Uri
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import java.util.UUID

// Explicit links for debug-build verification of normal authenticated record access.
@Composable
internal fun FixtureLink(model: WorkspaceModel, link: Uri?, close: () -> Unit) {
    if (model.account == null || link == null) return
    val segment = link.pathSegments.singleOrNull() ?: return
    val id = runCatching { UUID.fromString(segment).toString() }.getOrNull() ?: return
    if (!id.equals(segment, ignoreCase = true)) return
    when (link.host) {
        "jobs" -> LaunchedEffect(id) {
            model.open(Page.JobDetails(id), rememberCurrent = true)
            close()
        }
        "spending" -> LaunchedEffect(id) {
            model.open(Page.SpendingDetails(id), rememberCurrent = true)
            close()
        }
        "income" -> LaunchedEffect(id) {
            model.open(Page.IncomeDetails(id), rememberCurrent = true)
            close()
        }
        "notifications" -> LaunchedEffect(id) {
            model.open(Page.NotificationTarget(id), rememberCurrent = true)
            close()
        }
        "conversations" -> LaunchedEffect(id) {
            model.open(Page.ChatThread(id), rememberCurrent = true)
            close()
        }
        "media" -> EvidencePreview(model, id, photo = true, close = close)
    }
}
