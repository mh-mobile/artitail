import Foundation
import ImageIO
import UniformTypeIdentifiers

/// A file to send: where it is on the phone, and the name it gets in the artifact.
struct UploadFile: Hashable, Sendable {
    let url: URL
    var name: String
}

/// What the files are sent as: a new artifact (with its title, tags and project), or a new version of one.
enum UploadTarget: Hashable, Sendable {
    case new(title: String, tags: [String], project: String)
    /// base: refused if another version came after it (nil: not checked)
    case version(of: String, base: Int? = nil)
    /// A board edited: its other files kept, it their entry, and refused if a version came after base (nil: not
    /// checked). over: saved over the versions after it, up to base (their comments open again in the same write)
    case board(of: String, entry: String, base: Int?, over: Int? = nil)

    var fields: [(String, String)] {
        switch self {
        case let .new(title, tags, project): [("title", title), ("tags", tags.joined(separator: ",")), ("project", project)]
        case let .version(id, base): [("id", id)] + (base.map { [("base_version", String($0))] } ?? [])
        case let .board(id, entry, base, over): [("id", id), ("entry", entry), ("keep_files", "true")] + (base.map { [("base_version", String($0))] } ?? []) + (over.map { [("over", String($0))] } ?? [])
        }
    }
}

/// The key an upload goes with (API.upload): the same while what is sent is, so the server makes it once though its
/// answer is lost; another for another upload, and after the server said this one's is spent
struct UploadKey {
    private var last: (target: UploadTarget, key: String)?

    mutating func key(_ target: UploadTarget) -> String {
        if last?.target != target { last = (target, UUID().uuidString) } // what was typed changed: another upload
        return last!.key
    }

    /// Refused as another's (400), or what it made deleted since (410): the next goes anew. Any other answer: no
    /// key is kept by a refusal, and one not heard (offline, 408, 5xx) may have come
    mutating func failed(_ error: any Error) {
        if let e = error as? APIError, e.status == 400 || e.status == 410 { last = nil }
    }
}

/// As the page's unique() and visible() (ui/js/07-upload.js): no names starting with "." (the server refuses
/// them), and the same name twice (photos are often all image.jpg) numbered, ignoring case like the server.
func uploadable(_ files: [UploadFile]) -> [UploadFile] {
    var seen = Set<String>()
    return files.filter { !$0.name.split(separator: "/").contains { $0.hasPrefix(".") } }.map { f in
        var f = f
        f.name = unused(f.name, seen)
        seen.insert(f.name.lowercased())
        return f
    }
}

/// name, numbered till it is none of seen's (lowercased)
private func unused(_ name: String, _ seen: Set<String>) -> String {
    let base = (name as NSString).deletingPathExtension, ext = (name as NSString).pathExtension
    var n = name, i = 2
    while seen.contains(n.lowercased()) {
        n = base + "-\(i)" + (ext.isEmpty ? "" : "." + ext)
        i += 1
    }
    return n
}

/// What another app shares as text: its words (its selection), or that they are a file's (a .txt from Files), which
/// goes as that file, its name kept
enum SharedText: Equatable { case words(String), file }

/// The text another app shares: handed over as a string, or as bytes or styled text, by how that app made the item
/// (Safari's selection isn't one loadObject(ofClass: String.self) reads), or a file. nil: none to read.
@MainActor func sharedText(_ p: NSItemProvider) async throws -> SharedText? {
    guard let type = p.registeredContentTypes.first(where: { $0.conforms(to: .plainText) }) else { return nil }
    switch try await p.loadItem(forTypeIdentifier: type.identifier) {
    case let s as String: return .words(s)
    case let s as NSAttributedString: return .words(s.string)
    case let d as Data: // UTF-16 that doesn't say its order: the phone's
        return (String(data: d, encoding: !type.conforms(to: .utf16PlainText) ? .utf8 : d.starts(with: [0xFE, 0xFF]) || d.starts(with: [0xFF, 0xFE]) ? .utf16 : .utf16LittleEndian)).map { .words($0) }
    case let u as URL where u.isFileURL: return .file
    default: return nil
    }
}

/// What couldn't be read of those picked or shared (their places from 1, or names), and was left out, as said; nil: none
/// why: of the last of them, said when it is the phone's storage, full
func leftOut(_ places: [Int], why: (any Error)? = nil) -> String? {
    places.isEmpty ? nil : String(localized: "\(places.map(String.init).formatted(.list(type: .and))) 番目は読み込めなかったので、外しました") + storage(why)
}
func leftOut(_ names: [String], why: (any Error)? = nil) -> String? {
    names.isEmpty ? nil : String(localized: "\(names.formatted(.list(type: .and))) は読み込めなかったので、外しました") + storage(why)
}
private func storage(_ e: (any Error)?) -> String { e.map(full) == true ? "\n" + say(e!) : "" }

/// One shared item: a file (copied out: the system deletes its own when the handler returns), or text
enum SharedItem {
    case file(UploadFile)
    case text(Pasted)

    /// Text and links only: no file behind them
    private static let textual: [UTType] = [.plainText, .utf8PlainText, .utf16PlainText, .text, .url]
    /// The same text with its looks, beside the plain one
    private static let styled: [UTType] = [.rtf, .rtfd, .flatRTFD, .html]

    /// All that was shared, as files in dir. One that can't be read (in iCloud, say) is left out and said, the others go;
    /// links: how many were a link alone, which is no file
    @MainActor static func files(_ providers: [NSItemProvider], into dir: URL) async -> (files: [UploadFile], title: String, links: Int, left: String?) {
        var got: [UploadFile] = [], title = "", links = 0, failed: [Int] = [], why: (any Error)?
        for (i, p) in providers.enumerated() {
            do {
                switch try await read(p, into: dir) {
                case .file(let f): got.append(f)
                case .text(let t) where t.onlyLink: links += 1
                case .text(let t):
                    let to = dir.appending(path: UUID().uuidString)
                    try Data(t.text.utf8).write(to: to)
                    got.append(UploadFile(url: to, name: t.name))
                    if title.isEmpty { title = t.title }
                case nil: failed.append(i + 1) // nothing in it to send (a folder shown as a file)
                }
            } catch {
                failed.append(i + 1)
                if why.map(full) != true { why = error }
            }
        }
        return (got, title, links, leftOut(failed, why: why))
    }

    @MainActor static func read(_ p: NSItemProvider, into dir: URL) async throws -> SharedItem? {
        let types = p.registeredContentTypes
        if types.allSatisfy({ textual.contains($0) || styled.contains($0) && types.contains { $0.conforms(to: .plainText) } }) {
            switch try await sharedText(p) {
            case .words(let s): return .text(Pasted(s))
            case .file: break // as the file it is, below
            case nil:
                if let u = try await url(p) { return .text(Pasted(u.absoluteString)) } // a link alone
                return nil
            }
        }
        guard let type = types.first(where: { $0.conforms(to: .data) && !$0.conforms(to: .url) }) else { return nil }
        let heic = type.conforms(to: .heic) || type.conforms(to: .heif)
        // Its own name: Files gives it on the copy it hands over, not in suggestedName; without one, by kind
        let ext = type.preferredFilenameExtension ?? "bin"
        let byKind = (type.conforms(to: .image) ? "image" : type.conforms(to: .audiovisualContent) ? "video" : "file") + "." + ext
        let to = dir.appending(path: UUID().uuidString)
        let given: String = try await withCheckedThrowingContinuation { c in
            _ = p.loadFileRepresentation(for: type, openInPlace: false) { url, _, error in
                guard let url else { return c.resume(throwing: error ?? CocoaError(.fileReadUnknown)) }
                // A HEIC as JPEG, as the app's picker sends it (any browser shows it; the server makes its thumbnail).
                // ponytail: a RAW or a TIFF as it is, where the picker makes it a JPEG: decoding one of 48 MP takes 200 MB,
                // and this extension is ended at 120 (a HEIC: 40)
                c.resume(with: Result { try heic ? asJPEG(url, to: to) : FileManager.default.copyItem(at: url, to: to); return url.lastPathComponent })
            }
        }
        var name = p.suggestedName ?? given
        if name.isEmpty { name = byKind }
        if (name as NSString).pathExtension.isEmpty { name += "." + ext }
        if heic { name = (name as NSString).deletingPathExtension + ".jpg" }
        return .file(UploadFile(url: to, name: name))
    }

    @MainActor private static func url(_ p: NSItemProvider) async throws -> URL? {
        try await withCheckedThrowingContinuation { c in
            _ = p.loadObject(ofClass: URL.self) { u, error in
                if let error { c.resume(throwing: error) } else { c.resume(returning: u) }
            }
        }
    }
}

/// A photo as a JPEG in its own size, its metadata kept (the orientation turns it upright) but where it was taken
/// (withoutPlace, as it is sent)
func asJPEG(_ from: URL, to: URL) throws {
    guard let src = CGImageSourceCreateWithURL(from as CFURL, nil),
          let dst = CGImageDestinationCreateWithURL(to as CFURL, UTType.jpeg.identifier as CFString, 1, nil) else { throw CocoaError(.fileReadCorruptFile) }
    CGImageDestinationAddImageFromSource(dst, src, 0, [kCGImageDestinationLossyCompressionQuality: 0.9] as CFDictionary)
    guard CGImageDestinationFinalize(dst) else { throw CocoaError(.fileWriteUnknown) }
}

/// Text copied from a chat app, as the page's paste (ui/js/10-add.js): what it is, the name it's stored under,
/// and a title from it (the page's <title>, the notes' first heading, the SVG's <title>).
struct Pasted: Equatable, Sendable {
    enum Kind: String, Sendable, CaseIterable, Codable { case html, svg, md }

    let text: String
    let kind: Kind

    /// as: the kind picked by hand; else told by the text
    init(_ raw: String, as picked: Kind? = nil) {
        let t = Pasted.unfence(raw)
        text = t
        kind = picked ?? Pasted.kind(of: t)
    }

    var name: String {
        switch kind {
        case .html: "index.html"
        case .svg: "image.svg"
        case .md: "note.md"
        }
    }

    var title: String {
        let found: String? = switch kind {
        case .html: Pasted.first(Pasted.pageTitle, in: text).map(Pasted.plain)
        case .md: Pasted.first(#"(?m)^#\s+(.+)$"#, in: text)
        case .svg: Pasted.first(#"(?is)<title[^>]*>(.*?)</title>"#, in: text).map(Pasted.plain)
        }
        return (found ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// The page's title, not a picture's in it: the first before its body or an svg. What comes before is passed over a
    /// comment, a script, a style or a tag at a time (each one way only: *+), as any of them may have "<svg" or "<body>" in its text
    private static let pageTitle = #"(?is)^(?:[^<]+|<!--.*?-->|<script\b.*?</script\s*>|<style\b.*?</style\s*>|<(?!(?:body|svg|title)[\s>])[a-z/!](?:[^>"']+|"[^"]*"|'[^']*')*+>|<(?!(?:body|svg|title)[\s>]))*+<title[^>]*>(.*?)</title>"#

    /// A title's words, its character references read (each once: &amp;lt; is &lt;)
    static func plain(_ s: String) -> String {
        s.replacing(/&(?:(amp|lt|gt|quot|apos|nbsp)|#(\d{1,7})|#[xX]([0-9a-fA-F]{1,6}));/) { m in
            if let n = m.1 { return ["amp": "&", "lt": "<", "gt": ">", "quot": "\"", "apos": "'", "nbsp": " "][String(n)]! }
            let code = m.2.flatMap { UInt32($0) } ?? m.3.flatMap { UInt32($0, radix: 16) }
            return code.flatMap(Unicode.Scalar.init).map { String(Character($0)) } ?? String(m.0)
        }
    }

    // The page's rules (10-add.js fences, unfence, kindOf), tested by the same cases (testdata/pasted.json)

    // (?>…): a comment is tried one way only, or many take forever

    /// Each block, from its fence to the next
    private static let fences = #"(?m)^```[\s\S]*?^```"#

    /// A copied code block may keep its ``` fence; the page is what is inside. Not Markdown that begins and ends with
    /// blocks of its own: inside, the first fence is bare (the first block's end)
    static func unfence(_ s: String) -> String {
        let t = s.replacing("\r\n", with: "\n").trimmingCharacters(in: .whitespacesAndNewlines) // a browser's text field does it
        guard let inside = first(#"^```[\w-]*\n([\s\S]*?)\n```$"#, in: t) else { return t }
        if let f = first("(" + fences + ")", in: inside), first(#"^(\W+\n)"#, in: f) != nil { return t }
        return inside
    }

    static func kind(of t: String) -> Kind {
        if first(#"(?i)^((<\?xml[^>]*>\s*)?(?><!--[\s\S]*?-->\s*|<!doctype svg[^>\[]*(\[[^\]]*\]\s*)?>\s*)*<svg[\s>])"#, in: t) != nil { return .svg }
        let shown = t.replacingOccurrences(of: fences, with: "", options: .regularExpression).trimmingCharacters(in: .whitespacesAndNewlines)
        if first(#"(?i)(<!doctype html|<html[\s>]|<body[\s>]|</(?:div|p|script|style)>|^(?![\s\S]*\n#{1,6} )(?><!--[\s\S]*?-->\s*)*<[a-z][\w-]*[\s>][\s\S]*>$)"#, in: shown) != nil { return .html }
        return .md
    }

    /// The first group of the first match
    private static func first(_ pattern: String, in s: String) -> String? {
        guard let re = try? NSRegularExpression(pattern: pattern),
              let m = re.firstMatch(in: s, range: NSRange(s.startIndex..., in: s)),
              let r = Range(m.range(at: 1), in: s) else { return nil }
        return String(s[r])
    }
}

extension Pasted {
    /// Only a link (what a chat app's share button sends): the page behind it can't be had, so nothing to register
    var onlyLink: Bool {
        guard !text.contains(where: \.isWhitespace), let u = URL(string: text) else { return false }
        return u.scheme == "http" || u.scheme == "https"
    }
}

/// The title a new artifact gets unless one is typed: the pasted text's own, else a lone file's name
func defaultTitle(_ files: [UploadFile], pasted: String = "") -> String {
    !pasted.isEmpty ? pasted : files.count == 1 ? (files[0].name as NSString).deletingPathExtension : ""
}

/// Asked before what is added is let go of: one being sent (sent: how much; all of it, the server may add it all the same),
/// or something typed or picked. nil: closed at once. The page's is upLeave (07-upload.js)
func askedToClose(sent: Double?, changed: Bool) -> String? {
    if let sent { return sent >= 1 ? String(localized: "もう送り終えています。閉じても、追加されることがあります。") : String(localized: "送っている途中です。やめますか？") }
    return changed ? String(localized: "入力したものを捨てますか？") : nil
}

/// A photo whose place can't be taken out, not even as a JPEG: left out of what is sent, said by name
struct PlaceStays: LocalizedError {
    let file: UploadFile
    var errorDescription: String? { String(localized: "\(file.name) は撮影場所を消せないので、外しました") }
}

/// An image that says where it was taken (GPS: a share link would hand it on) written to `to` without it, its pixels
/// and the rest of its metadata as they were (the orientation turns it upright): the file to send. nil: it says
/// nowhere, or it isn't an image, and goes as it is. ponytail: videos keep theirs
func withoutPlace(_ f: UploadFile, to: URL, renaming: Bool = true) throws -> UploadFile? {
    // Its place, in the EXIF's words or a drone's (drone-dji:GpsLatitude)
    func place(_ m: CGImageMetadata?) -> [CGImageMetadataTag] {
        (m.flatMap { CGImageMetadataCopyTags($0) as? [CGImageMetadataTag] } ?? []).filter { (CGImageMetadataTagCopyName($0) as String?)?.uppercased().hasPrefix("GPS") == true }
    }
    func placed(_ s: CGImageSource) -> Bool {
        (0..<CGImageSourceGetCount(s)).contains { i in
            (CGImageSourceCopyPropertiesAtIndex(s, i, nil) as? [CFString: Any])?[kCGImagePropertyGPSDictionary] != nil
                || !place(CGImageSourceCopyMetadataAtIndex(s, i, nil)).isEmpty
        }
    }
    func done() -> Bool { CGImageSourceCreateWithURL(to as CFURL, nil).map { !placed($0) } ?? false }
    guard UTType(filenameExtension: (f.name as NSString).pathExtension)?.conforms(to: .image) == true,
          let src = CGImageSourceCreateWithURL(f.url as CFURL, nil), let type = CGImageSourceGetType(src), placed(src) else { return nil }
    let n = CGImageSourceGetCount(src), sent = UploadFile(url: to, name: f.name)
    // Copied as it is but its place (JPEG, HEIC); where that leaves it (PNG), encoded again without it
    var keep: [CFString: Any] = [kCGImageMetadataShouldExcludeGPS: true] // and with no metadata given, none is kept
    if let m = CGImageSourceCopyMetadataAtIndex(src, 0, nil).flatMap(CGImageMetadataCreateMutableCopy) {
        for t in place(m) { if let p = CGImageMetadataTagCopyPrefix(t), let n = CGImageMetadataTagCopyName(t) { CGImageMetadataRemoveTagWithPath(m, nil, "\(p):\(n)" as CFString) } }
        keep[kCGImageDestinationMetadata] = m
    }
    if let d = CGImageDestinationCreateWithURL(to as CFURL, type, n, nil), CGImageDestinationCopyImageSource(d, src, keep as CFDictionary, nil), done() { return sent }
    if let d = CGImageDestinationCreateWithURL(to as CFURL, type, n, nil) {
        for i in 0..<n { CGImageDestinationAddImageFromSource(d, src, i, [kCGImagePropertyGPSDictionary: kCFNull] as CFDictionary) }
        if CGImageDestinationFinalize(d), done() { return sent }
    }
    // A board's files are named in it, and were drawn here or read from the server: as they are
    guard renaming else { return nil }
    // A type ImageIO doesn't write (WebP, camera RAW): a JPEG, as the share extension makes of HEIC, its colours and
    // orientation kept. ponytail: an animation's first picture only
    // At most 4096 pixels a side, turned upright: a whole RAW decoded would outgrow the share extension's memory
    let most: [CFString: Any] = [kCGImageSourceCreateThumbnailFromImageAlways: true, kCGImageSourceThumbnailMaxPixelSize: 4096, kCGImageSourceCreateThumbnailWithTransform: true]
    if let img = CGImageSourceCreateThumbnailAtIndex(src, 0, most as CFDictionary), let d = CGImageDestinationCreateWithURL(to as CFURL, UTType.jpeg.identifier as CFString, 1, nil) {
        CGImageDestinationAddImage(d, img, [kCGImageDestinationLossyCompressionQuality: 0.9] as CFDictionary)
        if CGImageDestinationFinalize(d), done() { return UploadFile(url: to, name: (f.name as NSString).deletingPathExtension + ".jpg") }
    }
    throw PlaceStays(file: f)
}

/// The request's body as a file (a long video never sits in memory): the fields, then each file part.
/// Returns the boundary for the Content-Type.
func writeMultipart(fields: [(String, String)], files: [UploadFile], to out: URL, renaming: Bool = true) throws -> String {
    let boundary = "artitail-" + UUID().uuidString
    FileManager.default.createFile(atPath: out.path, contents: nil)
    let h = try FileHandle(forWritingTo: out)
    defer { try? h.close() }
    func put(_ s: String) throws { try h.write(contentsOf: Data(s.utf8)) }
    // A name goes in a quoted parameter: its quotes and line breaks can't end it early
    func quoted(_ s: String) -> String {
        s.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "%22")
            .replacingOccurrences(of: "\r", with: "%0D").replacingOccurrences(of: "\n", with: "%0A")
    }
    for (k, v) in fields {
        try put("--\(boundary)\r\nContent-Disposition: form-data; name=\"\(k)\"\r\n\r\n\(v)\r\n")
    }
    var taken = Set(files.map { $0.name.lowercased() }) // a photo made a JPEG is named apart from all of them
    for f in files {
        let bare = out.appendingPathExtension("photo")
        defer { try? FileManager.default.removeItem(at: bare) }
        var g = try withoutPlace(f, to: bare, renaming: renaming) ?? f
        if g.name != f.name { g.name = unused(g.name, taken); taken.insert(g.name.lowercased()) }
        try put("--\(boundary)\r\nContent-Disposition: form-data; name=\"file\"; filename=\"\(quoted(g.name))\"\r\nContent-Type: application/octet-stream\r\n\r\n")
        let r = try FileHandle(forReadingFrom: g.url)
        defer { try? r.close() }
        // Each let go of as it is written: kept till the end otherwise, a long video is all in memory, more than the share
        // extension may have
        while try autoreleasepool(invoking: {
            guard let chunk = try r.read(upToCount: 1 << 20), !chunk.isEmpty else { return false }
            try h.write(contentsOf: chunk)
            return true
        }) {}
        try put("\r\n")
    }
    try put("--\(boundary)--\r\n")
    return boundary
}
