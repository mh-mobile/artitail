import Foundation

/// The text read aloud in a sound, among its version's files (the page's scriptFile): the one named as the sound or
/// as a script, else the only text there is
func scriptFile(_ files: [String], of sound: String) -> String? {
    func stem(_ f: String) -> String { ((f as NSString).lastPathComponent as NSString).deletingPathExtension.lowercased() }
    let texts = files.filter { ["md", "markdown", "txt"].contains(($0 as NSString).pathExtension.lowercased()) }
    return texts.first { stem($0) == stem(sound) }
        ?? texts.first { stem($0).contains(/(^|[^a-z])(script|transcript|narration)([^a-z]|$)|台本|原稿/) } // not description.md
        ?? (texts.count == 1 ? texts[0] : nil)
}

/// A line of a script: who says it (or a heading, with no text), and what
struct ScriptLine: Equatable, Sendable {
    var who = ""
    var text = ""
}

/// A script's lines, "Name: words" split, Markdown's marks off (as the page's scriptLines). 200,000 characters at most
func scriptLines(_ s: String) -> [ScriptLine] {
    s.trimmingPrefix("\u{FEFF}").prefix(200_000).split(whereSeparator: \.isNewline).compactMap { raw in
        let l = raw.replacing("**", with: "").trimmingCharacters(in: .whitespaces)
        if l.isEmpty || l.allSatisfy({ "-*_".contains($0) }) { return nil }
        if let m = l.wholeMatch(of: /#{1,6}\s+(.+)/) { return ScriptLine(who: String(m.1)) }
        if let m = l.wholeMatch(of: /([^:：]{0,19}[^:：\d\s])[:：]\s*([^\/\s].*)/) { return ScriptLine(who: String(m.1), text: String(m.2)) }
        return ScriptLine(text: l)
    }
}

/// A script's lines, a sentence each (the name on a turn's first), so that the one being said can be shown
func scriptSentences(_ s: String) -> [ScriptLine] {
    scriptLines(s).flatMap { l in
        var out: [ScriptLine] = []
        l.text.enumerateSubstrings(in: l.text.startIndex..., options: [.bySentences, .substringNotRequired]) { _, r, _, _ in
            let t = l.text[r].trimmingCharacters(in: .whitespaces)
            if !t.isEmpty { out.append(ScriptLine(who: out.isEmpty ? l.who : "", text: t)) }
        }
        return out.isEmpty ? [l] : out
    }
}

/// What was heard in a sound, and when, in seconds
struct Heard: Equatable, Sendable {
    var text: String
    var at: Double
}

/// When each text of a script starts in the sound, from what was heard of it: nil for one not said (a heading, a note
/// at the end), and none at all when the two are not of the same words. The sound is heard with errors, and 12 for 十二: the runs of letters found once in each are matched, then
/// the letters beside them; a start not matched is put at a sentence heard to start there.
func startTimes(_ texts: [String], heard: [Heard]) -> [Double?]? {
    func folded(_ s: String) -> String { s.precomposedStringWithCompatibilityMapping.lowercased() }
    func isLetter(_ c: Character) -> Bool { c.isLetter || c.isNumber }
    var a: [Character] = [], starts: [Int] = []
    for t in texts { starts.append(a.count); a += folded(t).filter(isLetter) }
    var b: [Character] = [], at: [Double] = [], opens: [Bool] = [] // opens: the first letter of a sentence, as it was heard
    var ended = true
    for h in heard {
        let t = folded(h.text)
        for c in t where isLetter(c) { b.append(c); at.append(h.at); opens.append(ended); ended = false }
        if let mark = t.last(where: { !$0.isWhitespace }), "。.!?".contains(mark) { ended = true } // not the point in 27.3
    }
    let k = 6 // letters in a run
    guard a.count >= k, b.count >= k else { return nil }

    func once(_ s: [Character]) -> [String: Int] { // a run → where it is, when it is there once
        var d: [String: Int] = [:]
        for i in 0...(s.count - k) { d[String(s[i..<i + k]), default: -1] = d[String(s[i..<i + k])] == nil ? i : -1 }
        return d.filter { $0.value >= 0 }
    }
    let inB = once(b)
    let pairs = once(a).compactMap { run, i in inB[run].map { (i, $0) } }.sorted { $0.0 < $1.0 }
    // The longest of them in the same order in both (patience sorting)
    var tops: [Int] = [], before = [Int](repeating: -1, count: pairs.count)
    for (n, p) in pairs.enumerated() {
        var lo = 0, hi = tops.count
        while lo < hi { let m = (lo + hi) / 2; if pairs[tops[m]].1 < p.1 { lo = m + 1 } else { hi = m } }
        if lo > 0 { before[n] = tops[lo - 1] }
        if lo == tops.count { tops.append(n) } else { tops[lo] = n }
    }
    var to = [Int](repeating: -1, count: a.count) // a letter of the script → the one heard
    var n = tops.last ?? -1
    while n >= 0 { to[pairs[n].0] = pairs[n].1; n = before[n] }
    var limit = [Int](repeating: b.count, count: a.count + 1) // the next one matched, not to be passed
    for i in (0..<a.count).reversed() { limit[i] = to[i] >= 0 ? to[i] : limit[i + 1] }
    for i in 1..<a.count where to[i] < 0 && to[i - 1] >= 0 { // the letters after, then those before
        let j = to[i - 1] + 1
        if j < limit[i], a[i] == b[j] { to[i] = j }
    }
    var last = -1
    let prior = to.map { t in if t >= 0 { last = t }; return last } // the last one heard up to each
    for i in (0..<a.count - 1).reversed() where to[i] < 0 && to[i + 1] >= 0 {
        let j = to[i + 1] - 1
        if j > prior[i], a[i] == b[j] { to[i] = j }
    }
    let known = to.indices.filter { to[$0] >= 0 }
    guard known.count * 2 >= a.count else { return nil }
    var r = 0
    return zip(starts, starts.dropFirst() + [a.count]).map { s, end in
        while r < known.count, known[r] < s { r += 1 }
        guard r < known.count, known[r] < end else { return nil }
        let y = to[known[r]]
        if known[r] == s { return at[y] }
        // Not matched: where a sentence was heard to start since the last letter that is, the nearest to as many letters
        // back as it has (not by the time: a pause, music or words nobody wrote may come before it)
        let x = r > 0 ? to[known[r - 1]] : -1, guess = max(x + 1, y - known[r] + s)
        return at[(x + 1...y).filter { opens[$0] }.min { abs($0 - guess) < abs($1 - guess) } ?? guess]
    }
}
