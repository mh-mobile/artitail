/// The unread, one card at a time: each passed done, kept or left for later, and taken back in turn.
struct Deck: Sendable {
    enum Way: Sendable { case later, kept, done }
    private(set) var rows: [Row]
    private(set) var at = 0
    /// What became of the cards passed, in turn
    private(set) var past: [Way] = []

    init(_ rows: [Row]) { self.rows = rows }

    var top: Row? { rows.indices.contains(at) ? rows[at] : nil }
    /// The top card and the two under it, as the stack shows them
    var upcoming: ArraySlice<Row> { rows[at..<min(at + 3, rows.count)] }
    var left: Int { rows.count - at }

    mutating func pass(_ way: Way) {
        guard top != nil else { return }
        past.append(way)
        at += 1
    }

    /// The card on top gone (deleted): the next on top, and nothing to take back
    mutating func drop() {
        guard top != nil else { return }
        rows.remove(at: at)
    }

    /// The last card passed, back on top, and what became of it (to be undone)
    mutating func back() -> (row: Row, way: Way)? {
        guard let way = past.popLast() else { return nil }
        at -= 1
        return (rows[at], way)
    }
}
