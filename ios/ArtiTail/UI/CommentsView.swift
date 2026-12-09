import SwiftUI

/// The owner's comments on an artifact, for their agent to address: open ones first, marked done or deleted
/// with a swipe, written for the version shown.
struct CommentsView: View {
    @Environment(Library.self) private var library
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    let id: String
    let shown: Int
    let playhead: Playhead? // a video's: a comment says which scene it's about
    @State private var text = ""
    @State private var sending = false
    @State private var revising = false // a tap on its way, and the reading after it
    @State private var error: String?
    @FocusState private var typing: Bool

    var body: some View {
        let all = library.details[id]?.comments ?? []
        let open = all.filter(\.isOpen), done = all.filter { !$0.isOpen }
        NavigationStack {
            List {
                Section {
                    Text("次の版への要望を書いておけます。あなたのエージェント（Claude Code など）に頼むと、ArtiTail の MCP で読んで直し、対応した版がここに出ます。")
                        .font(.footnote).foregroundStyle(.secondary)
                    let rv = library.revisions[id]
                    if !open.isEmpty && library.revisable.contains(id) || rv?.isRunning == true {
                        // claude on the Mac makes the open comments into a new version (as Ask AI: the page and the comments go to Anthropic)
                        Button {
                            revising = true
                            run { defer { revising = false }; try await library.revise(id) }
                        } label: {
                            Label("直してもらう", systemImage: "wand.and.stars")
                        }
                        .disabled(revising || rv?.isRunning == true)
                    }
                    if let rv { reviseStatus(rv).font(.footnote).foregroundStyle(.secondary) }
                    if !open.isEmpty {
                        // As the page: only the id goes (the agent reads the comments itself); the sheet also copies
                        let ask = String(localized: "ArtiTail の成果物 \(id) の未対応のコメントを get_artifact で読み、反映した次の版を publish_artifact で出してください（id を付け、resolves に対応したコメントの id を入れる）。")
                        if let u = grokURL(ask) {
                            Link(destination: u) { Label("Grok Bot に頼む", systemImage: "arrow.up.forward.app") }
                        } else if by("muse"), !ProcessInfo.processInfo.isiOSAppOnMac, let u = URL(string: "hatch://") {
                            // Muse's app takes no text: it's copied, to paste there (there's no Muse for the Mac)
                            Button {
                                UIPasteboard.general.string = ask
                                openURL(u)
                            } label: { Label("頼む文をコピーして Muse を開く", systemImage: "arrow.up.forward.app") }
                        } else {
                            ShareLink(item: ask) { Label("エージェントに頼む文を送る", systemImage: "square.and.arrow.up") }
                        }
                    }
                }
                if !open.isEmpty { Section("未対応 \(open.count)") { ForEach(open) { row($0) } } }
                if !done.isEmpty { Section("対応済み \(done.count)") { ForEach(done) { row($0) } } }
            }
            .safeAreaBar(edge: .bottom) { compose }
            .navigationTitle("コメント")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("閉じる") { dismiss() } } }
            .alert("できませんでした", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {} message: { Text(error ?? "") }
        }
        .presentationDetents([.medium, .large])
        .presentationBackground(Color(uiColor: .systemGroupedBackground)) // glass let the page show through the comments
    }

    /// A bot whose name starts so published a version
    private func by(_ bot: String) -> Bool {
        (library.details[id]?.versions ?? []).contains { $0.bot == true && $0.createdBy?.hasPrefix(bot) == true }
    }

    /// Grok Bot's app opened on its chat with the request typed in (not sent), when a Grok bot published a version
    private func grokURL(_ text: String) -> URL? {
        guard by("grokbot") else { return nil }
        var c = URLComponents(string: "grokbot://app/v1/prompt")
        c?.queryItems = [URLQueryItem(name: "text", value: text)]
        return c?.url
    }

    private func row(_ c: Comment) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            // As Reminders: the circle marks it done (and back)
            Button { run { try await library.setDone(id, comment: c.id, done: c.isOpen) } } label: {
                Image(systemName: c.isOpen ? "circle" : "checkmark.circle.fill")
                    .font(.title3)
                    .foregroundStyle(c.isOpen ? AnyShapeStyle(.secondary) : AnyShapeStyle(.tint))
            }
            .buttonStyle(.borderless)
            .accessibilityLabel(Text(c.isOpen ? "対応済みにする" : "未対応に戻す"))
            VStack(alignment: .leading, spacing: 6) {
                Text(c.text).foregroundStyle(c.isOpen ? .primary : .secondary)
                HStack(spacing: 6) {
                    chip("v\(c.version)")
                    if let at = c.at { chip(Duration.seconds(at).formatted(.time(pattern: .minuteSecond))) }
                    if let d = c.doneIn { chip(String(localized: "v\(d) で対応")) }
                    Spacer(minLength: 0)
                    Text(c.created, format: .relative(presentation: .named, unitsStyle: .narrow)).monospacedDigit()
                }
                .font(.caption).foregroundStyle(.secondary)
            }
        }
        .padding(.vertical, 2)
        .contextMenu { // the same as the swipes, for one who doesn't know them
            Button { run { try await library.setDone(id, comment: c.id, done: c.isOpen) } } label: {
                c.isOpen ? Label("対応済みにする", systemImage: "checkmark") : Label("未対応に戻す", systemImage: "arrow.uturn.backward")
            }
            Button(role: .destructive) { run { try await library.deleteComment(id, comment: c.id) } } label: { Label("削除", systemImage: "trash") }
        }
        .swipeActions(edge: .trailing) {
            Button(role: .destructive) { run { try await library.deleteComment(id, comment: c.id) } } label: { Label("削除", systemImage: "trash") }
        }
        .swipeActions(edge: .leading) {
            Button { run { try await library.setDone(id, comment: c.id, done: c.isOpen) } } label: {
                c.isOpen ? Label("対応済みにする", systemImage: "checkmark") : Label("未対応に戻す", systemImage: "arrow.uturn.backward")
            }
            .tint(c.isOpen ? .green : .orange)
        }
    }

    private func reviseStatus(_ rv: Revise) -> some View {
        if rv.isRunning {
            return Text("claude が直しています…（終わると新しい版が出ます）")
        }
        var s = rv.error.map { String(localized: "直せませんでした：\($0)") } ?? String(localized: "v\(rv.version ?? 0) で \(rv.resolved ?? 0) 件に対応")
        if let k = rv.skipped, !k.isEmpty {
            s += String(localized: "（\(k.count) 件は見送り：\(k.map(\.why).joined(separator: " / "))）")
        }
        return Text(s)
    }

    private func chip(_ s: String) -> some View {
        Text(s).padding(.horizontal, 7).padding(.vertical, 1).background(.fill.tertiary, in: Capsule())
    }

    private var compose: some View {
        ComposeBar(text: $text, prompt: Text("v\(shown) へのコメント（次の版への要望）")) {
            RoundButton(symbol: "arrow.up", label: "送る") {
                let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
                sending = true
                run {
                    defer { sending = false }
                    try await library.addComment(id, version: shown, at: playhead?.seconds, text: t)
                    text = ""
                }
            }
            .disabled(sending || text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
        }
        .focused($typing)
    }

    private func run(_ f: @escaping () async throws -> Void) {
        Task {
            do { try await f() } catch { self.error = Library.say(error) }
        }
    }
}
