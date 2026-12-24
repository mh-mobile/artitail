import Foundation
import Observation
import WebKit
import WidgetKit

/// Which ArtiTail this app shows: its address, typed once (a tailnet's name is never in the code).
@MainActor @Observable final class Server {
    private nonisolated static let key = "server"

    private(set) var url: URL?
    private(set) var library: Library?

    @ObservationIgnored private let defaults: UserDefaults
    @ObservationIgnored private let share: (URL?) -> Void

    /// share: where the share extension reads the address (SharedAddress); given again at each launch, so an
    /// address kept before the extension existed reaches it too
    init(defaults: UserDefaults = .standard, share: @escaping (URL?) -> Void = SharedAddress.set) {
        self.defaults = defaults
        self.share = share
        if let s = defaults.string(forKey: Server.key), let u = URL(string: s) { use(u) }
    }

    /// The first launch's screen is there: with no address kept, none stays where the share sheet and the widget read it (the
    /// keychain outlives the app deleted). Not told while the phone is locked: before its first unlock the address kept
    /// can't be read either, and it is looked for again here
    func look(unlocked: Bool) {
        guard url == nil else { return }
        if let s = defaults.string(forKey: Server.key), let u = URL(string: s) { use(u) } else if unlocked { share(nil) }
    }

    /// Tries the address (the list must come), then keeps it
    func connect(_ text: String) async throws {
        guard let u = Server.address(text) else { throw APIError(status: 0, message: String(localized: "https:// から始まるアドレスを入れてください")) }
        _ = try await API(base: u).list(Filter(), limit: 1)
        defaults.set(u.absoluteString, forKey: Server.key)
        use(u)
    }

    /// Leaves the server, and what this phone kept of it: the list's filters, board and whiteboard drafts, what was written and not sent, videos saved, the
    /// images read, when scripts are said, and the widget's last artifacts (it drops them when it finds no address)
    func forget() {
        library?.close() // its drafts not written again once they are removed here
        for k in [Server.key, "filter.project", "filter.device"] { defaults.removeObject(forKey: k) }
        if let url {
            Downloads.shared.cancel(in: Server.saved(url).lastPathComponent) // the videos on their way too
            let kept = Server.drafts(url), dir = kept.deletingLastPathComponent() // and beside them: what wasn't sent, drafts that couldn't be read
            for f in (try? FileManager.default.contentsOfDirectory(atPath: dir.path(percentEncoded: false))) ?? [] where f.hasPrefix(kept.lastPathComponent) {
                try? FileManager.default.removeItem(at: dir.appending(path: f))
            }
            Saved.locked { try? FileManager.default.removeItem(at: Server.saved(url)) } // not while a save ending puts its file there
        }
        try? FileManager.default.removeItem(at: scriptTimesKept)
        share(nil)
        URLCache.artifacts.removeAllCachedResponses()
        URLCache.shared.removeAllCachedResponses()
        WKWebsiteDataStore.default().removeData(ofTypes: WKWebsiteDataStore.allWebsiteDataTypes(), modifiedSince: .distantPast) {} // the web app's: whiteboard drafts
        WidgetCenter.shared.reloadAllTimelines()
        url = nil
        library = nil
    }

    private func use(_ u: URL) {
        share(u)
        url = u
        Server.move(u)
        library = Library(api: API(base: u), drafts: Server.drafts(u), saved: Server.saved(u))
    }

    /// A server's own name on this phone: its host, and its port if it has one (two on one host are kept apart)
    private nonisolated static func name(_ u: URL) -> String { (u.host() ?? "server") + (u.port.map { ":\($0)" } ?? "") }

    /// Where a server's board drafts are kept on this phone (and beside them: what wasn't sent, a save not answered)
    nonisolated static func drafts(_ u: URL) -> URL {
        URL.applicationSupportDirectory.appending(path: "drafts/\(name(u)).json")
    }

    /// One with a port, whose drafts and saved videos an app before v0.107 kept by its host alone: moved to its own
    /// name, once (only one server is kept at a time, and forget takes its files away: the host's are its)
    private nonisolated static func move(_ u: URL) {
        guard u.port != nil, let host = u.host() else { return }
        let fm = FileManager.default, dir = drafts(u).deletingLastPathComponent(), old = host + ".json"
        for f in (try? fm.contentsOfDirectory(atPath: dir.path(percentEncoded: false))) ?? [] where f.hasPrefix(old) {
            let to = dir.appending(path: drafts(u).lastPathComponent + f.dropFirst(old.count))
            if !fm.fileExists(atPath: to.path(percentEncoded: false)) { try? fm.moveItem(at: dir.appending(path: f), to: to) }
        }
        Saved.locked {
            if !fm.fileExists(atPath: saved(u).path(percentEncoded: false)) { try? fm.moveItem(at: Saved.root.appending(path: host), to: saved(u)) }
        }
    }

    /// The folder (in Saved.root) of the server kept now; none once it is forgotten
    nonisolated static func folder(_ defaults: UserDefaults = .standard) -> String? {
        defaults.string(forKey: key).flatMap(URL.init(string:)).map { saved($0).lastPathComponent }
    }

    /// Where a server's videos saved for offline are kept on this phone
    nonisolated static func saved(_ u: URL) -> URL {
        Saved.root.appending(path: name(u))
    }

    /// "artitail.example.ts.net" or a full URL; only the scheme and host (and a port) are kept
    nonisolated static func address(_ text: String) -> URL? {
        var s = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if s.isEmpty { return nil }
        if !s.contains("://") { s = "https://" + s }
        guard var c = URLComponents(string: s), let host = c.host, !host.isEmpty, c.scheme == "https" || c.scheme == "http" else { return nil }
        c.path = ""
        c.query = nil
        c.fragment = nil
        return c.url
    }
}
