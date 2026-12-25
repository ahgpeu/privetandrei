import SwiftUI
import UniformTypeIdentifiers

/// The servers and their import: all there is to set up.
struct SettingsView: View {
    @EnvironmentObject private var store: Store
    @EnvironmentObject private var tunnel: Tunnel
    @State private var editing: Editing?
    @State private var deleting: Server?
    @State private var link: Core.Edit?
    @State private var failure: String?
    @State private var choosingFile = false
    @State private var imported: Imported?

    private struct Editing: Identifiable { let name: String; var id: String { name } } // "" = a new server
    private struct Imported { let backup: String; let count: Int }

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
                Button("Импорт полного бэкапа (JSON)") { choosingFile = true }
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
        .fileImporter(isPresented: $choosingFile, allowedContentTypes: [.json, .plainText]) { result in
            attempt { imported = try read(result.get()) }
        }
        .alert("Заменить все настройки?", isPresented: Binding(get: { imported != nil }, set: { if !$0 { imported = nil } }), presenting: imported) { new in
            Button("Заменить", role: .destructive) { attempt { try store.save(new.backup) } }
            Button("Отмена", role: .cancel) {}
        } message: { Text("В бэкапе серверов: \($0.count). Текущие серверы будут заменены.") }
    }

    private func row(_ server: Server) -> some View {
        HStack(spacing: 12) {
            Button {
                if server.supported { tunnel.use(server) } else { failure = "\(server.modeLabel): к «\(server.name)» подключиться нельзя" }
            } label: {
                HStack(spacing: 12) {
                    Image(systemName: "checkmark").foregroundStyle(Color.accentColor).opacity(server == store.selected ? 1 : 0)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(server.name).font(.headline).foregroundStyle(.primary)
                        Text(server.subtitle).font(.subheadline).foregroundStyle(.secondary)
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
        }
    }

    private func paste() {
        guard let text = UIPasteboard.general.string, !text.isEmpty else { failure = "В буфере обмена ничего нет"; return }
        attempt { link = try Core.applyLink(store.backup, text) }
    }

    private func read(_ url: URL) throws -> Imported {
        let scoped = url.startAccessingSecurityScopedResource()
        defer { if scoped { url.stopAccessingSecurityScopedResource() } }
        let text = try String(contentsOf: url, encoding: .utf8)
        return Imported(backup: text, count: try Core.servers(text).count)
    }

    private func attempt(_ body: () throws -> Void) {
        do { try body() } catch { failure = error.localizedDescription }
    }
}
