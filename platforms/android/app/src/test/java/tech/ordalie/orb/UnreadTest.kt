package tech.ordalie.orb

import android.app.NotificationManager
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.annotation.Config
import tech.ordalie.orb.core.Entry
import tech.ordalie.orb.ui.dotted

/** Finished answers (DESIGN.md): a dot on the rows, and the count of what waits on the launcher's badge through the alerts. */
@RunWith(AndroidJUnit4::class)
@Config(sdk = [35])
class UnreadTest {
    private val app get() = ApplicationProvider.getApplicationContext<OrbApp>()
    private val nm get() = app.getSystemService(NotificationManager::class.java)
    private fun entry(key: String, tab: String = "", state: String = "done", unread: Int = 0) =
        Entry(key, key, "mac", "/w", 0, false, state == "asking", tab, false, true, state = state, unread = unread)
    private fun numbers() = nm.activeNotifications.filter { it.notification.channelId == OrbService.ALERTS }
        .associate { it.notification.extras.getString(OrbService.TAB) to it.notification.number }

    @Test fun theDotIsForAnswersOutOfSightNotForQuestions() {
        assertTrue(dotted(2, asks = false))
        assertFalse(dotted(0, asks = false))
        // A question keeps its red `now` and no dot; the conversation showing has none.
        assertFalse(dotted(1, asks = true))
        assertFalse(dotted(1, asks = false, shown = true))
    }

    @Test fun theBadgeCountsEachConversationWaitingOnce() {
        val entries = listOf(entry("a", unread = 2), entry("b", state = "asking"), entry("c", state = "asking", unread = 1), entry("d"), entry("e", tab = "t-e"))
        assertEquals(3, badge(entries))
        // An alert comes before Home counts its conversation: it counts already.
        assertEquals(4, badge(entries, alerting = "t-e"))
        assertEquals(3, badge(entries, alerting = "t-zz"))
        assertEquals(0, badge(emptyList()))
    }

    @Test fun alertsCarryTheCountAndASeenConversationTakesItsAlert() {
        channels(app)
        assertTrue(nm.getNotificationChannel(OrbService.ALERTS).canShowBadge())
        assertFalse("the service's note would badge the icon for good", nm.getNotificationChannel(OrbService.CHANNEL).canShowBadge())
        // Launchers add the alerts' numbers up for the badge: one each, so two in all.
        alert(app, "t1", "Rate limiter refactor · MacBook Pro", "Finished", 1)
        alert(app, "t2", "Postgres index migration · MacBook Pro", "Run it on staging?", 2)
        assertEquals(mapOf("t1" to 1, "t2" to 1), numbers())
        // A third conversation waits with no alert (it answered on another device): the newest alert carries it.
        val two = listOf("k1" to "t1", "k2" to "t2")
        val three = two + ("k9" to "")
        syncAlerts(app, two, three)
        assertEquals(setOf("t1", "t2"), numbers().keys)
        assertEquals(3, numbers().values.sum())
        // An alert says the count with the others, at once.
        alert(app, "t3", "CSM · This phone", "Finished", 4)
        assertEquals(mapOf("t1" to 1, "t2" to 1, "t3" to 2), numbers())
        // Home not yet counting it, it is not taken for seen; then Home counts it.
        syncAlerts(app, three, three)
        assertEquals(setOf("t1", "t2", "t3"), numbers().keys)
        val four = three + ("k3" to "t3")
        syncAlerts(app, three, four)
        assertEquals(4, numbers().values.sum())
        // One seen: its alert goes and the badge says three.
        syncAlerts(app, four, four.drop(1))
        assertEquals(setOf("t2", "t3"), numbers().keys)
        assertEquals(3, numbers().values.sum())
        // All seen: no alert, so no badge.
        syncAlerts(app, four.drop(1), emptyList())
        assertEquals(emptyMap<String?, Int>(), numbers())
    }
}
