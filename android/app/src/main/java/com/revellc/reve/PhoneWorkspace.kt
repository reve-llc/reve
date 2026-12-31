package com.revellc.reve

import androidx.compose.ui.res.stringResource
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
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.key
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.contentDescription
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
    Page.Jobs -> if (account?.roles == listOf("worker")) "My jobs" else "Jobs"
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
    Page.Supplies -> "Supplies"
    Page.Claims -> "Claims"
    Page.Notifications -> "Notifications"
    Page.More -> "All sections"
    Page.Settings -> "Settings"
    Page.Statement -> "My statement"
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
    val tabs = account?.let(::workspaceTabs).orEmpty()
    val savedJobs = key(account?.id) { rememberSaveableStateHolder() }
    Scaffold(
        modifier = Modifier.windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal)),
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            Column {
                val title = model.pageTitle()
                val custom = model.page is Page.ChatThread && model.conversation != null ||
                    model.page is Page.PropertyDetails && model.property != null ||
                    (model.page as? Page.JobDetails)?.jobSection in listOf(JobSection.Overview, JobSection.Checklist) && model.job != null
                PhoneAppBar(if (custom) title else systemLabel(title))
                if (model.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
            }
        },
        bottomBar = {
            if (guide != null) WalkthroughActions(model, guide)
            else if (tabs.isNotEmpty() && (tabs.any { it.page == model.page } || destinations.values.any { it.page == model.page })) PhoneNavigation(tabs, model)
        }
    ) { insets ->
        Box(Modifier.fillMaxSize().padding(insets).imePadding(), contentAlignment = Alignment.TopCenter) {
            val pageContent: @Composable () -> Unit = {
                Column(
                    Modifier.widthIn(max = phoneWidth).fillMaxWidth().verticalScroll(rememberScrollState())
                        .padding(start = screenInset(), end = screenInset(), top = 18.dp, bottom = 24.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp)
                ) {
                    if (account?.access?.sections?.contains("stock") == true && model.page != Page.Supplies) {
                        StockScreen(model, opening = true)
                    }
                    model.error?.let {
                        PhoneNotice(systemLabel(it), NoticeKind.Blocked)
                    }
                    model.status?.let { status ->
                        val name = if (status.message == R.string.ui_saved_profile && status.name == "Default")
                            stringResource(R.string.ui_default) else status.name
                        PhoneNotice(if (name == null) stringResource(status.message)
                            else stringResource(status.message, name), NoticeKind.Info)
                    }
                    when {
                        account == null -> AuthForm(model, accepting = model.page == Page.AcceptInvitation)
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
    Scaffold(topBar = { PhoneAppBar(stringResource(R.string.ui_use_reve_on_a_phone)) }) { insets ->
        Column(
            Modifier.fillMaxSize().padding(insets).padding(20.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            Text(stringResource(R.string.ui_open_the_android_app_on_a_phone_or_sign_in_to_the_web_workspace))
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

private data class WorkspaceTab(val page: Page, val label: String, val icon: Int, val short: String = label)

private val destinations = mapOf(
    "jobs" to WorkspaceTab(Page.Jobs, "Jobs", R.drawable.workspace_jobs),
    "stock" to WorkspaceTab(Page.Supplies, "Supplies", R.drawable.workspace_jobs),
    "claims" to WorkspaceTab(Page.Claims, "Claims", R.drawable.workspace_spending),
    "properties" to WorkspaceTab(Page.Properties, "Properties", R.drawable.workspace_properties, "Homes"),
    "finance" to WorkspaceTab(Page.Finance, "Finance", R.drawable.workspace_spending),
    "inspections" to WorkspaceTab(Page.Inspections, "Inspections", R.drawable.workspace_check, "Checks"),
    "findings" to WorkspaceTab(Page.Findings, "Findings", R.drawable.workspace_blocked),
    "spending" to WorkspaceTab(Page.Spending, "Spending", R.drawable.workspace_spending),
    "notifications" to WorkspaceTab(Page.Notifications, "Notifications", R.drawable.workspace_chat, "Alerts"),
    "chat" to WorkspaceTab(Page.Chat, "Chat", R.drawable.workspace_chat),
    "invitations" to WorkspaceTab(Page.Invitations, "Invitations", R.drawable.workspace_properties, "Invite"),
    "profiles" to WorkspaceTab(Page.JobProfiles, "Job profiles", R.drawable.workspace_jobs, "Rules"),
    "templates" to WorkspaceTab(Page.ChecklistTemplates, "Checklist templates", R.drawable.workspace_check, "Lists"),
    "bookings" to WorkspaceTab(Page.Stays(), "Stay earnings", R.drawable.workspace_properties, "Stays")
)

private fun workspaceTabs(account: Account) = buildList {
    account.access?.favorites?.mapNotNullTo(this) { destinations[it] }
    add(WorkspaceTab(Page.More, "All", R.drawable.workspace_more))
    add(WorkspaceTab(Page.Settings, "Settings", R.drawable.workspace_settings))
}

@Composable
private fun PhoneNavigation(tabs: List<WorkspaceTab>, model: WorkspaceModel) {
    val scheme = MaterialTheme.colorScheme
    Column(Modifier.fillMaxWidth().background(scheme.surfaceVariant).navigationBarsPadding(), horizontalAlignment = Alignment.CenterHorizontally) {
        HorizontalDivider(color = scheme.outlineVariant)
        Row(Modifier.widthIn(max = phoneWidth).fillMaxWidth().selectableGroup().padding(horizontal = 2.dp)) {
            tabs.forEach { tab ->
                val description = systemLabel(tab.label)
                val selected = tab.page == model.page
                val weight = if (tab.page == Page.More) .8f else 1f
                Column(
                    Modifier.weight(weight).semantics { contentDescription = description }.heightIn(min = 65.dp)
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
                        systemLabel(tab.short),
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
        Text(stringResource(R.string.ui_back), Modifier.padding(start = 7.dp))
    }
}

@Composable
internal fun AllSections(model: WorkspaceModel) {
    val access = model.account?.access
    if (access == null) Text(stringResource(R.string.ui_reconnect_to_load_your_sections))
    else {
        access.sections.mapNotNull { destinations[it] }.forEach { tab ->
            RecordRow(systemLabel(tab.label)) { model.open(tab.page, rememberCurrent = true) }
        }
        if (access.actor("owner") != null && access.actor("manager") != null) {
            RecordRow(stringResource(R.string.ui_my_statement), stringResource(R.string.ui_review_agreements_and_bills)) { model.open(Page.Statement, true) }
        }
        if (access.sections.any { it !in destinations }) Text(stringResource(R.string.ui_use_the_web_workspace_for_guest_operations_and_booking_accounting))
    }
    TextButton(onClick = model::refreshAccess, enabled = !model.busy) { Text(stringResource(R.string.ui_refresh_access)) }
}

@Composable
internal fun SettingsScreen(model: WorkspaceModel, darkAppearance: Boolean, setDarkAppearance: (Boolean) -> Unit) {
    val access = model.account?.access
    if (access != null) {
        val pins = access.favorites
        SectionHeading(stringResource(R.string.ui_favorites_of_3, pins.size))
        Text(stringResource(R.string.ui_choose_up_to_three_shortcuts_all_and_settings_stay_in_place))
        (pins + (access.sections - pins.toSet())).forEach { id ->
            val index = pins.indexOf(id)
            val label = destinations[id]?.label ?: id.replace('-', ' ') + " (web)"
            if (index >= 0 || (pins.size < 3 && id in destinations)) {
                HorizontalDivider()
                Text(systemLabel(label), fontWeight = FontWeight.Bold)
                Row {
                    if (index > 0) TextButton(enabled = !model.busy, onClick = {
                        model.saveFavorites(pins.toMutableList().apply { add(index - 1, removeAt(index)) })
                    }) { Text(stringResource(R.string.ui_move_up)) }
                    TextButton(enabled = !model.busy, onClick = {
                        model.saveFavorites(if (index >= 0) pins - id else pins + id)
                    }) { Text(if (index >= 0) stringResource(R.string.ui_remove) else stringResource(R.string.ui_add2)) }
                }
            }
        }
    }
    LanguagePicker()
    SectionHeading(stringResource(R.string.ui_appearance))
    TextButton(onClick = { setDarkAppearance(!darkAppearance) }) {
        Text(if (darkAppearance) stringResource(R.string.ui_use_light_appearance) else stringResource(R.string.ui_use_dark_appearance))
    }
    TextButton(onClick = model::signOut) { Text(stringResource(R.string.ui_sign_out)) }
}
