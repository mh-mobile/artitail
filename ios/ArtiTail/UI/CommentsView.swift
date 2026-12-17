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
    var target: CommentSpot? = nil // a board's node or edge selected: the comment is about it (till 指定をやめる)
    var pick: BoardPick? = nil // the board's: a comment's node or edge named, and shown there
    @State private var dropped = false
    @Environment(\.scenePhase) private var phase
    @State private var delivery: CommentDelivery?
    @State private var deliveryFailed = false
    @State private var deliverySequence = 0
    @State private var text = ""
    @State private var sending = false
    @State private var error: String?
    @State private var sent: LocalizedStringKey?
    @State private var feel: Feel?
    @FocusState private var typing: Bool

    var body: some View {
        let all = library.details[id]?.comments ?? []
        let open = all.filter(\.isOpen), done = all.filter { !$0.isOpen }
        NavigationStack {
            List {
                Section {
                    Text("次の版への要望を書いておけます。あなたのエージェント（Claude Code など）に頼むと、ArtiTail の MCP で読んで直し、対応した版がここに出ます。")
                        .font(.footnote).foregroundStyle(.secondary)
                    if !open.isEmpty {
                        // To the owner's agent waiting in wait_for_comments: the comments, nothing to paste
                        Button {
                            run {
                                let waiting = try await library.sendToAgent(id)
                                await readDelivery()
                                feel = Feel(waiting ? .success : .warning)
                                sent = waiting
                                    ? "待っているエージェントに送りました。"
                                    : "この成果物を受け取るエージェントは、まだ待っていません。待ちはじめたら渡ります。"
                            }
                        } label: { Label("待っているエージェントに送る", systemImage: "paperplane") }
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
                        }
                        ShareLink(item: ask) { Label("エージェントに頼む文を送る", systemImage: "square.and.arrow.up") } // to any other agent
                    }
                }
                if deliveryFailed {
                    Section { Text("配信状況を取得できません").foregroundStyle(.secondary) }
                } else if let delivery, open.contains(where: delivery.includes) {
                    Section {
                        VStack(alignment: .leading, spacing: 4) {
                            Text(delivery.queued ? "待機中" : "配信済み").font(.subheadline)
                            Text(delivery.dispatchedAt ?? delivery.sentAt, format: .dateTime.month().day().hour().minute()).font(.caption).foregroundStyle(.secondary)
                            if !delivery.queued { Text("受領・着手は未確認です。").font(.caption).foregroundStyle(.secondary) }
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
            .alert("送りました", isPresented: Binding(get: { sent != nil }, set: { if !$0 { sent = nil } })) {} message: { Text(sent ?? "") }
            .alert("できませんでした", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {} message: { Text(error ?? "") }
            .feels(feel, error: error)
        }
        .task(id: phase == .active) {
            guard phase == .active else { return }
            repeat {
                await readDelivery()
                try? await Task.sleep(for: .seconds(5))
            } while !Task.isCancelled
        }
        .presentationDetents([.medium, .large])
        .presentationBackground(Color(uiColor: .systemGroupedBackground)) // glass let the page show through the comments
    }

    /// A late read cannot overwrite the status fetched after sending again. Failed reads remove stale status.
    private func readDelivery() async {
        deliverySequence += 1
        let sequence = deliverySequence
        do {
            let next = try await library.api.commentDelivery(id)
            guard sequence == deliverySequence, !Task.isCancelled else { return }
            delivery = next
            deliveryFailed = false
        } catch {
            guard sequence == deliverySequence, !Task.isCancelled else { return }
            delivery = nil
            deliveryFailed = true
        }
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
            Button { toggle(c) } label: {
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
                    if let s = c.spot {
                        Button {
                            if pick?.show?(s) == true { dismiss() } else { error = String(localized: "いまのボードにはありません") }
                        } label: { chip(name(s)).foregroundStyle(.tint) }
                        .buttonStyle(.borderless)
                        .accessibilityHint(Text("ボードで見る"))
                    }
                    if let d = c.doneIn { chip(String(localized: "v\(d) で対応")) }
                    if let delivery, delivery.includes(c) { chip(String(localized: delivery.queued ? "待機中" : "配信済み")) }
                    Spacer(minLength: 0)
                    Text(c.created, format: .relative(presentation: .named, unitsStyle: .narrow)).monospacedDigit()
                }
                .font(.caption).foregroundStyle(.secondary)
                if let v = c.doneIn, let note = library.details[id]?.at(v)?.changeNote, !note.isEmpty {
                    Text("v\(v) の変更説明：\(note)").font(.caption).foregroundStyle(.secondary)
                }
            }
        }
        .padding(.vertical, 2)
        .contextMenu { // the same as the swipes, for one who doesn't know them
            Button { toggle(c) } label: {
                c.isOpen ? Label("対応済みにする", systemImage: "checkmark") : Label("未対応に戻す", systemImage: "arrow.uturn.backward")
            }
            Button(role: .destructive) { run { try await library.deleteComment(id, comment: c.id) } } label: { Label("削除", systemImage: "trash") }
        }
        .swipeActions(edge: .trailing) {
            Button(role: .destructive) { run { try await library.deleteComment(id, comment: c.id) } } label: { Label("削除", systemImage: "trash") }
        }
        .swipeActions(edge: .leading) {
            Button { toggle(c) } label: {
                c.isOpen ? Label("対応済みにする", systemImage: "checkmark") : Label("未対応に戻す", systemImage: "arrow.uturn.backward")
            }
            .tint(c.isOpen ? .green : .orange)
        }
    }

    /// Done (felt as a success), or open again
    private func toggle(_ c: Comment) {
        run {
            try await library.setDone(id, comment: c.id, done: c.isOpen)
            feel = Feel(c.isOpen ? .success : .selection)
        }
    }

    /// A comment's node or edge, as the board drawn has it
    private func name(_ s: CommentSpot) -> String {
        if let n = pick?.board?.name(s) { return n }
        if case .edge = s { return String(localized: "線") }
        return String(localized: "ボードの要素")
    }

    private func chip(_ s: String) -> some View {
        Text(s).padding(.horizontal, 7).padding(.vertical, 1).background(.fill.tertiary, in: Capsule())
    }

    private var compose: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let s = target, !dropped {
                HStack(spacing: 8) {
                    Text("\(name(s)) へのコメントになります").lineLimit(1)
                    Button("指定をやめる") { dropped = true }.buttonStyle(.borderless)
                }
                .font(.caption).foregroundStyle(.secondary).padding(.horizontal)
            }
            composeBar
        }
    }

    private var composeBar: some View {
        ComposeBar(text: $text, prompt: Text("v\(shown) へのコメント（次の版への要望）"), lines: 3...6) {
            RoundButton(symbol: "arrow.up", label: "送る") {
                let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
                sending = true
                run {
                    defer { sending = false }
                    try await library.addComment(id, version: shown, at: playhead?.seconds, on: dropped ? nil : target, text: t)
                    text = ""
                    feel = Feel(.impact(weight: .light))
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
