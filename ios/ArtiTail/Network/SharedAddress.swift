import Foundation
import Security

/// The server's address, also in a keychain group the share extension reads (the team's wildcard profile allows
/// any of the team's groups; an app group would need an App ID made for it). The group, with the team's prefix,
/// comes from Info.plist (ArtiTailKeychainGroup), filled in at build: the team isn't in the code.
enum SharedAddress {
    private static var query: [String: Any] {
        var q: [String: Any] = [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: "artitail", kSecAttrAccount as String: "server"]
        if let g = Bundle.main.object(forInfoDictionaryKey: "ArtiTailKeychainGroup") as? String, !g.hasPrefix("$(") { q[kSecAttrAccessGroup as String] = g }
        return q
    }

    static func set(_ u: URL?) {
        guard let u else { SecItemDelete(query as CFDictionary); return }
        // In its place, never gone for a moment: a widget reading meanwhile would take the server for left
        let value: [String: Any] = [kSecValueData as String: Data(u.absoluteString.utf8)]
        switch SecItemUpdate(query as CFDictionary, value as CFDictionary) {
        case errSecSuccess, errSecInteractionNotAllowed: return // (locked: given again at the next launch)
        case errSecItemNotFound: break
        default: SecItemDelete(query as CFDictionary) // can't be changed: another in its place, not the old server left there
        }
        var q = query.merging(value) { $1 }
        q[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlock // a share while the phone is locked: no
        SecItemAdd(q as CFDictionary, nil)
    }

    static func get() -> URL? { try? read() }

    /// nil: none is kept (the app left its server, or never had one). Thrown: it can't be read now (before the first unlock
    /// after a restart)
    static func read() throws -> URL? {
        var q = query, out: CFTypeRef?
        q[kSecReturnData as String] = true
        let s = SecItemCopyMatching(q as CFDictionary, &out)
        return try address(s, out as? Data)
    }

    static func address(_ status: OSStatus, _ d: Data?) throws -> URL? {
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess, let d else { throw NSError(domain: NSOSStatusErrorDomain, code: Int(status)) }
        return URL(string: String(decoding: d, as: UTF8.self))
    }
}
