import SwiftUI

/// The owner's comments on an artifact, for their agent to address: open ones first, marked done or deleted
/// with a swipe, written for the version shown.
struct CommentsView: View {
    @Environment(Library.self) private var library
    @Environment(\.dismiss) private var dismiss
    let id: String
    let shown: Int
    let playhead: Playhead? // a video's: a comment says which scene it's about
    @State private var text = ""
    @State private var sending = false
    @State private var error: String?
    @FocusState private var typing: Bool

    var body: some View {
        let all = library.details[id]?.comments ?? []
        let open = all.filter(\.isOpen), done = all.filter { !$0.isOpen }
        NavigationStack {
            List {
                if all.isEmpty {
                    Text("コメントはまだありません。書いたコメントは、エージェントが次の版で対応します。").foregroundStyle(.secondary)
                }
                if !open.isEmpty { Section("未対応") { ForEach(open) { row($0) } } }
                if !done.isEmpty { Section("対応済み") { ForEach(done) { row($0) } } }
            }
            .safeAreaInset(edge: .bottom) { compose }
            .navigationTitle("コメント")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("閉じる") { dismiss() } } }
            .alert("できませんでした", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {} message: { Text(error ?? "") }
        }
        .presentationDetents([.medium, .large])
    }

    private func row(_ c: Comment) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(c.text).foregroundStyle(c.isOpen ? .primary : .secondary)
            HStack(spacing: 4) {
                Text("v\(c.version)")
                if let at = c.at { Text("· \(Duration.seconds(at).formatted(.time(pattern: .minuteSecond)))") }
                if let d = c.doneIn { Text("· v\(d) で対応") }
                Text("·")
                Text(c.created, format: .relative(presentation: .named))
            }
            .font(.caption).foregroundStyle(.secondary)
        }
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

    private var compose: some View {
        HStack(alignment: .bottom) {
            TextField("v\(shown) へのコメント", text: $text, axis: .vertical)
                .lineLimit(1...5)
                .focused($typing)
                .textFieldStyle(.roundedBorder)
            Button {
                let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
                sending = true
                run {
                    defer { sending = false }
                    try await library.addComment(id, version: shown, at: playhead?.seconds, text: t)
                    text = ""
                }
            } label: {
                Image(systemName: "arrow.up.circle.fill").font(.title2)
            }
            .disabled(sending || text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            .accessibilityLabel(Text("送る"))
        }
        .padding()
        .background(.bar)
    }

    private func run(_ f: @escaping () async throws -> Void) {
        Task {
            do { try await f() } catch { self.error = Library.say(error) }
        }
    }
}
