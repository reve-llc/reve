package com.revellc.reve

import androidx.compose.ui.res.stringResource
import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Intent
import android.graphics.Color
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PersistableBundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.ui.Alignment
import androidx.compose.ui.semantics.Role
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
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
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import androidx.lifecycle.viewmodel.compose.viewModel
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

class MainActivity : ComponentActivity() {
    private var fixtureLink by mutableStateOf<Uri?>(null)
    private var notificationLink by mutableStateOf<String?>(null)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        fixtureLink = fixtureLink(intent)
        notificationLink = notificationLink(intent)
        val preferences = getSharedPreferences("appearance", MODE_PRIVATE)
        val statusBar = SystemBarStyle.dark(Color.TRANSPARENT)
        enableEdgeToEdge(statusBarStyle = statusBar)
        setContent {
            AppLanguage {
                val systemDark = isSystemInDarkTheme()
                var darkOverride by remember {
                    mutableStateOf(if (preferences.contains("dark")) preferences.getBoolean("dark", false) else null)
                }
                val darkAppearance = darkOverride ?: systemDark
                LaunchedEffect(darkAppearance) {
                    val navigationBar = if (darkAppearance) SystemBarStyle.dark(Color.TRANSPARENT)
                    else SystemBarStyle.light(Color.TRANSPARENT, Color.TRANSPARENT)
                    enableEdgeToEdge(statusBarStyle = statusBar, navigationBarStyle = navigationBar)
                }
                val density = LocalDensity.current.density
                val smallestWidth = LocalConfiguration.current.smallestScreenWidthDp
                val tablet = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                    windowManager.maximumWindowMetrics.bounds.let { minOf(it.width(), it.height()) / density >= 600 }
                } else smallestWidth >= 600
                RevePhoneTheme(darkAppearance) {
                    if (tablet) {
                        PhoneOnlyScreen()
                    } else {
                        val model = viewModel<WorkspaceModel>()
                        WorkspaceApp(model, darkAppearance) { dark ->
                            darkOverride = dark
                            preferences.edit().putBoolean("dark", dark).apply()
                        }
                        LaunchedEffect(notificationLink) {
                            val id = notificationLink ?: return@LaunchedEffect
                            model.openPushNotification(id)
                            notificationLink = null
                        }
                        if (BuildConfig.DEBUG) FixtureLink(model, fixtureLink) { fixtureLink = null }
                    }
                }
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
internal fun AuthForm(model: WorkspaceModel, accepting: Boolean) {
    var email by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var code by remember { mutableStateOf("") }
    var name by remember { mutableStateOf("") }

    LanguagePicker()
    var emailInvite by remember { mutableStateOf(false) }
    if (accepting && !emailInvite) {
        JoinByCode(model)
        TextButton(enabled = !model.busy, onClick = { emailInvite = true }) { Text(stringResource(R.string.ui_use_an_email_invitation)) }
        TextButton(enabled = !model.busy, onClick = { model.open(Page.SignInPage) }) { Text(stringResource(R.string.ui_back_to_sign_in)) }
        return
    }
    if (accepting) {
        Text(stringResource(R.string.ui_enter_the_code_you_received_if_you_already_use_reve_enter_your_cu))
        Field(stringResource(R.string.ui_invitation_code), code, { code = it })
        Field(stringResource(R.string.ui_name_new_accounts), name, { name = it })
    } else {
        Field(stringResource(R.string.ui_email_address), email, { email = it }, KeyboardType.Email)
    }
    Field(stringResource(R.string.ui_password), password, { password = it }, KeyboardType.Password)
    Button(enabled = !model.busy && password.isNotEmpty() && (if (accepting) code.isNotBlank() else email.isNotBlank()),
        onClick = {
            if (accepting) model.acceptInvitation(code, name, password)
            else model.signIn(email, password)
        }) { Text(if (accepting) stringResource(R.string.ui_accept_invitation) else stringResource(R.string.ui_sign_in)) }
    TextButton(enabled = !model.busy, onClick = { model.open(if (accepting) Page.SignInPage else Page.AcceptInvitation) }) {
        Text(if (accepting) stringResource(R.string.ui_back_to_sign_in) else stringResource(R.string.ui_accept_an_invitation))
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
internal fun WorkspacePage(
    model: WorkspaceModel, darkAppearance: Boolean, setDarkAppearance: (Boolean) -> Unit
) {
    when (val page = model.page) {
        Page.Properties -> PropertyListScreen(model)
        Page.ScheduleProperty -> PropertyListScreen(model, scheduling = true)
        Page.Jobs -> JobsPage(model)
        is Page.PropertyDetails -> PhonePropertyDetails(model)
        is Page.PropertyJobs -> {
            val property = model.property
            if (property != null) JobsPage(model, property.name)
            else PhoneBack(model, Page.Properties)
        }
        is Page.PropertyActivity -> {
            PhoneBack(model, Page.Properties)
            model.property?.let {
                Text(it.name, color = MaterialTheme.colorScheme.onSurfaceVariant)
                PropertyActivityScreen(model)
            }
        }
        is Page.JobDetails -> FocusedJobScreen(model, page)
        is Page.GuestHandover -> GuestHandoverScreen(model)
        Page.More -> AllSections(model)
        Page.Settings -> SettingsScreen(model, darkAppearance, setDarkAppearance)
        Page.Chat -> if (model.account?.role == "inspector") InspectionScreen(model) else ChatInbox(model)
        Page.Inspections, Page.Findings -> InspectionScreen(model)
        Page.Finance, Page.Statement -> FinanceScreen(model)
        is Page.StatementEntry -> {
            PhoneBack(model, Page.Finance)
            FinanceScreen(model, page.id)
        }
        is Page.Stays, is Page.Stay, is Page.GuestMessages -> StayWorkspace(model, page)
        Page.Supplies -> StockScreen(model)
        Page.Claims -> {
            val jobs = (model.jobs + model.downloadedJobs).distinctBy { it.id }
            if (jobs.isEmpty() && !model.busy) Text(stringResource(R.string.ui_no_assigned_jobs))
            jobs.forEach { job ->
                RecordRow(job.title, job.propertyName + stringResource(R.string.ui_supplies_and_claims)) {
                    model.open(Page.JobDetails(job.id, section = JobSection.Supplies), rememberCurrent = true)
                }
            }
        }
        is Page.ChatThread -> ChatThreadScreen(model, page)
        Page.Spending -> {
            if (model.account?.role != "owner") PhoneBack(model, Page.More)
            SpendingListScreen(model)
        }
        Page.Notifications -> {
            PhoneBack(model, Page.More)
            NotificationInbox(model)
        }
        is Page.NotificationPreferences -> NotificationPreferenceScreen(model)
        is Page.NotificationTarget -> {
            TextButton(onClick = { model.open(if (model.account?.role == "owner") Page.Notifications else Page.Chat) }) {
                Text(if (model.account?.role == "owner") stringResource(R.string.ui_back_to_notifications) else stringResource(R.string.ui_back_to_chat))
            }
            if (model.error != null) TextButton(onClick = model::reload) { Text(stringResource(R.string.ui_try_again)) }
        }
        is Page.SpendingDetails -> SpendingDetailsScreen(model)
        is Page.NewIncomeReceipt -> NewIncomeReceiptScreen(model)
        is Page.IncomeDetails -> IncomeDetailsScreen(model)
        is Page.NewSpendingRequest -> NewSpendingScreen(model, page)
        is Page.ApprovalRules -> ApprovalRulesScreen(model)
        Page.JobProfiles -> JobProfilesScreen(model)
        is Page.Automation -> PropertyAutomationScreen(model)
        Page.ChecklistTemplates -> ChecklistTemplatesScreen(model)
        is Page.PropertyChecklist -> PropertyChecklistScreen(model)
        is Page.ScheduleJob -> ScheduleJobScreen(model)
        Page.Invitations -> {
            PhoneBack(model, Page.More)
            if (model.properties.isNotEmpty()) InviteForm(model, model.properties)
            else if (!model.busy && model.error == null) Text(stringResource(R.string.ui_you_need_an_assigned_property_before_you_can_create_an_invitation))
        }
        else -> Unit
    }
    if (model.error != null && !model.busy && (model.page != Page.Invitations || model.properties.isEmpty())) {
        OutlinedButton(onClick = model::reload) { Text(stringResource(R.string.ui_try_again)) }
    }
}

@Composable
internal fun RecordRow(title: String, subtitle: String? = null, open: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().clickable(role = Role.Button, onClick = open)
            .heightIn(min = 64.dp).padding(vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        verticalAlignment = Alignment.CenterVertically
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(title, style = MaterialTheme.typography.titleMedium)
            subtitle?.let {
                Text(it, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        PhoneIcon(R.drawable.workspace_next, 16, MaterialTheme.colorScheme.onSurfaceVariant)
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
    model.invitation?.let { result ->
        InvitationResult(result, properties)
        Button(onClick = model::closeInvitation) { Text(stringResource(R.string.ui_done)) }
        return
    }
    var method by remember { mutableStateOf("QR code or link") }
    val byCode = method == "QR code or link"
    var recipient by remember(method) { mutableStateOf("") }
    var role by remember { mutableStateOf("Worker") }
    var property by remember(properties) { mutableStateOf(properties.first()) }

    Choice(stringResource(R.string.ui_invite_by), method, listOf("QR code or link", "Email"), { it }, true, { method = it })
    if (byCode) {
        Text(stringResource(R.string.ui_create_an_account_for_one_person_they_can_sign_in_without_an_emai))
        Field(stringResource(R.string.ui_name), recipient, { recipient = it })
    } else Field(stringResource(R.string.ui_email_address), recipient, { recipient = it }, KeyboardType.Email)
    Choice(stringResource(R.string.ui_workspace), role, listOf("Worker", "Owner", "Inspector"), { it }, true, { role = it })
    Choice(stringResource(R.string.ui_property), property, properties, Property::name) { property = it }
    Button(enabled = recipient.isNotBlank() && !model.busy,
        onClick = { model.invite(recipient, role.lowercase(), property, byCode) }) {
        Text(if (byCode) stringResource(R.string.ui_create_account) else stringResource(R.string.ui_create_invitation))
    }
    DeviceAccounts(model, properties)
}

@Composable
internal fun <T> Choice(label: String, selected: T, values: List<T>, name: (T) -> String, translateOptions: Boolean = false, select: (T) -> Unit) {
    var expanded by remember { mutableStateOf(false) }
    @Composable fun option(value: T): String = if (translateOptions) systemLabel(name(value)) else name(value)
    Box {
        OutlinedButton(onClick = { expanded = true }, border = controlBorder()) { Text("$label: " + option(selected)) }
        DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
            values.forEach { value ->
                DropdownMenuItem(text = { Text(option(value)) }, onClick = { select(value); expanded = false })
            }
        }
    }
}

@Composable
private fun InvitationResult(invitation: Invitation, properties: List<Property>) {
    val context = LocalContext.current
    var copied by remember(invitation.token) { mutableStateOf(false) }
    val locale = LocalConfiguration.current.locales[0]
    val expires = remember(invitation.expiresAt, locale) {
        DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.SHORT)
            .withLocale(locale).withZone(ZoneId.systemDefault()).format(apiInstant(invitation.expiresAt))
    }
    Card(colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceVariant)) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(invitation.account?.name ?: stringResource(R.string.ui_invitation_created), style = MaterialTheme.typography.titleLarge)
            invitation.account?.let { account ->
                Text(listOfNotNull(systemLabel(workspaceName(account.role)),
                    properties.find { it.id == account.propertyId }?.name).joinToString(" · "))
                ShareDeviceCode(invitation.token)
            }
            Text(stringResource(R.string.ui_share_this_code_privately_with_the_invited_person_it_can_be_used, expires))
            val codeLabel = stringResource(R.string.ui_invitation_code)
            OutlinedTextField(invitation.token, onValueChange = {}, readOnly = true,
                modifier = Modifier.fillMaxWidth(), label = { Text(codeLabel) })
            OutlinedButton(onClick = {
                val clip = ClipData.newPlainText(codeLabel, invitation.token)
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    clip.description.extras = PersistableBundle().apply {
                        putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true)
                    }
                }
                context.getSystemService(ClipboardManager::class.java).setPrimaryClip(clip)
                copied = true
            }) { Text(stringResource(R.string.ui_copy_code)) }
            if (copied) Text(stringResource(R.string.ui_invitation_code_copied), Modifier.semantics { liveRegion = LiveRegionMode.Polite })
        }
    }
}
