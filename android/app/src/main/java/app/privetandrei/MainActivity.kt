package app.privetandrei

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Intent
import android.content.res.ColorStateList
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.view.Gravity
import android.view.View
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.core.view.doOnNextLayout
import com.google.android.material.R as M
import androidx.appcompat.R as A
import com.google.android.material.bottomnavigation.BottomNavigationView
import com.google.android.material.button.MaterialButton
import com.google.android.material.dialog.MaterialAlertDialogBuilder
import com.google.android.material.materialswitch.MaterialSwitch
import app.privetandrei.bridge.Bridge
import org.json.JSONObject
import java.io.RandomAccessFile

/** Two tabs: the tunnel's state with the connect button, and the core's log. Everything to set up is in Settings. */
class MainActivity : AppCompatActivity() {
    private val store by lazy { Store(this) }
    private val ui = Handler(Looper.getMainLooper())

    private lateinit var mode: android.view.MenuItem
    private lateinit var statusPage: View
    private lateinit var logPage: View
    private lateinit var serverName: TextView
    private lateinit var serverSub: TextView
    private lateinit var power: MaterialButton
    private lateinit var powerLabel: TextView
    private lateinit var headline: TextView
    private lateinit var detail: TextView
    private lateinit var ways: View
    private lateinit var connsTitle: TextView
    private var expanded = false // the simple mode's counts, opened by a tap
    private lateinit var vk: Way
    private lateinit var dion: Way
    private val statValues = mutableListOf<TextView>()
    private lateinit var update: View
    private lateinit var updateTitle: TextView
    private lateinit var updateNote: TextView
    private lateinit var updateButton: MaterialButton
    private lateinit var updateBrowser: MaterialButton
    private lateinit var hint: View
    private lateinit var hintText: TextView
    private lateinit var logText: TextView
    private lateinit var logScroll: ScrollView
    private var lastActive = SystemClock.elapsedRealtime() // when a connection was last seen, or there was no tunnel to watch

    private val vpnConsent = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) {
        if (it.resultCode == RESULT_OK) startTunnel()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        material()
        super.onCreate(savedInstanceState)
        val bar = toolbar("privet@ndrei", back = false).apply {
            mode = menu.add(0, 1, 0, "Расширенный режим").setIcon(R.drawable.ic_tune).apply { setShowAsAction(android.view.MenuItem.SHOW_AS_ACTION_ALWAYS) }
            menu.add(0, 2, 1, "Настройки").setIcon(R.drawable.ic_settings).setShowAsAction(android.view.MenuItem.SHOW_AS_ACTION_ALWAYS)
            setOnMenuItemClickListener {
                if (it.itemId == 1) { store.advanced = !store.advanced; showStatus() }
                else startActivity(Intent(this@MainActivity, SettingsActivity::class.java))
                true
            }
        }
        statusPage = buildStatusPage()
        logPage = buildLogPage().apply { visibility = View.GONE }
        val pages = FrameLayout(this).apply { addView(statusPage); addView(logPage) }
        val nav = BottomNavigationView(this).apply {
            menu.add(0, 1, 0, "Состояние").setIcon(R.drawable.ic_shield)
            menu.add(0, 2, 1, "Лог").setIcon(R.drawable.ic_log)
            setOnItemSelectedListener { item ->
                statusPage.visibility = if (item.itemId == 1) View.VISIBLE else View.GONE
                logPage.visibility = if (item.itemId == 2) View.VISIBLE else View.GONE
                if (item.itemId == 2) { showLog(); logScroll.post { logScroll.scrollTo(0, logText.height) } }
                true
            }
        }
        val root = vertical().apply {
            addView(bar)
            addView(pages, LinearLayout.LayoutParams(MATCH_PARENT, 0, 1f))
            addView(nav)
        }
        // the bottom bar paints under the navigation bar itself; the rest stays clear of the status bar
        androidx.core.view.ViewCompat.setOnApplyWindowInsetsListener(root) { v, insets ->
            val b = insets.getInsets(androidx.core.view.WindowInsetsCompat.Type.systemBars())
            v.setPadding(b.left, b.top, b.right, 0)
            insets
        }
        setContentView(root)
        showStatus() // the notification prompt holds onResume back: the first screen is seen behind it

        if (Build.VERSION.SDK_INT >= 33) requestPermissions(arrayOf(android.Manifest.permission.POST_NOTIFICATIONS), 0)
        intent?.data?.let { store.applyLink(it.toString()) { refresh.run() } }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        intent.data?.let { store.applyLink(it.toString()) { refresh.run() } }
    }

    override fun onResume() { super.onResume(); store.applyBypass(); Updater.checkDaily(this); ui.post(refresh) } // applyBypass: the list was left by the Home button
    override fun onPause() { super.onPause(); ui.removeCallbacks(refresh) }

    private fun buildStatusPage(): View {
        val col = vertical(16)
        updateTitle = text("", M.attr.textAppearanceTitleMedium)
        updateNote = text("", M.attr.textAppearanceBodyMedium, M.attr.colorOnSurfaceVariant)
        updateButton = MaterialButton(this, null, M.attr.materialButtonTonalStyle).apply {
            text = "Обновить"
            setOnClickListener { Updater.available(context)?.let { Updater.install(context, it) }; showStatus() }
        }
        updateBrowser = MaterialButton(this, null, M.attr.materialButtonOutlinedStyle).apply {
            text = "Скачать через браузер"
            setOnClickListener { Updater.browser(context) }
        }
        update = card(vertical(16).apply {
            addView(updateTitle); addView(updateNote)
            addView(updateButton, LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT).apply { topMargin = dp(8) })
            addView(updateBrowser, LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT))
        }).also { col.addView(it) }

        // the server: tap to pick another
        serverName = text("", M.attr.textAppearanceTitleLarge).bold()
        serverSub = text("", M.attr.textAppearanceBodyMedium, M.attr.colorOnSurfaceVariant)
        val serverRow = LinearLayout(this).apply {
            gravity = Gravity.CENTER_VERTICAL
            setPadding(dp(16), dp(12), dp(12), dp(12))
            addView(vertical().apply {
                addView(text("Сервер", M.attr.textAppearanceLabelMedium, M.attr.colorOnSurfaceVariant))
                addView(serverName); addView(serverSub)
            }, LinearLayout.LayoutParams(0, WRAP_CONTENT, 1f))
            addView(ImageView(context).apply { setImageResource(R.drawable.ic_drop) })
        }
        col.addView(card(serverRow).apply { setOnClickListener { pickServer() } })

        power = MaterialButton(this).apply {
            setIconResource(R.drawable.ic_power)
            iconSize = dp(56)
            iconPadding = 0
            iconGravity = MaterialButton.ICON_GRAVITY_TEXT_START
            insetTop = 0; insetBottom = 0
            cornerRadius = dp(80)
            contentDescription = "Подключить"
            setOnClickListener { onPower() }
        }
        col.addView(power, LinearLayout.LayoutParams(dp(160), dp(160)).apply { gravity = Gravity.CENTER_HORIZONTAL; topMargin = dp(12) })
        powerLabel = text("", M.attr.textAppearanceLabelLarge).apply { gravity = Gravity.CENTER; setPadding(0, dp(8), 0, 0) }
        col.addView(powerLabel)

        headline = text("", M.attr.textAppearanceHeadlineSmall).apply { gravity = Gravity.CENTER; setPadding(0, dp(12), 0, 0) }
        detail = text("", M.attr.textAppearanceBodyMedium, M.attr.colorOnSurfaceVariant).apply { gravity = Gravity.CENTER; setPadding(dp(8), dp(4), dp(8), dp(12)) }
        col.addView(headline); col.addView(detail)

        // the numbers, two by two
        val grid = vertical(12)
        listOf("Соединения" to "Время", "Отправлено" to "Получено").forEach { (a, b) ->
            grid.addView(LinearLayout(this).apply {
                for (title in listOf(a, b)) addView(vertical(4).apply {
                    addView(text(title, M.attr.textAppearanceLabelMedium, M.attr.colorOnSurfaceVariant).also { it.gravity = Gravity.CENTER; if (title == "Соединения") connsTitle = it })
                    addView(text("—", M.attr.textAppearanceTitleLarge).also { it.gravity = Gravity.CENTER; it.fontFeatureSettings = "tnum"; statValues += it }) // digits of one width: no jitter as they count
                }, LinearLayout.LayoutParams(0, WRAP_CONTENT, 1f))
            })
        }
        vk = Way("vk", "VK")
        dion = Way("dion", "DION")
        ways = card(vertical().apply { addView(grid); addView(vk.row); addView(dion.row) })
            .apply { setOnClickListener { expanded = !expanded; showStatus() } }
            .also { col.addView(it); (it.layoutParams as LinearLayout.LayoutParams).topMargin = dp(4) }

        // what is missing before it can connect
        hintText = text("", M.attr.textAppearanceBodyMedium)
        hint = card(vertical(16).apply {
            addView(hintText)
            addView(MaterialButton(context, null, M.attr.materialButtonTonalStyle).apply {
                text = "Открыть настройки"
                setOnClickListener { startActivity(Intent(this@MainActivity, SettingsActivity::class.java)) }
            }, LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT).apply { topMargin = dp(8) })
        }).also { col.addView(it) }
        return ScrollView(this).apply { addView(col) }
    }

    /** One way to the server under the total: its name, how many connections go through it, its switch. */
    private inner class Way(private val key: String, name: String) {
        private val trouble = text("", M.attr.textAppearanceBodySmall, M.attr.colorOnSurfaceVariant)
        private val count = text("", M.attr.textAppearanceTitleMedium).apply { fontFeatureSettings = "tnum" }
        private val switch = MaterialSwitch(this@MainActivity).apply {
            contentDescription = name
            // a click, not a change: showStatus moves it too, back again when the last way was refused
            setOnClickListener { store.setTransport(key, isChecked, ::showStatus) }
        }
        val row = LinearLayout(this@MainActivity).apply {
            gravity = Gravity.CENTER_VERTICAL
            setPadding(dp(16), 0, dp(16), 0)
            addView(vertical().apply {
                addView(text(name, M.attr.textAppearanceTitleMedium)); addView(trouble)
            }, LinearLayout.LayoutParams(0, WRAP_CONTENT, 1f))
            addView(count)
            addView(switch, LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT).apply { marginStart = dp(16) })
        }

        fun show(advanced: Boolean, on: Boolean, running: Boolean, conns: Int, problem: String) {
            row.visibility = if (advanced || expanded) View.VISIBLE else View.GONE
            row.minimumHeight = dp(if (advanced) 0 else 40)
            switch.visibility = if (advanced) View.VISIBLE else View.GONE
            switch.isChecked = on
            count.text = if (!on && !advanced) "выключен" else if (running && on) "$conns" else ""
            trouble.text = problem
            trouble.visibility = if (on && conns == 0 && problem.isNotEmpty()) View.VISIBLE else View.GONE
        }
    }

    private fun buildLogPage(): View {
        logText = TextView(this).apply {
            textSize = 11f
            typeface = android.graphics.Typeface.MONOSPACE
            setTextIsSelectable(true)
            setPadding(dp(12), dp(8), dp(12), dp(8))
        }
        logScroll = ScrollView(this).apply { addView(logText) }
        val buttons = LinearLayout(this).apply {
            setPadding(dp(12), dp(4), dp(12), 0)
            addView(MaterialButton(context, null, M.attr.materialButtonOutlinedStyle).apply {
                text = "Копировать"
                setOnClickListener {
                    getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText("privet@ndrei log", logTail(200_000)))
                    Toast.makeText(context, "Лог скопирован", Toast.LENGTH_SHORT).show()
                }
            })
            addView(MaterialButton(context, null, M.attr.materialButtonOutlinedStyle).apply {
                text = "Поделиться"
                setOnClickListener {
                    // shortcut: the last 200 KB as text, not the file (no FileProvider); enough for a report
                    startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain")
                        .putExtra(Intent.EXTRA_SUBJECT, "privet@ndrei: лог").putExtra(Intent.EXTRA_TEXT, logTail(200_000)), "Поделиться логом"))
                }
            }, LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT).apply { marginStart = dp(8) })
            addView(View(context), LinearLayout.LayoutParams(0, 0, 1f))
            addView(MaterialButton(context, null, M.attr.materialIconButtonStyle).apply {
                setIconResource(R.drawable.ic_delete)
                contentDescription = "Очистить лог"
                setOnClickListener {
                    MaterialAlertDialogBuilder(context).setTitle("Очистить лог?")
                        .setPositiveButton("Очистить") { _, _ -> clearLog() }
                        .setNegativeButton("Отмена", null).show()
                }
            })
        }
        return vertical().apply {
            addView(buttons)
            addView(logScroll, LinearLayout.LayoutParams(MATCH_PARENT, 0, 1f))
        }
    }

    private val refresh = object : Runnable {
        override fun run() {
            showStatus()
            Updater.confirm?.let { Updater.confirm = null; startActivity(it) }
            if (logPage.visibility == View.VISIBLE) showLog()
            ui.postDelayed(this, 1000)
        }
    }

    private fun showStatus() {
        val running = TunnelService.running
        val all = store.servers()
        val current = if (running) all.firstOrNull { it.name == TunnelService.server } else all.firstOrNull { it.name == store.selected }
        serverName.text = current?.name ?: "Нет сервера"
        serverSub.text = current?.let { "${modeLabel(it.mode)} · ${it.address}" } ?: "Добавьте сервер в настройках"

        val on = TunnelService.connected
        val s = if (running) runCatching { JSONObject(Bridge.stats()) }.getOrDefault(JSONObject()) else JSONObject()
        val now = SystemClock.elapsedRealtime()
        if (!on || s.optInt("active_conns") > 0) lastActive = now
        val lost = on && (TunnelService.networkDown || now - lastActive > 5_000)
        powerLabel.text = if (running) "Отключить" else "Подключить"
        power.contentDescription = powerLabel.text
        val (bg, fg) = when {
            on && !lost -> A.attr.colorPrimary to M.attr.colorOnPrimary
            running -> M.attr.colorSecondaryContainer to M.attr.colorOnSecondaryContainer
            else -> M.attr.colorSurfaceContainerHighest to M.attr.colorOnSurfaceVariant
        }
        power.backgroundTintList = ColorStateList.valueOf(color(bg))
        power.iconTint = ColorStateList.valueOf(color(fg))

        headline.text = if (lost) "Связи нет" else TunnelService.status
        headline.setTextColor(color(if (TunnelService.failed && !running) A.attr.colorError else if (on && !lost) A.attr.colorPrimary else M.attr.colorOnSurface))
        detail.text = if (lost) "Туннель восстановится сам. Если это надолго, проверьте интернет." else TunnelService.detail

        val advanced = store.advanced
        mode.title = if (advanced) "Простой режим" else "Расширенный режим"
        androidx.core.view.MenuItemCompat.setIconTintList(mode, ColorStateList.valueOf(color(if (advanced) A.attr.colorPrimary else M.attr.colorOnSurfaceVariant)))
        ways.visibility = if (running || advanced && current != null) View.VISIBLE else View.GONE
        ways.isClickable = !advanced
        connsTitle.text = if (advanced) "Соединения" else if (expanded) "Соединения ▴" else "Соединения ▾"
        val t = store.transports()
        val viaDion = s.optInt("dion_conns")
        vk.show(advanced, t.getBoolean("vk"), running, s.optInt("active_conns") - viaDion, "")
        dion.show(advanced, t.getBoolean("dion"), running, viaDion, when {
            !t.getBoolean("room") -> "Сервер не настроен под DION"
            on && s.optString("dion_error").isNotEmpty() -> "Не отвечает"
            else -> ""
        })
        // zeros while off, in the advanced mode: the switches below must not jump when the button is pressed
        statValues[0].text = "${s.optInt("active_conns")}" // total_conns counts every one opened so far, not the goal
        statValues[1].text = if (on) duration((now - TunnelService.since) / 1000) else "—"
        statValues[2].text = bytes(s.optLong("tx_bytes"))
        statValues[3].text = bytes(s.optLong("rx_bytes"))

        val newer = Updater.available(this)
        update.visibility = if (newer != null) View.VISIBLE else View.GONE
        updateTitle.text = "Доступна версия $newer"
        updateNote.text = Updater.note.ifEmpty { if (running) "Серверы и настройки сохранятся. Приложение закроется. Откройте его снова и включите VPN." else "Серверы и настройки сохранятся. Приложение закроется. Откройте его снова." }
        updateButton.isEnabled = !Updater.busy
        updateBrowser.visibility = if (Updater.failed) View.VISIBLE else View.GONE

        val missing = when {
            running -> null
            all.isEmpty() -> "Нет ни одного сервера. Добавьте сервер (адрес и пароль) или вставьте ссылку в настройках."
            else -> null
        }
        hint.visibility = if (missing != null) View.VISIBLE else View.GONE
        hintText.text = missing ?: ""
    }

    private fun showLog() {
        val atBottom = !logScroll.canScrollVertically(1)
        val t = logTail(32_768)
        if (logText.text.toString() != t) {
            logText.text = t
            if (atBottom) logText.doOnNextLayout { logScroll.scrollTo(0, logText.height) } // follow the end unless the user scrolled up
        }
    }

    /** Emptied, not deleted: a running core keeps the file open and appends to it. */
    private fun clearLog() {
        val f = TunnelService.logFile(filesDir)
        if (f.exists()) RandomAccessFile(f, "rw").use { it.setLength(0) }
        showLog()
    }

    private fun logTail(max: Long): String {
        val f = TunnelService.logFile(filesDir)
        if (!f.exists()) return ""
        RandomAccessFile(f, "r").use { r ->
            val n = minOf(r.length(), max)
            r.seek(r.length() - n)
            return ByteArray(n.toInt()).also { r.readFully(it) }.toString(Charsets.UTF_8).let { if (n < r.length()) it.substringAfter('\n') else it }
        }
    }

    private fun pickServer() {
        val all = store.servers()
        if (all.isEmpty()) { startActivity(Intent(this, SettingsActivity::class.java)); return }
        val labels = all.map { "${it.name}\n${modeLabel(it.mode)} · ${it.address}" }.toTypedArray()
        MaterialAlertDialogBuilder(this).setTitle("Сервер")
            .setSingleChoiceItems(labels, all.indexOfFirst { it.name == store.selected }) { d, i -> store.use(all[i]); d.dismiss(); showStatus() }
            .setNegativeButton("Отмена", null).show()
    }

    private fun onPower() {
        if (TunnelService.running) {
            TunnelService.stop(this)
            return
        }
        if (store.selected == null) { startActivity(Intent(this, SettingsActivity::class.java)); return }
        val consent = VpnService.prepare(this)
        if (consent != null) vpnConsent.launch(consent) else startTunnel()
    }

    private fun startTunnel() {
        val name = store.selected ?: return
        store.selected = name
        TunnelService.start(this, name)
        showStatus()
    }

    private fun duration(sec: Long) = if (sec >= 3600) "%d:%02d:%02d".format(sec / 3600, sec / 60 % 60, sec % 60) else "%d:%02d".format(sec / 60, sec % 60)

    private fun bytes(b: Long) = when {
        b >= 1_000_000_000 -> "%.2f ГБ".format(b / 1e9)
        b >= 1_000_000 -> "%.1f МБ".format(b / 1e6)
        else -> "%d КБ".format(b / 1000)
    }
}
