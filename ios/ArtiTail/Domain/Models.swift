import Foundation

// What the server sends (internal/server/api.go, internal/store): values only, decoded at the edge.

/// A row of the list (GET /api/artifacts): enough to find it; versions and comments come with the artifact.
struct Row: Identifiable, Hashable, Sendable, Codable {
    let id: String
    let title: String
    var description: String?
    var tags: [String]?
    var project: String?
    var device: String?
    var bot: Bool?
    let entry: String
    let version: Int
    let updated: Date
    var image: String?
    var openComments: Int?
    var related: [String]?
    /// The owner has finished with it: off the list until a new version (the done filter and a search show it)
    var done: Bool?
    /// The owner keeps it to come back to: a new version stays there
    var kept: Bool?
    /// The owner hasn't seen the latest version (the server tells the owner only)
    var unread: Bool?
}

/// What a link opens: an artifact, a version of it (nil: the latest) and a file of that (nil: its entry)
struct Place: Hashable, Sendable {
    let id: String
    var version: Int?
    var file: String?

    /// id[~key], v<n> or latest, the file's path. nil: no artifact's id
    init?(_ parts: [String]) {
        guard let id = parts.first?.split(separator: "~").first.map(String.init), Row.isID(id) else { return nil }
        self.id = id
        version = parts.dropFirst().first.flatMap { $0.hasPrefix("v") ? Int($0.dropFirst()) : nil }
        file = parts.count > 2 ? parts.dropFirst(2).joined(separator: "/") : nil
    }
}

extension Shelf {
    init(done: Bool?, kept: Bool?) { self = done == true ? .done : kept == true ? .kept : .inbox }
}

extension Row {
    var shelf: Shelf { Shelf(done: done, kept: kept) }

    /// An artifact id as the server makes them (12 hex digits). One from outside (a link, a notification) is checked
    /// before it goes into a request's path: "../export" would ask for another route.
    static func isID(_ s: String) -> Bool { s.wholeMatch(of: /[0-9a-fA-F]{12}/) != nil }

    /// The artifact a link opens: artitail://open?id=<id> (a widget), or the page's https://…/#<id>[/v<n>] (a universal link)
    static func linked(_ url: URL) -> Place? {
        Place(url.scheme == "artitail"
            ? URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems?.first(where: { $0.name == "id" })?.value.map { [$0] } ?? []
            : (url.fragment ?? "").split(separator: "/").prefix(2).map(String.init))
    }

    /// Where a link in the page of an artifact (id) leads: a file's address on the files host, /<id>[~<key>]/v<n>/…, or
    /// the page's https://…/#<id>[/v<n>]. nil: not a link to an artifact, or to a file of its own (the page goes there)
    static func led(_ u: URL, from id: String, files: URL?, app: URL?) -> Place? {
        if sameOrigin(files, u.scheme, u.host(), u.port) { return Place(u.pathComponents.filter { $0 != "/" }).flatMap { $0.id == id ? nil : $0 } }
        guard sameOrigin(app, u.scheme, u.host(), u.port), u.path().count <= 1 else { return nil }
        return linked(u).flatMap { $0.id == id && $0.version == nil ? nil : $0 }
    }
}

/// A page of the list (GET /api/artifacts?limit=…). An older server sends every row and none of the rest.
struct ListResponse: Sendable, Decodable {
    let filesURL: URL
    let artifacts: [Row]
    let version: String?
    let colors: [String: String]?
    /// The cursor for the page after; nil: the last
    var next: String?
    var facets: Facets?
    /// The words a text search found in the files, by row
    var hits: [String: Hit]?
    /// Not all the files' text was searched
    var partial: Bool?

    enum CodingKeys: String, CodingKey {
        case artifacts, version, colors, next, facets, hits, partial
        case filesURL = "filesUrl" // files_url, as the decoder makes it
    }
}

struct VersionInfo: Identifiable, Hashable, Sendable, Codable {
    var id: Int { version }
    let version: Int
    let entry: String
    let files: [String]
    let created: Date
    var createdBy: String?
    var bot: Bool?
    var changeNote: String?
}

struct Comment: Identifiable, Hashable, Sendable, Codable {
    let id: String
    let version: Int
    var at: Double?
    var node: String? // a board's node or edge it is about
    var edge: String?
    let text: String // "" for pictures alone
    let by: String
    let created: Date
    var doneIn: Int?
    var byHand: Bool? // the owner marked it done, not a version that addressed it
    var images: Int? // its pictures: how many

    var isOpen: Bool { (doneIn ?? 0) == 0 }
    var spot: CommentSpot? { node.map { .node($0) } ?? edge.map { .edge($0) } }
}

/// A board's node or edge a comment is about (by its id in that version's .canvas)
enum CommentSpot: Hashable, Sendable, Codable {
    case node(String), edge(String)
}

/// One artifact with its history (GET /api/artifacts/{id} → .artifact).
struct Artifact: Identifiable, Hashable, Sendable, Codable {
    let id: String
    var title: String
    var description: String?
    var tags: [String]?
    var project: String?
    let entry: String
    let version: Int
    let versions: [VersionInfo]
    var comments: [Comment]?
    var related: [String]?
    var done: Bool?
    var kept: Bool?

    var shelf: Shelf { Shelf(done: done, kept: kept) }
    func at(_ v: Int?) -> VersionInfo? { versions.first { $0.version == (v ?? version) } }
    /// The version a file a board's draft shows is brought back from: the one it was restored from (r), or the newest with it
    func version(with f: String, restored r: Int) -> Int? {
        let have = versions.filter { $0.files.contains(f) }.map(\.version)
        return have.contains(r) ? r : have.max()
    }
    var openComments: Int { (comments ?? []).filter(\.isOpen).count }
}

struct ArtifactResponse: Sendable, Decodable {
    let artifact: Artifact
    /// A publish's: the version it made (artifact: as it is now)
    var version: Int?
    /// The owner hasn't seen its latest version (said to the owner only)
    var unread: Bool?
    /// What's related to it both ways, of what this phone sees (the list's page doesn't hold them all)
    var related: [Related]?
}

struct Related: Identifiable, Hashable, Sendable, Decodable {
    let id: String
    let title: String
}

/// A full-text hit: the file the words are in, and the words around them
struct Hit: Sendable, Decodable, Hashable {
    let file: String
    let text: String
}

/// What a file is, by its name: as the page's kind() (ui/js/01-shared.js)
enum Kind: String, Sendable, CaseIterable {
    case html, video, audio, pdf, doc, board, whiteboard, image, file

    init(of name: String) {
        let ext = (name as NSString).pathExtension.lowercased()
        switch ext {
        case "html", "htm": self = .html
        case "mp4", "mov", "m4v", "webm": self = .video
        case "mp3", "m4a", "wav", "aac": self = .audio
        case "pdf": self = .pdf
        case "md", "markdown": self = .doc
        case "canvas": self = .board
        case "ink": self = .whiteboard
        case "png", "jpg", "jpeg", "gif", "webp", "svg", "heic", "heif", "avif": self = .image
        default: self = .file
        }
    }

    /// Has a moment shown or heard (a comment, a question is about it), and can be kept for offline
    var plays: Bool { self == .video || self == .audio }

    /// The page's default colors (KINDS); the owner's from settings win
    var defaultColor: String {
        switch self {
        case .html: "#ff6b3d"
        case .video: "#8b5cf6"
        case .audio: "#ec4899"
        case .pdf: "#e5484d"
        case .doc: "#3b82f6"
        case .board: "#f59e0b"
        case .whiteboard: "#14b8a6"
        case .image: "#30a46c"
        case .file: "#8e8e93"
        }
    }

    var symbol: String {
        switch self {
        case .html: "chevron.left.forwardslash.chevron.right"
        case .video: "play.rectangle.fill"
        case .audio: "waveform"
        case .pdf: "doc.richtext"
        case .doc: "doc.text"
        case .board: "rectangle.connected.to.line.below"
        case .whiteboard: "scribble.variable"
        case .image: "photo"
        case .file: "doc"
        }
    }

    var label: String {
        switch self {
        case .html: "HTML"
        case .video: String(localized: "動画")
        case .audio: String(localized: "音声")
        case .pdf: "PDF"
        case .doc: "Markdown"
        case .board: String(localized: "ボード")
        case .whiteboard: String(localized: "ホワイトボード")
        case .image: String(localized: "画像")
        case .file: String(localized: "ファイル")
        }
    }
}

/// Of home's origin: its scheme, host and port (none or 0: the scheme's own)
func sameOrigin(_ home: URL?, _ scheme: String?, _ host: String?, _ port: Int?) -> Bool {
    guard let home else { return false }
    return scheme == home.scheme && host == home.host() && (port ?? 0) == (home.port ?? 0)
}

/// Where a file of a version is served (the files host): /<id>/v<n>/<path, each part escaped>
func fileURL(_ files: URL, _ id: String, _ version: Int, _ name: String) -> URL {
    var u = files.appending(path: id).appending(path: "v\(version)")
    for part in name.split(separator: "/") { u = u.appending(path: String(part)) }
    return u
}

// MARK: Ask AI (internal/server/ask.go)

/// Whether Ask AI can be used here: on in Settings, claude on the Mac, and this phone the owner's
struct AskStatus: Sendable, Decodable, Equatable {
    let on: Bool
    let available: Bool
    let owner: Bool

    var usable: Bool { on && available && owner }
}

/// One question and its answer, sent along with the next question
struct AskTurn: Codable, Sendable, Hashable {
    var q: String
    var a: String
}

/// A line of the answer's stream: text as it comes, then done or why not
enum AskEvent: Equatable, Sendable {
    case text(String), done, failed(String)

    init?(line: String) {
        struct Line: Decodable { let t: String?; let done: Bool?; let error: String? }
        guard let l = try? JSONDecoder().decode(Line.self, from: Data(line.utf8)) else { return nil }
        if let t = l.t { self = .text(t) } else if let e = l.error { self = .failed(e) } else if l.done == true { self = .done } else { return nil }
    }
}

/// The turns sent along: the last 10, within 40 KB (the server's limits, as the page counts them)
func askHistory(_ turns: [AskTurn]) -> [AskTurn] {
    var h = Array(turns.suffix(10))
    while !h.isEmpty, (try? JSONEncoder().encode(h).count) ?? 0 > 40_000 { h.removeFirst() }
    return h
}

/// "1:05" for 65 seconds into a video
func mmss(_ s: Double) -> String {
    let t = Int(s)
    return "\(t / 60):" + String(format: "%02d", t % 60)
}

/// Files in upload order: image, image-2, … (the server's order puts image-2.jpg before image.jpg): by name without
/// the extension, numbers as numbers, as the page has them
func byStem(_ x: String, _ y: String) -> Bool {
    let stem = { (f: String) in (f as NSString).deletingPathExtension }
    let c = stem(x).localizedStandardCompare(stem(y))
    return c == .orderedSame ? x.localizedStandardCompare(y) == .orderedAscending : c == .orderedAscending
}

/// The commands that connect an agent to the ArtiTail at `server` (as the page's Settings): name and command
func agentCommands(_ server: URL) -> [(name: String, command: String)] {
    var c = URLComponents()
    (c.scheme, c.host, c.port) = (server.scheme, server.host(), server.port)
    let mcp = (c.url?.absoluteString ?? "") + "/mcp"
    return [("Claude Code", "claude mcp add --scope user --transport http artitail \(mcp)"),
            ("Codex", "codex mcp add artitail --url \(mcp)"),
            (String(localized: "スキル"), "npx skills add mh-mobile/artitail")]
}

/// The last send's still-open comments. Dispatched means prepared for the agent's response, not acknowledged.
struct CommentDelivery: Decodable, Sendable, Equatable {
    let state: String
    let sentAt: Date
    let dispatchedAt: Date?
    let comments: [String]
    var queued: Bool { state == "queued" }
    func includes(_ comment: Comment) -> Bool { comment.isOpen && comments.contains(comment.id) }
}

/// A deleted artifact, which can be put back until `until`. One artifact can be there twice: its key tells them apart
struct Trashed: Decodable, Equatable, Sendable {
    let key, id, title: String
    let version: Int?
    let deleted, until: Date
    let size: Int64

    func daysLeft(_ now: Date = .now) -> Int { max(0, Int((until.timeIntervalSince(now) / 86_400).rounded(.up))) }
}

/// One of the Mac's nodes whose Tailscale key runs out soon: nothing reaches it from then on
struct ExpiringNode: Equatable, Sendable {
    let name: String
    let expires: Date
}
