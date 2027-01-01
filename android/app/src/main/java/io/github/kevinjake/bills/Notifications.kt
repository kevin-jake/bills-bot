package io.github.kevinjake.bills

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent

/** Shows Reminders, and the one request to sign in again. */
object Notifications {
    private const val CHANNEL = "reminders"
    private const val SIGN_IN = "sign-in"

    fun show(context: Context, reminder: Reminder) =
        post(context, reminder.id, reminder.title, reminder.body, reminder.at.toEpochMilli())

    fun askToSignIn(context: Context) = post(
        context, SIGN_IN,
        context.getString(R.string.sign_in_title), context.getString(R.string.sign_in_text),
        System.currentTimeMillis(),
    )

    fun signedIn(context: Context) = manager(context).cancel(SIGN_IN, 0)

    private fun post(context: Context, tag: String, title: String, text: String, at: Long) {
        val manager = manager(context)
        manager.createNotificationChannel(
            NotificationChannel(CHANNEL, context.getString(R.string.channel), NotificationManager.IMPORTANCE_HIGH)
        )
        val open = PendingIntent.getActivity(
            context, 0,
            Intent(context, MainActivity::class.java)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP),
            PendingIntent.FLAG_IMMUTABLE,
        )
        manager.notify(
            tag, 0,
            Notification.Builder(context, CHANNEL)
                .setSmallIcon(R.drawable.ic_reminder)
                .setColor(context.getColor(R.color.pen))
                .setContentTitle(title)
                .setContentText(text)
                .setStyle(Notification.BigTextStyle().bigText(text))
                .setCategory(Notification.CATEGORY_REMINDER)
                .setWhen(at)
                .setShowWhen(true)
                .setContentIntent(open)
                .setAutoCancel(true)
                .build(),
        )
    }

    private fun manager(context: Context) = context.getSystemService(NotificationManager::class.java)
}
