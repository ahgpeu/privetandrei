package app.privetandrei

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.icu.util.VersionInfo
import android.net.Uri
import android.os.Build
import android.util.Log
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL

/** The app's own updates from the project's GitHub releases. Android itself refuses an APK signed with another key. */
object Updater {
    private const val RELEASES = "https://github.com/ahgpeu/privetandrei/releases"
    private const val DAY = 86_400_000L

    /** What the screen shows; read by MainActivity's poll. */
    @Volatile var note = "" // the download's progress, or why it failed
    @Volatile var busy = false // downloading
    @Volatile var failed = false // the last download; the browser is offered then
    @Volatile var confirm: Intent? = null // Android's "update this app?", to be opened by a visible screen
    @Volatile private var checking = false

    private fun prefs(ctx: Context) = ctx.getSharedPreferences("update", Context.MODE_PRIVATE)

    /** The newer version found by the last check, if this is not it yet. */
    fun available(ctx: Context): String? = prefs(ctx).getString("latest", null)
        ?.takeIf { VersionInfo.getInstance(it) > VersionInfo.getInstance(BuildConfig.VERSION_NAME) }

    /** Once a day, silently: without an answer it is asked again at the next opening. */
    fun checkDaily(ctx: Context) {
        if (System.currentTimeMillis() - prefs(ctx).getLong("checked", 0) !in 0..DAY) check(ctx) {}
    }

    /** Asks GitHub for the latest release; [done] gets whether it answered, on a background thread. */
    fun check(ctx: Context, done: (Boolean) -> Unit) {
        if (checking) return
        checking = true
        val app = ctx.applicationContext
        Thread {
            val latest = runCatching {
                val c = open("$RELEASES/latest").apply { instanceFollowRedirects = false; requestMethod = "HEAD" }
                c.responseCode // throws without a network; getHeaderField would only say null
                val tag = Regex("""/releases/tag/v(\d+(?:\.\d+)+)$""").find(c.getHeaderField("Location").orEmpty())!!.groupValues[1]
                VersionInfo.getInstance(tag) // throws on numbers it cannot compare
                tag
            }.onFailure { Log.w("VKTP", "update check: $it") }.getOrNull()
            if (latest != null) prefs(app).edit().putString("latest", latest).putLong("checked", System.currentTimeMillis()).apply()
            checking = false
            done(latest != null)
        }.start()
    }

    /** Downloads the version straight into Android's installer, which then asks the user. */
    fun install(ctx: Context, version: String) {
        if (busy) return
        busy = true
        failed = false
        note = "Скачиваем…"
        val app = ctx.applicationContext
        Thread {
            note = try {
                download(app, version)
                "Подтвердите установку"
            } catch (e: Exception) {
                Log.w("VKTP", "update download: $e")
                failed = true
                "Не скачалось. Проверьте интернет и свободное место и попробуйте ещё раз. Или включите VPN и скачайте через браузер."
            }
            busy = false
        }.start()
    }

    /** This app goes around its own VPN, the browser goes through it: the way where GitHub is closed without a VPN. */
    fun browser(ctx: Context) {
        runCatching { ctx.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse("$RELEASES/latest/download/privetandrei.apk"))) } // a phone without a browser
    }

    private fun download(ctx: Context, version: String) {
        val installer = ctx.packageManager.packageInstaller
        installer.mySessions.forEach { runCatching { installer.abandonSession(it.sessionId) } } // what an earlier try left
        val c = open("$RELEASES/download/v$version/privetandrei.apk")
        if (c.responseCode != 200) throw IOException("HTTP ${c.responseCode}")
        val size = c.contentLengthLong
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
        params.setAppPackageName(ctx.packageName)
        if (size > 0) params.setSize(size)
        val id = installer.createSession(params)
        try {
            installer.openSession(id).use { session ->
                session.openWrite("app", 0, size).use { out ->
                    c.inputStream.use { input ->
                        val buf = ByteArray(65_536)
                        var got = 0L
                        while (true) {
                            val n = input.read(buf)
                            if (n < 0) break
                            out.write(buf, 0, n)
                            got += n
                            if (size > 0) note = "Скачиваем · ${got * 100 / size}%"
                        }
                    }
                    session.fsync(out)
                }
                val mutable = if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0 // the installer puts its answer in
                session.commit(PendingIntent.getBroadcast(ctx, id, Intent(ctx, UpdateReceiver::class.java), mutable).intentSender)
            }
        } catch (e: Exception) {
            runCatching { installer.abandonSession(id) }
            throw e
        }
    }

    private fun open(url: String) = (URL(url).openConnection() as HttpURLConnection).apply {
        connectTimeout = 15_000
        readTimeout = 30_000
        setRequestProperty("User-Agent", "privetandrei") // not the phone's model
    }
}

/** The installer's answers. There is none on success: Android replaces the app and ends it. */
class UpdateReceiver : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) {
        when (val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> @Suppress("DEPRECATION") { Updater.confirm = intent.getParcelableExtra(Intent.EXTRA_INTENT) }
            PackageInstaller.STATUS_SUCCESS, PackageInstaller.STATUS_FAILURE_ABORTED -> Updater.note = "" // aborted: the user said no
            else -> {
                Log.w("VKTP", "update install: $status ${intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE)}")
                Updater.note = "Не установилось. Проверьте свободное место и попробуйте ещё раз."
            }
        }
    }
}
