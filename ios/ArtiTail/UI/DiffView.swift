import SwiftUI

/// The version shown against the one before it: the files that changed, and the lines of a changed text file.
struct DiffView: View {
    @Environment(Library.self) private var library
    @Environment(\.dismiss) private var dismiss
    let id: String
    let version: Int
    @State private var diff: DiffResponse?
    @State private var error: String?
    /// Per file: its rows once compared, or why not
    @State private var lines: [String: Result<[DiffRow], LineError>] = [:]
    @State private var loading: Set<String> = []

    struct LineError: Error { let why: String }

    var body: some View {
        NavigationStack {
            List {
                if let d = diff {
                    let changed = d.files.filter { $0.status != "same" }.sorted { order($0) < order($1) }
                    let same = d.files.count - changed.count
                    Section {
                        Text("v\(d.from) → v\(d.to)").font(.headline)
                        Text(changed.isEmpty ? String(localized: "ファイルの中身は同じです") : String(localized: "変わったファイル \(changed.count)"))
                            .foregroundStyle(.secondary)
                    }
                    ForEach(changed) { f in Section { file(f, d) } }
                    if same > 0 { Text("同じファイル \(same)").foregroundStyle(.secondary) }
                } else if let error {
                    Text(error).foregroundStyle(.red)
                } else {
                    ProgressView()
                }
            }
            .navigationTitle("前の版との差分")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("閉じる") { dismiss() } } }
        }
        .task {
            do { diff = try await library.api.diff(id, version: version) } catch { self.error = Library.say(error) }
        }
    }

    private func order(_ f: FileDiff) -> Int { ["changed", "added", "removed"].firstIndex(of: f.status) ?? 3 }

    @ViewBuilder
    private func file(_ f: FileDiff, _ d: DiffResponse) -> some View {
        HStack(alignment: .firstTextBaseline) {
            Text(label(f.status))
                .font(.caption.bold())
                .padding(.horizontal, 6).padding(.vertical, 2)
                .background(color(f.status).opacity(0.18), in: Capsule())
            Text(f.was.map { "\($0) → \(f.name)" } ?? f.name).font(.callout).lineLimit(2)
        }
        if f.status == "changed" && f.isText {
            if !f.comparable {
                Text("長すぎて、ここでは比べられません").font(.footnote).foregroundStyle(.secondary)
            } else if let r = lines[f.name] {
                switch r {
                case .success(let rows): rowsView(rows)
                case .failure(let e): Text(e.why).font(.footnote).foregroundStyle(.secondary)
                }
            } else {
                Button("行の差分") { compare(f, d) }.disabled(loading.contains(f.name))
            }
        }
    }

    private func rowsView(_ rows: [DiffRow]) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(rows.enumerated()), id: \.offset) { _, r in
                switch r {
                case .skipped(let n):
                    Text("⋯ \(n) 行").foregroundStyle(.secondary).padding(.vertical, 2)
                case .line(let l):
                    Text(String(l.op.rawValue) + " " + l.text)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(l.op == .new ? Color.green.opacity(0.15) : l.op == .gone ? Color.red.opacity(0.15) : .clear)
                }
            }
        }
        .font(.system(.caption, design: .monospaced))
        .textSelection(.enabled)
    }

    private func compare(_ f: FileDiff, _ d: DiffResponse) {
        guard let files = library.filesURL else { return }
        loading.insert(f.name)
        Task {
            defer { loading.remove(f.name) }
            do {
                async let x = library.api.text(fileURL(files, id, d.from, f.was ?? f.name))
                async let y = library.api.text(fileURL(files, id, d.to, f.name))
                let (old, new) = try await (x, y)
                let board = f.name.lowercased().hasSuffix(".canvas")
                let ops = await Task.detached { // a long file: off the main thread
                    board ? lineDiff(textLines(boardWritten(old)), textLines(boardWritten(new))) : lineDiff(textLines(old), textLines(new))
                }.value
                lines[f.name] = switch ops {
                case nil: .failure(LineError(why: String(localized: "長すぎて、ここでは比べられません")))
                case let ops? where ops.allSatisfy({ $0.op == .same }): .failure(LineError(why: String(localized: "行の違いはありません"))) // written another way
                case let ops?: .success(diffRows(ops))
                }
            } catch {
                lines[f.name] = .failure(LineError(why: String(localized: "読み込めませんでした")))
            }
        }
    }

    private func label(_ s: String) -> String {
        switch s {
        case "changed": String(localized: "変更")
        case "added": String(localized: "新規")
        case "removed": String(localized: "なくなった")
        default: s
        }
    }

    private func color(_ s: String) -> Color { s == "added" ? .green : s == "removed" ? .red : .orange }
}
