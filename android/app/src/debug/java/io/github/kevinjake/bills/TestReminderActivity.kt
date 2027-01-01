package io.github.kevinjake.bills

import android.app.Activity
import android.app.ActivityManager
import android.app.NotificationManager
import android.os.Bundle
import android.widget.Toast
import java.time.Instant

/**
 * Sets a Reminder for a minute from now and closes the app, to check on a real phone that it
 * comes with the app closed and the server stopped. Opening the app first would sync, and a sync
 * drops a Reminder the server does not know.
 */
class TestReminderActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val allowed = getSystemService(NotificationManager::class.java).areNotificationsEnabled()
        if (allowed) {
            Schedule.add(
                this,
                Reminder("test", Instant.now().plusSeconds(60), getString(R.string.test_reminder_short), getString(R.string.test_body)),
            )
        }
        Toast.makeText(this, if (allowed) R.string.test_set else R.string.test_blocked, Toast.LENGTH_LONG).show()
        finish()
        getSystemService(ActivityManager::class.java).appTasks.forEach { it.finishAndRemoveTask() }
    }
}
