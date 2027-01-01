package io.github.kevinjake.bills

import android.content.Context
import android.webkit.CookieManager
import androidx.work.Constraints
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.NetworkType
import androidx.work.PeriodicWorkRequest
import androidx.work.WorkManager
import androidx.work.Worker
import androidx.work.WorkerParameters
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.util.concurrent.TimeUnit

class Answer(val status: Int, val body: String)

/** Asks [url] once, without following a redirect. The body is only read from a 200. */
@Throws(IOException::class)
fun fetch(url: String, cookie: String? = null): Answer {
    val connection = URL(url).openConnection() as HttpURLConnection
    try {
        connection.connectTimeout = 10_000
        connection.readTimeout = 20_000
        connection.instanceFollowRedirects = false
        connection.useCaches = false
        if (cookie != null) connection.setRequestProperty("Cookie", cookie)
        val status = connection.responseCode
        val body = if (status == 200) connection.inputStream.bufferedReader().use { it.readText() } else ""
        return Answer(status, body)
    } finally {
        connection.disconnect()
    }
}

enum class Synced { YES, SIGNED_OUT, UNREACHABLE, NOT_UNDERSTOOD }

/** Brings the Reminders on the phone up to date. Anything but a good answer leaves them alone. */
object Sync {
    /** Call it off the main thread. One at a time, so that an older answer never lands last. */
    @Synchronized
    fun run(context: Context, server: String): Synced {
        val answer = try {
            fetch("$server/api/reminders", CookieManager.getInstance().getCookie(server))
        } catch (_: IOException) {
            return Synced.UNREACHABLE
        }
        if (answer.status == 401) return Synced.SIGNED_OUT
        val reminders = if (answer.status == 200) parseReminders(answer.body) else null
        if (reminders == null) return Synced.NOT_UNDERSTOOD

        Schedule.update(context, reminders)
        Store(context).toldToSignIn = false
        Notifications.signedIn(context)
        SyncWorker.keepRunning(context)
        return Synced.YES
    }
}

/** Syncs a few times a day without the app being opened. */
class SyncWorker(context: Context, parameters: WorkerParameters) : Worker(context, parameters) {
    override fun doWork(): Result {
        val store = Store(applicationContext)
        val server = store.server ?: return Result.success()
        Schedule.restore(applicationContext)
        if (Sync.run(applicationContext, server) == Synced.SIGNED_OUT && !store.toldToSignIn) {
            Notifications.askToSignIn(applicationContext)
            store.toldToSignIn = true
        }
        // A sync that failed waits for the next turn: the phone holds weeks of Reminders.
        return Result.success()
    }

    companion object {
        fun keepRunning(context: Context) {
            WorkManager.getInstance(context).enqueueUniquePeriodicWork(
                "sync",
                ExistingPeriodicWorkPolicy.KEEP,
                PeriodicWorkRequest.Builder(SyncWorker::class.java, 6, TimeUnit.HOURS)
                    .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                    .build(),
            )
        }
    }
}
