package app.privetandrei

import android.os.Bundle
import android.text.InputType
import android.view.Gravity
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.LinearLayout
import android.widget.ScrollView
import androidx.appcompat.app.AppCompatActivity
import androidx.core.widget.doAfterTextChanged
import app.privetandrei.bridge.Bridge
import com.google.android.material.R as M
import com.google.android.material.button.MaterialButton
import com.google.android.material.textfield.TextInputEditText
import com.google.android.material.textfield.TextInputLayout

/** The sites whose traffic goes around the VPN: a list typed or pasted by hand. */
class SitesActivity : AppCompatActivity() {
    private val store by lazy { Store(this) }

    override fun onCreate(savedInstanceState: Bundle?) {
        material()
        super.onCreate(savedInstanceState)
        val box = TextInputLayout(this, null, M.attr.textInputOutlinedStyle).apply {
            hint = "Сайты, по одному в строке"
            placeholderText = "gosuslugi.ru\nsberbank.ru"
        }
        val edit = TextInputEditText(box.context).apply {
            id = android.R.id.edit // its text outlives a rotation
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE or InputType.TYPE_TEXT_VARIATION_URI
            isSingleLine = false
            minLines = 6
            gravity = Gravity.TOP
            setText(store.sites)
            doAfterTextChanged { box.error = null }
        }
        box.addView(edit)
        val form = vertical(16).apply {
            addView(note("Эти сайты открываются напрямую, с вашим обычным адресом, вместе со всеми их разделами вроде lk.gosuslugi.ru. Строка ru — это все сайты на .ru."))
            addView(box, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply { topMargin = dp(8) })
            addView(MaterialButton(context).apply {
                text = "Сохранить"
                setOnClickListener {
                    try { store.sites = Bridge.sites(edit.text.toString()) } catch (e: Exception) { box.error = e.message; return@setOnClickListener }
                    store.applyBypass()
                    finish()
                }
            }, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply { topMargin = dp(8) })
            addView(note("Если в настройках телефона задан свой «Персональный DNS-сервер» или в браузере свой «Безопасный DNS», список на них не действует."))
        }
        val root = vertical().apply {
            addView(toolbar("Свои сайты мимо VPN", back = true))
            addView(ScrollView(context).apply { addView(form) }, LinearLayout.LayoutParams(MATCH_PARENT, 0, 1f))
        }
        padForBars(root)
        setContentView(root)
    }
}
