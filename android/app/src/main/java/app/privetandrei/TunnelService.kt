package app.privetandrei

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.Network
import android.net.VpnService
import android.os.Build
import android.os.PowerManager
import android.os.Handler
import android.os.Looper
import app.privetandrei.bridge.Bridge
import org.json.JSONObject
import java.io.File

/** The tunnel: the Go core's proxy first, the VPN interface once its first TURN session is up. */
class TunnelService : VpnService() {
    companion object {
        const val ACTION_STOP = "stop"
        const val EXTRA_SERVER = "server"

        /** What the screen shows; written here, read by MainActivity's poll. */
        @Volatile var status = "Отключено" // the headline
        @Volatile var detail = "" // why it stopped, or what the start is waiting for
        @Volatile var failed = false // the last stop was an error
        @Volatile var running = false
        @Volatile var connected = false
        @Volatile var since = 0L // when it connected (elapsedRealtime)
        @Volatile var networkDown = false
        @Volatile var server = ""
        @Volatile var bypass: Pair<Set<String>, String>? = null // the apps and the sites the interface was brought up without; null while there is none

        fun backupFile(dir: File) = File(dir, "backup.json")
        fun logFile(dir: File) = File(dir, "core.log")

        fun start(ctx: Context, server: String) {
            status = "Подключаемся…"
            detail = ""
            val i = Intent(ctx, TunnelService::class.java).putExtra(EXTRA_SERVER, server)
            if (Build.VERSION.SDK_INT >= 26) ctx.startForegroundService(i) else ctx.startService(i)
        }

        private val switching = Handler(Looper.getMainLooper())

        /** The user's stop: a switch still waiting for its turn is dropped with it. */
        fun stop(ctx: Context) {
            switching.removeCallbacksAndMessages(null)
            ctx.startService(Intent(ctx, TunnelService::class.java).setAction(ACTION_STOP))
        }

        /** Takes a running tunnel over to another server: a full stop, then a start once it is down. The last of several wins. */
        fun switchTo(ctx: Context, server: String) {
            val app = ctx.applicationContext
            stop(app)
            switching.post(object : Runnable {
                override fun run() { if (running) switching.postDelayed(this, 200) else start(app, server) }
            })
        }
    }

    @Volatile private var stopping = false
    private var worker: Thread? = null
    private var netCallback: ConnectivityManager.NetworkCallback? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            shutdown("Отключено", "")
            return START_NOT_STICKY
        }
        if (running) return START_NOT_STICKY
        running = true
        connected = false
        failed = false
        networkDown = false
        stopping = false
        bypass = null
        server = intent?.getStringExtra(EXTRA_SERVER) ?: ""
        goForeground()
        worker = Thread({ connect(server) }, "tunnel-start").also { it.start() }
        return START_NOT_STICKY
    }

    private fun connect(server: String) {
        try {
            status = "Подключаемся…"
            detail = "Готовим подключение"
            logFile(filesDir).takeIf { it.length() > 2_000_000 }?.delete() // start over past 2 MB
            Bridge.setLogFile(logFile(filesDir).path)
            val backup = prepareCalls(server)
            if (stopping) return
            detail = "Запускаем"
            val sites = Store(this).around
            val started = JSONObject(Bridge.start(backup, server, filesDir.path, sites))
            if (stopping) { Bridge.stop(); return } // a stop that ran before the core had started
            watchNetwork() // from the start, as the console's monitor: a change while the first session is awaited counts too
            var waited = 0
            while (!Bridge.waitReady(15_000)) {
                if (stopping) return
                waited += 15
                detail = "Ждём первое соединение · $waited с"
            }
            if (stopping) return
            if (started.getString("mode") == "SRTP-WRAP-A") detail = "Получаем настройки от сервера"
            val cfg = JSONObject(Bridge.provision(30_000))
            if (stopping) return

            val (ip, prefix) = cfg.getString("address").split("/")
            val builder = Builder()
                .setSession(started.getString("server"))
                .addAddress(ip, prefix.toInt())
                .addRoute("0.0.0.0", 0)
                .setMtu(cfg.getInt("mtu"))
                .addDisallowedApplication(packageName) // the core's own sockets go around the tunnel
            val dns = cfg.getJSONArray("dns")
            for (i in 0 until dns.length()) builder.addDnsServer(dns.getString(i))
            val apps = Store(this).bypass
            for (app in apps) try { builder.addDisallowedApplication(app) } catch (e: PackageManager.NameNotFoundException) {} // uninstalled since
            val pfd = builder.establish() ?: throw IllegalStateException("VPN не разрешён (establish вернул null)")
            Bridge.attach(pfd.detachFd().toLong()) // the core owns the descriptor from here
            bypass = apps to sites
            since = android.os.SystemClock.elapsedRealtime()
            connected = true
            status = "Подключено"
            detail = ""
            notify("Подключено: $server")
            watchCall(firstCall(backup))
        } catch (e: Exception) {
            if (!stopping) shutdown("Не подключилось", e.message ?: e.toString(), failed = true)
        }
    }

    /** The app's own calls, checked and refilled by the core; what it made is kept for the next start. */
    private fun prepareCalls(server: String): String {
        val file = backupFile(filesDir)
        val old = file.readText()
        val new = JSONObject(Bridge.prepareCalls(old, server, filesDir.path)).getString("backup")
        if (new != old && file.readText() == old) file.writeText(new) // settings edited meanwhile win: calls are cheap to make again
        return new
    }

    private fun firstCall(backup: String) = JSONObject(backup).getJSONObject("settings").optString("vkLink").substringBefore('\n')

    /** No connection through VK for 90 s with the network there: when the call itself is dead, reconnect through a fresh one. */
    private fun watchCall(call: String) = Thread {
        var idle = 0
        var lost = false // what the notification says
        while (!stopping) {
            try { Thread.sleep(15_000) } catch (e: InterruptedException) { return@Thread }
            val s = runCatching { JSONObject(Bridge.stats()) }.getOrDefault(JSONObject())
            val active = s.optInt("active_conns")
            if (!stopping && lost != (networkDown || active == 0)) {
                lost = !lost
                notify(if (lost) "Связи нет: $server" else "Подключено: $server")
            }
            idle = if (networkDown || active > s.optInt("dion_conns")) 0 else idle + 1
            if (stopping || idle < 6) continue
            idle = 0
            val fresh = runCatching { firstCall(prepareCalls(server)) }.getOrDefault(call) // no answer: the core keeps retrying
            if (stopping || fresh == call) continue
            unwatchNetwork()
            Bridge.stop()
            connected = false
            if (!stopping) connect(server) // starts its own watch
            return@Thread
        }
    }.apply { isDaemon = true; start() }

    /**
     * The physical network's changes, told to the core as the console's monitor tells them.
     * Not registerDefaultNetworkCallback: for this app it reports our own VPN (tun0) once it is up,
     * although our sockets bypass it, so a Wi-Fi switch underneath was never seen and the VPN's
     * own arrival looked like a network change. The best non-VPN internet network is what the core rides.
     */
    private fun watchNetwork() {
        val cm = getSystemService(ConnectivityManager::class.java)
        val cb = object : ConnectivityManager.NetworkCallback() {
            var current: Network? = null
            var seen = false // the first onAvailable is the network we started on, not a change
            override fun onAvailable(network: Network) {
                android.util.Log.i("VKTP", "physical network available: $network (current $current, seen $seen)")
                if (network == current) return
                current = network
                networkDown = false
                if (seen) Bridge.networkChanged(true)
                seen = true
            }
            override fun onLost(network: Network) {
                android.util.Log.i("VKTP", "physical network lost: $network (current $current)")
                if (network != current) return
                current = null
                networkDown = true
                Bridge.networkChanged(false)
            }
        }
        val physical = android.net.NetworkRequest.Builder()
            .addCapability(android.net.NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .addCapability(android.net.NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
            .build()
        if (Build.VERSION.SDK_INT >= 31) cm.registerBestMatchingNetworkCallback(physical, cb, android.os.Handler(mainLooper))
        else cm.requestNetwork(physical, cb)
        netCallback = cb
        // The phone is up again: the core asks its connections at once instead of waiting out their timers.
        registerReceiver(awake, IntentFilter(Intent.ACTION_SCREEN_ON).apply { addAction(PowerManager.ACTION_DEVICE_IDLE_MODE_CHANGED) })
    }

    private val awake = object : BroadcastReceiver() {
        override fun onReceive(ctx: Context, intent: Intent) {
            if (!getSystemService(PowerManager::class.java).isDeviceIdleMode) Bridge.wakeHealthCheck()
        }
    }

    private fun unwatchNetwork() {
        netCallback?.let {
            runCatching { getSystemService(ConnectivityManager::class.java).unregisterNetworkCallback(it) }
            runCatching { unregisterReceiver(awake) }
        }
        netCallback = null
    }

    @Synchronized
    private fun shutdown(finalStatus: String, why: String, failed: Boolean = false) {
        stopping = true
        unwatchNetwork()
        Thread { Bridge.stop() }.apply { start(); join(5_000) }
        running = false
        connected = false
        networkDown = false
        status = finalStatus
        detail = why
        TunnelService.failed = failed
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    override fun onRevoke() = shutdown("Отключено", "Android отключил VPN: скорее всего, включили другое VPN-приложение", failed = true)

    override fun onDestroy() {
        if (running) shutdown("Отключено", "")
        super.onDestroy()
    }

    private fun notification(text: String): Notification {
        if (Build.VERSION.SDK_INT >= 26) getSystemService(NotificationManager::class.java)
            .createNotificationChannel(NotificationChannel("tunnel", "Туннель", NotificationManager.IMPORTANCE_LOW))
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        return (if (Build.VERSION.SDK_INT >= 26) Notification.Builder(this, "tunnel") else Notification.Builder(this))
            .setSmallIcon(R.drawable.ic_mandarin)
            .setContentTitle("privet@ndrei")
            .setContentText(text)
            .setContentIntent(open)
            .setOngoing(true)
            .build()
    }

    private fun notify(text: String) = getSystemService(NotificationManager::class.java).notify(1, notification(text))

    private fun goForeground() {
        val n = notification("Подключаемся: $server")
        if (Build.VERSION.SDK_INT >= 34) startForeground(1, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        else startForeground(1, n)
    }
}
