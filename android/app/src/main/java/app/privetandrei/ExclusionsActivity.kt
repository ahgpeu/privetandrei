package app.privetandrei

import android.os.Bundle
import android.text.InputType
import android.text.SpannableStringBuilder
import android.text.Spanned
import android.text.style.ForegroundColorSpan
import android.text.style.RelativeSizeSpan
import android.view.Gravity
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.ScrollView
import androidx.appcompat.app.AlertDialog
import androidx.appcompat.app.AppCompatActivity
import androidx.appcompat.widget.AppCompatCheckBox
import androidx.core.widget.doAfterTextChanged
import app.privetandrei.bridge.Bridge
import com.google.android.material.R as M
import com.google.android.material.button.MaterialButton
import com.google.android.material.dialog.MaterialAlertDialogBuilder
import com.google.android.material.textfield.TextInputEditText
import com.google.android.material.textfield.TextInputLayout

/** What goes around the VPN by its name: the ready services, a check each, and the user's own sites. */
class ExclusionsActivity : AppCompatActivity() {
    private val store by lazy { Store(this) }
    private lateinit var body: LinearLayout

    override fun onCreate(savedInstanceState: Bundle?) {
        material()
        super.onCreate(savedInstanceState)
        body = vertical(16)
        val root = vertical().apply {
            addView(toolbar("Набор исключений", back = true))
            addView(ScrollView(context).apply { addView(body) }, LinearLayout.LayoutParams(MATCH_PARENT, 0, 1f))
        }
        padForBars(root)
        setContentView(root)
        render()
    }

    override fun onStop() {
        super.onStop()
        if (isFinishing) store.applyBypass() // once for all the checks; left by Home instead: MainActivity does it, a background app may not start the tunnel
    }

    private fun render() {
        body.removeAllViews()
        body.addView(card(vertical().apply {
            for (s in store.services) addView(AppCompatCheckBox(context).apply {
                text = SpannableStringBuilder(s.name).apply {
                    if (s.note.isEmpty()) return@apply
                    val from = length
                    append("\n").append(s.note)
                    setSpan(RelativeSizeSpan(0.8f), from, length, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
                    setSpan(ForegroundColorSpan(color(M.attr.colorOnSurfaceVariant)), from, length, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
                }
                setTextAppearance(com.google.android.material.R.style.TextAppearance_Material3_TitleMedium)
                setTextColor(color(M.attr.colorOnSurface))
                buttonDrawable = null
                setCompoundDrawablesRelativeWithIntrinsicBounds(0, 0, R.drawable.check_circle, 0)
                setPaddingRelative(dp(16), dp(6), dp(16), dp(6))
                minHeight = dp(50)
                isChecked = s.id !in store.servicesOff
                setOnCheckedChangeListener { _, on -> store.servicesOff = if (on) store.servicesOff - s.id else store.servicesOff + s.id }
            }, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
        }))

        val own = store.ownSites
        if (own.isNotEmpty()) {
            body.addView(header("Добавлено вами"))
            body.addView(card(vertical().apply { for (site in own) addView(ownRow(site)) }))
        }
        body.addView(button("Добавить сайт", tonal = true, ::addSite).apply { setIconResource(R.drawable.ic_add); iconGravity = MaterialButton.ICON_GRAVITY_TEXT_START })
        body.addView(note("Если в настройках телефона задан свой «Персональный DNS-сервер» или в браузере свой «Безопасный DNS», набор на них не действует."))
    }

    private fun ownRow(site: String) = LinearLayout(this).apply {
        gravity = Gravity.CENTER_VERTICAL
        setPadding(dp(16), dp(2), dp(4), dp(2))
        addView(text(site, M.attr.textAppearanceTitleMedium), LinearLayout.LayoutParams(0, WRAP_CONTENT, 1f))
        addView(MaterialButton(context, null, M.attr.materialIconButtonStyle).apply {
            setIconResource(R.drawable.ic_delete)
            contentDescription = "Удалить $site"
            setOnClickListener { store.ownSites = store.ownSites - site; render() }
        })
    }

    private fun addSite() {
        val box = TextInputLayout(this, null, M.attr.textInputOutlinedStyle).apply {
            hint = "Адрес сайта"
            helperText = "Например rbc.ru. Разделы сайта добавятся сами."
        }
        val edit = TextInputEditText(box.context).apply {
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_URI
            doAfterTextChanged { box.error = null }
        }
        box.addView(edit)
        val dialog = MaterialAlertDialogBuilder(this).setTitle("Добавить сайт")
            .setView(FrameLayout(this).apply { setPadding(dp(24), dp(8), dp(24), 0); addView(box) })
            .setPositiveButton("Добавить", null).setNegativeButton("Отмена", null).show()
        dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener { // its own listener: the dialog stays while the address is wrong
            try { store.addSite(edit.text.toString()) } catch (e: Exception) { box.error = e.message; return@setOnClickListener }
            dialog.dismiss()
            render()
        }
        edit.requestFocus()
    }
}
