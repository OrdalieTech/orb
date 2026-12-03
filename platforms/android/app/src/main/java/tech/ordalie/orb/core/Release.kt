package tech.ordalie.orb.core

import android.content.*
import androidx.core.content.FileProvider
import java.io.File
import java.net.*
import java.security.MessageDigest
import kotlinx.coroutines.*

/**
 * The app is Orb, so it updates from Orb's GitHub releases like `orb update` does: the release
 * carries `orb_<version>_android_arm64.apk` and its sha256. Android installs it only over an app
 * signed with the same key, so a tampered APK fails twice.
 */
object Release {
    private const val DOWNLOAD = "https://github.com/OrdalieTech/orb/releases/download"
    private const val LATEST_API = "https://api.github.com/repos/OrdalieTech/orb/releases/latest"
    const val SNOOZE_MS = 12L * 60L * 60L * 1000L

    /** Whether [candidate] is a later release than [current] (plain x.y.z; a dev build is always older). */
    fun newer(candidate: String, current: String): Boolean {
        fun parts(v: String) = v.substringBefore('-').split('.').map { it.toIntOrNull() ?: 0 }.let { it + List(3 - it.size.coerceAtMost(3)) { 0 } }
        val (a, b) = parts(candidate) to parts(current)
        return (0 until 3).firstOrNull { a[it] != b[it] }?.let { a[it] > b[it] } ?: false
    }

    /** Returns whichever of [a] and [b] is the newer non-empty release string. */
    fun newest(a: String, b: String): String = when {
        a.isEmpty() -> b
        b.isEmpty() -> a
        newer(a, b) -> a
        else -> b
    }

    /** True when the user should be encouraged to update to [latest] from [current] at [nowMs]. */
    fun shouldRemind(latest: String, current: String, skippedVer: String, snoozeUntilMs: Long, nowMs: Long): Boolean {
        if (latest.isEmpty() || !newer(latest, current)) return false
        if (skippedVer == latest && snoozeUntilMs > nowMs) return false
        return true
    }

    /** Queries GitHub's latest release endpoint directly so Android doesn't wait on a stale cache. */
    suspend fun fetchLatest(): String? = withContext(Dispatchers.IO) {
        runCatching {
            val c = URL(LATEST_API).openConnection() as HttpURLConnection
            c.connectTimeout = 10_000; c.readTimeout = 10_000
            c.setRequestProperty("Accept", "application/vnd.github+json")
            c.setRequestProperty("User-Agent", "orb-android")
            try {
                if (c.responseCode != 200) return@runCatching null
                val body = c.inputStream.use { it.readBytes().decodeToString() }
                org.json.JSONObject(body).optString("tag_name").trim().removePrefix("v").ifEmpty { null }
            } finally { c.disconnect() }
        }.getOrNull()
    }

    /** Downloads and verifies the release's APK, then hands it to Android's installer once [shown]
     *  returns (Android doesn't let an app in the background open the installer). */
    suspend fun install(context: Context, version: String, shown: suspend () -> Unit = {}) {
        val name = "orb_${version}_android_arm64.apk"
        val file = withContext(Dispatchers.IO) {
            val apk = fetch("$DOWNLOAD/v$version/$name")
            val want = fetch("$DOWNLOAD/v$version/$name.sha256").decodeToString().trim().substringBefore(' ')
            val got = MessageDigest.getInstance("SHA-256").digest(apk).joinToString("") { "%02x".format(it) }
            check(got == want) { "the downloaded app failed its checksum" }
            File(context.cacheDir, "updates").apply { mkdirs(); listFiles()?.forEach(File::delete) }.resolve(name).apply { writeBytes(apk) }
        }
        shown()
        val uri = FileProvider.getUriForFile(context, context.packageName + ".updates", file)
        context.startActivity(Intent(Intent.ACTION_VIEW).setDataAndType(uri, "application/vnd.android.package-archive")
            .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK))
    }
}

/** GET over HTTPS, the whole body; Orb's releases and the Linux come from GitHub. */
fun fetch(url: String): ByteArray {
    val c = URL(url).openConnection() as HttpURLConnection
    c.connectTimeout = 15_000; c.readTimeout = 120_000
    c.setRequestProperty("User-Agent", "orb-android")
    try {
        check(c.responseCode == 200) { "GitHub returned ${c.responseCode} for ${url.substringAfterLast('/')}" }
        return c.inputStream.use { it.readBytes() }
    } finally { c.disconnect() }
}
