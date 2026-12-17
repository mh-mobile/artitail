import Foundation

/// The text read aloud in a sound, among its version's files (the page's scriptFile): the one named as the sound or
/// as a script, else the only text there is
func scriptFile(_ files: [String], of sound: String) -> String? {
    func stem(_ f: String) -> String { ((f as NSString).lastPathComponent as NSString).deletingPathExtension.lowercased() }
    let texts = files.filter { ["md", "markdown", "txt"].contains(($0 as NSString).pathExtension.lowercased()) }
    return texts.first { stem($0) == stem(sound) }
        ?? texts.first { f in ["script", "narration", "台本", "原稿"].contains { stem(f).contains($0) } }
        ?? (texts.count == 1 ? texts[0] : nil)
}

/// A line of a script: who says it (or a heading, with no text), and what
struct ScriptLine: Equatable, Sendable {
    var who = ""
    var text = ""
}

/// A script's lines, "Name: words" split, Markdown's marks off (as the page's scriptLines). 200,000 characters at most
func scriptLines(_ s: String) -> [ScriptLine] {
    s.prefix(200_000).split(whereSeparator: \.isNewline).compactMap { raw in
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
/// the letters beside them, and a start not matched is put between those that are.
func startTimes(_ texts: [String], heard: [Heard]) -> [Double?]? {
    func letters(_ s: String) -> [Character] { s.precomposedStringWithCompatibilityMapping.lowercased().filter { $0.isLetter || $0.isNumber } }
    var a: [Character] = [], starts: [Int] = []
    for t in texts { starts.append(a.count); a += letters(t) }
    var b: [Character] = [], at: [Double] = []
    for h in heard { let l = letters(h.text); b += l; at += l.map { _ in h.at } }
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
    for i in 1..<a.count where to[i] < 0 && to[i - 1] >= 0 { // the letters after, then those before
        let j = to[i - 1] + 1
        if j < b.count, a[i] == b[j], !to[i..<min(a.count, i + k)].contains(where: { $0 >= 0 && $0 <= j }) { to[i] = j }
    }
    var next = b.count
    for i in (0..<a.count).reversed() {
        if to[i] < 0, next < b.count, next > 0, a[i] == b[next - 1], to[..<i].last(where: { $0 >= 0 }) ?? -1 < next - 1 { to[i] = next - 1 }
        next = to[i] >= 0 ? to[i] : b.count
    }
    let known = to.indices.filter { to[$0] >= 0 }
    guard known.count * 2 >= a.count else { return nil }
    var r = 0
    return zip(starts, starts.dropFirst() + [a.count]).map { s, end in
        while r < known.count, known[r] < s { r += 1 }
        guard r < known.count, known[r] < end else { return nil }
        let y = at[to[known[r]]]
        if known[r] == s || r == 0 { return y }
        let x = at[to[known[r - 1]]]
        return x + (y - x) * Double(s - known[r - 1]) / Double(known[r] - known[r - 1])
    }
}
