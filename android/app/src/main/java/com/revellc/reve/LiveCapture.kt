package com.revellc.reve

import androidx.compose.ui.res.stringResource
import android.Manifest
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Matrix
import androidx.exifinterface.media.ExifInterface
import android.net.Uri
import android.view.LayoutInflater
import androidx.media3.common.MediaItem
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.ui.PlayerView
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.Lifecycle
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.ImageCapture
import androidx.camera.core.ImageCaptureException
import androidx.camera.video.FileOutputOptions
import androidx.camera.video.Recording
import androidx.camera.video.VideoRecordEvent
import androidx.camera.view.CameraController
import androidx.camera.view.LifecycleCameraController
import androidx.camera.view.PreviewView
import androidx.camera.view.video.AudioConfig
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.LocalLifecycleOwner
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File
import java.io.InputStream

internal fun readPhoto(file: File): Bitmap? = sampledPhoto(
    rotation = { ExifInterface(file).rotationDegrees },
    decode = { BitmapFactory.decodeFile(file.path, it) }
)

// Keep only a bounded header for the EXIF and dimensions passes. Rewind
// before decoding the sampled image, without persisting shared evidence.
internal fun readPhoto(source: InputStream): Bitmap? {
    val input = source.buffered()
    input.mark(2 * 1024 * 1024)
    val rotation = ExifInterface(input).rotationDegrees
    input.reset()
    return sampledPhoto(rotation = { rotation }) { options ->
        if (!options.inJustDecodeBounds) {
            input.reset()
            input.mark(0)
        }
        BitmapFactory.decodeStream(input, null, options)
    }
}

private inline fun sampledPhoto(rotation: () -> Int, decode: (BitmapFactory.Options) -> Bitmap?): Bitmap? {
    val options = BitmapFactory.Options().apply {
        inJustDecodeBounds = true
        inSampleSize = 1
    }
    decode(options)
    val size = maxOf(options.outWidth, options.outHeight)
    if (size <= 0) return null
    while (size / options.inSampleSize > 1600) options.inSampleSize *= 2
    options.inJustDecodeBounds = false
    val bitmap = decode(options) ?: return null
    val angle = rotation()
    if (angle == 0) return bitmap
    return Bitmap.createBitmap(bitmap, 0, 0, bitmap.width, bitmap.height, Matrix().apply {
        postRotate(angle.toFloat())
    }, true)
}

@Composable
internal fun ShotPreview(file: File, kind: String, label: String, modifier: Modifier) {
    var failed by remember(file) { mutableStateOf(false) }
    if (failed) {
        Text(stringResource(R.string.ui_this_cannot_open_on_this_phone, kind))
    } else if (kind == "photo") {
        val bitmap by produceState<Bitmap?>(null, file) {
            value = withContext(Dispatchers.IO) { runCatching { readPhoto(file) }.getOrNull() }
            failed = value == null
        }
        bitmap?.let { Image(it.asImageBitmap(), label, modifier) } ?: Text(stringResource(R.string.ui_opening_photo))
    } else {
        val context = LocalContext.current
        val player = remember(file) { ExoPlayer.Builder(context).build() }
        DisposableEffect(player) {
            player.volume = 0f
            player.addListener(object : Player.Listener {
                override fun onPlayerError(error: PlaybackException) { failed = true }
            })
            player.setMediaItem(MediaItem.fromUri(Uri.fromFile(file)))
            player.prepare()
            onDispose { player.release() }
        }
        LifecycleEventEffect(Lifecycle.Event.ON_PAUSE) { player.pause() }
        // A separate SurfaceView can obscure Compose instructions and the live feed.
        AndroidView(
            modifier = modifier,
            factory = { LayoutInflater.from(it).inflate(R.layout.shot_player, null) as PlayerView },
            update = { it.contentDescription = label; it.player = player },
            onRelease = { it.player = null }
        )
    }
}

@Composable
internal fun LiveCapture(
    kind: String, position: String, enabled: Boolean, example: File? = null, onUse: (File) -> Unit
) {
    val context = LocalContext.current
    var open by remember { mutableStateOf(false) }
    var denied by remember { mutableStateOf(false) }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        open = it
        denied = !it
    }
    Button(enabled = enabled, modifier = Modifier.fillMaxWidth(), onClick = {
        if (ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) {
            open = true
            denied = false
        } else permission.launch(Manifest.permission.CAMERA)
    }) { Text(if (kind == "photo") stringResource(R.string.ui_take_photo) else stringResource(R.string.ui_record_video)) }
    if (denied) Text(stringResource(R.string.ui_allow_camera_access_in_android_settings_to_continue), color = MaterialTheme.colorScheme.error)
    if (open && enabled) Dialog(
        onDismissRequest = { open = false },
        properties = DialogProperties(usePlatformDefaultWidth = false, dismissOnClickOutside = false)
    ) {
        CaptureScreen(kind, position, example, close = { open = false }) {
            open = false
            onUse(it)
        }
    }
}

@Composable
private fun CaptureScreen(kind: String, position: String, example: File?, close: () -> Unit, use: (File) -> Unit) {
    val context = LocalContext.current
    val lifecycle = LocalLifecycleOwner.current
    val executor = ContextCompat.getMainExecutor(context)
    val photo = kind == "photo"
    val camera = remember { LifecycleCameraController(context) }
    var ready by remember { mutableStateOf(false) }
    var recording by remember { mutableStateOf<Recording?>(null) }
    var saving by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var output by remember { mutableStateOf<File?>(null) }
    var review by remember { mutableStateOf(false) }

    fun finish(file: File, success: Boolean) {
        if (output != file) {
            file.delete()
            return
        }
        saving = false
        recording = null
        if (success && file.length() in 1..MAX_EVIDENCE_BYTES) review = true
        else {
            file.delete()
            output = null
            error = "The camera could not save this $kind. Try again."
        }
    }

    DisposableEffect(lifecycle) {
        var active = true
        try {
            camera.setEnabledUseCases(if (photo) CameraController.IMAGE_CAPTURE else CameraController.VIDEO_CAPTURE)
            camera.bindToLifecycle(lifecycle)
            val init = camera.initializationFuture
            init.addListener({
                if (active) {
                    try {
                        init.get()
                        ready = true
                    } catch (_: Exception) {
                        error = "Camera unavailable. Close the camera and try again."
                    }
                }
            }, executor)
        } catch (_: Exception) {
            error = "Camera unavailable. Close the camera and try again."
        }
        onDispose {
            active = false
            recording?.close()
            camera.unbind()
            output?.delete()
            output = null
        }
    }

    fun capture() {
        val current = recording
        if (current != null) {
            saving = true
            current.stop()
            return
        }
        error = null
        try {
            val file = File.createTempFile("live-", if (photo) ".jpg" else ".mp4", context.cacheDir)
            output = file
            if (photo) {
                saving = true
                camera.takePicture(ImageCapture.OutputFileOptions.Builder(file).build(), executor,
                    object : ImageCapture.OnImageSavedCallback {
                        override fun onImageSaved(result: ImageCapture.OutputFileResults) = finish(file, true)
                        override fun onError(exception: ImageCaptureException) = finish(file, false)
                    })
            } else {
                val options = FileOutputOptions.Builder(file).apply {
                    setDurationLimitMillis(20_000)
                    setFileSizeLimit(MAX_EVIDENCE_BYTES - 512 * 1024)
                }.build()
                recording = camera.startRecording(options, AudioConfig.AUDIO_DISABLED, executor) { event ->
                    if (event is VideoRecordEvent.Finalize) {
                        finish(file, !event.hasError() || event.error == VideoRecordEvent.Finalize.ERROR_DURATION_LIMIT_REACHED ||
                            event.error == VideoRecordEvent.Finalize.ERROR_FILE_SIZE_LIMIT_REACHED)
                    }
                }
            }
        } catch (_: Exception) {
            output?.delete()
            output = null
            saving = false
            error = "Could not start the camera. Try again."
        }
    }

    Surface(Modifier.fillMaxSize()) {
        Column(Modifier.safeDrawingPadding().padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Column(Modifier.heightIn(max = 112.dp).verticalScroll(rememberScrollState())) {
                Text(position, style = MaterialTheme.typography.titleSmall)
                error?.let { Text(systemLabel(it), color = MaterialTheme.colorScheme.error) }
            }
            if (example != null) {
                Text(if (photo) stringResource(R.string.ui_reference_photo) else stringResource(R.string.ui_reference_video_tap_to_play))
                ShotPreview(example, kind, systemLabel(if (photo) "Reference photo" else "Reference video"), Modifier.fillMaxWidth().weight(0.8f))
            }
            Text(when {
                review -> systemLabel(if (photo) "Your photo" else "Your video")
                recording != null -> stringResource(R.string.ui_recording_20_seconds_maximum)
                photo -> stringResource(R.string.ui_live_camera)
                else -> stringResource(R.string.ui_live_camera_20_seconds_without_sound)
            })
            val result = output
            if (review && result != null) {
                ShotPreview(result, kind, systemLabel(if (photo) "Your photo" else "Your video"), Modifier.fillMaxWidth().weight(1f))
            } else {
                AndroidView(
                    factory = { PreviewView(it).apply {
                        implementationMode = PreviewView.ImplementationMode.COMPATIBLE
                        scaleType = PreviewView.ScaleType.FIT_CENTER
                        controller = camera
                    } },
                    modifier = Modifier.fillMaxWidth().weight(1f)
                )
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (review && result != null) {
                    TextButton(onClick = { result.delete(); output = null; review = false }) { Text(stringResource(R.string.ui_retake)) }
                    Button(modifier = Modifier.weight(1f), onClick = { output = null; use(result) }) { Text(systemLabel(if (photo) "Use photo" else "Use video")) }
                } else {
                    TextButton(onClick = close) { Text(stringResource(R.string.ui_cancel)) }
                    Button(modifier = Modifier.weight(1f), enabled = ready && !saving, onClick = ::capture) {
                        Text(when {
                            saving -> stringResource(R.string.ui_saving)
                            photo -> stringResource(R.string.ui_take_photo)
                            recording != null -> stringResource(R.string.ui_stop_recording)
                            else -> stringResource(R.string.ui_start_recording)
                        })
                    }
                }
            }
        }
    }
}
