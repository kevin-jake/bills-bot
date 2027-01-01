package io.github.kevinjake.bills

import android.app.AlarmManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import java.time.Instant

/** Keeps one alarm set for each Reminder the phone holds. */
object Schedule {
    private const val REMIND = "io.github.kevinjake.bills.REMIND"

    /** Takes over what the server says is still to come. */
    @Synchronized
    fun update(context: Context, response: List<Reminder>) {
        val store = Store(context)
        val plan = plan(store.held, response, Instant.now())
        if (plan.cancel.isEmpty() && plan.schedule.isEmpty()) return
        store.held = plan.held
        plan.cancel.forEach { alarms(context).cancel(alarmFor(context, it.id)) }
        plan.schedule.forEach { arm(context, it) }
    }

    /** Adds one Reminder to those held, in place of any with the same id. */
    @Synchronized
    fun add(context: Context, reminder: Reminder) {
        val store = Store(context)
        store.held = store.held.filter { it.id != reminder.id } + reminder
        arm(context, reminder)
    }

    /**
     * Sets every alarm again and shows at once what came due without one. Android drops alarms on
     * a restart, an update and a force stop.
     */
    @Synchronized
    fun restore(context: Context) {
        val store = Store(context)
        val now = Instant.now()
        val (due, ahead) = store.held.partition { it.at <= now }
        ahead.forEach { arm(context, it) }
        if (due.isEmpty()) return
        due.forEach { Notifications.show(context, it) }
        store.held = ahead
        due.forEach { alarms(context).cancel(alarmFor(context, it.id)) }
    }

    /** Shows the Reminder an alarm went off for, unless it was shown, cancelled or moved meanwhile. */
    @Synchronized
    internal fun fire(context: Context, id: String) {
        val store = Store(context)
        val reminder = store.held.find { it.id == id && it.at <= Instant.now() } ?: return
        Notifications.show(context, reminder)
        store.held -= reminder
    }

    private fun arm(context: Context, reminder: Reminder) {
        val alarms = alarms(context)
        val at = reminder.at.toEpochMilli()
        val alarm = alarmFor(context, reminder.id)
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.S || alarms.canScheduleExactAlarms()) {
            alarms.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at, alarm)
        } else {
            alarms.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at, alarm)
        }
    }

    private fun alarms(context: Context) = context.getSystemService(AlarmManager::class.java)

    /** The id is the intent's data, which is what makes Android tell one alarm from another. */
    private fun alarmFor(context: Context, id: String): PendingIntent =
        PendingIntent.getBroadcast(
            context, 0,
            Intent(REMIND, Uri.fromParts("reminder", id, null), context, AlarmReceiver::class.java),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
}

/** Receives the alarms, and the news that Android dropped them: a restart or an app update. */
class AlarmReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        when (intent.action) {
            Intent.ACTION_BOOT_COMPLETED, Intent.ACTION_MY_PACKAGE_REPLACED -> Schedule.restore(context)
            else -> intent.data?.let { Schedule.fire(context, it.schemeSpecificPart) }
        }
    }
}
