package io.github.kevinjake.bills

import android.Manifest
import android.annotation.SuppressLint
import android.app.Activity
import android.app.AlertDialog
import android.app.DownloadManager
import android.content.ActivityNotFoundException
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.net.http.SslError
import android.os.Build
import android.os.Bundle
import android.os.Environment
import android.os.PowerManager
import android.provider.Settings
import android.security.NetworkSecurityPolicy
import android.view.View
import android.webkit.CookieManager
import android.webkit.RenderProcessGoneDetail
import android.webkit.SslErrorHandler
import android.webkit.URLUtil
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Button
import android.widget.EditText
import android.widget.TextView
import android.widget.Toast
import java.io.IOException
import java.net.UnknownHostException
import java.util.concurrent.Executors
import javax.net.ssl.SSLException

/**
 * Shows the server's pages, and a screen of its own for the two things no page can say: where the
 * server is, and that it cannot be reached.
 */
class MainActivity : Activity() {
    private lateinit var store: Store
    private lateinit var web: WebView
    private lateinit var panel: View
    private lateinit var title: TextView
    private lateinit var text: TextView
    private lateinit var form: View
    private lateinit var address: EditText
    private lateinit var problem: TextView
    private lateinit var go: Button
    private lateinit var change: Button

    private val background = Executors.newSingleThreadExecutor()
    private var fileChosen: ValueCallback<Array<Uri>>? = null

    /** Whether the page being opened failed. Android finishes loading such a page all the same. */
    private var failed = false
    private var pageShown = false
    private var asking = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.main)
        store = Store(this)
        web = findViewById(R.id.web)
        panel = findViewById(R.id.panel)
        title = findViewById(R.id.title)
        text = findViewById(R.id.text)
        form = findViewById(R.id.form)
        address = findViewById(R.id.address)
        problem = findViewById(R.id.problem)
        go = findViewById(R.id.go)
        change = findViewById(R.id.change)
        address.setOnEditorActionListener { _, _, _ -> go.isEnabled && go.performClick() }
        change.setOnClickListener { askForAddress() }
        setUpWeb()

        if (store.server == null) askForAddress() else openBoard()
    }

    override fun onStart() {
        super.onStart()
        background.execute { Schedule.restore(applicationContext) }
        sync()
    }

    /** A tap on a Reminder while the app is open. What is on the screen may be days old. */
    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        if (intent.action == null && store.server != null) openBoard()
    }

    override fun onDestroy() {
        background.shutdown()
        web.destroy()
        super.onDestroy()
    }

    @Deprecated("Android 13 has a newer way, but this one still works everywhere")
    override fun onBackPressed() {
        when {
            form.isShown && store.server != null -> showUnreachable()
            !panel.isShown && web.canGoBack() -> web.goBack()
            else -> @Suppress("DEPRECATION") super.onBackPressed()
        }
    }

    // The app's own screen

    private fun askForAddress() {
        showPanel(getString(R.string.address_title), getString(R.string.address_text), R.string.address_go)
        form.visibility = View.VISIBLE
        change.visibility = View.GONE
        problem.text = ""
        address.setText(store.server.orEmpty())
        go.setOnClickListener { tryAddress() }
    }

    private fun tryAddress() {
        val server = try {
            normaliseAddress(
                address.text.toString(),
                httpAllowed = NetworkSecurityPolicy.getInstance().isCleartextTrafficPermitted,
            )
        } catch (e: BadAddress) {
            problem.setText(e.why)
            return
        }
        problem.text = ""
        go.isEnabled = false
        go.setText(R.string.address_checking)
        background.execute {
            val why = whyNotBills(server)
            onScreen {
                if (why != null) {
                    go.isEnabled = true
                    go.setText(R.string.address_go)
                    problem.text = getString(why, server)
                } else {
                    store.server = server
                    showPage()
                    openBoard()
                    sync()
                }
            }
        }
    }

    /** Returns null when a Bills server answers at [server], or else the sentence that says why not. */
    private fun whyNotBills(server: String): Int? =
        try {
            val answer = fetch("$server/healthz")
            if (answer.status == 200 && answer.body.trim() == "ok") null else R.string.address_other
        } catch (_: UnknownHostException) {
            R.string.address_unknown
        } catch (_: SSLException) {
            R.string.address_untrusted
        } catch (_: IOException) {
            R.string.address_silent
        }

    private fun showUnreachable() {
        failed = true
        web.stopLoading()
        showPanel(
            getString(R.string.unreachable_title),
            getString(R.string.unreachable_text, store.server),
            R.string.unreachable_retry,
        )
        form.visibility = View.GONE
        change.visibility = View.VISIBLE
        go.setOnClickListener {
            go.isEnabled = false
            go.setText(R.string.unreachable_trying)
            openBoard()
            sync()
        }
    }

    private fun showPanel(heading: String, explanation: String, button: Int) {
        pageShown = false
        title.text = heading
        text.text = explanation
        go.setText(button)
        go.isEnabled = true
        panel.visibility = View.VISIBLE
        web.visibility = View.INVISIBLE
    }

    // The server's pages

    private fun openBoard() {
        failed = false
        pageShown = false
        web.loadUrl("${store.server}/")
    }

    private fun showPage() {
        web.visibility = View.VISIBLE
        panel.visibility = View.GONE
    }

    private fun isOurs(url: Uri): Boolean =
        try {
            normaliseAddress(url.toString(), httpAllowed = true) == store.server
        } catch (_: BadAddress) {
            false
        }

    @SuppressLint("SetJavaScriptEnabled") // Only the household's own server is ever shown.
    private fun setUpWeb() {
        web.setBackgroundColor(getColor(R.color.desk))
        web.settings.javaScriptEnabled = true
        web.settings.domStorageEnabled = true
        web.settings.allowFileAccess = false
        web.webViewClient = Pages()
        web.webChromeClient = object : WebChromeClient() {
            override fun onShowFileChooser(
                view: WebView, callback: ValueCallback<Array<Uri>>, params: FileChooserParams,
            ): Boolean {
                fileChosen?.onReceiveValue(null)
                fileChosen = callback
                // The intent Android offers for this names only the first of the accepted types.
                val choose = Intent(Intent.ACTION_GET_CONTENT)
                    .addCategory(Intent.CATEGORY_OPENABLE)
                    .setType("*/*")
                    .putExtra(Intent.EXTRA_MIME_TYPES, params.acceptTypes.filter { '/' in it }.ifEmpty { listOf("*/*") }.toTypedArray())
                try {
                    @Suppress("DEPRECATION") startActivityForResult(choose, CHOOSE_FILE)
                } catch (_: ActivityNotFoundException) {
                    fileChosen = null
                    say(getString(R.string.no_app))
                    return false
                }
                return true
            }
        }
        web.setDownloadListener { url, _, disposition, type, _ ->
            val name = URLUtil.guessFileName(url, disposition, type)
            val request = DownloadManager.Request(Uri.parse(url))
                .addRequestHeader("Cookie", CookieManager.getInstance().getCookie(url).orEmpty())
                .setMimeType(type)
                .setNotificationVisibility(DownloadManager.Request.VISIBILITY_VISIBLE_NOTIFY_COMPLETED)
                .setDestinationInExternalPublicDir(Environment.DIRECTORY_DOWNLOADS, name)
            getSystemService(DownloadManager::class.java).enqueue(request)
            say(getString(R.string.download_started, name))
        }
    }

    @Deprecated("The replacement needs a library")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode != CHOOSE_FILE) return
        fileChosen?.onReceiveValue(WebChromeClient.FileChooserParams.parseResult(resultCode, data))
        fileChosen = null
    }

    private inner class Pages : WebViewClient() {
        override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
            if (isOurs(request.url)) return false
            if (request.url.scheme in setOf("http", "https", "mailto", "tel")) {
                try {
                    startActivity(Intent(Intent.ACTION_VIEW, request.url))
                } catch (_: ActivityNotFoundException) {
                    say(getString(R.string.no_app))
                }
            }
            return true
        }

        override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
            if (request.isForMainFrame) showUnreachable()
        }

        /** A proxy answers for a server that is down, with a page that is empty or its own. */
        override fun onReceivedHttpError(view: WebView, request: WebResourceRequest, response: WebResourceResponse) {
            if (request.isForMainFrame && response.statusCode > 500) showUnreachable()
        }

        override fun onReceivedSslError(view: WebView, handler: SslErrorHandler, error: SslError) {
            handler.cancel()
            showUnreachable()
        }

        override fun onPageFinished(view: WebView, url: String) {
            if (failed || !isOurs(Uri.parse(url))) return
            pageShown = true
            showPage()
            CookieManager.getInstance().flush()
            sync()
        }

        /** Android took the page's memory back. Not answering this would end the whole app. */
        override fun onRenderProcessGone(view: WebView, detail: RenderProcessGoneDetail): Boolean {
            recreate()
            return true
        }
    }

    // Reminders

    private fun sync() {
        val server = store.server ?: return
        background.execute {
            val synced = Sync.run(applicationContext, server)
            onScreen {
                when (synced) {
                    Synced.YES -> askForPermissions()
                    // The page would keep trying for minutes before it says so itself.
                    Synced.UNREACHABLE -> if (!pageShown && !form.isShown) showUnreachable()
                    Synced.SIGNED_OUT, Synced.NOT_UNDERSTOOD -> Unit
                }
            }
        }
    }

    /** Asks for what Reminders need, one question at a time and each only once. */
    private fun askForPermissions() {
        if (asking) return
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU && !store.askedForNotifications &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            asking = true
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), ASK_FOR_NOTIFICATIONS)
            return
        }
        if (store.askedAboutBattery ||
            getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(packageName)
        ) return
        asking = true
        val answered = {
            asking = false
            store.askedAboutBattery = true
        }
        AlertDialog.Builder(this)
            .setTitle(R.string.battery_title)
            .setMessage(R.string.battery_text)
            .setPositiveButton(R.string.battery_go) { _, _ -> answered(); exemptFromBatteryOptimisation() }
            .setNegativeButton(R.string.battery_skip) { _, _ -> answered() }
            .setOnCancelListener { answered() }
            .show()
    }

    @SuppressLint("BatteryLife") // Reminders that come on time are what the app is for.
    private fun exemptFromBatteryOptimisation() {
        try {
            startActivity(
                Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:$packageName"))
            )
        } catch (_: ActivityNotFoundException) {
            say(getString(R.string.no_app))
        }
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<String>, grantResults: IntArray) {
        if (requestCode != ASK_FOR_NOTIFICATIONS) return
        asking = false
        // Empty means the question was interrupted, not answered.
        if (grantResults.isEmpty()) return
        store.askedForNotifications = true
        askForPermissions()
    }

    /** Runs [action] on the main thread, unless the activity is gone by then. */
    private fun onScreen(action: () -> Unit) = runOnUiThread { if (!isDestroyed) action() }

    private fun say(words: String) = Toast.makeText(this, words, Toast.LENGTH_LONG).show()

    private companion object {
        const val CHOOSE_FILE = 1
        const val ASK_FOR_NOTIFICATIONS = 2
    }
}
