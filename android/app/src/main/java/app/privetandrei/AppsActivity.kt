package app.privetandrei

import android.Manifest
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.os.Bundle
import android.text.InputType
import android.view.Gravity
import android.view.ViewGroup
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.ImageView
import android.widget.LinearLayout
import androidx.appcompat.app.AppCompatActivity
import androidx.core.graphics.drawable.toBitmap
import androidx.core.widget.doAfterTextChanged
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.google.android.material.R as M
import com.google.android.material.checkbox.MaterialCheckBox
import com.google.android.material.materialswitch.MaterialSwitch
import com.google.android.material.textfield.TextInputEditText
import com.google.android.material.textfield.TextInputLayout
import java.util.concurrent.Executors

/** The apps whose traffic goes around the VPN: a switch each, the chosen ones on top. */
class AppsActivity : AppCompatActivity() {
    private class App(val info: ApplicationInfo, val label: String, val system: Boolean)

    private val store by lazy { Store(this) }
    private val loader = Executors.newSingleThreadExecutor() // labels, then icons as they scroll into view: both read the other apps' files
    private val icons = HashMap<String, Bitmap>()
    private var all = emptyList<App>()
    private var shown = emptyList<App>()
    private var query = ""
    private var showSystem = false
    private lateinit var hint: android.widget.TextView

    override fun onCreate(savedInstanceState: Bundle?) {
        material()
        super.onCreate(savedInstanceState)
        val search = TextInputLayout(this, null, M.attr.textInputOutlinedStyle).apply {
            hint = "Поиск"
            endIconMode = TextInputLayout.END_ICON_CLEAR_TEXT
            addView(TextInputEditText(context).apply {
                inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
                doAfterTextChanged { query = it.toString().trim(); filter() }
            })
        }
        val system = MaterialCheckBox(this).apply {
            text = "Показать системные"
            setOnCheckedChangeListener { _, on -> showSystem = on; filter() }
        }
        hint = note("Загружаем список…").apply { gravity = Gravity.CENTER; setPadding(dp(16), dp(16), dp(16), dp(16)) }
        val list = RecyclerView(this).apply {
            layoutManager = LinearLayoutManager(context)
            setHasFixedSize(true)
            adapter = this@AppsActivity.adapter
        }
        val root = vertical().apply {
            addView(toolbar("Приложения мимо VPN", back = true))
            addView(vertical().apply {
                setPadding(dp(16), 0, dp(16), dp(8))
                addView(note("Включённые здесь приложения выходят в интернет напрямую, с вашим обычным адресом. " +
                    "Некоторые всё равно могут заметить, что на телефоне включён VPN."))
                addView(search, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
                addView(system, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
            })
            addView(hint, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
            addView(list, LinearLayout.LayoutParams(MATCH_PARENT, 0, 1f))
        }
        padForBars(root)
        setContentView(root)
        loader.execute {
            val launcher = Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER)
            val chosen = store.bypass
            val withIcon = packageManager.queryIntentActivities(launcher, 0).mapTo(HashSet()) { it.activityInfo.packageName }
            val apps = packageManager.getInstalledApplications(0)
                .filter { it.packageName != packageName } // we go around it always
                .filter { it.packageName in withIcon || packageManager.checkPermission(Manifest.permission.INTERNET, it.packageName) == PackageManager.PERMISSION_GRANTED }
                .map { App(it, it.loadLabel(packageManager).toString(), it.packageName !in withIcon) }
                .sortedWith(compareBy({ it.info.packageName !in chosen }, { it.label.lowercase() })) // once: a row does not jump under the finger
            runOnUiThread { all = apps; filter() }
        }
    }

    override fun onStop() {
        super.onStop()
        if (isFinishing) store.applyBypass() // left by Home instead: MainActivity does it, a background app may not start the tunnel
    }

    override fun onDestroy() { super.onDestroy(); loader.shutdownNow() }

    private fun filter() {
        if (all.isEmpty()) return // still loading
        val chosen = store.bypass // a chosen one is never hidden
        shown = all.filter { (showSystem || !it.system || it.info.packageName in chosen) && it.label.contains(query, ignoreCase = true) }
        hint.text = "Ничего не найдено"
        hint.visibility = if (shown.isEmpty()) android.view.View.VISIBLE else android.view.View.GONE
        adapter.notifyDataSetChanged()
    }

    /** The switch carries the app's name itself: one element for a finger and for TalkBack. */
    private class Row(val icon: ImageView, val switch: MaterialSwitch, view: LinearLayout) : RecyclerView.ViewHolder(view)

    private val adapter = object : RecyclerView.Adapter<Row>() {
        override fun getItemCount() = shown.size

        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): Row {
            val icon = ImageView(parent.context)
            val switch = MaterialSwitch(parent.context)
            return Row(icon, switch, LinearLayout(parent.context).apply {
                gravity = Gravity.CENTER_VERTICAL
                setPadding(dp(16), 0, dp(16), 0)
                layoutParams = RecyclerView.LayoutParams(MATCH_PARENT, dp(64))
                addView(icon, LinearLayout.LayoutParams(dp(40), dp(40)).apply { marginEnd = dp(16) })
                addView(switch, LinearLayout.LayoutParams(0, MATCH_PARENT, 1f))
            })
        }

        override fun onBindViewHolder(row: Row, position: Int) {
            val app = shown[position]
            val name = app.info.packageName
            row.switch.text = app.label
            row.switch.isChecked = name in store.bypass
            row.switch.jumpDrawablesToCurrentState() // a recycled row must not play the previous app's change
            row.switch.setOnClickListener { store.bypass = if (row.switch.isChecked) store.bypass + name else store.bypass - name }
            row.icon.tag = name
            row.icon.setImageBitmap(icons[name])
            if (name !in icons) loader.execute {
                val size = dp(40)
                val bitmap = runCatching { app.info.loadIcon(packageManager).toBitmap(size, size) }.getOrNull() ?: return@execute
                runOnUiThread { icons[name] = bitmap; if (row.icon.tag == name) row.icon.setImageBitmap(bitmap) }
            }
        }
    }
}
