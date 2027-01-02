import SwiftUI

/// The sites whose traffic goes around the VPN: a list typed or pasted by hand.
struct SitesView: View {
    @EnvironmentObject private var store: Store
    @EnvironmentObject private var tunnel: Tunnel
    @Environment(\.dismiss) private var dismiss
    @State private var text = ""
    @State private var problem: String?

    var body: some View {
        ScrollView {
            VStack(spacing: 8) {
                Note("Эти сайты открываются напрямую, с вашим обычным адресом, вместе со всеми их разделами вроде lk.gosuslugi.ru. Строка ru — это все сайты на .ru.")
                VStack(alignment: .leading, spacing: 4) {
                    Text("Сайты, по одному в строке").font(.caption)
                    TextField("gosuslugi.ru\nsberbank.ru", text: $text, axis: .vertical)
                        .lineLimit(6...)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .keyboardType(.URL)
                        .foregroundStyle(Palette.colorOnSurface)
                        .padding(14)
                        .overlay(RoundedRectangle(cornerRadius: 4).strokeBorder(problem == nil ? Palette.colorOutline : Palette.colorError))
                        .onChange(of: text) { _ in problem = nil }
                    if let problem { Text(problem).font(.caption) }
                }
                .foregroundStyle(problem == nil ? Palette.colorOnSurfaceVariant : Palette.colorError)
                .padding(.top, 8)
                Button("Сохранить") {
                    do { try tunnel.setSites(text); dismiss() } catch { problem = error.localizedDescription }
                }
                .buttonStyle(AppButton(kind: .filled))
            }
            .padding(16)
        }
        .screen("Свои сайты мимо VPN")
        .onAppear { text = store.sites }
    }
}
