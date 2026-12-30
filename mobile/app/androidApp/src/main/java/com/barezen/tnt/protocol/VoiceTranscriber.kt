package com.barezen.tnt.protocol

// 语音转写器：用 AudioRecord 真实录制 16k 单声道 PCM，停止后上传到 TNT 服务端做离线转写。

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.MediaRecorder
import androidx.core.content.ContextCompat
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import java.io.ByteArrayOutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.util.concurrent.atomic.AtomicBoolean

/** 语音录制与转写：录制 PCM 音频并在停止时上传服务端转写为文本。 */
class VoiceTranscriber(
    private val context: Context,
    private val baseUrl: String = PairingClient.DEFAULT_BASE_URL,
) {

    /** 语音识别回调接口：转写完成后回调最终文本或错误。 */
    interface Listener {
        /** 部分结果（离线转写无中间结果，保留接口兼容）。 */
        fun onPartial(text: String)
        /** 识别结束时回调最终文本。 */
        fun onFinal(text: String)
        /** 识别失败时回调错误信息。 */
        fun onError(message: String)
    }

    private val recording = AtomicBoolean(false)
    private val pcm = ByteArrayOutputStream()
    private var recorder: AudioRecord? = null
    private var thread: Thread? = null
    private var listener: Listener? = null

    /** 必须在主线程调用；无法启动录音时返回 false。 */
    fun start(listener: Listener): Boolean {
        this.listener = listener
        if (ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED) {
            listener.onError("Microphone permission is required")
            return false
        }
        val sampleRate = SAMPLE_RATE
        val minBuf = AudioRecord.getMinBufferSize(sampleRate, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT)
        if (minBuf <= 0) {
            listener.onError("Microphone is unavailable")
            return false
        }
        val rec = runCatching {
            AudioRecord(
                MediaRecorder.AudioSource.VOICE_RECOGNITION,
                sampleRate,
                AudioFormat.CHANNEL_IN_MONO,
                AudioFormat.ENCODING_PCM_16BIT,
                maxOf(minBuf, 4096) * 2,
            )
        }.getOrNull()
        if (rec == null || rec.state != AudioRecord.STATE_INITIALIZED) {
            runCatching { rec?.release() }
            listener.onError("Microphone is unavailable")
            return false
        }
        recorder = rec
        synchronized(pcm) { pcm.reset() }
        recording.set(true)
        val started = runCatching { rec.startRecording() }.isSuccess
        if (!started) {
            recording.set(false)
            runCatching { rec.release() }
            recorder = null
            listener.onError("Could not start voice input")
            return false
        }
        // 后台循环读取 PCM 数据，用于停止后合成 WAV 上传。
        thread = Thread {
            val buf = ByteArray(3200)
            while (recording.get()) {
                val n = rec.read(buf, 0, buf.size)
                if (n > 0) synchronized(pcm) { pcm.write(buf, 0, n) }
            }
        }.also { it.start() }
        return true
    }

    /** 停止录音并把录到的音频上传服务端转写。 */
    fun stop() {
        if (!recording.getAndSet(false)) return
        runCatching { thread?.join(300) }
        runCatching { recorder?.stop() }
        runCatching { recorder?.release() }
        recorder = null
        val data = synchronized(pcm) { pcm.toByteArray() }
        val current = listener
        listener = null
        // 太短的录音直接判定为没有说话。
        if (data.size < SAMPLE_RATE) {
            current?.onError("No speech detected")
            return
        }
        Thread {
            val result = runCatching { upload(wrapWav(data)) }
            val text = result.getOrNull()
            val error = result.exceptionOrNull()
            when {
                !text.isNullOrBlank() -> current?.onFinal(text)
                error != null -> current?.onError(error.message ?: "Voice transcription failed")
                else -> current?.onError("No speech detected")
            }
        }.start()
    }

    /** 取消当前录音并释放资源。 */
    fun cancel() {
        recording.set(false)
        runCatching { thread?.interrupt() }
        runCatching { recorder?.stop() }
        runCatching { recorder?.release() }
        recorder = null
        listener = null
        synchronized(pcm) { pcm.reset() }
    }

    /** 销毁转写器（等同取消）。 */
    fun destroy() = cancel()

    /** 给裸 PCM 数据加上标准 WAV 头。 */
    private fun wrapWav(data: ByteArray): ByteArray {
        val out = ByteArrayOutputStream(data.size + 44)
        fun le32(v: Int) { out.write(v and 0xFF); out.write((v shr 8) and 0xFF); out.write((v shr 16) and 0xFF); out.write((v shr 24) and 0xFF) }
        fun le16(v: Int) { out.write(v and 0xFF); out.write((v shr 8) and 0xFF) }
        out.write("RIFF".toByteArray()); le32(36 + data.size); out.write("WAVE".toByteArray())
        out.write("fmt ".toByteArray()); le32(16); le16(1); le16(1); le32(SAMPLE_RATE); le32(SAMPLE_RATE * 2); le16(2); le16(16)
        out.write("data".toByteArray()); le32(data.size); out.write(data)
        return out.toByteArray()
    }

    /** 上传 WAV 音频到服务端并解析转写文本。 */
    private fun upload(wav: ByteArray): String? {
        val conn = (URL(baseUrl.trimEnd('/') + "/link-pair/v0/voice/transcribe").openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"
            doOutput = true
            connectTimeout = 10_000
            readTimeout = 40_000
            setRequestProperty("Content-Type", "audio/wav")
            setRequestProperty("Accept", "application/json")
        }
        return try {
            conn.outputStream.use { it.write(wav) }
            val code = conn.responseCode
            val text = (if (code in 200..299) conn.inputStream else conn.errorStream)?.bufferedReader()?.use { it.readText() }.orEmpty()
            if (code !in 200..299) {
                val msg = runCatching {
                    Json.parseToJsonElement(text).jsonObject["error"]?.jsonPrimitive?.contentOrNull
                }.getOrNull()
                throw IllegalStateException(msg ?: "Voice transcription failed ($code)")
            }
            Json.parseToJsonElement(text).jsonObject["text"]?.jsonPrimitive?.contentOrNull
        } finally {
            conn.disconnect()
        }
    }

    private companion object {
        /** 16kHz 单声道 16bit PCM，与 Vosk 模型采样率一致。 */
        const val SAMPLE_RATE = 16000
    }
}
