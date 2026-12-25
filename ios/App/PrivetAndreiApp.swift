import SwiftUI

@main
struct PrivetAndreiApp: App {
    @StateObject private var store: Store
    @StateObject private var tunnel: Tunnel

    init() {
        wgSetTimezoneOffset(Int32(TimeZone.current.secondsFromGMT()))
        if let path = SharedLogger.shared.logFilePath { wgSetLogFilePath(path) } // the calls are prepared in this process: the same log
        let store = Store()
        _store = StateObject(wrappedValue: store)
        _tunnel = StateObject(wrappedValue: Tunnel(store: store))
    }

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(store)
                .environmentObject(tunnel)
                .preferredColorScheme(.dark)
                .tint(.accentColor)
        }
    }
}

/// Two tabs, as on Android: the tunnel's state with the connect button, and the log. Everything to set up is in Settings.
struct RootView: View {
    @EnvironmentObject private var store: Store
    @EnvironmentObject private var tunnel: Tunnel
    @Environment(\.scenePhase) private var scene
    @State private var link: Core.Edit? // a link waiting for the user's yes
    @State private var linkFailure: String?
    private let second = Timer.publish(every: 1, on: .main, in: .common).autoconnect()

    var body: some View {
        TabView {
            NavigationStack { StatusView() }.tabItem { Label("Состояние", systemImage: "shield") }
            NavigationStack { LogView() }.tabItem { Label("Лог", systemImage: "doc.plaintext") }
        }
        .onReceive(second) { _ in if scene == .active { tunnel.poll() } }
        .onOpenURL { url in
            do { link = try Core.applyLink(store.backup, url.absoluteString) } catch { linkFailure = error.localizedDescription }
        }
        .linkPrompt($link, failure: $linkFailure)
    }
}

extension View {
    /// The two alerts of a server link: what it would change, and why it was refused.
    func linkPrompt(_ link: Binding<Core.Edit?>, failure: Binding<String?>) -> some View { modifier(LinkPrompt(link: link, failure: failure)) }

    func failureAlert(_ title: String, _ failure: Binding<String?>) -> some View {
        alert(title, isPresented: Binding(get: { failure.wrappedValue != nil }, set: { if !$0 { failure.wrappedValue = nil } }),
              presenting: failure.wrappedValue) { _ in Button("Понятно", role: .cancel) {} } message: { Text($0) }
    }

    func appBackground() -> some View { scrollContentBackground(.hidden).background(Color("Background")) }
}

private struct LinkPrompt: ViewModifier {
    @EnvironmentObject private var store: Store
    @Binding var link: Core.Edit?
    @Binding var failure: String?

    func body(content: Content) -> some View {
        content
            .alert("Применить ссылку?", isPresented: Binding(get: { link != nil }, set: { if !$0 { link = nil } }), presenting: link) { edit in
                Button("Применить") {
                    do { try store.save(edit.backup) } catch { failure = error.localizedDescription }
                }
                Button("Отмена", role: .cancel) {}
            } message: { Text($0.summary) }
            .failureAlert("Не получилось", $failure)
    }
}
