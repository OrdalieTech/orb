package tech.ordalie.orb

import android.Manifest
import android.content.Intent
import android.net.Uri
import android.os.*
import android.provider.OpenableColumns
import android.view.KeyEvent
import android.view.RoundedCorner
import androidx.activity.*
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.*
import java.io.File
import tech.ordalie.orb.ui.*

class MainActivity : ComponentActivity() {
    private val cites = mutableStateListOf<String>()
    private val shared = mutableStateOf<String?>(null)
    /** The keyboard shortcuts, which [App] sets: seen before any view, they work wherever the focus is. */
    private var shortcut: (KeyEvent) -> Boolean = { false }

    /** Cited documents are copied where the core works, so every Orb tool can read them. */
    private val pick = registerForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris -> uris.forEach(::cite) }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        // Asked only while missing: a request starts the system's permission screen over this one, granted or not.
        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != android.content.pm.PackageManager.PERMISSION_GRANTED) requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 0)
        if (hasRequestedPermission(this, Manifest.permission.FOREGROUND_SERVICE_SPECIAL_USE)) {
            startForegroundService(Intent(this, OrbService::class.java))
        } else {
            startService(Intent(this, OrbService::class.java))
        }
        receive(intent)
        val corner = if (Build.VERSION.SDK_INT >= 31) windowManager.currentWindowMetrics.windowInsets.getRoundedCorner(RoundedCorner.POSITION_BOTTOM_LEFT)?.radius ?: 0 else 0
        setContent { OrbTheme(corner) { App(runtime, cites, { pick.launch(arrayOf("*/*")) }, shared) { shortcut = it } } }
    }

    // Access to the phone's files may have just been granted in Settings: show them to the Linux.
    override fun onResume() { super.onResume(); runtime.orb.linux.linkStorage() }

    override fun dispatchKeyEvent(e: KeyEvent) = shortcut(e) || super.dispatchKeyEvent(e)

    override fun onNewIntent(intent: Intent) { super.onNewIntent(intent); receive(intent) }
    override fun onStart() { super.onStart(); runtime.visible = true }
    override fun onStop() { runtime.visible = false; super.onStop() }

    private fun receive(intent: Intent?) {
        // Read as any text: an app sharing styled text (ShareCompat's setText) puts a CharSequence, which getStringExtra drops.
        if (intent?.action == Intent.ACTION_SEND) shared.value = intent.getCharSequenceExtra(Intent.EXTRA_TEXT)?.toString()
        if (intent?.action == Intent.ACTION_VIEW) shared.value = intent.dataString
        intent?.getStringExtra(OrbService.TAB)?.let { runtime.show = it }
    }

    private fun cite(uri: Uri) {
        val name = contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
            if (c.moveToFirst()) c.getString(0) else null
        }?.replace('/', '_') ?: "document"
        val file = File(runtime.orb.cwd, "cites/$name").apply { parentFile?.mkdirs() }
        contentResolver.openInputStream(uri)?.use { input -> file.outputStream().use(input::copyTo) }
        cites += "cites/$name"
    }
}
