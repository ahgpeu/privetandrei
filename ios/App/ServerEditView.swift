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
    @State private var deleting: String?
    @State private var revealed: Set<String> = [] // the passwords shown as text

    var body: some View {
        ScrollView {
            if let binding = Binding($fields) { form(binding).padding(16) }
        }
        .screen(original.isEmpty ? "Новый сервер" : original)
        .toolbar {
            if !original.isEmpty {
                Button { deleting = original } label: { Image(systemName: "trash.fill").foregroundStyle(Palette.colorOnSurfaceVariant).accessibilityLabel("Удалить") }
            }
        }
        .onAppear(perform: load)
        .failureAlert("Не получилось", $failure)
        .deletePrompt($deleting, failure: $failure) { dismiss() }
    }

    private func load() {
        guard fields == nil else { return }
        do {
            var f = try Core.fields(store.backup, original)
            if original.isEmpty { f.useWrapA = true } // shortcut: a new server is WRAP-A only, as on Android
            fields = f
        } catch { failure = error.localizedDescription }
    }

    private func form(_ f: Binding<ServerFields>) -> some View {
        let problems = Core.problems(f.wrappedValue)
        let wrapA = f.wrappedValue.useWrapA
        return VStack(spacing: 12) {
            Note(wrapA ? "WRAP-A: ключи WireGuard выдаёт сервер, нужны только адрес и пароль сервера."
                : "SRTP: ключи WireGuard хранятся на телефоне, открытый ключ клиента нужно добавить на сервер.")
            field("serverName", "Имя", f.serverName, problems, help: "Как сервер будет называться в списке", prompt: "Мой сервер")
            field("peerAddress", "Адрес сервера и порт", f.peerAddress, problems, help: "Например 203.0.113.5:56000", prompt: "адрес:порт")
            if wrapA {
                field("wrapAPassword", "Пароль сервера", f.wrapAPassword, problems, secret: true, help: "Выдаёт владелец сервера")
            } else {
                wireGuard(f, problems)
            }
            Header("Дополнительно")
            labelled("numConnections", "Соединений через VK", problems, help: "Больше соединений — выше скорость") {
                TextField("30", value: f.numConnections, format: .number.grouping(.never)).keyboardType(.numberPad)
                    .onChange(of: f.wrappedValue.numConnections) { _ in touched.insert("numConnections") }
            }
            field("turnServerOverride", "Свои TURN-релеи (необязательно)", f.turnServerOverride, problems, help: "host:port[,host:port] или $vkurls")
            Toggle("UDP до релея (обычно TCP)", isOn: f.useUDP).foregroundStyle(Palette.colorOnSurface).padding(.horizontal, 4)
            Button("Сохранить", action: save).buttonStyle(AppButton(kind: .filled)).padding(.top, 4)
        }
    }

    @ViewBuilder private func wireGuard(_ f: Binding<ServerFields>, _ problems: [String: String]) -> some View {
        field("peerPublicKey", "Открытый ключ сервера", f.peerPublicKey, problems, help: "С сервера: wg show")
        field("privateKey", "Закрытый ключ клиента", f.privateKey, problems, secret: true)
        if let peer = f.wrappedValue.peerBlock {
            Button("Скопировать [Peer] для сервера") { UIPasteboard.general.string = peer }.buttonStyle(AppButton())
        }
        field("presharedKey", "Общий ключ PSK (необязательно)", f.presharedKey, problems, secret: true)
        field("tunnelAddress", "Адрес телефона в туннеле", f.tunnelAddress, problems, prompt: "10.66.66.3/24")
        field("dnsServers", "DNS в туннеле", f.dnsServers, problems, prompt: "1.1.1.1, 8.8.8.8")
        field("dionLink", "Своя комната DION (необязательно)", f.dionLink, problems, help: f.wrappedValue.dionSet
            ? "Комната уже задана, но не показывается. Чтобы заменить её, вставьте ссылку на свою" : "Второй путь к серверу, кроме VK", prompt: "https://dion.vc/event/…")
    }

    private func field(_ key: String, _ title: String, _ value: Binding<String>, _ problems: [String: String],
                       secret: Bool = false, help: String? = nil, prompt: String = "") -> some View {
        labelled(key, title, problems, help: help) {
            HStack {
                Group {
                    if secret, !revealed.contains(key) { SecureField(prompt, text: value) } else { TextField(prompt, text: value) }
                }
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .textContentType(.oneTimeCode) // not a login: iOS must not offer to save or fill a password here
                .onChange(of: value.wrappedValue) { _ in touched.insert(key) }
                if secret {
                    Button { revealed.formSymmetricDifference([key]) } label: {
                        Image(systemName: revealed.contains(key) ? "eye.slash" : "eye").foregroundStyle(Palette.colorOnSurfaceVariant)
                            .accessibilityLabel(revealed.contains(key) ? "Скрыть" : "Показать")
                    }
                }
            }
        }
    }

    private func labelled<Content: View>(_ key: String, _ title: String, _ problems: [String: String], help: String? = nil, @ViewBuilder _ content: () -> Content) -> some View {
        let problem = touched.contains(key) ? problems[key] : nil
        return VStack(alignment: .leading, spacing: 4) {
            Text(title).font(.caption)
            content().foregroundStyle(Palette.colorOnSurface).padding(.horizontal, 14).frame(minHeight: 48)
                .overlay(RoundedRectangle(cornerRadius: 4).strokeBorder(problem == nil ? Palette.colorOutline : Palette.colorError))
            if let line = problem ?? help { Text(line).font(.caption) }
        }
        .foregroundStyle(problem == nil ? Palette.colorOnSurfaceVariant : Palette.colorError)
        .frame(maxWidth: .infinity, alignment: .leading)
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
