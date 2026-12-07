import Foundation

/// What the list is narrowed to, as the page's (ui/js/02-list.js): a project, the device that first published it,
/// tags a row has all of, and the search text ("#foo" looks at tags only, "@foo" at the device).
struct Filter: Equatable, Sendable {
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

    /// Whether the server's full-text search answers this query (not one for tags or devices, two characters or more)
    var searchesFiles: Bool { scoped.by == nil && scoped.text.count >= 2 }

    func keeps(_ r: Row, hit: Bool) -> Bool {
        guard inProject(r), device.isEmpty || r.device == device, tags.allSatisfy({ (r.tags ?? []).contains($0) }) else { return false }
        let (by, q) = scoped
        if q.isEmpty { return true }
        switch by {
        case "#": return (r.tags ?? []).contains { $0.localizedStandardContains(q) }
        case "@": return (r.device ?? "").localizedStandardContains(q)
        default: return matches(r, q) || hit
        }
    }

    /// Names differing only in case are one project, as the server finds them
    private func inProject(_ r: Row) -> Bool {
        if project.isEmpty { return true }
        if project == Filter.noProject { return r.project == nil }
        return r.project?.lowercased() == project.lowercased()
    }
}

/// A name and how many rows have it, for a picker
struct Count: Hashable, Sendable {
    let name: String
    let n: Int
}

/// The projects, one per name whatever its case: spelled as a person spelled it if one did (a bot's spelling never
/// takes it over), by name
func projectCounts(_ rows: [Row]) -> [Count] {
    var spelling: [String: Row] = [:], n: [String: Int] = [:]
    for r in rows {
        guard let p = r.project else { continue }
        let k = p.lowercased()
        n[k, default: 0] += 1
        if let s = spelling[k], !(s.bot == true && r.bot != true) { continue }
        spelling[k] = r
    }
    return n.map { Count(name: spelling[$0.key]?.project ?? $0.key, n: $0.value) }
        .sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
}

/// The devices (or the tags), most used first
func counts(_ names: [String]) -> [Count] {
    Dictionary(names.map { ($0, 1) }, uniquingKeysWith: +).map { Count(name: $0.key, n: $0.value) }
        .sorted { $0.n != $1.n ? $0.n > $1.n : $0.name.localizedStandardCompare($1.name) == .orderedAscending }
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
