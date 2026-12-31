package com.revellc.reve

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.google.firebase.FirebaseApp
import com.google.firebase.messaging.FirebaseMessaging
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.tasks.await
import kotlinx.coroutines.withTimeoutOrNull
import java.io.IOException

internal val notificationID = Regex("[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}")

internal object PushNotifications {
    const val OPEN = "com.revellc.reve.OPEN_NOTIFICATION"
    private const val CHANNEL = "workspace-updates"
    private const val CONSENT = "account"
    private const val SEEN = "seen"
    private val lock = Any()
    private val registrationLock = Mutex()
    private val registeredId = MutableStateFlow<String?>(null)
    private val connected = Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()

    fun available(context: Context): Boolean = FirebaseApp.getApps(context).isNotEmpty()

    fun allowed(context: Context): Boolean =
        (Build.VERSION.SDK_INT < 33 || context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED) &&
            context.getSystemService(NotificationManager::class.java).areNotificationsEnabled()

    fun consent(context: Context, owner: String): Boolean =
        context.getSharedPreferences("workspace-push", Context.MODE_PRIVATE).getString(CONSENT, null) == owner

    fun setConsent(context: Context, owner: String?, resetSeen: Boolean = false) = synchronized(lock) {
        val store = context.getSharedPreferences("workspace-push", Context.MODE_PRIVATE)
        val update = store.edit().putString(CONSENT, owner)
        if (resetSeen) update.remove(SEEN)
        update.apply()
        if (owner == null) context.getSystemService(NotificationManager::class.java).cancelAll()
    }

    fun registered(installationId: String) {
        registeredId.value = installationId
    }

    suspend fun withRegisteredInstallation(register: suspend (String) -> Unit) = registrationLock.withLock {
        val installation = withTimeoutOrNull(20_000) {
            registeredId.value = null
            FirebaseMessaging.getInstance().register().await()
            registeredId.filterNotNull().first()
        } ?: throw IOException("Could not register push. Try again.")
        register(installation)
    }

    suspend fun unregisterIfDisabled(context: Context, remove: suspend () -> Unit = {}) = registrationLock.withLock {
        val account = OfflineWork(context).session()?.account
        if (available(context) && (account == null || !consent(context, account.ownerId) || !allowed(context))) {
            remove()
            withTimeoutOrNull(20_000) {
                FirebaseMessaging.getInstance().unregister().await()
                true
            } ?: throw IOException("Could not disconnect push. Try again.")
        }
    }

    fun scheduleRegistration(context: Context) {
        if (!available(context)) return
        val request = OneTimeWorkRequestBuilder<PushRegistrationWorker>().setConstraints(connected).build()
        WorkManager.getInstance(context).enqueueUniqueWork("reve-push-registration", ExistingWorkPolicy.APPEND_OR_REPLACE, request)
    }

    fun scheduleSignOut(context: Context) {
        val request = OneTimeWorkRequestBuilder<PushSignOutWorker>().setConstraints(connected).build()
        WorkManager.getInstance(context).enqueueUniqueWork("reve-push-sign-out", ExistingWorkPolicy.APPEND_OR_REPLACE, request)
    }

    fun showUpdate(context: Context, id: String) = synchronized(lock) {
        if (!notificationID.matches(id) || !allowed(context)) return
        val account = OfflineWork(context).session()?.account ?: return
        if (!consent(context, account.ownerId)) return
        val store = context.getSharedPreferences("workspace-push", Context.MODE_PRIVATE)
        val seen = store.getString(SEEN, "").orEmpty().split(',').filter(String::isNotEmpty)
        if (id in seen) return

        val manager = context.getSystemService(NotificationManager::class.java)
        val localized = context.notificationResources()
        manager.createNotificationChannel(NotificationChannel(CHANNEL, localized.getString(R.string.ui_reve_updates), NotificationManager.IMPORTANCE_DEFAULT))
        val intent = Intent(context, MainActivity::class.java).apply {
            action = OPEN
            data = Uri.fromParts("reve-notification", id, null)
            flags = Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP
        }
        val tap = PendingIntent.getActivity(context, 0, intent, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val message = NotificationCompat.Builder(context, CHANNEL)
            .setSmallIcon(android.R.drawable.ic_dialog_info)
            .setContentTitle("Reve")
            .setContentText(localized.getString(R.string.ui_a_workspace_update_is_available))
            .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
            .setCategory(Notification.CATEGORY_STATUS)
            .setOnlyAlertOnce(true)
            .setAutoCancel(true)
            .setContentIntent(tap)
            .build()
        manager.notify(id, 0, message)
        store.edit().putString(SEEN, (seen.takeLast(127) + id).joinToString(",")).apply()
    }
}

class ReveMessagingService : FirebaseMessagingService() {
    override fun onRegistered(installationId: String) {
        PushNotifications.registered(installationId)
    }

    override fun onMessageReceived(message: RemoteMessage) {
        message.data["notificationId"]?.let { PushNotifications.showUpdate(this, it) }
    }
}

class PushRegistrationWorker(context: Context, parameters: WorkerParameters) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        val context = applicationContext
        val offline = OfflineWork(context)
        val session = offline.session() ?: return Result.success()
        val api = ReveApi(actor = session.account.ownerId)
        return try {
            if (PushNotifications.consent(context, session.account.ownerId) && PushNotifications.allowed(context)) {
                PushNotifications.withRegisteredInstallation { installation ->
                    if (offline.session() == session && PushNotifications.consent(context, session.account.ownerId)) {
                        api.registerPush(session.token, installation)
                    }
                }
            } else {
                PushNotifications.unregisterIfDisabled(context) { api.removePush(session.token) }
            }
            Result.success()
        } catch (failure: ApiError) {
            if (failure.status == 401) offline.expire(session)
            if (failure.status in 400..499 && failure.status != 409 && failure.status != 429) Result.success()
            else Result.retry()
        } catch (_: IOException) {
            Result.retry()
        }
    }
}

class PushSignOutWorker(context: Context, parameters: WorkerParameters) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        val offline = OfflineWork(applicationContext)
        val api = ReveApi()
        for ((id, session) in offline.pendingPushSignOuts()) {
            try {
                api.signOut(session.token)
            } catch (error: ApiError) {
                if (error.status != 401) return Result.retry()
            } catch (_: IOException) {
                return Result.retry()
            }
            offline.completePushSignOut(id)
        }
        return try {
            PushNotifications.unregisterIfDisabled(applicationContext)
            Result.success()
        } catch (_: IOException) {
            Result.retry()
        }
    }
}
