package dev.kyralabs.pingogram.core.tdlib.main

import android.app.Activity
import android.os.Bundle
import android.util.Log

class NativeAudioSmoke : Activity() {
    // The emulator may recreate its Activity as its display config settles; keep the same test call.
    private companion object {
        var audio: YeChatNativeAudio? = null
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.decorView.post {
            if (isDestroyed || audio != null) return@post
            try {
                val stream = YeChatNativeAudio(
                    applicationContext, "ws://127.0.0.1:18891/voice", "test",
                    "audio-smoke", ByteArray(32) { 0x11 }, ByteArray(32) { 0x22 },
                )
                audio = stream
                stream.start(
                    ready = { Log.i("Audio044Smoke", "PLAYER_READY") },
                    failed = { Log.e("Audio044Smoke", "FAILED: " + stream.failureReason) },
                    reconnecting = { Log.i("Audio044Smoke", if (it) "RECONNECT_TRUE" else "RECONNECT_FALSE") },
                )
            } catch (error: Exception) {
                Log.e("Audio044Smoke", "FAILED", error)
            }
        }
    }

    override fun onDestroy() {
        if (isFinishing) {
            audio?.close()
            audio = null
        }
        super.onDestroy()
    }
}
