import SwiftUI

/// The log of the app, the extension and the core: one file in the App Group.
struct LogView: View {
    @State private var text = ""
    @State private var copied = false
    @State private var clearing = false
    private let refresh = Timer.publish(every: 2, on: .main, in: .common).autoconnect()

    var body: some View {
        ScrollViewReader { scroll in
            VStack(spacing: 0) {
                HStack(spacing: 8) {
                    Button(copied ? "Скопировано" : "Копировать") { UIPasteboard.general.string = text; copied = true }
                    // shortcut: the last 200 KB as text, not the file; enough for a report
                    ShareLink(item: text, subject: Text("privet@ndrei: лог")) { Text("Поделиться") }
                    Spacer()
                    Button { clearing = true } label: {
                        Image(systemName: "trash.fill").fontWeight(.bold).foregroundStyle(Palette.colorPrimary).frame(width: 44, height: 44).contentShape(Rectangle())
                            .accessibilityLabel("Очистить лог")
                    }
                    .buttonStyle(.plain)
                }
                .buttonStyle(AppButton(wide: false))
                .padding(.horizontal, 12).padding(.vertical, 4)
                ScrollView {
                    Text(text.suffix(20_000)).font(.system(size: 11, design: .monospaced)).foregroundStyle(Palette.colorOnSurfaceVariant).textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading).padding(12)
                    Color.clear.frame(height: 1).id("end")
                }
            }
            .onAppear { text = Self.tail(); scroll.scrollTo("end") }
            .toolbar {
                Button { scroll.scrollTo("end") } label: { Image(systemName: "arrow.down.to.line").foregroundStyle(Palette.colorOnSurfaceVariant).accessibilityLabel("В конец") }
            }
        }
        .onReceive(refresh) { _ in
            let new = Self.tail()
            if new != text { text = new; copied = false }
        }
        .alert("Очистить лог?", isPresented: $clearing) {
            Button("Очистить", role: .destructive) { SharedLogger.shared.clearLogs(); text = ""; copied = false }
            Button("Отмена", role: .cancel) {}
        }
        .screen("Лог")
    }

    private static func tail(_ limit: UInt64 = 200_000) -> String {
        guard let url = SharedLogger.shared.logFileURL else { return "Лог недоступен: приложение подписано без общей папки (App Group)." }
        guard let file = try? FileHandle(forReadingFrom: url) else { return "" }
        defer { try? file.close() }
        let size = (try? file.seekToEnd()) ?? 0
        try? file.seek(toOffset: size > limit ? size - limit : 0)
        let text = String(decoding: (try? file.readToEnd()) ?? Data(), as: UTF8.self)
        return size > limit ? String(text.drop { $0 != "\n" }.dropFirst()) : text
    }
}
