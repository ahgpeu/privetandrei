import SwiftUI

struct StatusView: View {
    @EnvironmentObject private var store: Store
    @EnvironmentObject private var tunnel: Tunnel
    @State private var picking = false

    private var shown: Server? { tunnel.running ? store.servers.first { $0.name == tunnel.server } ?? store.selected : store.selected }

    var body: some View {
        ScrollView {
            VStack(spacing: 24) {
                serverCard
                powerButton
                VStack(spacing: 6) {
                    Text(headline).font(.title2.weight(.semibold)).foregroundStyle(headlineColor)
                    if let detail { Text(detail).font(.subheadline).foregroundStyle(.secondary) }
                }
                .multilineTextAlignment(.center)
                if tunnel.connected { numbers }
            }
            .padding(16)
        }
        .background(Color("Background"))
        .navigationTitle("privet@ndrei")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            NavigationLink { SettingsView() } label: { Image(systemName: "gearshape").accessibilityLabel("Настройки") }
        }
        .confirmationDialog("Сервер", isPresented: $picking, titleVisibility: .visible) {
            ForEach(store.servers) { s in Button(s.name) { tunnel.use(s) } }
            Button("Отмена", role: .cancel) {}
        }
    }

    @ViewBuilder private var serverCard: some View {
        if let server = shown {
            Button { picking = true } label: { card(server.name, server.subtitle, "chevron.down") }.buttonStyle(.plain)
        } else {
            NavigationLink { SettingsView() } label: {
                card("Нет сервера", "Добавьте сервер (адрес и пароль) или вставьте ссылку privetandrei:// в настройках", "chevron.right")
            }
            .buttonStyle(.plain)
        }
    }

    private func card(_ title: String, _ subtitle: String, _ icon: String) -> some View {
        HStack {
            VStack(alignment: .leading, spacing: 2) {
                Text("Сервер").font(.caption).foregroundStyle(.secondary)
                Text(title).font(.title3.bold())
                Text(subtitle).font(.subheadline).foregroundStyle(.secondary)
            }
            Spacer()
            Image(systemName: icon).foregroundStyle(.secondary)
        }
        .padding(16)
        .background(Color.white.opacity(0.06), in: RoundedRectangle(cornerRadius: 16))
        .contentShape(Rectangle())
    }

    private var powerButton: some View {
        VStack(spacing: 8) {
            Button { tunnel.toggle() } label: {
                Image(systemName: "power")
                    .font(.system(size: 56, weight: .semibold))
                    .foregroundStyle(tunnel.connected ? Color.black : tunnel.running ? Color.accentColor : Color.secondary)
                    .frame(width: 160, height: 160)
                    .background(tunnel.connected ? Color.accentColor : tunnel.running ? Color.accentColor.opacity(0.22) : Color.white.opacity(0.1), in: Circle())
            }
            .buttonStyle(.plain)
            .disabled(!tunnel.running && store.selected == nil)
            .accessibilityLabel(tunnel.running ? "Отключить" : "Подключить")
            Text(tunnel.running ? "Отключить" : "Подключить").font(.subheadline.weight(.medium)).accessibilityHidden(true)
        }
    }

    private var headline: String {
        if tunnel.preparing { return "Готовим подключение" }
        switch tunnel.status {
        case .connected: return "Подключено"
        case .connecting: return "Подключаемся"
        case .reasserting: return "Восстанавливаем связь"
        case .disconnecting: return "Отключаемся"
        default: return tunnel.failure == nil ? "Отключено" : "Не подключено"
        }
    }

    private var headlineColor: Color {
        if tunnel.connected { return .accentColor }
        return tunnel.failure != nil && !tunnel.running ? .red : .primary
    }

    private var detail: String? {
        if let failure = tunnel.failure { return failure }
        guard let quiet = tunnel.quietSince.map({ Date().timeIntervalSince($0) }), quiet > 5 else { return nil }
        // shortcut: the call is replaced at the next start only, not under a live tunnel (Android does it by itself);
        // move it into the extension if calls turn out to die mid-session.
        return quiet < 90 ? "Связи нет. Туннель восстановится сам, когда появится сеть."
            : "Связи нет больше минуты. Если интернет есть, отключите и подключите снова."
    }

    private var numbers: some View {
        Grid(horizontalSpacing: 12, verticalSpacing: 16) {
            GridRow { number("Соединения", "\(tunnel.stats.activeConns)"); number("Время", formatDuration(tunnel.stats.uptime)) }
            GridRow { number("Отправлено", formatBytes(tunnel.stats.txBytes)); number("Получено", formatBytes(tunnel.stats.rxBytes)) }
        }
        .padding(16)
        .background(Color.white.opacity(0.06), in: RoundedRectangle(cornerRadius: 16))
    }

    private func number(_ title: String, _ value: String) -> some View {
        VStack(spacing: 4) {
            Text(title).font(.caption).foregroundStyle(.secondary)
            Text(value).font(.title3.weight(.medium)).monospacedDigit()
        }
        .frame(maxWidth: .infinity)
        .accessibilityElement(children: .combine)
    }
}
