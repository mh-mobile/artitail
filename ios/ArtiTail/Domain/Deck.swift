/// The unread, one card at a time: each passed done or kept, and taken back in turn.
struct Deck: Sendable {
    private(set) var rows: [Row]
    private(set) var at = 0
    /// What became of the cards passed, in turn: done or kept
    private(set) var past: [Bool] = []

    init(_ rows: [Row]) { self.rows = rows }

    var top: Row? { rows.indices.contains(at) ? rows[at] : nil }
    /// The top card and the two under it, as the stack shows them
    var upcoming: ArraySlice<Row> { rows[at..<min(at + 3, rows.count)] }
    var left: Int { rows.count - at }

    mutating func pass(done: Bool) {
        guard top != nil else { return }
        past.append(done)
        at += 1
    }

    /// The card on top gone (deleted): the next on top, and nothing to take back
    mutating func drop() {
        guard top != nil else { return }
        rows.remove(at: at)
    }

    /// The last card passed, back on top, and whether it was done (to be undone)
    mutating func back() -> (row: Row, done: Bool)? {
        guard let done = past.popLast() else { return nil }
        at -= 1
        return (rows[at], done)
    }
}
