// SPDX-License-Identifier: MIT
import CoreImage.CIFilterBuiltins
import SwiftUI

// privet@ndrei at home for the Mac: the window over ../main_darwin.go, a twin of ../main_windows.go.

struct Device: Decodable, Identifiable, Equatable {
    let name, ip, link: String
    let online: Bool
    let down, up: Int64
    var id: String { ip }
}

struct Status: Decodable, Equatable {
    var error = "", fail = ""
    var ready = false, lan = false
    var people: [Device] = []
    var online: Int { people.filter(\.online).count }
}

@MainActor final class Home: ObservableObject {
    static let shared = Home()
    @Published private(set) var now = Status()
    @Published var chosen: String?
    let folder = URL.applicationSupportDirectory.appending(path: "privetandrei-home")
    private var awake: NSObjectProtocol?

    /// Returns what went wrong, empty when nothing did.
    @discardableResult func tell(_ what: String, _ a: String = "", _ b: String = "") -> String {
        guard let said = what.withCString({ w in a.withCString { a in b.withCString { b in
            homeDo(UnsafeMutablePointer(mutating: w), UnsafeMutablePointer(mutating: a), UnsafeMutablePointer(mutating: b)) } } }) else { return "" }
        defer { homeFree(said) }
        guard let next = try? JSONDecoder().decode(Status.self, from: Data(String(cString: said).utf8)) else { return "" }
        if what == "add", next.error.isEmpty { chosen = next.people.last?.ip }
        if !next.people.contains(where: { $0.ip == chosen }) { chosen = next.people.first?.ip }
        if next != now { now = next }
        return next.error
    }

    func start() {
        // the Mac does not sleep of itself while the program runs; the screen may go dark
        awake = ProcessInfo.processInfo.beginActivity(options: [.userInitiated, .idleSystemSleepDisabled], reason: "privet@ndrei: телефоны ходят через этот компьютер")
        let v = ProcessInfo.processInfo.operatingSystemVersion
        try? FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let wrong = tell("start", folder.path, "\(v.majorVersion).\(v.minorVersion).\(v.patchVersion)")
        if !wrong.isEmpty {
            ask("Программа не запустилась", wrong, ["Закрыть"])
            exit(1)
        }
        Timer.scheduledTimer(withTimeInterval: 1, repeats: true) { _ in MainActor.assumeIsolated { _ = Home.shared.tell("look") } }
    }

    var head: String {
        if !now.ready { return now.fail.isEmpty ? "Подключается к VK" : "Нет связи с VK" }
        return now.people.isEmpty ? "Дом готов" : "Дом готов, на связи: \(now.online)"
    }

    var detail: String {
        if !now.ready { return now.fail.isEmpty ? "Обычно это несколько секунд." : now.fail + " Программа пробует подключиться сама." }
        if now.people.isEmpty { return "Добавьте устройство и отсканируйте его код в приложении privet@ndrei на телефоне." }
        return "Окно можно закрыть, программа останется вверху экрана. Mac сам не уснёт, экран может погаснуть. Крышку ноутбука не закрывайте."
    }
}

/// True for the first button.
@MainActor @discardableResult func ask(_ title: String, _ text: String, _ buttons: [String]) -> Bool {
    let box = NSAlert()
    box.messageText = title
    box.informativeText = text
    buttons.forEach { box.addButton(withTitle: $0) }
    NSApp.activate(ignoringOtherApps: true)
    return box.runModal() == .alertFirstButtonReturn
}

/// Asks for a name until it is good or the person gives up.
@MainActor func askName(_ was: String, _ button: String, _ take: (String) -> String) {
    let field = NSTextField(string: was)
    field.frame = NSRect(x: 0, y: 0, width: 260, height: 24)
    var text = "Например, «Мамин телефон»"
    while true {
        let box = NSAlert()
        box.messageText = "Как назвать устройство?"
        box.informativeText = text
        box.accessoryView = field
        box.addButton(withTitle: button)
        box.addButton(withTitle: "Отмена")
        box.window.initialFirstResponder = field
        guard box.runModal() == .alertFirstButtonReturn else { return }
        text = take(field.stringValue)
        if text.isEmpty { return }
    }
}

final class Delegate: NSObject, NSApplicationDelegate {
    func applicationWillFinishLaunching(_: Notification) {
        let me = NSRunningApplication.current
        if let other = NSRunningApplication.runningApplications(withBundleIdentifier: Bundle.main.bundleIdentifier ?? "").first(where: { $0 != me }) {
            other.activate()
            exit(0)
        }
        Home.shared.start()
    }

    func applicationShouldTerminateAfterLastWindowClosed(_: NSApplication) -> Bool { false }

    func applicationShouldTerminate(_: NSApplication) -> NSApplication.TerminateReply {
        Home.shared.tell("look")
        if Home.shared.now.online > 0, !ask("Закрыть программу?", "Подключённые устройства останутся без интернета.", ["Закрыть", "Отмена"]) { return .terminateCancel }
        Home.shared.tell("stop")
        return .terminateNow
    }
}

@main struct HomeApp: App {
    @NSApplicationDelegateAdaptor private var delegate: Delegate
    @ObservedObject private var home = Home.shared

    var body: some Scene {
        Window("privet@ndrei дома", id: "main") {
            Screen().environmentObject(home).preferredColorScheme(.dark)
        }
        .windowResizability(.contentMinSize)
        .defaultSize(width: 880, height: 640)
        MenuBarExtra("privet@ndrei дома", systemImage: home.now.online > 0 ? "house.fill" : "house") { InBar().environmentObject(home) }
    }
}

struct InBar: View {
    @EnvironmentObject private var home: Home
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        Text(home.head)
        Divider()
        Button("Открыть") {
            openWindow(id: "main")
            NSApp.activate(ignoringOtherApps: true)
        }
        Button("Закрыть программу") { NSApp.terminate(nil) }
    }
}

struct Flat: ButtonStyle {
    var ink = Palette.colorOnSurface, back = Palette.colorSurfaceContainerHighest, height = 36.0
    @Environment(\.isEnabled) private var on

    func makeBody(configuration: Configuration) -> some View {
        configuration.label.lineLimit(1)
            .foregroundStyle(on ? ink : Palette.colorOutline)
            .frame(maxWidth: .infinity, minHeight: height)
            .background(on ? back : Palette.colorSurfaceContainerHighest, in: RoundedRectangle(cornerRadius: 8))
            .contentShape(Rectangle())
            .opacity(configuration.isPressed ? 0.6 : 1)
    }
}

struct Screen: View {
    @EnvironmentObject private var home: Home
    private var chosen: Device? { home.now.people.first { $0.ip == home.chosen } }

    var body: some View {
        HStack(alignment: .top, spacing: 22) {
            left.frame(width: 320)
            right.frame(maxWidth: .infinity)
        }
        .font(.system(size: 13))
        .foregroundStyle(Palette.colorOnSurface)
        .padding(20)
        .frame(minWidth: 800, minHeight: 580)
        .background(Palette.colorSurface)
    }

    private var left: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(home.head).font(.system(size: 22, weight: .semibold))
            quiet(home.detail).frame(minHeight: 50, alignment: .top)
            Button("+  Добавить устройство") { askName("", "Добавить") { home.tell("add", $0) } }
                .buttonStyle(Flat(ink: Palette.colorOnPrimary, back: Palette.colorPrimary, height: 42)).disabled(!home.now.ready)
            ScrollView {
                VStack(spacing: 6) { ForEach(home.now.people) { card($0) } }
            }
            HStack(spacing: 8) {
                Button("Изменить") { if let d = chosen { askName(d.name, "Сохранить") { home.tell("rename", d.ip, $0) } } }.buttonStyle(Flat())
                Button("Удалить") {
                    guard let d = chosen, ask("Удалить «\(d.name)»?", "Это устройство больше не сможет подключиться.", ["Удалить", "Отмена"]) else { return }
                    told(home.tell("remove", d.ip))
                }.buttonStyle(Flat(ink: Palette.colorError))
            }.disabled(chosen == nil)
            Button(home.now.lan ? "✓  Домашняя сеть открыта" : "Домашняя сеть закрыта", action: toggleLAN).buttonStyle(Flat()).padding(.top, 10)
            quiet("Принтер, файлы, камеры и настройки роутера для всех устройств из списка. Нажмите, чтобы открыть или закрыть.")
        }
    }

    private var right: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(chosen?.name ?? " ").font(.system(size: 15, weight: .semibold)).lineLimit(1)
            Group {
                if let code = code(chosen?.link ?? "") {
                    Image(decorative: code, scale: 1).interpolation(.none).resizable().scaledToFit()
                } else {
                    Color.clear
                }
            }.frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            quiet(chosen?.link.isEmpty == false ? "Отсканируйте этот код в приложении на телефоне. Один код подходит одному устройству." : " ")
            HStack(spacing: 8) {
                Button("Скопировать ссылку") { copy(chosen?.link ?? "") }.buttonStyle(Flat()).disabled(chosen?.link.isEmpty ?? true)
                Button("Скопировать лог") {
                    let log = (try? Data(contentsOf: home.folder.appending(path: "log.txt"))) ?? Data()
                    copy(String(decoding: log.suffix(300_000), as: UTF8.self))
                }.buttonStyle(Flat())
            }
        }
    }

    private func quiet(_ s: String) -> some View {
        Text(s).foregroundStyle(Palette.colorOnSurfaceVariant).fixedSize(horizontal: false, vertical: true)
    }

    private func card(_ d: Device) -> some View {
        Button { home.chosen = d.ip } label: {
            HStack(spacing: 14) {
                Circle().fill(d.online ? Palette.colorPrimary : Palette.colorOutline).frame(width: 9, height: 9)
                VStack(alignment: .leading, spacing: 3) {
                    Text(d.name).font(.system(size: 14, weight: .semibold)).lineLimit(1)
                    Text(d.online ? "на связи   ↓ \(size(d.down))   ↑ \(size(d.up))" : "не подключено")
                        .font(.system(size: 12)).foregroundStyle(Palette.colorOnSurfaceVariant)
                }
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 14).padding(.vertical, 9)
            .background(d.ip == home.chosen ? Palette.colorSecondaryContainer : Palette.colorSurfaceContainerHighest, in: RoundedRectangle(cornerRadius: 8))
            .contentShape(Rectangle())
        }.buttonStyle(.plain)
    }

    private func toggleLAN() {
        if !home.now.lan, !ask("Открыть домашнюю сеть?", "Все устройства из списка смогут заходить на принтер, в общие папки, на камеры и в настройки роутера. Если Mac спросит про доступ к локальной сети, разрешите.", ["Открыть", "Отмена"]) { return }
        told(home.tell("lan", home.now.lan ? "0" : "1"))
    }

    private func told(_ wrong: String) { if !wrong.isEmpty { ask("Не получилось", wrong, ["Понятно"]) } }

    private func copy(_ s: String) {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(s, forType: .string)
    }

    private func size(_ n: Int64) -> String {
        let f = ByteCountFormatter()
        f.countStyle = .binary
        f.allowsNonnumericFormatting = false
        return f.string(fromByteCount: n)
    }

    private func code(_ link: String) -> CGImage? {
        guard !link.isEmpty else { return nil }
        let f = CIFilter.qrCodeGenerator()
        f.message = Data(link.utf8)
        f.correctionLevel = "L"
        guard let bare = f.outputImage else { return nil }
        let room = bare.extent.insetBy(dx: -3, dy: -3) // with the filter's own, the white border a camera needs
        return CIContext().createCGImage(bare.composited(over: CIImage(color: .white).cropped(to: room)), from: room)
    }
}
