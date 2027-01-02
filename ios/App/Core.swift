import Foundation

/// The Go code shared with the Android app (android/bridge/call.go): servers, links, calls, the tunnel's start config.
enum Core {
    struct Failure: LocalizedError {
        let message: String
        var errorDescription: String? { message }
    }

    /// Blocking: "prepareCalls" goes to the network, so it is called through `prepareCalls(_:_:)` only.
    static func call(_ method: String, _ args: String...) throws -> String {
        let json = String(decoding: try JSONEncoder().encode(args), as: UTF8.self)
        guard let raw = method.withCString({ m in json.withCString { appCall(m, $0) } }) else {
            throw Failure(message: "\(method): нет ответа")
        }
        defer { free(UnsafeMutableRawPointer(mutating: raw)) }
        struct Answer: Decodable { let result: String?; let error: String? }
        let answer = try decode(Answer.self, String(cString: raw))
        if let error = answer.error { throw Failure(message: error) }
        return answer.result ?? ""
    }

    static func decode<T: Decodable>(_ type: T.Type, _ json: String) throws -> T {
        try JSONDecoder().decode(type, from: Data(json.utf8))
    }

    // MARK: - The calls, typed

    /// An edit of the backup and what it changed, in words.
    struct Edit: Decodable { let backup: String; let summary: String }

    static func applyLink(_ backup: String, _ link: String) throws -> Edit { try decode(Edit.self, call("applyLink", backup, link)) }
    static func deleteServer(_ backup: String, _ name: String) throws -> Edit { try decode(Edit.self, call("deleteServer", backup, name)) }
    static func saveServer(_ backup: String, original: String, _ fields: ServerFields) throws -> Edit {
        try decode(Edit.self, call("saveServer", backup, original, fields.json()))
    }

    static func servers(_ backup: String) throws -> [Server] {
        struct Entry: Decodable { let name: String; let mode: String }
        return try decode([Entry].self, call("servers", backup)).map {
            Server(name: $0.name, mode: $0.mode, address: (try? fields(backup, $0.name).peerAddress) ?? "")
        }
    }

    static func fields(_ backup: String, _ name: String) throws -> ServerFields { try decode(ServerFields.self, call("getServer", backup, name)) }

    /// The two ways to the server, whether each is on, `room` is false when the server has no DION, and the server's connections over each.
    struct Transports: Decodable, Equatable { var vk = true; var dion = true; var room = true; var vkConns = 30; var dionConns = 8 }
    static func transports(_ backup: String, _ server: String) -> Transports { (try? decode(Transports.self, call("transports", backup, server, rooms))) ?? Transports() }
    /// Where the tunnel keeps the servers' DION rooms: beside its log, the one place both can read.
    private static var rooms: String { SharedLogger.shared.logFileURL?.deletingLastPathComponent().path ?? "" }
    static func setConns(_ backup: String, _ server: String, _ name: String, _ count: String) throws -> Edit {
        try decode(Edit.self, call("setConns", backup, server, name, count))
    }
    static func setTransport(_ backup: String, _ server: String, _ name: String, _ on: Bool) throws -> Edit {
        try decode(Edit.self, call("setTransport", backup, server, name, on ? "on" : "off", rooms))
    }

    struct Service: Decodable, Identifiable { let id, name, note: String }
    /// The ready exclusions; in the list of sites "@" and the id stand for one.
    static let services: [Service] = (try? decode([Service].self, call("services"))) ?? []

    /// The sites that go past the VPN, checked, one per line.
    static func sites(_ text: String) throws -> String { try call("sites", text) }

    /// What is wrong with the editor's fields: field name -> words; empty when they would save.
    static func problems(_ fields: ServerFields) -> [String: String] {
        (try? decode([String: String].self, call("checkServer", fields.json()))) ?? [:]
    }

    static func publicKey(_ privateKey: String) -> String? { try? call("publicKey", privateKey) }

    /// The backup with a working call in it (made as a guest when there is none). Off the main thread: up to ~1 s of requests, more on a bad network.
    static func prepareCalls(_ backup: String, _ server: String) async throws -> Edit {
        try await Task.detached { try decode(Edit.self, call("prepareCalls", backup, server, rooms)) }.value
    }

    /// The extension's providerConfiguration (PacketTunnelProvider.startTunnel reads it).
    static func tunnelConfig(_ backup: String, server: String, dataDir: String, sites: String) throws -> [String: Any] {
        let raw = try call("tunnelConfig", backup, server, dataDir, rooms, sites)
        guard let config = try JSONSerialization.jsonObject(with: Data(raw.utf8)) as? [String: Any] else {
            throw Failure(message: "настройки туннеля не прочитаны")
        }
        return config
    }
}

struct Server: Identifiable, Equatable {
    let name: String
    let mode: String
    let address: String
    var id: String { name }
    var supported: Bool { mode == "SRTP" || mode == "SRTP-WRAP-A" }
    var modeLabel: String {
        switch mode {
        case "SRTP-WRAP-A": return "WRAP-A"
        case "SRTP": return mode
        default: return "\(mode) (не поддерживается)"
        }
    }
    var subtitle: String { "\(modeLabel) · \(address)" }
}

/// The editor's fields (editorFields in android/bridge/server.go).
struct ServerFields: Codable, Equatable {
    var serverName: String
    var peerAddress: String
    var privateKey: String
    var peerPublicKey: String
    var presharedKey: String
    var tunnelAddress: String
    var dnsServers: String
    var numConnections: Int
    var turnServerOverride: String
    var useUDP: Bool
    var useWrapA: Bool
    var wrapAPassword: String

    func json() throws -> String { String(decoding: try JSONEncoder().encode(self), as: UTF8.self) }

    /// The server's side of this phone, as wg shows a peer; nil until the private key is one.
    var peerBlock: String? {
        guard let pub = Core.publicKey(privateKey) else { return nil }
        let ip = tunnelAddress.prefix { $0 != "/" }.trimmingCharacters(in: .whitespaces)
        let psk = presharedKey.trimmingCharacters(in: .whitespacesAndNewlines)
        return "[Peer]\nPublicKey = \(pub)\nAllowedIPs = \(ip)/32" + (psk.isEmpty ? "" : "\nPresharedKey = \(psk)")
    }
}

/// The part of the core's statistics the screen shows (proxy.Stats).
struct TunnelStats: Decodable, Equatable {
    var activeConns = 0 // DION's among them
    var dionConns: Int?
    var dionError: String?
    var txBytes: Int64 = 0
    var rxBytes: Int64 = 0
    var uptime: Int64 = 0

    enum CodingKeys: String, CodingKey {
        case activeConns = "active_conns", dionConns = "dion_conns", dionError = "dion_error", txBytes = "tx_bytes", rxBytes = "rx_bytes", uptime = "tunnel_uptime_sec"
    }
}

func formatBytes(_ b: Int64) -> String {
    switch b {
    case 1_000_000_000...: return String(format: "%.2f ГБ", Double(b) / 1e9)
    case 1_000_000...: return String(format: "%.1f МБ", Double(b) / 1e6)
    default: return "\(b / 1000) КБ"
    }
}

func formatDuration(_ s: Int64) -> String {
    s >= 3600 ? String(format: "%d:%02d:%02d", Int(s / 3600), Int(s / 60 % 60), Int(s % 60)) : String(format: "%d:%02d", Int(s / 60), Int(s % 60))
}
