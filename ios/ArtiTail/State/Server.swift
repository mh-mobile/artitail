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
        library = Library(api: API(base: u), drafts: Server.drafts(u), saved: Server.saved(u))
    }

    /// Where a server's board drafts are kept on this phone
    private static func drafts(_ u: URL) -> URL {
        URL.applicationSupportDirectory.appending(path: "drafts/\(u.host() ?? "server").json")
    }

    /// The folder (in Saved.root) of the server kept now; none once it is forgotten
    nonisolated static func folder(_ defaults: UserDefaults = .standard) -> String? {
        defaults.string(forKey: key).flatMap(URL.init(string:)).map { saved($0).lastPathComponent }
    }

    /// Where a server's videos saved for offline are kept on this phone
    private nonisolated static func saved(_ u: URL) -> URL {
        Saved.root.appending(path: u.host() ?? "server")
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
