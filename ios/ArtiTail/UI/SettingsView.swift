import SafariServices
import SwiftUI
import UserNotifications

/// Which server, whether this phone is told of what's published, and the page for what the app doesn't do itself.
struct SettingsView: View {
    @Environment(Server.self) private var server
    @Environment(AppDelegate.self) private var delegate
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @State private var feel: Feel?
    @State private var notifications: UNAuthorizationStatus?
    @State private var leaving = false
    @State private var waiting: AgentsWaiting? // agents waiting for comments: the owner's
    @State private var trashed: Int? // artifacts in the trash: the owner's
    @State private var expiring: [ExpiringNode] = [] // the Mac's nodes about to be out of reach: the owner's
    @State private var unchecked: String? // why that couldn't be told
    @State private var error: String?

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    HStack(spacing: 14) {
                        Image("Logo").resizable().frame(width: 56, height: 56).clipShape(.rect(cornerRadius: 13)).accessibilityHidden(true)
                        VStack(alignment: .leading, spacing: 3) {
                            Text("ArtiTail").font(.title3.bold())
                            let off = if case .failed = server.library?.phase { true } else { false }
                            HStack(spacing: 6) {
                                Image(systemName: "circle.fill").font(.system(size: 8)).foregroundStyle(off ? .orange : .green).accessibilityHidden(true)
                                Text(off ? "つながりません" : "接続済み")
                            }
                            .font(.subheadline).foregroundStyle(.secondary)
                        }
                    }
                    .padding(.vertical, 4)
                }
                if let first = expiring.map(\.expires).min() {
                    Section {
                        Label {
                            Text("\(expiring.map(\.name).formatted(.list(type: .and))) の Tailscale の鍵が \(first.formatted(date: .long, time: .omitted))に切れます。切れると、ArtiTail につながらなくなります（名前が -share で終わるものは、公開リンクだけ）。Tailscale の管理画面の Machines で、それぞれの「…」から Disable key expiry を選んでください。")
                        } icon: { Tile("exclamationmark.triangle.fill", .orange) }
                    }
                }
                if let unchecked { Section { Text("Tailscale の鍵の期限を確かめられませんでした：\(unchecked)").foregroundStyle(.secondary) } }
                Section {
                    LabeledContent {
                        Text(server.url?.host() ?? "").lineLimit(1).truncationMode(.middle).textSelection(.enabled)
                    } label: {
                        Label { Text("サーバー") } icon: { Tile("server.rack", .blue) }
                    }
                    Button { if let u = server.url { openOnTheWeb(u) } } label: {
                        SettingRow("Web で開く", "safari", .orange, trailing: "arrow.up.right")
                    }
                    .tint(.primary)
                    if let u = server.url {
                        NavigationLink { AgentsView(server: u) } label: {
                            Label { Text("エージェントにつなぐ") } icon: { Tile("terminal", .indigo) }
                        }
                    }
                } footer: {
                    Text("公開リンク、アイコンの色などは、Web のページで使えます。")
                }
                if let library = server.library, let trashed {
                    Section {
                        NavigationLink { TrashView(library: library) } label: {
                            LabeledContent { Text(trashed, format: .number) } label: { Label { Text("ゴミ箱") } icon: { Tile("trash.fill", .gray) } }
                        }
                    }
                }
                if let library = server.library, let waiting {
                    Section {
                        LabeledContent {
                            if waiting.stopped { Text("やめさせました") } else if waiting.waiting { Text("待っています") } else if waiting.recent { Text("少し前まで待っていました") } else { Text("いません") }
                        } label: {
                            Label { Text("コメントを待つエージェント") } icon: { Tile("hourglass", .teal) }
                        }
                        if waiting.recent {
                            Button("待つのをやめさせる", role: .destructive) {
                                Task {
                                    do {
                                        try await library.stopAgents()
                                        feel = Feel(.success)
                                        if let w = try? await library.agentWaiting() { self.waiting = w } // stopped even if this fails
                                    } catch { self.error = Library.say(error) }
                                }
                            }
                        }
                    } footer: {
                        Text("待っているエージェントも、コメントに対応してからまた待つエージェントも、待つのをやめます。もう一度待たせるには、エージェントに頼みます。")
                    }
                }
                Section {
                    Button { if let u = URL(string: UIApplication.openNotificationSettingsURLString) { openURL(u) } } label: {
                        SettingRow("通知", "bell.badge.fill", .red, value: say(notifications))
                    }
                    .tint(.primary)
                } footer: {
                    if delegate.token == nil, let why = delegate.refused { Text("Apple に登録できませんでした：\(why)") }
                    else { Text("新しい成果物と新しい版を知らせます。この端末から公開したものは知らせません。") }
                }
                Section {
                    LabeledContent {
                        Text(verbatim: "\(Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "") (\(API.build))")
                    } label: {
                        Label { Text("バージョン") } icon: { Tile("info", .gray) }
                    }
                }
                Section {
                    Button(role: .destructive) { leaving = true } label: {
                        Label { Text("別の ArtiTail に接続") } icon: { Tile("arrow.left.arrow.right", .red) }
                    }
                    .confirmationDialog("この ArtiTail から離れますか？", isPresented: $leaving, titleVisibility: .visible) {
                        Button("離れる", role: .destructive) { dismiss(); server.forget() }
                    } message: {
                        Text("保存していない下書きと、オフライン用に保存した動画や音声は、この端末から消えます。サーバーの中身は消えず、アドレスを入れ直せば戻れます。")
                    }
                }
            }
            .navigationTitle("設定")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button(role: .close) { dismiss() } } }
            // Read again on coming back from the Settings app
            .task { notifications = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus }
            .task { // another member's: 403, no row. While it is shown: one that went, or came, since; not read, as it was
                while !Task.isCancelled {
                    if let w = try? await server.library?.agentWaiting() { waiting = w }
                    try? await Task.sleep(for: .seconds(10))
                }
            }
            .onAppear { Task { trashed = try? await server.library?.trash().count } } // and back from the trash
            .task {
                do { (expiring, unchecked) = (try await server.library?.expiring() ?? [], nil) }
                catch let e as APIError where e.status != 403 && e.status != 404 { unchecked = Library.say(e) } // another member's, the dev server: none
                catch {} // not reached: said above
            }
            .alert("できませんでした", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {} message: { Text(error ?? "") }
            .feels(feel, error: error)
            .onReceive(NotificationCenter.default.publisher(for: UIApplication.didBecomeActiveNotification)) { _ in
                Task { notifications = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus }
            }
        }
    }

    private func say(_ s: UNAuthorizationStatus?) -> String {
        switch s {
        case .authorized, .provisional, .ephemeral: // allowed here; on, if the Mac tells this phone too
            switch server.library?.pushOn {
            case true?: String(localized: "オン")
            case false?: String(localized: "サーバーが未設定")
            case nil: String(localized: "未確認")
            }
        case .denied: String(localized: "オフ")
        case .notDetermined: String(localized: "未設定")
        default: ""
        }
    }
}

/// A row that goes somewhere: its tile and title, a value, and a chevron (or another mark)
private struct SettingRow: View {
    let title: LocalizedStringKey, symbol: String, color: Color
    var value = "", trailing = "chevron.right"

    init(_ title: LocalizedStringKey, _ symbol: String, _ color: Color, value: String = "", trailing: String = "chevron.right") {
        (self.title, self.symbol, self.color, self.value, self.trailing) = (title, symbol, color, value, trailing)
    }

    var body: some View {
        HStack {
            Label { Text(title) } icon: { Tile(symbol, color) }
            Spacer()
            Text(value).foregroundStyle(.secondary)
            Image(systemName: trailing).font(.footnote.weight(.semibold)).foregroundStyle(.tertiary).accessibilityHidden(true)
        }
    }
}

/// The settings' icon: a white symbol on a colored rounded square
struct Tile: View {
    let symbol: String, color: Color
    init(_ symbol: String, _ color: Color) { (self.symbol, self.color) = (symbol, color) }

    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: 15, weight: .semibold))
            .foregroundStyle(.white)
            .frame(width: 30, height: 30)
            .background(color.gradient, in: .rect(cornerRadius: 7))
            .accessibilityHidden(true)
    }
}

/// The commands that connect an agent to this ArtiTail, each copied with a tap: set up once, so a page of its own
private struct AgentsView: View {
    let server: URL
    @State private var copied: String?

    var body: some View {
        Form {
            Section {
                ForEach(agentCommands(server), id: \.command) { a in
                    Button {
                        UIPasteboard.general.string = a.command
                        copied = a.command
                        AccessibilityNotification.Announcement(String(localized: "コピーしました")).post()
                    } label: {
                        HStack(alignment: .firstTextBaseline) {
                            VStack(alignment: .leading, spacing: 3) {
                                Text(verbatim: a.name)
                                Text(verbatim: a.command).font(.caption.monospaced()).foregroundStyle(.secondary)
                            }
                            Spacer()
                            Image(systemName: copied == a.command ? "checkmark" : "doc.on.doc").foregroundStyle(.tint)
                        }
                    }
                    .tint(.primary)
                    .accessibilityLabel(Text("\(a.name) のコマンドをコピー"))
                    .sensoryFeedback(.success, trigger: copied) { _, now in now == a.command }
                }
            } footer: {
                Text("ターミナルで実行すると、そのエージェントがここに成果物を置けるようになります。スキルは、成果物の作り方とコメントへの対応のしかたをエージェントに教えます。")
            }
        }
        .navigationTitle("エージェントにつなぐ")
        .navigationBarTitleDisplayMode(.inline)
    }
}

/// The server's page, in Safari's view over the app: opened in Safari, its address (a universal link the server's
/// apple-app-site-association gives this app) came back to the app
@MainActor func openOnTheWeb(_ u: URL) {
    var top = UIApplication.shared.connectedScenes.compactMap { ($0 as? UIWindowScene)?.keyWindow }.first?.rootViewController
    while let p = top?.presentedViewController, !p.isBeingDismissed { top = p } // not the ⋯ menu, going
    top?.present(SFSafariViewController(url: u.absoluteURL), animated: true)
}
