import Foundation
func check(_ ok: Bool, _ what: String) { print(ok ? "ok   \(what)" : "FAIL \(what)"); if !ok { exit(1) } }
@MainActor func wait(_ s: Double) async { try? await Task.sleep(nanoseconds: UInt64(s * 1e9)) }
@MainActor func run() async throws {
  let store = Store(); try store.save("")
  for n in ["A", "B"] { var f = try Core.fields("", ""); f.useWrapA = true; f.serverName = n; f.peerAddress = "203.0.113.5:1"; f.wrapAPassword = "x"; _ = try store.saveServer(original: "", f) }
  check(store.selected?.name == "B", "the new server is chosen"); store.select("A")
  let t = Tunnel(store: store); await wait(0.1)
  t.connect(); check(t.running && t.preparing, "preparing at once"); await wait(1.6)
  check(t.connected && !t.preparing && t.server == "A" && t.failure == nil, "connected to A")
  check(store.backup.contains("vkLink"), "the call is kept")
  t.poll(); await wait(0.1); check(t.stats.activeConns == 7, "stats")
  t.use(store.servers[1]); check(t.running, "switching"); await wait(2.4)
  check(t.connected && t.server == "B" && t.failure == nil && starts == 2, "switched to B")
  t.disconnect(); await wait(0.6); check(!t.running && t.failure == nil, "off, and not a failure")
  t.connect(); await wait(0.1); t.disconnect(); check(!t.running, "cancelled while preparing"); await wait(1.6); check(!t.running && starts == 2 && t.failure == nil, "and it did not start")
  t.connect(); await wait(0.1); t.disconnect(); t.connect(); await wait(2.4); check(t.connected && !t.preparing && starts == 3, "off and on again quickly: one start")
  t.use(store.servers[0]); await wait(0.1); t.use(store.servers[1]); await wait(3); check(t.connected && t.server == "B" && starts == 4, "two switches in a row: the last wins (starts \(starts))")
  t.disconnect(); await wait(0.6)
  refuse = true; t.connect(); await wait(1.8); check(!t.running && t.failure != nil, "refused: \(t.failure ?? "")"); refuse = false
  prepareFails = true; t.connect(); check(t.failure == nil, "a new try clears the words"); await wait(0.6); check(!t.running && t.failure == "сервис звонков не отвечает", "no call: \(t.failure ?? "")"); prepareFails = false
  staleOnce = true; t.connect(); await wait(1.8); check(t.connected, "a stale profile is read again")
}

@MainActor func logic() throws {
  var f = try Core.fields("", "")
  f.useWrapA = true
  check(!Core.problems(f).isEmpty, "a new server's empty fields have problems: \(Core.problems(f).keys.sorted())")
  let store = Store(); store.ownSites = ["ru"]; store.servicesOff = []
  try store.addSite("rbc.ru"); check(store.ownSites == ["ru", "rbc.ru"], "a word an older build took is not in the way"); store.ownSites = []
  let all = Core.services.count
  check(all > 5 && store.excluded.count == all && store.around.isEmpty, "the set: \(all) services, and it is off")
  store.exclusions = true; store.servicesOff = ["ozon"]
  try store.addSite("https://www.rbc.ru/news"); try store.addSite("lenta.ru"); try store.addSite("rbc.ru")
  check(store.ownSites == ["rbc.ru", "lenta.ru"] && store.around.hasSuffix("@wildberries\nrbc.ru\nlenta.ru"), "a service off, own sites added once")
  for bad in ["", "не сайт", "@vk"] { do { try store.addSite(bad); check(false, "taken: \(bad)") } catch { check(store.ownSites.count == 2, "refused: \(error.localizedDescription)") } }
  store.ownSites.removeAll { $0 == "rbc.ru" }
  let again = Store(); check(again.ownSites == ["lenta.ru"] && again.servicesOff == ["ozon"] && again.exclusions, "a site deleted, and it is remembered")
  store.exclusions = false; store.ownSites = []; store.servicesOff = []
  f.serverName = "Мой \"сервер\""; f.peerAddress = "203.0.113.5:56000"; f.wrapAPassword = "p\"\\я"
  check(Core.problems(f).isEmpty, "filled: none")
  let e = try Core.saveServer("", original: "", f)
  print("    \(e.summary)")
  let list = try Core.servers(e.backup)
  check(list == [Server(name: f.serverName, mode: "SRTP-WRAP-A", address: f.peerAddress)] && list[0].supported, "servers: \(list[0].subtitle)")
  check(try Core.fields(e.backup, f.serverName).wrapAPassword == f.wrapAPassword, "the password survives the round trip")
  do { _ = try Core.tunnelConfig(e.backup, server: f.serverName, dataDir: NSTemporaryDirectory(), sites: ""); check(false, "no call") } catch { check(true, "without a call: \(error.localizedDescription)") }
  let withCall = e.backup.replacingOccurrences(of: "\"settings\":{", with: "\"settings\":{\"vkLink\":\"https://calls.myteam.mail.ru/join/abc\",")
  let c = try Core.tunnelConfig(withCall, server: f.serverName, dataDir: NSTemporaryDirectory(), sites: "")
  check(c["use_wrap_a"] as? Bool == true && c["mtu"] as? String == "1280" && c["wg_config"] as? String == "", "tunnelConfig: \(c.keys.sorted())")
  let link = "privetandrei://import?data=" + Data(#"{"version":1,"type":"connection","settings":{"serverName":"L","peerAddress":"203.0.113.9:1","useWrapA":true,"useSrtp":false,"wrapAPassword":"x"}}"#.utf8).base64EncodedString()
  do { let l = try Core.applyLink(e.backup, link); check(try Core.servers(l.backup).count == 2, "link: \(l.summary)") } catch { check(false, "link: \(error.localizedDescription)") }
  do { _ = try Core.applyLink(e.backup, "https://example.com"); check(false, "a foreign link") } catch { check(true, "a foreign link: \(error.localizedDescription)") }
  check(try Core.servers(Core.deleteServer(e.backup, f.serverName).backup).isEmpty, "delete")
  let s = try Core.decode(TunnelStats.self, #"{"active_conns":30,"tx_bytes":1500000,"rx_bytes":2,"tunnel_uptime_sec":3661,"x":1}"#)
  check(s.activeConns == 30 && formatDuration(s.uptime) == "1:01:01" && formatBytes(s.txBytes) == "1.5 МБ", "stats")
}

Task { @MainActor in
  do { try logic(); try await run(); print("all ok"); exit(0) } catch { print("threw", error); exit(1) }
}
dispatchMain()
