import SwiftUI

/// What was deleted in the last 30 days (the owner's): put back as it was, or removed for good
struct TrashView: View {
    let library: Library
    @State private var items: [Trashed]?
    @State private var dropping: [Trashed] = [] // to be removed for good, once confirmed: those shown then
    @State private var asking = false
    @State private var busy = false
    @State private var failed: String? // not read
    @State private var error: String?
    @State private var feel: Feel?

    var body: some View {
        List {
            if let items, !items.isEmpty {
                Section {
                    ForEach(items, id: \.key) { t in
                        HStack {
                            VStack(alignment: .leading, spacing: 3) {
                                Text(verbatim: t.title).lineLimit(2)
                                Text("残り \(t.daysLeft()) 日 · \(t.size.formatted(.byteCount(style: .file)))")
                                    .font(.footnote).foregroundStyle(.secondary)
                            }
                            Spacer()
                            Button("一覧に戻す") { run { try await library.restore(t) } }
                                .buttonStyle(.bordered).buttonBorderShape(.capsule)
                                .accessibilityLabel(Text("「\(t.title)」を一覧に戻す"))
                        }
                        .swipeActions { Button("完全に削除", systemImage: "trash") { ask([t]) }.tint(.red) }
                        .contextMenu { Button("完全に削除", systemImage: "trash", role: .destructive) { ask([t]) } }
                    }
                } footer: {
                    Text("削除した成果物は、30 日後に完全に消えます。それまでは、版もコメントもそのまま戻せます（公開リンクは戻りません）。")
                }
            }
        }
        .disabled(busy)
        .overlay {
            if let failed, items == nil {
                ContentUnavailableView { Label(failed, systemImage: "wifi.exclamationmark") } actions: { Button("もう一度") { Task { await read() } } }
            } else if let items { if items.isEmpty { ContentUnavailableView("ゴミ箱は空です", systemImage: "trash") } } else { ProgressView() }
        }
        .navigationTitle("ゴミ箱")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let items, !items.isEmpty {
                ToolbarItem(placement: .primaryAction) { Button("空にする", role: .destructive) { ask(items) }.disabled(busy) }
            }
        }
        .task { await read() }
        .refreshable { await read() }
        // An alert: a dialog would hang from the list, not from what was tapped
        .alert(dropping.count == 1 ? Text("「\(dropping[0].title)」を完全に削除しますか？") : Text("ゴミ箱の \(dropping.count) 件を完全に削除しますか？"),
               isPresented: $asking) {
            let these = dropping
            Button("完全に削除", role: .destructive) { run { for t in these { try await library.purge(t) } } }
            Button("キャンセル", role: .cancel) {}
        } message: { Text("元に戻せません。") }
        .alert("できませんでした", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {} message: { Text(error ?? "") }
        .feels(feel, error: error)
    }

    private func ask(_ t: [Trashed]) { (dropping, asking) = (t, true) }

    private func read() async {
        do { (items, failed) = (try await library.trash(), nil) } catch { failed = Library.say(error) }
    }

    private func run(_ f: @escaping () async throws -> Void) {
        busy = true
        Task {
            do { try await f(); feel = Feel(.success) } catch { self.error = Library.say(error) }
            await read()
            busy = false
        }
    }
}
