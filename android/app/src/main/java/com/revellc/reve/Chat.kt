package com.revellc.reve

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import kotlinx.coroutines.delay
import org.json.JSONObject
import java.util.UUID

data class ChatReference(val kind: String, val id: String, val label: String, val jobId: String?) {
    internal fun destination(): Page? = when (kind) {
        "job", "service" -> Page.JobDetails(id)
        "claim" -> jobId?.let { Page.JobDetails(it, id) }
        "spending" -> Page.SpendingDetails(id)
        "income" -> Page.IncomeDetails(id)
        else -> null
    }
}

internal data class Conversation(
    val id: String, val propertyName: String, val jobId: String?, val subject: String, val unreadCount: Int
)

internal data class ChatMessage(
    val id: String, val sequence: Long, val authorId: String, val author: String, val text: String,
    val createdAt: String, val reference: ChatReference?
)

internal data class ChatPage(val messages: List<ChatMessage>, val hasEarlier: Boolean)

@Composable
internal fun ChatAction(model: WorkspaceModel, label: String, scope: String,
                        kind: String? = null, id: String? = null, propertyId: String? = null) {
    TextButton(enabled = !model.busy, onClick = { model.openChat(scope, kind, id, propertyId) }) { Text(label) }
}

@Composable
internal fun ChatInbox(model: WorkspaceModel) {
    RefreshChat(model)
    Heading("Chat")
    if (model.account?.role != "owner") AndroidPushControl(model)
    if (model.conversations == null && model.error != null) {
        TextButton(onClick = model::reload) { Text("Try again") }
    }
    val threads = model.conversations ?: return
    if (threads.isEmpty()) Text("Open a property or job to start a conversation.")
    threads.forEach { thread ->
        val subtitle = if (thread.jobId == null) "Property chat" else "Job chat · ${thread.propertyName}"
        val unread = if (thread.unreadCount > 0) " · ${thread.unreadCount} unread" else ""
        RecordRow(thread.subject, subtitle + unread) { model.open(Page.ChatThread(thread.id), rememberCurrent = true) }
    }
}

@Composable
internal fun ChatThreadScreen(model: WorkspaceModel, target: Page.ChatThread) {
    TextButton(onClick = { model.open(Page.Chat) }) { Text("Back to chat") }
    val thread = model.conversation
    val history = model.chatPage
    if (thread == null || history == null) {
        if (model.error != null) TextButton(onClick = model::reload) { Text("Try again") }
        return
    }
    RefreshChat(model)
    val lifetime = LocalLifecycleOwner.current.lifecycle
    Heading(thread.subject)
    Text(if (thread.jobId == null) "Property chat" else "Job chat · ${thread.propertyName}", color = MaterialTheme.colorScheme.onSurfaceVariant)

    val messages = history.messages
    val list = rememberLazyListState()
    var previousCount by remember { mutableStateOf(0) }
    LaunchedEffect(messages.lastOrNull()?.id) {
        val finalVisible = list.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0
        if (messages.isNotEmpty() && (previousCount == 0 || finalVisible >= previousCount - 1)) {
            list.scrollToItem(messages.lastIndex)
        }
        previousCount = messages.size
    }

    if (history.hasEarlier) {
        TextButton(onClick = model::loadEarlierChat, enabled = !model.busy) { Text("Load earlier messages") }
    }
    if (messages.isEmpty()) {
        Text("Send the first message.", color = MaterialTheme.colorScheme.onSurfaceVariant)
    } else {
        LazyColumn(
            Modifier.fillMaxWidth().heightIn(max = 380.dp),
            state = list, verticalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            items(messages, key = ChatMessage::id) { message ->
                val mine = message.authorId == model.account?.id
                val shape = RoundedCornerShape(12.dp)
                Column(
                    Modifier.fillMaxWidth().border(1.dp, MaterialTheme.colorScheme.outlineVariant, shape)
                        .background(if (mine) MaterialTheme.colorScheme.surfaceVariant else MaterialTheme.colorScheme.surface, shape)
                        .onGloballyPositioned { coordinates ->
                            val bounds = coordinates.boundsInWindow()
                            if (!bounds.isEmpty && lifetime.currentState.isAtLeast(Lifecycle.State.RESUMED)) {
                                model.markChatRead(message.sequence)
                            }
                        }
                        .padding(10.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp)
                ) {
                    Text(message.author, style = MaterialTheme.typography.titleSmall)
                    Text(scheduleDate(message.createdAt), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(message.text)
                    message.reference?.let { ReferenceButton(model, it) }
                }
            }
        }
    }

    var draft by rememberSaveable(target.id) { mutableStateOf("") }
    var attached by rememberSaveable(target.id) { mutableStateOf(target.reference != null) }
    var operationId by rememberSaveable(target.id) { mutableStateOf("") }
    var previousBody by rememberSaveable(target.id) { mutableStateOf("") }
    val reference = target.reference?.takeIf { attached }
    if (reference != null) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            ReferenceButton(model, reference, Modifier.weight(1f))
            TextButton(enabled = !model.busy, onClick = { attached = false }) { Text("Remove reference") }
        }
    }
    OutlinedTextField(
        value = draft, onValueChange = { draft = it.take(4000) }, label = { Text("Message") },
        minLines = 2, enabled = !model.busy, modifier = Modifier.fillMaxWidth()
    )
    Button(enabled = !model.busy && draft.isNotBlank(), onClick = {
        val body = JSONObject().put("text", draft.trim())
        if (reference != null) body.put("reference", JSONObject().put("kind", reference.kind).put("id", reference.id))
        val payload = body.toString()
        if (payload != previousBody) {
            operationId = UUID.randomUUID().toString()
            previousBody = payload
        }
        model.sendChatMessage(body.put("operationId", operationId)) {
            draft = ""
            attached = false
            operationId = ""
            previousBody = ""
        }
    }) { Text("Send message") }
}

@Composable
private fun RefreshChat(model: WorkspaceModel) {
    val lifetime = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(lifetime) {
        lifetime.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            while (true) {
                delay(5000)
                model.refreshChat()
            }
        }
    }
}

@Composable
private fun ReferenceButton(model: WorkspaceModel, reference: ChatReference, modifier: Modifier = Modifier) {
    val destination = reference.destination() ?: return
    TextButton(onClick = { model.open(destination, rememberCurrent = true) }, modifier) { Text(reference.label) }
}
