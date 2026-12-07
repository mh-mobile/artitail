import SwiftUI

/// Which server, and the page for what the app doesn't do itself (asking AI, share links, settings).
struct SettingsView: View {
    @Environment(Server.self) private var server
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL

    var body: some View {
        NavigationStack {
            Form {
                Section("接続先") {
                    if let u = server.url { Text(u.host() ?? u.absoluteString).textSelection(.enabled) }
                    Button("Web で開く") { if let u = server.url { openURL(u) } }
                    Button("別の ArtiTail に接続", role: .destructive) { dismiss(); server.forget() }
                }
                Section {
                    LabeledContent("アプリ", value: Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "")
                } footer: {
                    Text("AI に聞く、差分、共有リンク、アイコンの色などは、Web のページで使えます。")
                }
            }
            .navigationTitle("設定")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("閉じる") { dismiss() } } }
        }
    }
}
