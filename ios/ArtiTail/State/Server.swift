import Foundation
import Observation

/// Which ArtiTail this app shows: its address, typed once (a tailnet's name is never in the code).
@MainActor @Observable final class Server {
    private(set) var url: URL?
    private(set) var library: Library?

    @ObservationIgnored private let defaults: UserDefaults

    /// old: where the address was kept before the app group (the share extension reads it there); moved once
    init(defaults: UserDefaults = groupDefaults, old: UserDefaults = .standard) {
        self.defaults = defaults
        if defaults.string(forKey: serverKey) == nil, let s = old.string(forKey: serverKey) { defaults.set(s, forKey: serverKey) }
        old.removeObject(forKey: serverKey) // moved, not copied: after forget() it would come back
        if let u = savedServer(defaults) { use(u) }
    }

    /// Tries the address (the list must come), then keeps it
    func connect(_ text: String) async throws {
        guard let u = Server.address(text) else { throw APIError(status: 0, message: String(localized: "https:// から始まるアドレスを入れてください")) }
        _ = try await API(base: u).list(Filter(), limit: 1)
        defaults.set(u.absoluteString, forKey: serverKey)
        use(u)
    }

    func forget() {
        defaults.removeObject(forKey: serverKey)
        url = nil
        library = nil
    }

    private func use(_ u: URL) {
        url = u
        library = Library(api: API(base: u))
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
