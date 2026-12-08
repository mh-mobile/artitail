import Foundation

/// The app's team, as Apple's push service knows it: the start of its keychain group ("TEAM.io.github…", filled
/// in at build: the team isn't in the code)
func pushTeam(_ group: String?) -> String? {
    guard let t = group?.split(separator: ".").first, t.count == 10, t.allSatisfy({ $0.isASCII && ($0.isUppercase || $0.isNumber) }) else { return nil }
    return String(t)
}
