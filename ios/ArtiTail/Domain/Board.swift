import CoreGraphics
import Foundation

/// A JSON value, kept whole: what the app doesn't know of a board (keys an agent or Obsidian added) goes back as
/// it came, its keys sorted
enum JSON: Sendable, Hashable, Codable {
    case null, bool(Bool), number(Double), string(String), array([JSON]), object([String: JSON])

    init(from decoder: any Decoder) throws {
        let c = try decoder.singleValueContainer()
        if c.decodeNil() { self = .null }
        else if let b = try? c.decode(Bool.self) { self = .bool(b) }
        else if let n = try? c.decode(Double.self) { self = .number(n) }
        else if let s = try? c.decode(String.self) { self = .string(s) }
        else if let a = try? c.decode([JSON].self) { self = .array(a) }
        else { self = .object(try c.decode([String: JSON].self)) }
    }

    func encode(to encoder: any Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .null: try c.encodeNil()
        case .bool(let b): try c.encode(b)
        case .number(let n): try c.encode(n)
        case .string(let s): try c.encode(s)
        case .array(let a): try c.encode(a)
        case .object(let o): try c.encode(o)
        }
    }

    var string: String? { if case .string(let s) = self { s } else { nil } }
    var number: Double? { if case .number(let n) = self { n } else { nil } }
}

/// What a draft of a board is: the board as edited, and the version (and file) it was read from
struct BoardDraft: Sendable, Equatable {
    let base: Int
    let name: String
    var board: Board
    /// Files made here (handwriting: .ink, or a PNG in a draft kept from before), by name, till saved with the board: those it shows go with it
    var files: [String: Data] = [:]
    /// The board it was made from (none in one kept before it was there): back to it, it is no draft
    var was: Board?
    /// Restored over a page: the latest then. Saved over it, the comments done up to it stay done; till then the banner
    /// says it is from its base, not that a newer version came
    var top: Int?
    /// Made from this older version (この版に戻す): saved, the files it shows of that version which the version saved
    /// over no longer has go with it (keep_files keeps the latest's, and the server drops handwriting a board stopped showing)
    var restored: Int?
}

/// Kept on the phone as the board's own JSON and its images (base64): a draft outlives the app being closed
extension BoardDraft: Codable {
    private enum Keys: String, CodingKey { case base, name, board, files, was, top, restored }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        self.init(base: try c.decode(Int.self, forKey: .base), name: try c.decode(String.self, forKey: .name),
                  board: try Board(c.decode(Data.self, forKey: .board)),
                  files: try c.decodeIfPresent([String: Data].self, forKey: .files) ?? [:],
                  was: try c.decodeIfPresent(Data.self, forKey: .was).map(Board.init), top: try c.decodeIfPresent(Int.self, forKey: .top),
                  restored: try c.decodeIfPresent(Int.self, forKey: .restored))
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: Keys.self)
        try c.encode(base, forKey: .base)
        try c.encode(name, forKey: .name)
        try c.encode(board.data(), forKey: .board)
        try c.encode(shown, forKey: .files) // the others are for an undo, gone with the app: each edit of handwriting leaves one
        try c.encodeIfPresent(was?.data(), forKey: .was)
        try c.encodeIfPresent(top, forKey: .top)
        try c.encodeIfPresent(restored, forKey: .restored)
    }
}

extension BoardDraft {
    /// The files its board shows: what is sent with it. The others are there for an undo
    var shown: [String: Data] { files.filter { board.shows($0.key) } }

    /// The draft a change to board b makes: on from (the draft; for a redo with none left, all undone, the draft it
    /// undid: on the version that was made from, not on a newer one come since, whose save would put the old board
    /// over it unasked), else on the version d was made from (under a finger,
    /// maybe not the one shown now), from the board before
    init(_ d: BoardDraft, files: [String: Data], on from: BoardDraft?, before: Board?) {
        self.init(base: from?.base ?? d.base, name: d.name, board: d.board, files: files, was: from == nil ? before : from?.was, top: from?.top, restored: from?.restored)
    }

    /// The board a move or a resize under the finger began on, once c was saved: it goes on from the version saved, if
    /// made from what was sent; else on its own version still (not a newer one come meanwhile, which it hasn't seen)
    func after(_ c: (version: Int, sent: BoardDraft)) -> BoardDraft {
        base == c.sent.base ? BoardDraft(base: c.version, name: name, board: board, files: files, was: was, top: nil, restored: restored) : self
    }
}

/// A draft sent as a new version, no answer heard yet: it may be one by now. Sent again as it was (its pictures, and
/// those read for it, with it) under the same key, the server makes it once and says which version it is
struct SentBoard: Sendable, Equatable, Codable {
    let draft: BoardDraft
    let over: Int? // the version it was saved over, as reviewed
    let key: String? // nil: sent by the app before keys (Library.legacy)
}

/// A review belongs to one exact draft revision, even if a later draft has identical contents.
struct BoardConflictRequest: Identifiable, Sendable {
    let id = UUID()
    let artifact: String
    let draft: BoardDraft
    let revision: Int
}

enum BoardReviewError: LocalizedError {
    case unavailable, stale
    var errorDescription: String? {
        switch self {
        case .unavailable: String(localized: "比較に必要な版を読めません。元の版が削除されたか、ボードとして比較できません。下書きは残っています。")
        case .stale: String(localized: "下書きが変わりました。閉じて、保存からもう一度確認してください。")
        }
    }
}

struct BoardConflictReview: Sendable {
    let request: BoardConflictRequest
    let latestVersion: Int
    let latest: BoardChanges? // nil: nothing to compare (the base deleted or no board, no board newer than the base under a page); still to save over
    let draft: BoardChanges?
    /// What the draft shows of its base, sent with it (keep_files keeps the latest's files alone): those the latest has
    /// too only over a page (its files aren't the board's)
    var carry: [String: URL] = [:]
    /// The board compared as the latest: the latest, or the newest board under a page
    var board: Int?
    /// The latest isn't a board (a page an agent put over it); with nothing compared, the reason (not a base missing)
    var page = false
    var shared: Set<String> { Set(latest?.items.map(\.id) ?? []).intersection(draft?.items.map(\.id) ?? []) }
}

/// Compare raw fields, without normalizing away extension data or interpreting content as markup.
struct BoardChanges: Sendable {
    enum Category: CaseIterable, Sendable {
        case content, geometry, connections, other
        var label: String {
            switch self {
            case .content: String(localized: "文字・内容")
            case .geometry: String(localized: "移動・サイズ")
            case .connections: String(localized: "つながり")
            case .other: String(localized: "見た目・その他")
            }
        }
        static func of(_ field: String) -> Self {
            switch field {
            case "text", "label", "file", "url", "subpath", "type": .content
            case "x", "y", "width", "height": .geometry
            case "fromNode", "toNode", "fromSide", "toSide": .connections
            default: .other
            }
        }
    }
    struct Field: Identifiable, Sendable {
        let id: String
        let before: JSON?
        let after: JSON?
        var category: Category { .of(id) }
        static func text(_ value: JSON?) -> String {
            guard let value else { return String(localized: "（なし）") }
            if case .string(let s) = value { return s.isEmpty ? String(localized: "（空の文字列）") : s }
            let encoder = JSONEncoder()
            encoder.outputFormatting = [.sortedKeys, .prettyPrinted, .withoutEscapingSlashes]
            return (try? encoder.encode(value)).map { String(decoding: $0, as: UTF8.self) } ?? "?"
        }
    }
    struct Item: Identifiable, Sendable {
        enum Kind: Sendable { case node, edge, board }
        enum Change: Sendable { case added, deleted, changed }
        let kind: Kind
        let key: String
        let change: Change
        let fields: [Field]
        var title: String? = nil // the node's words or the line's label, to know it by (the ID stays beside it)
        var id: String { "\(kind)/\(key)" }
        var label: String {
            switch kind {
            case .node: String(localized: "ノード")
            case .edge: String(localized: "線")
            case .board: String(localized: "ボード")
            }
        }
        var action: String {
            switch change {
            case .added: String(localized: "新規")
            case .deleted: String(localized: "削除された")
            case .changed: String(localized: "変更")
            }
        }
    }
    let items: [Item]

    init(base: Board, changed: Board) throws {
        func fields(_ a: [String: JSON], _ b: [String: JSON]) -> [Field] {
            Set(a.keys).union(b.keys).sorted().compactMap { key in
                a[key] == b[key] ? nil : Field(id: key, before: a[key], after: b[key])
            }
        }
        func index(_ values: [[String: JSON]]) throws -> [String: [String: JSON]] {
            var result: [String: [String: JSON]] = [:]
            for value in values {
                guard let id = value["id"]?.string, !id.isEmpty, result[id] == nil else { throw BoardReviewError.unavailable }
                result[id] = value
            }
            return result
        }
        func compare(_ before: [[String: JSON]], _ after: [[String: JSON]], kind: Item.Kind) throws -> [Item] {
            let a = try index(before), b = try index(after)
            return Set(a.keys).union(b.keys).sorted().compactMap { id in
                guard a[id] != b[id] else { return nil }
                let raw = b[id] ?? a[id] ?? [:]
                let title = ["text", "label", "url", "file"].lazy.compactMap { raw[$0]?.string }.first { !$0.isEmpty }
                return Item(kind: kind, key: id, change: a[id] == nil ? .added : b[id] == nil ? .deleted : .changed,
                            fields: fields(a[id] ?? [:], b[id] ?? [:]), title: title.map { String($0.prefix(120)) })
            }
        }
        var result = try compare(base.nodes.map(\.raw), changed.nodes.map(\.raw), kind: .node)
        result += try compare(base.edges.map(\.raw), changed.edges.map(\.raw), kind: .edge)
        let other = fields(base.rest, changed.rest)
        if !other.isEmpty { result.append(Item(kind: .board, key: "fields", change: .changed, fields: other)) }
        // Ordering can affect layering; do not silently omit a change consisting only of reordering. Only the relative
        // order of those on both sides: an addition or deletion already has its own item (and isn't a reorder).
        func kept(_ x: [String], _ y: [String]) -> [String] { let other = Set(y); return x.filter(other.contains) }
        for (key, all, now) in [("nodes", base.nodes.map(\.id), changed.nodes.map(\.id)), ("edges", base.edges.map(\.id), changed.edges.map(\.id))] {
            let a = kept(all, now), b = kept(now, all)
            guard a != b else { continue }
            result.append(Item(kind: .board, key: key, change: .changed,
                               fields: [Field(id: "order", before: .array(a.map(JSON.string)), after: .array(b.map(JSON.string)))]))
        }
        items = result
    }

    /// Board's normal reader is forgiving. Review must not silently turn malformed data into an empty board.
    static func read(_ data: Data) throws -> Board {
        guard case .object(let raw) = try JSONDecoder().decode(JSON.self, from: data) else { throw BoardReviewError.unavailable }
        // Missing or null: none, as the server and the page read it. Anything else not a list is refused.
        func list(_ key: String) throws -> [JSON] {
            switch raw[key] {
            case nil, .null?: return []
            case .array(let values)?: return values
            default: throw BoardReviewError.unavailable
            }
        }
        let nodes = try list("nodes"), edges = try list("edges")
        guard (nodes + edges).allSatisfy({ if case .object = $0 { true } else { false } }) else { throw BoardReviewError.unavailable }
        return try Board(data)
    }
}

/// A board (.canvas, JSON Canvas 1.0, as internal/store/board.go reads it): nodes back to front, edges between
/// them. Each keeps its own JSON; only what is edited changes, always as the server accepts it (whole pixels, a
/// size, the plane's bounds, a preset color).
struct Board: Sendable, Equatable {
    var nodes: [Node]
    var edges: [Edge]
    var rest: [String: JSON] // the file's other keys

    static let presets = ["1", "2", "3", "4", "5", "6"] // red, orange, yellow, green, cyan, purple
    /// Where the owner's handwriting goes in a version (the skill tells agents to look at it)
    static let handwriting = "handwriting/"
    static let minSize = CGSize(width: 60, height: 40)
    private static let plane = 1_000_000.0

    struct Node: Identifiable, Sendable, Equatable {
        var raw: [String: JSON]
        var id: String { raw["id"]?.string ?? "" }
        var type: String { raw["type"]?.string ?? "" }
        var text: String { raw["text"]?.string ?? "" }
        var color: String? { raw["color"]?.string }
        var file: String? { raw["file"]?.string }
        var url: String? { raw["url"]?.string }
        var label: String? { raw["label"]?.string }
        /// A file node's name given it (名前), trimmed; nil for none (its file's)
        var given: String? { label.map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.flatMap { $0.isEmpty ? nil : $0 } }
        var frame: CGRect {
            CGRect(x: raw["x"]?.number ?? 0, y: raw["y"]?.number ?? 0, width: raw["width"]?.number ?? 0, height: raw["height"]?.number ?? 0)
        }
        /// What it says, for a list or VoiceOver (handwriting: that it is, not its file's name)
        var words: String {
            if type == "file", file?.hasPrefix(Board.handwriting) == true { return String(localized: "手書き") }
            if type == "file" { return given ?? (((file ?? "") as NSString).lastPathComponent as NSString).deletingPathExtension } // as its card says it
            let s = [text, label ?? "", url ?? "", file ?? ""].first { !$0.isEmpty } ?? ""
            return s.trimmingCharacters(in: .whitespacesAndNewlines)
        }

        /// Its kind, as the tools name it
        var kind: String {
            switch type {
            case "group": String(localized: "グループ")
            case "file": String(localized: "ファイル")
            case "link": String(localized: "リンク")
            default: String(localized: "メモ")
            }
        }

        /// Whole pixels on the plane, at least least across (a moved node keeps its size: one pixel is all the
        /// server needs)
        fileprivate mutating func put(_ r: CGRect, least: CGSize = CGSize(width: 1, height: 1)) {
            func whole(_ v: CGFloat, _ low: CGFloat = -Board.plane) -> JSON { .number(min(max(v.rounded(), low), Board.plane)) }
            raw["x"] = whole(r.minX)
            raw["y"] = whole(r.minY)
            raw["width"] = whole(r.width, least.width)
            raw["height"] = whole(r.height, least.height)
        }
    }

    struct Edge: Identifiable, Sendable, Equatable {
        var raw: [String: JSON]
        var id: String { raw["id"]?.string ?? "" }
        var from: String { raw["fromNode"]?.string ?? "" }
        var to: String { raw["toNode"]?.string ?? "" }
        var fromSide: String? { raw["fromSide"]?.string }
        var toSide: String? { raw["toSide"]?.string }
        var fromArrow: Bool { raw["fromEnd"]?.string == "arrow" }
        var toArrow: Bool { raw["toEnd"]?.string != "none" }
        var color: String? { raw["color"]?.string }
        var label: String? { raw["label"]?.string }
    }

    init(nodes: [Node] = [], edges: [Edge] = [], rest: [String: JSON] = [:]) {
        self.nodes = nodes
        self.edges = edges
        self.rest = rest
    }

    init(_ data: Data) throws {
        guard case .object(var o) = try JSONDecoder().decode(JSON.self, from: data) else { throw CocoaError(.fileReadCorruptFile) }
        func list(_ k: String) -> [[String: JSON]] {
            guard case .array(let a)? = o.removeValue(forKey: k) else { return [] }
            return a.compactMap { if case .object(let x) = $0 { x } else { nil } }
        }
        nodes = list("nodes").map { Node(raw: $0) }
        edges = list("edges").map { Edge(raw: $0) }
        rest = o
    }

    func data() throws -> Data {
        var o = rest
        o["nodes"] = .array(nodes.map { .object($0.raw) })
        o["edges"] = .array(edges.map { .object($0.raw) })
        let e = JSONEncoder()
        e.outputFormatting = [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes]
        return try e.encode(JSON.object(o))
    }

    /// Where its nodes are (none: an empty square at the origin)
    var bounds: CGRect {
        nodes.map(\.frame).reduce(nil) { $0?.union($1) ?? $1 } ?? CGRect(x: 0, y: 0, width: 400, height: 300)
    }

    // MARK: editing

    /// Moves nodes by d, each once. A group takes the nodes inside it along, as on the Mac.
    mutating func move(_ ids: Set<String>, by d: CGSize) {
        let groups = nodes.filter { $0.type == "group" && ids.contains($0.id) }.map(\.frame)
        for k in nodes.indices where ids.contains(nodes[k].id) || groups.contains(where: { $0.contains(nodes[k].frame) }) {
            nodes[k].put(nodes[k].frame.offsetBy(dx: d.width, dy: d.height))
        }
    }

    mutating func move(_ id: String, by d: CGSize) { move([id], by: d) }

    /// The nodes a rectangle goes around: a note it touches, a group wholly in it (not the one it is drawn in)
    func around(_ r: CGRect) -> [String] {
        nodes.filter { $0.type == "group" ? r.contains($0.frame) : r.intersects($0.frame) }.map(\.id)
    }

    /// The nodes whose words have q in them (a link's address, a file's path), in the file's order; case and width
    /// aside, as the page's search
    func find(_ q: String) -> [String] {
        func fold(_ s: String) -> String { s.precomposedStringWithCompatibilityMapping.lowercased() }
        let q = fold(q.trimmingCharacters(in: .whitespacesAndNewlines))
        guard !q.isEmpty else { return [] }
        return nodes.filter { n in fold(n.type == "link" ? n.url ?? "" : n.type == "file" ? [n.label ?? "", n.file ?? ""].joined(separator: " ") : n.words).contains(q) }.map(\.id)
    }

    /// What a comment's node or edge is: its kind and first words (nil: not on this board)
    func name(_ spot: CommentSpot) -> String? {
        func short(_ s: String) -> String {
            let first = s.split(separator: "\n").first.map(String.init)?.trimmingCharacters(in: .whitespaces) ?? ""
            return first.count > 24 ? first.prefix(24) + "…" : first
        }
        switch spot {
        case .node(let id):
            guard let n = nodes.first(where: { $0.id == id }) else { return nil }
            let w = short(n.words)
            return w.isEmpty ? n.kind : String(localized: "\(n.kind)「\(w)」")
        case .edge(let id):
            guard let e = edges.first(where: { $0.id == id }) else { return nil }
            let w = short(e.label ?? "")
            return w.isEmpty ? String(localized: "線") : String(localized: "線「\(w)」")
        }
    }

    /// The nodes to bring into sight for a comment's node or edge (an edge's two ends)
    func frame(_ spot: CommentSpot) -> CGRect? {
        let ids: [String] = switch spot {
        case .node(let id): [id]
        case .edge(let id): edges.first { $0.id == id }.map { [$0.from, $0.to] } ?? []
        }
        let fs = nodes.filter { ids.contains($0.id) }.map(\.frame)
        return fs.first.map { fs.dropFirst().reduce($0) { $0.union($1) } }
    }

    mutating func resize(_ id: String, to size: CGSize) {
        guard let i = nodes.firstIndex(where: { $0.id == id }) else { return }
        nodes[i].put(CGRect(origin: nodes[i].frame.origin, size: size), least: Board.minSize)
    }

    mutating func setText(_ id: String, _ text: String) {
        guard let i = nodes.firstIndex(where: { $0.id == id }) else { return }
        switch nodes[i].type {
        case "group": nodes[i].raw["label"] = .string(text)
        case "file": // the name on its card; none: its file's
            let one = text.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }.joined(separator: " ")
            nodes[i].raw["label"] = one.isEmpty ? nil : .string(one) // one line
        default: nodes[i].raw["text"] = .string(text)
        }
    }

    /// One of presets, or nil for none
    mutating func setColor(_ id: String, _ color: String?) {
        guard let i = nodes.firstIndex(where: { $0.id == id }) else { return }
        nodes[i].raw["color"] = color.flatMap { Board.presets.contains($0) ? .string($0) : nil }
    }

    /// A new note, its middle at center, on top of the others; its id
    @discardableResult
    mutating func addNote(at center: CGPoint, text: String = "") -> String {
        let id = Board.newID(), size = CGSize(width: 260, height: 120)
        var n = Node(raw: ["id": .string(id), "type": .string("text"), "text": .string(text)])
        n.put(CGRect(origin: CGPoint(x: center.x - size.width / 2, y: center.y - size.height / 2), size: size))
        nodes.append(n)
        return id
    }

    /// A node showing a file of the version (path from its top), its middle at center, on top; its id
    @discardableResult
    mutating func addFile(_ file: String, size: CGSize, at center: CGPoint) -> String {
        let id = Board.newID()
        var n = Node(raw: ["id": .string(id), "type": .string("file"), "file": .string(file)])
        n.put(CGRect(origin: CGPoint(x: center.x - size.width / 2, y: center.y - size.height / 2), size: size), least: Board.minSize)
        nodes.append(n)
        return id
    }

    /// Handwriting (a .ink file) shown at r, whole pixels, one at least (not a note's least: short strokes aren't
    /// stretched): on node id, its id kept, or a new node on top; its id
    @discardableResult
    mutating func putInk(_ file: String, _ r: CGRect, node id: String? = nil) -> String {
        if let id, let i = nodes.firstIndex(where: { $0.id == id }) {
            nodes[i].raw["file"] = .string(file)
            nodes[i].put(r)
            return id
        }
        var n = Node(raw: ["id": .string(Board.newID()), "type": .string("file"), "file": .string(file)])
        n.put(r)
        nodes.append(n)
        return n.id
    }

    /// Whether a node shows the file (a group: as its background)
    func shows(_ file: String) -> Bool { nodes.contains { $0.file == file || $0.raw["background"]?.string == file } }

    /// A node and the edges to and from it
    mutating func delete(_ id: String) {
        nodes.removeAll { $0.id == id }
        edges.removeAll { $0.from == id || $0.to == id }
    }

    /// An arrow from a to b (none if they are one, or already joined that way), from and to the sides given (none:
    /// the ones facing each other, as drawn)
    mutating func connect(_ a: String, _ b: String, fromSide: String? = nil, toSide: String? = nil) {
        guard a != b, !edges.contains(where: { $0.from == a && $0.to == b }),
              nodes.contains(where: { $0.id == a }), nodes.contains(where: { $0.id == b }) else { return }
        var e = Edge(raw: ["id": .string(Board.newID()), "fromNode": .string(a), "toNode": .string(b)])
        e.raw["fromSide"] = fromSide.map(JSON.string)
        e.raw["toSide"] = toSide.map(JSON.string)
        edges.append(e)
    }

    /// What a line drawn from a node joins when let go at p: a note there before a group under it, and not a group
    /// that has the node in it (that is room in its own group, for a new note)
    func joinable(from: String, at p: CGPoint) -> Node? {
        let source = nodes.first { $0.id == from }?.frame ?? .null
        let under = nodes.filter { $0.id != from && $0.frame.contains(p) }
        return under.last { $0.type != "group" } ?? under.last { !$0.frame.contains(source) }
    }

    /// The next note from a node (as Tab on the page): to its right, joined from its right side, below the ones
    /// already joined there; its id
    mutating func addNext(_ from: String) -> String? {
        guard let f = nodes.first(where: { $0.id == from })?.frame else { return nil }
        let after = edges.filter { $0.from == from }.compactMap { e in nodes.first { $0.id == e.to } }.map(\.frame).filter { $0.minX >= f.maxX }
        let id = addNote(at: CGPoint(x: f.maxX + 80 + 130, y: after.map(\.maxY).max().map { $0 + 40 + 60 } ?? f.midY))
        connect(from, id, fromSide: "right", toSide: "left")
        return id
    }

    /// The middle of a side of a node's frame (top, right, bottom, left)
    static func side(_ r: CGRect, _ s: String) -> CGPoint {
        switch s {
        case "top": CGPoint(x: r.midX, y: r.minY)
        case "bottom": CGPoint(x: r.midX, y: r.maxY)
        case "left": CGPoint(x: r.minX, y: r.midY)
        default: CGPoint(x: r.maxX, y: r.midY)
        }
    }
    static let opposite = ["top": "bottom", "bottom": "top", "left": "right", "right": "left"]

    mutating func disconnect(_ edge: String) { edges.removeAll { $0.id == edge } }

    enum EdgeEnd: String, CaseIterable { case from, to }

    /// Move just one endpoint. Keep the edge's identity, label, arrows and unknown fields.
    mutating func reconnect(_ edge: String, end: EdgeEnd, node: String, side: String) {
        guard let i = edges.firstIndex(where: { $0.id == edge }), Board.opposite[side] != nil,
              nodes.contains(where: { $0.id == node }) else { return }
        let e = edges[i], from = end == .from ? node : e.from, to = end == .to ? node : e.to
        guard from != to, nodes.contains(where: { $0.id == from }), nodes.contains(where: { $0.id == to }),
              (from == e.from && to == e.to) || !edges.contains(where: { $0.id != edge && $0.from == from && $0.to == to }) else { return }
        edges[i].raw[end.rawValue + "Node"] = .string(node)
        edges[i].raw[end.rawValue + "Side"] = .string(side)
    }

    /// Topmost note first, then groups; a little outside the frame is still a finger-sized target.
    func reconnectTarget(_ edge: String, end: EdgeEnd, at p: CGPoint, margin: CGFloat) -> (node: String, side: String)? {
        guard let e = edges.first(where: { $0.id == edge }) else { return nil }
        let ordered = nodes.filter { $0.type == "group" } + nodes.filter { $0.type != "group" }
        let n = ordered.last { $0.frame.contains(p) } ?? ordered.last { $0.frame.insetBy(dx: -margin, dy: -margin).contains(p) }
        guard let n else { return nil }
        let r = n.frame
        let sides: [(String, CGFloat)] = [("top", abs(p.y - r.minY)), ("right", abs(p.x - r.maxX)), ("bottom", abs(p.y - r.maxY)), ("left", abs(p.x - r.minX))]
        let side = sides.min { $0.1 < $1.1 }!.0
        var probe = self
        probe.reconnect(edge, end: end, node: n.id, side: side)
        guard let changed = probe.edges.first(where: { $0.id == edge }),
              (end == .from ? changed.from : changed.to) == n.id,
              n.id != (end == .from ? e.to : e.from) else { return nil }
        return (n.id, side)
    }

    /// An edge's arrows: at the node it goes from, at the one it goes to (the default: there, and not at the other)
    mutating func setEnds(_ edge: String, from: Bool, to: Bool) {
        guard let i = edges.firstIndex(where: { $0.id == edge }) else { return }
        edges[i].raw["fromEnd"] = from ? .string("arrow") : nil
        edges[i].raw["toEnd"] = to ? nil : .string("none")
    }

    /// An edge the other way round: the nodes at its ends swapped (its arrow then at the other one)
    mutating func reverse(_ edge: String) {
        guard let i = edges.firstIndex(where: { $0.id == edge }) else { return }
        let r = edges[i].raw
        (edges[i].raw["fromNode"], edges[i].raw["toNode"]) = (r["toNode"], r["fromNode"])
        (edges[i].raw["fromSide"], edges[i].raw["toSide"]) = (r["toSide"], r["fromSide"])
    }

    /// An edge's color: one of presets, or nil for none
    mutating func setEdgeColor(_ edge: String, _ color: String?) {
        guard let i = edges.firstIndex(where: { $0.id == edge }) else { return }
        edges[i].raw["color"] = color.flatMap { Board.presets.contains($0) ? .string($0) : nil }
    }

    /// The nodes again, a little lower right, with the edges between them, on top; the copies' ids
    mutating func duplicate(_ ids: Set<String>) -> [String] {
        var copy: [String: String] = [:]
        for n in nodes where ids.contains(n.id) && copy[n.id] == nil {
            var c = n
            copy[n.id] = Board.newID()
            c.raw["id"] = .string(copy[n.id]!)
            c.put(n.frame.offsetBy(dx: 30, dy: 30))
            nodes.append(c)
        }
        for e in edges {
            guard let a = copy[e.from], let b = copy[e.to] else { continue }
            var c = e
            c.raw["id"] = .string(Board.newID())
            (c.raw["fromNode"], c.raw["toNode"]) = (.string(a), .string(b))
            edges.append(c)
        }
        return nodes.compactMap { n in copy.values.contains(n.id) ? n.id : nil }
    }

    /// A group around the nodes (20 out from them: a node that close is taken in too); its id. Before the first group
    /// of them (under it), else last: over a group it is in (notes are over all groups anyway)
    mutating func group(_ ids: Set<String>) -> String? {
        let r = nodes.filter { ids.contains($0.id) }.reduce(CGRect.null) { $0.union($1.frame) }
        guard !r.isNull else { return nil }
        let id = Board.newID()
        var g = Node(raw: ["id": .string(id), "type": .string("group")])
        g.put(r.insetBy(dx: -20, dy: -20))
        nodes.insert(g, at: nodes.firstIndex { $0.type == "group" && ids.contains($0.id) } ?? nodes.endIndex)
        return id
    }

    /// The nodes lined up (left, center, right, top, middle, bottom) or spread evenly (h, v) within what they cover,
    /// a group with what is in it; one in a group of them goes with it
    mutating func align(_ ids: Set<String>, _ how: String) {
        let sel = nodes.filter { ids.contains($0.id) }
        let top = sel.filter { n in !sel.contains { $0.id != n.id && $0.type == "group" && $0.frame.contains(n.frame) } }
        guard top.count > 1 else { return }
        let all = top.reduce(CGRect.null) { $0.union($1.frame) }
        var d: [String: CGSize] = [:]
        if how == "h" || how == "v" {
            let h = how == "h", len = { (f: CGRect) in h ? f.width : f.height }, low = { (f: CGRect) in h ? f.minX : f.minY }
            let s = top.sorted { low($0.frame) < low($1.frame) }
            let gap = (len(all) - s.reduce(0) { $0 + len($1.frame) }) / CGFloat(s.count - 1)
            var at = low(all)
            for n in s {
                let v = (at - low(n.frame)).rounded()
                d[n.id] = h ? CGSize(width: v, height: 0) : CGSize(width: 0, height: v)
                at += len(n.frame) + gap
            }
        } else {
            for n in top {
                let f = n.frame
                d[n.id] = switch how {
                case "left": CGSize(width: all.minX - f.minX, height: 0)
                case "center": CGSize(width: (all.midX - f.midX).rounded(), height: 0)
                case "right": CGSize(width: all.maxX - f.maxX, height: 0)
                case "top": CGSize(width: 0, height: all.minY - f.minY)
                case "middle": CGSize(width: 0, height: (all.midY - f.midY).rounded())
                default: CGSize(width: 0, height: all.maxY - f.maxY)
                }
            }
        }
        var moves: [Int: CGSize] = [:] // planned on the frames as they were
        for o in top {
            guard let dd = d[o.id] else { continue }
            for k in nodes.indices where nodes[k].id == o.id || o.type == "group" && o.frame.contains(nodes[k].frame) { moves[k] = dd }
        }
        for (k, dd) in moves { nodes[k].put(nodes[k].frame.offsetBy(dx: dd.width, dy: dd.height)) }
    }

    /// An edge's words (none: no words)
    mutating func setLabel(_ edge: String, _ text: String) {
        guard let i = edges.firstIndex(where: { $0.id == edge }) else { return }
        edges[i].raw["label"] = text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? nil : .string(text)
    }

    /// The edge whose line passes nearest p, within d (in the board's units); nil past it
    func edge(at p: CGPoint, within d: CGFloat) -> String? {
        var at: [String: CGRect] = [:]
        for n in nodes where at[n.id] == nil { at[n.id] = n.frame }
        var best: (id: String, d: CGFloat)?
        for e in edges where !e.id.isEmpty {
            guard let f = at[e.from], let t = at[e.to] else { continue }
            let c = Board.curve(f, e.fromSide, t, e.toSide)
            var a = c.p0
            for i in 1...32 { // the curve as 32 straight pieces
                let s = CGFloat(i) / 32, u = 1 - s
                let b = CGPoint(x: u * u * u * c.p0.x + 3 * u * u * s * c.c1.x + 3 * u * s * s * c.c2.x + s * s * s * c.p3.x,
                                y: u * u * u * c.p0.y + 3 * u * u * s * c.c1.y + 3 * u * s * s * c.c2.y + s * s * s * c.p3.y)
                let v = CGVector(dx: b.x - a.x, dy: b.y - a.y), l = v.dx * v.dx + v.dy * v.dy
                let k = l == 0 ? 0 : min(1, max(0, ((p.x - a.x) * v.dx + (p.y - a.y) * v.dy) / l))
                let near = hypot(p.x - a.x - k * v.dx, p.y - a.y - k * v.dy)
                if near <= d, near < best?.d ?? .infinity { best = (e.id, near) }
                a = b
            }
        }
        return best?.id
    }

    static func newID() -> String { String((0..<16).map { _ in "0123456789abcdef".randomElement()! }) }

    // MARK: drawing (as the server's page, internal/server/board.go)

    /// An edge's curve: from the middle of one side to another's, leaving and arriving square to them; sides not
    /// given are those that face each other
    static func curve(_ a: CGRect, _ fromSide: String?, _ b: CGRect, _ toSide: String?) -> (p0: CGPoint, c1: CGPoint, c2: CGPoint, p3: CGPoint) {
        var fs = fromSide, ts = toSide
        if fs == nil || ts == nil {
            let dx = b.midX - a.midX, dy = b.midY - a.midY
            let (s, e) = abs(dx) > abs(dy) ? (dx < 0 ? ("left", "right") : ("right", "left")) : (dy < 0 ? ("top", "bottom") : ("bottom", "top"))
            fs = fs ?? s
            ts = ts ?? e
        }
        func side(_ r: CGRect, _ s: String?) -> (CGPoint, CGVector) {
            switch s {
            case "top": (CGPoint(x: r.midX, y: r.minY), CGVector(dx: 0, dy: -1))
            case "bottom": (CGPoint(x: r.midX, y: r.maxY), CGVector(dx: 0, dy: 1))
            case "left": (CGPoint(x: r.minX, y: r.midY), CGVector(dx: -1, dy: 0))
            default: (CGPoint(x: r.maxX, y: r.midY), CGVector(dx: 1, dy: 0))
            }
        }
        let (p, n) = side(a, fs), (q, m) = side(b, ts)
        let k = max(40, hypot(q.x - p.x, q.y - p.y) / 3)
        return (p, CGPoint(x: p.x + n.dx * k, y: p.y + n.dy * k), CGPoint(x: q.x + m.dx * k, y: q.y + m.dy * k), q)
    }

    /// A preset's color, or the hex itself; nil for none or one that isn't a color
    static func hex(_ color: String?) -> String? {
        guard let c = color else { return nil }
        let presets = ["1": "#e5484d", "2": "#f76b15", "3": "#e2a336", "4": "#30a46c", "5": "#0ea5b7", "6": "#8b5cf6"]
        if let p = presets[c] { return p }
        return c.wholeMatch(of: /#[0-9a-fA-F]{6}/) != nil ? c : nil
    }
}
