import Foundation

/// What the list is narrowed to, as the page's (ui/js/02-list.js): done or not, a project, the device that first
/// published it, tags a row has all of, and the search text ("#foo" looks at tags only, "@foo" at the device). The
/// server narrows it (GET /api/artifacts?limit=…): the app holds a page at a time, not every artifact.
struct Filter: Equatable, Sendable {
    /// The done ones (else the rest; a search finds both)
    var done = false
    /// "" all, Filter.noProject the rows without one, else a project (any case)
    var project = ""
    /// "" all, else the device
    var device = ""
    var tags: [String] = []
    var query = ""

    /// The page's NONE: a name can't hold a newline
    static let noProject = "\n"

    /// "#" or "@" when the query looks only at tags or devices, and what it looks for
    var scoped: (by: Character?, text: String) {
        let q = query.trimmingCharacters(in: .whitespaces)
        if let c = q.first, c == "#" || c == "@" { return (c, String(q.dropFirst())) }
        return (nil, q)
    }

    /// The list's query for a page of these: limit rows after the cursor (nil: from the start)
    func items(after: String? = nil, limit: Int) -> [URLQueryItem] {
        var q = [URLQueryItem(name: "limit", value: String(limit))]
        if done { q.append(URLQueryItem(name: "status", value: "done")) }
        if !project.isEmpty { q.append(URLQueryItem(name: "project", value: project)) }
        if !device.isEmpty { q.append(URLQueryItem(name: "device", value: device)) }
        q += tags.map { URLQueryItem(name: "tag", value: $0) }
        let t = query.trimmingCharacters(in: .whitespaces)
        if !t.isEmpty { q.append(URLQueryItem(name: "q", value: t)) }
        if let after { q.append(URLQueryItem(name: "after", value: after)) }
        return q
    }
}

/// A name and how many rows have it, for a picker
struct Count: Hashable, Sendable, Decodable {
    let name: String
    let n: Int
}

/// What the pickers offer, counted by the server over the artifacts of the status shown (the other filters left
/// out); open and done count both
struct Facets: Equatable, Sendable, Decodable {
    var all = 0
    /// By name, spelled as a person spelled it
    var projects: [Count] = []
    var noProject = 0
    /// Most used first
    var devices: [Count] = []
    var tags: [Count] = []
    var open = 0
    var done = 0

    enum CodingKeys: String, CodingKey {
        case all, projects, devices, tags, open, done
        case noProject = "no_project"
    }

    /// A project as the server spells it (any case is the project)
    func spelled(_ p: String) -> String { projects.first { $0.name.lowercased() == p.lowercased() }?.name ?? p }
}

/// The list's sections, as the page's group()
enum Day: Int, CaseIterable, Sendable {
    case today, yesterday, week, older

    init(_ d: Date, now: Date, calendar: Calendar) {
        let n = calendar.dateComponents([.day], from: calendar.startOfDay(for: d), to: calendar.startOfDay(for: now)).day ?? 0
        self = n <= 0 ? .today : n == 1 ? .yesterday : n < 7 ? .week : .older
    }

    var label: String {
        switch self {
        case .today: String(localized: "今日")
        case .yesterday: String(localized: "昨日")
        case .week: String(localized: "7日以内")
        case .older: String(localized: "それ以前")
        }
    }
}

/// A project's mark, as the page's projBadge: "tailscale_archifact" → TA, "sharp-vision" → SV, "artitail" → AR,
/// "図解" → 図, and a hue of its name (any case)
func projectMark(_ p: String) -> (text: String, hue: Int) {
    let w = p.split(whereSeparator: { "-_. \t\n".contains($0) })
    let t = w.count > 1 ? String(w[0].prefix(1) + w[1].prefix(1)) : String(p.prefix(p.first.map { $0.isASCII && !$0.isWhitespace } == true ? 2 : 1))
    var h = 0
    for c in p.lowercased().unicodeScalars { h = (h * 31 + Int(c.value)) % 360 }
    return (t.uppercased(), h)
}
