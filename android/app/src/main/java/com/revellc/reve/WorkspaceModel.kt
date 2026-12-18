package com.revellc.reve

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

sealed interface Page {
    data object SignInPage : Page
    data object AcceptInvitation : Page
    data object Properties : Page
    data object Jobs : Page
    data object Invitations : Page
    data object ChecklistTemplates : Page
    data class PropertyChecklist(val id: String, val service: String? = null) : Page
    data class ScheduleJob(val id: String) : Page
    data class PropertyDetails(val id: String) : Page
    data class JobDetails(val id: String) : Page
}

class WorkspaceModel : ViewModel() {
    private val api = ReveApi()
    private var token: String? = null
    private var history = listOf<Page>()
    private var navigationVersion = 0

    var page by mutableStateOf<Page>(Page.SignInPage)
        private set
    var account by mutableStateOf<Account?>(null)
        private set
    var error by mutableStateOf<String?>(null)
        private set
    var status by mutableStateOf<String?>(null)
        private set
    var signingOut by mutableStateOf(false)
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
    var invitation by mutableStateOf<Invitation?>(null)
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

    fun open(next: Page, rememberCurrent: Boolean = false) {
        if (signingOut) return
        if (rememberCurrent) history = history + page else history = emptyList()
        navigate(next)
    }

    fun back() {
        if (signingOut) return
        val previous = history.lastOrNull() ?: return
        history = history.dropLast(1)
        navigate(previous)
    }

    fun canGoBack() = history.isNotEmpty()

    fun reload() = navigate(page)

    private fun navigate(next: Page) {
        navigationVersion++
        page = next
        error = null
        status = null
        busy = false
        properties = emptyList()
        jobs = emptyList()
        property = null
        job = null
        invitation = null
        templates = emptyList()
        workers = emptyList()
        settings = null
        settingsService = null
        publishedTemplateId = null
        val key = token ?: return
        runRequest {
            when (next) {
                Page.Properties, Page.Invitations -> {
                    val result = api.properties(key)
                    val apply = { properties = result }
                    apply
                }
                Page.Jobs -> {
                    val result = api.jobs(key)
                    val apply = { jobs = result }
                    apply
                }
                is Page.JobDetails -> {
                    val result = api.job(key, next.id)
                    val apply = { job = result }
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
                    val apply = {
                        property = selectedProperty
                        workers = availableWorkers
                        templates = availableTemplates
                    }
                    apply
                }
                is Page.PropertyDetails -> {
                    val result = api.property(key, next.id)
                    val related = api.jobs(key, next.id)
                    val apply = {
                        property = result
                        jobs = related
                    }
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
                status = "Checklist version published."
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
                status = "Instructions saved."
            }
            apply
        }
    }

    fun scheduleJob(draft: JobDraft) {
        val key = token ?: return
        runRequest {
            val saved = api.scheduleJob(key, draft)
            val apply = {
                history = listOf(Page.Jobs)
                navigate(Page.JobDetails(saved.id))
            }
            apply
        }
    }

    fun signIn(email: String, password: String) = runRequest {
        val result = api.signIn(email, password)
        val apply = {
            token = result.token
            account = result.account
            open(if (result.account.role == "owner") Page.Properties else Page.Jobs)
        }
        apply
    }

    fun acceptInvitation(code: String, name: String, password: String) = runRequest {
        api.acceptInvitation(code.trim(), name, password)
        val apply = {
            open(Page.SignInPage)
            status = "Invitation accepted. Sign in with the invited email address."
        }
        apply
    }

    fun signOut() {
        val key = token ?: return
        if (busy) return
        signingOut = true
        runRequest {
            try {
                api.signOut(key)
            } catch (error: ApiError) {
                if (error.status != 401) throw error
            } finally {
                signingOut = false
            }
            val apply = { clearSession() }
            apply
        }
    }

    fun invite(email: String, role: String, property: Property) {
        val key = token ?: return
        invitation = null
        runRequest {
            val result = api.invite(key, email, role, property)
            val apply = { invitation = result }
            apply
        }
    }

    private fun clearSession() {
        token = null
        account = null
        open(Page.SignInPage)
    }

    private fun runRequest(operation: suspend () -> () -> Unit) {
        if (busy) return
        busy = true
        error = null
        status = null
        val current = navigationVersion
        viewModelScope.launch {
            try {
                val apply = operation()
                if (current == navigationVersion) apply()
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (apiError: ApiError) {
                if (current == navigationVersion) {
                    if (apiError.status == 401 && account != null) clearSession()
                    error = apiError.message
                }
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
