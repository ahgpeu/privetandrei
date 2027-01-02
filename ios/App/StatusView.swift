import SwiftUI

struct StatusView: View {
    @EnvironmentObject private var store: Store
    @EnvironmentObject private var tunnel: Tunnel
    @State private var picking = false
    @State private var settings = false
    @State private var failure: String?
    @State private var expanded = false // the simple mode's counts, opened by a tap
    @AppStorage("advanced") private var advanced = false

    private var shown: Server? { tunnel.running ? store.servers.first { $0.name == tunnel.server } ?? store.selected : store.selected }

    var body: some View {
        ScrollView {
            VStack(spacing: 0) {
                serverCard
                powerButton.padding(.top, 24)
                Text(headline).font(.title2).foregroundStyle(headlineColor).padding(.top, 20)
                // its line stays when there is nothing to say: the card below must not jump as the tunnel comes up
                Text(detail ?? " ").font(.subheadline).foregroundStyle(Palette.colorOnSurfaceVariant).padding(.top, 4).accessibilityHidden(detail == nil)
                if store.servers.isEmpty { hint.padding(.top, 28) } else if tunnel.running || advanced { numbers.padding(.top, 28) }
            }
            .multilineTextAlignment(.center)
            .padding(16)
        }
        .screen("privet@ndrei")
        .toolbar {
            Button { advanced.toggle() } label: {
                Image(systemName: "slider.horizontal.3").foregroundStyle(advanced ? Palette.colorPrimary : Palette.colorOnSurfaceVariant)
                    .accessibilityLabel("Расширенный режим").accessibilityValue(advanced ? "Включён" : "Выключен")
            }
            Button { settings = true } label: { Image(systemName: "gearshape.fill").foregroundStyle(Palette.colorOnSurfaceVariant).accessibilityLabel("Настройки") }
        }
        .navigationDestination(isPresented: $settings) { SettingsView() }
        .confirmationDialog("Сервер", isPresented: $picking, titleVisibility: .visible) {
            ForEach(store.servers) { s in Button(s.name) { tunnel.use(s) } }
            Button("Отмена", role: .cancel) {}
        }
        .alert("Не получилось", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) {} message: { Text(failure ?? "") }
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

    /// How long the tunnel has been up with no connection left; nil while the link is there or the gap is too short to tell.
    private var quiet: TimeInterval? { tunnel.quietSince.map { Date().timeIntervalSince($0) }.flatMap { $0 > 5 ? $0 : nil } }
    private var linked: Bool { tunnel.connected && quiet == nil }

    /// Grey when off, dim orange while it connects or has lost the link, orange when connected.
    private var powerButton: some View {
        VStack(spacing: 8) {
            Button { if tunnel.running || store.selected != nil { tunnel.toggle() } else { settings = true } } label: {
                Image(systemName: "power")
                    .font(.system(size: 56, weight: .semibold))
                    .foregroundStyle(linked ? Palette.colorOnPrimary : tunnel.running ? Palette.colorOnSecondaryContainer : Palette.colorOnSurfaceVariant)
                    .frame(width: 160, height: 160)
                    .background(linked ? Palette.colorPrimary : tunnel.running ? Palette.colorSecondaryContainer : Palette.colorSurfaceContainerHighest, in: Circle())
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
        case .connected: return linked ? "Подключено" : "Связи нет"
        case .connecting: return "Подключаемся…"
        case .reasserting: return "Восстанавливаем связь"
        case .disconnecting: return "Отключаемся"
        default: return tunnel.failure == nil ? "Отключено" : "Не подключено"
        }
    }

    private var headlineColor: Color {
        if linked { return Palette.colorPrimary }
        return tunnel.failure != nil && !tunnel.running ? Palette.colorError : Palette.colorOnSurface
    }

    private var detail: String? {
        if let failure = tunnel.failure { return failure }
        if tunnel.preparing { return "Готовим подключение" }
        if tunnel.status == .connecting { return "Ждём первое соединение" }
        guard let quiet else { return nil }
        // shortcut: the call is replaced at the next start only, not under a live tunnel (Android does it by itself);
        // move it into the extension if calls turn out to die mid-session.
        return quiet < 90 ? "Туннель восстановится сам. Если это надолго, проверьте интернет."
            : "Если интернет есть, отключите и подключите снова."
    }

    /// The numbers. Simple: while the VPN is on, a tap opens the two ways' counts; advanced: always there, the ways with switches.
    private var numbers: some View {
        let ways = Core.transports(store.backup, shown?.name ?? ""), dion = tunnel.stats.dionConns ?? 0
        return VStack(spacing: 14) {
            grid // in the advanced mode also while off: the switches must not jump when the button is pressed
            if advanced || expanded {
                way("vk", "VK", ways.vk, tunnel.stats.activeConns - dion)
                way("dion", "DION", ways.dion, dion, !ways.room ? "Сервер не настроен под DION"
                    : tunnel.connected && tunnel.stats.dionError?.isEmpty == false ? "Не отвечает" : "")
            }
        }
        .padding(16)
        .card()
        .contentShape(Rectangle())
        .onTapGesture { if !advanced { expanded.toggle() } }
        .accessibilityAction(named: "Показать соединения по путям") { if !advanced { expanded.toggle() } }
    }

    private var grid: some View {
        Grid(horizontalSpacing: 12, verticalSpacing: 16) {
            GridRow { number(advanced ? "Соединения" : expanded ? "Соединения ▴" : "Соединения ▾", "\(tunnel.stats.activeConns)"); number("Время", tunnel.connected ? formatDuration(tunnel.stats.uptime) : "—") }
            GridRow { number("Отправлено", formatBytes(tunnel.stats.txBytes)); number("Получено", formatBytes(tunnel.stats.rxBytes)) }
        }
    }

    /// One way to the server under the total: its name, how many connections go through it, its switch.
    @ViewBuilder private func way(_ key: String, _ name: String, _ on: Bool, _ conns: Int, _ problem: String = "") -> some View {
        let label = HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text(name).font(.headline)
                    if on, conns == 0, !problem.isEmpty { Text(problem).font(.footnote).foregroundStyle(Palette.colorOnSurfaceVariant) }
                }
                .multilineTextAlignment(.leading)
                Spacer()
                if !on, !advanced { Text("выключен").font(.headline) }
                if tunnel.running, on { Text("\(conns)").font(.headline).monospacedDigit().padding(.trailing, advanced ? 8 : 0) }
            }
        if advanced {
            Toggle(isOn: Binding(get: { on }, set: { now in
                do { try tunnel.setTransport(key, now) } catch { failure = error.localizedDescription }
            })) { label }.tint(Palette.colorPrimary)
        } else { label }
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
            Text("Нет ни одного сервера. Добавьте сервер (адрес и пароль) или вставьте ссылку в настройках.").font(.subheadline)
            Button("Открыть настройки") { settings = true }.buttonStyle(AppButton(kind: .tonal, wide: false))
        }
        .multilineTextAlignment(.leading)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(16)
        .card()
    }
}
