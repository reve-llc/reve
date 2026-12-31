package com.revellc.reve

import android.app.Application
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.io.IOException
import java.time.Instant

enum class JobSection { Overview, Checklist, Supplies, Visit }

sealed interface Page {
    data object SignInPage : Page
    data object AcceptInvitation : Page
    data object Properties : Page
    data object Finance : Page
    data class StatementEntry(val id: String) : Page
    data class Stays(val property: String = "", val job: String = "", val query: String = "") : Page
    data class Stay(val id: String, val caseId: String? = null) : Page
    data class GuestMessages(val id: String) : Page
    data object Inspections : Page
    data object Findings : Page
    data object Supplies : Page
    data object Claims : Page
    data object Jobs : Page
    data object Chat : Page
    data class ChatThread(val id: String, val reference: ChatReference? = null) : Page
    data object Spending : Page
    data object Notifications : Page
    data object More : Page
    data object Settings : Page
    data object Statement : Page
    data object ScheduleProperty : Page
    data class NotificationTarget(val id: String) : Page
    data class NotificationPreferences(val propertyId: String) : Page
    data class SpendingDetails(val id: String) : Page
    data class ApprovalRules(val propertyId: String? = null) : Page
    data class NewSpendingRequest(
        val propertyId: String? = null, val jobId: String? = null, val sourceClaimId: String? = null,
        val workerPurchase: Boolean = false, val repair: Boolean = false
    ) : Page
    data object Invitations : Page
    data object JobProfiles : Page
    data class Automation(val id: String) : Page
    data object ChecklistTemplates : Page
    data class PropertyChecklist(val id: String, val service: String? = null) : Page
    data class ScheduleJob(val id: String, val sourceClaimId: String? = null) : Page
    data class PropertyDetails(val id: String) : Page
    data class PropertyJobs(val id: String) : Page
    data class PropertyActivity(val id: String) : Page
    data class NewIncomeReceipt(val propertyId: String) : Page
    data class IncomeDetails(val id: String) : Page
    data class JobDetails(val id: String, val sourceClaimId: String? = null, val section: JobSection = JobSection.Overview, val review: Boolean = false) : Page
    data class GuestHandover(val checkinId: String) : Page
}

internal data class WorkspaceStatus(@androidx.annotation.StringRes val message: Int, val name: String? = null)

class WorkspaceModel(application: Application) : AndroidViewModel(application) {
    private val api get() = ReveApi(actor = account?.id)
    private class Request(val api: ReveApi)
    private val offline = OfflineWork(application)
    private val restored = offline.session()
    private var token: String? = restored?.token
    private var history by mutableStateOf(emptyList<Page>())
    private var navigationVersion = 0
    private var pendingPushTarget: String? = null

    var page by mutableStateOf<Page>(Page.SignInPage)
        private set
    var account by mutableStateOf(restored?.account)
        private set
    var error by mutableStateOf<String?>(null)
        private set
    internal var status by mutableStateOf<WorkspaceStatus?>(null)
        private set
    var busy by mutableStateOf(false)
        private set
    var properties by mutableStateOf<List<Property>>(emptyList())
        private set
    var jobs by mutableStateOf<List<Job>>(emptyList())
        private set
    var property by mutableStateOf<Property?>(null)
        private set
    var job by mutableStateOf<Job?>(null)
        private set
    internal var handoverJobs by mutableStateOf<List<Job>>(emptyList())
        private set
    internal var work by mutableStateOf<JSONObject?>(null)
        private set
    internal var pendingWork by mutableStateOf<List<PendingOperation>>(emptyList())
        private set
    internal var downloadedJobs by mutableStateOf<List<Job>>(emptyList())
        private set
    private var jobRecord: JSONObject? = null
    var usingDownloads by mutableStateOf(false)
        private set
    internal var spendingRequests by mutableStateOf<List<SpendingRequest>>(emptyList())
        private set
    internal var spendingRequest by mutableStateOf<SpendingRequest?>(null)
        private set
    internal var approvalRules by mutableStateOf<List<ApprovalRule>>(emptyList())
        private set
    internal var propertyActivity by mutableStateOf<List<PropertyActivityEntry>>(emptyList())
        private set
    internal var incomeReceipt by mutableStateOf<IncomeReceipt?>(null)
        private set
    internal var incomeConflict by mutableStateOf(false)
        private set
    var deviceAccounts by mutableStateOf<List<DeviceAccount>>(emptyList())
        private set
    var invitation by mutableStateOf<Invitation?>(null)
        private set

    internal var conversations by mutableStateOf<List<Conversation>?>(null)
        private set
    internal var conversation by mutableStateOf<Conversation?>(null)
        private set
    internal var chatPage by mutableStateOf<ChatPage?>(null)
        private set
    private var refreshingChat = false
    private var requestedRead = 0L
    private var recordedRead = 0L
    private var writingRead = false

    internal var notifications by mutableStateOf<List<WorkspaceNotification>>(emptyList())
        private set
    internal var notificationPreferences by mutableStateOf<NotificationPreferences?>(null)
        private set
    internal val pushAvailable = PushNotifications.available(application)
    internal var pushEnabled by mutableStateOf(restored?.let { PushNotifications.consent(application, it.account.ownerId) } == true)
        private set

    internal var profiles by mutableStateOf<List<JobProfile>>(emptyList())
        private set
    internal var automation by mutableStateOf<JSONObject?>(null)
        private set
    var templates by mutableStateOf<List<ChecklistVersion>>(emptyList())
        private set
    var publishedTemplateId by mutableStateOf<String?>(null)
        private set
    var workers by mutableStateOf<List<PropertyWorker>>(emptyList())
        private set
    var settings by mutableStateOf<PropertyChecklistSettings?>(null)
        private set
    var settingsService by mutableStateOf<String?>(null)
        private set

    // A restored session navigates during construction. Initialize screen state first.
    var records by mutableStateOf<JSONObject?>(null)
        private set


    init {
        viewModelScope.launch {
            WorkSync.findingSynced.collect { profile ->
                // Let an in-flight request finish before refreshing the visible history.
                snapshotFlow { busy }.first { !it }
                val viewer = account ?: return@collect
                val key = token ?: return@collect
                if (viewer.includes(profile) && showsInspections(page, viewer.role)) {
                    loadRecords(key, viewer, finance = false)
                }
            }
        }
        if (restored != null) {
            openHome(restored.account)
            viewModelScope.launch {
                try {
                    val current = api.session(restored.token).withAccess(api.access(restored.token))
                    if (token == restored.token) {
                        offline.setSession(SignIn(current, restored.token))
                        updateAccount(current)
                        if (current.access != restored.account.access) reload()
                    }
                } catch (failure: IOException) {
                    if (failure is ApiError && failure.status == 401 && token == restored.token) clearSession()
                    // An offline restart can still show the last signed-in workspace.
                }
            }
            scheduleProfiles(restored.account)
            if (pushEnabled) PushNotifications.scheduleRegistration(application)
        }
        if (pushAvailable && offline.pendingPushSignOuts().isNotEmpty()) PushNotifications.scheduleSignOut(application)
        viewModelScope.launch {
            OfflineWork.changes.collect {

                if (account != null && offline.session() == null) {
                    clearSession()
                    error = "Sign in to sync your saved work."
                } else refreshOfflineView()
            }
        }
    }

    private fun openHome(user: Account) =
        open(when (user.access?.actors?.firstOrNull()?.role ?: user.role) {
            "owner" -> Page.Properties
            "inspector" -> Page.Inspections
            else -> Page.Jobs
        })

    private fun refreshOfflineView() {
        val user = account ?: return
        if (user.role != "worker") return
        val downloaded = offline.jobs(user.id)
        downloadedJobs = downloaded.map {
            val record = api.job(it.record)
            record.copy(workState = it.work.getString("state").takeIf { _ -> record.checklist != null })
        }
        val id = (page as? Page.JobDetails)?.id
        pendingWork = offline.pending(user.id).filter { it.jobId == id }
        val saved = downloaded.firstOrNull { it.record.getString("id") == id }
        if (saved == null) {
            if (id != null && job?.id == id && pendingWork.any { it.error != null && !offline.visible(user.id, id) }) {
                job = null
                jobRecord = null
                work = null
                error = "This job is no longer assigned to you."
            }
            return
        }
        jobRecord = saved.record
        job = api.job(saved.record)
        work = saved.work
    }

    fun open(next: Page, rememberCurrent: Boolean = false) {
        if (rememberCurrent) history = history + page else history = emptyList()
        navigate(next)
    }

    fun back() {
        val previous = history.lastOrNull() ?: return
        history = history.dropLast(1)
        navigate(previous)
    }

    fun canGoBack() = history.isNotEmpty()

    fun reload() = navigate(page)

    internal fun searchStays(next: Page.Stays) {
        if (page is Page.Stays) navigate(next)
    }

    internal fun submitRecord(
        change: JSONObject, finance: Boolean = false, saved: File? = null, photo: File? = null, actorId: String? = null
    ) {
        val key = token ?: return
        val profile = actorId ?: account?.id ?: return
        if (account?.includes(profile) != true) return
        val fresh = !change.has("operation")
        if (fresh) change.put("operation", java.util.UUID.randomUUID().toString())
        runRequest {
            if (fresh && saved != null) {
                if (change.getString("note").trim().toByteArray().size > 4000) {
                    throw WorkInputError("Shorten the finding before saving it.")
                }
                try {
                    withContext(Dispatchers.IO) { saveFinding(saved, change, photo) }
                } catch (_: IOException) {
                    throw WorkInputError("Could not save the finding. Check free space and try again.")
                }
            }
            try {
                ReveApi(actor = profile).records(key, finance, change)
                if (saved != null) withContext(Dispatchers.IO) { acknowledgeFinding(saved, change) }
            } catch (failure: IOException) {
                if (saved == null || failure is ApiError && failure.status < 500 &&
                    failure.status !in setOf(408, 425, 429)) throw failure
                WorkSync.schedule(getApplication(), profile)
                val apply = { status = WorkspaceStatus(R.string.ui_saved_on_this_phone_sync_will_retry_when_connected) }
                return@runRequest apply
            }
            val apply = { reload() }
            apply
        }
    }

    private fun showsInspections(target: Page, role: String) =
        target == Page.Inspections || target == Page.Findings || (target == Page.Chat && role == "inspector")

    // Keep the keyed inspection forms mounted so other unsent notes and photos survive a background sync.
    private fun loadRecords(key: String, viewer: Account, finance: Boolean) {
        val cache = File(getApplication<Application>().noBackupFilesDir, "inspections-" + viewer.id)
        runRequest {
            val result = try {
                if (finance) api.records(key, true)
                else {
                    val access = viewer.access
                    if (access == null) api.records(key, false)
                    else {
                        val queues = access.actors.map { actor ->
                            val queue = ReveApi(actor = actor.id).records(key, false)
                            // The offline copy must never contain another profile's checks or people.
                            if (actor.role == "inspector") withContext(Dispatchers.IO) { cache.writeText(queue.toString()) }
                            actor to queue
                        }
                        mergeInspections(queues)
                    }
                }
            } catch (failure: IOException) {
                if (failure is ApiError || viewer.role != "inspector" || !cache.exists()) throw failure
                withContext(Dispatchers.IO) { JSONObject(cache.readText()).put("offline", true) }
            }
            val apply = { records = result }
            apply
        }
    }

    internal suspend fun stock(actor: String, path: String, command: JSONObject? = null): String {
        require(account?.includes(actor) == true)
        return ReveApi(actor = actor).stock(checkNotNull(token), path, command)
    }

    internal suspend fun stockPhoto(actor: String, id: String): android.graphics.Bitmap {
        require(account?.includes(actor) == true)
        return ReveApi(actor = actor).stockPhoto(checkNotNull(token), id)
    }

    internal suspend fun casePhoto(path: String): android.graphics.Bitmap =
        api.casePhoto(checkNotNull(token), checkNotNull(account).id, path)

    private fun navigate(next: Page) {
        records = null
        navigationVersion++
        page = next
        error = null
        status = null
        busy = false
        properties = emptyList()
        jobs = emptyList()
        property = null
        job = null
        handoverJobs = emptyList()
        jobRecord = null
        work = null
        pendingWork = emptyList()
        usingDownloads = false
        spendingRequests = emptyList()
        spendingRequest = null
        approvalRules = emptyList()
        propertyActivity = emptyList()
        incomeReceipt = null
        incomeConflict = false
        conversations = null
        conversation = null
        chatPage = null
        refreshingChat = false
        requestedRead = 0L
        recordedRead = 0L
        writingRead = false
        notifications = emptyList()
        notificationPreferences = null
        invitation = null
        deviceAccounts = emptyList()
        profiles = emptyList()
        automation = null
        templates = emptyList()
        workers = emptyList()
        settings = null
        settingsService = null
        publishedTemplateId = null
        val key = token ?: return
        val previous = account ?: return
        val actor = previous.access?.resolve(next, previous)
        if (actor != null && actor.id != previous.id) {
            downloadedJobs = emptyList()
            account = previous.copy(id = actor.id, role = actor.role)
        }
        val viewer = account ?: return
        if (next == Page.More || next == Page.Settings || next == Page.Supplies) return
        val finance = next == Page.Finance || next == Page.Statement || next is Page.StatementEntry
        if (finance || showsInspections(next, viewer.role)) {
            loadRecords(key, viewer, finance)
            return
        }
        refreshOfflineView()
        val cachedRecord = jobRecord
        val cachedWork = work
        val cacheRevision = OfflineWork.changes.value
        runRequest {
            when (next) {
                is Page.Stays, is Page.Stay, is Page.GuestMessages -> {
                    val path = when (next) {
                        is Page.Stays -> "stays?propertyId=${next.property}&jobId=${next.job}&q=" + android.net.Uri.encode(next.query)
                        is Page.Stay -> "stays/${next.id}"
                        is Page.GuestMessages -> "guest-inbox/${next.id}"
                        else -> error("Unknown booking page")
                    }
                    val data = api.bookings(key, viewer.id, path)
                    val apply = { records = data }
                    apply
                }
                Page.Invitations -> {
                    val list = api.properties(key)
                    val devices = api.deviceAccounts(key)
                    val apply = { properties = list; deviceAccounts = devices }
                    apply
                }
                Page.Properties, Page.ScheduleProperty -> {
                    val result = if (next == Page.Properties) api.workspaceProperties(key) else api.properties(key)
                    val access = api.access(key)
                    val apply = { updateAccess(access); properties = result }
                    apply
                }
                Page.Settings, Page.Statement, Page.Finance, Page.Inspections, Page.Findings -> error("Handled before job navigation")
                Page.Claims, Page.Jobs -> {
                    val access = offlineFallback { api.access(key) }
                    val result = if (viewer.role == "worker") offlineFallback {
                        if (next == Page.Claims) api.jobs(key) else api.workspaceJobs(key)
                    } else api.workspaceJobs(key)
                    val apply = {
                        if (access != null) updateAccess(access)
                        if (viewer.role == "worker" && result != null && access != null) {
                            offline.reconcileAssignments(viewer.id, access.actor("worker")?.jobs.orEmpty().toSet())
                            refreshOfflineView()
                        }
                        usingDownloads = result == null
                        jobs = result.orEmpty()
                    }
                    apply
                }
                Page.Spending -> {
                    val access = api.access(key)
                    val result = api.spendingRequests(key)
                    val apply = { updateAccess(access); spendingRequests = result }
                    apply
                }
                Page.Chat -> {
                    val access = api.access(key)
                    val result = api.conversations(key)
                    val apply = { updateAccess(access); conversations = result }
                    apply
                }
                is Page.ChatThread -> {
                    val thread = api.conversation(key, next.id)
                    val recent = api.chatMessages(key, next.id)
                    val apply = {
                        conversation = thread
                        chatPage = recent
                    }
                    apply
                }
                Page.Notifications -> {
                    val result = api.notifications(key)
                    val apply = { notifications = result }
                    apply
                }
                is Page.NotificationTarget -> {
                    val item = api.notification(key, next.id)
                    val target = when (item.kind) {
                        "income_received" -> Page.IncomeDetails(item.recordId)
                        "service_completed" -> Page.JobDetails(item.recordId)
                        "chat_message" -> Page.ChatThread(item.conversationId
                            ?: throw WorkInputError("This notification is unavailable."))
                        else -> throw WorkInputError("This notification is unavailable.")
                    }
                    api.readNotification(key, item.id)
                    val apply = {
                        if (pendingPushTarget == next.id) pendingPushTarget = null
                        history = listOf(if (target is Page.ChatThread) Page.Chat else Page.Notifications)
                        navigate(target)
                    }
                    apply
                }
                is Page.NotificationPreferences -> {
                    val selected = api.property(key, next.propertyId)
                    val preferences = api.notificationPreferences(key, next.propertyId)
                    val apply = {
                        property = selected
                        notificationPreferences = preferences
                    }
                    apply
                }
                is Page.SpendingDetails -> {
                    val result = api.spendingRequest(key, next.id)
                    val apply = { spendingRequest = result }
                    apply
                }
                is Page.ApprovalRules -> {
                    val available = api.properties(key)
                    val selected = available.find { it.id == next.propertyId } ?: available.firstOrNull()
                    val rules = selected?.let { api.approvalRules(key, it.id) }.orEmpty()
                    val apply = {
                        properties = available
                        property = selected
                        approvalRules = rules
                    }
                    apply
                }
                is Page.NewSpendingRequest -> {
                    val available = api.properties(key)
                    val related = if (next.sourceClaimId == null) api.jobs(key) else emptyList()
                    val apply = {
                        properties = available
                        jobs = related
                    }
                    apply
                }
                is Page.JobDetails -> {
                    val fetch = suspend {
                        val record = api.jobRecord(key, next.id)
                        val result = api.job(record)
                        Triple(record, result, api.workRecord(key, next.id))
                    }
                    val remote = if (cachedRecord == null) fetch() else offlineFallback(fetch)
                    val choices = if (viewer.role == "manager" && remote?.second?.unassigned == true)
                        api.propertyWorkers(key, remote.second.propertyId) else emptyList()
                    val apply = {
                        usingDownloads = remote == null
                        workers = choices
                        if (remote != null) {
                            val (record, result, snapshot) = remote
                            if (viewer.role == "worker" && cachedWork != null) {
                                offline.saveJob(viewer.id, record, snapshot, expectedRevision = cacheRevision)
                                refreshOfflineView()
                            } else {
                                jobRecord = record
                                job = result
                                work = snapshot
                            }
                        }
                    }
                    apply
                }
                is Page.GuestHandover -> {
                    val cached = downloadedJobs.associateBy(Job::id)
                    val remote = suspend { guestHandover(next.checkinId) { id -> api.job(api.jobRecord(key, id)) } }
                    val result = if (viewer.role == "worker" && next.checkinId in cached) {
                        offlineFallback(remote) ?: guestHandover(next.checkinId) { cached[it] }
                    } else remote()
                    val apply = { handoverJobs = result }
                    apply
                }
                Page.JobProfiles, is Page.Automation -> {
                    val items = api.profiles(key)
                    val available = api.templates(key)
                    val place = (next as? Page.Automation)?.let { api.property(key, it.id) }
                    val staff = if (place != null) api.propertyWorkers(key, place.id) else api.profileWorkers(key)
                    val config = place?.let { api.automation(key, it.id) }
                    val apply = {
                        profiles = items
                        property = place
                        workers = staff
                        templates = available
                        automation = config
                    }
                    apply
                }
                Page.ChecklistTemplates -> {
                    val result = api.templates(key)
                    val apply = { templates = result }
                    apply
                }
                is Page.PropertyChecklist -> {
                    val selectedProperty = api.property(key, next.id)
                    val available = api.templates(key)
                    val service = next.service ?: available.firstOrNull()?.serviceType
                    val savedSettings = service?.let { api.propertySettings(key, next.id, it) }
                    val apply = {
                        property = selectedProperty
                        templates = available
                        settingsService = service
                        settings = savedSettings
                    }
                    apply
                }
                is Page.ScheduleJob -> {
                    val selectedProperty = api.property(key, next.id)
                    val availableWorkers = api.propertyWorkers(key, next.id)
                    val availableTemplates = api.templates(key)
                    val scheduledJobs = api.jobs(key, next.id)
                    val apply = {
                        property = selectedProperty
                        workers = availableWorkers
                        templates = availableTemplates
                        jobs = scheduledJobs
                    }
                    apply
                }
                is Page.PropertyDetails -> {
                    val result = api.property(key, next.id)
                    val apply = { property = result }
                    apply
                }
                is Page.PropertyJobs -> {
                    val result = api.property(key, next.id)
                    val related = api.jobs(key, next.id)
                    val apply = {
                        property = result
                        jobs = related
                    }
                    apply
                }
                is Page.PropertyActivity -> {
                    val result = api.property(key, next.id)
                    val activity = api.propertyActivity(key, next.id)
                    val apply = {
                        property = result
                        propertyActivity = activity
                    }
                    apply
                }
                is Page.NewIncomeReceipt -> {
                    val result = api.property(key, next.propertyId)
                    val apply = { property = result }
                    apply
                }
                is Page.IncomeDetails -> {
                    val result = api.incomeReceipt(key, next.id)
                    val apply = { incomeReceipt = result }
                    apply
                }
                else -> ({})
            }
        }
    }

    fun saveTemplate(previous: ChecklistVersion?, title: String, service: String, steps: List<ChecklistStep>) {
        val key = token ?: return
        runRequest {
            val saved = api.saveTemplate(key, previous, title, service, steps)
            val apply = {
                templates = (templates.filter { it.templateId != saved.templateId } + saved)
                    .sortedWith(compareBy(ChecklistVersion::serviceType, ChecklistVersion::title))
                publishedTemplateId = saved.id
                status = WorkspaceStatus(R.string.msg_checklist_version_published)
            }
            apply
        }
    }

    fun selectChecklistService(propertyId: String, service: String) {
        if (settingsService != service) navigate(Page.PropertyChecklist(propertyId, service))
    }

    fun savePropertySettings(propertyId: String, service: String, value: PropertyChecklistSettings) {
        val key = token ?: return
        runRequest {
            val saved = api.savePropertySettings(key, propertyId, service, value)
            val apply = {
                settings = saved
                status = WorkspaceStatus(R.string.msg_instructions_saved)
            }
            apply
        }
    }

    internal fun saveProfile(profile: JobProfile) {
        val key = token ?: return
        runRequest {
            val result = api.saveProfile(key, profile)
            val apply = {
                profiles = profiles.filterNot { it.name == result.name } + result
                status = WorkspaceStatus(R.string.ui_saved_profile, result.name)
            }
            apply
        }
    }

    internal fun saveAutomation(value: JSONObject) {
        val key = token ?: return
        val id = property?.id ?: return
        runRequest {
            val saved = api.automation(key, id, value)
            val apply = {
                automation = saved
                status = WorkspaceStatus(R.string.msg_property_schedule_saved)
            }
            apply
        }
    }

    internal fun assignJob(worker: PropertyWorker) {
        val key = token ?: return
        val id = job?.id ?: return
        runRequest {
            val saved = api.assign(key, id, worker.id)
            val apply = {
                job = saved
                status = WorkspaceStatus(R.string.ui_assigned_to_name, saved.workerName)
            }
            apply
        }
    }

    fun scheduleJob(draft: JobDraft) {
        val key = token ?: return
        runRequest {
            val saved = api.scheduleJob(key, draft)
            val apply = {
                if (draft.sourceClaimId == null) {
                    history = emptyList()
                    navigate(Page.Jobs)
                    status = WorkspaceStatus(R.string.msg_job_added_to_the_queue)
                } else {
                    history = listOf(Page.Jobs)
                    navigate(Page.JobDetails(saved.id))
                }
            }
            apply
        }
    }

    internal fun recordIncome(propertyId: String, draft: JSONObject) {
        val key = token ?: return
        runRequest {
            val result = api.recordIncome(key, propertyId, draft)
            val apply = { navigate(Page.IncomeDetails(result.id)) }
            apply
        }
    }

    internal fun correctIncome(id: String, draft: JSONObject) {
        val key = token ?: return
        runRequest {
            val updated = try {
                api.correctIncome(key, id, draft)
            } catch (failure: ApiError) {
                if (failure.status != 409) throw failure
                return@runRequest {
                    incomeConflict = true
                    error = failure.message
                }
            }
            val apply = {
                incomeReceipt = updated
                incomeConflict = false
                status = WorkspaceStatus(R.string.msg_correction_recorded)
            }
            apply
        }
    }

    internal fun submitSpendingRequest(draft: JSONObject) {
        val key = token ?: return
        runRequest {
            val result = api.createSpendingRequest(key, draft)
            val apply = { navigate(Page.SpendingDetails(result.id)) }
            apply
        }
    }

    internal fun decideSpending(id: String, draft: JSONObject) {
        val key = token ?: return
        runRequest {
            var conflict: String? = null
            val result = try {
                api.decideSpending(key, id, draft)
            } catch (failure: ApiError) {
                if (failure.status != 409) throw failure
                conflict = failure.message
                api.spendingRequest(key, id)
            }
            val apply = {
                spendingRequest = result
                error = conflict
            }
            apply
        }
    }

    internal fun selectApprovalProperty(id: String) {
        if (id != property?.id) navigate(Page.ApprovalRules(id))
    }

    internal fun saveApprovalRule(draft: JSONObject, onSaved: () -> Unit) {
        val key = token ?: return
        val id = property?.id ?: return
        runRequest {
            val saved = api.saveApprovalRule(key, id, draft)
            val apply = {
                approvalRules = (approvalRules.filterNot { it.id == saved.id } + saved)
                    .sortedWith(compareBy({ it.currency }, { it.category.lowercase() }))
                status = WorkspaceStatus(R.string.msg_rule_saved)
                onSaved()
            }
            apply
        }
    }

    internal fun removeApprovalRule(ruleId: String, onRemoved: () -> Unit) {
        val key = token ?: return
        val id = property?.id ?: return
        runRequest {
            api.removeApprovalRule(key, id, ruleId)
            val apply = {
                approvalRules = approvalRules.filterNot { it.id == ruleId }
                status = WorkspaceStatus(R.string.msg_rule_removed)
                onRemoved()
            }
            apply
        }
    }

    internal fun openChat(scope: String, kind: String?, id: String?, propertyId: String?) {
        val key = token ?: return
        val draft = JSONObject().put("scope", scope)
        if (propertyId != null) draft.put("propertyId", propertyId)
        if (kind != null && id != null) draft.put("reference", JSONObject().put("kind", kind).put("id", id))
        runRequest {
            val (thread, reference) = api.openChat(key, draft)
            val apply = { open(Page.ChatThread(thread.id, reference), rememberCurrent = true) }
            apply
        }
    }

    internal fun sendChatMessage(draft: JSONObject, onSent: () -> Unit) {
        val key = token ?: return
        val id = (page as? Page.ChatThread)?.id ?: return
        runRequest {
            val message = api.sendChatMessage(key, id, draft)
            val apply = {
                val current = chatPage
                chatPage = ChatPage(mergeChat(current?.messages.orEmpty(), listOf(message)), current?.hasEarlier == true)
                onSent()
            }
            apply
        }
    }

    internal fun loadEarlierChat() {
        val key = token ?: return
        val id = (page as? Page.ChatThread)?.id ?: return
        val first = chatPage?.messages?.firstOrNull() ?: return
        runRequest {
            val older = api.chatMessages(key, id, before = first.sequence)
            val apply = {
                chatPage = ChatPage(mergeChat(older.messages, chatPage?.messages.orEmpty()), older.hasEarlier)
            }
            apply
        }
    }

    internal suspend fun refreshChat() {
        val key = token ?: return
        val id = (page as? Page.ChatThread)?.id
        if (refreshingChat || busy || (id != null && chatPage == null) ||
            (id == null && (page != Page.Chat || conversations == null))) return
        val current = navigationVersion
        refreshingChat = true
        try {
            if (id == null) {
                val latest = api.conversations(key)
                if (current == navigationVersion) conversations = latest
                return
            }
            val fetched = api.chatMessages(key, id)
            if (current == navigationVersion) {
                val previous = chatPage ?: return
                val first = fetched.messages.firstOrNull()?.sequence
                val last = previous.messages.lastOrNull()?.sequence
                chatPage = if (first == null || last == null || (fetched.hasEarlier && first > last)) fetched
                    else ChatPage(mergeChat(previous.messages, fetched.messages), previous.hasEarlier)
                flushChatRead()
            }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (failure: ApiError) {
            if (current == navigationVersion && failure.status in setOf(401, 403, 404)) {
                if (failure.status == 401) clearSession()
                else {
                    chatPage = null
                    conversation = null
                    conversations = null
                }
                error = failure.message
            }
        } catch (_: IOException) {
            // Keep the current conversation during a brief connection loss.
        } finally {
            if (current == navigationVersion) refreshingChat = false
        }
    }

    internal fun markChatRead(sequence: Long) {
        requestedRead = maxOf(requestedRead, sequence)
        flushChatRead()
    }

    private fun flushChatRead() {
        val key = token ?: return
        val id = (page as? Page.ChatThread)?.id ?: return
        val current = navigationVersion
        if (writingRead || requestedRead <= recordedRead) return
        writingRead = true
        viewModelScope.launch {
            try {
                while (current == navigationVersion && requestedRead > recordedRead) {
                    val through = requestedRead
                    api.readChat(key, id, through)
                    if (current == navigationVersion) recordedRead = through
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: IOException) {
                // A refresh retries the highest position seen in this conversation.
            } finally {
                if (current == navigationVersion) writingRead = false
            }
        }
    }

    private fun mergeChat(previous: List<ChatMessage>, incoming: List<ChatMessage>) =
        (previous + incoming).associateBy(ChatMessage::sequence).values.sortedBy(ChatMessage::sequence)

    internal fun saveNotificationPreferences(draft: JSONObject) {
        val key = token ?: return
        val id = (page as? Page.NotificationPreferences)?.propertyId ?: return
        runRequest {
            val saved = api.saveNotificationPreferences(key, id, draft)
            val apply = {
                notificationPreferences = saved
                status = WorkspaceStatus(R.string.msg_notification_preferences_saved)
            }
            apply
        }
    }

    internal fun enablePush() {
        val key = token ?: return
        val owner = account ?: return
        val context = getApplication<Application>()
        if (!pushAvailable) return
        if (!PushNotifications.allowed(context)) {
            pushPermissionDenied()
            return
        }
        runRequest {
            PushNotifications.withRegisteredInstallation { installation ->
                if (token == key) ReveApi(actor = owner.ownerId).registerPush(key, installation)
                // Preserve consent across navigation, but never switch it to another account.
                if (token == key) {
                    PushNotifications.setConsent(context, owner.ownerId)
                    pushEnabled = true
                }
            }
            val apply = { status = WorkspaceStatus(R.string.msg_android_push_is_on) }
            apply
        }
    }

    internal fun disablePush() {
        val context = getApplication<Application>()
        PushNotifications.setConsent(context, null)
        pushEnabled = false
        PushNotifications.scheduleRegistration(context)
        status = WorkspaceStatus(R.string.msg_android_push_is_off_on_this_device)
    }

    internal fun openPushNotification(id: String) {
        pendingPushTarget = id
        if (account != null) open(Page.NotificationTarget(id))
    }

    internal fun pushPermissionDenied() {
        error = "Allow notifications in Android settings to enable push."
    }

    fun signIn(email: String, password: String) = runRequest {
        val result = configured(api.signIn(email, password))
        val apply = { installSession(result) }
        apply
    }

    private suspend fun configured(session: SignIn): SignIn {
        val access = api.access(session.token)
        return session.copy(account = session.account.withAccess(access))
    }

    private fun scheduleProfiles(user: Account) {
        user.access?.actors?.forEach { scheduleSync(it.id) } ?: scheduleSync(user.id)
    }

    private fun updateAccount(user: Account) {
        val active = user.access?.actors?.find { it.id == account?.id }
        account = if (active == null) user else user.copy(id = active.id, role = active.role)
        scheduleProfiles(user)
    }

    private fun updateAccess(access: WorkspaceAccess) {
        val session = offline.session()?.takeIf { it.token == token } ?: return
        if (session.account.access == access) return
        val updated = session.account.withAccess(access)
        offline.setSession(session.copy(account = updated))
        updateAccount(updated)
    }

    fun refreshAccess() {
        val key = token ?: return
        runRequest {
            val result = api.access(key)
            val apply = { updateAccess(result); status = WorkspaceStatus(R.string.msg_access_updated) }
            apply
        }
    }

    fun saveFavorites(favorites: List<String>) {
        val key = token ?: return
        runRequest {
            val result = api.favorites(key, favorites)
            val apply = { updateAccess(result); status = WorkspaceStatus(R.string.msg_favorites_saved) }
            apply
        }
    }

    private fun installSession(result: SignIn) {
        offline.setSession(result)
        token = result.token
        account = result.account
        pushEnabled = PushNotifications.consent(getApplication(), result.account.ownerId)
        val pending = pendingPushTarget
        if (pending == null) openHome(result.account) else open(Page.NotificationTarget(pending))
        scheduleProfiles(result.account)
        if (pushEnabled) PushNotifications.scheduleRegistration(getApplication())
    }

    fun acceptInvitation(code: String, name: String, password: String) = runRequest {
        api.acceptInvitation(code.trim(), name, password)
        val apply = {
            open(Page.SignInPage)
            status = WorkspaceStatus(R.string.msg_invitation_accepted_sign_in_with_the_invited_email_address)
        }
        apply
    }

    fun signOut() {
        val key = token ?: return
        val context = getApplication<Application>()
        val session = offline.session()
        pendingPushTarget = null
        if (pushAvailable && session != null) {
            offline.deferPushSignOut(session)
            clearSession()
            PushNotifications.scheduleSignOut(context)
            return
        }
        clearSession()
        viewModelScope.launch {
            try {
                api.signOut(key)
            } catch (_: IOException) {
                // Device sign-out also works when the service cannot be reached.
            }
        }
    }

    fun downloadJob() {
        val record = jobRecord ?: return
        val snapshot = work ?: return
        val user = account?.takeIf { it.role == "worker" } ?: return
        offline.saveJob(user.id, record, snapshot)
        refreshOfflineView()
        val examples = snapshot.optJSONObject("reference")?.optJSONArray("examples")
        if (examples == null) {
            status = WorkspaceStatus(R.string.msg_job_downloaded)
            return
        }
        val jobId = record.getString("id")
        runRequest {
            var missing = false
            for (index in 0 until examples.length()) {
                try {
                    referenceFile(jobId, examples.getJSONObject(index).getString("mediaId"))
                } catch (_: IOException) {
                    missing = true
                }
            }
            val apply = {
                status = WorkspaceStatus(if (missing) R.string.msg_job_downloaded_some_examples_need_a_connection
                    else R.string.msg_job_and_examples_downloaded)
            }
            apply
        }
    }

    internal fun submitWork(kind: String, step: Int? = null, note: String? = null, reportId: String? = null) {
        val user = account ?: return
        val key = token ?: return
        val id = job?.id ?: return
        val snapshot = work ?: return
        val operation = PendingOperation(id, snapshot.getInt("attempt"), kind, step, note, reportId = reportId)
        submitOperation(user, key, operation)
    }

    internal fun submitSupply(kind: String, payload: JSONObject = JSONObject()): Boolean {
        val user = account ?: return false
        val key = token ?: return false
        val id = job?.id ?: return false
        work ?: return false
        return submitOperation(user, key, PendingOperation(id, 0, kind, supplyAction = payload))
    }

    internal fun recordVisit(event: VisitEvent) {
        val user = account?.takeIf { it.role == "worker" } ?: return
        val key = token ?: return
        val id = job?.id ?: return
        val snapshot = work ?: return
        if (snapshot.optJSONObject("visit")?.has(event.kind) == true ||
            pendingWork.any { it.visitAt != null && it.kind == event.kind }) return
        val at = Instant.ofEpochMilli(System.currentTimeMillis()).toString()
        submitOperation(user, key, PendingOperation(id, 0, event.kind, visitAt = at))
    }

    private fun submitOperation(user: Account, key: String, operation: PendingOperation): Boolean {
        val id = operation.jobId
        if (user.role == "worker" && (operation.group != WorkGroup.Checklist || downloadedJobs.any { it.id == id })) {
            try {
                if (downloadedJobs.none { it.id == id }) {
                    offline.saveJob(user.id, checkNotNull(jobRecord), checkNotNull(work))
                }
                offline.append(user.id, operation)
                refreshOfflineView()
                scheduleSync(user.id)
            } catch (failure: IOException) {
                error = failure.message
                return false
            }
        } else {
            if (busy) return false
            runRequest {
                val result = api.sendOperation(key, operation)
                val apply = { work = result }
                apply
            }
        }
        return true
    }

    fun selectReference(positions: List<String>) {
        val key = token ?: return
        val id = job?.id ?: return
        runRequest {
            val result = api.selectReference(key, id, positions)
            val apply = {
                work = result
                status = WorkspaceStatus(R.string.msg_reference_walkthrough_saved)
            }
            apply
        }
    }

    // Offline references live in a private cache, separate from pending captures.
    // Use a distinct file for each assigned job and selected piece of media.
    suspend fun referenceFile(jobId: String, mediaId: String): File {
        val viewer = account ?: throw IOException()
        val key = token ?: throw IOException()
        val offlineOnly = usingDownloads
        return withContext(Dispatchers.IO) {
            val dir = File(getApplication<Application>().cacheDir, "references/${viewer.id}/$jobId")
            val file = File(dir, java.util.UUID.fromString(mediaId).toString())
            if (!file.isFile) {
                if (offlineOnly) throw IOException()
                dir.mkdirs()
                val tmp = File.createTempFile("loading", ".tmp", dir)
                try {
                    api.reference(key, jobId, mediaId, tmp)
                    if (tmp.length() == 0L || !tmp.renameTo(file)) throw IOException()
                } finally {
                    tmp.delete()
                }
            }
            file
        }
    }

    internal fun attachWork(step: Int, kind: String, capture: File, expectedJobId: String, attempt: Int) {
        if (work?.optInt("attempt") != attempt) {
            capture.delete()
            return
        }
        val operation = if (job?.task == true) "evidence" else "capture"
        stageWorkMedia(PendingOperation(expectedJobId, attempt, operation, step, evidenceKind = kind), capture)
    }

    internal fun attachClaimPhoto(kind: String, payload: JSONObject, capture: File, jobId: String) {
        stageWorkMedia(PendingOperation(jobId, 0, kind, evidenceKind = "photo", supplyAction = payload), capture)
    }

    private fun stageWorkMedia(operation: PendingOperation, capture: File) {
        val user = account?.takeIf { it.role == "worker" }
        val snapshot = work
        val record = jobRecord
        val id = operation.jobId
        if (busy || user == null || snapshot == null || record == null || job?.id != id) {
            capture.delete()
            return
        }
        runRequest {
            try {
                if (downloadedJobs.none { it.id == id }) offline.saveJob(user.id, record, snapshot)
                offline.stageEvidence(user.id, operation, capture)
            } catch (failure: IOException) {
                throw WorkInputError(failure.message ?: "Could not save this file.")
            } finally {
                capture.delete()
            }
            scheduleSync(user.id)
            val apply = { refreshOfflineView() }
            apply
        }
    }

    internal fun discardUnsyncedWork(group: WorkGroup) {
        val user = account?.takeIf { it.role == "worker" } ?: return
        val id = job?.id ?: return
        offline.discardJobChanges(user.id, id, group)
        reload()
    }

    fun retryWorkSync() {
        account?.let { scheduleSync(it.id) }
    }

    suspend fun evidenceFile(mediaId: String, file: File) {
        api.evidence(token ?: throw IOException("Sign in to view evidence."), mediaId, file)
    }

    private fun scheduleSync(accountId: String) {
        val findings = File(getApplication<Application>().noBackupFilesDir, "findings-" + accountId)
        if (findings.listFiles()?.any { it.isFile && !it.name.endsWith(".tmp") } == true ||
            offline.pending(accountId).any { it.error == null }) WorkSync.schedule(getApplication(), accountId)
    }

    private suspend fun guestHandover(checkinId: String, fetch: suspend (String) -> Job?): List<Job> {
        val checkin = fetch(checkinId) ?: return emptyList()
        suspend fun prerequisite(job: Job, requirement: String): Job? {
            val id = job.entryGate?.takeIf { it.requirement == requirement }?.prerequisiteJobId ?: return null
            return try {
                fetch(id)?.takeIf { it.propertyId == checkin.propertyId }
            } catch (failure: ApiError) {
                if (failure.status in setOf(403, 404)) null else throw failure
            }
        }
        val cleaning = prerequisite(checkin, "cleaning")
        val checkout = cleaning?.let { prerequisite(it, "checkout") }
        return listOfNotNull(checkout, cleaning, checkin).distinctBy(Job::id)
    }

    private suspend fun <T> offlineFallback(fetch: suspend () -> T): T? = try {
        fetch()
    } catch (failure: ApiError) {
        if (failure.status >= 500) null else throw failure
    } catch (_: IOException) {
        null
    }

    private class WorkInputError(message: String) : IOException(message)

    fun join(code: String) = runRequest {
        val result = configured(api.join(code))
        val apply = { installSession(result) }
        apply
    }

    fun manageDevice(device: DeviceAccount, revoke: Boolean) {
        val key = token ?: return
        runRequest {
            val result = if (revoke) {
                api.revokeDevice(key, device.id)
                null
            } else api.replaceDevice(key, device.id)
            val apply = {
                invitation = result
                deviceAccounts = deviceAccounts.map {
                    if (it.id == device.id) result?.account ?: it.copy(status = "inactive") else it
                }
                if (revoke) status = WorkspaceStatus(R.string.ui_access_revoked, device.name)
            }
            apply
        }
    }

    fun closeInvitation() { invitation = null }

    fun invite(recipient: String, role: String, property: Property, byCode: Boolean) {
        val key = token ?: return
        invitation = null
        runRequest {
            val result = if (byCode) api.createDevice(key, recipient.trim(), role, property)
                else api.invite(key, recipient.trim(), role, property)
            val apply = {
                invitation = result
                if (result.account != null) deviceAccounts = listOf(result.account) + deviceAccounts
            }
            apply
        }
    }

    private fun clearSession() {
        account?.access?.actors?.forEach { WorkSync.cancel(getApplication(), it.id) } ?: account?.let { WorkSync.cancel(getApplication(), it.id) }
        if (pushAvailable) PushNotifications.setConsent(getApplication(), null, resetSeen = true)
        pushEnabled = false
        offline.setSession(null)
        downloadedJobs = emptyList()
        token = null
        account = null
        open(Page.SignInPage)
    }

    private fun runRequest(operation: suspend Request.() -> () -> Unit) {
        if (busy) return
        busy = true
        error = null
        status = null
        val current = navigationVersion
        val request = Request(api)
        viewModelScope.launch {
            try {
                val apply = request.operation()
                if (current == navigationVersion) apply()
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (apiError: ApiError) {
                if (current == navigationVersion) {
                    if (apiError.status == 401 && account != null) clearSession()
                    else if (page is Page.ChatThread && apiError.status in setOf(403, 404)) {
                        conversation = null
                        chatPage = null
                    }
                    else if (page is Page.NotificationTarget && apiError.status in setOf(403, 404)) pendingPushTarget = null
                    else if (apiError.status in setOf(403, 404) && page is Page.JobDetails && account?.role == "worker") {
                        offline.hideJob(checkNotNull(account).id, (page as Page.JobDetails).id)
                        jobRecord = null
                        job = null
                        work = null
                        pendingWork = emptyList()
                    }
                    error = apiError.message
                }
            } catch (failure: WorkInputError) {
                if (current == navigationVersion) error = failure.message
            } catch (failure: Exception) {
                if (current == navigationVersion) {
                    error = if (BuildConfig.API_URL.isBlank()) "The workspace address is unavailable in this build."
                    else "Could not reach Reve. Check your connection and try again."
                }
            } finally {
                if (current == navigationVersion) busy = false
            }
        }
    }
}
