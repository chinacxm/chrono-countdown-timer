package com.countdown.timer

import android.annotation.SuppressLint
import android.app.Activity
import android.app.PictureInPictureParams
import android.content.Context
import android.content.res.Configuration
import android.graphics.Color
import android.os.Build
import android.os.Bundle
import android.os.SystemClock
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.VibratorManager
import android.speech.tts.TextToSpeech
import android.util.Rational
import android.view.WindowManager
import android.webkit.JavascriptInterface
import android.webkit.WebChromeClient
import android.webkit.WebView
import android.webkit.WebViewClient
import org.json.JSONObject
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.HttpURLConnection
import java.net.InetAddress
import java.net.URL
import java.util.Locale
import kotlin.math.roundToLong

class MainActivity : Activity(), TextToSpeech.OnInitListener {

    private lateinit var webView: WebView
    private var tts: TextToSpeech? = null
    private var ttsReady = false
    @Volatile
    private var monitoringActive = false

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)

        tts = TextToSpeech(this, this)

        webView = WebView(this).apply {
            setBackgroundColor(Color.parseColor("#0b1120"))
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.mediaPlaybackRequiresUserGesture = false
            settings.allowFileAccess = true
            webViewClient = WebViewClient()
            webChromeClient = WebChromeClient()
            addJavascriptInterface(AndroidBridge(), "AndroidNTP")
        }

        setContentView(webView)
        webView.loadUrl("file:///android_asset/index.html")
    }

    override fun onInit(status: Int) {
        if (status == TextToSpeech.SUCCESS) {
            val res = tts?.setLanguage(Locale.SIMPLIFIED_CHINESE)
            ttsReady = res != TextToSpeech.LANG_MISSING_DATA && res != TextToSpeech.LANG_NOT_SUPPORTED
            tts?.setSpeechRate(1.15f)
        }
    }

    override fun onUserLeaveHint() {
        super.onUserLeaveHint()
        if (monitoringActive) {
            enterPipInternal()
        }
    }

    override fun onPictureInPictureModeChanged(isInPictureInPictureMode: Boolean, newConfig: Configuration) {
        super.onPictureInPictureModeChanged(isInPictureInPictureMode, newConfig)
        webView.evaluateJavascript(
            "window.__setPipCompact && window.__setPipCompact(${isInPictureInPictureMode});",
            null
        )
    }

    private fun enterPipInternal(): Boolean {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val params = PictureInPictureParams.Builder()
                .setAspectRatio(Rational(16, 10))
                .build()
            return enterPictureInPictureMode(params)
        }
        return false
    }

    override fun onDestroy() {
        tts?.stop()
        tts?.shutdown()
        webView.destroy()
        super.onDestroy()
    }

    private inner class AndroidBridge {

        @JavascriptInterface
        fun queryNtpJson(source: String, customTarget: String): String {
            return queryBySource(source, customTarget).toString()
        }

        @JavascriptInterface
        fun enterPip(): Boolean {
            var ok = false
            runOnUiThread {
                ok = enterPipInternal()
            }
            return Build.VERSION.SDK_INT >= Build.VERSION_CODES.O || ok
        }

        @JavascriptInterface
        fun setMonitoringState(active: Boolean) {
            monitoringActive = active
        }

        @JavascriptInterface
        fun setKeepScreenOn(enable: Boolean) {
            runOnUiThread {
                if (enable) {
                    window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
                } else {
                    window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
                }
            }
        }

        @JavascriptInterface
        fun speak(text: String) {
            if (!ttsReady || text.isBlank()) return
            runOnUiThread {
                tts?.speak(text, TextToSpeech.QUEUE_FLUSH, null, "countdown_${System.currentTimeMillis()}")
            }
        }

        @JavascriptInterface
        fun vibrate(patternCsv: String) {
            val vibrator: Vibrator = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                val mgr = getSystemService(Context.VIBRATOR_MANAGER_SERVICE) as VibratorManager
                mgr.defaultVibrator
            } else {
                @Suppress("DEPRECATION")
                getSystemService(Context.VIBRATOR_SERVICE) as Vibrator
            }
            if (!vibrator.hasVibrator()) return

            val parts = patternCsv.split(",").mapNotNull { it.trim().toLongOrNull() }.filter { it >= 0 }
            if (parts.isEmpty()) return

            val timings = LongArray(parts.size + 1)
            timings[0] = 0L
            for (i in parts.indices) {
                timings[i + 1] = parts[i]
            }

            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                vibrator.vibrate(VibrationEffect.createWaveform(timings, -1))
            } else {
                @Suppress("DEPRECATION")
                vibrator.vibrate(timings, -1)
            }
        }
    }

    private data class NtpSample(
        val host: String,
        val offsetMs: Double,
        val rttMs: Double,
        val serverNowMs: Double
    )

    private fun queryHttpDate(targetUrl: String, label: String): JSONObject? {
        return try {
            val t0Wall = System.currentTimeMillis() / 1000.0
            val t0Mono = SystemClock.elapsedRealtimeNanos()
            val conn = (URL(targetUrl).openConnection() as HttpURLConnection).apply {
                requestMethod = "HEAD"
                connectTimeout = 2500
                readTimeout = 2500
                instanceFollowRedirects = true
            }
            conn.connect()
            val dateMs = conn.date
            val rttSec = (SystemClock.elapsedRealtimeNanos() - t0Mono) / 1e9
            conn.disconnect()
            if (dateMs <= 0L) return null
            val t4Wall = t0Wall + rttSec
            val estServerSec = (dateMs / 1000.0) + 0.5 + (rttSec / 2.0)
            val offsetMs = (estServerSec - t4Wall) * 1000.0
            val nowMs = System.currentTimeMillis().toDouble() + offsetMs
            JSONObject().apply {
                put("host", targetUrl)
                put("label", label)
                put("source", "http")
                put("offset_ms", (offsetMs * 100.0).roundToLong() / 100.0)
                put("rtt_ms", (rttSec * 100000.0).roundToLong() / 100.0)
                put("server_now_ms", (nowMs * 100.0).roundToLong() / 100.0)
            }
        } catch (_: Exception) {
            null
        }
    }

    private fun queryBySource(source: String, customTarget: String): JSONObject {
        val src = source.trim().lowercase(Locale.US)
        val custom = customTarget.trim()

        if (src == "custom" && custom.isNotEmpty()) {
            if (custom.startsWith("http://", ignoreCase = true) || custom.startsWith("https://", ignoreCase = true)) {
                queryHttpDate(custom, "自定义 HTTP")?.let { return it }
            } else {
                var best: NtpSample? = null
                for (attempt in 0 until 2) {
                    try {
                        val sample = querySntp(custom, 2000)
                        if (best == null || sample.rttMs < best.rttMs) best = sample
                    } catch (_: Exception) {
                        break
                    }
                }
                val chosen = best
                if (chosen != null) {
                    val nowMs = System.currentTimeMillis().toDouble() + chosen.offsetMs
                    return JSONObject().apply {
                        put("host", chosen.host)
                        put("label", "自定义 NTP (${chosen.host})")
                        put("source", "sntp")
                        put("offset_ms", (chosen.offsetMs * 100.0).roundToLong() / 100.0)
                        put("rtt_ms", (chosen.rttMs * 100.0).roundToLong() / 100.0)
                        put("server_now_ms", (nowMs * 100.0).roundToLong() / 100.0)
                    }
                }
            }
        }

        if (src == "http") {
            queryHttpDate("https://www.baidu.com", "HTTP Date (百度)")?.let { return it }
            queryHttpDate("https://www.aliyun.com", "HTTP Date (阿里云)")?.let { return it }
        }

        if (src == "system" || src == "local") {
            return JSONObject().apply {
                put("host", "local")
                put("label", "手机系统时钟")
                put("source", "local")
                put("offset_ms", 0.0)
                put("rtt_ms", 0.0)
                put("server_now_ms", System.currentTimeMillis().toDouble())
            }
        }

        val allServers = listOf(
            Triple("aliyun", "ntp.aliyun.com", "阿里云 NTP"),
            Triple("tencent", "ntp.tencent.com", "腾讯云 NTP"),
            Triple("pool", "cn.pool.ntp.org", "中国 NTP Pool"),
            Triple("windows", "time.windows.com", "Windows NTP")
        )
        val candidates = if (src.isEmpty() || src == "auto") {
            allServers
        } else {
            allServers.filter { it.first == src || it.second == src }
        }

        for ((_, host, label) in candidates) {
            var best: NtpSample? = null
            for (attempt in 0 until 2) {
                try {
                    val sample = querySntp(host, 1800)
                    if (best == null || sample.rttMs < best.rttMs) {
                        best = sample
                    }
                } catch (_: Exception) {
                    break
                }
            }
            val chosen = best
            if (chosen != null) {
                val nowMs = System.currentTimeMillis().toDouble() + chosen.offsetMs
                return JSONObject().apply {
                    put("host", chosen.host)
                    put("label", label)
                    put("source", "sntp")
                    put("offset_ms", (chosen.offsetMs * 100.0).roundToLong() / 100.0)
                    put("rtt_ms", (chosen.rttMs * 100.0).roundToLong() / 100.0)
                    put("server_now_ms", (nowMs * 100.0).roundToLong() / 100.0)
                }
            }
        }

        val fallbackNow = System.currentTimeMillis().toDouble()
        return JSONObject().apply {
            put("host", "local")
            put("label", "手机系统时钟（离线）")
            put("source", "local")
            put("offset_ms", 0.0)
            put("rtt_ms", 0.0)
            put("server_now_ms", fallbackNow)
        }
    }

    private fun querySntp(host: String, timeoutMs: Int): NtpSample {
        val ntpEpochDelta = 2208988800.0
        val buffer = ByteArray(48)
        buffer[0] = 0x23 // LI=0, VN=4, Mode=3 (client)

        DatagramSocket().use { socket ->
            socket.soTimeout = timeoutMs
            val address = InetAddress.getByName(host)
            val request = DatagramPacket(buffer, buffer.size, address, 123)
            val response = DatagramPacket(buffer, buffer.size)

            val t1WallSec = System.currentTimeMillis() / 1000.0
            val t1MonoNs = SystemClock.elapsedRealtimeNanos()
            socket.send(request)
            socket.receive(response)
            val t4MonoNs = SystemClock.elapsedRealtimeNanos()

            val rttSec = (t4MonoNs - t1MonoNs) / 1e9
            val t4WallSec = t1WallSec + rttSec

            val t2 = readNtpTimestampSec(buffer, 32, ntpEpochDelta)
            val t3 = readNtpTimestampSec(buffer, 40, ntpEpochDelta)

            val offsetSec = ((t2 - t1WallSec) + (t3 - t4WallSec)) / 2.0
            val serverAtT4Ms = (t4WallSec + offsetSec) * 1000.0

            return NtpSample(
                host = host,
                offsetMs = offsetSec * 1000.0,
                rttMs = rttSec * 1000.0,
                serverNowMs = serverAtT4Ms
            )
        }
    }

    private fun readUint32(buf: ByteArray, offset: Int): Long {
        return ((buf[offset].toLong() and 0xFF) shl 24) or
            ((buf[offset + 1].toLong() and 0xFF) shl 16) or
            ((buf[offset + 2].toLong() and 0xFF) shl 8) or
            (buf[offset + 3].toLong() and 0xFF)
    }

    private fun readNtpTimestampSec(buf: ByteArray, offset: Int, epochDelta: Double): Double {
        val sec = readUint32(buf, offset).toDouble()
        val frac = readUint32(buf, offset + 4).toDouble()
        return (sec - epochDelta) + (frac / 4294967296.0)
    }
}
