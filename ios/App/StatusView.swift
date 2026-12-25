import SwiftUI

struct StatusView: View {
    @EnvironmentObject private var store: Store
    @EnvironmentObject private var tunnel: Tunnel
    @State private var picking = false
    @State private var settings = false

    private var shown: Server? { tunnel.running ? store.servers.first { $0.name == tunnel.server } ?? store.selected : store.selected }

    var body: some View {
        ScrollView {
            VStack(spacing: 0) {
                serverCard
                powerButton.padding(.top, 24)
                Text(headline).font(.title2).foregroundStyle(headlineColor).padding(.top, 20)
                if let detail { Text(detail).font(.subheadline).foregroundStyle(Palette.colorOnSurfaceVariant).padding(.top, 4) }
                if tunnel.running { numbers.padding(.top, 28) } else if store.servers.isEmpty { hint.padding(.top, 28) }
            }
            .multilineTextAlignment(.center)
            .padding(16)
        }
        .screen("privet@ndrei")
        .toolbar {
            Button { settings = true } label: { Image(systemName: "gearshape.fill").foregroundStyle(Palette.colorOnSurfaceVariant).accessibilityLabel("Настройки") }
        }
        .navigationDestination(isPresented: $settings) { SettingsView() }
        .confirmationDialog("Сервер", isPresented: $picking, titleVisibility: .visible) {
            ForEach(store.servers) { s in Button(s.name) { tunnel.use(s) } }
            Button("Отмена", role: .cancel) {}
        }
    }

    private var serverCard: some View {
        Button { if store.servers.isEmpty { settings = true } else { picking = true } } label: {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Сервер").font(.caption).foregroundStyle(Palette.colorOnSurfaceVariant)
                    Text(shown?.name ?? "Нет сервера").font(.title3.bold())
                    Text(shown?.subtitle ?? "Добавьте сервер в настройках").font(.subheadline).foregroundStyle(Palette.colorOnSurfaceVariant)
                }
                .multilineTextAlignment(.leading)
                Spacer()
                Image(systemName: "chevron.down").foregroundStyle(Palette.colorOnSurfaceVariant)
            }
            .padding(EdgeInsets(top: 12, leading: 16, bottom: 12, trailing: 16))
            .card()
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    /// Grey when off, dim orange while it connects, orange when connected.
    private var powerButton: some View {
        VStack(spacing: 8) {
            Button { if tunnel.running || store.selected != nil { tunnel.toggle() } else { settings = true } } label: {
                Image(systemName: "power")
                    .font(.system(size: 56, weight: .semibold))
                    .foregroundStyle(tunnel.connected ? Palette.colorOnPrimary : tunnel.running ? Palette.colorOnSecondaryContainer : Palette.colorOnSurfaceVariant)
                    .frame(width: 160, height: 160)
                    .background(tunnel.connected ? Palette.colorPrimary : tunnel.running ? Palette.colorSecondaryContainer : Palette.colorSurfaceContainerHighest, in: Circle())
                    .contentShape(Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(tunnel.running ? "Отключить" : "Подключить")
            Text(tunnel.running ? "Отключить" : "Подключить").font(.subheadline.weight(.medium)).foregroundStyle(Palette.colorOnSurface).accessibilityHidden(true)
        }
    }

    private var headline: String {
        if tunnel.preparing { return "Подключаемся…" }
        switch tunnel.status {
        case .connected: return "Подключено"
        case .connecting: return "Подключаемся…"
        case .reasserting: return "Восстанавливаем связь"
        case .disconnecting: return "Отключаемся"
        default: return tunnel.failure == nil ? "Отключено" : "Не подключено"
        }
    }

    private var headlineColor: Color {
        if tunnel.connected { return Palette.colorPrimary }
        return tunnel.failure != nil && !tunnel.running ? Palette.colorError : Palette.colorOnSurface
    }

    private var detail: String? {
        if let failure = tunnel.failure { return failure }
        if tunnel.preparing { return "Готовим подключение" }
        if tunnel.status == .connecting { return "Ждём первое соединение" }
        guard let quiet = tunnel.quietSince.map({ Date().timeIntervalSince($0) }), quiet > 5 else { return nil }
        // shortcut: the call is replaced at the next start only, not under a live tunnel (Android does it by itself);
        // move it into the extension if calls turn out to die mid-session.
        return quiet < 90 ? "Связи нет. Туннель восстановится сам, когда появится сеть."
            : "Связи нет больше минуты. Если интернет есть, отключите и подключите снова."
    }

    private var numbers: some View {
        Grid(horizontalSpacing: 12, verticalSpacing: 16) {
            GridRow { number("Соединения", "\(tunnel.stats.activeConns)"); number("Время", tunnel.connected ? formatDuration(tunnel.stats.uptime) : "—") }
            GridRow { number("Отправлено", formatBytes(tunnel.stats.txBytes)); number("Получено", formatBytes(tunnel.stats.rxBytes)) }
        }
        .padding(16)
        .card()
    }

    private func number(_ title: String, _ value: String) -> some View {
        VStack(spacing: 4) {
            Text(title).font(.caption).foregroundStyle(Palette.colorOnSurfaceVariant)
            Text(value).font(.title3).monospacedDigit()
        }
        .frame(maxWidth: .infinity)
        .accessibilityElement(children: .combine)
    }

    private var hint: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Нет ни одного сервера. Добавьте сервер (адрес и пароль) или вставьте ссылку privetandrei:// в настройках.").font(.subheadline)
            Button("Открыть настройки") { settings = true }.buttonStyle(AppButton(kind: .tonal, wide: false))
        }
        .multilineTextAlignment(.leading)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(16)
        .card()
    }
}
