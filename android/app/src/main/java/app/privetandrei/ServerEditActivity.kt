package app.privetandrei

import android.content.ClipData
import android.content.ClipboardManager
import android.os.Bundle
import android.text.InputType
import android.view.View
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import androidx.appcompat.app.AppCompatActivity
import androidx.core.widget.doAfterTextChanged
import com.google.android.material.R as M
import com.google.android.material.button.MaterialButton
import com.google.android.material.checkbox.MaterialCheckBox
import com.google.android.material.dialog.MaterialAlertDialogBuilder
import com.google.android.material.textfield.TextInputEditText
import com.google.android.material.textfield.TextInputLayout
import app.privetandrei.bridge.Bridge
import org.json.JSONObject

/**
 * One server, edited by hand (ServerEditView.swift). WRAP-A needs only the address and the server's password: the
 * server hands out the WireGuard side itself. SRTP (a server from a link) keeps its keys, tunnel address and DNS.
 * Problems show under the fields as they are typed. EXTRA_NAME: the server to edit; absent or "" = a new one.
 */
class ServerEditActivity : AppCompatActivity() {
    companion object {
        const val EXTRA_NAME = "name"
    }

    private val store by lazy { Store(this) }
    private val original by lazy { intent.getStringExtra(EXTRA_NAME) ?: "" }
    private val fields = linkedMapOf<String, TextInputLayout>()
    private lateinit var udp: MaterialCheckBox
    private var wrapA = true
    private lateinit var clientPub: TextView
    private var touched = mutableSetOf<String>() // a field shows its problem once it was edited, or after Save

    override fun onCreate(savedInstanceState: Bundle?) {
        material()
        super.onCreate(savedInstanceState)
        val cur = JSONObject(Bridge.getServer(store.backup(), original))
        val isNew = original.isEmpty()
        wrapA = isNew || cur.optBoolean("useWrapA") // shortcut: a new server is WRAP-A only; offer SRTP here if testers need it
        val form = vertical(16)

        fun field(key: String, label: String, help: String? = null, secret: Boolean = false, number: Boolean = false, hint: String? = null): TextInputLayout {
            val box = TextInputLayout(this, null, M.attr.textInputOutlinedStyle).apply {
                this.hint = label
                helperText = help
                placeholderText = hint
                if (secret) endIconMode = TextInputLayout.END_ICON_PASSWORD_TOGGLE
                layoutParams = LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply { topMargin = dp(8) }
            }
            val edit = TextInputEditText(box.context).apply {
                setText(if (number) cur.optInt(key).toString() else cur.optString(key))
                inputType = when {
                    number -> InputType.TYPE_CLASS_NUMBER
                    secret -> InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD
                    else -> InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
                }
                doAfterTextChanged { touched += key; check() }
            }
            box.addView(edit)
            fields[key] = box
            form.addView(box)
            return box
        }

        form.addView(note(if (wrapA) "WRAP-A: ключи WireGuard выдаёт сервер, нужны только адрес и пароль сервера."
            else "SRTP: ключи WireGuard хранятся на телефоне, открытый ключ клиента нужно добавить на сервер."))
        field("serverName", "Имя", "Как сервер будет называться в списке", hint = "Мой сервер")
        field("peerAddress", "Адрес сервера и порт", "Например 203.0.113.5:56000", hint = "адрес:порт")
        if (wrapA) {
            field("wrapAPassword", "Пароль сервера", "Выдаёт владелец сервера", secret = true)
        } else {
            field("peerPublicKey", "Открытый ключ сервера", "С сервера: wg show")
            field("privateKey", "Закрытый ключ клиента", secret = true)
            clientPub = note("").apply { setTextIsSelectable(true) }.also { form.addView(it) }
            fields.getValue("privateKey").editText!!.doAfterTextChanged { showClientPub() }
            showClientPub()
            form.addView(MaterialButton(this, null, M.attr.materialButtonOutlinedStyle).apply {
                text = "Скопировать [Peer] для сервера"
                setOnClickListener { copyPeer() }
            })
            field("presharedKey", "Общий ключ PSK (необязательно)", secret = true)
            field("tunnelAddress", "Адрес телефона в туннеле", hint = "10.66.66.3/24")
            field("dnsServers", "DNS в туннеле", hint = "1.1.1.1, 8.8.8.8")
            field("dionLink", "Своя комната DION (необязательно)", if (cur.optBoolean("dionSet")) "Комната уже задана, но не показывается. Чтобы заменить её, вставьте ссылку на свою" else "Второй путь к серверу, кроме VK", hint = "https://dion.vc/event/…")
        }
        form.addView(header("Дополнительно"))
        field("numConnections", "Соединений через VK", "Больше соединений — выше скорость", number = true)
        field("turnServerOverride", "Свои TURN-релеи (необязательно)", "host:port[,host:port] или \$vkurls")
        udp = MaterialCheckBox(this).apply { text = "UDP до релея (обычно TCP)"; isChecked = cur.optBoolean("useUDP") }.also { form.addView(it) }
        form.addView(MaterialButton(this).apply {
            text = "Сохранить"
            setOnClickListener { save() }
        }, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply { topMargin = dp(16) })

        val bar = toolbar(if (isNew) "Новый сервер" else original, back = true)
        if (!isNew) {
            bar.menu.add("Удалить").setIcon(R.drawable.ic_delete).setShowAsAction(android.view.MenuItem.SHOW_AS_ACTION_ALWAYS)
            bar.setOnMenuItemClickListener { delete(); true }
        }
        val scroll = ScrollView(this).apply { addView(form) }
        // Samsung Pass / autofill offered to "save the login" over the Save button: these are server settings, not a login.
        if (android.os.Build.VERSION.SDK_INT >= 26) scroll.importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS
        val root = vertical().apply {
            addView(bar)
            addView(scroll, LinearLayout.LayoutParams(MATCH_PARENT, 0, 1f))
        }
        padForBars(root)
        setContentView(root)
    }

    private fun json() = JSONObject().apply {
        for ((k, box) in fields) {
            val v = box.editText!!.text.toString()
            if (k == "numConnections") put(k, v.toIntOrNull() ?: 0) else put(k, v)
        }
        put("useUDP", udp.isChecked)
        put("useWrapA", wrapA)
    }

    /** Shows each touched field's problem under it; true when nothing is wrong. */
    private fun check(): Boolean {
        val problems = JSONObject(Bridge.checkServer(json().toString()))
        for ((k, box) in fields) {
            val msg = problems.optString(k).takeIf { it.isNotEmpty() && k in touched }
            if (box.error?.toString() != msg) box.error = msg
        }
        return problems.length() == 0
    }

    private fun save() {
        touched += fields.keys
        if (!check()) { Toast.makeText(this, "Исправьте поля, отмеченные красным", Toast.LENGTH_SHORT).show(); return }
        try {
            val result = JSONObject(Bridge.saveServer(store.backup(), original, json().toString()))
            store.save(result.getString("backup"))
            val name = json().getString("serverName").trim()
            if (original.isEmpty() || store.selected == original) store.selected = name // a new server is the one to connect to
            Toast.makeText(this, result.getString("summary") + if (TunnelService.running) " Переподключитесь, чтобы применить." else "", Toast.LENGTH_LONG).show()
            finish()
        } catch (e: Exception) {
            alert("Не сохранено", e.message)
        }
    }

    private fun delete() {
        if (TunnelService.running && TunnelService.server == original) { Toast.makeText(this, "Сначала отключитесь от этого сервера", Toast.LENGTH_SHORT).show(); return }
        MaterialAlertDialogBuilder(this).setTitle("Удалить сервер «$original»?")
            .setMessage("Его настройки, включая пароль, будут удалены с телефона.")
            .setPositiveButton("Удалить") { _, _ -> store.edit(done = ::finish) { Bridge.deleteServer(store.backup(), original) } }
            .setNegativeButton("Отмена", null).show()
    }

    private fun clientPublicKey(): String? = runCatching { Bridge.publicKey(fields.getValue("privateKey").editText!!.text.toString()) }.getOrNull()

    private fun showClientPub() {
        clientPub.text = clientPublicKey()?.let { "Открытый ключ клиента (добавить на сервер): $it" } ?: "Открытый ключ клиента появится, когда будет закрытый."
    }

    /** The server's side of this phone, as quick_link.py -gen-peer-key prints it. */
    private fun copyPeer() {
        val pub = clientPublicKey() ?: run { Toast.makeText(this, "Сначала закрытый ключ клиента", Toast.LENGTH_SHORT).show(); return }
        val ip = fields.getValue("tunnelAddress").editText!!.text.toString().substringBefore('/').trim()
        val psk = fields.getValue("presharedKey").editText!!.text.toString().trim()
        val block = "[Peer]\nPublicKey = $pub\nAllowedIPs = $ip/32" + if (psk.isNotEmpty()) "\nPresharedKey = $psk" else ""
        getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText("[Peer]", block))
        Toast.makeText(this, "Блок [Peer] скопирован: добавьте его в конфиг WireGuard на сервере", Toast.LENGTH_LONG).show()
    }
}
