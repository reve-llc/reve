package com.revellc.reve

import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PersistableBundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import androidx.lifecycle.viewmodel.compose.viewModel
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

private val Forest = Color(0xFF113B36)
private val Surface = Color(0xFFF4F7F4)
private val Muted = Color(0xFF4E655D)
private val Palette = lightColorScheme(
    primary = Forest,
    onPrimary = Color.White,
    surface = Color.White,
    onSurface = Forest,
    onSurfaceVariant = Muted,
    surfaceVariant = Surface,
    primaryContainer = Color(0xFFDCEBE2),
    onPrimaryContainer = Forest,
    outline = Color(0xFF859A90),
    outlineVariant = Color(0xFFD7E3DA),
    error = Color(0xFF922E26)
)

class MainActivity : ComponentActivity() {
    private var fixtureLink by mutableStateOf<Uri?>(null)
    private var notificationLink by mutableStateOf<String?>(null)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        fixtureLink = fixtureLink(intent)
        notificationLink = notificationLink(intent)
        enableEdgeToEdge()
        setContent {
            MaterialTheme(colorScheme = Palette) {
                val model = viewModel<WorkspaceModel>()
                WorkspaceApp(model)
                LaunchedEffect(notificationLink) {
                    val id = notificationLink ?: return@LaunchedEffect
                    model.openPushNotification(id)
                    notificationLink = null
                }
                if (BuildConfig.DEBUG) FixtureLink(model, fixtureLink) { fixtureLink = null }
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        fixtureLink = fixtureLink(intent)
        notificationLink = notificationLink(intent)
    }

    private fun notificationLink(intent: Intent): String? = intent.data?.takeIf {
        intent.action == PushNotifications.OPEN && it.scheme == "reve-notification"
    }?.schemeSpecificPart?.takeIf(notificationID::matches)

    private fun fixtureLink(intent: Intent): Uri? =
        intent.data?.takeIf { BuildConfig.DEBUG && intent.action == Intent.ACTION_VIEW && it.scheme == "reve-fixture" }
}

@Composable
private fun WorkspaceApp(model: WorkspaceModel) {
    BackHandler(enabled = model.canGoBack()) { model.back() }
    val account = model.account
    Scaffold(
        topBar = {
            Row(
                Modifier.fillMaxWidth().background(Surface).statusBarsPadding().padding(horizontal = 20.dp, vertical = 8.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text("Reve", style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold)
                if (account != null) {
                    TextButton(onClick = model::signOut, enabled = !model.switchingRole) { Text("Sign out") }
                }
            }
        }
    ) { padding ->
        Box(Modifier.fillMaxSize().padding(padding).imePadding(), contentAlignment = Alignment.TopCenter) {
            Column(Modifier.widthIn(max = 680.dp).fillMaxWidth().verticalScroll(rememberScrollState())
                .padding(start = 20.dp, end = 20.dp, top = 12.dp, bottom = 24.dp),
                verticalArrangement = Arrangement.spacedBy(14.dp)
            ) {
                if (account != null) {
                    Text(account.name, style = MaterialTheme.typography.bodyMedium, color = Muted)
                    if (account.roles.size > 1) {
                        WorkspacePicker(account, model)
                    } else {
                        Text(account.workspaceName, style = MaterialTheme.typography.titleMedium)
                    }
                    if (!model.switchingRole) WorkspaceNavigation(account, model)
                }
                model.error?.let {
                    Text(it, Modifier.semantics { liveRegion = LiveRegionMode.Polite }, color = MaterialTheme.colorScheme.error)
                }
                model.status?.let {
                    Text(it, Modifier.semantics { liveRegion = LiveRegionMode.Polite })
                }
                if (model.busy) Text("Loading…", color = Muted)
                if (account == null) {
                    key(model.page) {
                        AuthForm(model, accepting = model.page == Page.AcceptInvitation)
                    }
                } else if (model.switchingRole) {
                    Text("Switching workspace…", Modifier.semantics { liveRegion = LiveRegionMode.Polite })
                } else {
                    key(account.id, model.page) { WorkspacePage(model) }
                }
            }
        }
    }
}

@Composable
private fun WorkspacePicker(account: Account, model: WorkspaceModel) {
    var expanded by remember(account.id) { mutableStateOf(false) }
    Box {
        OutlinedButton(onClick = { expanded = true }, enabled = !model.busy && !model.switchingRole) {
            Text("Switch workspace · ${account.workspaceName}")
        }
        DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
            for (role in account.roles.filter { it != account.role }) {
                DropdownMenuItem(
                    text = { Text(workspaceName(role)) },
                    onClick = {
                        expanded = false
                        model.switchRole(role)
                    },
                )
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun WorkspaceNavigation(account: Account, model: WorkspaceModel) {
    val tabs = buildList {
        if (account.role != "worker") add(Page.Properties to "Properties")
        add(Page.Jobs to "Jobs")
        add(Page.Chat to "Chat")
        if (account.role != "worker") add(Page.Spending to "Spending")
        if (account.role == "owner") add(Page.Notifications to "Notifications")
        if (account.role == "manager") add(Page.Invitations to "Invitations")
    }
    FlowRow(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        tabs.forEach { (destination, text) ->
            val current = when (model.page) {
                is Page.PropertyDetails, is Page.IncomeDetails, is Page.NewIncomeReceipt, is Page.NotificationPreferences -> Page.Properties
                is Page.NotificationTarget -> if (account.role == "owner") Page.Notifications else Page.Chat
                is Page.ChatThread -> Page.Chat
                is Page.SpendingDetails, is Page.NewSpendingRequest, is Page.ApprovalRules -> Page.Spending
                is Page.JobDetails, is Page.ScheduleJob, is Page.PropertyChecklist, Page.ChecklistTemplates -> Page.Jobs
                else -> model.page
            }
            if (current == destination) {
                OutlinedButton(onClick = { model.open(destination) }) { Text(text) }
            } else {
                TextButton(onClick = { model.open(destination) }) { Text(text) }
            }
        }
    }
    HorizontalDivider()
}

@Composable
internal fun Heading(text: String) {
    Text(text, Modifier.semantics { heading() }, style = MaterialTheme.typography.headlineMedium)
}

@Composable
private fun AuthForm(model: WorkspaceModel, accepting: Boolean) {
    var email by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var code by remember { mutableStateOf("") }
    var name by remember { mutableStateOf("") }

    Heading(if (accepting) "Accept invitation" else "Sign in to Reve")
    if (accepting) {
        Text("Enter the code you received. If you already use Reve, enter your current password.")
        Field("Invitation code", code, { code = it })
        Field("Name (new accounts)", name, { name = it })
    } else {
        Field("Email address", email, { email = it }, KeyboardType.Email)
    }
    Field("Password", password, { password = it }, KeyboardType.Password)
    Button(enabled = !model.busy && password.isNotEmpty() && (if (accepting) code.isNotBlank() else email.isNotBlank()),
        onClick = {
            if (accepting) model.acceptInvitation(code, name, password)
            else model.signIn(email, password)
        }) { Text(if (accepting) "Accept invitation" else "Sign in") }
    TextButton(onClick = { model.open(if (accepting) Page.SignInPage else Page.AcceptInvitation) }) {
        Text(if (accepting) "Back to sign in" else "Accept an invitation")
    }
}

@Composable
internal fun Field(
    label: String, value: String, change: (String) -> Unit, keyboard: KeyboardType = KeyboardType.Text, enabled: Boolean = true
) {
    OutlinedTextField(
        value = value, onValueChange = change,
        label = { Text(label) },
        enabled = enabled,
        modifier = Modifier.fillMaxWidth(),
        keyboardOptions = KeyboardOptions(keyboardType = keyboard),
        visualTransformation = if (keyboard == KeyboardType.Password) PasswordVisualTransformation() else VisualTransformation.None,
        singleLine = true
    )
}

@Composable
private fun WorkspacePage(model: WorkspaceModel) {
    when (model.page) {
        Page.Properties -> {
            Heading("Properties")
            if (model.properties.isEmpty() && !model.busy && model.error == null) Text("Your assigned properties will appear here.")
            model.properties.forEach { property ->
                RecordRow(property.name) { model.open(Page.PropertyDetails(property.id), rememberCurrent = true) }
            }
        }
        Page.Jobs -> {
            Heading("Jobs")
            if (model.account?.role == "manager") {
                TextButton(onClick = { model.open(Page.ChecklistTemplates, rememberCurrent = true) }) { Text("Checklist templates") }
            }
            JobRows(model)
        }
        is Page.PropertyDetails -> {
            TextButton(onClick = model::back) { Text(if (model.account?.role == "worker") "Jobs" else "Back") }
            model.property?.let {
                Heading(it.name)
                if (model.account?.role != "worker") ChatAction(model, "Property chat", "property", propertyId = it.id)
                if (model.account?.role == "owner") {
                    TextButton(onClick = { model.open(Page.NotificationPreferences(it.id), rememberCurrent = true) }) {
                        Text("Notification preferences")
                    }
                }
                if (model.account?.role == "manager") {
                    TextButton(onClick = { model.open(Page.NewIncomeReceipt(it.id), rememberCurrent = true) }) {
                        Text("Record received income")
                    }
                    TextButton(onClick = { model.open(Page.ScheduleJob(it.id), rememberCurrent = true) }) { Text("Schedule a job") }
                    TextButton(onClick = { model.open(Page.PropertyChecklist(it.id), rememberCurrent = true) }) {
                        Text("Property checklist instructions")
                    }
                }
                Detail("Access instructions", it.accessInstructions)
                if (model.account?.role != "worker") PropertyActivityScreen(model)
                Text("Jobs", Modifier.semantics { heading() }, style = MaterialTheme.typography.titleLarge)
                JobRows(model, showProperty = false)
            }
        }
        is Page.JobDetails -> {
            TextButton(onClick = model::back) { Text("Back") }
            model.job?.let { job ->
                Heading(job.title)
                if (!model.usingDownloads) {
                    val kind = if ((model.work?.optString("state") ?: job.workState) == "completed") "service" else "job"
                    if (model.account?.role != "owner") ChatAction(model, "Job chat", "job", kind, job.id)
                    if (model.account?.role != "worker") {
                        val label = if (model.account?.role == "manager") "Discuss with owner" else "Discuss job"
                        ChatAction(model, label, "property", kind, job.id)
                    }
                }
                RecordRow("Property", job.propertyName) { model.open(Page.PropertyDetails(job.propertyId), rememberCurrent = true) }
                Detail("Assigned worker", job.workerName)
                Detail("Access instructions", job.accessInstructions)
                JobPlanDetails(job)
                JobOfflineControls(model, job)
                JobVisitScreen(model)
                job.sourceClaimJobId?.let { source ->
                    TextButton(onClick = { model.open(Page.JobDetails(source), rememberCurrent = true) }) { Text("View source claim") }
                }
                listOf("Linked cleaning jobs" to job.linkedCleaningJobs, "Linked check-in jobs" to job.linkedCheckinJobs)
                    .forEach { (heading, jobs) ->
                        if (jobs.isNotEmpty()) SectionHeading(heading)
                        jobs.forEach { linked ->
                            TextButton(onClick = { model.open(Page.JobDetails(linked.id), rememberCurrent = true) }) {
                                Text(linked.title)
                            }
                        }
                    }
                JobSuppliesScreen(model, job)
                JobWorkScreen(model, job)
            }
        }
        Page.Chat -> ChatInbox(model)
        is Page.ChatThread -> ChatThreadScreen(model, model.page as Page.ChatThread)
        Page.Spending -> SpendingListScreen(model)
        Page.Notifications -> NotificationInbox(model)
        is Page.NotificationPreferences -> NotificationPreferenceScreen(model)
        is Page.NotificationTarget -> {
            TextButton(onClick = { model.open(if (model.account?.role == "owner") Page.Notifications else Page.Chat) }) {
                Text(if (model.account?.role == "owner") "Back to notifications" else "Back to chat")
            }
            if (model.error != null) TextButton(onClick = model::reload) { Text("Try again") }
        }
        is Page.SpendingDetails -> SpendingDetailsScreen(model)
        is Page.NewIncomeReceipt -> NewIncomeReceiptScreen(model)
        is Page.IncomeDetails -> IncomeDetailsScreen(model)
        is Page.NewSpendingRequest -> NewSpendingScreen(model, model.page as Page.NewSpendingRequest)
        is Page.ApprovalRules -> ApprovalRulesScreen(model)
        Page.ChecklistTemplates -> ChecklistTemplatesScreen(model)
        is Page.PropertyChecklist -> PropertyChecklistScreen(model)
        is Page.ScheduleJob -> ScheduleJobScreen(model)
        Page.Invitations -> {
            Heading("Invitations")
            if (model.properties.isNotEmpty()) InviteForm(model, model.properties)
            else if (!model.busy && model.error == null) Text("You need an assigned property before you can create an invitation.")
        }
        else -> Unit
    }
    if (model.error != null && model.page != Page.Invitations && !model.busy) {
        OutlinedButton(onClick = model::reload) { Text("Try again") }
    }
}

@Composable
private fun JobRows(model: WorkspaceModel, showProperty: Boolean = true) {
    val showDownloads = showProperty && model.downloadedJobs.isNotEmpty()
    val downloadedIds = if (showDownloads) model.downloadedJobs.map { it.id }.toSet() else emptySet()
    val onlineJobs = model.jobs.filterNot { it.id in downloadedIds }
    if (model.usingDownloads && model.downloadedJobs.isEmpty()) Text("No jobs downloaded. Connect to load your assignments.")
    else if (onlineJobs.isEmpty() && !showDownloads && !model.busy && model.error == null) Text("No assigned jobs yet.")

    fun subtitle(job: Job): String {
        val recordContext = if (showProperty) job.propertyName else job.workerName
        val time = job.schedule?.let { it.scheduledAt ?: it.dueAt }
        val claims = when (job.openClaims) {
            0 -> null
            1 -> "1 open claim"
            else -> "${job.openClaims} open claims"
        }
        val gate = job.entryGate?.let { if (it.state == "blocked") "Entry blocked" else "Entry released" }
        return listOfNotNull(recordContext, time?.let(::scheduleDate), job.workState?.let(::workStatus), gate, claims).joinToString(" · ")
    }

    if (showDownloads) {
        SectionHeading("Downloaded jobs")
        model.downloadedJobs.forEach { job ->
            val latest = model.jobs.firstOrNull { it.id == job.id } ?: job
            RecordRow(latest.title, subtitle(latest)) { model.open(Page.JobDetails(job.id), rememberCurrent = true) }
        }
    }
    if (showDownloads && onlineJobs.isNotEmpty()) SectionHeading("Other assignments")
    onlineJobs.forEach { job ->
        RecordRow(job.title, subtitle(job)) { model.open(Page.JobDetails(job.id), rememberCurrent = true) }
    }

}

@Composable
internal fun RecordRow(title: String, subtitle: String? = null, open: () -> Unit) {
    Column(Modifier.fillMaxWidth().clickable(onClick = open).heightIn(min = 48.dp).padding(vertical = 8.dp),
        verticalArrangement = Arrangement.Center
    ) {
        Text(title, style = MaterialTheme.typography.titleMedium)
        subtitle?.let { Text(it, style = MaterialTheme.typography.bodyMedium, color = Muted) }
    }
    HorizontalDivider()
}

@Composable
internal fun Detail(label: String, value: String) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(label, style = MaterialTheme.typography.titleMedium)
        Text(value)
    }
}

@Composable
private fun InviteForm(model: WorkspaceModel, properties: List<Property>) {
    var address by remember { mutableStateOf("") }
    var role by remember { mutableStateOf("Worker") }
    var property by remember(properties) { mutableStateOf(properties.first()) }

    Field("Email address", address, { address = it }, KeyboardType.Email)
    Choice("Workspace", role, listOf("Worker", "Owner"), { it }, { role = it })
    Choice("Property", property, properties, Property::name, { property = it })
    Button(enabled = address.isNotBlank() && !model.busy,
        onClick = { model.invite(address, role.lowercase(), property) }) { Text("Create invitation") }
    model.invitation?.let { result -> InvitationResult(result) }
}

@Composable
internal fun <T> Choice(label: String, selected: T, values: List<T>, name: (T) -> String, select: (T) -> Unit) {
    var expanded by remember { mutableStateOf(false) }
    Box {
        OutlinedButton(onClick = { expanded = true }) { Text("$label: " + name(selected)) }
        DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
            values.forEach { value ->
                DropdownMenuItem(text = { Text(name(value)) }, onClick = { select(value); expanded = false })
            }
        }
    }
}

@Composable
private fun InvitationResult(invitation: Invitation) {
    val context = LocalContext.current
    var copied by remember(invitation.token) { mutableStateOf(false) }
    val expires = remember(invitation.expiresAt) {
        DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.SHORT)
            .withZone(ZoneId.systemDefault()).format(Instant.parse(invitation.expiresAt))
    }
    Card(colors = CardDefaults.cardColors(containerColor = Surface)) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("Invitation created", style = MaterialTheme.typography.titleLarge)
            Text("Share this code privately with the invited person. It can be used once and expires $expires.")
            OutlinedTextField(invitation.token, onValueChange = {}, readOnly = true,
                modifier = Modifier.fillMaxWidth(), label = { Text("Invitation code") })
            OutlinedButton(onClick = {
                val clip = ClipData.newPlainText("Invitation code", invitation.token)
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    clip.description.extras = PersistableBundle().apply {
                        putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true)
                    }
                }
                context.getSystemService(ClipboardManager::class.java).setPrimaryClip(clip)
                copied = true
            }) { Text("Copy code") }
            if (copied) Text("Invitation code copied.", Modifier.semantics { liveRegion = LiveRegionMode.Polite })
        }
    }
}
