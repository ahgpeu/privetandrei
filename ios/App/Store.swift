import Foundation

/// The stored backup — the original iOS app's format, so either app reads the other's — and the chosen server.
@MainActor
final class Store: ObservableObject {
    @Published private(set) var backup = ""
    @Published private(set) var servers: [Server] = []
    /// What stays open under the operators' white lists goes past the VPN; the names are the core's.
    @Published var whitelist = UserDefaults.standard.bool(forKey: "whitelist") { didSet { UserDefaults.standard.set(whitelist, forKey: "whitelist") } }
    /// Both as the core takes them; the word is pkg/outside's Whitelist.
    var around: String { whitelist ? "@whitelist\n" + sites : sites }
    /// Sites that go past the VPN, one per line: this phone's, so not in the backup.
    @Published var sites = UserDefaults.standard.string(forKey: "sites") ?? "" { didSet { UserDefaults.standard.set(sites, forKey: "sites") } }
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
}
