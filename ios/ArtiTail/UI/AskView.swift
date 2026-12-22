import AVKit
import SwiftUI

/// Where the video shown is: Ask AI and comments say which scene they're about.
@MainActor @Observable final class Playhead {
    @ObservationIgnored weak var player: AVPlayer?
    @ObservationIgnored var aside = false // the player is another video's than the version's entry, which a moment is of
    var version = 0 // whose player it is; 0: let go
    var asked = false // a comment or a question about it is being written: it stays, whatever it does

    /// The version playing, or paused part way, when the latest is another: it plays on, the newer said beside it
    func held(in a: Artifact) -> Int? {
        guard version > 0, version < a.version, a.versions.contains(where: { $0.version == version }), let p = player else { return nil }
        if asked { return version }
        if p.currentItem?.status == .failed, !offline(p.currentItem?.error) { return nil } // it can't be played: the newer one may
        let at = p.currentTime().seconds, end = p.currentItem?.duration.seconds ?? .nan
        return p.timeControlStatus != .paused || at > 1 && !(at >= end - 0.5) ? version : nil
    }

    /// A version picked (a link, the menu; nil: the latest, which follows new ones), shown from now on: the player's,
    /// also when it is shown already, which no change of the version shown says (a newer one would stop it). The
    /// version to pin (nil: the latest)
    func pick(_ v: Int?, home: Int) -> Int? {
        version = v ?? home
        return v == home ? nil : v
    }

    var seconds: Double? {
        guard !aside, let t = player?.currentTime().seconds, t.isFinite, t >= 0 else { return nil }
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
        task = nil // its own end doesn't clear it: the key is another's by then
        self.key = key
        turns = []
    }

    /// unanswered: called when it ended with no word of an answer
    func ask(_ q: String, at: Double?, api: API, id: String, version: Int, unanswered: @escaping @MainActor () -> Void = {}) {
        let history = askHistory(turns.filter { $0.error == nil && !$0.a.isEmpty }.map { AskTurn(q: $0.sent, a: $0.a) })
        turns.append(Turn(q: q, at: at))
        let i = turns.count - 1, key = self.key
        task = Task {
            var heard = false
            defer {
                if self.key == key { task = nil }
                if !heard { unanswered() }
            }
            @MainActor func set(_ f: (inout Turn) -> Void) { if self.key == key, turns.indices.contains(i) { f(&turns[i]) } }
            do {
                for try await t in try await api.ask(id, version: version, question: q, history: history, at: at) { heard = heard || !t.isEmpty; set { $0.a += t } }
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
    @FocusState private var typing: Bool
    private var q: String { library.unsent[id]?.question ?? "" }

    var body: some View {
        NavigationStack {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 12) {
                    if talk.turns.isEmpty {
                        Text("この Mac の Claude Code が、見ている版（v\(version)）について答えます。版のテキストファイル（画面に出ていないものも）とタイトル・説明・タグ、動画なら見ている時刻の 1 コマを Claude に送ります。答えは成果物の内容に左右されることがあります。")
                            .font(.footnote).foregroundStyle(.secondary)
                    }
                    ForEach(talk.turns) { turn in
                        HStack { // the question: a bubble its own size, on the right
                            Spacer(minLength: 48)
                            Text("\(Text(turn.at.map { "\(mmss($0))  " } ?? "").foregroundStyle(.secondary))\(turn.q)")
                                .padding(.horizontal, 12).padding(.vertical, 8)
                                .background(.tint.opacity(0.18), in: RoundedRectangle(cornerRadius: 16))
                        }
                        if !turn.a.isEmpty {
                            Text(askMarkdown(turn.a)).textSelection(.enabled)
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
            .safeAreaBar(edge: .bottom) {
                ComposeBar(text: Binding { q } set: { t in library.write(id) { $0.question = t } }, prompt: Text("この成果物について質問")) {
                    if talk.answering {
                        RoundButton(symbol: "stop.fill", label: "止める") { talk.stop() }
                    } else {
                        RoundButton(symbol: "arrow.up", label: "送る", action: send)
                            .disabled(q.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    }
                }
                .focused($typing)
                .onChange(of: typing) { if typing { playhead?.player?.pause() } } // as the page: the moment it is about stays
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
        library.write(id) { $0.question = "" }
        talk.reset("\(id)/\(version)") // a new version came meanwhile: asked about it, without the earlier turns
        talk.ask(text, at: playhead?.seconds, api: library.api, id: id, version: version) { // nothing came: no retyping
            if library.unsent[id]?.question ?? "" == "" { library.write(id) { $0.question = text } }
        }
    }
}

/// An answer's Markdown, inline (bold, code), its line breaks kept; plain text if it can't be read. A link stays its
/// words, not a tap: the answer repeats what the artifact says, and anyone on the tailnet can write that.
func askMarkdown(_ s: String) -> AttributedString {
    var a = (try? AttributedString(markdown: s, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace))) ?? AttributedString(s)
    for r in a.runs.compactMap({ $0.link == nil ? nil : $0.range }) { a[r].link = nil }
    return a
}
