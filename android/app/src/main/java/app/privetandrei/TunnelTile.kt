package app.privetandrei

import android.app.PendingIntent
import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService

/** The switch in the notification shade: the big button without opening the app. */
class TunnelTile : TileService() {
    private val ui = Handler(Looper.getMainLooper())
    private val refresh = object : Runnable {
        override fun run() { show(); ui.postDelayed(this, 1000) } // while the shade is open, as the main screen does
    }

    override fun onStartListening() { ui.removeCallbacks(refresh); refresh.run() }
    override fun onStopListening() = ui.removeCallbacks(refresh)

    override fun onClick() {
        if (TunnelService.running) {
            startService(Intent(this, TunnelService::class.java).setAction(TunnelService.ACTION_STOP))
            return
        }
        val server = Store(this).selected
        // no server yet, or Android has to ask about the VPN: only a screen can do that
        if (server == null || VpnService.prepare(this) != null) openApp() else TunnelService.start(this, server)
        show()
    }

    private fun show() {
        val tile = qsTile ?: return
        tile.state = if (TunnelService.running) Tile.STATE_ACTIVE else Tile.STATE_INACTIVE
        if (Build.VERSION.SDK_INT >= 29) tile.subtitle = if (TunnelService.connected && TunnelService.networkDown) "Связи нет" else TunnelService.status
        tile.updateTile()
    }

    private fun openApp() {
        val app = Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        if (Build.VERSION.SDK_INT >= 34) startActivityAndCollapse(PendingIntent.getActivity(this, 0, app, PendingIntent.FLAG_IMMUTABLE))
        else @Suppress("DEPRECATION") startActivityAndCollapse(app)
    }
}
