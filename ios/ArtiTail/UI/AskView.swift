import AVKit
import SwiftUI

/// Where the video shown is: Ask AI and comments say which scene they're about.
@MainActor final class Playhead {
    weak var player: AVPlayer?

    var seconds: Double? {
        guard let t = player?.currentTime().seconds, t.isFinite, t >= 0 else { return nil }
        return t
    }
}

/// A talk with claude on the Mac about one version (as the page: a new version, a new talk).
@MainActor @Observable final class AskTalk {
    struct Turn: Identifiable {
        let id = UUID()
        let q: String
        let at: Double?
        var a = ""
        var error: String?

        /// The question as the history carries it: with the scene it was asked at
        var sent: String { at.map { String(localized: "（\(mmss($0)) の場面）") + q } ?? q }
    }

    private(set) var key = ""
    private(set) var turns: [Turn] = []
    private var task: Task<Void, Never>?

    var answering: Bool { task != nil }

    /// Another version: the talk starts over
    func reset(_ key: String) {
        guard key != self.key else { return }
        stop()
        self.key = key
        turns = []
    }

    func ask(_ q: String, at: Double?, api: API, id: String, version: Int) {
        let history = askHistory(turns.filter { $0.error == nil && !$0.a.isEmpty }.map { AskTurn(q: $0.sent, a: $0.a) })
        turns.append(Turn(q: q, at: at))
        let i = turns.count - 1, key = self.key
        task = Task {
            defer { if self.key == key { task = nil } }
            @MainActor func set(_ f: (inout Turn) -> Void) { if self.key == key, turns.indices.contains(i) { f(&turns[i]) } }
            do {
                for try await t in try await api.ask(id, version: version, question: q, history: history, at: at) { set { $0.a += t } }
                if Task.isCancelled { set { $0.error = String(localized: "止めました") } }
                else if turns.indices.contains(i), turns[i].a.isEmpty { set { $0.error = String(localized: "答えがありませんでした") } }
            } catch is CancellationError {
                set { $0.error = String(localized: "止めました") }
            } catch let e as URLError where e.code == .cancelled {
                set { $0.error = String(localized: "止めました") }
            } catch {
                set { $0.error = Library.say(error) }
            }
        }
    }

    /// Stops the answer (and claude behind it)
    func stop() { task?.cancel() }
}

/// Ask AI about the version shown, as the page's panel: questions, answers as they come, stop.
struct AskView: View {
    @Environment(Library.self) private var library
    @Environment(\.dismiss) private var dismiss
    let talk: AskTalk
    let id: String
    let version: Int
    let playhead: Playhead?
    @State private var q = ""

    var body: some View {
        NavigationStack {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 12) {
                    if talk.turns.isEmpty {
                        Text("この版（v\(version)）について質問できます。質問と中身は Claude Code を通して Anthropic に送られます。")
                            .font(.footnote).foregroundStyle(.secondary)
                    }
                    ForEach(talk.turns) { turn in
                        HStack {
                            Spacer(minLength: 40)
                            Text("\(Text(turn.at.map { "\(mmss($0))  " } ?? "").foregroundStyle(.secondary))\(turn.q)")
                        }
                        .padding(10)
                        .background(.tint.opacity(0.12), in: RoundedRectangle(cornerRadius: 12))
                        .frame(maxWidth: .infinity, alignment: .trailing)
                        if !turn.a.isEmpty {
                            Text(markdown(turn.a)).textSelection(.enabled)
                        }
                        if let e = turn.error {
                            Text(e).font(.footnote).foregroundStyle(.red)
                        } else if turn.a.isEmpty && talk.answering && turn.id == talk.turns.last?.id {
                            ProgressView().padding(.leading, 4)
                        }
                    }
                }
                .padding()
            }
            .defaultScrollAnchor(.bottom)
            .safeAreaInset(edge: .bottom) {
                HStack(alignment: .bottom) {
                    TextField("v\(version) について質問", text: $q, axis: .vertical)
                        .lineLimit(1...5)
                        .textFieldStyle(.roundedBorder)
                    if talk.answering {
                        Button { talk.stop() } label: { Image(systemName: "stop.circle.fill").font(.title2) }
                            .accessibilityLabel(Text("止める"))
                    } else {
                        Button(action: send) { Image(systemName: "arrow.up.circle.fill").font(.title2) }
                            .disabled(q.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                            .accessibilityLabel(Text("送る"))
                    }
                }
                .padding()
                .background(.bar)
            }
            .navigationTitle("AI に聞く")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("閉じる") { dismiss() } } }
        }
        .presentationDetents([.medium, .large])
        .presentationBackground(Color(uiColor: .systemBackground)) // glass let the artifact show through the answer
        .presentationBackgroundInteraction(.enabled(upThrough: .medium)) // the artifact stays usable beside it
    }

    private func send() {
        let text = q.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }
        q = ""
        talk.ask(text, at: playhead?.seconds, api: library.api, id: id, version: version)
    }

    /// The answer's Markdown, inline (bold, code, links), its line breaks kept; plain text if it can't be read
    private func markdown(_ s: String) -> AttributedString {
        (try? AttributedString(markdown: s, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace))) ?? AttributedString(s)
    }
}
