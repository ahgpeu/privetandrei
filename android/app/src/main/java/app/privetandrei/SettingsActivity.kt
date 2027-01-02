package app.privetandrei

import android.app.StatusBarManager
import android.content.ClipboardManager
import android.content.ComponentName
import android.content.Intent
import android.graphics.drawable.Icon
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.view.Gravity
import android.widget.FrameLayout
import android.text.InputType
import android.view.View
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.Toast
import androidx.appcompat.app.AppCompatActivity
import com.google.android.material.R as M
import com.google.android.material.button.MaterialButton
import com.google.android.material.dialog.MaterialAlertDialogBuilder
import com.google.android.material.materialswitch.MaterialSwitch
import com.google.android.material.textfield.TextInputEditText
import com.google.android.material.textfield.TextInputLayout
import app.privetandrei.bridge.Bridge
import com.google.zxing.client.android.Intents
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions

/** Everything that sets the app up: the servers and their import. */
class SettingsActivity : AppCompatActivity() {
    private val store by lazy { Store(this) }
    private lateinit var body: LinearLayout
    private val scan = registerForActivityResult(ScanContract()) { result ->
        if (result.contents != null) store.applyLink(result.contents, ::render)
        else if (result.originalIntent?.hasExtra(Intents.Scan.MISSING_CAMERA_PERMISSION) == true)
            alert("Нет доступа к камере", "Разрешите его в настройках телефона: «Приложения» → privet@ndrei → «Разрешения».")
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        material()
        super.onCreate(savedInstanceState)
        body = vertical(16)
        val root = vertical().apply {
            addView(toolbar("Настройки", back = true))
            addView(ScrollView(context).apply { addView(body) }, LinearLayout.LayoutParams(MATCH_PARENT, 0, 1f))
        }
        padForBars(root)
        setContentView(root)
    }

    override fun onResume() { super.onResume(); render() } // back from the editor

    private fun render() {
        body.removeAllViews()
        val servers = store.servers()
        val active = store.selected
        val list = vertical()
        for (s in servers) {
            val row = LinearLayout(this).apply {
                gravity = Gravity.CENTER_VERTICAL
                setPadding(dp(16), dp(4), dp(4), dp(4))
                addView(ImageView(context).apply {
                    setImageResource(R.drawable.ic_check)
                    visibility = if (s.name == active) View.VISIBLE else View.INVISIBLE
                    contentDescription = "Выбран"
                }, LinearLayout.LayoutParams(dp(24), dp(24)).apply { marginEnd = dp(12) })
                addView(vertical().apply {
                    addView(text(s.name, M.attr.textAppearanceTitleMedium))
                    addView(text("${modeLabel(s.mode)} · ${s.address}", M.attr.textAppearanceBodySmall, M.attr.colorOnSurfaceVariant))
                }, LinearLayout.LayoutParams(0, WRAP_CONTENT, 1f))
                addView(MaterialButton(context, null, M.attr.materialIconButtonStyle).apply {
                    setIconResource(R.drawable.ic_edit)
                    contentDescription = "Изменить ${s.name}"
                    setOnClickListener { editServer(s.name) }
                })
                addView(MaterialButton(context, null, M.attr.materialIconButtonStyle).apply {
                    setIconResource(R.drawable.ic_delete)
                    contentDescription = "Удалить ${s.name}"
                    setOnClickListener { deleteServer(s.name) }
                })
                tappable { store.use(s); render() }
            }
            list.addView(row)
        }
        if (servers.isEmpty()) body.addView(note("Серверов пока нет. Отсканируйте QR-код или вставьте ссылку, которые вам прислали."))
        else body.addView(fold("servers", "Серверы: ${servers.size}", "Выбран ${active ?: "никакой"}", list))
        body.addView(button("Добавить сервер", tonal = true, ::addServer).apply { setIconResource(R.drawable.ic_add) })

        val ways = store.transports()
        val room = ways.getBoolean("room")
        body.addView(header("Пути к серверу"))
        val known = servers.isNotEmpty() // the numbers are the chosen server's
        body.addView(option("VK", if (known) "Соединений: ${ways.getInt("vkConns")}" else "Через звонки VK", ways.getBoolean("vk"),
            if (known) ({ askConns("vk", "VK", ways.getInt("vkConns"), "От 1 до 120, обычно 30") }) else null) { store.setTransport("vk", it, ::render) })
        body.addView(option("DION", if (room) "Соединений: ${ways.getInt("dionConns")}" else "Сервер не настроен под DION", ways.getBoolean("dion"),
            if (room) ({ askConns("dion", "DION", ways.getInt("dionConns"), "От 1 до 32, обычно 8") }) else null) { store.setTransport("dion", it, ::render) })

        body.addView(header("Мимо VPN"))
        body.addView(option("Белые списки напрямую", "Сбер, Госуслуги, Ozon, Яндекс, VK и другие, что открываются при белых списках, идут мимо VPN. Остальное — через VPN.", store.whitelist) { store.whitelist = it; store.applyBypass() })
        val bypass = store.bypass.count { runCatching { packageManager.getApplicationInfo(it, 0) }.isSuccess } // without the uninstalled
        val sites = store.sites.lines().count { it.isNotBlank() }
        body.addView(card(vertical().apply {
            addView(row("Свои приложения", if (bypass == 0) "нет" else "$bypass") { startActivity(Intent(context, AppsActivity::class.java)) })
            addView(row("Свои сайты", if (sites == 0) "нет" else "$sites") { startActivity(Intent(context, SitesActivity::class.java)) })
        }))

        body.addView(header("Приложение"))
        body.addView(card(vertical().apply {
            addView(row("Кнопка в шторке", "добавить") { addTile() })
            addView(row("Обновления", "проверить", ::checkUpdates))
        }))
        body.addView(fold("about", "О приложении", "Версия ${BuildConfig.VERSION_NAME}, сборка ${BuildConfig.VERSION_CODE}", vertical().apply {
            addView(note("Свободная программа, GPL-3.0, на основе vk-turn-proxy-ios (anton48) и vk-turn-proxy (cacggghp).").apply { setPadding(dp(16), 0, dp(16), dp(4)) })
            addView(row("Авторы и лицензия") { alert("Авторы и лицензия", listOf("NOTICE", "LICENSE", "THIRD_PARTY_LICENSES.txt").joinToString("\n\n") { asset(it) }) })
            if (BuildConfig.SOURCE_URL.isNotEmpty()) addView(row("Исходный код") {
                runCatching { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(BuildConfig.SOURCE_URL))) } // a phone without a browser
            })
        }))
    }

    private val open = mutableSetOf<String>() // the folds the user has opened on this screen

    /** A card that opens and closes at a tap. */
    private fun fold(key: String, title: String, what: String, content: View) = card(vertical().apply {
        val arrow = ImageView(context).apply { setImageResource(R.drawable.ic_drop) }
        val show = {
            content.visibility = if (key in open) View.VISIBLE else View.GONE
            arrow.rotation = if (key in open) 180f else 0f
            arrow.contentDescription = if (key in open) "Свернуть" else "Развернуть"
        }
        addView(LinearLayout(context).apply {
            gravity = Gravity.CENTER_VERTICAL
            setPadding(dp(16), dp(10), dp(16), dp(10))
            addView(vertical().apply {
                addView(text(title, M.attr.textAppearanceTitleMedium))
                addView(text(what, M.attr.textAppearanceBodySmall, M.attr.colorOnSurfaceVariant))
            }, LinearLayout.LayoutParams(0, WRAP_CONTENT, 1f))
            addView(arrow)
            tappable { if (!open.remove(key)) open += key; show() }
        })
        addView(content)
        show()
    })

    /** A line of a card: what it opens, and how things stand there. */
    private fun row(title: String, value: String = "", click: () -> Unit) = LinearLayout(this).apply {
        gravity = Gravity.CENTER_VERTICAL
        minimumHeight = dp(48)
        setPadding(dp(16), dp(8), dp(16), dp(8))
        addView(text(title, M.attr.textAppearanceTitleMedium), LinearLayout.LayoutParams(0, WRAP_CONTENT, 1f))
        addView(text(value, M.attr.textAppearanceBodyMedium, M.attr.colorOnSurfaceVariant))
        tappable(click)
    }

    private fun View.tappable(click: () -> Unit) {
        val ripple = android.util.TypedValue()
        context.theme.resolveAttribute(android.R.attr.selectableItemBackground, ripple, true)
        setBackgroundResource(ripple.resourceId)
        setOnClickListener { click() }
    }

    private fun addServer() {
        MaterialAlertDialogBuilder(this).setTitle("Добавить сервер")
            .setItems(arrayOf("Сканировать QR-код", "Вставить ссылку из буфера", "Ввести адрес и пароль")) { _, i ->
                when (i) {
                    0 -> scan.launch(ScanOptions().setDesiredBarcodeFormats(ScanOptions.QR_CODE).setPrompt("Наведите камеру на QR-код").setBeepEnabled(false).setOrientationLocked(false))
                    1 -> {
                        val clip = getSystemService(ClipboardManager::class.java).primaryClip?.getItemAt(0)?.coerceToText(this)?.toString()
                        if (clip.isNullOrBlank()) Toast.makeText(this, "В буфере обмена ничего нет", Toast.LENGTH_SHORT).show() else store.applyLink(clip, ::render)
                    }
                    else -> editServer("")
                }
            }
            .setNegativeButton("Отмена", null).show()
    }

    private fun checkUpdates() = Updater.check(this) { answered ->
        runOnUiThread {
            if (isDestroyed) return@runOnUiThread
            if (Updater.available(this) != null) finish() // the main screen offers it
            else if (answered) Toast.makeText(this, "У вас последняя версия", Toast.LENGTH_SHORT).show()
            else MaterialAlertDialogBuilder(this).setTitle("Не удалось проверить")
                .setMessage("Попробуйте позже. Или включите VPN и скачайте последнюю версию через браузер. Сейчас у вас ${BuildConfig.VERSION_NAME}.")
                .setPositiveButton("Скачать через браузер") { _, _ -> Updater.browser(this) }
                .setNegativeButton("Закрыть", null).show()
        }
    }

    private fun option(title: String, what: String, on: Boolean, edit: (() -> Unit)? = null, change: (Boolean) -> Unit) = card(LinearLayout(this).apply {
        gravity = Gravity.CENTER_VERTICAL
        setPadding(dp(16), dp(10), dp(12), dp(10))
        addView(vertical().apply {
            addView(text(title, M.attr.textAppearanceTitleMedium))
            addView(text(what, M.attr.textAppearanceBodySmall, M.attr.colorOnSurfaceVariant))
        }, LinearLayout.LayoutParams(0, WRAP_CONTENT, 1f))
        if (edit != null) addView(MaterialButton(context, null, M.attr.materialIconButtonStyle).apply {
            setIconResource(R.drawable.ic_edit)
            contentDescription = "Число соединений через $title"
            setOnClickListener { edit() }
        })
        addView(MaterialSwitch(context).apply {
            isChecked = on
            contentDescription = title
            setOnCheckedChangeListener { _, now -> change(now) }
        })
    })

    private fun askConns(name: String, title: String, now: Int, limits: String) {
        val box = TextInputLayout(this, null, M.attr.textInputOutlinedStyle).apply { hint = "Соединений"; helperText = limits }
        val edit = TextInputEditText(box.context).apply { setText("$now"); inputType = InputType.TYPE_CLASS_NUMBER; selectAll() }
        box.addView(edit)
        MaterialAlertDialogBuilder(this).setTitle("Соединения через $title").setView(FrameLayout(this).apply { setPadding(dp(24), dp(8), dp(24), 0); addView(box) })
            .setPositiveButton("Сохранить") { _, _ -> store.setConns(name, edit.text.toString(), ::render) }
            .setNegativeButton("Отмена", null).show()
    }

    /** Android 13 and newer offers the tile itself; before that only the user can put it there. */
    private fun addTile() {
        val byHand = {
            alert("Кнопка в шторке", "Опустите шторку до конца, нажмите карандаш или «Изменить» и перетащите кнопку privet@ndrei к остальным.")
        }
        if (Build.VERSION.SDK_INT < 33) { byHand(); return }
        getSystemService(StatusBarManager::class.java).requestAddTileService(
            ComponentName(this, TunnelTile::class.java), "privet@ndrei", Icon.createWithResource(this, R.drawable.ic_shield), mainExecutor
        ) { result ->
            when (result) {
                StatusBarManager.TILE_ADD_REQUEST_RESULT_TILE_ADDED -> Toast.makeText(this, "Кнопка добавлена", Toast.LENGTH_SHORT).show()
                StatusBarManager.TILE_ADD_REQUEST_RESULT_TILE_ALREADY_ADDED -> Toast.makeText(this, "Кнопка уже есть в шторке", Toast.LENGTH_SHORT).show()
                StatusBarManager.TILE_ADD_REQUEST_RESULT_TILE_NOT_ADDED -> {} // the user said no
                else -> if (!isDestroyed) byHand()
            }
        }
    }

    private fun asset(name: String) = assets.open(name).bufferedReader().use { it.readText() }

    private fun button(label: String, tonal: Boolean = false, click: () -> Unit) =
        MaterialButton(this, null, if (tonal) M.attr.materialButtonTonalStyle else M.attr.materialButtonOutlinedStyle).apply {
            text = label
            setOnClickListener { click() }
            layoutParams = LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT)
        }

    private fun editServer(name: String) = startActivity(Intent(this, ServerEditActivity::class.java).putExtra(ServerEditActivity.EXTRA_NAME, name))

    private fun deleteServer(name: String) {
        if (TunnelService.running && TunnelService.server == name) { Toast.makeText(this, "Сначала отключитесь от этого сервера", Toast.LENGTH_SHORT).show(); return }
        MaterialAlertDialogBuilder(this).setTitle("Удалить сервер «$name»?")
            .setMessage("Его настройки, включая пароль, будут удалены с телефона.")
            .setPositiveButton("Удалить") { _, _ -> store.edit(done = ::render) { Bridge.deleteServer(store.backup(), name) } }
            .setNegativeButton("Отмена", null).show()
    }
}
