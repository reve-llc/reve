package com.revellc.reve

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.platform.LocalConfiguration

@Composable
internal fun screenInset() = if (LocalConfiguration.current.screenWidthDp <= 350) compactInset else phoneInset

private fun WorkspaceModel.pageTitle(): String = when (val current = page) {
    Page.SignInPage -> "Sign in"
    Page.AcceptInvitation -> "Accept invitation"
    Page.Properties -> "Properties"
    Page.Jobs -> if (account?.role == "worker") "My jobs" else "Jobs"
    Page.Chat -> "Chat"
    is Page.ChatThread -> conversation?.subject ?: "Chat"
    Page.Spending -> if (account?.role == "owner") "Approvals" else "Spending"
    Page.Finance -> "Finance"
    is Page.StatementEntry -> "Statement entry"
    is Page.Stays -> "Stay earnings"
    is Page.Stay -> if (current.caseId == null) "Reservation" else "Case decision"
    is Page.GuestMessages -> "Guest conversation"
    Page.Inspections -> "Inspections"
    Page.Findings -> "Findings"
    Page.Claims -> "Claims"
    Page.Notifications -> "Notifications"
    Page.More -> "More"
    Page.ScheduleProperty -> "Choose a property"
    is Page.NotificationTarget -> "Notification"
    is Page.NotificationPreferences -> "Notification preferences"
    is Page.SpendingDetails -> "Spending request"
    is Page.ApprovalRules -> "Automatic approvals"
    is Page.NewSpendingRequest -> "New spending request"
    Page.Invitations -> "Invitations"
    Page.JobProfiles -> "Job profiles"
    is Page.Automation -> "Automatic jobs"
    Page.ChecklistTemplates -> "Checklist templates"
    is Page.PropertyChecklist -> "Property checklist instructions"
    is Page.ScheduleJob -> if (current.sourceClaimId == null) "Schedule job" else "Schedule a follow-up job"
    is Page.PropertyDetails -> property?.name ?: "Property"
    is Page.PropertyJobs -> "Property jobs"
    is Page.PropertyActivity -> "Property activity"
    is Page.NewIncomeReceipt -> "Record received income"
    is Page.IncomeDetails -> "Income receipt"
    is Page.JobDetails -> when (current.jobSection) {
        JobSection.Overview, JobSection.Checklist -> job?.title ?: "Job"
        JobSection.Supplies -> "Supplies and claims"
        JobSection.Visit -> "Visit"
    }
    is Page.GuestHandover -> "Guest handover"
}

@Composable
internal fun WorkspaceApp(
    model: WorkspaceModel, darkAppearance: Boolean, setDarkAppearance: (Boolean) -> Unit
) {
    BackHandler(enabled = model.canGoBack(), onBack = model::back)
    val account = model.account
    val guide = rememberWalkthrough(model)
    val tabs = if (account != null && !model.switchingRole) workspaceTabs(account.role) else emptyList()
    val savedJobs = key(account?.id) { rememberSaveableStateHolder() }
    Scaffold(
        modifier = Modifier.windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal)),
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            Column {
                PhoneAppBar(model.pageTitle())
                if (model.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
            }
        },
        bottomBar = {
            if (guide != null) WalkthroughActions(model, guide)
            else if (tabs.any { it.page == model.page }) PhoneNavigation(tabs, model)
        }
    ) { insets ->
        Box(Modifier.fillMaxSize().padding(insets).imePadding(), contentAlignment = Alignment.TopCenter) {
            val pageContent: @Composable () -> Unit = {
                Column(
                    Modifier.widthIn(max = phoneWidth).fillMaxWidth().verticalScroll(rememberScrollState())
                        .padding(start = screenInset(), end = screenInset(), top = 18.dp, bottom = 24.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp)
                ) {
                    model.error?.let {
                        PhoneNotice(it, NoticeKind.Blocked)
                    }
                    model.status?.let { PhoneNotice(it, NoticeKind.Info) }
                    when {
                        account == null -> AuthForm(model, accepting = model.page == Page.AcceptInvitation)
                        model.switchingRole -> Text("Switching workspace…", Modifier.semantics { liveRegion = LiveRegionMode.Polite })
                        guide != null -> FocusedJobScreen(model, guide.page, guide)
                        else -> WorkspacePage(model, darkAppearance, setDarkAppearance)
                    }
                }
            }
            if (model.page == Page.Jobs) savedJobs.SaveableStateProvider("jobs", pageContent)
            else key(account?.id, model.page, guide?.attempt, guide?.index) { pageContent() }
        }
    }
}

internal enum class NoticeKind { Blocked, Ready, Info }

@Composable
internal fun PhoneNotice(message: String, kind: NoticeKind) {
    val colors = LocalPhoneColors.current
    val scheme = MaterialTheme.colorScheme
    val (surface, ink, icon) = when (kind) {
        NoticeKind.Blocked -> Triple(colors.blockedSurface, colors.blocked, R.drawable.workspace_blocked)
        NoticeKind.Ready -> Triple(colors.readySurface, colors.ready, R.drawable.workspace_check)
        NoticeKind.Info -> Triple(scheme.surfaceVariant, scheme.onSurfaceVariant, null)
    }
    Row(
        Modifier.fillMaxWidth().semantics { liveRegion = LiveRegionMode.Polite }
            .background(surface, MaterialTheme.shapes.medium).padding(12.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        verticalAlignment = Alignment.CenterVertically
    ) {
        if (icon != null) PhoneIcon(icon, 20, ink)
        Text(message, style = MaterialTheme.typography.titleSmall, color = ink)
    }
}

@Composable
internal fun PhoneOnlyScreen() {
    Scaffold(topBar = { PhoneAppBar("Use Reve on a phone") }) { insets ->
        Column(
            Modifier.fillMaxSize().padding(insets).padding(20.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            Text("Open the Android app on a phone or sign in to the web workspace.")
        }
    }
}

@Composable
private fun PhoneAppBar(title: String) {
    val colors = LocalPhoneColors.current
    Box(
        Modifier.fillMaxWidth().background(colors.mast).statusBarsPadding(),
        contentAlignment = Alignment.Center
    ) {
        Row(
            Modifier.widthIn(max = phoneWidth).fillMaxWidth().heightIn(min = 60.dp)
                .padding(horizontal = screenInset(), vertical = 4.dp),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            PhoneIcon(R.drawable.workspace_brand, 26, colors.brand)
            Text("Reve", color = colors.mastInk, style = MaterialTheme.typography.headlineSmall)
            Text(
                title, Modifier.weight(1f).padding(start = 8.dp).semantics { heading() },
                color = colors.mastInk, style = MaterialTheme.typography.titleMedium,
                textAlign = TextAlign.End, maxLines = 2, overflow = TextOverflow.Ellipsis
            )
        }
    }
}

@Composable
private fun RolePicker(account: Account, model: WorkspaceModel) {
    var expanded by remember(account.id, account.role) { mutableStateOf(false) }
    Column {
        RecordRow("Role", workspaceName(account.role).removeSuffix(" workspace")) { expanded = true }
        DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
            listOf("manager", "owner", "worker", "inspector").filter { it in account.roles }.forEach { role ->
                DropdownMenuItem(
                    text = {
                        Column {
                            Text(workspaceName(role).removeSuffix(" workspace"), fontWeight = FontWeight.Bold)
                            Text(
                                when (role) {
                                    "manager" -> "Coordinate jobs and properties"
                                    "inspector" -> "Verify assigned work"
                                    "owner" -> "Review activity and spending"
                                    else -> "Complete assigned work"
                                },
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant
                            )
                        }
                    },
                    trailingIcon = if (role == account.role) {
                        { PhoneIcon(R.drawable.workspace_check, 18, MaterialTheme.colorScheme.primary) }
                    } else null,
                    onClick = {
                        expanded = false
                        if (role != account.role) model.switchRole(role)
                    }
                )
            }
        }
    }
}

private data class WorkspaceTab(val page: Page, val label: String, val icon: Int)

private fun workspaceTabs(role: String) = buildList {
    val jobs = WorkspaceTab(Page.Jobs, if (role == "worker") "My jobs" else "Jobs", R.drawable.workspace_jobs)
    val properties = WorkspaceTab(Page.Properties, "Properties", R.drawable.workspace_properties)
    when (role) {
        "inspector" -> {
            add(WorkspaceTab(Page.Inspections, "Inspections", R.drawable.workspace_check))
            add(WorkspaceTab(Page.Findings, "Findings", R.drawable.workspace_blocked))
        }
        "worker" -> {
            add(jobs)
            add(WorkspaceTab(Page.Claims, "Claims", R.drawable.workspace_spending))
        }
        else -> {
            if (role == "manager") add(jobs)
            add(properties)
            add(WorkspaceTab(Page.Finance, "Finance", R.drawable.workspace_spending))
            if (role == "owner") add(WorkspaceTab(Page.Spending, "Approvals", R.drawable.workspace_check))
        }
    }
    add(WorkspaceTab(Page.Chat, "Chat", R.drawable.workspace_chat))
    add(WorkspaceTab(Page.More, "More", R.drawable.workspace_more))
}

@Composable
private fun PhoneNavigation(tabs: List<WorkspaceTab>, model: WorkspaceModel) {
    val scheme = MaterialTheme.colorScheme
    Column(Modifier.fillMaxWidth().background(scheme.surfaceVariant).navigationBarsPadding(), horizontalAlignment = Alignment.CenterHorizontally) {
        HorizontalDivider(color = scheme.outlineVariant)
        Row(Modifier.widthIn(max = phoneWidth).fillMaxWidth().selectableGroup().padding(horizontal = 2.dp)) {
            tabs.forEach { tab ->
                val selected = tab.page == model.page
                // Leave space for the two long owner labels on compact phones.
                val weight = when (tab.page) {
                    Page.Properties, Page.Inspections, Page.Spending -> 1.60f
                    Page.Finance, Page.Findings -> 1.25f
                    else -> 1f
                }
                Column(
                    Modifier.weight(weight).heightIn(min = 65.dp)
                        .selectable(selected, role = Role.Tab, onClick = { if (!selected) model.open(tab.page) })
                        .padding(horizontal = 2.dp, vertical = 4.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(3.dp, Alignment.CenterVertically)
                ) {
                    Box(
                        Modifier.size(width = 50.dp, height = 28.dp)
                            .background(if (selected) scheme.primaryContainer else Color.Transparent, CircleShape),
                        contentAlignment = Alignment.Center
                    ) { PhoneIcon(tab.icon, 20, if (selected) scheme.onPrimaryContainer else scheme.onSurfaceVariant) }
                    Text(
                        tab.label,
                        style = MaterialTheme.typography.labelMedium,
                        color = if (selected) scheme.onSurface else scheme.onSurfaceVariant,
                        textAlign = TextAlign.Center,
                        fontWeight = if (selected) FontWeight.Bold else FontWeight.SemiBold
                    )
                }
            }
        }
    }
}

@Composable
internal fun PhoneIcon(resource: Int, size: Int, tint: Color = androidx.compose.material3.LocalContentColor.current) {
    Icon(painterResource(resource), contentDescription = null, modifier = Modifier.size(size.dp), tint = tint)
}

@Composable
internal fun PhoneBack(model: WorkspaceModel, fallback: Page = Page.Jobs, onBack: () -> Unit = {
    if (model.canGoBack()) model.back() else model.open(fallback)
}) {
    TextButton(onClick = onBack) {
        PhoneIcon(R.drawable.workspace_back, 18)
        Text("Back", Modifier.padding(start = 7.dp))
    }
}

@Composable
internal fun MoreScreen(
    model: WorkspaceModel, darkAppearance: Boolean, setDarkAppearance: (Boolean) -> Unit
) {
    val account = model.account ?: return
    if (account.roles.size > 1) RolePicker(account, model)
    if (account.role != "inspector") RecordRow("Inspections", "Review property checks and corrections") {
        model.open(Page.Inspections, rememberCurrent = true)
    }
    when (account.role) {
        "manager" -> {
            RecordRow("Spending", "Track requests for your properties") { model.open(Page.Spending, rememberCurrent = true) }
            RecordRow("Invitations", "Invite an owner, worker or inspector to a property") { model.open(Page.Invitations, rememberCurrent = true) }
            RecordRow("Job profiles", "Set automatic jobs, timing and assignments") { model.open(Page.JobProfiles, rememberCurrent = true) }
            RecordRow("Checklist templates", "Review the steps assigned to a job") { model.open(Page.ChecklistTemplates, rememberCurrent = true) }
        }
        "owner" -> RecordRow("Notifications", "Review recent property activity") { model.open(Page.Notifications, rememberCurrent = true) }
    }
    SectionHeading("Appearance")
    TextButton(onClick = { setDarkAppearance(!darkAppearance) }) {
        Text(if (darkAppearance) "Use light appearance" else "Use dark appearance")
    }
    TextButton(enabled = !model.switchingRole, onClick = model::signOut) { Text("Sign out") }
}
