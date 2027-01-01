// What the app's code meets on Linux instead of Apple's: a VPN that connects in 0.3 s (or refuses), Combine's names, the calls' network.
// The status is posted off the main thread: Linux Foundation deadlocks on a main-queue observer posted to from main.
import Foundation
@propertyWrapper struct Published<T> { var wrappedValue: T; init(wrappedValue: T) { self.wrappedValue = wrappedValue }; init(initialValue: T) { wrappedValue = initialValue } }
protocol ObservableObject: AnyObject {}
final class SharedLogger: @unchecked Sendable { static let shared = SharedLogger(); let logFileURL: URL? = nil; func log(_ s: String) { print("      log:", s) } }
enum NEVPNStatus: Int { case invalid, disconnected, connecting, connected, reasserting, disconnecting }
let NEVPNErrorDomain = "NEVPNErrorDomain"
enum NEVPNError { enum Code: Int { case configurationInvalid = 1, configurationDisabled, connectionFailed, configurationStale } }
extension Notification.Name { static let NEVPNStatusDidChange = Notification.Name("st") }
final class NETunnelProviderProtocol { var providerBundleIdentifier: String?, serverAddress: String?, providerConfiguration: [String: Any]?
  var includeAllNetworks = false, excludeLocalNetworks = false, excludeAPNs = true, excludeCellularServices = true }
var refuse = false, staleOnce = false, starts = 0
class NETunnelProviderSession {
  var status = NEVPNStatus.disconnected { didSet { DispatchQueue.global().async { NotificationCenter.default.post(name: .NEVPNStatusDidChange, object: nil) } } }
  func later(_ s: NEVPNStatus, _ t: Double) { DispatchQueue.main.asyncAfter(deadline: .now() + t) { self.status = s } }
  func startVPNTunnel() throws { starts += 1; status = .connecting; later(refuse ? .disconnected : .connected, 0.3) }
  func stopVPNTunnel() { status = .disconnecting; later(.disconnected, 0.3) }
  func sendProviderMessage(_ d: Data, _ r: @escaping (Data?) -> Void) throws { r(Data(#"{"active_conns":7,"tx_bytes":1,"rx_bytes":2,"tunnel_uptime_sec":3}"#.utf8)) }
  func fetchLastDisconnectError(_ h: @escaping (Error?) -> Void) { h(NSError(domain: "X", code: 5)) }
}
final class NETunnelProviderManager { var protocolConfiguration: NETunnelProviderProtocol?, localizedDescription: String?, isEnabled = false; let connection = NETunnelProviderSession()
  static func loadAllFromPreferences() async throws -> [NETunnelProviderManager] { [] }
  func saveToPreferences() async throws { if staleOnce { staleOnce = false; throw NSError(domain: NEVPNErrorDomain, code: 4) } }
  func loadFromPreferences() async throws {} }
var prepareFails = false
func fakePrepare(_ b: String) async throws -> Core.Edit {
  try? await Task.sleep(nanoseconds: 300_000_000)
  if prepareFails { throw Core.Failure(message: "сервис звонков не отвечает") }
  return Core.Edit(backup: b.contains("vkLink") ? b : b.replacingOccurrences(of: "\"settings\":{", with: "\"settings\":{\"vkLink\":\"https://calls.myteam.mail.ru/join/abc\","), summary: "")
}
