import SwiftUI

/// The artifacts, newest first: searched by their fields and their files' text, and by project.
struct ListView: View {
    @Environment(Library.self) private var library
    @Binding var selected: Row.ID?
    @State private var query = ""
    @State private var project: String?
    @State private var showSettings = false
    @State private var add: AddSource?

    var body: some View {
        let rows = library.visible(query: query, project: project)
        List(rows, selection: $selected) { row in
            RowView(row: row, hit: library.hitsFor == query.trimmingCharacters(in: .whitespaces) ? library.hits[row.id] : nil)
                .tag(row.id)
        }
        .listStyle(.plain)
        .overlay {
            if library.rows.isEmpty {
                switch library.phase {
                case .idle, .loading: ProgressView()
                case .failed(let why):
                    ContentUnavailableView {
                        Label("読み込めませんでした", systemImage: "wifi.exclamationmark")
                    } description: { Text(why) } actions: {
                        Button("もう一度") { Task { await library.refresh() } }
                    }
                case .loaded: ContentUnavailableView("まだありません", systemImage: "tray", description: Text("エージェントが登録すると、ここに並びます。"))
                }
            } else if rows.isEmpty {
                ContentUnavailableView.search(text: query)
            }
        }
        .safeAreaInset(edge: .bottom) {
            // Shown over a list already read: it stays, the reason is a line under it
            if case .failed(let why) = library.phase, !library.rows.isEmpty {
                Text(why).font(.footnote).foregroundStyle(.secondary).padding(8).frame(maxWidth: .infinity).background(.bar)
            }
        }
        .searchable(text: $query, prompt: Text("タイトルや本文で検索"))
        .task(id: query) {
            try? await Task.sleep(for: .milliseconds(300)) // typing on: this one is cancelled
            if !Task.isCancelled { await library.search(query) }
        }
        .refreshable { await library.refresh() }
        .navigationTitle(project ?? "ArtiTail")
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Menu { AddItems(source: $add) } label: { Label("追加", systemImage: "plus") }
            }
            // One menu for the rest: beside two panes, more buttons would cut the title short
            ToolbarItem(placement: .topBarTrailing) {
                Menu {
                    if !library.projects.isEmpty {
                        Picker(selection: $project) {
                            Text("すべて").tag(String?.none)
                            ForEach(library.projects, id: \.self) { Text($0).tag(Optional($0)) }
                        } label: { Label("プロジェクト", systemImage: "folder") }
                        .pickerStyle(.menu)
                    }
                    Button { showSettings = true } label: { Label("設定", systemImage: "gearshape") }
                } label: {
                    Label("その他", systemImage: project == nil ? "ellipsis.circle" : "line.3.horizontal.decrease.circle.fill")
                }
            }
        }
        .sheet(isPresented: $showSettings) { SettingsView() }
        .adding($add, project: project) { selected = $0.id }
    }
}

/// One row: what it is (its picture, or its kind's icon), its title, and when.
struct RowView: View {
    @Environment(Library.self) private var library
    let row: Row
    let hit: Hit?

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            Lead(row: row)
            VStack(alignment: .leading, spacing: 3) {
                Text(row.title).font(.headline).lineLimit(2)
                HStack(spacing: 4) {
                    if let p = row.project { Text(p) ; Text("·") }
                    Text(row.updated, format: .relative(presentation: .named, unitsStyle: .abbreviated))
                    if row.version > 1 { Text("· v\(row.version)") }
                }
                .font(.caption).foregroundStyle(.secondary).lineLimit(1)
                if let hit {
                    Text(hit.text).font(.caption).foregroundStyle(.secondary).lineLimit(2)
                }
            }
            Spacer(minLength: 0)
            if let n = row.openComments, n > 0 {
                Label("\(n)", systemImage: "text.bubble").labelStyle(.titleAndIcon).font(.caption2.bold())
                    .padding(.horizontal, 6).padding(.vertical, 2)
                    .background(.tint.opacity(0.15), in: Capsule())
                    .accessibilityLabel(Text("未対応のコメント \(n)"))
            }
        }
        .padding(.vertical, 2)
        .accessibilityElement(children: .combine)
    }
}

/// The row's picture: a photo or a video's still from the server, else the kind's icon in its color
struct Lead: View {
    @Environment(Library.self) private var library
    let row: Row

    var body: some View {
        let kind = Kind(of: row.entry)
        let icon = RoundedRectangle(cornerRadius: 10)
            .fill(Color(hex: library.color(kind)).gradient)
            .overlay { Image(systemName: kind.symbol).font(.title3).foregroundStyle(.white).accessibilityHidden(true) }
        Group {
            if row.image != nil || kind == .video {
                AsyncImage(url: library.api.thumbURL(row.id, version: row.version)) { phase in
                    if let image = phase.image { image.resizable().scaledToFill() } else { icon }
                }
                .clipShape(RoundedRectangle(cornerRadius: 10))
            } else {
                icon
            }
        }
        .frame(width: 52, height: 52)
        .accessibilityHidden(true)
    }
}
