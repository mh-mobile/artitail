import SwiftUI

/// One screen: what goes, its title, 追加
struct ShareView: View {
    @Bindable var share: Share
    @State private var leaving = false
    @State private var asked = "" // as the app's add sheet

    var body: some View {
        NavigationStack {
            Form {
                switch share.phase {
                case .loading:
                    ProgressView { Text("読み込んでいます…") }
                case .done:
                    Label("追加しました", systemImage: "checkmark.circle.fill").foregroundStyle(Color.saved)
                default:
                    if !share.files.isEmpty {
                        Section {
                            ForEach(share.files.prefix(5), id: \.self) { Text($0.name).lineLimit(1) }
                            if share.files.count > 5 { Text("ほか \(share.files.count - 5) 個").foregroundStyle(.secondary) }
                        }
                        Section { TextField("タイトル", text: $share.title) }
                    }
                    if let left = share.left { Text(left).foregroundStyle(.secondary) }
                    if case .sending(let p) = share.phase {
                        ProgressView(value: p) { Text("送っています…") }
                    }
                    if case .failed(let why) = share.phase { Text(why).foregroundStyle(.red) }
                }
            }
            .navigationTitle("ArtiTail に追加")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("やめる") {
                        if case .sending(let p) = share.phase, let l = askedToClose(sent: p, changed: false) { (asked, leaving) = (l, true) } else { share.cancel() }
                    }
                    .confirmationDialog(asked, isPresented: $leaving, titleVisibility: .visible) { Button("閉じる", role: .destructive) { share.cancel() } }
                }
                ToolbarItem(placement: .confirmationAction) { Button("追加") { share.send() }.disabled(!share.canSend) }
            }
        }
    }
}
