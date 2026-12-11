package dev.lisurgut.main3

import android.graphics.ImageDecoder
import android.graphics.drawable.AnimatedImageDrawable
import android.os.Build
import android.net.Uri
import android.widget.ImageView
import android.widget.MediaController
import android.widget.VideoView
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import java.io.File
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

@Composable
internal fun MediaViewer(client: MainClient, message: Message, close: () -> Unit) {
    val context = LocalContext.current
    val file = remember(message.id) { File.createTempFile("main-view-", ".media", context.cacheDir) }
    var ready by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<String?>(null) }
    DisposableEffect(file) { onDispose { file.delete() } }
    LaunchedEffect(file) {
        withContext(Dispatchers.IO) {
            try {
                client.openMedia(message, file)
            } catch (error: Exception) {
                file.delete()
                withContext(Dispatchers.Main) { failure = error.message ?: "Не удалось открыть медиа." }
            }
        }
        ready = failure == null
    }
    AlertDialog(onDismissRequest=close, confirmButton={ TextButton(onClick=close) { Text("Закрыть") } },text={
        if (ready) {
            if (message.media?.optString("mime")?.startsWith("image/") == true) AndroidView(factory={
                ImageView(it).apply {
                    scaleType=ImageView.ScaleType.FIT_CENTER
                    if (Build.VERSION.SDK_INT >=28) runCatching {
                        ImageDecoder.decodeDrawable(ImageDecoder.createSource(file)) { decoder, info, _ ->
                            val longest = maxOf(info.size.width, info.size.height)
                            val scale = (longest / 1500).coerceAtLeast(1)
                            decoder.setTargetSampleSize(scale)
                        }
                    }.onSuccess { drawable ->
                        setImageDrawable(drawable)
                        (drawable as? AnimatedImageDrawable)?.start()
                    }.onFailure { failure="Изображение не открылось." }
                    else setImageURI(Uri.fromFile(file))
                }
            },modifier=Modifier.fillMaxWidth().height(300.dp))
            else AndroidView(factory={
                VideoView(it).apply {
                    setMediaController(MediaController(it))
                    setVideoPath(file.absolutePath)
                    setOnErrorListener { _, _, _ -> failure="Формат не воспроизводится."; true }
                    setOnPreparedListener { start() }
                }
            },onRelease={it.stopPlayback()},modifier=Modifier.fillMaxWidth().height(240.dp))
        } else if (failure == null) CircularProgressIndicator()
        failure?.let { Text(it) }
    })
}
