import SwiftUI

/// The servers, a link to add one, and what the app is.
struct SettingsView: View {
    @EnvironmentObject private var store: Store
    @EnvironmentObject private var tunnel: Tunnel
    @State private var editing: Editing?
    @State private var deleting: Server?
    @State private var link: Core.Edit?
    @State private var failure: String?

    private struct Editing: Identifiable { let name: String; var id: String { name } } // "" = a new server

    var body: some View {
        List {
            Section {
                ForEach(store.servers, content: row)
                Button { editing = Editing(name: "") } label: { Label("Добавить сервер", systemImage: "plus") }
            } header: { Text("Серверы") } footer: {
                Text(store.servers.isEmpty
                    ? "Серверов пока нет. Нужны адрес с портом и пароль сервера. Или вставьте ссылку privetandrei://, которую вам прислали."
                    : "Нажмите на сервер, чтобы подключаться через него. Карандаш — изменить, смахните влево — удалить.")
            }
            Section("Импорт") {
                Button("Вставить ссылку privetandrei:// из буфера", action: paste)
            }
            Section {
                NavigationLink("Авторы и лицензия") { LicenseView() }
                if let source = Self.source { Link("Исходный код", destination: source) }
            } header: { Text("О приложении") } footer: {
                Text("privet@ndrei \(Self.version). Свободная программа, GPL-3.0, на основе vk-turn-proxy.")
            }
        }
        .appBackground()
        .navigationTitle("Настройки")
        .navigationBarTitleDisplayMode(.inline)
        .sheet(item: $editing) { e in NavigationStack { ServerEditView(original: e.name) } }
        .linkPrompt($link, failure: $failure)
        .confirmationDialog("Удалить сервер «\(deleting?.name ?? "")»?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
                            titleVisibility: .visible, presenting: deleting) { server in
            Button("Удалить", role: .destructive) { attempt { try store.delete(server.name) } }
            Button("Отмена", role: .cancel) {}
        } message: { _ in Text("Его настройки, включая пароль, будут удалены с телефона.") }
    }

    private static let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""
    /// GPL: the app says where its source is. SOURCE_URL in project.yml; empty while there is no such page.
    private static let source = (Bundle.main.object(forInfoDictionaryKey: "SourceURL") as? String).flatMap { $0.isEmpty ? nil : URL(string: $0) }

    private func row(_ server: Server) -> some View {
        HStack(spacing: 12) {
            Button {
                if server.supported { tunnel.use(server) } else { failure = "\(server.modeLabel): к «\(server.name)» подключиться нельзя" }
            } label: {
                HStack(spacing: 12) {
                    Image(systemName: "checkmark").foregroundStyle(Color.accentColor).opacity(server == store.selected ? 1 : 0)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(server.name).font(.headline).foregroundStyle(Color.primary)
                        Text(server.subtitle).font(.subheadline).foregroundStyle(Color.secondary)
                    }
                    Spacer()
                }
                .contentShape(Rectangle())
            }
            .accessibilityAddTraits(server == store.selected ? .isSelected : [])
            Button { editing = Editing(name: server.name) } label: {
                Image(systemName: "pencil").frame(width: 44, height: 44).accessibilityLabel("Изменить \(server.name)")
            }
        }
        .buttonStyle(.borderless) // two buttons in one row: each takes only its own taps
        .swipeActions {
            Button("Удалить", role: .destructive) {
                if tunnel.running, tunnel.server == server.name { failure = "Сначала отключитесь от этого сервера" } else { deleting = server }
            }
            .tint(.red) // the app's own tint would win over the role's red
        }
    }

    private func paste() {
        guard let text = UIPasteboard.general.string, !text.isEmpty else { failure = "В буфере обмена ничего нет"; return }
        attempt { link = try Core.applyLink(store.backup, text) }
    }

    private func attempt(_ body: () throws -> Void) {
        do { try body() } catch { failure = error.localizedDescription }
    }
}

/// NOTICE and LICENSE of the repository, as they are.
private struct LicenseView: View {
    private let paragraphs = ["NOTICE", "LICENSE"].flatMap { name -> [String] in
        guard let url = Bundle.main.url(forResource: name, withExtension: nil), let text = try? String(contentsOf: url, encoding: .utf8) else { return [] }
        return text.components(separatedBy: "\n\n")
    }

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 10) { // by paragraph: one Text this long is slow
                ForEach(paragraphs.indices, id: \.self) { Text(paragraphs[$0]) }
            }
            .font(.footnote)
            .textSelection(.enabled)
            .padding(16)
        }
        .background(Color("Background"))
        .navigationTitle("Авторы и лицензия")
        .navigationBarTitleDisplayMode(.inline)
    }
}
