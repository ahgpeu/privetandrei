import AVFoundation
import SwiftUI

/// The servers, a link to add one, and what the app is.
struct SettingsView: View {
    @EnvironmentObject private var store: Store
    @EnvironmentObject private var tunnel: Tunnel
    @State private var deleting: String?
    @State private var link: Core.Edit?
    @State private var scanning = false
    @State private var scanned: String?
    @State private var failure: String?
    @State private var adding = false
    @State private var typing = false // a new server by hand
    @State private var open: Set<String> = [] // the folds the user has opened on this screen
    @State private var counting: String? // the way whose number of connections is asked
    @State private var count = ""

    var body: some View {
        ScrollView {
            VStack(spacing: 8) {
                if store.servers.isEmpty {
                    Note("Серверов пока нет. Отсканируйте QR-код или вставьте ссылку, которые вам прислали.")
                } else {
                    fold("servers", "Серверы: \(store.servers.count)", "Выбран \(store.selected?.name ?? "никакой")") { ForEach(store.servers, content: row) }
                }
                Button { adding = true } label: { Label("Добавить сервер", systemImage: "plus") }.buttonStyle(AppButton(kind: .tonal))

                Header("Пути к серверу")
                option("VK", known ? "Соединений: \(ways.vkConns)" : "Через звонки VK", way("vk", ways.vk),
                       edit: known ? { askConns("vk", ways.vkConns) } : nil)
                option("DION", ways.room ? "Соединений: \(ways.dionConns)" : "Сервер не настроен под DION",
                       way("dion", ways.dion), edit: ways.room ? { askConns("dion", ways.dionConns) } : nil)

                Header("Мимо VPN")
                VStack(spacing: 0) {
                    toggle("Набор исключений", "Идёт напрямую. Остальное через VPN.", Binding(get: { store.exclusions }, set: { tunnel.setExclusions($0) }))
                    NavigationLink { ExclusionsView() } label: { line("Что в наборе", "\(store.excluded.count)") }.buttonStyle(.plain)
                }
                .card()

                Header("Приложение")
                fold("about", "О приложении", "Версия \(Self.version), сборка \(Self.build)") {
                    Note("Свободная программа, GPL-3.0, на основе vk-turn-proxy-ios (anton48) и vk-turn-proxy (cacggghp).").padding(.horizontal, 12)
                    NavigationLink { LicenseView() } label: { line("Авторы и лицензия") }.buttonStyle(.plain)
                    if let source = Self.source { Link(destination: source) { line("Исходный код") }.buttonStyle(.plain) }
                }
            }
            .padding(16)
        }
        .screen("Настройки")
        .confirmationDialog("Добавить сервер", isPresented: $adding, titleVisibility: .visible) {
            Button("Сканировать QR-код", action: scan)
            Button("Вставить ссылку из буфера", action: paste)
            Button("Ввести адрес и пароль") { typing = true }
            Button("Отмена", role: .cancel) {}
        }
        .navigationDestination(isPresented: $typing) { ServerEditView(original: "") }
        .sheet(isPresented: $scanning, onDismiss: { if let text = scanned { scanned = nil; apply(text) } }) { // an alert waits until the sheet is gone
            ScannerView { scanned = $0; scanning = false }
        }
        .alert("Соединения через \((counting ?? "").uppercased())", isPresented: Binding(get: { counting != nil }, set: { if !$0 { counting = nil } }), presenting: counting) { way in
            TextField("Соединений", text: $count).keyboardType(.numberPad)
            Button("Сохранить") { do { try tunnel.setConns(way, count) } catch { failure = error.localizedDescription } }
            Button("Отмена", role: .cancel) {}
        } message: { way in Text(way == "dion" ? "От 1 до 32, обычно 8" : "От 1 до 120, обычно 30") }
        .linkPrompt($link, failure: $failure)
        .deletePrompt($deleting, failure: $failure)
    }

    private static let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""
    private static let build = Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? ""
    /// GPL: the app says where its source is. SOURCE_URL in project.yml.
    private static let source = (Bundle.main.object(forInfoDictionaryKey: "SourceURL") as? String).flatMap { $0.isEmpty ? nil : URL(string: $0) }

    private func row(_ server: Server) -> some View {
        HStack(spacing: 0) {
            Button {
                if server.supported { tunnel.use(server) } else { failure = "\(server.modeLabel): к «\(server.name)» подключиться нельзя" }
            } label: {
                HStack(spacing: 12) {
                    Image(systemName: "checkmark").foregroundStyle(Palette.colorOnSurfaceVariant).frame(width: 24).opacity(server == store.selected ? 1 : 0)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(server.name).font(.headline)
                        Text(server.subtitle).font(.footnote).foregroundStyle(Palette.colorOnSurfaceVariant)
                    }
                    .multilineTextAlignment(.leading)
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            .accessibilityAddTraits(server == store.selected ? .isSelected : [])
            NavigationLink { ServerEditView(original: server.name) } label: { icon("pencil").accessibilityLabel("Изменить \(server.name)") }
            Button { deleting = server.name } label: { icon("trash.fill").accessibilityLabel("Удалить \(server.name)") }
        }
        .buttonStyle(.plain)
        .padding(EdgeInsets(top: 4, leading: 16, bottom: 4, trailing: 4))
    }

    /// A card that opens and closes at a tap.
    private func fold(_ key: String, _ title: String, _ what: String, @ViewBuilder content: () -> some View) -> some View {
        VStack(spacing: 0) {
            Button { if open.remove(key) == nil { open.insert(key) } } label: {
                HStack {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(title).font(.headline)
                        Text(what).font(.footnote).foregroundStyle(Palette.colorOnSurfaceVariant)
                    }
                    .multilineTextAlignment(.leading)
                    Spacer(minLength: 0)
                    Image(systemName: open.contains(key) ? "chevron.up" : "chevron.down").foregroundStyle(Palette.colorOnSurfaceVariant)
                }
                .padding(EdgeInsets(top: 10, leading: 16, bottom: 10, trailing: 16))
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityValue(open.contains(key) ? "Развёрнуто" : "Свёрнуто")
            if open.contains(key) { content() }
        }
        .card()
    }

    /// A line of a card: what it opens, and how things stand there.
    private func line(_ title: String, _ value: String = "") -> some View {
        HStack {
            Text(title).font(.headline)
            Spacer(minLength: 0)
            Text(value).font(.subheadline).foregroundStyle(Palette.colorOnSurfaceVariant)
            Image(systemName: "chevron.right").font(.footnote).foregroundStyle(Palette.colorOnSurfaceVariant).accessibilityHidden(true)
        }
        .padding(.horizontal, 16)
        .frame(minHeight: 48)
        .contentShape(Rectangle())
    }

    private var ways: Core.Transports { Core.transports(store.backup, store.selected?.name ?? "") }

    private func way(_ name: String, _ on: Bool) -> Binding<Bool> {
        Binding(get: { on }, set: { now in
            do { try tunnel.setTransport(name, now) } catch { failure = error.localizedDescription }
        })
    }

    private var known: Bool { store.selected != nil } // the numbers are the chosen server's

    private func askConns(_ name: String, _ now: Int) { count = "\(now)"; counting = name }

    private func option(_ title: String, _ what: String, _ on: Binding<Bool>, edit: (() -> Void)? = nil) -> some View {
        toggle(title, what, on, edit: edit).card()
    }

    private func toggle(_ title: String, _ what: String, _ on: Binding<Bool>, edit: (() -> Void)? = nil) -> some View {
        Toggle(isOn: on) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text(title).font(.headline)
                    Text(what).font(.footnote).foregroundStyle(Palette.colorOnSurfaceVariant)
                }
                Spacer(minLength: 0)
                if let edit { Button(action: edit) { icon("pencil").accessibilityLabel("Число соединений через \(title)") }.buttonStyle(.plain) }
            }
        }
        .tint(Palette.colorPrimary)
        .padding(EdgeInsets(top: 10, leading: 16, bottom: 10, trailing: 16))
    }

    private func icon(_ name: String) -> some View {
        Image(systemName: name).fontWeight(.bold).foregroundStyle(Palette.colorPrimary).frame(width: 44, height: 44).contentShape(Rectangle())
    }

    private func paste() {
        guard let text = UIPasteboard.general.string, !text.isEmpty else { failure = "В буфере обмена ничего нет"; return }
        apply(text)
    }

    private func scan() {
        AVCaptureDevice.requestAccess(for: .video) { allowed in
            Task { @MainActor in
                if !allowed { failure = "Нет доступа к камере. Разрешите его в «Настройках» iPhone: privet@ndrei → «Камера»." }
                else if AVCaptureDevice.default(for: .video) == nil { failure = "Камера недоступна" }
                else { scanning = true }
            }
        }
    }

    private func apply(_ text: String) {
        do { link = try Core.applyLink(store.backup, text) } catch { failure = error.localizedDescription }
    }
}

extension View {
    /// Asks before the named server is deleted; one in use is not.
    func deletePrompt(_ name: Binding<String?>, failure: Binding<String?>, done: @escaping () -> Void = {}) -> some View {
        modifier(DeletePrompt(name: name, failure: failure, done: done))
    }
}

private struct DeletePrompt: ViewModifier {
    @EnvironmentObject private var store: Store
    @EnvironmentObject private var tunnel: Tunnel
    @Binding var name: String?
    @Binding var failure: String?
    let done: () -> Void

    func body(content: Content) -> some View {
        content.alert("Удалить сервер «\(name ?? "")»?", isPresented: Binding(get: { name != nil }, set: { if !$0 { name = nil } }), presenting: name) { server in
            Button("Удалить", role: .destructive) {
                if tunnel.running, tunnel.server == server { failure = "Сначала отключитесь от этого сервера"; return }
                do { try store.delete(server); done() } catch { failure = error.localizedDescription }
            }
            Button("Отмена", role: .cancel) {}
        } message: { _ in Text("Его настройки, включая пароль, будут удалены с телефона.") }
    }
}

/// NOTICE, LICENSE and the libraries' licences of the repository, as they are.
private struct LicenseView: View {
    private let paragraphs = ["NOTICE", "LICENSE", "THIRD_PARTY_LICENSES.txt"].flatMap { name -> [String] in
        guard let url = Bundle.main.url(forResource: name, withExtension: nil), let text = try? String(contentsOf: url, encoding: .utf8) else { return [] }
        return text.components(separatedBy: "\n\n")
    }

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 10) { // by paragraph: one Text this long is slow
                ForEach(paragraphs.indices, id: \.self) { Text(paragraphs[$0]) }
            }
            .font(.footnote)
            .foregroundStyle(Palette.colorOnSurface)
            .textSelection(.enabled)
            .padding(16)
        }
        .screen("Авторы и лицензия")
    }
}
