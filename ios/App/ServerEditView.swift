import SwiftUI

/// One server, edited by hand. WRAP-A needs only the address and the server's password: the server hands out the
/// WireGuard side itself. SRTP (an imported server) keeps its keys, tunnel address and DNS.
struct ServerEditView: View {
    let original: String // "" = a new server

    @EnvironmentObject private var store: Store
    @EnvironmentObject private var tunnel: Tunnel
    @Environment(\.dismiss) private var dismiss
    @State private var fields: ServerFields?
    @State private var touched: Set<String> = [] // a field shows its problem once it was edited, or after Save
    @State private var failure: String?

    var body: some View {
        Form {
            if let binding = Binding($fields) { form(binding) }
        }
        .appBackground()
        .navigationTitle(original.isEmpty ? "Новый сервер" : original)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .cancellationAction) { Button("Отмена") { dismiss() } }
            ToolbarItem(placement: .confirmationAction) { Button("Сохранить", action: save).disabled(fields == nil) }
        }
        .onAppear(perform: load)
        .failureAlert("Не сохранено", $failure)
    }

    private func load() {
        guard fields == nil else { return }
        do {
            var f = try Core.fields(store.backup, original)
            if original.isEmpty { f.useWrapA = true } // shortcut: a new server is WRAP-A only, as on Android
            fields = f
        } catch { failure = error.localizedDescription }
    }

    @ViewBuilder private func form(_ f: Binding<ServerFields>) -> some View {
        let problems = Core.problems(f.wrappedValue)
        Section {
            field("serverName", "Имя", f.serverName, problems, prompt: "Мой сервер")
            field("peerAddress", "Адрес сервера и порт", f.peerAddress, problems, prompt: "203.0.113.5:56000")
            if f.wrappedValue.useWrapA { field("wrapAPassword", "Пароль сервера", f.wrapAPassword, problems, secret: true, prompt: "Выдаёт владелец сервера") }
        } footer: {
            Text(f.wrappedValue.useWrapA ? "WRAP-A: ключи WireGuard выдаёт сервер, нужны только адрес и пароль сервера."
                : "SRTP: ключи WireGuard хранятся на телефоне, открытый ключ клиента нужно добавить на сервер.")
        }
        if !f.wrappedValue.useWrapA {
            Section("WireGuard") {
                field("peerPublicKey", "Открытый ключ сервера", f.peerPublicKey, problems)
                field("privateKey", "Закрытый ключ клиента", f.privateKey, problems, secret: true)
                field("presharedKey", "Общий ключ PSK (необязательно)", f.presharedKey, problems, secret: true)
                field("tunnelAddress", "Адрес телефона в туннеле", f.tunnelAddress, problems, prompt: "10.66.66.3/24")
                field("dnsServers", "DNS в туннеле", f.dnsServers, problems, prompt: "1.1.1.1, 8.8.8.8")
                if let peer = f.wrappedValue.peerBlock {
                    Button("Скопировать [Peer] для сервера") { UIPasteboard.general.string = peer }
                }
            }
        }
        Section("Дополнительно") {
            labelled("numConnections", "Соединений", problems) {
                TextField("30", value: f.numConnections, format: .number.grouping(.never)).keyboardType(.numberPad)
                    .onChange(of: f.wrappedValue.numConnections) { _ in touched.insert("numConnections") }
            }
            field("turnServerOverride", "Свои TURN-релеи (необязательно)", f.turnServerOverride, problems, prompt: "host:port[,host:port]")
            Toggle("UDP до релея (обычно TCP)", isOn: f.useUDP)
        }
    }

    private func field(_ key: String, _ title: String, _ value: Binding<String>, _ problems: [String: String],
                       secret: Bool = false, prompt: String = "") -> some View {
        labelled(key, title, problems) {
            Group {
                if secret { SecureField(prompt, text: value) } else { TextField(prompt, text: value) }
            }
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
            .textContentType(.oneTimeCode) // not a login: iOS must not offer to save or fill a password here
            .onChange(of: value.wrappedValue) { _ in touched.insert(key) }
        }
    }

    private func labelled<Content: View>(_ key: String, _ title: String, _ problems: [String: String], @ViewBuilder _ content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title).font(.caption).foregroundStyle(.secondary)
            content()
            if touched.contains(key), let problem = problems[key] { Text(problem).font(.caption).foregroundStyle(.red) }
        }
    }

    private func save() {
        guard let fields else { return }
        let problems = Core.problems(fields)
        touched.formUnion(problems.keys)
        guard problems.isEmpty else { return }
        do {
            _ = try store.saveServer(original: original, fields)
            dismiss()
        } catch { failure = error.localizedDescription }
    }
}
