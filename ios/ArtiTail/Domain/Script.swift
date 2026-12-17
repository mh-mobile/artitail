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
