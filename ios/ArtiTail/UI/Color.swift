import SwiftUI

extension Color {
    /// "#rrggbb" (the server's colors); anything else: gray
    init(hex: String) {
        let v = UInt32(hex.dropFirst(), radix: 16) ?? 0x8e8e93
        self.init(red: Double(v >> 16 & 0xff) / 255, green: Double(v >> 8 & 0xff) / 255, blue: Double(v & 0xff) / 255)
    }

    /// Under white words, in the light and the dark look (the accent is too bright for them in the dark one)
    static let filled = Color(hex: "#ad3607"), filledGreen = Color(hex: "#1e7b34"), filledBlue = Color(hex: "#0a5fc4"), filledIndigo = Color(hex: "#4f46c6")
    /// Green words
    static let saved = Color(uiColor: UIColor { UIColor($0.userInterfaceStyle == .dark ? .green : .filledGreen) })
}
