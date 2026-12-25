import SwiftUI

/// The log of the app, the extension and the core: one file in the App Group.
struct LogView: View {
    @State private var text = ""
    @State private var copied = false
    private let refresh = Timer.publish(every: 2, on: .main, in: .common).autoconnect()

    var body: some View {
        ScrollViewReader { scroll in
            ScrollView {
                Text(text.suffix(20_000)).font(.system(size: 11, design: .monospaced)).textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading).padding(12)
                Color.clear.frame(height: 1).id("end")
            }
            .onAppear { text = Self.tail(); scroll.scrollTo("end") }
            .toolbar {
                ToolbarItemGroup(placement: .navigationBarTrailing) {
                    Button { scroll.scrollTo("end") } label: { Image(systemName: "arrow.down.to.line").accessibilityLabel("В конец") }
                    Button { UIPasteboard.general.string = text; copied = true } label: {
                        Image(systemName: copied ? "checkmark" : "doc.on.doc").accessibilityLabel(copied ? "Скопировано" : "Копировать")
                    }
                    // shortcut: the last 200 KB as text, not the file; enough for a report
                    ShareLink(item: text, subject: Text("privet@ndrei: лог")).accessibilityLabel("Поделиться")
                }
            }
        }
        .onReceive(refresh) { _ in
            let new = Self.tail()
            if new != text { text = new; copied = false }
        }
        .background(Color("Background"))
        .navigationTitle("Лог")
        .navigationBarTitleDisplayMode(.inline)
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
