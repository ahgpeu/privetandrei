import SwiftUI

/// What goes past the VPN by its name: the ready services, a check each, and the user's own sites.
struct ExclusionsView: View {
    @EnvironmentObject private var store: Store
    @EnvironmentObject private var tunnel: Tunnel
    @State private var before: String? // what the tunnel has: it starts again once, when the screen is left
    @State private var adding = false
    @State private var site = ""
    @State private var failure: String?

    var body: some View {
        ScrollView {
            VStack(spacing: 8) {
                VStack(spacing: 0) { ForEach(Core.services, content: check) }.card()
                if !store.ownSites.isEmpty {
                    Header("Добавлено вами")
                    VStack(spacing: 0) { ForEach(store.ownSites, id: \.self, content: own) }.card()
                }
                Button { site = ""; adding = true } label: { Label("Добавить сайт", systemImage: "plus") }.buttonStyle(AppButton(kind: .tonal))
            }
            .padding(16)
        }
        .screen("Набор исключений")
        .alert("Добавить сайт", isPresented: $adding) {
            TextField("rbc.ru", text: $site).keyboardType(.URL).textInputAutocapitalization(.never).autocorrectionDisabled()
            Button("Добавить") { do { try store.addSite(site) } catch { failure = error.localizedDescription } }
            Button("Отмена", role: .cancel) {}
        } message: { Text("Разделы сайта добавятся сами.") }
        .failureAlert("Не получилось", $failure)
        .onAppear { if before == nil { before = store.around } }
        .onDisappear {
            if let before, before != store.around { tunnel.restart() }
            before = nil
        }
    }

    private func check(_ service: Core.Service) -> some View {
        let on = !store.servicesOff.contains(service.id)
        return Button { if on { store.servicesOff.insert(service.id) } else { store.servicesOff.remove(service.id) } } label: {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text(service.name).font(.headline)
                    if !service.note.isEmpty { Text(service.note).font(.footnote).foregroundStyle(Palette.colorOnSurfaceVariant) }
                }
                Spacer(minLength: 0)
                Image(systemName: on ? "checkmark.circle.fill" : "circle").font(.title3).foregroundStyle(on ? Palette.colorPrimary : Palette.colorOutline)
            }
            .padding(.horizontal, 16)
            .frame(minHeight: 50)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(service.note.isEmpty ? service.name : "\(service.name), \(service.note)")
        .accessibilityAddTraits(on ? [.isButton, .isSelected] : .isButton)
    }

    private func own(_ name: String) -> some View {
        HStack {
            Text(name).font(.headline)
            Spacer(minLength: 0)
            Button { store.ownSites.removeAll { $0 == name } } label: {
                Image(systemName: "trash.fill").fontWeight(.bold).foregroundStyle(Palette.colorPrimary).frame(width: 44, height: 44).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Удалить \(name)")
        }
        .padding(EdgeInsets(top: 3, leading: 16, bottom: 3, trailing: 4))
    }
}
