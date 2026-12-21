package tech.ordalie.orb

import android.Manifest
import android.app.*
import android.content.*
import android.content.pm.ServiceInfo
import android.os.Bundle
import android.service.notification.StatusBarNotification
import androidx.compose.runtime.snapshotFlow
import kotlinx.coroutines.*
import tech.ordalie.orb.core.Entry
import tech.ordalie.orb.ui.hasRequestedPermission

/** Keeps the core and its Mitosis alive while the screen is off; the notification is the lock-screen slot. */
class OrbService : Service() {
    private var watch: Job? = null
    private var waits: Job? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val rt = runtime
        rt.start()
        channels(this)
        val useFgs = hasRequestedPermission(this, Manifest.permission.FOREGROUND_SERVICE_SPECIAL_USE)
        if (useFgs) {
            startForeground(1, note("starting"), ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
            watch?.cancel()
            watch = rt.scope.launch {
                snapshotFlow { rt.view.state.summary }.collect { getSystemService(NotificationManager::class.java).notify(1, note(it)) }
            }
        }
        rt.onAlert = { tab, title, text -> alert(this, tab, title, text, badge(rt.view.home.entries, tab)) }
        // As conversations are seen, their alerts go and the others' count drops with the badge.
        waits?.cancel()
        waits = rt.scope.launch {
            var was = emptyList<Pair<String, String>>()
            snapshotFlow { rt.view.home.entries.filter { it.waiting() }.map { it.key to it.tab } }.collect { syncAlerts(this@OrbService, was, it); was = it }
        }
        return START_STICKY
    }

    private fun note(text: String): Notification = Notification.Builder(this, CHANNEL)
        .setSmallIcon(R.drawable.ic_ordalie).setContentTitle("Orb · " + runtime.orb.device).setContentText(text)
        .setOngoing(true).setOnlyAlertOnce(true).setCategory(Notification.CATEGORY_SERVICE)
        .setContentIntent(PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE))
        .build()

    override fun onDestroy() { watch?.cancel(); waits?.cancel(); super.onDestroy() }
    override fun onBind(intent: Intent?) = null

    /**
     * Starts the service after a reboot, and after an update (installing one ends the process, and
     * nothing restarts it until the app is opened); only the system sends either, and both may
     * start a foreground service from the background.
     */
    class Boot : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            if ((intent.action == Intent.ACTION_BOOT_COMPLETED || intent.action == Intent.ACTION_MY_PACKAGE_REPLACED) &&
                hasRequestedPermission(context, Manifest.permission.FOREGROUND_SERVICE_SPECIAL_USE))
                context.startForegroundService(Intent(context, OrbService::class.java))
        }
    }

    companion object { const val CHANNEL = "service"; const val ALERTS = "alerts"; const val TAB = "tab" }
}

/** A conversation waiting for you (DESIGN.md, "Finished answers"): an answer finished out of sight, or a question. */
fun Entry.waiting() = unread > 0 || state == "asking"

/** The app's badge: the conversations waiting, each once, [alerting] among them (its alert comes before Home counts it). */
fun badge(entries: List<Entry>, alerting: String? = null) = entries.count { it.waiting() || it.tab == alerting }

/**
 * The service's note never badges the icon (it is always there), the alerts do. The service's
 * first channel badged and a channel keeps that once made, so it goes and a new one takes its place.
 */
internal fun channels(context: Context) = context.getSystemService(NotificationManager::class.java).run {
    runCatching { deleteNotificationChannel("orb") }
    createNotificationChannels(listOf(
        NotificationChannel(OrbService.CHANNEL, "Orb", NotificationManager.IMPORTANCE_LOW).apply { setShowBadge(false) },
        NotificationChannel(OrbService.ALERTS, "Conversations", NotificationManager.IMPORTANCE_HIGH).apply { setShowBadge(true) },
    ))
}

/**
 * A conversation off screen finished a turn or asks something: it says so once. Launchers badge
 * the icon with the sum of the alerts' numbers, so with the [count] of conversations waiting the
 * others say one each and this one the rest.
 */
internal fun alert(context: Context, tab: String, title: String, text: String, count: Int) {
    val nm = context.getSystemService(NotificationManager::class.java)
    // Read before posting: a notification posted shows in the list a moment later.
    val others = alerts(nm).filter { it.id != tab.hashCode() }
    val open = PendingIntent.getActivity(context, tab.hashCode(), Intent(context, MainActivity::class.java).putExtra(OrbService.TAB, tab)
        .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    nm.notify(tab.hashCode(), Notification.Builder(context, OrbService.ALERTS)
        .setSmallIcon(R.drawable.ic_ordalie).setContentTitle(title).setContentText(text).setNumber(maxOf(1, count - others.size))
        .addExtras(Bundle().apply { putString(OrbService.TAB, tab) })
        .setAutoCancel(true).setCategory(Notification.CATEGORY_MESSAGE).setContentIntent(open).build())
    others.forEach { renumber(context, nm, it, 1) }
}

/**
 * The waiting conversations went from [was] to [now] (key to tab): the alert of each one seen goes,
 * and the rest add up to the new count, quietly, the newest carrying what has no alert of its own.
 * Only what stopped waiting is seen, so an alert that comes before Home counts its conversation is
 * never taken for seen.
 */
internal fun syncAlerts(context: Context, was: List<Pair<String, String>>, now: List<Pair<String, String>>) {
    val nm = context.getSystemService(NotificationManager::class.java)
    val keys = now.mapTo(HashSet()) { it.first }
    val seen = was.filter { it.first !in keys && it.second.isNotEmpty() }.mapTo(HashSet()) { it.second }
    val (gone, kept) = alerts(nm).partition { it.notification.extras.getString(OrbService.TAB).orEmpty() in seen }
    gone.forEach { nm.cancel(it.id) }
    kept.sortedBy { it.notification.`when` }.forEachIndexed { i, n -> renumber(context, nm, n, if (i == kept.lastIndex) maxOf(1, now.size - kept.lastIndex) else 1) }
}

private fun alerts(nm: NotificationManager) = nm.activeNotifications.filter { it.notification.channelId == OrbService.ALERTS }

/** Gives a showing alert another number without alerting again. */
private fun renumber(context: Context, nm: NotificationManager, n: StatusBarNotification, number: Int) {
    if (n.notification.number != number) nm.notify(n.id, Notification.Builder.recoverBuilder(context, n.notification).setNumber(number).setOnlyAlertOnce(true).build())
}
