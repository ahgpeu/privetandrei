import Foundation

/// The stored backup — the original iOS app's format, so either app reads the other's — and the chosen server.
@MainActor
final class Store: ObservableObject {
    @Published private(set) var backup = ""
    @Published private(set) var servers: [Server] = []
    /// The set of exclusions, past the VPN: the core's ready services (pkg/outside/services.go) and the user's own sites.
    @Published var exclusions = UserDefaults.standard.bool(forKey: "exclusions") { didSet { UserDefaults.standard.set(exclusions, forKey: "exclusions") } }
    /// The ids the user has switched off: a service a new version brings is on.
    @Published var servicesOff = Set(UserDefaults.standard.stringArray(forKey: "servicesOff") ?? []) { didSet { UserDefaults.standard.set(Array(servicesOff), forKey: "servicesOff") } }
    /// As the core returned them. This phone's, so not in the backup.
    @Published var ownSites = (UserDefaults.standard.string(forKey: "sites") ?? "").split(separator: "\n").map(String.init) {
        didSet { UserDefaults.standard.set(ownSites.joined(separator: "\n"), forKey: "sites") }
    }
    /// What is in the set, whether it is on or not.
    var excluded: [String] { Core.services.map(\.id).filter { !servicesOff.contains($0) }.map { "@" + $0 } + ownSites }
    /// The set as the core takes it, nothing when it is off.
    var around: String { exclusions ? excluded.joined(separator: "\n") : "" }
    @Published private var chosen: String? = UserDefaults.standard.string(forKey: "server")

    /// App-private, readable after the first unlock, out of iCloud and computer backups: it holds the servers' passwords and keys.
    static let directory: URL = {
        var dir = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        var noBackup = URLResourceValues()
        noBackup.isExcludedFromBackup = true
        try? dir.setResourceValues(noBackup)
        return dir
    }()
    private let file = Store.directory.appendingPathComponent("backup.json")

    init() {
        backup = (try? String(contentsOf: file, encoding: .utf8)) ?? ""
        servers = Self.read(backup)
    }

    private static func read(_ backup: String) -> [Server] { backup.isEmpty ? [] : (try? Core.servers(backup)) ?? [] }

    /// The chosen server, or the first one when the chosen one is gone.
    var selected: Server? { servers.first { $0.name == chosen } ?? servers.first }

    func select(_ name: String) {
        chosen = name
        UserDefaults.standard.set(name, forKey: "server")
    }

    /// Throws when the file is not written: an edit the user saw applied must be there after a restart.
    func save(_ new: String) throws {
        try Data(new.utf8).write(to: file, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        backup = new
        servers = Self.read(new)
    }

    func saveServer(original: String, _ fields: ServerFields) throws -> String {
        let edit = try Core.saveServer(backup, original: original, fields)
        let wasSelected = selected?.name == original
        try save(edit.backup)
        // a new server is the one to connect to; a renamed one stays chosen
        if original.isEmpty || wasSelected { select(fields.serverName.trimmingCharacters(in: .whitespacesAndNewlines)) }
        return edit.summary
    }

    func delete(_ name: String) throws { try save(Core.deleteServer(backup, name).backup) }

    /// Throws what is wrong with the address, to be shown.
    func addSite(_ text: String) throws {
        guard !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { throw Core.Failure(message: "Введите адрес сайта") }
        ownSites = try Core.sites((ownSites + [text]).joined(separator: "\n")).split(separator: "\n").map(String.init)
    }
}
