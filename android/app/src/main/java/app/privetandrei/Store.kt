package app.privetandrei

import android.content.Context
import com.google.android.material.dialog.MaterialAlertDialogBuilder
import android.widget.Toast
import app.privetandrei.bridge.Bridge
import org.json.JSONArray
import org.json.JSONObject

/** The stored backup (the iOS app's format, app-private: it may hold WireGuard keys) and the prefs around it. */
class Store(private val ctx: Context) {
    data class Server(val name: String, val mode: String, val address: String) {
        val supported get() = mode == "SRTP" || mode == "SRTP-WRAP-A"
    }

    private val prefs = ctx.getSharedPreferences("app", Context.MODE_PRIVATE)
    private val file get() = TunnelService.backupFile(ctx.filesDir)

    init { // what older builds left behind: the VK login and the relay credentials
        java.io.File(ctx.filesDir, "turn-creds.json").delete()
        prefs.edit().remove("vkCookie").apply()
    }

    fun backup(): String = file.let { if (it.exists()) it.readText() else "" }
    fun save(backup: String) = file.writeText(backup)

    fun servers(): List<Server> {
        val b = backup()
        if (b.isBlank()) return emptyList()
        val list = runCatching { JSONArray(Bridge.servers(b)) }.getOrElse { return emptyList() }
        return (0 until list.length()).map { i ->
            val o = list.getJSONObject(i)
            val name = o.getString("name")
            Server(name, o.getString("mode"), runCatching { JSONObject(Bridge.getServer(b, name)).optString("peerAddress") }.getOrDefault(""))
        }
    }

    /** The chosen server, or the first one when the chosen one is gone. */
    var selected: String?
        get() = servers().let { all -> all.firstOrNull { it.name == prefs.getString("server", null) }?.name ?: all.firstOrNull()?.name }
        set(v) = prefs.edit().putString("server", v).apply()

    /** The two ways to the server and whether each is on; "room" is false when the chosen server has no DION; the chosen server's connections over each. */
    fun transports() = JSONObject(Bridge.transports(backup(), selected ?: "", ctx.filesDir.path))

    /** Switches "vk" or "dion"; a tunnel that is up reconnects with the new choice. */
    fun setTransport(name: String, on: Boolean, done: () -> Unit) = change(done) { Bridge.setTransport(backup(), selected ?: "", name, if (on) "on" else "off", ctx.filesDir.path) }

    /** How many connections the chosen server opens over "vk" or "dion". */
    fun setConns(name: String, count: String, done: () -> Unit) = change(done) { Bridge.setConns(backup(), selected ?: "", name, count) }

    private fun change(done: () -> Unit, edit: () -> String) {
        val result = try { JSONObject(edit()) } catch (e: Exception) {
            ctx.alert("Не получилось", e.message); done(); return
        }
        save(result.getString("backup"))
        if (TunnelService.running) {
            Toast.makeText(ctx, "Переподключаемся", Toast.LENGTH_SHORT).show()
            TunnelService.switchTo(ctx, TunnelService.server)
        }
        done()
    }

    /** The user's pick: remembered, and a running tunnel moves to it. */
    fun use(s: Server) {
        if (!s.supported) { Toast.makeText(ctx, "${modeLabel(s.mode)}: к «${s.name}» подключиться нельзя", Toast.LENGTH_LONG).show(); return }
        selected = s.name
        if (TunnelService.running && TunnelService.server != s.name) {
            Toast.makeText(ctx, "Переключаемся на ${s.name}", Toast.LENGTH_SHORT).show()
            TunnelService.switchTo(ctx, s.name)
        }
    }

    /** The main screen shows each way with its switch; otherwise the total alone, and a tap opens the counts. */
    var advanced: Boolean
        get() = prefs.getBoolean("advanced", false)
        set(v) = prefs.edit().putBoolean("advanced", v).apply()

    /** Packages whose traffic goes around the VPN. In the prefs, not in the backup: the list is this phone's. */
    var bypass: Set<String>
        get() = prefs.getStringSet("bypass", null)?.toSet() ?: emptySet()
        set(v) = prefs.edit().putStringSet("bypass", v).apply()

    /** Sites that go around the VPN, one per line, as Bridge.sites returned them. */
    var sites: String
        get() = prefs.getString("sites", "") ?: ""
        set(v) = prefs.edit().putString("sites", v).apply()

    /** What stays open under the operators' white lists goes around the VPN; the names are the core's. */
    var whitelist: Boolean
        get() = prefs.getBoolean("whitelist", false)
        set(v) = prefs.edit().putBoolean("whitelist", v).apply()

    /** [whitelist] and [sites] as the core takes them; the word is pkg/outside's Whitelist. */
    val around: String get() = if (whitelist) "@whitelist\n$sites" else sites

    /** All of it is taken only when the VPN comes up: a tunnel up with something else reconnects. */
    fun applyBypass() {
        val current = TunnelService.bypass ?: return
        if (!TunnelService.running || current == bypass to around) return
        TunnelService.bypass = null // once
        Toast.makeText(ctx, "Настройка изменилась: переподключаемся", Toast.LENGTH_LONG).show()
        TunnelService.switchTo(ctx, TunnelService.server)
    }

    /**
     * Runs an edit of the backup (a bridge call returning {"backup","summary"}), shows what it changed —
     * asking first when [ask] — stores it and calls [done].
     */
    fun edit(ask: Boolean = false, done: () -> Unit = {}, change: () -> String) {
        val result = try { JSONObject(change()) } catch (e: Exception) {
            ctx.alert("Не получилось", e.message); return
        }
        val apply = {
            save(result.getString("backup"))
            Toast.makeText(ctx, result.getString("summary"), Toast.LENGTH_LONG).show()
            done()
        }
        if (!ask) { apply(); return }
        MaterialAlertDialogBuilder(ctx).setTitle("Применить ссылку?").setMessage(result.getString("summary"))
            .setPositiveButton("Применить") { _, _ -> apply() }
            .setNegativeButton("Отмена", null).show()
    }

    /** A privetandrei:// link with a server. */
    fun applyLink(link: String, done: () -> Unit = {}) = edit(ask = true, done = done) { Bridge.applyLink(backup(), link) }
}
