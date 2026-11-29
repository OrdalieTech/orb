package tech.ordalie.orb

import android.content.Intent
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** The phone stays a Mitosis peer without being opened: the system's broadcasts start the service, as the manifest routes them. */
@RunWith(AndroidJUnit4::class)
@Config(sdk = [35])
class OrbServiceTest {
    private val app get() = ApplicationProvider.getApplicationContext<OrbApp>()

    private fun started(action: String): String? {
        app.sendBroadcast(Intent(action).setPackage(app.packageName))
        ShadowLooper.idleMainLooper()
        return shadowOf(app).nextStartedService?.component?.className
    }

    @Test fun aRebootAndAnUpdateBothStartMitosisAgain() {
        assertEquals(OrbService::class.java.name, started(Intent.ACTION_BOOT_COMPLETED))
        // Installing an update ends the process; nothing else would start it until the app is opened.
        assertEquals(OrbService::class.java.name, started(Intent.ACTION_MY_PACKAGE_REPLACED))
        assertNull(started(Intent.ACTION_SCREEN_ON))
    }
}
