import Foundation

// A version against the one before it (GET /api/artifacts/{id}/diff, internal/store/diff.go): which files
// changed; the lines of a changed text file are compared here, as the page does (ui/js/04-diff.js).

struct FileDiff: Hashable, Sendable, Decodable, Identifiable {
    var id: String { name }
    let name: String
    var was: String?
    let status: String // changed, added, removed, same
    var size: Int64?
    var wasSize: Int64?

    enum CodingKeys: String, CodingKey {
        case name, was, status, size
        case wasSize = "was_size"
    }

    /// Text that can be compared line by line (the page's TEXTY)
    var isText: Bool {
        ["html", "htm", "css", "js", "mjs", "cjs", "jsx", "ts", "tsx", "md", "mdx", "markdown", "canvas", "txt", "json", "yml", "yaml", "toml",
         "py", "go", "rs", "swift", "sh", "srt", "vtt", "csv", "svg", "xml"].contains((name as NSString).pathExtension.lowercased())
    }

    /// Small enough to fetch and compare on a phone (1 MB)
    var comparable: Bool { status == "changed" && isText && max(size ?? 0, wasSize ?? 0) <= 1 << 20 }
}

struct DiffResponse: Sendable, Decodable {
    let from: Int
    let to: Int
    let files: [FileDiff]
}

/// A file's lines, as the page splits them (a last empty line kept)
func textLines(_ s: String) -> [String] { s.split(separator: "\n", omittingEmptySubsequences: false).map(String.init) }

/// A board written one way, as the others write it (keys in order), so the apps' ways of writing one don't show as changed lines
func boardWritten(_ s: String) -> String {
    (try? Board(Data(s.utf8)).data()).map { String(decoding: $0, as: UTF8.self) } ?? s
}

/// One line of a line diff: kept, gone or new
struct DiffLine: Hashable, Sendable {
    enum Op: Character, Sendable { case same = " ", gone = "-", new = "+" }
    let op: Op
    let text: String
}

/// The lines of y against x (the longest common lines kept; the old line first where both changed).
/// nil: too long to compare here.
func lineDiff(_ x: [String], _ y: [String]) -> [DiffLine]? {
    var p = 0, s = 0
    while p < x.count, p < y.count, x[p] == y[p] { p += 1 }
    while s < x.count - p, s < y.count - p, x[x.count - 1 - s] == y[y.count - 1 - s] { s += 1 }
    let a = Array(x[p..<(x.count - s)]), b = Array(y[p..<(y.count - s)]), n = a.count, m = b.count, w = m + 1
    if n * m > 4_000_000 { return nil }
    var L = [UInt16](repeating: 0, count: (n + 1) * w) // L[i*w+j]: the longest common lines of a[i...] and b[j...]
    if n > 0, m > 0 {
        for i in stride(from: n - 1, through: 0, by: -1) {
            for j in stride(from: m - 1, through: 0, by: -1) {
                L[i * w + j] = a[i] == b[j] ? L[(i + 1) * w + j + 1] + 1 : max(L[(i + 1) * w + j], L[i * w + j + 1])
            }
        }
    }
    var ops = x[0..<p].map { DiffLine(op: .same, text: $0) }
    var i = 0, j = 0
    while i < n || j < m {
        if i < n, j < m, a[i] == b[j] { ops.append(DiffLine(op: .same, text: a[i])); i += 1; j += 1 }
        else if i < n, j == m || L[(i + 1) * w + j] >= L[i * w + j + 1] { ops.append(DiffLine(op: .gone, text: a[i])); i += 1 }
        else { ops.append(DiffLine(op: .new, text: b[j])); j += 1 }
    }
    return ops + x[(x.count - s)...].map { DiffLine(op: .same, text: $0) }
}

/// What to show of a diff: the changes with three lines around each, the rest as a count of lines skipped
enum DiffRow: Hashable, Sendable {
    case line(DiffLine)
    case skipped(Int)
}

func diffRows(_ ops: [DiffLine]) -> [DiffRow] {
    var near = [Bool](repeating: false, count: ops.count)
    for (k, o) in ops.enumerated() where o.op != .same {
        for d in -3...3 where ops.indices.contains(k + d) { near[k + d] = true }
    }
    var rows: [DiffRow] = [], skip = 0
    for (k, o) in ops.enumerated() {
        if !near[k] { skip += 1; continue }
        if skip > 0 { rows.append(.skipped(skip)); skip = 0 }
        rows.append(.line(o))
    }
    if skip > 0 { rows.append(.skipped(skip)) }
    return rows
}
