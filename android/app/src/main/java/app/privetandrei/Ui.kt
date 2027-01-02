package app.privetandrei

import android.app.Activity
import android.content.Context
import android.graphics.Color
import android.graphics.Typeface
import android.view.View
import android.view.ViewGroup
import android.widget.LinearLayout
import android.widget.TextView
import androidx.activity.SystemBarStyle
import androidx.activity.enableEdgeToEdge
import androidx.appcompat.app.AppCompatActivity
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import com.google.android.material.appbar.MaterialToolbar
import com.google.android.material.button.MaterialButton
import com.google.android.material.card.MaterialCardView
import com.google.android.material.color.MaterialColors
import com.google.android.material.dialog.MaterialAlertDialogBuilder

/** The few view helpers every screen builds itself with (the screens are code, not XML layouts). */
fun Context.dp(v: Int) = (v * resources.displayMetrics.density).toInt()

fun Context.color(attr: Int) = MaterialColors.getColor(this, attr, 0)

/** Edge to edge; light bar icons whatever the system theme, the app is always dark. */
fun AppCompatActivity.material() {
    val bars = SystemBarStyle.dark(Color.TRANSPARENT)
    enableEdgeToEdge(bars, bars)
}

/** Pads [root] by the system bars and the keyboard and stops the insets there. */
fun padForBars(root: View) = ViewCompat.setOnApplyWindowInsetsListener(root) { v, insets ->
    val b = insets.getInsets(WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.ime())
    v.setPadding(b.left, b.top, b.right, b.bottom)
    WindowInsetsCompat.CONSUMED
}

fun Activity.toolbar(title: String, back: Boolean) = MaterialToolbar(this).apply {
    this.title = title
    if (back) {
        setNavigationIcon(R.drawable.ic_back)
        setNavigationContentDescription("Назад")
        setNavigationOnClickListener { finish() }
    }
}

fun Context.text(s: CharSequence, style: Int = com.google.android.material.R.attr.textAppearanceBodyLarge, colorAttr: Int? = null) =
    TextView(this).apply {
        text = s
        val tv = android.util.TypedValue()
        if (context.theme.resolveAttribute(style, tv, true)) setTextAppearance(tv.resourceId)
        colorAttr?.let { setTextColor(context.color(it)) }
    }

fun Context.header(s: String) = text(s, com.google.android.material.R.attr.textAppearanceTitleSmall, androidx.appcompat.R.attr.colorPrimary).apply {
    setPadding(dp(4), dp(20), dp(4), dp(8))
}

fun Context.note(s: String) = text(s, com.google.android.material.R.attr.textAppearanceBodySmall, com.google.android.material.R.attr.colorOnSurfaceVariant).apply {
    setPadding(dp(4), dp(4), dp(4), dp(4))
}

fun Context.vertical(pad: Int = 0) = LinearLayout(this).apply {
    orientation = LinearLayout.VERTICAL
    setPadding(dp(pad), dp(pad), dp(pad), dp(pad))
}

fun Context.card(content: View) = MaterialCardView(this, null, com.google.android.material.R.attr.materialCardViewFilledStyle).apply {
    addView(content)
    layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { bottomMargin = dp(8) }
}

fun Context.button(label: String, tonal: Boolean = false, click: () -> Unit) =
    MaterialButton(this, null, if (tonal) com.google.android.material.R.attr.materialButtonTonalStyle else com.google.android.material.R.attr.materialButtonOutlinedStyle).apply {
        text = label
        setOnClickListener { click() }
        layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
    }

fun TextView.bold() = apply { setTypeface(typeface, Typeface.BOLD) }

fun Context.alert(title: String, message: String?) =
    MaterialAlertDialogBuilder(this).setTitle(title).setMessage(message).setPositiveButton("OK", null).show()

/** "SRTP-WRAP-A" is the iOS app's name for it; a person reads WRAP-A. */
fun modeLabel(mode: String) = when (mode) {
    "SRTP-WRAP-A" -> "WRAP-A"
    "SRTP" -> mode
    else -> "$mode (не поддерживается)"
}
