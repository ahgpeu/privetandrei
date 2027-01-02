import Foundation
import NetworkExtension

/// The VPN profile and the tunnel extension behind it: start, stop, switch, statistics.
@MainActor
final class Tunnel: ObservableObject {
    @Published private(set) var status: NEVPNStatus = .disconnected
    @Published private(set) var preparing = false // the app's own work before the extension starts: the call, the config, the profile
    @Published private(set) var server: String?   // the one in use
    @Published private(set) var stats = TunnelStats()
    @Published private(set) var quietSince: Date? // connected with no connection left, since
    @Published var failure: String?

    private let store: Store
    private var manager: NETunnelProviderManager?
    private var work: Task<Void, Never>?
    private var wasConnected = false
    private var stopping = false // asked for by the user or a switch: not a failure

    init(store: Store) {
        self.store = store
        NotificationCenter.default.addObserver(forName: .NEVPNStatusDidChange, object: nil, queue: .main) { [weak self] _ in
            Task { @MainActor in self?.statusChanged() }
        }
        Task { await load() }
    }

    /// Anything but off: the button then says "disconnect".
    var running: Bool { preparing || ![.disconnected, .invalid].contains(status) }
    var connected: Bool { status == .connected || status == .reasserting }

    /// Picks up the profile — and a tunnel already running: it outlives the app.
    private func load() async {
        guard manager == nil, let found = try? await NETunnelProviderManager.loadAllFromPreferences().first, manager == nil else { return }
        manager = found
        server = (found.protocolConfiguration as? NETunnelProviderProtocol)?.providerConfiguration?["server_name"] as? String
        status = found.connection.status
        wasConnected = connected
        // A profile of 0.3 (9) or older: mended even if the user starts the VPN from iOS Settings and never here.
        if status == .disconnected, let old = found.protocolConfiguration, old.includeAllNetworks {
            old.includeAllNetworks = false
            found.protocolConfiguration = old
            do { try await found.saveToPreferences(); try await found.loadFromPreferences() } catch {
                SharedLogger.shared.log("[App] the old profile is not changed: \(error)")
            }
        }
    }

    private func statusChanged() {
        guard let now = manager?.connection.status, now != status else { return }
        let before = status
        status = now
        SharedLogger.shared.log("[App] VPN status \(before.rawValue) -> \(now.rawValue)")
        if connected { wasConnected = true; failure = nil }
        guard now == .disconnected else { return }
        stats = TunnelStats()
        quietSince = nil
        if !stopping, !preparing, before != .invalid { explainStop() }
        wasConnected = false
        stopping = false
    }

    /// The extension's reasons are the original's English ones: they go to the log, the screen says what to do.
    private func explainStop() {
        failure = wasConnected
            ? "Туннель остановился. Подключитесь ещё раз; если повторится, отправьте лог."
            : "Сервер не отвечает. Проверьте его адрес и пароль; подробности на вкладке «Лог»."
        manager?.connection.fetchLastDisconnectError { error in
            guard let error = error as NSError? else { return }
            SharedLogger.shared.log("[App] the tunnel stopped: \(error.localizedDescription) [\(error.domain) \(error.code)]")
        }
    }

    // MARK: - Start, stop, switch

    func toggle() { running ? disconnect() : connect() }

    func connect() { run { try await self.start() } }

    func disconnect() {
        work?.cancel()
        stop()
    }

    /// The user's pick: remembered, and a running tunnel moves to it.
    func use(_ picked: Server) {
        guard picked.supported else {
            failure = "\(picked.modeLabel): к «\(picked.name)» подключиться нельзя"
            return
        }
        store.select(picked.name)
        if server != picked.name { restart() }
    }

    /// Switches "vk" or "dion"; a tunnel that is up reconnects with the new choice.
    func setTransport(_ name: String, _ on: Bool) throws {
        try store.save(Core.setTransport(store.backup, store.selected?.name ?? "", name, on).backup)
        restart()
    }

    /// How many connections the chosen server opens over "vk" or "dion".
    func setConns(_ name: String, _ count: String) throws {
        try store.save(Core.setConns(store.backup, store.selected?.name ?? "", name, count).backup)
        restart()
    }

    /// The sites that go past the VPN; a tunnel that is up starts again with the new list.
    func setSites(_ text: String) throws {
        let new = try Core.sites(text)
        guard new != store.sites else { return }
        store.sites = new
        restart()
    }

    /// What stays open under the operators' white lists, past the VPN.
    func setWhitelist(_ on: Bool) {
        store.whitelist = on
        restart()
    }

    /// A setting the tunnel reads at its start has changed: one that is up starts again.
    func restart() {
        guard running else { return }
        work?.cancel()
        run {
            try await self.stopAndWait()
            try await self.start()
        }
    }

    /// One piece of work at a time; the next one waits for the cancelled one to leave.
    private func run(_ body: @escaping () async throws -> Void) {
        let previous = work
        failure = nil
        preparing = true
        work = Task {
            await previous?.value
            if !Task.isCancelled {
                preparing = true
                do { try await body() } catch is CancellationError {} catch {
                    failure = error.localizedDescription
                    SharedLogger.shared.log("[App] not started: \(error)")
                }
            }
            if !Task.isCancelled { preparing = false } // cancelled: whoever cancelled it has set it
        }
    }

    private func stop() {
        preparing = false
        guard let manager, ![.disconnected, .invalid].contains(manager.connection.status) else { return }
        stopping = true
        manager.connection.stopVPNTunnel()
    }

    private func stopAndWait() async throws {
        if let manager, ![.disconnected, .invalid].contains(manager.connection.status) {
            stopping = true
            manager.connection.stopVPNTunnel()
            for _ in 0..<50 where manager.connection.status != .disconnected { try await Task.sleep(nanoseconds: 200_000_000) }
        }
    }

    private func start() async throws {
        guard let target = store.selected else { throw Core.Failure(message: "Сначала добавьте сервер в настройках") }
        guard target.supported else { throw Core.Failure(message: "\(target.modeLabel): к «\(target.name)» подключиться нельзя") }
        server = target.name

        // Before the tunnel is up: once it is, iOS sends the app's own requests into it.
        let before = store.backup
        let ready = try await Core.prepareCalls(before, target.name)
        try Task.checkCancellation()
        if store.backup == before { try store.save(ready.backup) } // edited meanwhile: the edit wins, the call is found again next time
        let config = try Core.tunnelConfig(ready.backup, server: target.name, dataDir: Store.directory.path, sites: store.around)
        forgetRelayCredentials()

        let proto = NETunnelProviderProtocol()
        proto.providerBundleIdentifier = "app.privetandrei.tunnel"
        proto.serverAddress = config["peer_address"] as? String ?? target.address // what iOS shows in its VPN settings
        proto.providerConfiguration = config
        // Not includeAllNetworks, as the original has: an update of the app while the tunnel runs, TestFlight's own
        // included, then leaves the iPhone with no internet until a reboot (an iOS bug; Mullvad describes it too).
        // The tunnel's default routes (PacketTunnelProvider) still take the apps' traffic; Apple's pushes go past it.
        proto.includeAllNetworks = false
        if manager == nil { await load() }
        let vpn = manager ?? NETunnelProviderManager()
        manager = vpn
        do {
            try await save(vpn, proto)
        } catch let error as NSError where error.domain == NEVPNErrorDomain &&
            [NEVPNError.Code.configurationStale.rawValue, NEVPNError.Code.configurationInvalid.rawValue].contains(error.code) {
            // changed or removed in iOS Settings since it was read
            try await vpn.loadFromPreferences()
            try await save(vpn, proto)
        }
        try await Task.sleep(nanoseconds: 700_000_000) // the original's pause: iOS rebuilds its network rules after a save
        stopping = false
        try vpn.connection.startVPNTunnel()
        status = vpn.connection.status
    }

    private func save(_ vpn: NETunnelProviderManager, _ proto: NETunnelProviderProtocol) async throws {
        vpn.protocolConfiguration = proto
        vpn.localizedDescription = "privet@ndrei"
        vpn.isEnabled = true
        try await vpn.saveToPreferences()
        try await vpn.loadFromPreferences() // iOS refuses to start a profile that was not read back
    }

    /// The extension keeps relay credentials between starts, and with them the ~10-minute rest a network change gave them.
    /// A fresh guest costs a fraction of a second, so a start the user asked for begins without them.
    private func forgetRelayCredentials() {
        guard let log = SharedLogger.shared.logFileURL else { return }
        try? FileManager.default.removeItem(at: log.deletingLastPathComponent().appendingPathComponent("creds-pool.json"))
    }

    // MARK: - Statistics

    /// Once a second while the screen is open.
    func poll() {
        if manager == nil { Task { await load() } }
        guard connected, let session = manager?.connection as? NETunnelProviderSession else { return }
        try? session.sendProviderMessage(Data("get_stats".utf8)) { [weak self] reply in
            guard let reply, let new = try? JSONDecoder().decode(TunnelStats.self, from: reply) else { return }
            Task { @MainActor in
                guard let self, self.connected else { return }
                self.stats = new
                if new.activeConns > 0 { self.quietSince = nil } else if self.quietSince == nil { self.quietSince = Date() }
            }
        }
    }
}
