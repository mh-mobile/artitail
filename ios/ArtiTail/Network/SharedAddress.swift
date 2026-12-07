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
        SecItemDelete(query as CFDictionary)
        guard let u else { return }
        var q = query
        q[kSecValueData as String] = Data(u.absoluteString.utf8)
        q[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlock // a share while the phone is locked: no
        SecItemAdd(q as CFDictionary, nil)
    }

    static func get() -> URL? {
        var q = query, out: CFTypeRef?
        q[kSecReturnData as String] = true
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let d = out as? Data else { return nil }
        return URL(string: String(decoding: d, as: UTF8.self))
    }
}
