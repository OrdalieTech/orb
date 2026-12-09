package tech.ordalie.orb

import android.app.Application
import android.content.Context
import androidx.compose.runtime.*
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.first
import tech.ordalie.orb.core.*
import tech.ordalie.orb.ui.initPictureCache

/**
 * The app's whole model: this phone's Orb setup, and the view of every conversation on Mitosis,
 * this phone's own included (`orb app`). What only a phone has — its Linux, its updates, being on
 * screen or not — lives here; the rest is the view's.
 */
class Runtime(context: Context) {
    val orb = Orb(context)
    val scope = MainScope()
    /** What happened out of sight: a turn ending, a question arriving. The service turns it into a notification. */
    var onAlert: (tab: String, title: String, text: String) -> Unit = { _, _, _ -> }
    // The conversations followed off screen each hold their rows: the heap decides how many (one per 48 MB, up to 8).
    val view by lazy { View(scope, orb, (java.lang.Runtime.getRuntime().maxMemory() / (48L shl 20)).toInt().coerceIn(1, 8)) { tab, title, text -> onAlert(tab, title, text) } }
    /** Whether the app is on screen; a conversation shown there needs no notification. */
    var visible by mutableStateOf(false)
    /** A conversation a notification asked to show. */
    var show by mutableStateOf<String?>(null)

    /** This app's Orb version. */
    val version: String = context.packageManager.getPackageInfo(context.packageName, 0).versionName ?: "0.0.0-dev"
    /** Newest release discovered directly from GitHub, merged with view.state.latest via [effectiveLatest]. */
    var latestRelease by mutableStateOf("")
    var checkingUpdates by mutableStateOf(false)
    var updateCheckNote by mutableStateOf("")
    private var lastUpdateCheckMs = 0L

    val effectiveLatest: String get() = Release.newest(latestRelease, view.state.latest)

    private var started = false
    fun start() {
        if (started) return
        started = true
        scope.launch {
            snapshotFlow { visible }.collect { v ->
                view.visible(v)
                if (v) checkForUpdates(force = false)
            }
        }
        scope.launch { withContext(Dispatchers.IO) { orb.seed() }; setupLinux() }
        scope.launch {
            val offlineBackoffs = longArrayOf(2L * 60_000L, 10L * 60_000L, 30L * 60_000L)
            var offlineAttempt = 0
            while (isActive) {
                snapshotFlow { visible }.first { it }
                checkForUpdates(force = false)
                val waitMs = if (effectiveLatest.isEmpty()) {
                    offlineBackoffs[offlineAttempt.coerceAtMost(offlineBackoffs.lastIndex)].also { offlineAttempt++ }
                } else {
                    offlineAttempt = 0
                    30L * 60_000L
                }
                delay(waitMs)
            }
        }
    }

    /** Checks GitHub directly (and nudges Mitosis view) for a newer Orb release. */
    fun checkForUpdates(force: Boolean = false) {
        if (checkingUpdates) return
        val now = System.currentTimeMillis()
        if (!force && effectiveLatest.isNotEmpty() && now - lastUpdateCheckMs < 15L * 60_000L) return
        checkingUpdates = true
        lastUpdateCheckMs = now
        if (force) updateCheckNote = "checking…"
        if (view.state.up) view.send("version.check")
        scope.launch {
            val found = Release.fetchLatest()
            checkingUpdates = false
            if (!found.isNullOrEmpty()) {
                latestRelease = Release.newest(latestRelease, found)
            }
            if (force) {
                val lat = effectiveLatest
                updateCheckNote = when {
                    lat.isNotEmpty() && Release.newer(lat, version) -> "Orb $lat available"
                    lat.isNotEmpty() -> "up to date ($lat)"
                    else -> "could not reach GitHub"
                }
            }
        }
    }

    /** The first start installs the Linux in the background (a failed one again on a tap); Orbs started after it run there. */
    fun setupLinux() = scope.launch {
        if (orb.linux.ready || !orb.linux.install()) return@launch
        withContext(Dispatchers.IO) { orb.seed() }
        view.restart()
    }
}

class OrbApp : Application() {
    val runtime by lazy { Runtime(this) }

    // The Orb starts with the process, beside the first frame rather than after it.
    override fun onCreate() { super.onCreate(); initPictureCache(this); Thread { runtime.view }.start() }
}

val Context.runtime get() = (applicationContext as OrbApp).runtime
