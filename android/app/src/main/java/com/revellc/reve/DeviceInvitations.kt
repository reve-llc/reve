package com.revellc.reve

import android.content.Intent
import android.graphics.Bitmap
import androidx.core.content.FileProvider
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.sizeIn
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.google.zxing.BarcodeFormat
import com.journeyapps.barcodescanner.BarcodeEncoder
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions
import java.io.File
import java.io.IOException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private val joinPrefix = BuildConfig.API_URL + "/join#"
private val codePattern = Regex("[A-Za-z0-9_-]{43}")

@Composable
internal fun JoinByCode(model: WorkspaceModel) {
    var code by remember { mutableStateOf("") }
    var feedback by remember { mutableStateOf("") }
    fun redeem(input: String) {
        val value = input.trim().removePrefix(joinPrefix)
        if (!codePattern.matches(value)) {
            feedback = "Use a Reve invitation for this workspace."
            return
        }
        feedback = ""
        model.join(value)
    }
    val scanner = rememberLauncherForActivityResult(ScanContract()) { result ->
        result.contents?.let { redeem(it) } ?: run {
            feedback = "No code scanned. Allow camera access or paste your invitation below."
        }
    }
    Text("Scan your manager’s QR code or paste the invitation. Use a device you trust. You’ll stay signed in.")
    Button(enabled = !model.busy, onClick = {
        scanner.launch(ScanOptions().setDesiredBarcodeFormats(ScanOptions.QR_CODE)
            .setPrompt("Scan the Reve invitation").setBeepEnabled(false))
    }) { Text("Scan QR code") }
    if (feedback.isNotEmpty()) PhoneNotice(feedback, NoticeKind.Blocked)
    Field("Invitation link or code", code, { code = it; feedback = "" }, enabled = !model.busy)
    OutlinedButton(enabled = code.isNotBlank() && !model.busy, onClick = { redeem(code) }) {
        Text("Sign in with invitation")
    }
}

@Composable
internal fun ShareDeviceCode(code: String) {
    val context = LocalContext.current
    val link = joinPrefix + code
    val image = remember(link) {
        BarcodeEncoder().encodeBitmap(link, BarcodeFormat.QR_CODE, 640, 640)
    }
    val scope = rememberCoroutineScope()
    var failed by remember { mutableStateOf(false) }
    Image(image.asImageBitmap(), "One-time sign-in QR code", Modifier.sizeIn(maxHeight = 240.dp).fillMaxWidth())
    Text("In Reve, choose Accept an invitation, then Scan QR code. Opening the link signs in on the web.")
    OutlinedButton(onClick = {
        val send = Intent(Intent.ACTION_SEND).apply {
            type = "text/plain"
            putExtra(Intent.EXTRA_TEXT, link)
        }
        context.startActivity(Intent.createChooser(send, "Share invitation privately"))
    }) { Text("Share link") }
    OutlinedButton(onClick = {
        scope.launch {
            try {
                val file = withContext(Dispatchers.IO) {
                    val directory = File(context.cacheDir, "invitations")
                    directory.mkdirs()
                    // Use a distinct file for every grant. Never overwrite a shared URI with a new invite.
                    directory.listFiles()?.filter { System.currentTimeMillis() - it.lastModified() > 48 * 3600_000L }
                        ?.forEach { it.delete() }
                    File.createTempFile("reve-", ".png", directory).also { target ->
                        target.outputStream().use {
                            if (!image.compress(Bitmap.CompressFormat.PNG, 100, it)) throw IOException()
                        }
                    }
                }
                val uri = FileProvider.getUriForFile(context, context.packageName + ".invitations", file)
                val send = Intent(Intent.ACTION_SEND).apply {
                    type = "image/png"
                    putExtra(Intent.EXTRA_STREAM, uri)
                    addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                }
                context.startActivity(Intent.createChooser(send, "Share QR code privately"))
            } catch (_: IOException) {
                failed = true
            }
        }
    }) { Text("Share QR code") }
    if (failed) PhoneNotice("Could not save the image. Share the link instead.", NoticeKind.Blocked)
}

@Composable
internal fun DeviceAccounts(model: WorkspaceModel, properties: List<Property>) {
    if (model.deviceAccounts.isEmpty()) return
    SectionHeading("Invitation accounts")
    model.deviceAccounts.forEach { device ->
        val property = properties.firstOrNull { it.id == device.propertyId } ?: return@forEach
        var action by remember(device) { mutableStateOf<String?>(null) }
        HorizontalDivider()
        Detail(device.name, "${property.name} · ${device.role} · ${device.status}")
        Row {
            TextButton(enabled = !model.busy, onClick = { action = "New invitation" }) { Text("New invitation") }
            if (device.status in listOf("active", "pending")) {
                TextButton(enabled = !model.busy, onClick = { action = "Revoke" }) {
                    Text("Revoke", color = MaterialTheme.colorScheme.error)
                }
            }
        }
        action?.let { label ->
            val revoke = label == "Revoke"
            AlertDialog(
                onDismissRequest = { action = null },
                title = { Text(if (revoke) "Revoke access for ${device.name}?" else "Invite ${device.name} again?") },
                text = { Text("This signs out the current device and cancels the previous invitation for ${property.name}.") },
                confirmButton = {
                    TextButton(onClick = { action = null; model.manageDevice(device, revoke) }) { Text(label) }
                },
                dismissButton = { TextButton(onClick = { action = null }) { Text("Cancel") } }
            )
        }
    }
}
