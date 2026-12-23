/// The newest version of an artifact its screen has shown: what 完了 and deleting all of it are up to (the server refuses
/// them once a newer came). Made only of what is on a screen, a list's row or a page (ViewState.upTo): not of the
/// artifact read meanwhile, whose version may be one no screen has shown
struct Seen: Equatable {
    let version: Int
    fileprivate init(_ v: Int) { version = v }

    static func row(_ r: Row) -> Seen { Seen(r.version) }
    /// The digest's card: what its page was up to when it was last open, else the card's version
    static func card(_ r: Row, page: Seen?) -> Seen { page ?? row(r) }
}

/// What one artifact's page shows, and why (ArtifactView keeps one): the version a link or the menu picked, while it is
/// there; else the one drawn, while it plays on as a newer one comes (Playhead.holding); else the latest. What 完了 and
/// 削除 are up to, what is read, and the digest card's version are asked of it too. Pure: each case is a row of a table
/// (ArtiTailTests)
struct ViewState: Equatable {
    /// Why the version shown is the one it is
    enum Why: Equatable { case latest, playing, link, menu }

    private(set) var picked: Int? // by a link or the menu; nil: the latest, which follows new ones
    private(set) var by = Why.latest
    private(set) var known = 0 // the artifact's latest as it was picked: 完了 is up to it
    private(set) var drawn = 0 // the version last on the screen: its player's

    /// The version to show of versions. home: the one shown when none is picked (the latest; a draft's board under a
    /// page); holding: the player of the one drawn plays, or is paused part way, or a comment on it is being written
    func shown(home: Int, versions: [Int], holding: Bool) -> (version: Int, why: Why) {
        if let p = picked, versions.contains(p) { return (p, by) }
        if drawn > 0, drawn < home, holding, versions.contains(drawn) { return (drawn, .playing) }
        return (home, .latest)
    }

    /// A version picked by a link or the menu (nil, or home: the latest, which follows new ones), shown from now on and
    /// its player's: one drawn already too, which a newer one then doesn't stop. latest: the artifact's, now
    mutating func pick(_ v: Int?, by: Why, home: Int, latest: Int) {
        picked = v == home ? nil : v
        self.by = picked == nil ? .latest : by
        known = latest
        drawn = v ?? home
    }

    /// The version drawn: its player's from now on
    mutating func drew(_ v: Int) { drawn = v }

    /// What 完了 and deleting all of it are up to (the server refuses them once a newer version came): one held as a
    /// newer came, itself; one picked, the latest as it was picked (deleted since: the one left); else the latest. The page has the same (ui/js/03-view.js viewOf): testdata/views.json tests both
    func upTo(_ shown: (version: Int, why: Why), latest: Int) -> Seen {
        switch shown.why {
        case .playing: Seen(shown.version)
        case .link, .menu: Seen(min(max(known, shown.version), latest)) // a link's may be newer than what was read then
        case .latest: Seen(latest)
        }
    }

    /// The version to say read: the latest, on the screen while it is looked at (the app in use, the digest not over it)
    static func read(_ shown: Int, latest: Int, looked: Bool) -> Int? { looked && shown == latest ? shown : nil }
}
