package io.github.kevinjake.bills

import android.content.Context

/** What the app keeps on the phone. */
class Store(context: Context) {
    private val prefs = context.getSharedPreferences("bills", Context.MODE_PRIVATE)

    /** Where the server is, such as `https://bills.example.com`, or null before the first launch is done. */
    var server: String?
        get() = prefs.getString("server", null)
        set(value) = prefs.edit().putString("server", value).apply()

    /** The Reminders not shown yet. Use it through [Schedule], which keeps the alarms in step. */
    var held: List<Reminder>
        get() = prefs.getString("held", null)?.let(::parseReminders).orEmpty()
        // Written before going on, because an alarm whose Reminder is not held shows nothing.
        set(value) { prefs.edit().putString("held", writeReminders(value)).commit() }

    /** Whether the phone has been told to sign in again since it last synced. */
    var toldToSignIn by Flag("told_to_sign_in")
    var askedForNotifications by Flag("asked_for_notifications")
    var askedAboutBattery by Flag("asked_about_battery")

    private inner class Flag(private val key: String) {
        operator fun getValue(store: Store, property: Any?) = prefs.getBoolean(key, false)
        operator fun setValue(store: Store, property: Any?, value: Boolean) =
            prefs.edit().putBoolean(key, value).apply()
    }
}
