import SwiftUI

/// The videos saved on this phone (an artifact's その他 › オフライン用に保存): played from here without the Mac.
struct SavedView: View {
    @Environment(Library.self) private var library
    @Environment(\.dismiss) private var dismiss
    @State private var playing: Saved.Item?

    var body: some View {
        let saved = library.saved
        NavigationStack {
            List {
                ForEach(saved.items) { i in
                    Button { playing = i } label: {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(i.title).foregroundStyle(.primary)
                            Text("v\(i.version)・\(i.bytes.formatted(.byteCount(style: .file)))").font(.caption).foregroundStyle(.secondary)
                        }
                    }
                }
                .onDelete { $0.map { saved.items[$0] }.forEach(saved.remove) }
            }
            .overlay {
                if saved.items.isEmpty {
                    ContentUnavailableView("保存した動画はありません", systemImage: "arrow.down.circle",
                                           description: Text("動画の「その他」から「オフライン用に保存」で保存できます。"))
                }
            }
            .navigationTitle("保存した動画")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("閉じる") { dismiss() } }
                if !saved.items.isEmpty { ToolbarItem(placement: .primaryAction) { EditButton() } }
            }
            .fullScreenCover(item: $playing) { i in
                if let url = saved.local(i.artifact, i.version) {
                    VideoView(url: url, playhead: Playhead())
                        .ignoresSafeArea()
                        .overlay(alignment: .topLeading) {
                            Button { playing = nil } label: { Label("閉じる", systemImage: "xmark") }
                                .labelStyle(.iconOnly).buttonStyle(.glass).controlSize(.large).padding()
                        }
                }
            }
        }
    }
}
