import AVFoundation
import Foundation
import ImageIO
import Network
import SwiftUI
import Testing
import UniformTypeIdentifiers
import UIKit
@testable import ArtiTail

/// The server's JSON as Go writes it: times with and without fractions, fields left out when empty
@Test func decodesTheServersJSON() throws {
    let list = #"""
    {"files_url":"https://files.example","version":"0.41.0","colors":{"html":"#123456"},
     "artifacts":[{"id":"a1","title":"T","entry":"index.html","version":2,"updated":"2026-12-07T10:20:30.123456789+09:00","open_comments":1},
                  {"id":"b2","title":"U","entry":"v.mp4","version":1,"updated":"2026-12-07T01:02:03Z","project":"p"}]}
    """#
    let l = try API.decoder.decode(ListResponse.self, from: Data(list.utf8))
    #expect(l.artifacts.map(\.id) == ["a1", "b2"])
    #expect(l.artifacts[0].openComments == 1)
    #expect(l.colors?["html"] == "#123456")
    #expect(l.filesURL.absoluteString == "https://files.example")
    #expect(l.artifacts[1].updated == Date(timeIntervalSince1970: 1_796_605_323))

    let one = #"""
    {"artifact":{"id":"a1","title":"T","entry":"index.html","version":2,"files":["index.html"],
     "versions":[{"version":1,"entry":"index.html","files":["index.html"],"created":"2026-12-06T00:00:00Z"},
                 {"version":2,"entry":"index.html","files":["index.html"],"created":"2026-12-07T00:00:00.5Z","created_by":"bot","bot":true}],
     "comments":[{"id":"0123abcd","version":1,"text":"x","by":"me","created":"2026-12-06T00:00:00Z","done_in":2},
                 {"id":"4567abcd","version":2,"text":"y","by":"me","created":"2026-12-07T00:00:00Z"}]}}
    """#
    let a = try API.decoder.decode(ArtifactResponse.self, from: Data(one.utf8)).artifact
    #expect(a.openComments == 1)
    #expect(a.at(nil)?.version == 2 && a.at(1)?.version == 1 && a.at(3) == nil)
    #expect(a.versions[1].bot == true)

    // A page, and the artifact's related rows (an older server sends neither: decoded above without them)
    let page = #"""
    {"files_url":"https://files.example","artifacts":[{"id":"a1","title":"T","entry":"i.html","version":1,"updated":"2026-12-07T00:00:00Z","done":true}],
     "next":"2026-12-07T00:00:00Z a1","total":3,"hits":{"a1":{"file":"index.html","text":"…words…"}},"partial":true,
     "facets":{"all":3,"projects":[{"name":"ArtiTail","n":2}],"no_project":1,"devices":[{"name":"mac","n":3}],"tags":[],"open":3,"done":1}}
    """#
    let p = try API.decoder.decode(ListResponse.self, from: Data(page.utf8))
    #expect(p.artifacts[0].done == true && l.artifacts[0].done == nil)
    #expect(p.next == "2026-12-07T00:00:00Z a1" && l.next == nil)
    #expect(p.facets?.noProject == 1 && p.facets?.spelled("artitail") == "ArtiTail" && p.facets?.spelled("x") == "x")
    #expect(p.hits?["a1"]?.file == "index.html" && p.partial == true && l.partial == nil)
    let r = try API.decoder.decode(ArtifactResponse.self, from: Data(#"{"artifact":{"id":"a1","title":"T","entry":"i.html","version":1,"versions":[],"done":true},"related":[{"id":"b2","title":"U"}]}"#.utf8))
    #expect(r.artifact.done == true && r.related == [Related(id: "b2", title: "U")])
}

@Test func kinds() {
    #expect(Kind(of: "a/Index.HTML") == .html)
    #expect(Kind(of: "x.mov") == .video)
    #expect(Kind(of: "notes.md") == .doc)
    #expect(Kind(of: "News.MP3") == .audio && Kind(of: "memo.m4a") == .audio && Kind(of: "x.wav") == .audio)
    #expect(Kind(of: "plan.Canvas") == .board)
    #expect(Kind(of: "p.heic") == .image)
    #expect(Kind(of: "data.csv") == .file)
    #expect(Kind(of: "handwriting/a.INK") == .whiteboard && Kind.whiteboard.rawValue == "whiteboard")
}

@Test func fileURLsEscapeEachPart() {
    let u = fileURL(URL(string: "https://files.example")!, "a1", 3, "dir/a b#.html")
    #expect(u.absoluteString == "https://files.example/a1/v3/dir/a%20b%23.html")
}

/// What's typed for the server: only https or http, only scheme, host and port kept
@Test func addresses() {
    #expect(Server.address("artitail.example.ts.net")?.absoluteString == "https://artitail.example.ts.net")
    #expect(Server.address(" https://a.example/x?y#z ")?.absoluteString == "https://a.example")
    #expect(Server.address("http://localhost:8080")?.absoluteString == "http://localhost:8080")
    #expect(Server.address("ftp://a.example") == nil)
    #expect(Server.address("") == nil)
}

/// The app's requests carry its header (the server's uiOnly) and JSON
@Test func writesSayTheyAreTheApp() async throws {
    final class Seen: Transport, @unchecked Sendable {
        var request: URLRequest?
        var body = #"{"artifact":{"id":"a1","title":"T","entry":"i.html","version":1,"files":[],"versions":[]}}"#
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            request = r
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let seen = Seen()
    _ = try await API(base: URL(string: "https://a.example")!, transport: seen).addComment("a1", version: 1, at: nil, text: "hi")
    let r = try #require(seen.request)
    #expect(r.url?.absoluteString == "https://a.example/api/artifacts/a1/comments")
    #expect(r.httpMethod == "POST")
    #expect(r.value(forHTTPHeaderField: "Artitail-App") == API.build && API.build == Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String)
    #expect(r.value(forHTTPHeaderField: "Content-Type") == "application/json")
    #expect(try JSONSerialization.jsonObject(with: r.httpBody ?? Data()) as? [String: AnyHashable] == ["version": 1, "text": "hi"])
    // An upload goes with its key, and is answered with the version it made (an older server's: the latest)
    let api = API(base: URL(string: "https://a.example")!, transport: seen)
    #expect(try await api.upload([], as: .version(of: "a1"), key: "k1") { _ in }.version == 1)
    #expect(seen.request?.value(forHTTPHeaderField: "Idempotency-Key") == "k1")
    seen.body = #"{"artifact":{"id":"a1","title":"T","entry":"i.html","version":3,"files":[],"versions":[]},"version":2}"#
    #expect(try await api.upload([], as: .version(of: "a1"), key: "k1") { _ in }.version == 2)
}

/// A multipart request's parts as the server reads them: each field's name and value, each file's name and bytes
private func formParts(_ r: URLRequest) -> [(name: String, file: String?, value: String)] {
    guard let b = r.value(forHTTPHeaderField: "Content-Type")?.components(separatedBy: "boundary=").last else { return [] }
    return String(decoding: r.httpBody ?? Data(), as: UTF8.self).components(separatedBy: "--\(b)").dropFirst().dropLast().map { p in
        let halves = p.components(separatedBy: "\r\n\r\n"), head = halves[0]
        func param(_ k: String) -> String? { head.components(separatedBy: " \(k)=\"").dropFirst().first?.components(separatedBy: "\"").first }
        return (param("name") ?? "", param("filename"), String(halves.dropFirst().joined(separator: "\r\n\r\n").dropLast(2)))
    }
}

/// A new version goes with the latest its page was up to (base_version: refused if another came since); the tags with
/// those shown (tags_was: another's stay), to a server that takes it; what is deleted already is deleted, not an error
@MainActor @Test func writesSayWhatWasSeen() async throws {
    final class Server: Transport, @unchecked Sendable {
        var release = "v0.107.4", patch: [String: AnyHashable] = [:], gone = false
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            let answer = { (s: String, code: Int) in (Data(s.utf8), HTTPURLResponse(url: r.url!, statusCode: code, httpVersion: nil, headerFields: nil)!) }
            if r.httpMethod == "DELETE" { return answer("not found", 404) }
            if r.httpMethod == "PATCH" { patch = try #require(JSONSerialization.jsonObject(with: r.httpBody ?? Data()) as? [String: AnyHashable]) }
            if r.url?.path() == "/api/artifacts" { return answer(#"{"artifacts":[],"files_url":"https://f.example","version":"\#(release)"}"#, 200) }
            return gone ? answer("not found", 404) : answer(#"{"artifact":{"id":"a","title":"T","entry":"i.html","version":1,"files":[],"versions":[]}}"#, 200)
        }
    }
    #expect(UploadTarget.version(of: "a", base: 3).fields.map { "\($0.0)=\($0.1)" } == ["id=a", "base_version=3"])
    #expect(UploadTarget.version(of: "a").fields.count == 1)
    let server = Server(), api = API(base: URL(string: "https://a.example")!, transport: server)
    for (release, was) in [("v0.107.4", ["x"]), ("dev", ["x"]), ("v0.107.3", nil)] as [(String, [String]?)] {
        server.release = release
        let lib = Library(api: api)
        try await lib.edit("a", title: nil, description: nil, tags: ["y"], tagsWas: ["x"], project: nil)
        #expect(server.patch["tags"] as? [String] == ["y"] && server.patch["tags_was"] as? [String] == was, "\(release)")
        try await lib.edit("a", title: "t", description: nil, tags: nil, tagsWas: ["x"], project: nil)
        #expect(server.patch == ["title": "t"], "\(release)")
    }
    let lib = Library(api: api)
    await lib.open("a")
    try await lib.deleteVersion("a", 2)
    try await lib.deleteComment("a", comment: "c")
    #expect(lib.details["a"]?.version == 1)
    try await lib.delete("a", latest: seen(1))
    #expect(lib.details["a"] == nil)
}

/// What the server tells a publish by, as its RequestSum: the fields but base_version and over, in their order, then
/// the files in any order
private func formSum(_ r: URLRequest) -> [String] {
    let ps = formParts(r)
    return ps.filter { $0.file == nil && !["base_version", "over"].contains($0.name) }.map { "\($0.name)=\($0.value)" }
        + ps.compactMap { p in p.file.map { "\($0)=\(p.value)" } }.sorted()
}

/// Not 2xx: the server's words are the error
@Test func errorsCarryTheServersWords() async {
    struct No: Transport {
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            (Data("見つかりません\n".utf8), HTTPURLResponse(url: r.url!, statusCode: 404, httpVersion: nil, headerFields: nil)!)
        }
    }
    do {
        _ = try await API(base: URL(string: "https://a.example")!, transport: No()).artifact("x")
        Issue.record("no error")
    } catch let e as APIError {
        #expect(e.status == 404 && e.message == "見つかりません")
        #expect(say(APIError(status: 502, body: "<html>\n<h1>502 Bad Gateway</h1></html>\n")) == "HTTP 502") // a proxy's page isn't them
    } catch {
        Issue.record("\(error)")
    }
}

/// What a failure says to check: Tailscale for a connection not made, else what it is (no answer in time, a
/// certificate, an address in http, the phone full)
@Test func errorsSayWhatToCheck() {
    let tailscale = say(URLError(.notConnectedToInternet))
    #expect(tailscale.contains("Tailscale") && say(URLError(.cannotFindHost)) == tailscale && say(URLError(.cannotConnectToHost)) == tailscale)
    let full = say(CocoaError(.fileWriteOutOfSpace))
    #expect(say(URLError(.cannotWriteToFile)) == full && say(NSError(domain: NSURLErrorDomain, code: NSURLErrorUnknown, userInfo: [NSUnderlyingErrorKey: NSError(domain: NSPOSIXErrorDomain, code: Int(ENOSPC))])) == full)
    let each = [say(URLError(.timedOut)), say(URLError(.serverCertificateUntrusted)), say(URLError(.appTransportSecurityRequiresSecureConnection)), full]
    #expect(Set(each + [tailscale]).count == 5 && say(URLError(.secureConnectionFailed)) == each[1])
}

/// The edit sheet sends tags only when they were changed: a title changed alone doesn't split a tag with a comma in it
@Test func tagsSentOnlyChanged() {
    #expect(EditSheet.tags("a,b, c、d", was: ["a,b", "c、d"]) == nil, "as it opened")
    #expect(EditSheet.tags("x, y", was: ["x", "y"]) == nil && EditSheet.tags("x,y", was: ["x", "y"]) == nil, "the same tags")
    #expect(EditSheet.tags("a,b, e", was: ["a,b"]) == ["a", "b", "e"] && EditSheet.tags("", was: ["a"]) == [])
    // One there already in another case is that one, not a second; what it had stays as it was
    #expect(EditSheet.tags("ai, Ai、Web, 新", was: nil, known: ["AI", "web", "Web"]) == ["AI", "Web", "新"])
    #expect(EditSheet.tags("ai, AI, x", was: ["ai", "AI"], known: ["AI"]) == ["ai", "AI", "x"] && EditSheet.tags("ai, x", was: ["ai"], known: ["AI"]) == ["ai", "x"])
}

/// A photo picked goes in its own type when browsers show it (a PNG's transparency, a GIF's motion), named for it; another
/// (HEIC, here TIFF) as a JPEG, as the share sheet sends it. An image pasted that can't be read is left out, said
@MainActor @Test func picturesKeepTheirType() async throws {
    let dir = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: dir) }
    let image = try #require(UIGraphicsImageRenderer(size: CGSize(width: 4, height: 3)).image { UIColor.red.setFill(); $0.fill(CGRect(x: 0, y: 0, width: 4, height: 3)) }.cgImage)
    for (name, t, sent) in [("IMG_1.PNG", UTType.png, "IMG_1.PNG"), ("anim", .gif, "anim.gif"), ("IMG_2.tiff", .tiff, "IMG_2.jpg")] {
        let u = dir.appending(path: name), dst = try #require(CGImageDestinationCreateWithURL(u as CFURL, t.identifier as CFString, 1, nil))
        CGImageDestinationAddImage(dst, image, nil)
        #expect(CGImageDestinationFinalize(dst))
        let f = try Picked.image(u)
        defer { try? FileManager.default.removeItem(at: f.url.deletingLastPathComponent()) }
        let src = try #require(CGImageSourceCreateWithURL(f.url as CFURL, nil))
        #expect(f.name == sent && CGImageSourceGetType(src) as String? == (t == .tiff ? UTType.jpeg : t).identifier, "\(name)")
    }
    let png = NSItemProvider(item: try #require(UIImage(cgImage: image).pngData()) as NSData, typeIdentifier: UTType.png.identifier)
    let gone = NSItemProvider() // from iCloud, say, and it didn't come
    gone.registerDataRepresentation(for: .png, visibility: .all) { done in done(nil, CocoaError(.fileReadUnknown)); return nil }
    let (files, left) = await Picked.images([png, gone])
    defer { for f in files { try? FileManager.default.removeItem(at: f.url.deletingLastPathComponent()) } }
    #expect(files.map(\.name) == ["image.png"] && left?.contains("2") == true)
}

/// Files picked: one that can't be read, or a folder shown as a file, is left out by name, and the others go
@Test func filesThatCantBeReadAreLeftOut() throws {
    let dir = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString), note = dir.appending(path: "a.txt"), pack = dir.appending(path: "memo.rtfd")
    try FileManager.default.createDirectory(at: pack, withIntermediateDirectories: true)
    try Data("x".utf8).write(to: note)
    defer { try? FileManager.default.removeItem(at: dir) }
    let (files, left) = try Picked.files([pack, note, dir.appending(path: "gone.pdf")])
    defer { for f in files { try? FileManager.default.removeItem(at: f.url.deletingLastPathComponent()) } }
    #expect(files.map(\.name) == ["a.txt"] && left?.contains("memo.rtfd") == true && left?.contains("gone.pdf") == true)
}

/// As the page: dot names left out, the same name numbered (any case), the extension kept
@Test func uploadNames() {
    let u = URL(filePath: "/x")
    let got = uploadable([UploadFile(url: u, name: "image.jpg"), UploadFile(url: u, name: ".DS_Store"), UploadFile(url: u, name: "IMAGE.jpg"),
                          UploadFile(url: u, name: "a/.git/x"), UploadFile(url: u, name: "image.jpg"), UploadFile(url: u, name: "notes")]).map(\.name)
    #expect(got == ["image.jpg", "IMAGE-2.jpg", "image-3.jpg", "notes"])
}

/// Pasted text: its fence off, what it is, its name and title
@Test func pastedText() {
    let html = Pasted("```html\n<!doctype html><html><head><title> 設計 </title></head><body>x</body></html>\n```")
    #expect(html.kind == .html && html.name == "index.html" && html.title == "設計" && html.text.hasPrefix("<!doctype"))
    let svg = Pasted("<?xml version=\"1.0\"?>\n<svg xmlns=\"http://www.w3.org/2000/svg\"><title>図</title></svg>")
    #expect(svg.kind == .svg && svg.name == "image.svg" && svg.title == "図")
    let md = Pasted("intro\n# 議事録\n- a")
    #expect(md.kind == .md && md.name == "note.md" && md.title == "議事録")
    #expect(Pasted("just words").title == "")
    // Its character references read, each once; the page's own title, not a picture's in it
    for (html, want) in [("<title>Q&amp;A &#x2014; &#8220;x&#8221; &amp;lt; &nope; &#xFFFFFF;</title>", "Q&A — “x” &lt; &nope; &#xFFFFFF;"),
                         ("<div><svg viewBox='0 0 1 1'><title>icon</title></svg></div>", ""), ("<head><title>a</title></head><body><svg><title>icon</title></svg>", "a"), ("<body><title>x</title>", ""),
                         ("<head><!-- <body> --><link rel=\"icon\" href=\"data:image/svg+xml,<svg xmlns='x'><title>i</title></svg>\"><script>s = '<svg >'</script><style>/* <svg > */</style><title>Report</title>", "Report"),
                         ("<link href=\"data:,\(String(repeating: "x", count: 1_000_000))\"><title>far</title>", "far"), ("a < b <meta x=\"open><title>t</title>", "t")] {
        #expect(Pasted(html, as: .html).title == want)
    }
    #expect(Pasted("<svg><title>A &amp; B</title></svg>").title == "A & B")
    #expect(Pasted("just words", as: .html).name == "index.html") // picked by hand
}

/// Told as the page tells it (10-add.js): the same cases, from the same file
@Test func pastedAsThePage() throws {
    struct Case: Decodable { let why, `in`, text: String; let kind: String }
    let file = URL(filePath: #filePath).appending(path: "../../../internal/server/testdata/pasted.json").standardized
    let cases = try JSONDecoder().decode([Case].self, from: Data(contentsOf: file))
    #expect(cases.count > 10)
    for c in cases {
        let p = Pasted(c.in)
        #expect(p.text == c.text && p.kind.rawValue == c.kind, "\(c.why)")
    }
    #expect(Pasted("```html\r\n<p>x</p>\r\n```").text == "<p>x</p>")
}

/// A long video is copied into the request a piece at a time: the share extension has 120 MB, and is ended over it
@Test func longVideoStaysOffMemory() throws {
    func peak() -> Int { var u = rusage(); getrusage(RUSAGE_SELF, &u); return u.ru_maxrss } // bytes, on Apple's
    let dir = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: dir) }
    let f = dir.appending(path: "v")
    try Data().write(to: f)
    let h = try FileHandle(forWritingTo: f)
    try h.truncate(atOffset: 600 << 20)
    try h.close()
    let before = peak()
    _ = try writeMultipart(fields: [], files: [UploadFile(url: f, name: "v.mov")], to: dir.appending(path: "body"))
    #expect(peak() - before < 200 << 20)
}

/// The body the server reads: fields, then each file under its name (a quote in it can't end the parameter)
@Test func multipartBody() throws {
    let dir = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: dir) }
    let f = dir.appending(path: "f")
    try Data("<p>hi</p>".utf8).write(to: f)
    let out = dir.appending(path: "body")
    let b = try writeMultipart(fields: UploadTarget.version(of: "a1").fields, files: [UploadFile(url: f, name: "dir/a\"b.html")], to: out)
    let body = try String(contentsOf: out, encoding: .utf8)
    #expect(body == "--\(b)\r\nContent-Disposition: form-data; name=\"id\"\r\n\r\na1\r\n"
        + "--\(b)\r\nContent-Disposition: form-data; name=\"file\"; filename=\"dir/a%22b.html\"\r\nContent-Type: application/octet-stream\r\n\r\n<p>hi</p>\r\n"
        + "--\(b)--\r\n")
    #expect(UploadTarget.new(title: "T", tags: ["a", "b"], project: "").fields.map { "\($0.0)=\($0.1)" } == ["title=T", "tags=a,b", "project="])
}

/// A photo goes without where it was taken (a share link would hand it on), upright still and as it was otherwise; one
/// that says nowhere goes as it is; one of a type ImageIO doesn't write (WebP) as a JPEG, but a board's as it is
@Test func photosGoWithoutTheirPlace() throws {
    let dir = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: dir) }
    let image = try #require(UIGraphicsImageRenderer(size: CGSize(width: 40, height: 30)).image { UIColor.red.setFill(); $0.fill(CGRect(x: 0, y: 0, width: 40, height: 30)) }.cgImage)
    let jpg = dir.appending(path: "a"), png = dir.appending(path: "b"), placed = dir.appending(path: "c"), out = dir.appending(path: "body")
    let gps: [CFString: Any] = [kCGImagePropertyGPSLatitude: 35.68, kCGImagePropertyGPSLatitudeRef: "N", kCGImagePropertyGPSLongitude: 139.76, kCGImagePropertyGPSLongitudeRef: "E"]
    for (u, t) in [(jpg, UTType.jpeg), (placed, .png)] {
        let dst = try #require(CGImageDestinationCreateWithURL(u as CFURL, t.identifier as CFString, 1, nil))
        CGImageDestinationAddImage(dst, image, [kCGImagePropertyOrientation: 6, kCGImagePropertyGPSDictionary: gps] as CFDictionary)
        #expect(CGImageDestinationFinalize(dst))
    }
    try #require(UIImage(cgImage: image).pngData()).write(to: png)
    let webp = dir.appending(path: "d")
    try placedWebP.write(to: webp)
    let files = [UploadFile(url: jpg, name: "IMG_1.JPG"), UploadFile(url: png, name: "b.png"), UploadFile(url: placed, name: "c.png"), UploadFile(url: webp, name: "IMG_1.webp")]
    func part(_ name: String, of out: URL = out, _ only: [UploadFile]? = nil, renaming: Bool = true) throws -> Data {
        let b = try writeMultipart(fields: [], files: only ?? files, to: out, renaming: renaming), body = try Data(contentsOf: out)
        let start = try #require(body.range(of: Data("filename=\"\(name)\"\r\nContent-Type: application/octet-stream\r\n\r\n".utf8))).upperBound
        return body[start..<(try #require(body.range(of: Data("\r\n--\(b)".utf8), in: start..<body.endIndex)).lowerBound)]
    }
    for name in ["IMG_1.JPG", "c.png"] { // copied as it is but its place; encoded again (PNG)
        let src = try #require(CGImageSourceCreateWithData(try part(name) as CFData, nil))
        let props = try #require(CGImageSourceCopyPropertiesAtIndex(src, 0, nil) as? [CFString: Any])
        #expect(props[kCGImagePropertyGPSDictionary] == nil && props[kCGImagePropertyOrientation] as? Int == 6 && props[kCGImagePropertyPixelWidth] as? Int == image.width, "\(name)")
        let tags = CGImageSourceCopyMetadataAtIndex(src, 0, nil).flatMap { CGImageMetadataCopyTags($0) as? [CGImageMetadataTag] } ?? []
        #expect(!tags.contains { (CGImageMetadataTagCopyName($0) as String?)?.hasPrefix("GPS") == true }, "\(name)")
        #expect(try part(name) == part(name, of: dir.appending(path: "again")), "the same each time: sent again (its answer lost), it is the same upload")
    }
    #expect(try part("b.png") == Data(contentsOf: png))
    // A JPEG, named apart from IMG_1.JPG
    let src = try #require(CGImageSourceCreateWithData(try part("IMG_1-2.jpg") as CFData, nil))
    let props = try #require(CGImageSourceCopyPropertiesAtIndex(src, 0, nil) as? [CFString: Any])
    #expect(CGImageSourceGetType(src) as String? == UTType.jpeg.identifier && props[kCGImagePropertyGPSDictionary] == nil && (props[kCGImagePropertyOrientation] as? Int ?? 1) == 1) // turned upright
    #expect(try part("IMG_1-2.jpg") == part("IMG_1-2.jpg", of: dir.appending(path: "again")))
    #expect(try part("IMG_1.webp", [files[3]], renaming: false) == Data(contentsOf: webp))
    #expect(!FileManager.default.fileExists(atPath: out.appendingPathExtension("photo").path(percentEncoded: false)))
}

/// A drone's photo says where it was in its own words too (drone-dji:GpsLatitude): taken out, the rest as it was
@Test func dronePhotosGoWithoutTheirPlace() throws {
    let dir = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: dir) }
    let plain = try #require(UIGraphicsImageRenderer(size: CGSize(width: 40, height: 30)).image { UIColor.red.setFill(); $0.fill(CGRect(x: 0, y: 0, width: 40, height: 30)) }.jpegData(compressionQuality: 0.9))
    for exif in ["", #"exif:GPSLatitude="35,41.1N""#] {
        let xmp = Data(("http://ns.adobe.com/xap/1.0/\0" + #"<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description rdf:about="" xmlns:exif="http://ns.adobe.com/exif/1.0/" xmlns:drone-dji="http://www.dji.com/drone-dji/1.0/" \#(exif) drone-dji:GpsLatitude="35.681236" drone-dji:GpsLongitude="139.76" drone-dji:FlightYawDegree="12.5"/></rdf:RDF></x:xmpmeta>"#).utf8)
        let photo = plain.prefix(2) + Data([0xff, 0xe1, UInt8((xmp.count + 2) >> 8), UInt8((xmp.count + 2) & 0xff)]) + xmp + plain.dropFirst(2)
        let from = dir.appending(path: "a.jpg"), to = dir.appending(path: UUID().uuidString)
        try photo.write(to: from)
        let sent = try #require(try withoutPlace(UploadFile(url: from, name: "a.jpg"), to: to), "it says where it was")
        let bytes = try Data(contentsOf: sent.url)
        #expect(sent.name == "a.jpg" && bytes.range(of: Data("35.681236".utf8)) == nil && bytes.range(of: Data("139.76".utf8)) == nil && bytes.range(of: Data("35,41".utf8)) == nil)
        #expect(bytes.range(of: Data("FlightYawDegree".utf8)) != nil, "the rest stays")
        #expect(bytes.suffix(200) == photo.suffix(200), "its pixels as they were")
    }
}

/// What closing the add sheet (or the share sheet) asks, as the page's upLeave
@Test func closingAsks() {
    #expect(askedToClose(sent: nil, changed: false) == nil)
    #expect(askedToClose(sent: nil, changed: true) == String(localized: "入力したものを捨てますか？"))
    #expect(askedToClose(sent: 0.4, changed: false) == String(localized: "送っている途中です。やめますか？"))
    #expect(askedToClose(sent: 1, changed: true) == String(localized: "もう送り終えています。閉じても、追加されることがあります。"))
}

/// A WebP (which ImageIO doesn't write) 1×1, turned (6), where it was taken in its EXIF chunk
private let placedWebP = Data(base64Encoded: "UklGRuwAAABXRUJQVlA4WAoAAAAIAAAAAAAAAAAAVlA4TA4AAAAvAAAAEAcQERGIiP4HAEVYSUa4AAAATU0AKgAAAAgAAwESAAMAAAABAAYAAIdpAAQAAAABAAAAMoglAAQAAAABAAAAUAAAAAAAAqACAAQAAAABAAAABKADAAQAAAABAAAAAwAAAAAABAABAAIAAAACTgAAAAACAAUAAAADAAAAhgADAAIAAAACRQAAAAAEAAUAAAADAAAAngAAAAAAAAAjAAAAAQAAACgAAAABAAASwAAAAGQAAACLAAAAAQAAAC0AAAABAAAOEAAAAGT/7Q==")!

/// A board names its files: one of them goes as it is, though its place can't be taken out without making it a JPEG;
/// an upload's goes as one. One that can't be made one either is left out, by name
@Test func boardPhotosKeepTheirNames() async throws {
    final class Seen: Transport, @unchecked Sendable {
        var body = Data()
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            body = r.httpBody ?? Data()
            return (Data(#"{"artifact":{"id":"a1","title":"T","entry":"b.canvas","version":1,"files":[],"versions":[]}}"#.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let dir = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: dir) }
    let f = UploadFile(url: dir.appending(path: "x"), name: "x.webp"), seen = Seen(), api = API(base: URL(string: "https://a.example")!, transport: seen)
    try placedWebP.write(to: f.url)
    _ = try await api.upload([f], as: .board(of: "a1", entry: "b.canvas", base: 1), key: "k") { _ in }
    #expect(seen.body.range(of: Data(#"filename="x.webp""#.utf8)) != nil && seen.body.range(of: placedWebP) != nil)
    _ = try await api.upload([f], as: .version(of: "a1"), key: "k") { _ in }
    #expect(seen.body.range(of: Data(#"filename="x.jpg""#.utf8)) != nil && seen.body.range(of: placedWebP) == nil)
    let e = #expect(throws: PlaceStays.self) { try withoutPlace(f, to: dir.appending(path: "none/x")) }
    #expect(e?.file == f && e?.localizedDescription.contains("x.webp") == true)
}

/// The answer's lines: text, then done or why
@Test func askEvents() {
    #expect(AskEvent(line: #"{"t":"こん"}"#) == .text("こん"))
    #expect(AskEvent(line: #"{"done":true}"#) == .done)
    #expect(AskEvent(line: #"{"error":"止めました"}"#) == .failed("止めました"))
    #expect(AskEvent(line: "not json") == nil)
    #expect(mmss(65.9) == "1:05")
}

/// What goes along with a question: the last 10 turns, within 40 KB
@Test func askHistoryIsBounded() {
    let many = (0..<15).map { AskTurn(q: "q\($0)", a: "a") }
    #expect(askHistory(many).map(\.q).first == "q5" && askHistory(many).count == 10)
    let big = (0..<5).map { AskTurn(q: "q\($0)", a: String(repeating: "x", count: 15_000)) }
    let h = askHistory(big)
    #expect(h.map(\.q) == ["q3", "q4"])
}

/// An answer streamed: its text in order; an error line ends it with the server's words
@Test func askStreams() async throws {
    struct Lines: Transport {
        let body: String
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let api = API(base: URL(string: "https://a.example")!, transport: Lines(body: "{\"t\":\"a\"}\n{\"t\":\"b\"}\n{\"done\":true}\n"))
    var got = ""
    for try await t in try await api.ask("x", version: 1, question: "?", history: [], at: nil) { got += t }
    #expect(got == "ab")
    let bad = API(base: URL(string: "https://a.example")!, transport: Lines(body: "{\"t\":\"a\"}\n{\"error\":\"だめ\"}\n"))
    do {
        for try await _ in try await bad.ask("x", version: 1, question: "?", history: [], at: 3) {}
        Issue.record("no error")
    } catch let e as APIError {
        #expect(e.message == "だめ")
    }
    let cut = API(base: URL(string: "https://a.example")!, transport: Lines(body: "{\"t\":\"a\"}\n"))
    await #expect(throws: APIError.self) { for try await _ in try await cut.ask("x", version: 1, question: "?", history: [], at: nil) {} }
}

/// Lines as the page compares them: the old line first, common ones kept, three around each change
@Test func lineDiffs() throws {
    let ops = try #require(lineDiff(["a", "b", "c"], ["a", "x", "c", "d"]))
    #expect(ops.map { "\($0.op.rawValue)\($0.text)" } == [" a", "-b", "+x", " c", "+d"])
    #expect(lineDiff([], ["n"])?.map(\.op) == [.new])
    #expect(lineDiff(["o"], [])?.map(\.op) == [.gone])
    #expect(lineDiff(Array(repeating: "x", count: 3000).enumerated().map { "\($0.offset)" }, Array(repeating: "y", count: 3000).enumerated().map { "y\($0.offset)" }) == nil)
    let long = (0..<20).map(String.init)
    var changed = long
    changed[10] = "ten"
    let rows = diffRows(try #require(lineDiff(long, changed)))
    #expect(rows.first == .skipped(7) && rows.last == .skipped(6)) // 3 kept before the gone line, 3 after the new one
    #expect(rows.count == 1 + 3 + 2 + 3 + 1)
}

/// A board the server wrote and the same board as the app writes it read alike; what isn't a board stays as it is
@Test func boardsDiffAsOneWriting() {
    let server = "{\n  \"edges\": [],\n  \"nodes\": [\n    {\n      \"height\": 120,\n      \"id\": \"a\",\n      \"text\": \"x\",\n      \"type\": \"text\",\n      \"width\": 260,\n      \"x\": 0,\n      \"y\": 0\n    }\n  ]\n}"
    let app = #"{"nodes":[{"type":"text","id":"a","x":0,"y":0,"width":260,"height":120,"text":"x"}],"edges":[]}"#
    #expect(boardWritten(server) == boardWritten(app))
    #expect(boardWritten("not { json") == "not { json")
}

@Test func diffFiles() throws {
    let d = try API.decoder.decode(DiffResponse.self, from: Data(#"{"from":1,"to":3,"files":[{"name":"a.html","status":"changed","size":10,"was_size":2000000},{"name":"b.md","status":"changed","size":5,"was_size":4},{"name":"c.png","status":"changed"},{"name":"n.txt","was":"o.txt","status":"same"}]}"#.utf8))
    #expect(d.files.map(\.comparable) == [false, true, false, false])
    #expect(d.files[3].was == "o.txt")
}

/// The list's query, as the server reads it: every tag, none for what's not narrowed, and each value escaped (Go
/// reads a "+" as a space)
@Test func listQuery() {
    let api = API(base: URL(string: "https://a.example")!)
    func q(_ f: Filter, after: String? = nil) -> String { api.url("api/artifacts", items: f.items(after: after, limit: 50)).query(percentEncoded: true) ?? "" }
    #expect(q(Filter()) == "limit=50&status=inbox")
    #expect(q(Filter(shelf: .kept)) == "limit=50&status=kept")
    #expect(q(Filter(shelf: .done, project: Filter.noProject, device: "mac", tags: ["c++", "図解"], query: " a&b "), after: "2026-12-07T00:00:00Z a1")
        == "limit=50&status=done&project=%0A&device=mac&tag=c%2B%2B&tag=%E5%9B%B3%E8%A7%A3&q=a%26b&after=2026-12-07T00%3A00%3A00Z%20a1")
}

/// Pages follow one another (a row twice is kept once); a page asked for an older filter is dropped
@MainActor @Test func paging() async {
    final class Pages: Transport, @unchecked Sendable {
        var asked: [String] = []
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            let q = r.url?.query() ?? ""
            asked.append(q)
            func row(_ id: String) -> String { #"{"id":"\#(id)","title":"\#(id)","entry":"i.html","version":1,"updated":"2026-12-07T00:00:00Z"}"# }
            let rows = q.contains("after=") ? [row("b"), row("c")] : q.contains("status=done") ? [row("d")] : [row("a"), row("b")]
            let next = q.contains("after=") || q.contains("status=done") ? #","next":"""# : #","next":"t b""# // the last: "", as the server
            let body = #"{"files_url":"https://f.example","artifacts":[\#(rows.joined(separator: ","))]\#(next)}"#
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let t = Pages()
    let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: t))
    await lib.load(Filter())
    #expect(lib.rows.map(\.id) == ["a", "b"] && lib.next == "t b")
    await lib.loadMore()
    #expect(lib.rows.map(\.id) == ["a", "b", "c"] && lib.next == nil)
    await lib.loadMore() // all read: nothing asked
    #expect(t.asked.count == 2)
    await lib.load(Filter(shelf: .done))
    #expect(lib.rows.map(\.id) == ["d"] && lib.shown == Filter(shelf: .done))
}

/// Marking one done sends the version seen, and takes it off the list shown at once (the list read again after
/// it fails here); a search keeps it, marked
@MainActor @Test func markingDone() async throws {
    final class Server: Transport, @unchecked Sendable {
        var patched: URLRequest?
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            var body = #"{"files_url":"https://f.example","artifacts":[{"id":"a","title":"a","entry":"i.html","version":2,"updated":"2026-12-07T00:00:00Z"}]}"#
            if r.httpMethod == "PATCH" {
                patched = r
                body = #"{"artifact":{"id":"a","title":"a","entry":"i.html","version":2,"versions":[],"done":true}}"#
            } else if patched != nil {
                throw URLError(.notConnectedToInternet)
            }
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    for (f, kept) in [(Filter(), false), (Filter(query: "a"), true)] {
        let server = Server()
        let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: server))
        await lib.load(f)
        try await lib.markDone("a", latest: seen(2), done: true)
        let p = try #require(server.patched)
        #expect(p.url?.path() == "/api/artifacts/a/done" && p.httpMethod == "PATCH" && p.value(forHTTPHeaderField: "Artitail-App") == API.build)
        #expect(try JSONSerialization.jsonObject(with: p.httpBody ?? Data()) as? [String: AnyHashable] == ["done": true, "latest": 2])
        #expect(lib.rows.map(\.id) == (kept ? ["a"] : []) && lib.details["a"]?.done == true)
        if kept { #expect(lib.rows[0].done == true) }
    }
}

/// An artifact is in one place: kept, it is off the list shown at once (the list read again after it fails here), and
/// off the kept ones' as it goes back or is done; a search in the inbox keeps it, marked
@MainActor @Test func keeping() async throws {
    final class Server: Transport, @unchecked Sendable {
        var patched: URLRequest?, was = "", now = ""
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            var body = #"{"files_url":"https://f.example","artifacts":[{"id":"a","title":"a","entry":"i.html","version":2,"updated":"2026-12-07T00:00:00Z"\#(was)}]}"#
            if r.httpMethod == "PATCH" {
                patched = r
                body = #"{"artifact":{"id":"a","title":"a","entry":"i.html","version":2,"versions":[]\#(now)}}"#
            } else if patched != nil {
                throw URLError(.notConnectedToInternet)
            }
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let kept = #","kept":true"#, done = #","done":true"#
    for (f, was, now, stays) in [(Filter(), "", kept, false), (Filter(query: "a"), "", kept, true), (Filter(shelf: .kept), kept, "", false), (Filter(shelf: .kept), kept, done, false),
                                 (Filter(shelf: .done), done, kept, false)] {
        let server = Server()
        server.was = was
        server.now = now
        let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: server))
        await lib.load(f)
        #expect(lib.rows.first?.shelf == Shelf(done: was == done, kept: was == kept))
        if now == done { try await lib.markDone("a", latest: seen(2), done: true) } else { try await lib.keep("a", now == kept) }
        let p = try #require(server.patched)
        if now != done {
            #expect(p.url?.path() == "/api/artifacts/a/kept" && p.httpMethod == "PATCH" && p.value(forHTTPHeaderField: "Artitail-App") == API.build)
            #expect(try JSONSerialization.jsonObject(with: p.httpBody ?? Data()) as? [String: AnyHashable] == ["kept": now == kept])
        }
        #expect(lib.rows.map(\.id) == (stays ? ["a"] : []) && lib.details["a"]?.shelf == Shelf(done: now == done, kept: now == kept), "\(f.shelf) \(now)")
        if stays { #expect(lib.rows[0].shelf == .kept) }
    }
}

/// A server with the three places, as internal/server/list.go: what each has, the unread kept, moves and reads
private final class Places: Transport, @unchecked Sendable {
    struct Item { var id: String, shelf = Shelf.inbox, unread = false }
    var items: [Item], cut = false // cut: nothing answered after a move
    var silent = false, unanswered = 0 // silent: an artifact asked for by itself isn't
    var asks = false, latest = 2 // asks: Ask AI is on; latest: the newest version, of as many as from 2
    private(set) var asked = ""
    private var moved = false
    init(_ items: [Item]) { self.items = items }
    func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
        asked += (r.url?.absoluteString ?? "") + "\n"
        if cut, moved { throw URLError(.notConnectedToInternet) }
        let c = URLComponents(url: r.url!, resolvingAgainstBaseURL: false)!, parts = c.path.split(separator: "/").map(String.init)
        func q(_ n: String) -> String { c.queryItems?.first { $0.name == n }?.value ?? "" }
        func fields(_ a: Item) -> String { #""id":"\#(a.id)","title":"\#(a.id)","entry":"i.html","version":\#(latest),"updated":"2026-12-07T00:00:00Z""# + (a.shelf == .inbox ? "" : #","\#(a.shelf.rawValue)":true"#) }
        func json(_ s: String) -> (Data, HTTPURLResponse) { (Data(s.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!) }
        if c.path == "/api/ask" { return json(#"{"on":\#(asks),"available":\#(asks),"owner":true}"#) }
        guard parts.count > 2 else {
            let rows = items.filter { $0.shelf.rawValue == q("status") || q("status") == "inbox" && !q("q").isEmpty }
            let kept = items.filter { $0.shelf == .kept }
            return json(#"{"files_url":"https://f.example","artifacts":[\#(rows.map { "{" + fields($0) + ($0.unread ? #","unread":true}"# : "}") }.joined(separator: ","))],"facets":{"all":\#(rows.count),"projects":[],"no_project":0,"devices":[],"tags":[],"open":\#(items.count { $0.shelf != .done }),"done":\#(items.count { $0.shelf == .done }),"kept":\#(kept.count),"kept_unread":\#(kept.count(where: \.unread))}}"#)
        }
        if silent { unanswered += 1; throw URLError(.timedOut) }
        guard let i = items.firstIndex(where: { $0.id == parts[2] }) else { return (Data("no".utf8), HTTPURLResponse(url: r.url!, statusCode: 404, httpVersion: nil, headerFields: nil)!) }
        let body = r.httpBody.flatMap { try? JSONSerialization.jsonObject(with: $0) } as? [String: Any] ?? [:]
        if parts.count > 3 {
            if parts[3] == "seen" { items[i].unread = body["unread"] as? Bool ?? false } else {
                let to = Shelf(rawValue: parts[3])!
                if body[parts[3]] as? Bool == true { items[i].shelf = to } else if items[i].shelf == to { items[i].shelf = .inbox }
                moved = true
            }
        }
        return json(#"{"artifact":{\#(fields(items[i])),"versions":[\#((2...latest).map { #"{"version":\#($0),"entry":"i.html","files":["i.html"],"created":"2026-12-07T00:00:00Z"}"# }.joined(separator: ","))]},"unread":\#(items[i].unread)}"#)
    }
    @MainActor func library(_ f: Filter = Filter()) async -> Library {
        let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: self))
        lib.takeOff = { _ in }
        lib.delivered = { [] }
        await lib.load(f)
        await lib.refresh()
        await lib.tidying?.value
        return lib
    }
}

/// Waits for what, 10 s at most
@MainActor private func until(_ what: () -> Bool, _ at: SourceLocation = #_sourceLocation) async throws {
    for _ in 0..<200 { if what() { return }; try await Task.sleep(for: .milliseconds(50)) }
    Issue.record("never came", sourceLocation: at)
}

/// From each place to each other, the places counted again after it; asked not to (the cards), they aren't
@MainActor @Test func movesBetweenPlaces() async throws {
    for from in Shelf.allCases { for to in Shelf.allCases where to != from { for again in [true, false] {
        let server = Places([.init(id: "a", shelf: from)]), lib = await server.library(Filter(shelf: from))
        #expect(lib.rows.map(\.id) == ["a"] && lib.facets.count(from) == 1)
        try await lib.move("a", from: from, to: to, latest: .row(lib.rows[0]), refresh: again)
        #expect(server.items[0].shelf == to && lib.rows.isEmpty && lib.facets.count(to) == (again ? 1 : 0), "\(from) \(to) \(again)")
    } } }
    // Found by a search in a place, and moved out of it: off it too, though the list isn't read again
    for (at, stays) in [(Shelf.inbox, true), (.kept, false)] {
        let server = Places([.init(id: "a", shelf: at)])
        server.cut = true
        let lib = await server.library(Filter(shelf: at, query: "a"))
        try await lib.move("a", from: at, to: .done, latest: .row(lib.rows[0]))
        #expect(lib.rows.map(\.shelf) == (stays ? [.done] : []))
    }
}

/// Reading a kept one, on its page or from the list, counts the unread among them again; moved on another device, the
/// one open says so
@MainActor @Test func keptReadAndMovedElsewhere() async throws {
    let server = Places([.init(id: "a", shelf: .kept, unread: true)]), lib = await server.library(Filter(shelf: .kept))
    #expect(lib.facets.keptUnread == 1)
    await lib.open("a")
    #expect(await lib.seen("a", version: 2))
    try await until { lib.facets.keptUnread == 0 }
    try await lib.setRead(lib.rows[0], read: false)
    #expect(lib.facets.keptUnread == 1)
    try await lib.setRead(lib.rows[0], read: true)
    #expect(lib.facets.keptUnread == 0)
    await lib.load(Filter(query: "a"))
    server.items[0].shelf = .done
    await lib.refresh()
    #expect(lib.details["a"]?.shelf == .done)
}

/// The notification of one read on another device goes as the list is read, of one the list hasn't too (kept, say);
/// of one still unread, or not told of, nothing is asked
@MainActor @Test func notificationsOfTheKept() async {
    let a = "aaaaaaaaaaaa", b = "bbbbbbbbbbbb", c = "cccccccccccc"
    let gone = "dddddddddddd"
    let server = Places([.init(id: a), .init(id: b, shelf: .kept), .init(id: c, shelf: .kept, unread: true)]), lib = await server.library()
    var off: [[String: Int]] = []
    lib.takeOff = { off.append($0) }
    lib.delivered = { [a, b, c, gone, "../export"] }
    await lib.refresh()
    await lib.tidying?.value
    #expect(off == [[a: 2, b: 2, gone: .max]] && !server.asked.contains("export"))

    // No answer to one: the others aren't waited for in turn
    server.silent = true
    lib.delivered = { ["eeeeeeeeeeee", "ffffffffffff", gone] }
    await lib.refresh()
    await lib.tidying?.value
    #expect(server.unanswered == 1)
}

/// 完了 is over once the server has answered: the notifications are put right after it, however many there are to ask about
@MainActor @Test func aWriteDoesNotWaitForTheNotifications() async throws {
    let server = Places([.init(id: "a")]), lib = await server.library()
    var asked: CheckedContinuation<Void, Never>?, off = 0
    lib.takeOff = { _ in off += 1 }
    lib.delivered = { await withCheckedContinuation { asked = $0 }; return ["bbbbbbbbbbbb"] } // no word till the write is over
    let row = lib.rows[0]
    var over = false
    Task { try await lib.move("a", from: .inbox, to: .done, latest: .row(row)); over = true }
    try await until { over && asked != nil }
    #expect(lib.rows.isEmpty && off == 1) // its own, at once
    asked?.resume()
    try await until { off == 2 }
}

/// What VoiceOver goes through in a view
@MainActor private func heard(_ o: NSObject) -> [NSObject] {
    if o.isAccessibilityElement { return [o] }
    var inside = o.accessibilityElements as? [NSObject] ?? []
    if inside.isEmpty, case let n = o.accessibilityElementCount(), n != NSNotFound { inside = (0..<n).compactMap { o.accessibilityElement(at: $0) as? NSObject } }
    if inside.isEmpty { inside = (o as? UIView)?.subviews ?? [] }
    return inside.flatMap(heard)
}

/// SwiftUI says nothing to anyone till an assistive technology is on: on a new simulator (CI's) none has been
@MainActor private func speak() throws {
    let lib = "/usr/lib/libAccessibility.dylib", root = ProcessInfo.processInfo.environment["IPHONE_SIMULATOR_ROOT"] ?? ""
    let on = try #require(dlsym(try #require(dlopen(lib, RTLD_NOW) ?? dlopen(root + lib, RTLD_NOW)), "_AXSSetAutomationEnabled"))
    unsafeBitCast(on, to: (@convention(c) (Int32) -> Void).self)(1)
}

/// VoiceOver says each place, how many are in it and how many of the kept are unread, before the filters under them
@MainActor @Test func placesSpoken() async throws {
    struct Host: View {
        @State var selected: Row.ID?
        @State var digesting = false
        @Namespace var zoom
        let library: Library
        var body: some View { NavigationStack { ListView(selected: $selected, digesting: $digesting, zoom: zoom) }.environment(library) }
    }
    func spoken(_ o: NSObject) -> [(String, Bool, CGRect)] { heard(o).map { ($0.accessibilityLabel ?? "", $0.accessibilityTraits.contains(.selected), $0.accessibilityFrame) } }
    try speak()
    let library = await Places([.init(id: "a"), .init(id: "b", shelf: .kept, unread: true), .init(id: "c", shelf: .kept)]).library()
    let window = UIWindow(windowScene: try #require(UIApplication.shared.connectedScenes.first as? UIWindowScene))
    window.frame = CGRect(x: 0, y: 0, width: 393, height: 700)
    window.rootViewController = UIHostingController(rootView: Host(library: library))
    window.isHidden = false
    defer { window.isHidden = true }
    let kept = String(localized: "\(Shelf.kept.label) \(2)、未読 \(1)"), project = String(localized: "プロジェクト")
    try await until { spoken(window).contains { $0.0 == kept } }
    let said = spoken(window)
    let at = [Shelf.inbox.label + " 1", kept, Shelf.done.label + " 0", project].map { w in said.firstIndex { $0.0 == w } ?? -1 }
    #expect(at == at.sorted() && !at.contains(-1), "\(said)")
    #expect(said.filter(\.1).map(\.0) == [Shelf.inbox.label + " 1"])
    guard !at.contains(-1) else { return }
    for i in at.prefix(3) { #expect((30...50).contains(said[i].2.height) && said[i].2.width > 60 && !said[i].2.insetBy(dx: 1, dy: 1).intersects(said[at[3]].2), "a touch finds each where it is: \(said[i])") }
}

/// 完了 is one tap away on an iPhone with every button the artifact can have: none of them in the menu the system makes
/// of those that don't fit. Under the digest's card, whose own is in the bar below, it isn't there
@MainActor @Test(arguments: [false, true]) func doneAtOnce(carded: Bool) async throws {
    struct Host: View {
        @State var place: Place?
        let library: Library, carded: Bool
        var body: some View {
            NavigationStack(path: .constant(["a"])) {
                Text(verbatim: "").navigationTitle(Text(verbatim: "ArtiTail"))
                    .navigationDestination(for: String.self) { ArtifactView(id: $0, place: $place, select: { _ in }, carded: carded) }
            }
            .environment(library).environment(Server(defaults: UserDefaults(suiteName: "done")!, share: { _ in }))
        }
    }
    try speak()
    let server = Places([.init(id: "a")])
    (server.asks, server.latest) = (true, 11)
    let library = await server.library()
    let window = UIWindow(windowScene: try #require(UIApplication.shared.connectedScenes.first as? UIWindowScene))
    window.frame = CGRect(x: 0, y: 0, width: 393, height: 852)
    window.rootViewController = UIHostingController(rootView: Host(library: library, carded: carded))
    window.isHidden = false
    defer { window.isHidden = true }
    func button(_ name: String) -> NSObject? { heard(window).first { $0.accessibilityLabel == name } }
    let done = String(localized: "完了にする"), undo = String(localized: "完了を外す")
    let others = [String(localized: "版 v\(11)"), String(localized: "AI に聞く"), String(localized: "コメント"), String(localized: "その他")]
    func bar() -> [Int] { (others + [done]).map { n in heard(window).count { $0.accessibilityLabel == n } } } // in any order: on the Duo they are at the side
    let once = [1, 1, 1, 1, carded ? 0 : 1]
    try await until { bar() == once }
    #expect(bar() == once, "\(heard(window).map { $0.accessibilityLabel ?? "" })")
    guard !carded else { return }
    let b = try #require(button(done) as? UIControl)
    #expect(!b.accessibilityTraits.contains(.selected)) // as a check mark's image can be: it isn't done
    b.sendActions(for: .primaryActionTriggered) // accessibilityActivate does nothing on a bar's own button
    try await until { library.details["a"]?.done == true && button(undo) != nil }
}

/// Another place's list is shown from its first row, however far down the one before was; read again, it stays where it is
@MainActor @Test func anotherListFromItsTop() async throws {
    struct Host: View {
        @State var selected: Row.ID?
        @State var digesting = false
        @Namespace var zoom
        let library: Library
        var body: some View { NavigationStack { ListView(selected: $selected, digesting: $digesting, zoom: zoom) }.environment(library) }
    }
    func list(_ v: UIView) -> UICollectionView? { v as? UICollectionView ?? v.subviews.lazy.compactMap(list).first }
    try speak()
    let library = await Places((0..<80).map { .init(id: "r\($0)", shelf: $0 < 40 ? .inbox : .done) }).library()
    let window = UIWindow(windowScene: try #require(UIApplication.shared.connectedScenes.first as? UIWindowScene))
    window.frame = CGRect(x: 0, y: 0, width: 393, height: 700)
    window.rootViewController = UIHostingController(rootView: Host(library: library))
    window.isHidden = false
    defer { window.isHidden = true }
    func down() -> CGFloat { list(window).map { $0.contentOffset.y + $0.adjustedContentInset.top } ?? -1 }
    try await until { (list(window)?.contentSize.height ?? 0) > 2000 }
    list(window)?.setContentOffset(CGPoint(x: 0, y: 1200), animated: false)
    await library.refresh()
    try await Task.sleep(for: .milliseconds(300))
    #expect(down() > 1000, "read again: where it was")
    func done() -> NSObject? { heard(window).first { $0.accessibilityLabel == Shelf.done.label + " 40" } }
    try await until { done() != nil }
    _ = done()?.accessibilityActivate()
    try await until { library.shown?.shelf == .done }
    try await until { down() < 1 && (list(window)?.contentSize.height ?? 0) > 2000 }
}

/// How many are in each place, as the server counts them; one from before 0.108 has no place for the kept, and what
/// it calls open is the inbox
@Test func placesCounted() throws {
    let now = try API.decoder.decode(Facets.self, from: Data(#"{"all":3,"projects":[],"no_project":3,"devices":[],"tags":[],"open":5,"done":7,"kept":2,"kept_unread":1}"#.utf8))
    #expect(Shelf.allCases.map(now.count) == [3, 2, 7] && now.keptUnread == 1)
    let before = try API.decoder.decode(Facets.self, from: Data(#"{"all":3,"projects":[],"no_project":3,"devices":[],"tags":[],"open":5,"done":7}"#.utf8))
    #expect(Shelf.allCases.map(before.count) == [5, 0, 7] && before.kept == nil && before.keptUnread == nil)
}

/// The add and edit sheets offer the names of every place, and take a tag typed in another case as one there; the
/// pickers count the place shown's. A server that doesn't send them: those it has
@MainActor @Test(arguments: [true, false]) func namesOfEveryPlace(sent: Bool) async throws {
    struct One: Transport {
        let every: String
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            let body = #"{"files_url":"https://f.example","artifacts":[],"total":0,"facets":{"all":0,"projects":[{"name":"Here","n":1}],"no_project":0,"devices":[],"tags":[{"name":"a","n":1}],"open":0,"done":2\#(every)}}"#
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let every = sent ? #","all_projects":[{"name":"Kept","n":1}],"all_tags":[{"name":"ZReport","n":2},{"name":"a","n":1}]"# : ""
    let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: One(every: every)))
    await lib.load(Filter())
    #expect(lib.projects == (sent ? ["Kept"] : ["Here"]) && lib.tags() == (sent ? ["ZReport", "a"] : ["a"]))
    #expect(lib.facets.projects.map(\.name) == ["Here"])
    #expect(EditSheet.tags("zreport", was: nil, known: lib.tags()) == [sent ? "ZReport" : "zreport"])
    // Its own, which no other has (known when every place is counted), spelled anew; one others have too stays theirs
    #expect(EditSheet.tags("A", was: ["a"], known: lib.tags(own: ["a"])) == (sent ? ["A"] : nil))
    #expect(EditSheet.tags("zreport", was: ["ZReport"], known: lib.tags(own: ["ZReport"])) == (sent ? nil : ["zreport"]))
}

/// The version a page shows and why, as links, the menu, new versions and players come and go; what is read, and what
/// 完了 and deleting all of it are up to (the server refuses a newer one than that)
@Test func viewStates() {
    struct Case { let what: String; var act: (inout ViewState) -> Void = { _ in }; let home: Int; var latest: Int? = nil; var versions = [1, 2, 3, 4]; var holding = false; let shown: Int; let why: ViewState.Why; let upTo: Int }
    let rows = [
        Case(what: "opened", home: 3, shown: 3, why: .latest, upTo: 3),
        Case(what: "a newer one comes, the one drawn not playing", act: { $0.drew(3) }, home: 4, shown: 4, why: .latest, upTo: 4),
        Case(what: "a newer one comes, the one drawn playing: it plays on", act: { $0.drew(3) }, home: 4, holding: true, shown: 3, why: .playing, upTo: 3),
        Case(what: "a newer one comes, its page written in: it stays", act: { $0.drew(3); $0.wrote(in: 3); $0.drew(3) }, home: 4, shown: 3, why: .playing, upTo: 3),
        Case(what: "written in, then the latest opened (開く)", act: { $0.drew(3); $0.wrote(in: 3); $0.pick(nil, by: .menu, home: 4, latest: 4) }, home: 5, shown: 5, why: .latest, upTo: 5),
        Case(what: "written in the one before: not this one", act: { $0.drew(2); $0.wrote(in: 2); $0.drew(3); $0.wrote(in: 2) }, home: 4, shown: 4, why: .latest, upTo: 4),
        Case(what: "playing, its version deleted meanwhile", act: { $0.drew(3) }, home: 4, versions: [1, 2, 4], holding: true, shown: 4, why: .latest, upTo: 4),
        Case(what: "a link to the version drawn, playing (#184)", act: { $0.drew(3); $0.pick(3, by: .link, home: 3, latest: 3) }, home: 4, holding: true, shown: 3, why: .playing, upTo: 3),
        Case(what: "the menu's, the same", act: { $0.drew(3); $0.pick(3, by: .menu, home: 3, latest: 3) }, home: 4, holding: true, shown: 3, why: .playing, upTo: 3),
        Case(what: "a link to an older one", act: { $0.pick(2, by: .link, home: 3, latest: 3) }, home: 3, shown: 2, why: .link, upTo: 3),
        Case(what: "a link's, a newer one come since: unseen, not done with it", act: { $0.pick(2, by: .link, home: 3, latest: 3) }, home: 4, holding: true, shown: 2, why: .link, upTo: 3),
        Case(what: "the menu's older one", act: { $0.pick(2, by: .menu, home: 3, latest: 3) }, home: 3, shown: 2, why: .menu, upTo: 3),
        Case(what: "the one picked, deleted", act: { $0.pick(2, by: .menu, home: 3, latest: 3) }, home: 3, versions: [1, 3], shown: 3, why: .latest, upTo: 3),
        Case(what: "the latest picked, from one held", act: { $0.drew(3); $0.pick(4, by: .menu, home: 4, latest: 4) }, home: 4, holding: true, shown: 4, why: .latest, upTo: 4),
        Case(what: "the latest opened, from one held (開く)", act: { $0.drew(3); $0.pick(nil, by: .menu, home: 4, latest: 4) }, home: 4, holding: true, shown: 4, why: .latest, upTo: 4),
        Case(what: "a draft's board under a page: as the latest", act: { $0.drew(2) }, home: 2, latest: 3, shown: 2, why: .latest, upTo: 3),
    ]
    for r in rows {
        var v = ViewState()
        r.act(&v)
        let s = v.shown(home: r.home, versions: r.versions, holding: r.holding)
        #expect(s.version == r.shown && s.why == r.why && v.upTo(s, latest: r.latest ?? r.home).version == r.upTo, "\(r.what)")
    }
    #expect(ViewState.read(3, latest: 3, looked: true) == 3)
    #expect(ViewState.read(3, latest: 3, looked: false) == nil, "the digest's cards over it (#217), or the app away")
    #expect(ViewState.read(2, latest: 3, looked: true) == nil, "an older one")
    #expect(Seen.card(row(2), page: nil).version == 2, "its page not opened: the card's")
    #expect(Seen.card(row(2), page: seen(3)).version == 3, "its page showed a newer one (read elsewhere already, so not said seen here)")
    #expect(Seen.card(row(2), page: seen(1)).version == 1, "its page held v1 as v2 came")
}

private func row(_ v: Int) -> Row { Row(id: "a", title: "a", entry: "i.html", version: v, updated: .now) }
private func seen(_ v: Int) -> Seen { .row(row(v)) }

/// What 完了 and deleting are up to, as the page tells it (03-view.js viewOf): the same cases, from the same file
@Test func viewStatesAsThePage() throws {
    struct Case: Decodable { let what: String; let picked: [Int]?; let drawn, home, latest: Int; let versions: [Int]; let holding: Bool; let shown, upTo: Int }
    let file = URL(filePath: #filePath).appending(path: "../../../internal/server/testdata/views.json").standardized
    let cases = try JSONDecoder().decode([Case].self, from: Data(contentsOf: file))
    #expect(cases.count > 6)
    for c in cases {
        var v = ViewState()
        if c.drawn > 0 { v.drew(c.drawn) }
        if let p = c.picked { v.pick(p[0], by: .link, home: p[1], latest: p[1]) }
        let s = v.shown(home: c.home, versions: c.versions, holding: c.holding)
        #expect(s.version == c.shown && v.upTo(s, latest: c.latest).version == c.upTo, "\(c.what)")
    }
}

/// The owner's unread one, opened at its latest: said seen once, and read at once; a list read before the server
/// heard of it (still unread there) doesn't bring the dot back
@MainActor @Test func seenOnce() async throws {
    final class Server: Transport, @unchecked Sendable {
        var seen: [URLRequest] = [], unread = true
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            let row = #"{"id":"a","title":"a","entry":"i.html","version":2,"updated":"2026-12-07T00:00:00Z","unread":\#(unread)}"#
            var body = #"{"files_url":"https://f.example","artifacts":[\#(row)]}"#
            if r.url?.path() == "/api/artifacts/a" {
                body = #"{"artifact":{"id":"a","title":"a","entry":"i.html","version":2,"versions":[]},"unread":true}"#
            } else if r.httpMethod == "POST" {
                seen.append(r)
                return (Data(), HTTPURLResponse(url: r.url!, statusCode: 204, httpVersion: nil, headerFields: nil)!)
            }
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let server = Server()
    let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: server))
    await lib.load(Filter())
    #expect(lib.rows.first?.unread == true)
    await lib.seen("a", version: 2) // not opened yet: nothing said
    #expect(server.seen.isEmpty)
    await lib.open("a")
    #expect(lib.unread.contains("a"))
    await lib.seen("a", version: 1) // an older version shown
    await lib.seen("a", version: 2)
    await lib.seen("a", version: 2)
    let p = try #require(server.seen.first)
    #expect(server.seen.count == 1 && p.url?.path() == "/api/artifacts/a/seen" && p.value(forHTTPHeaderField: "Artitail-App") == API.build)
    #expect(try JSONSerialization.jsonObject(with: p.httpBody ?? Data()) as? [String: AnyHashable] == ["version": 2])
    #expect(lib.rows.first?.unread == nil && !lib.unread.contains("a"))
    await lib.refresh() // the server still says unread
    #expect(lib.rows.first?.unread == nil && !lib.unread.contains("a"))

    // The server says it is read, then that it isn't (未読に戻す, on another device): unread here too
    server.unread = false; await lib.refresh()
    server.unread = true; await lib.refresh()
    #expect(lib.rows.first?.unread == true)
    #expect(!(await lib.seen("a", version: 2)), "read here before that: not said again by itself")
    await lib.open("a")
    #expect(await lib.seen("a", version: 2))
    #expect(server.seen.count == 2)
    server.seen.removeLast()

    // Unread again from the list: it stays so beside it, read again when opened again
    try await lib.setRead(try #require(lib.rows.first), read: false)
    #expect(try JSONSerialization.jsonObject(with: server.seen.last?.httpBody ?? Data()) as? [String: AnyHashable] == ["version": 2, "unread": true])
    await lib.refresh()
    #expect(lib.rows.first?.unread == true)
    await lib.seen("a", version: 2)
    #expect(server.seen.count == 2)
    await lib.open("a")
    await lib.seen("a", version: 2)
    #expect(server.seen.count == 3 && lib.rows.first?.unread == nil)
}

/// A page an agent put over a whiteboard or a board with a draft: the draft's version is shown, as on the page. What the
/// whiteboard's page says of its draft is kept for the next launch, and let go of once the version it became is read
/// Answers each request when told to
private final class LateAnswer: Transport, @unchecked Sendable {
    private let lock = NSLock()
    private var waiting: [CheckedContinuation<Void, Never>] = []
    var asked: Int { lock.withLock { waiting.count } }
    func answer(_ i: Int) { lock.withLock { waiting[i] }.resume() }
    func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
        await withCheckedContinuation { c in lock.withLock { waiting.append(c) } }
        return (Data(#"{"artifact":{"id":"a","title":"a","entry":"w.ink","version":4,"versions":[]}}"#.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
    }
}

@MainActor @Test func draftUnderAPage() async throws {
    final class Server: Transport, @unchecked Sendable {
        var asked = 0
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            asked += 1
            return (Data(#"{"artifact":{"id":"a","title":"a","entry":"w.ink","version":4,"versions":[]}}"#.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    func art(_ entries: String...) -> Artifact {
        Artifact(id: "a", title: "a", entry: entries.last!, version: entries.count, versions: entries.enumerated().map { VersionInfo(version: $0 + 1, entry: $1, files: [$1], created: .now) })
    }
    let ink = { InkDraft(base: $0, entry: "w.ink") }, board = BoardDraft(base: 1, name: "b.canvas", board: Board())
    for (a, b, i, want) in [(art("w.ink", "w.ink", "i.html"), nil, ink(1), 1), (art("w.ink", "w.ink", "i.html"), nil, ink(9), 2), (art("w.ink", "i.html"), nil, nil, 2), (art("w.ink", "w.ink"), nil, ink(1), 2),
                            (art("i.html", "p.pdf"), nil, ink(1), 2), (art("b.canvas", "i.html"), board, nil, 1), (art("b.canvas", "b.canvas"), board, nil, 2)] as [(Artifact, BoardDraft?, InkDraft?, Int)] {
        #expect(ViewState.home(a, board: b, ink: i) == want, "\(a.versions.map(\.entry)) \(String(describing: i))")
    }
    // The page over it is said beside a whiteboard's draft (not a board's: it says so itself), and opened from there
    var v = ViewState()
    let a = art("w.ink", "i.html"), s = v.shown(home: 1, versions: [1, 2], holding: false)
    #expect(v.beside(s, a.versions[0], latest: 2) && !v.beside(s, art("b.canvas", "i.html").versions[0], latest: 2) && !v.beside(s, a.versions[0], latest: 1))
    v.pick(2, by: .menu, home: 1, latest: 2)
    #expect(v.shown(home: 1, versions: [1, 2], holding: false).version == 2)
    v.pick(1, by: .menu, home: 1, latest: 2)
    #expect(v.beside(v.shown(home: 1, versions: [1, 2], holding: false), a.versions[0], latest: 2)) // back on the draft
    let dir = FileManager.default.temporaryDirectory.appending(path: "ink-\(UUID().uuidString)"), file = dir.appending(path: "a.json")
    defer { try? FileManager.default.removeItem(at: dir) }
    let server = Server(), api = API(base: URL(string: "https://a.example")!, transport: server)
    let lib = Library(api: api, drafts: file)
    await lib.ink("a", draft: nil) // none, and none known: nothing to do
    #expect(server.asked == 0)
    await lib.ink("a", draft: ink(1))
    #expect(Library(api: api, drafts: file).inkDrafts == ["a": ink(1)])
    // Saved: the page says so just after, read too, and that answer comes later: the version saved is known by then all the same
    let late = LateAnswer(), slow = Library(api: API(base: URL(string: "https://a.example")!, transport: late))
    await slow.ink("a", draft: ink(1))
    let none = Task { await slow.ink("a", draft: nil) }
    while late.asked < 1 { await Task.yield() }
    let saved = Task { await slow.open("a") }
    while late.asked < 2 { await Task.yield() }
    late.answer(0)
    await none.value
    #expect(slow.inkDrafts.isEmpty && slow.details["a"]?.version == 4)
    late.answer(1)
    _ = await saved.value
    await lib.ink("a", draft: nil)
    #expect(server.asked == 1 && lib.details["a"]?.version == 4 && lib.inkDrafts.isEmpty && Library(api: api, drafts: file).inkDrafts.isEmpty)
}

/// An artifact on the screen is read again though the list (narrowed) doesn't have it; gone back before it came: no failure left to be shown the next time
@MainActor @Test func shownReadAgain() async throws {
    final class Server: Transport, @unchecked Sendable {
        var version = 1, gone = false, fails: URLError.Code?
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            var body = #"{"files_url":"https://f.example","artifacts":[]}"#
            if r.url?.path() == "/api/artifacts/a" {
                if let fails { throw URLError(fails) }
                if gone { return (Data(), HTTPURLResponse(url: r.url!, statusCode: 404, httpVersion: nil, headerFields: nil)!) }
                body = #"{"artifact":{"id":"a","title":"a","entry":"i.html","version":\#(version),"versions":[]}}"#
            }
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let server = Server()
    let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: server))
    server.fails = .cancelled
    await lib.open("a")
    #expect(lib.detailErrors.isEmpty)
    server.fails = .notConnectedToInternet
    await lib.open("a")
    #expect(lib.detailErrors["a"] != nil)
    server.fails = nil
    await lib.open("a")
    #expect(lib.detailErrors.isEmpty)
    server.version = 2
    let n = lib.refreshes
    await lib.refresh()
    #expect(lib.refreshes == n + 1 && lib.details["a"]?.version == 1)
    await lib.reopen("a") // as the view shown does
    #expect(lib.details["a"]?.version == 2)
    server.gone = true // deleted elsewhere: what is on the screen stays, till opened again
    await lib.reopen("a")
    #expect(lib.details["a"]?.version == 2 && lib.gone.isEmpty)
    await lib.open("a")
    #expect(lib.details["a"] == nil && lib.gone == ["a"])
}

/// An artifact found deleted, put back from the trash: it is read again where it is shown, and in the list. What was
/// being written on it stays till it is removed for good
@MainActor @Test func backFromTheTrash() async throws {
    final class Server: Transport, @unchecked Sendable {
        var deleted = true, purged = false, asked: [String] = []
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            let path = r.url!.path(), row = #"{"id":"a","title":"題","entry":"i.html","version":2,"updated":"2026-12-01T00:00:00Z"}"#
            var (body, code) = (#"{"files_url":"https://f.example","artifacts":[\#(deleted ? "" : row)]}"#, 200)
            if path.hasPrefix("/api/trash") {
                asked.append("\(r.httpMethod!) \(path) \(r.value(forHTTPHeaderField: "Content-Type") ?? "")")
                body = purged ? #"{"trash":[]}"# : #"{"trash":[{"key":"a-1","id":"a","title":"題","version":2,"deleted":"2026-12-01T09:00:00+09:00","until":"2026-12-31T09:00:00+09:00","size":2048}]}"#
                if r.httpMethod == "POST" { (deleted, code, body) = (false, 204, "") } else if r.httpMethod == "DELETE" { (purged, code, body) = (true, 404, "") } // removed on another device
            } else if path == "/api/artifacts/a" {
                if deleted { code = 404 }
                body = #"{"artifact":{"id":"a","title":"題","entry":"i.html","version":2,"versions":[]}}"#
            } else if path == "/api/isolation" {
                body = #"{"policy":"","nodes":[{"name":"artitail","tagged":false,"expires":"2027-01-05T00:00:00Z"},{"name":"artitail-share","tagged":false,"off":true}]}"#
            }
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: code, httpVersion: nil, headerFields: nil)!)
        }
    }
    let server = Server(), lib = Library(api: API(base: URL(string: "https://a.example")!, transport: server))
    await lib.load(Filter())
    await lib.open("a")
    #expect(lib.gone == ["a"] && lib.rows.isEmpty)
    let t = try #require(try await lib.trash().first)
    #expect(t.daysLeft(t.deleted) == 30 && t.daysLeft(t.until.addingTimeInterval(-1)) == 1 && t.daysLeft(t.until.addingTimeInterval(9)) == 0)
    try await lib.restore(t)
    #expect(lib.gone.isEmpty && lib.detailErrors.isEmpty && lib.rows.map(\.id) == ["a"])
    #expect(lib.details["a"]?.version == 2)
    lib.write("a") { $0.text = "書きかけ" }
    try await lib.purge(t) // the same one is in the list
    #expect(lib.unsent["a"] != nil)
    (server.deleted, server.asked) = (true, server.asked.dropLast())
    try await lib.purge(t)
    #expect(lib.unsent["a"] == nil)
    #expect(server.asked == ["GET /api/trash ", "POST /api/trash/a-1/restore application/json", "DELETE /api/trash/a-1 application/json", "GET /api/trash "]) // JSON: the server takes no other
    #expect(try await lib.expiring().map(\.name) == ["artitail"])
}

/// What is kept on the phone for an artifact (its board's draft, a comment written) goes once it is removed for good
/// (not found, nor in the trash), as it is opened or by the sweep; never while it may come back
@MainActor @Test func keptForTheGoneLetGo() async throws {
    final class Server: Transport, @unchecked Sendable {
        var trash: String? = #"{"trash":[{"key":"c-1","id":"c","title":"題","version":1,"deleted":"2026-12-01T09:00:00+09:00","until":"2026-12-31T09:00:00+09:00","size":1}]}"#
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            var (body, code) = (#"{"files_url":"https://f.example","artifacts":[]}"#, 200)
            switch r.url!.path() {
            case "/api/trash": if let trash { body = trash } else { code = 403 } // not the owner
            case "/api/artifacts/b", "/api/artifacts/c": code = 404 // b removed for good, c in the trash
            case "/api/artifacts/d": body = #"{"artifact":{"id":"d","title":"題","entry":"i.html","version":1,"versions":[]}}"#
            case "/api/artifacts/e": code = 500
            default: break
            }
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: code, httpVersion: nil, headerFields: nil)!)
        }
    }
    let file = FileManager.default.temporaryDirectory.appending(path: "gone-\(UUID().uuidString)/a.json")
    defer { try? FileManager.default.removeItem(at: file.deletingLastPathComponent()) }
    let server = Server(), lib = Library(api: API(base: URL(string: "https://a.example")!, transport: server), drafts: file)
    let d = BoardDraft(base: 1, name: "b.canvas", board: try Board(Data(#"{"nodes":[]}"#.utf8)))
    for id in ["b", "c", "d", "e"] {
        lib.keep(id, draft: d)
        lib.write(id) { $0.text = "書きかけ" }
    }
    await lib.open("b")
    #expect(lib.drafts["b"] == nil && lib.unsent["b"] == nil)
    await lib.open("c") // it may be put back
    #expect(lib.drafts["c"] == d && lib.unsent["c"] != nil)
    server.trash = nil
    await lib.sweep()
    #expect(Set(lib.drafts.keys) == ["c", "d", "e"] && Set(lib.unsent.keys) == ["c", "d", "e"])
    server.trash = #"{"trash":[]}"# // purged on the Mac
    await lib.sweep()
    #expect(Set(lib.drafts.keys) == ["d", "e"] && Set(lib.unsent.keys) == ["d", "e"])
    let again = Library(api: API(base: URL(string: "https://a.example")!, transport: server), drafts: file) // and so on the phone
    #expect(Set(again.drafts.keys) == ["d", "e"] && Set(again.unsent.keys) == ["d", "e"])
}

/// A notification goes once what it told of is read, done or deleted (up to the version said): not one of a newer
/// version, nor another artifact's
@Test func notificationsOfWhatIsSeen() {
    let seen = ["a": 2, "d": Int.max]
    let cases: [([AnyHashable: Any], Bool)] = [(["id": "a", "v": 1], true), (["id": "a", "v": NSNumber(value: 2)], true), (["id": "a", "v": 3], false),
                                                (["id": "b", "v": 1], false), (["id": "d", "v": 9], true), (["id": "a"], true), ([:], false)]
    for (info, gone) in cases { #expect(Library.told(info, of: seen) == gone, "\(info)") }
}

/// What is read (here, or elsewhere as the list says from the first read on), done or deleted takes its notifications
/// off, up to the version it is of; what is made unread or not done again, none
@MainActor @Test func notificationsTakenOff() async throws {
    final class Server: Transport, @unchecked Sendable {
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            var (body, code) = (#"{"files_url":"https://f.example","artifacts":[{"id":"a","title":"a","entry":"i.html","version":2,"updated":"2026-12-07T00:00:00Z"},{"id":"b","title":"b","entry":"i.html","version":3,"updated":"2026-12-07T00:00:00Z","unread":true}]}"#, 200)
            switch (r.httpMethod ?? "", r.url!.path()) {
            case ("GET", "/api/ask"): body = #"{"on":false,"available":false,"owner":true}"#
            case ("GET", "/api/artifacts/b"): body = #"{"artifact":{"id":"b","title":"b","entry":"i.html","version":3,"versions":[]},"unread":true}"#
            case ("PATCH", let p): body = #"{"artifact":{"id":"\#(p.split(separator: "/")[2])","title":"a","entry":"i.html","version":2,"versions":[]}}"#
            case ("POST", _), ("DELETE", _): (body, code) = ("", 204)
            default: break
            }
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: code, httpVersion: nil, headerFields: nil)!)
        }
    }
    let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: Server()))
    var off: [[String: Int]] = []
    lib.delivered = { [] }
    lib.takeOff = { off.append($0) }
    await lib.refresh() // the app opened
    await lib.tidying?.value
    #expect(off == [["a": 2]], "read elsewhere; b not")
    off = []
    await lib.open("b")
    await lib.seen("b", version: 3)
    let b = try #require(lib.rows.first { $0.id == "b" })
    try await lib.setRead(b, read: false)
    try await lib.setRead(b, read: true)
    try await lib.markDone("c", latest: seen(4), done: false, refresh: false)
    try await lib.markDone("c", latest: seen(4), done: true, refresh: false)
    #expect(off == [["b": 3], ["b": 3], ["c": 4]])
    off = []
    try await lib.delete("d", latest: seen(5))
    #expect(off.first == ["d": .max])
}

/// Settings' commands name this ArtiTail's /mcp, from its address (a path or a slash typed with it dropped)
@Test func agentCommandsNameTheServer() {
    for u in ["https://artitail.example.ts.net", "https://artitail.example.ts.net/", "https://artitail.example.ts.net/#x", "http://h:8080/a"] {
        let c = agentCommands(URL(string: u)!)
        let base = u.hasPrefix("http:") ? "http://h:8080" : "https://artitail.example.ts.net"
        #expect(c.map(\.command) == ["claude mcp add --scope user --transport http artitail \(base)/mcp",
                                      "codex mcp add artitail --url \(base)/mcp", "npx skills add mh-mobile/artitail"])
    }
}

/// Images are kept between runs on the disk, bounded, in Caches, in a folder unreadable while the phone is locked
@Test func imageCacheOnDisk() throws {
    let c = URLCache.artifacts
    #expect(c.diskCapacity == 500 << 20 && c.memoryCapacity == 64 << 20)
    #expect(URLSession.images.configuration.urlCache === c) // thumbnails and photos are read through it
    #if !targetEnvironment(simulator) // the simulator has no data protection
    let dir = URL.cachesDirectory.appending(path: "artifacts").path
    let attrs = try FileManager.default.attributesOfItem(atPath: dir)
    #expect(attrs[.protectionKey] as? FileProtectionType == .complete)
    #endif
}

/// The list's sections by day, in the calendar's days (not 24-hour spans)
@Test func days() {
    var cal = Calendar(identifier: .gregorian)
    cal.timeZone = TimeZone(identifier: "Asia/Tokyo")!
    let now = cal.date(from: DateComponents(year: 2026, month: 12, day: 7, hour: 0, minute: 30))!
    func day(_ hoursAgo: Double) -> Day { Day(now.addingTimeInterval(-hoursAgo * 3600), now: now, calendar: cal) }
    #expect(day(0.25) == .today)
    #expect(day(1) == .yesterday) // 23:30 the day before
    #expect(day(24) == .yesterday)
    #expect(day(25) == .week)
    #expect(day(24 * 7) == .older)
    #expect(Day(now.addingTimeInterval(60), now: now, calendar: cal) == .today) // a clock a little ahead
}

/// A project's mark as the page's projBadge
@Test func projectMarks() {
    #expect(projectMark("tailscale_archifact").text == "TA")
    #expect(projectMark("sharp-vision").text == "SV")
    #expect(projectMark("artitail").text == "AR")
    #expect(projectMark("図解").text == "図")
    #expect(projectMark("ArtiTail").hue == projectMark("artitail").hue)
    #expect(projectMark("artitail").hue == "artitail".unicodeScalars.reduce(0) { ($0 * 31 + Int($1.value)) % 360 })
}

/// Photos in upload order: image before image-2, image-10 after image-2
@Test func photosByStem() {
    #expect(["image-10.jpg", "image-2.jpg", "image.jpg"].sorted(by: byStem) == ["image.jpg", "image-2.jpg", "image-10.jpg"])
}

/// An answer's link is its words only: nothing to tap
@Test func askAnswerHasNoLinks() {
    let a = askMarkdown("see [here](https://evil.example) and **this**")
    #expect(String(a.characters) == "see here and this")
    #expect(a.runs.allSatisfy { $0.link == nil })
}

/// Another version's talk: the answer of the last one stops, and the stop button goes
@MainActor @Test func askResetStops() async throws {
    struct Hangs: Transport {
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            try await Task.sleep(for: .seconds(60))
            throw CancellationError()
        }
    }
    let talk = AskTalk()
    talk.reset("a/1")
    talk.ask("?", at: nil, api: API(base: URL(string: "https://a.example")!, transport: Hangs()), id: "a", version: 1)
    #expect(talk.answering)
    talk.reset("a/2")
    try await Task.sleep(for: .milliseconds(100)) // the cancelled task ends
    #expect(!talk.answering && talk.turns.isEmpty)
}

/// The share extension gets the address at each launch (one kept before it existed too), and loses it on forget
@MainActor @Test func serverAddressIsShared() throws {
    let name = "test-server-\(UUID())"
    defer { UserDefaults().removePersistentDomain(forName: name) }
    let d = try #require(UserDefaults(suiteName: name))
    d.set("https://a.example", forKey: "server")
    var shared: [URL?] = []
    let s = Server(defaults: d) { shared.append($0) }
    #expect(s.url?.absoluteString == "https://a.example" && shared == [URL(string: "https://a.example")])
    d.set("p", forKey: "filter.project")
    d.set("phone", forKey: "filter.device")
    s.forget()
    #expect(shared.last == .some(nil) && d.string(forKey: "server") == nil)
    #expect(d.string(forKey: "filter.project") == nil && d.string(forKey: "filter.device") == nil) // another server's names
}

/// The first launch's screen: an address left in the keychain by an app deleted goes, but not while the phone is locked (the
/// app's own can't be read then: found there once it can)
@MainActor @Test func addressLeftBehindGoes() throws {
    let name = "test-server-\(UUID())"
    defer { UserDefaults().removePersistentDomain(forName: name) }
    let d = try #require(UserDefaults(suiteName: name))
    var shared: [URL?] = []
    let s = Server(defaults: d) { shared.append($0) }
    s.look(unlocked: false)
    #expect(shared.isEmpty)
    s.look(unlocked: true)
    #expect(shared == [nil])
    d.set("https://a.example", forKey: "server")
    s.look(unlocked: true)
    #expect(s.url?.absoluteString == "https://a.example" && s.library != nil && shared.last == URL(string: "https://a.example"))
    s.look(unlocked: true)
    #expect(shared.count == 2, "with a server: nothing to look for")
}

/// Handwriting edited inside its box is drawn as it is now at once (its paths are kept from one drawing to the next)
@MainActor @Test func inkEditedIsDrawnAgain() async throws {
    let box = InkStroke(id: "a", tool: "pen", color: "5", width: 2, points: [0, 0, 100, 0, 100, 100, 0, 100]) // (not "ink": white in the dark look)
    let line = InkStroke(id: "b", tool: "pen", color: "1", width: 40, points: [30, 50, 70, 50])
    let lib = Library(api: API(base: URL(string: "https://a.example")!))
    func face(_ ss: [InkStroke]) -> some View { InkFace(source: .strokes(ss), name: "w").frame(width: 100, height: 100).background(.white).environment(lib) }
    let scene = try #require(UIApplication.shared.connectedScenes.first as? UIWindowScene), w = UIWindow(windowScene: scene)
    let host = UIHostingController(rootView: face([box]))
    host.safeAreaRegions = [] // at the window's corner, under the status bar
    w.rootViewController = host
    w.frame = CGRect(x: 0, y: 0, width: 100, height: 100)
    w.isHidden = false
    defer { w.isHidden = true }
    func color(_ x: CGFloat, _ y: CGFloat) throws -> [UInt8] {
        let img = UIGraphicsImageRenderer(bounds: w.bounds).image { _ in w.drawHierarchy(in: w.bounds, afterScreenUpdates: true) }
        var px = [UInt8](repeating: 0, count: 4)
        let c = try #require(CGContext(data: &px, width: 1, height: 1, bitsPerComponent: 8, bytesPerRow: 4, space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        c.draw(try #require(img.cgImage), in: CGRect(x: -x, y: y - 100, width: 100, height: 100))
        return Array(px.prefix(3))
    }
    func comes(_ what: () throws -> Bool) async throws -> Bool { // a slow machine (CI's) takes over a second to draw the first
        for _ in 0..<100 { if try what() { return true }; try await Task.sleep(for: .milliseconds(100)) }
        return false
    }
    #expect(Ink.bounds([box]) == Ink.bounds([box, line]))
    let white: [UInt8] = [255, 255, 255]
    #expect(try await comes { try color(87, 50) != white }, "drawn: its right side (a curve)")
    #expect(try color(50, 50) == white)
    host.rootView = face([box, line])
    #expect(try await comes { try color(50, 50) != white }, "a stroke added")
    host.rootView = face([box])
    #expect(try await comes { try color(50, 50) == white }, "and taken off")
}

/// A search that didn't read all the files is told, by the page after too, till one that did
@MainActor @Test func partialSearchTold() async {
    actor Pages: Transport {
        var left = [#","next":"n""#, #","partial":true"#, ""]
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            let more = r.url!.path == "/api/artifacts" ? left.removeFirst() : ""
            return (Data(#"{"files_url":"https://files.example","artifacts":[]\#(more)}"#.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: Pages()))
    await lib.load(Filter(query: "words"))
    #expect(!lib.partial && lib.next == "n")
    await lib.loadMore()
    #expect(lib.partial)
    await lib.load(Filter(query: "word"))
    #expect(!lib.partial)
}

/// White on the app's own colors, and the accent as words, can be read in both looks (4.5:1)
@MainActor @Test func accentReads() throws {
    func light(_ c: UIColor) -> Double {
        var r = CGFloat(0), g = r, b = r, a = r
        c.getRed(&r, green: &g, blue: &b, alpha: &a)
        func f(_ v: CGFloat) -> Double { v <= 0.03928 ? v / 12.92 : pow((v + 0.055) / 1.055, 2.4) }
        return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b)
    }
    func contrast(_ a: UIColor, _ b: UIColor) -> Double {
        let l = [light(a), light(b)].sorted()
        return (l[1] + 0.05) / (l[0] + 0.05)
    }
    let accent = try #require(UIColor(named: "AccentColor"))
    for style in [UIUserInterfaceStyle.light, .dark] {
        let t = UITraitCollection(userInterfaceStyle: style)
        for under in [UIColor.systemBackground, .secondarySystemBackground, .secondarySystemGroupedBackground] {
            #expect(contrast(accent.resolvedColor(with: t), under.resolvedColor(with: t)) >= 4.5, "\(style.rawValue) \(under)")
            #expect(contrast(UIColor(Color.saved).resolvedColor(with: t), under.resolvedColor(with: t)) >= 4.5, "green, \(style.rawValue)")
        }
        for fill in [Color.filled, .filledGreen, .filledBlue, .filledIndigo] { #expect(contrast(.white, UIColor(fill).resolvedColor(with: t)) >= 4.5) }
    }
}

/// Two servers on one host, on other ports, keep their drafts and saved videos apart; one with a port kept by its host
/// alone before (an older app) finds them again under its own name
@MainActor @Test func serversOnOneHostKeptApart() throws {
    let host = "test-\(UUID().uuidString.prefix(8)).example", name = "test-server-\(UUID())"
    defer { UserDefaults().removePersistentDomain(forName: name) }
    let a = try #require(URL(string: "http://\(host):8080")), b = try #require(URL(string: "http://\(host):8081")), plain = try #require(URL(string: "https://\(host)"))
    #expect(Server.drafts(a) != Server.drafts(b) && Server.saved(a) != Server.saved(b))
    #expect(Server.drafts(plain).lastPathComponent == "\(host).json" && Server.saved(plain).lastPathComponent == host, "as before: nothing to move")
    let fm = FileManager.default, dir = Server.drafts(plain).deletingLastPathComponent()
    try fm.createDirectory(at: dir, withIntermediateDirectories: true)
    for f in ["", ".unsent", ".sent"] { try Data("{}".utf8).write(to: dir.appending(path: "\(host).json\(f)")) }
    try fm.createDirectory(at: Saved.root.appending(path: host), withIntermediateDirectories: true)
    try Data("[]".utf8).write(to: Saved.root.appending(path: "\(host)/saved.json"))
    let d = try #require(UserDefaults(suiteName: name))
    d.set(a.absoluteString, forKey: "server")
    let s = Server(defaults: d) { _ in }
    for f in ["", ".unsent", ".sent"] {
        #expect(fm.fileExists(atPath: Server.drafts(a).path(percentEncoded: false) + f) && !fm.fileExists(atPath: dir.appending(path: "\(host).json\(f)").path(percentEncoded: false)), "\(f)")
    }
    #expect(fm.fileExists(atPath: Server.saved(a).appending(path: "saved.json").path(percentEncoded: false)) && Server.folder(d) == Server.saved(a).lastPathComponent)
    s.forget()
    #expect(!fm.fileExists(atPath: Server.drafts(a).path(percentEncoded: false)) && !fm.fileExists(atPath: Server.saved(a).path(percentEncoded: false)))
}

/// One kept by its host alone, its own name in use already: what is there under its own name isn't written over
@MainActor @Test func serverMovedOverNothing() throws {
    let host = "test-\(UUID().uuidString.prefix(8)).example", name = "test-server-\(UUID())"
    defer { UserDefaults().removePersistentDomain(forName: name) }
    let u = try #require(URL(string: "http://\(host):8080")), own = Server.drafts(u), fm = FileManager.default, dir = own.deletingLastPathComponent()
    try fm.createDirectory(at: dir, withIntermediateDirectories: true)
    let old = dir.appending(path: "\(host).json"), oldSaved = Saved.root.appending(path: host)
    defer { for f in [old, oldSaved] { try? fm.removeItem(at: f) } }
    try Data("old".utf8).write(to: old)
    try Data("now".utf8).write(to: own)
    for (d, s) in [(oldSaved, "old"), (Server.saved(u), "now")] {
        try fm.createDirectory(at: d, withIntermediateDirectories: true)
        try Data(s.utf8).write(to: d.appending(path: "x"))
    }
    let d = try #require(UserDefaults(suiteName: name))
    d.set(u.absoluteString, forKey: "server")
    func read(_ f: URL) -> String? { (try? Data(contentsOf: f)).map { String(decoding: $0, as: UTF8.self) } }
    var s: Server? = Server(defaults: d) { _ in }
    #expect(s?.url == u && read(Server.saved(u).appending(path: "x")) == "now" && read(oldSaved.appending(path: "x")) == "old")
    // (the drafts, not JSON here, are put aside as the library reads them: whole, the old ones not in their place)
    let kept = try fm.contentsOfDirectory(at: dir, includingPropertiesForKeys: nil).filter { $0.lastPathComponent.hasPrefix(own.lastPathComponent) }
    #expect(kept.compactMap(read).contains("now") && !kept.compactMap(read).contains("old") && read(old) == "old")
    s?.forget()
    s = nil
}

/// An id from a link or a notification goes into a request's path only as the server makes them
@Test func artifactIDs() {
    #expect(Row.isID("0123456789ab") && Row.isID("ABCDEF012345"))
    for bad in ["../export", "0123456789a", "0123456789abc", "0123456789a/", "０１２３４５６７８９ａｂ", ""] {
        #expect(!Row.isID(bad), "\(bad)")
    }
}

/// A huge photo is decoded at 4096 pixels on its long side at most
@Test func zoomedPhotosAreBounded() throws {
    let w = 6000, h = 3000
    let ctx = try #require(CGContext(data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpaceCreateDeviceRGB(),
                                     bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue))
    let data = NSMutableData()
    let dest = try #require(CGImageDestinationCreateWithData(data, "public.jpeg" as CFString, 1, nil))
    CGImageDestinationAddImage(dest, try #require(ctx.makeImage()), nil)
    #expect(CGImageDestinationFinalize(dest))
    let i = try #require(ZoomPhoto.image(data as Data))
    #expect(max(i.size.width * i.scale, i.size.height * i.scale) == 4096)
}

/// The keychain item the extension reads: written, read back, gone
@Test func sharedAddressRoundTrips() throws {
    defer { SharedAddress.set(nil) }
    SharedAddress.set(URL(string: "https://b.example"))
    #expect(SharedAddress.get()?.absoluteString == "https://b.example")
    SharedAddress.set(URL(string: "https://c.example")) // another in its place
    #expect(SharedAddress.get()?.absoluteString == "https://c.example")
    SharedAddress.set(nil)
    #expect(SharedAddress.get() == nil)
    #expect(try SharedAddress.read() == nil)
    #expect(try SharedAddress.address(errSecItemNotFound, nil) == nil)
    #expect(throws: NSError.self, "locked: not taken for a server left") { try SharedAddress.address(errSecInteractionNotAllowed, nil) }
}

/// A link alone (a chat app's share) has nothing to register; text with a link in it does
@Test func onlyALink() {
    #expect(Pasted("https://chatgpt.com/share/abc").onlyLink)
    #expect(Pasted("  https://a.example/x \n").onlyLink)
    #expect(!Pasted("see https://a.example").onlyLink)
    #expect(!Pasted("# notes").onlyLink)
}

/// A new artifact's title unless typed: the pasted text's, a lone file's name, none for several
@Test func defaultTitles() {
    let f = { (n: String) in UploadFile(url: URL(filePath: "/x"), name: n) }
    #expect(defaultTitle([f("report.pdf")]) == "report")
    #expect(defaultTitle([f("index.html")], pasted: "My page") == "My page")
    #expect(defaultTitle([f("a.jpg"), f("b.jpg")]) == "")
}

/// The widget's rows: in the list's order with their kinds' colors, a thumbnail asked only for a row that has one
/// (a photo, a video, a page), shrunk; one that fails leaves the icon
@Test func widgetRows() async throws {
    final class Server: Transport, @unchecked Sendable {
        var asked: [String] = []
        let lock = NSLock() // the thumbnails are asked for at once
        let picture: Data
        init(_ p: Data) { picture = p }
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            let path = r.url!.path()
            lock.withLock { asked.append(path) }
            func ok(_ d: Data, _ s: Int = 200) -> (Data, HTTPURLResponse) { (d, HTTPURLResponse(url: r.url!, statusCode: s, httpVersion: nil, headerFields: nil)!) }
            if path == "/api/artifacts" {
                return ok(Data(#"""
                {"files_url":"https://f.example","colors":{"html":"#123456"},"artifacts":[
                 {"id":"a","title":"A","entry":"p.jpg","version":2,"updated":"2026-12-07T00:00:00Z","image":"p.jpg"},
                 {"id":"b","title":"B","entry":"v.mp4","version":1,"updated":"2026-12-06T00:00:00Z"},
                 {"id":"c","title":"C","entry":"index.html","version":1,"updated":"2026-12-05T00:00:00Z"}]}
                """#.utf8))
            }
            return path == "/api/artifacts/a/thumb" ? ok(picture) : ok(Data("no thumbnail".utf8), 404)
        }
    }
    let ctx = CGContext(data: nil, width: 400, height: 300, bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue)!
    ctx.setFillColor(red: 1, green: 0, blue: 0, alpha: 1)
    ctx.fill(CGRect(x: 0, y: 0, width: 400, height: 300))
    let png = NSMutableData()
    let dst = CGImageDestinationCreateWithData(png, "public.png" as CFString, 1, nil)!
    CGImageDestinationAddImage(dst, ctx.makeImage()!, nil)
    #expect(CGImageDestinationFinalize(dst))

    let server = Server(png as Data)
    let rows = try await API(base: URL(string: "https://a.example")!, transport: server).recent(limit: 6)
    #expect(rows.map(\.id) == ["a", "b", "c"])
    #expect(rows.map(\.color) == [Kind.image.defaultColor, Kind.video.defaultColor, "#123456"])
    #expect(rows[1].thumb == nil && rows[2].thumb == nil)
    let thumb = try #require(rows[0].thumb.flatMap { CGImageSourceCreateWithData($0 as CFData, nil) }.flatMap { CGImageSourceCreateImageAtIndex($0, 0, nil) })
    #expect(thumb.width == 200 && thumb.height == 150)
    #expect(Set(server.asked) == ["/api/artifacts", "/api/artifacts/a/thumb", "/api/artifacts/b/thumb", "/api/artifacts/c/thumb"])

    // Read again with those kept: a's (same version) isn't asked again; one kept for another version is
    server.asked = []
    var old = rows
    old[1] = Recent(id: "b", title: "B", entry: "v.mp4", version: 0, updated: .now, color: "", thumb: Data("old".utf8))
    let again = try await API(base: URL(string: "https://a.example")!, transport: server).recent(limit: 6, kept: old)
    #expect(again[0].thumb == rows[0].thumb && again[1].thumb == nil)
    #expect(Set(server.asked) == ["/api/artifacts", "/api/artifacts/b/thumb", "/api/artifacts/c/thumb"])
}

/// Notifications: the team read from the keychain group filled in at build (none when it wasn't), and the phone
/// registered as the server reads it
@Test func pushRegistration() async throws {
    #expect(pushTeam("ABCDE12345.io.github.mh-mobile.artitail.shared") == "ABCDE12345")
    #expect(pushTeam("$(AppIdentifierPrefix)io.github.mh-mobile.artitail.shared") == nil)
    #expect(pushTeam(nil) == nil && pushTeam("abcde12345.x") == nil && pushTeam("ABC.x") == nil)

    final class Server: Transport, @unchecked Sendable {
        var sent: URLRequest?
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            sent = r
            return (Data(#"{"on":true}"#.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let s = Server()
    #expect(try await API(base: URL(string: "https://a.example")!, transport: s).registerPush(token: "ab12", team: "ABCDE12345", env: "sandbox", topic: "com.example.mine"))
    let r = try #require(s.sent)
    #expect(r.httpMethod == "POST" && r.url?.path() == "/api/push" && r.value(forHTTPHeaderField: "Artitail-App") == API.build)
    #expect(r.value(forHTTPHeaderField: "Content-Type") == "application/json")
    #expect(try JSONSerialization.jsonObject(with: r.httpBody ?? Data()) as? [String: String] == ["token": "ab12", "team": "ABCDE12345", "env": "sandbox", "topic": "com.example.mine"])
}

/// A pasted image goes in the first type the clipboard offers: a GIF stays a GIF, not its still PNG
@Test func pastedImageType() async throws {
    let p = NSItemProvider()
    for t in [UTType.gif, .png] {
        p.registerDataRepresentation(for: t, visibility: .all) { done in done(Data(t.identifier.utf8), nil); return nil }
    }
    let f = await Picked.images([p]).files
    #expect(f.map(\.name) == ["image.gif"])
    #expect(try String(contentsOf: #require(f.first).url, encoding: .utf8) == UTType.gif.identifier)
}

/// The paste sheet's text outlives the page it was typed on (an image pasted over it, added as a new artifact,
/// opens that one's page): the library keeps it, and its sheet opens again once, if anything is written
@MainActor @Test func pastedTextOutlivesItsPage() {
    let lib = Library(api: API(base: URL(string: "https://a.example")!))
    lib.pasted = "# notes"
    lib.pasteAgain = true
    #expect(lib.takePasteAgain() && !lib.takePasteAgain() && lib.pasted == "# notes")
    lib.pasted = ""
    lib.pasteAgain = true
    #expect(!lib.takePasteAgain() && !lib.pasteAgain)
}

/// The cards: passed in turn, taken back last first with what became of each, none past the end
@Test func deckPassesAndTakesBack() {
    let rows = ["a", "b", "c"].map { Row(id: $0, title: $0, entry: "index.html", version: 1, updated: .now) }
    var d = Deck(rows)
    #expect(d.top?.id == "a" && d.upcoming.map(\.id) == ["a", "b", "c"] && d.left == 3)
    #expect(Deck(rows + [Row(id: "d", title: "d", entry: "index.html", version: 1, updated: .now)]).upcoming.map(\.id) == ["a", "b", "c"]) // three shown at most
    d.pass(.kept)
    d.pass(.inbox)
    #expect(d.top?.id == "c" && d.upcoming.map(\.id) == ["c"] && d.left == 1)
    let b = d.back()
    #expect(b?.row.id == "b" && b?.to == .inbox && d.top?.id == "b")
    let a = d.back()
    #expect(a?.row.id == "a" && a?.to == .kept && d.top?.id == "a")
    #expect(d.back() == nil)
    for _ in 0..<5 { d.pass(.done) }
    #expect(d.top == nil && d.left == 0 && d.past.count == 3)

    // One deleted on top: the next on top, and taking back skips it
    var e = Deck(rows)
    e.pass(.inbox)
    e.drop()
    #expect(e.top?.id == "c" && e.left == 1 && e.past.count == 1)
    #expect(e.back()?.row.id == "a" && e.top?.id == "a")
}

/// A board goes back as it came but for what was edited: keys and node types the app doesn't know (nested too),
/// numbers as numbers (0 and 1 not true or false; whole ones without ".0"), fractions, URLs without "\/", Japanese
@Test func boardKeepsWhatItDoesntKnow() throws {
    let src = #"""
    {"nodes":[{"id":"a","type":"text","x":0,"y":1,"width":250.5,"height":120,"text":"# 見出し\nこんにちは","mine":{"deep":[1,true,null,"s"]}},
              {"id":"b","type":"sticky","x":-10,"y":20,"width":100,"height":100,"flag":false}],
     "edges":[{"id":"e","fromNode":"a","toNode":"b","toEnd":"none","extra":1}],
     "url":"https://jsoncanvas.org/spec/1.0/","version":1}
    """#
    let b = try Board(Data(src.utf8))
    let out = try b.data()
    let text = String(decoding: out, as: UTF8.self)
    #expect(try Board(out) == b)
    #expect(try JSONDecoder().decode(JSON.self, from: out) == JSONDecoder().decode(JSON.self, from: Data(src.utf8)))
    #expect(text.contains(#""x" : 0,"#) && text.contains("\"y\" : 1\n") && text.contains(#""width" : 250.5"#) && text.contains(#""height" : 120,"#))
    #expect(!text.contains(".0,") && !text.contains(#"\/"#) && text.contains("こんにちは") && text.contains(#""flag" : false"#))
    #expect(b.nodes[0].frame == CGRect(x: 0, y: 1, width: 250.5, height: 120) && b.nodes[1].type == "sticky" && !b.edges[0].toArrow)
}

/// Edits write only what the server takes (ParseBoard): whole pixels within the plane, a size, a preset color,
/// ids of their own; a group moves the nodes inside it; a node deleted takes its edges along
@Test func boardEditsAsTheServerTakes() throws {
    var b = try Board(Data(#"""
    {"nodes":[{"id":"g","type":"group","x":0,"y":0,"width":500,"height":500},{"id":"in","type":"text","x":10,"y":10,"width":100,"height":100},
              {"id":"out","type":"text","x":600,"y":0,"width":100,"height":100}]}
    """#.utf8))
    b.move("g", by: CGSize(width: 10.4, height: -5.6))
    #expect(b.nodes.map(\.frame.origin) == [CGPoint(x: 10, y: -6), CGPoint(x: 20, y: 4), CGPoint(x: 600, y: 0)])
    b.move("out", by: CGSize(width: 5e6, height: 0))
    #expect(b.nodes[2].frame.minX == 1_000_000)
    b.resize("in", to: CGSize(width: 3, height: -9))
    #expect(b.nodes[1].frame.size == Board.minSize)
    var small = try Board(Data(#"{"nodes":[{"id":"s","x":0,"y":0,"width":30,"height":20.4},{"id":"z","x":0,"y":0,"width":0.2,"height":5}]}"#.utf8))
    small.move("s", by: CGSize(width: 1, height: 1))
    small.move("z", by: CGSize(width: 1, height: 1))
    #expect(small.nodes.map(\.frame) == [CGRect(x: 1, y: 1, width: 30, height: 20), CGRect(x: 1, y: 1, width: 1, height: 5)]) // moved, not grown (but to a pixel)
    b.setColor("in", "red;x")
    #expect(b.nodes[1].color == nil)
    b.setColor("in", "4")
    #expect(b.nodes[1].color == "4")
    let n = b.addNote(at: CGPoint(x: 100, y: 100), text: "新しい")
    #expect(b.nodes.last?.id == n && n.count == 16 && b.nodes.last?.frame == CGRect(x: -30, y: 40, width: 260, height: 120))
    b.connect("in", n)
    b.connect("in", n)
    b.connect("in", "in")
    b.connect("in", "nowhere")
    #expect(b.edges.count == 1 && b.edges[0].from == "in" && b.edges[0].to == n && b.edges[0].id != n)
    b.setText("g", "枠")
    #expect(b.nodes[0].label == "枠" && b.nodes[0].raw["text"] == nil)
    // A file's name on its card (名前); written empty, none (its file's)
    var f = try Board(Data(#"{"nodes":[{"id":"f","type":"file","file":"a.pdf","x":0,"y":0,"width":100,"height":50}]}"#.utf8))
    f.setText("f", "本")
    #expect(f.nodes[0].label == "本" && f.nodes[0].raw["text"] == nil)
    #expect(f.find("本") == ["f"] && f.find("a.pdf") == ["f"] && f.nodes[0].words == "本")
    f.setText("f", " 上\n 下 ")
    #expect(f.nodes[0].label == "上 下")
    f.setText("f", " ")
    #expect(f.nodes[0].raw["label"] == nil && f.nodes[0].words == "a")
    let put = try Board(Data(#"{"nodes":[{"id":"p","type":"file","file":"files/0123456789abcdef/r.pdf","label":"  ","x":0,"y":0,"width":100,"height":50}]}"#.utf8))
    #expect(put.nodes[0].words == "r" && put.nodes[0].given == nil)
    // A line's words; a tap a finger's width from it picks it, past that nothing
    let e = b.edges[0].id
    b.setLabel(e, "次")
    #expect(b.edges[0].label == "次")
    b.setLabel(e, "  ")
    #expect(b.edges[0].raw["label"] == nil)
    var two = try Board(Data(#"{"nodes":[{"id":"a","x":0,"y":0,"width":100,"height":50},{"id":"b","x":300,"y":0,"width":100,"height":50}],"edges":[{"id":"ab","fromNode":"a","toNode":"b"}]}"#.utf8))
    #expect(two.edge(at: CGPoint(x: 200, y: 30), within: 22) == "ab" && two.edge(at: CGPoint(x: 200, y: 60), within: 22) == nil)
    // Moved together, each once (one in a group moved with it, too); 囲む: a note touched, a group wholly in it
    var g = try Board(Data(#"{"nodes":[{"id":"g","type":"group","x":0,"y":0,"width":300,"height":300},{"id":"in","type":"text","x":10,"y":10,"width":50,"height":50},{"id":"o","type":"text","x":400,"y":0,"width":50,"height":50},{"id":"x","type":"text","x":900,"y":0,"width":50,"height":50}]}"#.utf8))
    g.move(["g", "in", "o"], by: CGSize(width: 5, height: 7))
    #expect(g.nodes.map(\.frame.origin) == [CGPoint(x: 5, y: 7), CGPoint(x: 15, y: 17), CGPoint(x: 405, y: 7), CGPoint(x: 900, y: 0)])
    #expect(g.around(CGRect(x: 0, y: 0, width: 420, height: 30)) == ["in", "o"] && g.around(CGRect(x: -10, y: -10, width: 500, height: 400)) == ["g", "in", "o"])
    two.edges[0].raw["id"] = .string("")
    #expect(two.edge(at: CGPoint(x: 200, y: 25), within: 22) == nil) // no id: can't be named to change
    b.delete(n)
    #expect(b.edges.isEmpty && !b.nodes.contains { $0.id == n })
    // Sides that face each other, as the server's page draws them
    let c = Board.curve(CGRect(x: 0, y: 0, width: 100, height: 50), nil, CGRect(x: 300, y: 0, width: 100, height: 50), nil)
    #expect(c.p0 == CGPoint(x: 100, y: 25) && c.p3 == CGPoint(x: 300, y: 25) && c.c1.x > 100 && c.c2.x < 300)
    // Saved: the board stays the entry beside the files kept; the version it was read from checked unless saved over
    #expect(UploadTarget.board(of: "a", entry: "x/b.canvas", base: 3).fields.map { "\($0)=\($1)" } == ["id=a", "entry=x/b.canvas", "keep_files=true", "base_version=3"])
    #expect(!UploadTarget.board(of: "a", entry: "b.canvas", base: nil).fields.contains { $0.0 == "base_version" })
    #expect(Board.hex("6") == "#8b5cf6" && Board.hex("#AbCdEf") == "#AbCdEf" && Board.hex("#abc") == nil && Board.hex("red") == nil)
}

/// Saved over the version the owner was told of: that one sent as its base (another since: refused again), and
/// the comments the versions after the draft's addressed open again (what addressed them isn't in it): in the same
/// write by a server from v0.107 (over), after it by an older one, or for another than the owner (whose over the
/// server refuses); not one addressed before the draft, nor one open
@MainActor @Test func boardSavedOver() async throws {
    final class Server: Transport, @unchecked Sendable {
        let release: String, owner: Bool
        var bodies: [String] = [], reopened: [String] = []
        init(_ release: String, owner: Bool) { self.release = release; self.owner = owner }
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            func c(_ id: String, _ done: Int) -> String { #"{"id":"\#(id)","version":1,"text":"x","by":"o","created":"2026-12-07T00:00:00Z","done_in":\#(done)}"# }
            var comments = [c("c0", 0), c("c1", 1), c("c2", 2), c("c3", 3), c("c4", 3).replacing("\"done_in\"", with: "\"by_hand\":true,\"done_in\"")] // c4: marked by the owner
            let ok = { (s: String) in (Data(s.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!) }
            if r.url?.path() == "/api/ask" { return ok(#"{"on":false,"available":false,"owner":\#(owner)}"#) }
            if r.url?.path() == "/api/artifacts", r.httpMethod == "GET" { return ok(#"{"files_url":"https://f.example","artifacts":[],"version":"\#(release)"}"#) }
            if r.httpMethod == "PATCH" {
                reopened.append(r.url!.lastPathComponent)
                comments = [c("c0", 0)]
            } else if r.httpMethod == "POST" {
                bodies.append(String(decoding: r.httpBody ?? Data(), as: UTF8.self))
                if bodies.last!.contains("name=\"over\"\r\n\r\n1\r\n") { comments = [c("c0", 0)] }
            }
            return ok(#"{"artifact":{"id":"a","title":"a","entry":"b.canvas","version":4,"versions":[],"comments":[\#(comments.joined(separator: ","))]}}"#)
        }
    }
    for (release, owner, over) in [("v0.106.0", true, false), ("v0.107.0", true, true), ("dev", true, true), ("0.110.2", true, true), ("v0.107.0", false, false)] {
        let server = Server(release, owner: owner)
        let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: server))
        lib.delivered = { [] } // the real ones took a minute each on a new simulator
        await lib.refresh()
        let d = BoardDraft(base: 1, name: "b.canvas", board: try Board(Data(#"{"nodes":[]}"#.utf8)))
        _ = try await lib.save("a", d) // not over: its own base, nothing opened again
        #expect(server.bodies.last?.contains("name=\"base_version\"\r\n\r\n1\r\n") == true && !server.bodies.last!.contains("\"over\"") && server.reopened.isEmpty)
        let a = try await lib.save("a", d, over: 3).artifact
        #expect(server.bodies.last?.contains("name=\"base_version\"\r\n\r\n3\r\n") == true)
        #expect(server.bodies.last?.contains("name=\"over\"\r\n\r\n1\r\n") == over, "\(release)")
        #expect(server.reopened == (over ? [] : ["c2", "c3"]) && a.comments?.count == 1, "\(release)")
        // Restored over a page, the latest: what it is saved over is the page itself, nothing after it (over left out)
        var page = d
        page.top = 3
        _ = try await lib.save("a", page, over: 3)
        #expect(!server.bodies.last!.contains("\"over\""))
    }
}

/// Drafts outlive the app: written to the phone and read back by the next Library of the server; one saved or
/// thrown away is gone from there at once; a file that can't be read is no draft
@MainActor @Test func boardDraftsKept() throws {
    let file = FileManager.default.temporaryDirectory.appending(path: "drafts-\(UUID().uuidString)/a.json")
    defer { try? FileManager.default.removeItem(at: file.deletingLastPathComponent()) }
    let api = API(base: URL(string: "https://a.example")!)
    let d = BoardDraft(base: 2, name: "sub/b.canvas", board: try Board(Data(#"{"nodes":[{"id":"n","type":"text","x":1,"y":2,"width":3,"height":4,"text":"é\n","mine":[1,{"k":null}]}],"x":true}"#.utf8)))
    let lib = Library(api: api, drafts: file)
    lib.keep("a", draft: d)
    #expect(Library(api: api, drafts: file).drafts.isEmpty) // a move, many times a second: not written each time
    lib.keepDrafts()
    #expect(Library(api: api, drafts: file).drafts == ["a": d])
    #expect(try file.deletingLastPathComponent().resourceValues(forKeys: [.isExcludedFromBackupKey]).isExcludedFromBackup == true)
    var w = d
    w.was = Board(nodes: [], edges: [], rest: ["x": .bool(false)])
    lib.keep("a", draft: w)
    lib.keepDrafts()
    #expect(Library(api: api, drafts: file).drafts == ["a": w]) // with the board it was made from (one kept without it reads too)
    lib.keep("a", draft: nil)
    #expect(Library(api: api, drafts: file).drafts.isEmpty)
    // One that can't be read is put aside, the others kept; a file that can't be at all, too: none written over
    let aside = { try FileManager.default.contentsOfDirectory(atPath: file.deletingLastPathComponent().path(percentEncoded: false)).filter { $0.contains("unread") } }
    let one = String(decoding: try JSONEncoder().encode(d), as: UTF8.self)
    try Data(#"{"a":\#(one),"b":{"base":"x"}}"#.utf8).write(to: file)
    #expect(Library(api: api, drafts: file).drafts == ["a": d])
    #expect(try aside().count == 1)
    #expect(Library(api: api, drafts: file).drafts == ["a": d]) // written again without it: read as any
    #expect(try aside().count == 1)
    for f in try aside() { try FileManager.default.removeItem(at: file.deletingLastPathComponent().appending(path: f)) }
    try Data("{".utf8).write(to: file)
    let none = Library(api: api, drafts: file)
    #expect(none.drafts.isEmpty)
    none.keepDrafts()
    let kept = try #require(try aside().first)
    #expect(try Data(contentsOf: file.deletingLastPathComponent().appending(path: kept)) == Data("{".utf8))
}

/// A comment and a question not sent outlive their sheet and the app; sent, what was sent goes and what was written
/// meanwhile stays; not sent (offline), all of it stays
@MainActor @Test func unsentKept() async throws {
    final class Wire: Transport, @unchecked Sendable {
        var ok = false, during: (@MainActor () -> Void)?
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            if r.httpMethod == "POST" { await during?() }
            guard ok else { throw URLError(.notConnectedToInternet) }
            let body = #"{"artifact":{"id":"a","title":"T","entry":"i.html","version":1,"files":[],"versions":[]}}"#
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let file = FileManager.default.temporaryDirectory.appending(path: "un sent-\(UUID().uuidString)/a.json")
    defer { try? FileManager.default.removeItem(at: file.deletingLastPathComponent()) }
    let wire = Wire(), api = API(base: URL(string: "https://a.example")!, transport: wire)
    let lib = Library(api: api, drafts: file)
    let image = UIGraphicsImageRenderer(size: CGSize(width: 40, height: 30)).image { UIColor.red.setFill(); $0.fill(CGRect(x: 0, y: 0, width: 40, height: 30)) }
    let png = try #require(image.pngData()), pic = try #require(await Pic.make(png))
    lib.write("a") { $0.text = "大きく "; $0.pics = [pic]; $0.question = "なぜ？" }
    lib.write("b") { $0.text = "x" }
    lib.write("b") { $0.text = "" }
    lib.keepUnsent()
    let again = Library(api: api, drafts: file)
    #expect(again.unsent["a"]?.text == "大きく " && again.unsent["a"]?.question == "なぜ？" && again.unsent["a"]?.pics.map(\.jpeg) == [pic.jpeg] && again.unsent["b"] == nil)
    await #expect(throws: URLError.self) { try await again.sendComment("a", about: CommentAbout(version: 1)) }
    #expect(again.unsent["a"]?.text == "大きく " && again.unsent["a"]?.pics.count == 1 && again.sending.isEmpty)
    let pic2 = Pic(jpeg: pic.jpeg, image: pic.image)
    wire.ok = true
    wire.during = {
        #expect(again.sending == ["a"])
        again.write("a") { $0.text = "次"; $0.pics.append(pic2) }
    }
    try await again.sendComment("a", about: CommentAbout(version: 1))
    #expect(again.unsent["a"]?.text == "次" && again.unsent["a"]?.pics.map(\.id) == [pic2.id])
    wire.during = nil
    try await again.sendComment("a", about: CommentAbout(version: 1))
    #expect(Library(api: api, drafts: file).unsent["a"]?.text == "" && Library(api: api, drafts: file).unsent["a"]?.question == "なぜ？")
}

/// What is typed in the add and edit sheets is there again after the app was closed, till it is added, saved or thrown
/// away: the paste sheet's text; the title and tags of the same files, and no others; what is edited
@MainActor @Test func typedInSheetsKept() throws {
    struct Off: Transport { func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) { throw URLError(.notConnectedToInternet) } }
    let dir = FileManager.default.temporaryDirectory.appending(path: "typed-\(UUID().uuidString)"), file = dir.appending(path: "a.json")
    defer { try? FileManager.default.removeItem(at: dir) }
    let api = API(base: URL(string: "https://a.example")!, transport: Off())
    let open = { Library(api: api, drafts: file) }
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    let picked = { (name: String, words: String, at: String) throws -> UploadFile in
        let u = dir.appending(path: at)
        try Data(words.utf8).write(to: u)
        return UploadFile(url: u, name: name)
    }
    let one = try picked("note.md", "one", "1"), typed = AddDraft.Typed(files: AddDraft.names([one]), title: "題", tags: "x, ha", project: "p")
    var lib = open()
    lib.pasted = "# notes"
    lib.write { $0.kind = .html; $0.typed = typed }
    lib.keepUnsent()
    lib = open()
    #expect(lib.pasted == "# notes" && lib.add.kind == .html)
    #expect(try lib.add.typed(for: [picked("note.md", "two", "2")]) == typed, "the same files picked again")
    #expect(try lib.add.typed(for: [picked("note.md", "three", "3")]) == nil, "another of its name")
    #expect(lib.add.typed(for: [one, one]) == nil)
    lib.pasted = ""
    #expect(lib.add.kind == nil, "the next text's own kind")
    lib.write { $0.typed = nil }
    lib.keepUnsent()
    #expect(open().add == AddDraft() && !FileManager.default.fileExists(atPath: file.appendingPathExtension("add").path(percentEncoded: false)))
    // as the other files: not read, it isn't written over, and it is said
    try Data("{}".utf8).write(to: file.appendingPathExtension("add"))
    try FileManager.default.setAttributes([.posixPermissions: 0], ofItemAtPath: file.appendingPathExtension("add").path(percentEncoded: false))
    lib = open()
    lib.pasted = "x"
    lib.keepUnsent()
    #expect(lib.unsentSaveFailed)

    let edit = try #require(EditDraft(edited(), title: "題", description: "old", tags: "b, ha", project: ""))
    #expect(edit.description == nil && edit.project == nil && EditDraft(edited(), title: "T", description: "old", tags: "a, b", project: "") == nil)
    lib = Library(api: api, drafts: dir.appending(path: "b.json"))
    lib.write("a") { $0.edit = edit }
    lib.keepUnsent()
    #expect(Library(api: api, drafts: dir.appending(path: "b.json")).unsent["a"]?.edit == edit)
    lib.write("a") { $0.edit = nil }
    #expect(lib.unsent["a"] == nil)
}

private func edited(title: String = "T", description: String? = "old", tags: [String]? = ["a", "b"]) -> Artifact {
    Artifact(id: "a", title: title, description: description, tags: tags, project: nil, entry: "i.html", version: 1, versions: [])
}

/// An edit gone on with after the artifact was changed elsewhere: only the fields changed here are, each from what it was
/// found as, and it is said
@Test func editGoneOnWith() throws {
    let edit = try #require(EditDraft(edited(), title: "題", description: "old", tags: "b, ha", project: ""))
    let same = try #require(edit.on(edited()))
    #expect(same.found == edited() && same.draft == edit && !same.newer)
    let k = try #require(edit.on(edited(description: "new", tags: ["a", "b", "bot"])))
    #expect(k.newer && k.found.description == "new" && k.draft.description == nil && k.found.tags == ["a", "b"] && k.draft == edit)
    #expect(EditSheet.tags(k.draft.tags?.now ?? "", was: k.found.tags) == ["b", "ha"]) // sent with what they were: the server keeps "bot"
    let half = try #require(edit.on(edited(title: "題")))
    #expect(half.draft.title == nil && half.draft.tags != nil && !half.newer, "saved elsewhere the same")
    #expect(edit.on(edited(title: "題", tags: ["b", "ha"])) == nil)
    // Another title there meanwhile: typed as it was before that, it is a change still, and sent
    let theirs = try #require(edit.on(edited(title: "theirs")))
    #expect(theirs.newer && theirs.draft.title?.now == "題")
    #expect(EditDraft(theirs.found, title: "T", description: "old", tags: "a, b", project: "")?.title?.now == "T")
}

/// A save answered while a note is written: the page is still on the version before, and the board can be written on
@Test func boardPastWhatThePageShows() {
    #expect(BoardView.newest(read: 2, latest: 2) && BoardView.newest(read: 2, latest: 1))
    #expect(!BoardView.newest(read: 1, latest: 2) && !BoardView.newest(read: nil, latest: 1))
}

/// A board is under a page by what the newest is, not by its number (past the one shown while something is in hand)
@Test func boardUnderAPage() throws {
    func a(_ newest: String) throws -> Artifact {
        try API.decoder.decode(Artifact.self, from: Data(#"{"id":"a","title":"a","entry":"\#(newest)","version":2,"versions":[{"version":1,"entry":"b.canvas","files":["b.canvas"],"created":"2026-12-07T00:00:00Z"},{"version":2,"entry":"\#(newest)","files":["\#(newest)"],"created":"2026-12-07T00:00:00Z"}]}"#.utf8))
    }
    #expect(try BoardView.underPage(a("i.html")) && !BoardView.underPage(a("b.canvas")) && !BoardView.underPage(nil))
}

/// Files that come as the page's next picker is opening: their sheet after it, and none is waited for for good
@MainActor @Test func filesComeAsAPickerOpens() async throws {
    struct Off: Transport { func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) { throw URLError(.notConnectedToInternet) } }
    struct Page: View {
        @State private var source: AddSource?
        var body: some View {
            Color.clear.adding($source) { _ in }
                .task { source = .whiteboard; try? await Task.sleep(for: .milliseconds(350)); source = .files; try? await Task.sleep(for: .seconds(2)); source = nil }
        }
    }
    let tmp = FileManager.default.temporaryDirectory
    func files() throws -> [String] {
        try FileManager.default.subpathsOfDirectory(atPath: tmp.path(percentEncoded: false)).filter { $0.hasPrefix("add-") && $0.contains("/") }
    }
    let before = Set(try files())
    func now() throws -> Int { try files().filter { !before.contains($0) }.count }
    let scene = try #require(UIApplication.shared.connectedScenes.first as? UIWindowScene), w = UIWindow(windowScene: scene)
    let host = UIHostingController(rootView: Page().environment(Library(api: API(base: URL(string: "https://a.example")!, transport: Off()))))
    w.rootViewController = host
    w.isHidden = false
    defer { w.isHidden = true }
    try await Task.sleep(for: .seconds(5)) // the picker opened and closed, then the sheet
    #expect(try now() == 1 && host.presentedViewController != nil)
    host.presentedViewController?.dismiss(animated: false)
    for _ in 0..<50 where try now() > 0 { try await Task.sleep(for: .milliseconds(100)) }
    #expect(try now() == 0, "its sheet never came")
}

/// Files slow to come, another's sheet up by then: that sheet and its file stay, and these come after it
@MainActor @Test func filesComeAfterAnothersSheet() async throws {
    struct Off: Transport { func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) { throw URLError(.notConnectedToInternet) } }
    struct Page: View {
        @State private var source: AddSource?
        var body: some View {
            Color.clear.adding($source) { _ in }
                .task { source = .whiteboard; try? await Task.sleep(for: .seconds(2)); source = .board }
        }
    }
    let tmp = FileManager.default.temporaryDirectory
    func files() throws -> [String] {
        try FileManager.default.subpathsOfDirectory(atPath: tmp.path(percentEncoded: false)).filter { $0.hasPrefix("add-") && $0.contains("/") }
    }
    let before = Set(try files())
    func now() throws -> [String] { try files().filter { !before.contains($0) }.map { ($0 as NSString).lastPathComponent }.sorted() }
    func comes(_ what: () throws -> Bool) async throws -> Bool {
        for _ in 0..<100 { if try what() { return true }; try await Task.sleep(for: .milliseconds(100)) }
        return false
    }
    let scene = try #require(UIApplication.shared.connectedScenes.first as? UIWindowScene), w = UIWindow(windowScene: scene)
    let host = UIHostingController(rootView: Page().environment(Library(api: API(base: URL(string: "https://a.example")!, transport: Off()))))
    w.rootViewController = host
    w.isHidden = false
    defer { w.isHidden = true }
    #expect(try await comes { try now().contains("board.canvas") })
    try await Task.sleep(for: .seconds(1.5)) // past when it would have taken the first's place
    #expect(try now() == ["board.canvas", "whiteboard.ink"])
    let first = try #require(host.presentedViewController)
    first.dismiss(animated: false)
    #expect(try await comes { host.presentedViewController != nil && host.presentedViewController !== first })
    #expect(try now() == ["board.canvas"])
    host.presentedViewController?.dismiss(animated: false)
    #expect(try await comes { try now().isEmpty })
}

/// The files to add stay while their sheet is there, though it is told it disappeared (SwiftUI does, as it comes while
/// the paste sheet goes), and go with it
@MainActor @Test func filesStayWithTheirSheet() async throws {
    struct Off: Transport { func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) { throw URLError(.notConnectedToInternet) } }
    struct Page: View {
        @State private var source: AddSource?
        var body: some View {
            Color.clear.adding($source) { _ in }
                .task { source = .paste; try? await Task.sleep(for: .seconds(2)); source = .whiteboard }
        }
    }
    let tmp = FileManager.default.temporaryDirectory
    func files() throws -> [String] {
        try FileManager.default.subpathsOfDirectory(atPath: tmp.path(percentEncoded: false)).filter { $0.hasPrefix("add-") && $0.contains("/") }
    }
    let before = Set(try files())
    func now() throws -> Int { try files().filter { !before.contains($0) }.count }
    func comes(_ what: () throws -> Bool) async throws -> Bool {
        for _ in 0..<100 { if try what() { return true }; try await Task.sleep(for: .milliseconds(100)) }
        return false
    }
    let scene = try #require(UIApplication.shared.connectedScenes.first as? UIWindowScene), w = UIWindow(windowScene: scene)
    let host = UIHostingController(rootView: Page().environment(Library(api: API(base: URL(string: "https://a.example")!, transport: Off()))))
    w.rootViewController = host
    w.isHidden = false
    defer { w.isHidden = true }
    #expect(try await comes { host.presentedViewController != nil })
    #expect(try await comes { try now() == 1 })
    try await Task.sleep(for: .seconds(2.5)) // its sheet comes, and is told so, by then (the paste sheet's own controller, used again)
    #expect(try now() == 1 && host.presentedViewController != nil, "gone while the sheet is there")
    host.presentedViewController?.dismiss(animated: false)
    #expect(try await comes { try now() == 0 }, "left behind")
}

/// A page keeps the artifact it has while something on its board is in hand, and has what came once it is let go
@Test func heldWhileInHand() {
    let one = edited(), two = edited(title: "2")
    var h = Held()
    #expect(h.of(one) == one && h.of(nil) == nil)
    h.set(true, one)
    h.set(true, two)
    #expect(h.of(two) == one && h.of(nil) == one)
    h.set(false, two)
    #expect(h.of(two) == two)
}

/// A comment is about what it was begun on: a new version that comes, or the video playing on, doesn't move it
@Test func commentStaysWhereItWasBegun() throws {
    var u = Unsent()
    #expect(u.about(shown: 2, versions: [1, 2], now: 5) == CommentAbout(version: 2, at: 5))
    u.on = CommentAbout(version: 1, at: 15.4)
    #expect(u.about(shown: 1, versions: [1], now: 40) == CommentAbout(version: 1, at: 15.4))
    #expect(u.about(shown: 2, versions: [1, 2], now: 40) == CommentAbout(version: 1, at: 15.4))
    #expect(u.about(shown: 2, versions: [2], now: 40) == CommentAbout(version: 2, at: 40)) // that version deleted
    #expect(u.about(shown: 2, versions: [1, 2], now: nil, selected: .node("n")) == CommentAbout(version: 2, spot: .node("n")))
    u.on = CommentAbout(version: 1, spot: .node("n"))
    #expect(u.about(shown: 1, versions: [1], now: nil).spot == .node("n") && u.about(shown: 2, versions: [1, 2], now: nil).version == 1)
    u.on = CommentAbout(version: 1) // begun before the video was ready
    #expect(u.about(shown: 1, versions: [1], now: 3).at == 3)
    #expect(CommentAbout(version: 1, at: 15.4).begun(shown: 2, now: 40) == "v1 0:15" && CommentAbout(version: 1).begun(shown: 2, now: nil) == "v1")
    #expect(CommentAbout(version: 2, at: 15.4).begun(shown: 2, now: 40) == "0:15" && CommentAbout(version: 2, at: 15.4).begun(shown: 2, now: 15.9) == nil)
    #expect(CommentAbout(version: 2, at: 15.4).begun(shown: 2, now: nil) == nil)
    // An older app's, without a version: about what is shown, its moment and node kept
    let old = try PropertyListDecoder().decode(Unsent.self, from: PropertyListSerialization.data(fromPropertyList: ["text": "x", "at": 42.5], format: .binary, options: 0))
    #expect(old.about(shown: 3, versions: [3], now: 1) == CommentAbout(version: 3, at: 42.5))
    u.text = "x"
    #expect(try PropertyListDecoder().decode(Unsent.self, from: PropertyListEncoder().encode(u)).on == u.on)
    // Sent on a node, its answer lost, then a newer version shown with the node still selected: sent again as it was
    // (the server has it once); another node selected, it is another
    u.on = CommentAbout(version: 1, spot: .node("n"))
    u.cid = "0123abcd"
    #expect(u.about(shown: 2, versions: [1, 2], now: nil, selected: .node("n")) == CommentAbout(version: 1, spot: .node("n")))
    #expect(u.about(shown: 2, versions: [1, 2], now: nil, selected: .node("m")) == CommentAbout(version: 2, spot: .node("m")))
    // Its version deleted since: as it was all the same (the server may have it); not sent, about the one shown
    #expect(u.about(shown: 2, versions: [2], now: nil) == CommentAbout(version: 1, spot: .node("n")))
    // Sent with no moment (its video not read yet), its answer lost: sent again with none, not the moment now
    var t = Unsent(); t.on = CommentAbout(version: 2); t.cid = "0123abcd"
    #expect(t.about(shown: 2, versions: [1, 2], now: 12) == CommentAbout(version: 2))
}

/// Sent, its answer lost, its version deleted then: sent again as it was, the server has it, or (never come) says 404,
/// and the next 送る is about the version shown. Once either way
@MainActor @Test func unsentOnceItsVersionGone() async throws {
    final class Wire: Transport, @unchecked Sendable {
        var comments: [(id: String, version: Int)] = [], posts: [(id: String, version: Int)] = [], lost = true, arrives = true, versions = [1, 2]
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            let answer = { (s: String, code: Int) in (Data(s.utf8), HTTPURLResponse(url: r.url!, statusCode: code, httpVersion: nil, headerFields: nil)!) }
            if r.httpMethod == "POST" { // as store.AddComment: the id looked for before the version
                let b = try #require(JSONSerialization.jsonObject(with: r.httpBody ?? Data()) as? [String: Any]), id = b["id"] as? String ?? "", v = b["version"] as? Int ?? 0
                posts.append((id, v))
                if let c = comments.first(where: { $0.id == id }) { if c.version != v { return answer("other contents", 409) } }
                else if arrives { if !versions.contains(v) { return answer("not found", 404) }; comments.append((id, v)) }
                if lost { throw URLError(.networkConnectionLost) }
            }
            let vs = versions.map { #"{"version":\#($0),"entry":"i.html","files":[],"created":"2026-12-19T00:00:00Z"}"# }.joined(separator: ",")
            if r.url?.path() == "/api/artifacts" { return answer(#"{"artifacts":[],"files_url":"https://f.example","version":"v0.107.0"}"#, 200) }
            return answer(#"{"artifact":{"id":"a","title":"T","entry":"i.html","version":2,"files":[],"versions":[\#(vs)],"comments":[]}}"#, 200)
        }
    }
    for came in [true, false] {
        let wire = Wire(), lib = Library(api: API(base: URL(string: "https://a.example")!, transport: wire))
        let about = { lib.unsent["a"]?.about(shown: 2, versions: lib.details["a"]?.versions.map(\.version) ?? [], now: nil) ?? CommentAbout(version: 0) }
        await lib.open("a")
        lib.write("a") { $0.text = "大きく"; $0.on = CommentAbout(version: 1) }
        wire.arrives = came
        await #expect(throws: URLError.self) { try await lib.sendComment("a", about: about()) }
        (wire.lost, wire.arrives, wire.versions) = (false, true, [2])
        await lib.open("a")
        if !came {
            await #expect(throws: APIError.self) { try await lib.sendComment("a", about: about()) }
            #expect(lib.unsent["a"]?.text == "大きく" && lib.unsent["a"]?.cid == nil, "kept, to send about the one shown")
        }
        try await lib.sendComment("a", about: about())
        #expect(wire.posts.map(\.version) == (came ? [1, 1] : [1, 1, 2]) && Set(wire.posts.prefix(2).map(\.id)).count == 1, "\(came)")
        #expect(wire.comments.map(\.version) == [came ? 1 : 2] && lib.unsent["a"] == nil, "\(came)")
    }
}

/// An upload's key: the same while it is the same upload, so one sent again (its answer lost: offline, 408, 5xx) is
/// made once; another when what was typed changed, or the server said this one's is spent (400, 410)
@Test func uploadKeys() {
    var k = UploadKey()
    let t = UploadTarget.new(title: "T", tags: [], project: ""), first = k.key(t)
    #expect(k.key(t) == first && k.key(.new(title: "U", tags: [], project: "")) != first)
    for (e, anew) in [(URLError(.timedOut) as any Error, false), (APIError(status: 408, message: ""), false), (APIError(status: 503, message: ""), false), (APIError(status: 400, message: ""), true), (APIError(status: 410, message: ""), true)] {
        let before = k.key(t)
        k.failed(e)
        #expect((k.key(t) != before) == anew, "\(e)")
    }
}

/// A comment the server has, its answer lost on the way (the app left, the line cut), isn't added twice: sent again
/// with its own id, by 送る again or after the app is opened again. One that never came to it is sent; one changed
/// since its answer was lost is another, sent with a new id; one on an artifact deleted stays, for when it is put
/// back. A server before v0.107 is sent no id (it refuses one): one whose answer was lost is looked for as v0.106 did
/// (and one v0.106 left)
@MainActor @Test func unsentOnce() async throws {
    final class Wire: Transport, @unchecked Sendable {
        var comments: [(id: String, text: String)] = [], posts: [[String: Any]] = [], lost = true, arrives = true, release = "v0.107.0", list = true
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            let answer = { (s: String, code: Int) in (Data(s.utf8), HTTPURLResponse(url: r.url!, statusCode: code, httpVersion: nil, headerFields: nil)!) }
            if r.httpMethod == "POST" { // as the server: an id it has is answered as it is, nothing added; with other words, 409
                let b = try #require(JSONSerialization.jsonObject(with: r.httpBody ?? Data()) as? [String: Any]), text = b["text"] as? String ?? ""
                posts.append(b)
                if let id = b["id"] as? String, let c = comments.first(where: { $0.id == id }) {
                    if c.text != text { return answer("other contents", 409) }
                } else if arrives { comments.append((b["id"] as? String ?? "s\(comments.count)", text)) }
                if lost { throw URLError(.networkConnectionLost) }
            }
            let cs = comments.map { #"{"id":"\#($0.id)","version":1,"text":"\#($0.text)","by":"me","created":"2026-12-19T00:00:00Z"}"# }.joined(separator: ",")
            let a = #"{"id":"a","title":"T","entry":"i.html","version":1,"files":[],"versions":[],"comments":[\#(cs)]}"#
            if r.url?.path() == "/api/artifacts" { guard list else { throw URLError(.cannotConnectToHost) }; return answer(#"{"artifacts":[],"files_url":"https://f.example","version":"\#(release)"}"#, 200) }
            return answer(r.httpMethod == "DELETE" ? "{}" : #"{"artifact":\#(a)}"#, 200)
        }
    }
    let file = FileManager.default.temporaryDirectory.appending(path: "once-\(UUID().uuidString)/a.json")
    defer { try? FileManager.default.removeItem(at: file.deletingLastPathComponent()) }
    let wire = Wire(), api = API(base: URL(string: "https://a.example")!, transport: wire)
    let ids = { wire.posts.map { $0["id"] as? String } }
    wire.comments = [("c0", "大きく")] // the same words before: not this one
    let lib = Library(api: api, drafts: file)
    await lib.open("a")
    lib.write("a") { $0.text = "大きく "; $0.on = CommentAbout(version: 1, at: 42, spot: .node("n")) }
    wire.arrives = false
    await #expect(throws: URLError.self) { try await lib.sendComment("a", about: CommentAbout(version: 1)) }
    wire.arrives = true
    await #expect(throws: URLError.self) { try await lib.sendComment("a", about: CommentAbout(version: 1)) }
    #expect(wire.posts.count == 2 && wire.comments.count == 2) // it wasn't there: sent
    let first = try #require(ids()[0])
    #expect(ids() == [first, first] && first.count == 8 && first.allSatisfy(\.isHexDigit))
    let again = Library(api: api, drafts: file)
    #expect(again.unsent["a"]?.text == "大きく " && again.unsent["a"]?.cid == first && again.unsent["a"]?.on == CommentAbout(version: 1))
    wire.lost = false
    try await again.sendComment("a", about: CommentAbout(version: 1))
    #expect(ids() == [first, first, first] && wire.comments.count == 2 && again.unsent["a"] == nil && again.details["a"]?.comments?.count == 2)
    again.write("a") { $0.text = "大きく" } // meant again: sent, as another
    try await again.sendComment("a", about: CommentAbout(version: 1))
    #expect(wire.posts.count == 4 && ids()[3] != first && wire.comments.count == 3 && again.unsent["a"] == nil)
    // Changed after its answer was lost: what came is the first words; these go as another
    wire.lost = true
    again.write("a") { $0.text = "x" }
    await #expect(throws: URLError.self) { try await again.sendComment("a", about: CommentAbout(version: 1)) }
    wire.lost = false
    again.write("a") { $0.text = "xy" }
    try await again.sendComment("a", about: CommentAbout(version: 1))
    #expect(wire.comments.suffix(2).map(\.text) == ["x", "xy"] && ids()[5] == ids()[4] && ids()[6] != ids()[4] && again.unsent["a"] == nil)
    // Its answer lost, and the list not read as the app opens again: sent with its id still
    wire.lost = true
    again.write("a") { $0.text = "未知" }
    await #expect(throws: URLError.self) { try await again.sendComment("a", about: CommentAbout(version: 1)) }
    (wire.lost, wire.list) = (false, false)
    try await Library(api: api, drafts: file).sendComment("a", about: CommentAbout(version: 1))
    wire.list = true
    #expect(ids()[7] != nil && ids()[8] == ids()[7] && wire.comments.filter { $0.text == "未知" }.count == 1)
    // An older server: no id
    wire.release = "v0.106.0"
    let old = Library(api: api)
    old.write("a") { $0.text = "古い" }
    try await old.sendComment("a", about: CommentAbout(version: 1))
    #expect(wire.posts.last?["id"] == nil && wire.comments.last?.text == "古い")
    // Its answer lost: looked for among the comments that came since (the same words before aren't it); there, not
    // sent again, after the server is updated too; not there, sent
    let other = file.deletingLastPathComponent().appending(path: "b.json")
    for (came, updated) in [(true, false), (true, true), (false, false), (false, true)] {
        wire.release = "v0.106.0"
        let lib = Library(api: api, drafts: other)
        await lib.open("a")
        lib.write("a") { $0.text = "古い" }
        (wire.lost, wire.arrives) = (true, came)
        await #expect(throws: URLError.self) { try await lib.sendComment("a", about: CommentAbout(version: 1)) }
        (wire.lost, wire.arrives) = (false, true)
        if updated { wire.release = "v0.107.0" }
        let n = wire.posts.count, m = wire.comments.count
        try await Library(api: api, drafts: other).sendComment("a", about: CommentAbout(version: 1))
        #expect(wire.posts.count == n + (came ? 0 : 1) && wire.comments.count == m + (came ? 0 : 1), "\(came) \(updated)")
        #expect(came || (wire.posts.last?["id"] != nil) == updated, "\(came) \(updated)")
        #expect(Library(api: api, drafts: other).unsent["a"] == nil)
    }
    // One v0.106 left, sent and its answer not heard (the comments there were before it, no id): looked for as it did
    wire.release = "v0.107.0"
    for came in [true, false] {
        let before = wire.comments.map(\.id), text = "前の\(came)"
        if came { wire.comments.append(("v106", text)) }
        let plist: [String: Any] = ["a": ["text": text, "tried": before]]
        try PropertyListSerialization.data(fromPropertyList: plist, format: .binary, options: 0).write(to: other.appendingPathExtension("unsent"))
        let n = wire.posts.count, left = Library(api: api, drafts: other)
        #expect(left.unsent["a"]?.tried == before)
        try await left.sendComment("a", about: CommentAbout(version: 1))
        #expect(wire.posts.count == n + (came ? 0 : 1) && wire.comments.filter { $0.text == text }.count == 1 && left.unsent["a"] == nil, "\(came)")
        #expect(came || (wire.posts.last?["id"] as? String)?.count == 8)
    }
    again.write("a") { $0.text = "x" }
    again.keepUnsent()
    try await again.delete("a", latest: seen(1))
    #expect(Library(api: api, drafts: file).unsent["a"]?.text == "x")
}

/// What can't be read takes nothing else with it, and what can't be read now (not damaged) isn't written over
@MainActor @Test func unsentDamaged() async throws {
    let file = FileManager.default.temporaryDirectory.appending(path: "bad-\(UUID().uuidString)/a.json"), typed = file.appendingPathExtension("unsent")
    defer { try? FileManager.default.removeItem(at: file.deletingLastPathComponent()) }
    let path = { (u: URL) in u.path(percentEncoded: false) }
    try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
    let api = API(base: URL(string: "https://a.example")!)
    let plist: [String: Any] = ["a": ["text": "大きく"], "b": ["text": "x", "pics": [Data("no".utf8)], "question": "q"], "c": 1] // a: an older app's, without the rest
    try PropertyListSerialization.data(fromPropertyList: plist, format: .binary, options: 0).write(to: typed)
    for _ in 0..<2 { // and as written again without c
        let lib = Library(api: api, drafts: file)
        #expect(lib.unsent.count == 2 && lib.unsent["a"]?.text == "大きく" && lib.unsent["b"]?.text == "x" && lib.unsent["b"]?.question == "q" && lib.unsent["b"]?.pics.isEmpty == true)
    }
    #expect(try FileManager.default.contentsOfDirectory(atPath: path(file.deletingLastPathComponent())).filter { $0.contains("unread") }.count == 1)
    let board = Data(#"{"x":1}"#.utf8)
    try board.write(to: file)
    for u in [file, typed] { try FileManager.default.setAttributes([.posixPermissions: 0], ofItemAtPath: path(u)) }
    let locked = Library(api: api, drafts: file)
    #expect(locked.drafts.isEmpty && locked.unsent.isEmpty && locked.draftsSaveFailed)
    locked.keepDrafts(); locked.keepUnsent()
    for u in [file, typed] { try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path(u)) }
    #expect(try Data(contentsOf: file) == board)
    #expect(Library(api: api, drafts: file).unsent.count == 2)
}

/// A question that got no word of an answer is given back; one answered in part isn't
@MainActor @Test func askGivenBack() async throws {
    final class Wire: Transport, @unchecked Sendable {
        var says: [String]
        init(_ s: [String]) { says = s }
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) { throw URLError(.notConnectedToInternet) }
        func lines(_ r: URLRequest) async throws -> (HTTPURLResponse, AsyncThrowingStream<String, any Error>) {
            let says = says
            return (HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!, AsyncThrowingStream { c in
                for s in says { c.yield(s) }
                c.finish(throwing: URLError(.networkConnectionLost))
            })
        }
    }
    for (says, back) in [([], true), ([#"{"t":"はい"}"#], false)] {
        let talk = AskTalk()
        talk.reset("a/1")
        var said: [Bool] = []
        talk.ask("?", at: nil, api: API(base: URL(string: "https://a.example")!, transport: Wire(says)), id: "a", version: 1) { said.append($0) }
        for _ in 0..<200 where talk.answering { try await Task.sleep(for: .milliseconds(10)) }
        #expect(said == [!back] && !talk.answering)
    }
}

/// A draft is written a second after its last change too: an app ended without going to the background (a crash,
/// an update) keeps it; thrown away meanwhile, it isn't written back
@MainActor @Test func boardDraftsWrittenSoon() async throws {
    let file = FileManager.default.temporaryDirectory.appending(path: "drafts-\(UUID().uuidString)/a.json")
    defer { try? FileManager.default.removeItem(at: file.deletingLastPathComponent()) }
    let api = API(base: URL(string: "https://a.example")!)
    let d = BoardDraft(base: 2, name: "b.canvas", board: try Board(Data(#"{"nodes":[]}"#.utf8)))
    let lib = Library(api: api, drafts: file)
    lib.keep("a", draft: d)
    try await Task.sleep(for: .milliseconds(1400))
    #expect(Library(api: api, drafts: file).drafts == ["a": d])
    lib.keep("b", draft: d)
    lib.keep("a", draft: nil)
    lib.keep("b", draft: nil)
    try await Task.sleep(for: .milliseconds(1400))
    #expect(Library(api: api, drafts: file).drafts.isEmpty)
}

/// Handwriting made is on the phone at once: its editor (the page's) lets its own copy go as it is handed over
@MainActor @Test func handwritingDraftWrittenAtOnce() throws {
    let file = FileManager.default.temporaryDirectory.appending(path: "drafts-\(UUID().uuidString)/a.json")
    defer { try? FileManager.default.removeItem(at: file.deletingLastPathComponent()) }
    let api = API(base: URL(string: "https://a.example")!), lib = Library(api: api, drafts: file)
    var d = BoardDraft(base: 2, name: "b.canvas", board: try Board(Data(#"{"nodes":[]}"#.utf8)))
    lib.keep("a", draft: d)
    #expect(Library(api: api, drafts: file).drafts.isEmpty, "a move: with the next ones, a second after")
    _ = d.board.putInk("handwriting/1.ink", CGRect(x: 0, y: 0, width: 40, height: 40), node: nil)
    d.files["handwriting/1.ink"] = Data("ink".utf8)
    lib.keep("a", draft: d)
    #expect(Library(api: api, drafts: file).drafts == ["a": d])
}

/// A note moved, an agent's version read meanwhile, moved back to where it was (no draft then) and on: the draft is
/// still of the version the move began on, so its save asks first. One begun before a save ended goes on from that save
@MainActor @Test func moveGoesOnFromWhereItBegan() throws {
    func board(_ x: Int, _ by: String) throws -> Board { try Board(Data(#"{"nodes":[{"id":"n","type":"text","text":"\#(by)","x":\#(x),"y":0,"width":100,"height":50}],"edges":[]}"#.utf8)) }
    let lib = Library(api: API(base: URL(string: "https://a.example")!))
    var stored = BoardDraft(base: 3, name: "b.canvas", board: try board(0, "v3")), moving = stored
    func move(_ x: CGFloat) { // as BoardView's move and put
        var d = moving
        d.board.move(["n"], by: CGSize(width: x, height: 0))
        lib.edited("a", BoardDraft(d, files: [:], on: lib.drafts["a"], before: moving.board), stored: stored.board, underPage: false)
    }
    move(20)
    #expect(lib.drafts["a"]?.base == 3)
    stored = BoardDraft(base: 4, name: "b.canvas", board: try board(0, "v4"))
    move(0)
    #expect(lib.drafts["a"] == nil)
    move(30)
    #expect(lib.drafts["a"]?.base == 3 && lib.drafts["a"]?.board.nodes[0].text == "v3")
    // saved as v5, the finger still down
    let sent = try #require(lib.drafts["a"])
    lib.settle("a", sent, saved: 5)
    moving = moving.after((5, sent))
    stored = BoardDraft(base: 5, name: "b.canvas", board: sent.board)
    move(40)
    #expect(lib.drafts["a"]?.base == 5)
    #expect(moving.after((9, BoardDraft(base: 8, name: "b.canvas", board: sent.board))).base == 5, "another draft's save")
}

/// Handwriting is a file node with its PNG in the draft: kept on the phone with it, sent with the board when the
/// board shows it (one drawn, then deleted, isn't), and after the save the draft keeps only what wasn't sent
@MainActor @Test func boardSavesItsHandwriting() async throws {
    final class Server: Transport, @unchecked Sendable {
        var body = ""
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            if r.httpMethod == "POST" { body = String(decoding: r.httpBody ?? Data(), as: UTF8.self) }
            let a = #"{"artifact":{"id":"a","title":"a","entry":"b.canvas","version":2,"versions":[]}}"#
            return (Data(a.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    var b = try Board(Data(#"{"nodes":[]}"#.utf8))
    let shown = Board.handwriting + "s.png", gone = Board.handwriting + "g.png"
    let n = b.addFile(shown, size: CGSize(width: 10, height: 900), at: .zero)
    #expect(b.nodes[0].id == n && b.nodes[0].type == "file" && b.shows(shown) && !b.shows(gone))
    #expect(b.nodes[0].frame.width == Board.minSize.width && b.nodes[0].words == "手書き") // a size the server takes
    let d = BoardDraft(base: 1, name: "b.canvas", board: b, files: [shown: Data("PNG1".utf8), gone: Data("PNG2".utf8)])
    let kept = try JSONDecoder().decode(BoardDraft.self, from: JSONEncoder().encode(d))
    #expect(kept.board == d.board && kept.files == [shown: Data("PNG1".utf8)]) // one it doesn't show is for an undo, which goes with the app
    #expect(try JSONDecoder().decode(BoardDraft.self, from: Data(#"{"base":1,"name":"b.canvas","board":"eyJub2RlcyI6W119"}"#.utf8)).files.isEmpty) // an older app's
    let server = Server()
    let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: server))
    lib.keep("a", draft: d)
    _ = try await lib.save("a", d)
    #expect(server.body.contains("filename=\"b.canvas\"") && server.body.contains("filename=\"\(shown)\"\r\nContent-Type: application/octet-stream\r\n\r\nPNG1\r\n"))
    #expect(!server.body.contains(gone) && !server.body.contains("PNG2"))
    var later = d
    later.board.setColor(n, "1") // edited while it was sent
    lib.keep("a", draft: later)
    lib.settle("a", d, saved: 2)
    #expect(lib.drafts["a"]?.base == 2 && lib.drafts["a"]?.files == [gone: Data("PNG2".utf8)])
}

/// Handwriting edited over and over: the phone keeps its last file alone, the app all of them while it runs (undo), a save heard
/// meanwhile or not
@MainActor @Test func draftKeepsOnlyWhatItShows() throws {
    let file = FileManager.default.temporaryDirectory.appending(path: "drafts-\(UUID().uuidString)/a.json")
    defer { try? FileManager.default.removeItem(at: file.deletingLastPathComponent()) }
    let api = API(base: URL(string: "https://a.example")!), lib = Library(api: api, drafts: file)
    func ink(_ i: Int) -> String { Board.handwriting + "\(i).ink" }
    func board(_ i: Int) throws -> Board { try Board(Data(#"{"nodes":[{"id":"n","type":"file","file":"\#(ink(i))","x":0,"y":0,"width":9,"height":9}]}"#.utf8)) }
    var d = BoardDraft(base: 1, name: "b.canvas", board: try board(0)), size = 0
    for i in 0..<20 {
        d.files[ink(i)] = Data(repeating: UInt8(i), count: 10_000)
        d.board = try board(i)
        lib.keep("a", draft: d)
        lib.keepDrafts()
        let now = try Data(contentsOf: file).count
        if i == 0 { size = now }
        #expect(now < size + 100, "edit \(i): \(now) bytes, \(size) at first")
    }
    #expect(lib.drafts["a"]?.files.count == 20)
    #expect(Library(api: api, drafts: file).drafts["a"]?.files == [ink(19): Data(repeating: 19, count: 10_000)])
    // Undone while it was sent: what the saved version hasn't stays with the draft, on the phone too
    var undone = d
    undone.board = try board(18)
    lib.keep("a", draft: undone)
    lib.settle("a", d, saved: 2)
    lib.keepDrafts()
    #expect(Library(api: api, drafts: file).drafts["a"]?.files == [ink(18): Data(repeating: 18, count: 10_000)])
}

/// A board save whose answer was lost: sent again with its key, it is answered with the version it made, the
/// draft's own, not another's to be asked about or saved over. What was changed since goes on from it, after the app
/// is opened again too
@MainActor @Test func boardSavedAnswerLost() async throws {
    enum Way { case answered, lost, never, broken, late } // late: the one before comes only as it is sent again
    final class Server: Transport, @unchecked Sendable {
        var way = Way.answered, isUnread = false, slow = false, forms: [String] = [], other = false, inks: [Int: String] = [:], posts: [String] = [], boards = [#"{"nodes":[]}"#], done: [String] = []
        var keys: [String] = [], made: [String: (sum: [String], version: Int)] = [:], waiting: (board: String, key: String, sum: [String])?
        var version: Int { boards.count }
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            let path = r.url?.path() ?? ""
            let answer = { (s: String, code: Int) in (Data(s.utf8), HTTPURLResponse(url: r.url!, statusCode: code, httpVersion: nil, headerFields: nil)!) }
            if r.url?.host() == "f.example", path.hasSuffix("x.ink") { return answer("INK1", 200) }
            if r.url?.host() == "f.example", path.hasSuffix("y.ink") { return answer(path.contains("/v2/") ? "INK2" : "none", path.contains("/v2/") ? 200 : 404) }
            if r.url?.host() == "f.example" { return answer(boards[Int(path.split(separator: "/")[1].dropFirst())! - 1], 200) }
            if path == "/api/artifacts", r.httpMethod != "POST" { return answer(#"{"files_url":"https://f.example","artifacts":[]}"#, 200) }
            if slow { slow = false; try await Task.sleep(for: .milliseconds(200)) }
            if path.contains("/comments/") {
                done.append(path)
                if other { boards.append(#"{"nodes":[]}"#); other = false } // someone's, just then
            }
            var v = version
            if path == "/api/artifacts" { // as the server: a key it has is answered with its version, before the base is looked at
                let form = String(decoding: r.httpBody ?? Data(), as: UTF8.self), key = r.value(forHTTPHeaderField: "Idempotency-Key") ?? "", sum = formSum(r)
                let board = form.split(separator: "\r\n").first { $0.hasPrefix("{") }.map(String.init) ?? ""
                posts.append(board)
                forms.append(form)
                keys.append(key)
                if way == .never { waiting = (board, key, sum); throw URLError(.timedOut) }
                if way == .late, let w = waiting { boards.append(w.board); made[w.key] = (w.sum, version); waiting = nil }
                if let m = made[key] {
                    guard m.sum == sum else { return answer("request_id was used for another publish", 400) }
                    guard m.version <= version else { return answer("deleted since", 410) }
                    v = m.version
                } else {
                    let base = form.components(separatedBy: "name=\"base_version\"\r\n\r\n").last?.split(separator: "\r\n").first.map(String.init)
                    guard base == "\(version)" else { return answer("conflict", 409) }
                    boards.append(board)
                    v = version
                    made[key] = (sum, v)
                    if way == .lost { throw URLError(.networkConnectionLost) } // the answer of the one that made it
                    if way == .broken { return answer("bad gateway", 502) }
                }
            }
            let vs = (1...version).map { #"{"version":\#($0),"entry":"b.canvas","files":["b.canvas"\#($0 == 1 ? #","handwriting/x.ink""# : "")\#(inks[$0].map { #","\#($0)""# } ?? "")],"created":"2026-12-06T00:00:00Z"}"# }.joined(separator: ",")
            let c = done.isEmpty ? #","done_in":2"# : ""
            return answer(#"{"artifact":{"id":"a","title":"a","entry":"b.canvas","version":\#(version),"versions":[\#(vs)],"comments":[{"id":"c","version":1,"text":"x","by":"me","created":"2026-12-06T00:00:00Z"\#(c)}]},"version":\#(v)\#(isUnread ? #","unread":true"# : "")}"#, 200)
        }
    }
    func board(_ text: String) throws -> Board { try Board(Data(#"{"nodes":[{"id":"n","type":"text","text":"\#(text)","x":0.1,"y":0,"width":100,"height":100}]}"#.utf8)) }
    let file = FileManager.default.temporaryDirectory.appending(path: "sent-\(UUID().uuidString)/a.json")
    defer { try? FileManager.default.removeItem(at: file.deletingLastPathComponent()) }
    func start() -> (Server, Library, BoardDraft) {
        try? FileManager.default.removeItem(at: file.deletingLastPathComponent()) // nothing kept from the case before
        let s = Server(), d = BoardDraft(base: 1, name: "b.canvas", board: try! board("one"))
        let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: s), drafts: file)
        lib.keep("a", draft: d)
        return (s, lib, d)
    }
    for way in [Way.lost, .broken] {
        let (s, lib, d) = start()
        s.way = way
        await #expect(throws: (any Error).self) { try await lib.send("a", d) }
        #expect(lib.drafts["a"] == d && s.version == 2)
        s.way = .answered
        let c = try await lib.send("a", d) // saved already: answered as it was, nothing made again nor asked about
        #expect(c.version == 2 && s.version == 2 && s.posts.count == 2 && Set(s.keys).count == 1 && !s.keys[0].isEmpty)
        #expect(lib.drafts["a"] == nil && lib.unheard.isEmpty && lib.details["a"]?.version == 2)
    }
    do { // changed since, the app opened again: sent again with its key, and what was changed goes on from its version
        let (s, lib, d) = start()
        s.way = .lost
        await #expect(throws: URLError.self) { try await lib.send("a", d) }
        lib.keepDrafts()
        s.way = .answered
        let again = Library(api: lib.api, drafts: file)
        var more = try #require(again.drafts["a"])
        more.board = try board("two")
        again.keep("a", draft: more)
        #expect(try await again.send("a", more).version == 3)
        #expect(s.posts.count == 3 && s.keys[1] == s.keys[0] && s.keys[2] != s.keys[0] && s.version == 3 && s.boards.last == s.posts.last && again.drafts["a"] == nil)
        #expect(!FileManager.default.fileExists(atPath: file.appendingPathExtension("sent").path(percentEncoded: false)))
    }
    do { // the app ended (a crash) within a second of the last change, as it was sent: the draft read again is the
        // one sent, not the one before it, taken for a change made since
        let (s, lib, d) = start()
        lib.keepDrafts()
        var more = d
        more.board = try board("two")
        lib.keep("a", draft: more) // not on the phone yet
        s.way = .lost
        await #expect(throws: URLError.self) { try await lib.send("a", more) }
        lib.close() // nothing written after
        s.way = .answered
        let again = Library(api: lib.api, drafts: file)
        #expect(again.drafts["a"] == more)
        #expect(try await again.resend("a")?.version == 2)
        #expect(again.drafts["a"] == nil && s.version == 2)
    }
    do { // what was read for it (the handwriting a restored board shows) is kept with it: after the app opened again, the same is sent
        let (s, lib, _) = start()
        s.boards.append(#"{"nodes":[]}"#) // v2, without v1's handwriting
        await lib.refresh()
        await lib.open("a")
        var b = try board("one")
        _ = b.addFile(Board.handwriting + "x.ink", size: CGSize(width: 100, height: 100), at: .zero)
        let d = BoardDraft(base: 2, name: "b.canvas", board: b, restored: 1)
        lib.keep("a", draft: d)
        s.way = .lost
        await #expect(throws: URLError.self) { try await lib.send("a", d) }
        lib.keepDrafts()
        s.way = .answered
        let again = Library(api: lib.api, drafts: file) // knows no versions yet: nothing read again
        #expect(try await again.send("a", try #require(again.drafts["a"])).version == 3)
        #expect(s.version == 3 && s.forms.count == 2 && s.forms.allSatisfy { $0.contains("INK1") } && again.drafts["a"] == nil)
    }
    do { // a version came, the answer lost: sent again, it is that one; only what was changed since is left, on it
        let (s, lib, d) = start()
        s.way = .lost
        await #expect(throws: URLError.self) { try await lib.send("a", d) }
        s.way = .answered
        var more = d
        more.board = try board("two")
        lib.keep("a", draft: more)
        #expect(try await lib.resend("a")?.version == 2)
        #expect(lib.drafts["a"]?.base == 2 && lib.drafts["a"]?.board == more.board && lib.unheard.isEmpty && s.version == 2)
        #expect(try await lib.resend("a") == nil)
    }
    do { // not heard again: kept, and sent again with the same key till it is
        let (s, lib, d) = start()
        s.way = .lost
        await #expect(throws: URLError.self) { try await lib.send("a", d) }
        s.way = .never
        await #expect(throws: URLError.self) { try await lib.send("a", d) }
        #expect(lib.unheard["a"] != nil && lib.drafts["a"] == d)
        s.way = .answered
        #expect(try await lib.send("a", d).version == 2)
        #expect(s.version == 2 && s.keys.count == 3 && Set(s.keys).count == 1 && lib.unheard.isEmpty && lib.drafts["a"] == nil)
    }
    do { // saved, the answer lost, and that version deleted since (on the Mac): not made again, and said; the draft
        // stays, to be saved anew
        let (s, lib, d) = start()
        s.way = .lost
        await #expect(throws: URLError.self) { try await lib.send("a", d) }
        s.boards.removeLast()
        s.way = .answered
        await #expect { try await lib.send("a", d) } throws: { ($0 as? APIError)?.status == 410 }
        #expect(s.version == 1 && lib.drafts["a"] == d && lib.unheard.isEmpty)
        #expect(try await lib.send("a", d).version == 2)
        #expect(Set(s.keys).count == 2 && lib.drafts["a"] == nil)
    }
    do { // its key the server's for something else: said, let go, the draft kept
        let (s, lib, d) = start()
        s.way = .lost
        await #expect(throws: URLError.self) { try await lib.send("a", d) }
        s.made[s.keys[0]]?.sum = ["other"]
        s.way = .answered
        await #expect { try await lib.send("a", d) } throws: { ($0 as? APIError)?.status == 400 }
        #expect(s.version == 2 && lib.drafts["a"] == d && lib.unheard.isEmpty)
    }
    do { // handwriting taken off and saved, the answer lost, then back by undo: its file goes with it, from the version that has it
        let (s, lib, d) = start()
        s.way = .lost
        await #expect(throws: URLError.self) { try await lib.send("a", d) }
        s.way = .answered
        var more = d
        _ = more.board.addFile(Board.handwriting + "x.ink", size: CGSize(width: 100, height: 100), at: .zero)
        lib.keep("a", draft: more)
        #expect(try await lib.send("a", more).version == 3)
        #expect(s.forms.last?.contains("INK1") == true)
    }
    do { // the same, with one drawn in a version whose answer was lost too: only that version has it
        let (s, lib, d) = start(), ink = Board.handwriting + "y.ink"
        func save(_ b: Board, _ files: [String: Data] = [:]) async throws {
            var now = try #require(lib.drafts["a"])
            now.board = b
            now.files.merge(files) { $1 }
            lib.keep("a", draft: now)
            await #expect(throws: URLError.self) { try await lib.send("a", now) }
        }
        s.way = .lost
        var drawn = d.board
        _ = drawn.addFile(ink, size: CGSize(width: 100, height: 100), at: .zero)
        s.inks[2] = ink
        try await save(drawn, [ink: Data("INK2".utf8)])
        try await save(try board("without it"))
        #expect(s.version == 3)
        s.way = .answered
        var back = try #require(lib.drafts["a"])
        back.board = drawn
        lib.keep("a", draft: back)
        #expect(try await lib.send("a", back).version == 4)
        #expect(s.forms.last?.contains("INK2") == true)
    }
    do { // over another's version with the same board as the draft's: the draft's own is the one after it
        let (s, lib, d) = start()
        s.boards.append(String(decoding: try d.board.data(), as: UTF8.self))
        let request = try #require(lib.conflictRequest("a", draft: d))
        await lib.refresh()
        let review = try await lib.review(request, files: URL(string: "https://f.example")!)
        s.way = .lost
        await #expect(throws: URLError.self) { try await lib.send("a", d, review: review) }
        #expect(try await lib.resend("a")?.version == 3)
    }
    do { // and one drawn since the version it was first made from: from the newest that has it
        let vs = [(1, ["b.canvas"]), (2, ["b.canvas", "handwriting/y.ink"]), (3, ["b.canvas"])].map { VersionInfo(version: $0.0, entry: "b.canvas", files: $0.1, created: .now) }
        let a = Artifact(id: "a", title: "a", entry: "b.canvas", version: 3, versions: vs)
        #expect(a.version(with: "handwriting/y.ink", restored: 1) == 2 && a.version(with: "b.canvas", restored: 1) == 1 && a.version(with: "z", restored: 1) == nil)
    }
    do { // a version just made, read as another read of it is under way: known to be unread, to be marked read as it is shown
        let (s, lib, _) = start()
        s.isUnread = true
        s.slow = true // the first answers last
        let other = Task { await lib.open("a") }
        while s.slow { try await Task.sleep(for: .milliseconds(5)) }
        try await lib.read("a")
        _ = await other.value
        #expect(lib.unread == ["a"])
    }
    do { // all of it undone, then an agent's version came: a redo goes on the draft's own version, so its save is
        // refused (and reviewed), not put over the new one. A change made on the new one goes on it
        let (s, lib, d) = start(), empty = try Board(Data(#"{"nodes":[]}"#.utf8))
        lib.edited("a", BoardDraft(BoardDraft(base: 1, name: d.name, board: empty), files: [:], on: d, before: nil), stored: empty, underPage: false)
        #expect(lib.drafts["a"] == nil)
        s.boards.append(String(decoding: try board("agent's").data(), as: UTF8.self))
        let theirs = try board("agent's"), onNew = BoardDraft(base: 2, name: d.name, board: d.board), redone = BoardDraft(onNew, files: [:], on: d, before: theirs)
        #expect(redone.base == 1 && redone.was == d.was)
        lib.edited("a", redone, stored: theirs, underPage: false)
        await #expect { try await lib.send("a", try #require(lib.drafts["a"])) } throws: { ($0 as? APIError)?.status == 409 }
        #expect(s.version == 2 && lib.drafts["a"] == redone && lib.unheard.isEmpty)
        let fresh = BoardDraft(onNew, files: [:], on: nil, before: theirs)
        #expect(fresh.base == 2 && fresh.was == theirs)
        #expect(BoardDraft(BoardDraft(base: 2, name: d.name, board: theirs), files: [:], on: redone, before: d.board).base == 1, "a change on a draft: on its version")
    }
    do { // said to have failed, so all of it undone: that takes the version back once it is heard
        let (s, lib, d) = start(), base = try Board(Data(#"{"nodes":[]}"#.utf8))
        var undone = d
        undone.board = base
        lib.edited("a", undone, stored: base, underPage: false)
        #expect(lib.drafts["a"] == nil) // nothing sent: nothing to save
        lib.keep("a", draft: d)
        s.way = .lost
        await #expect(throws: URLError.self) { try await lib.send("a", d) }
        lib.edited("a", undone, stored: base, underPage: false)
        s.way = .answered
        #expect(try await lib.resend("a")?.version == 2)
        #expect(lib.drafts["a"]?.base == 2 && lib.drafts["a"]?.board == base)
        lib.keep("a", draft: nil) // thrown away: nothing sent again any more
        #expect(lib.unheard.isEmpty)
    }
    do { // it never came: sent again, and another's version is still another's
        let (s, lib, d) = start()
        s.way = .never
        await #expect(throws: URLError.self) { try await lib.send("a", d) }
        #expect(lib.unheard["a"] != nil && lib.drafts["a"] == d)
        s.way = .answered
        s.boards.append(#"{"nodes":[{"id":"x","type":"text","text":"theirs","x":0,"y":0,"width":100,"height":100}]}"#)
        await #expect { try await lib.send("a", d) } throws: { ($0 as? APIError)?.status == 409 }
        #expect(s.version == 2 && lib.drafts["a"] == d && s.posts.count == 2 && lib.unheard.isEmpty) // asked about, not sent once more
    }
    do { // it comes only as it is sent again
        let (s, lib, d) = start()
        s.way = .never
        await #expect(throws: URLError.self) { try await lib.send("a", d) }
        s.way = .late
        #expect(try await lib.send("a", d).version == 2)
        #expect(s.version == 2 && lib.drafts["a"] == nil)
    }
    do { // refused at once: nothing to send again
        let (s, lib, d) = start()
        s.boards.append(#"{"nodes":[]}"#)
        await #expect(throws: APIError.self) { try await lib.send("a", d) }
        #expect(lib.unheard.isEmpty && lib.drafts["a"] == d)
        // saved over it, the answer lost: what v2 addressed is open again (by the app: the server is an older one)
        let request = try #require(lib.conflictRequest("a", draft: d))
        let review = try await lib.review(request, files: URL(string: "https://f.example")!)
        s.way = .lost
        await #expect(throws: URLError.self) { try await lib.send("a", d, review: review) }
        #expect(s.done.isEmpty && lib.isCurrent(request))
        s.way = .answered
        #expect(try await lib.send("a", d, review: review).version == 3)
        #expect(s.version == 3 && s.done == ["/api/artifacts/a/comments/c"] && lib.details["a"]?.openComments == 1)
    }
    do { // another's version comes as the comments are opened again: the draft's own is the one before it
        let (s, lib, d) = start()
        s.boards.append(#"{"nodes":[]}"#)
        lib.keep("a", draft: d)
        let request = try #require(lib.conflictRequest("a", draft: d))
        await lib.refresh()
        let review = try await lib.review(request, files: URL(string: "https://f.example")!)
        s.other = true
        #expect(try await lib.send("a", d, review: review).version == 3)
        #expect(s.version == 4)
    }
    do { // ponytail: one sent by the app before keys, its answer not heard: found among the versions by its board,
        // or never there, let go and sent anew
        for landed in [true, false] {
            let (s, lib, d) = start()
            lib.keepDrafts()
            try JSONEncoder().encode(["a": SentBoard(draft: d, over: nil, key: nil)]).write(to: file.appendingPathExtension("sent"))
            if landed { s.boards.append(String(decoding: try d.board.data(), as: UTF8.self)) }
            let again = Library(api: lib.api, drafts: file)
            #expect(again.unheard["a"] != nil && again.unheard["a"]?.key == nil)
            #expect(try await again.send("a", d).version == 2)
            #expect(s.version == 2 && s.posts.count == (landed ? 0 : 1) && again.drafts["a"] == nil && again.unheard.isEmpty)
        }
    }
}

/// A board's files go in their names' order, whatever order its dictionary keeps them in (another each time the app
/// opens): sent again, it is the same body
@MainActor @Test func boardFilesGoInOrder() async throws {
    final class Server: Transport, @unchecked Sendable {
        var files: [[String]] = []
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            if r.httpMethod == "POST" { files.append(formParts(r).compactMap(\.file)) }
            return (Data(#"{"artifact":{"id":"a","title":"a","entry":"b.canvas","version":2,"versions":[]},"version":2}"#.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let names = (0..<40).map { Board.handwriting + "\($0).ink" }
    var b = Board()
    for (i, n) in names.enumerated() { _ = b.putInk(n, CGRect(x: 0, y: Double(i) * 30, width: 50, height: 20)) }
    var one: [String: Data] = [:], two: [String: Data] = [:]
    two.reserveCapacity(1000)
    for n in names { one[n] = Data(n.utf8) }
    for n in names.reversed() { two[n] = Data(n.utf8) }
    let server = Server()
    let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: server))
    for files in [one, two] { _ = try await lib.save("a", BoardDraft(base: 1, name: "b.canvas", board: b, files: files)) }
    #expect(server.files.count == 2 && server.files.allSatisfy { $0 == ["b.canvas"] + names.sorted() })
}

/// An older board restored (この版に戻す) and saved: the handwriting it shows that the latest no longer has goes with
/// it, read from that version (the server keeps the latest's files, not one a board stopped showing)
@MainActor @Test func boardRestoredSendsItsHandwriting() async throws {
    final class Server: Transport, @unchecked Sendable {
        var body = "", fetched: [String] = []
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            let path = r.url?.path() ?? "", ok = { (s: String) in (Data(s.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!) }
            if r.httpMethod == "POST" { body = String(decoding: r.httpBody ?? Data(), as: UTF8.self) }
            if r.url?.host() == "f.example" { fetched.append(path); return ok("INK1") }
            if path == "/api/artifacts", r.httpMethod != "POST" { return ok(#"{"files_url":"https://f.example","artifacts":[]}"#) }
            return ok(#"{"artifact":{"id":"a","title":"a","entry":"b.canvas","version":3,"versions":[{"version":1,"entry":"b.canvas","files":["b.canvas","handwriting/old.ink","handwriting/x.png"],"created":"2026-12-06T00:00:00Z"},{"version":3,"entry":"b.canvas","files":["b.canvas","handwriting/kept.ink"],"created":"2026-12-07T00:00:00Z"}]}}"#)
        }
    }
    let server = Server()
    let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: server))
    await lib.refresh()
    await lib.open("a")
    var b = try Board(Data(#"{"nodes":[]}"#.utf8))
    b.putInk("handwriting/old.ink", CGRect(x: 0, y: 0, width: 50, height: 20))
    b.putInk("handwriting/kept.ink", CGRect(x: 0, y: 40, width: 50, height: 20))
    lib.restore("a", BoardDraft(base: 1, name: "b.canvas", board: b), latest: 3)
    let d = try #require(lib.drafts["a"])
    #expect(d.base == 3 && d.restored == 1)
    #expect(try JSONDecoder().decode(BoardDraft.self, from: JSONEncoder().encode(d)) == d, "kept on the phone with it")
    _ = try await lib.save("a", d)
    #expect(server.fetched == ["/a/v1/handwriting/old.ink"], "only what it shows and the latest lacks")
    #expect(server.body.contains("filename=\"handwriting/old.ink\"\r\nContent-Type: application/octet-stream\r\n\r\nINK1\r\n"))
    #expect(!server.body.contains("x.png") && !server.body.contains("filename=\"handwriting/kept.ink\""))
}

/// The server's word that a version was published reads the list again, each time; a stream it refuses (not the
/// owner's) reads nothing, and isn't asked again at once
@MainActor @Test func listening() async throws {
    final class Server: Transport, @unchecked Sendable {
        let status: Int
        var events: [URLRequest] = [], lists = 0
        init(_ status: Int) { self.status = status }
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            let list = r.url?.path() == "/api/artifacts"
            if list { lists += 1 }
            let body = list ? #"{"files_url":"https://f.example","artifacts":[]}"# : "{}"
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
        func lines(_ r: URLRequest) async throws -> (HTTPURLResponse, AsyncThrowingStream<String, any Error>) {
            events.append(r)
            let all = [":", "data: published", "", ":", "data: published"]
            return (HTTPURLResponse(url: r.url!, statusCode: status, httpVersion: nil, headerFields: nil)!, AsyncThrowingStream { c in all.forEach { c.yield($0) }; c.finish() })
        }
    }
    for (status, lists) in [(200, 2), (403, 0)] {
        let server = Server(status)
        let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: server))
        let t = Task { await lib.listen() }
        try await Task.sleep(for: .milliseconds(300))
        t.cancel()
        let r = try #require(server.events.first)
        #expect(r.url?.path() == "/api/events" && r.timeoutInterval == 60 && r.value(forHTTPHeaderField: "Artitail-App") == API.build)
        #expect(server.lists == lists && server.events.count == 1, "\(status)")
    }
}

/// Videos saved for offline: found again in a folder whose path has a space (Application Support), under a name
/// that keeps the extension's digits (mp4: AVPlayer goes by it), and one whose file is gone isn't listed
@MainActor @Test func savedVideosAreFoundAgain() throws {
    let dir = FileManager.default.temporaryDirectory.appending(path: "saved test \(UUID().uuidString)")
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: dir) }
    let kept = [Saved.Item(artifact: "a1", version: 2, title: "T", entry: "clip.MP4", bytes: 3),
                Saved.Item(artifact: "b2", version: 1, title: "U", entry: "../x.mov", bytes: 3)]
    #expect(kept.map(\.file) == ["a1-v2.MP4", "b2-v1.mov"])
    try Data("abc".utf8).write(to: dir.appending(path: kept[0].file))
    try JSONEncoder().encode(kept).write(to: dir.appending(path: "saved.json"))
    let s = Saved(dir: dir)
    #expect(s.items.map(\.id) == ["a1/v2"])
    #expect(s.local("a1", 2)?.lastPathComponent == "a1-v2.MP4")
    #expect(s.local("b2", 1) == nil)
}

/// A save that ended (the system's download): its file moved into its server's folder and put first in its list;
/// an answer but 200 (its body) is not kept
@MainActor @Test func savedVideoKeptWhenItEnds() throws {
    let root = FileManager.default.temporaryDirectory.appending(path: "saved root \(UUID().uuidString)")
    defer { try? FileManager.default.removeItem(at: root) }
    let tmp = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
    try Data("video".utf8).write(to: tmp)
    let note = Downloads.Note(item: Saved.Item(artifact: "a1", version: 3, title: "T", entry: "c.mp4", bytes: 0), dir: "host")
    let back = try #require(Downloads.Note(String(decoding: JSONEncoder().encode(note), as: UTF8.self))) // as the task's description
    #expect(try !Downloads.keep(tmp, status: 404, back, root: root, current: { "host" }))
    #expect(try !Downloads.keep(tmp, status: 200, back, root: root, current: { nil })) // its server forgotten meanwhile
    #expect(try !Downloads.keep(tmp, status: 200, back, root: root, current: { "other" }))
    #expect(!FileManager.default.fileExists(atPath: root.appending(path: "host").path(percentEncoded: false)))
    #expect(try Downloads.keep(tmp, status: 200, back, root: root, current: { "host" }))
    let s = Saved(dir: root.appending(path: "host"))
    #expect(s.items.map(\.id) == ["a1/v3"] && s.items.first?.bytes == 5)
    #expect(try String(contentsOf: try #require(s.local("a1", 3)), encoding: .utf8) == "video")
    #expect(!FileManager.default.fileExists(atPath: tmp.path(percentEncoded: false)))
    // Its list can't be written (a full disk): not kept, its file not left unlisted, and why said
    try FileManager.default.createDirectory(at: root.appending(path: "full/saved.json"), withIntermediateDirectories: true)
    try Data("video".utf8).write(to: tmp)
    let full = Downloads.Note(item: note.item, dir: "full")
    #expect(throws: (any Error).self) { try Downloads.keep(tmp, status: 200, full, root: root, current: { "full" }) }
    #expect(!FileManager.default.fileExists(atPath: root.appending(path: "full/\(note.item.file)").path(percentEncoded: false)))
}

/// A forget while a save ends: the address is read under the lock the forget's removal takes, not before it
@Test func savedVideoNotKeptPastAForget() throws {
    let root = FileManager.default.temporaryDirectory.appending(path: "saved root \(UUID().uuidString)")
    defer { try? FileManager.default.removeItem(at: root) }
    let tmp = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
    try Data("video".utf8).write(to: tmp)
    let note = Downloads.Note(item: Saved.Item(artifact: "a1", version: 3, title: "T", entry: "c.mp4", bytes: 0), dir: "host")
    final class Box: @unchecked Sendable { var dir: String? = "host"; var kept = true }
    let box = Box(), done = DispatchSemaphore(value: 0)
    Saved.locked { // the forget: its address gone, then its folder removed under the lock
        DispatchQueue.global().async { box.kept = (try? Downloads.keep(tmp, status: 200, note, root: root) { box.dir }) ?? true; done.signal() }
        Thread.sleep(forTimeInterval: 0.2) // the save ending, waiting
        box.dir = nil
    }
    done.wait()
    #expect(!box.kept && !FileManager.default.fileExists(atPath: root.appending(path: "host").path(percentEncoded: false)))
}

/// Two changes to one artifact at once: neither answer is put (the older may come last), the artifact is read
/// again once both end
@MainActor @Test func overlappingChangesReadAgain() async throws {
    final class Server: Transport, @unchecked Sendable {
        var n = 0
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            var title = "read"
            if r.httpMethod != "GET" {
                n += 1
                title = n == 1 ? "old" : "new"
                if n == 1 { try await Task.sleep(for: .milliseconds(300)) }
            }
            let body = #"{"artifact":{"id":"a","title":"\#(title)","entry":"i.html","version":1,"versions":[]}}"#
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: Server()))
    async let first: Void = lib.setDone("a", comment: "c1", done: true)
    try await Task.sleep(for: .milliseconds(50))
    try await lib.setDone("a", comment: "c2", done: true)
    #expect(lib.details["a"] == nil) // the first not answered yet: nothing put
    try await first
    #expect(lib.details["a"]?.title == "read")
    try await lib.setDone("a", comment: "c3", done: true) // alone: its answer put
    #expect(lib.details["a"]?.title == "new")
}

/// The read after overlapping changes, overtaken by the screen's newer read: it doesn't put the artifact it had
/// again, which would leave the newer read's answer unput
@MainActor @Test func readAfterChangesLeavesANewerRead() async throws {
    final class Server: Transport, @unchecked Sendable {
        var posts = 0, gets = 0
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            var title: String
            if r.httpMethod == "GET" {
                gets += 1
                title = ["first", "read", "newest"][min(gets, 3) - 1]
                try await Task.sleep(for: .milliseconds([0, 200, 500][min(gets, 3) - 1]))
            } else {
                posts += 1
                title = "changed"
                if posts == 1 { try await Task.sleep(for: .milliseconds(400)) }
            }
            let body = #"{"artifact":{"id":"a","title":"\#(title)","entry":"i.html","version":1,"versions":[]}}"#
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: Server()))
    await lib.open("a")
    async let first: Void = lib.setDone("a", comment: "c1", done: true)
    try await Task.sleep(for: .milliseconds(50))
    try await lib.setDone("a", comment: "c2", done: true)
    try await Task.sleep(for: .milliseconds(400)) // the first answered, the read after it under way
    await lib.open("a") // the screen's, answered after that read
    try await first
    #expect(lib.details["a"]?.title == "newest")
}

/// Two reads of one artifact at once (a change heard of, and the screen's): the older answer, come last, doesn't
/// put the artifact back as it was
@MainActor @Test func openKeepsTheNewest() async throws {
    final class Server: Transport, @unchecked Sendable {
        var n = 0
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            n += 1
            let v = n
            if v == 1 { try await Task.sleep(for: .milliseconds(300)) }
            let body = #"{"artifact":{"id":"a","title":"a","entry":"i.html","version":\#(v),"versions":[]}}"#
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: Server()))
    async let first = lib.open("a")
    try await Task.sleep(for: .milliseconds(50))
    await lib.open("a")
    _ = await first
    #expect(lib.details["a"]?.version == 2)
}

/// A board's copies, a line's arrows, its other way round and its color, as the file says them
@Test func boardDuplicatesAndLineEnds() throws {
    var b = try Board(Data(#"""
    {"nodes":[{"id":"a","type":"text","text":"A","x":0,"y":0,"width":100,"height":50},
              {"id":"b","type":"text","text":"B","x":200,"y":0,"width":20,"height":10},
              {"id":"c","type":"text","text":"C","x":400,"y":0,"width":100,"height":50}],
     "edges":[{"id":"e","fromNode":"a","toNode":"b","fromSide":"right"},{"id":"f","fromNode":"b","toNode":"c"}]}
    """#.utf8))
    let made = b.duplicate(["a", "b"])
    #expect(made.count == 2 && b.nodes.count == 5 && b.edges.count == 3)
    let ab = b.nodes.suffix(2)
    #expect(ab.map(\.frame) == [CGRect(x: 30, y: 30, width: 100, height: 50), CGRect(x: 230, y: 30, width: 20, height: 10)]) // its size, though small
    #expect(b.edges.last.map { [$0.from, $0.to] } == ab.map(\.id) && b.edges.last?.fromSide == "right")
    b.setEnds("e", from: true, to: true)
    #expect(b.edges[0].raw["fromEnd"] == .string("arrow") && b.edges[0].raw["toEnd"] == nil)
    b.setEnds("e", from: false, to: false)
    #expect(b.edges[0].raw["fromEnd"] == nil && b.edges[0].raw["toEnd"] == .string("none") && !b.edges[0].toArrow)
    b.setEnds("e", from: false, to: true)
    b.reverse("e")
    #expect(b.edges[0].from == "b" && b.edges[0].to == "a" && b.edges[0].toSide == "right" && b.edges[0].fromSide == nil && b.edges[0].toArrow)
    b.setEdgeColor("e", "4")
    b.setEdgeColor("f", "#123456") // not a preset: none
    #expect(b.edges[0].color == "4" && b.edges[1].color == nil)
}

/// A line from a side (a dot dragged): the sides kept; none given, none written (drawn facing each other)
@Test func boardConnectsFromASide() throws {
    var b = try Board(Data(#"{"nodes":[{"id":"a","type":"text","x":0,"y":0,"width":100,"height":50},{"id":"b","type":"text","x":300,"y":0,"width":100,"height":50}],"edges":[]}"#.utf8))
    b.connect("a", "b", fromSide: "bottom", toSide: "top")
    b.connect("b", "a")
    #expect(b.edges[0].fromSide == "bottom" && b.edges[0].toSide == "top")
    #expect(b.edges[1].raw["fromSide"] == nil && b.edges[1].raw["toSide"] == nil)
    #expect(Board.side(b.nodes[0].frame, "right") == CGPoint(x: 100, y: 25) && Board.opposite["left"] == "right")
}

@Test func boardGroupsTheNodesSelected() throws {
    var b = try Board(Data(#"{"nodes":[{"id":"a","type":"text","x":0,"y":0,"width":100,"height":50},{"id":"b","type":"text","x":300,"y":200,"width":100,"height":50},{"id":"c","type":"text","x":900,"y":900,"width":10,"height":10}],"edges":[]}"#.utf8))
    let made = b.group(["a", "b"])
    let g = try #require(made)
    #expect(b.nodes.last?.id == g && b.nodes.last?.type == "group") // over a group they are in
    #expect(b.nodes.last?.frame == CGRect(x: -20, y: -20, width: 440, height: 290))
    let around = b.group([g, "c"]) // a group of a group: under it
    #expect(b.nodes.firstIndex { $0.id == around } == b.nodes.firstIndex { $0.id == g }.map { $0 - 1 })
    let none = b.group(["gone"])
    #expect(none == nil && b.nodes.count == 5)
}

@Test func boardAlignsAndSpreads() throws {
    let src = #"{"nodes":[{"id":"a","type":"text","x":0,"y":0,"width":100,"height":50},{"id":"b","type":"text","x":300,"y":40,"width":60,"height":50},{"id":"c","type":"text","x":500,"y":100,"width":100,"height":80},{"id":"g","type":"group","x":280,"y":20,"width":100,"height":90}],"edges":[]}"#
    var b = try Board(Data(src.utf8))
    b.align(["a", "c", "g"], "left") // g takes b along
    #expect(b.nodes.map { $0.frame.minX } == [0, 20, 0, 0])
    b = try Board(Data(src.utf8))
    b.align(["a", "b", "c"], "h") // 0…600: 260 of nodes, 2 gaps of 170
    #expect(b.nodes.map { $0.frame.minX } == [0, 270, 500, 280])
    b = try Board(Data(src.utf8))
    b.align(["a", "c"], "bottom")
    #expect(b.nodes.map { $0.frame.maxY } == [180, 90, 180, 110])
    b = try Board(Data(src.utf8))
    b.align(["g", "b"], "left") // b goes with g: one alone, nothing
    #expect(b.nodes.map { $0.frame.minX } == [0, 300, 500, 280])
}

@Test func boardAddsTheNextNote() throws {
    var b = try Board(Data(#"{"nodes":[{"id":"a","type":"text","x":0,"y":0,"width":100,"height":50},{"id":"l","type":"text","x":-400,"y":0,"width":100,"height":50}],"edges":[{"id":"e","fromNode":"a","toNode":"l"}]}"#.utf8))
    let first = b.addNext("a"), second = b.addNext("a")
    let f1 = try #require(b.nodes.first { $0.id == first }).frame, f2 = try #require(b.nodes.first { $0.id == second }).frame
    #expect(f1 == CGRect(x: 180, y: -35, width: 260, height: 120)) // right of it, its middle level (one on the left not counted)
    #expect(f2.minX == 180 && f2.minY == f1.maxY + 40) // below the first
    #expect(b.edges.last?.fromSide == "right" && b.edges.last?.toSide == "left" && b.edges.last?.to == second)
    let none = b.addNext("gone")
    #expect(none == nil)
}

@Test func boardJoinsNotItsOwnGroup() throws {
    let b = try Board(Data(#"{"nodes":[{"id":"g","type":"group","x":0,"y":0,"width":500,"height":300},{"id":"a","type":"text","x":20,"y":20,"width":100,"height":50},{"id":"b","type":"text","x":300,"y":20,"width":100,"height":50},{"id":"h","type":"group","x":600,"y":0,"width":300,"height":300}],"edges":[]}"#.utf8))
    #expect(b.joinable(from: "a", at: CGPoint(x: 350, y: 40))?.id == "b") // a note in it
    #expect(b.joinable(from: "a", at: CGPoint(x: 250, y: 200)) == nil) // room in its own group: a new note
    #expect(b.joinable(from: "a", at: CGPoint(x: 700, y: 100))?.id == "h") // another group
}

@Test func linksOpenTheirArtifact() {
    #expect(Row.linked(URL(string: "artitail://open?id=0123456789ab")!) == Place(["0123456789ab"]))
    #expect(Row.linked(URL(string: "https://artitail.example.ts.net/#0123456789ab")!) == Place(["0123456789ab"]))
    let v2 = Row.linked(URL(string: "https://artitail.example.ts.net/#0123456789ab/v2")!)
    #expect(v2?.id == "0123456789ab" && v2?.version == 2 && v2?.file == nil)
    #expect(Row.linked(URL(string: "https://artitail.example.ts.net/#0123456789ab/v")!)?.version == nil)
    #expect(Row.linked(URL(string: "https://artitail.example.ts.net/")!) == nil)
    #expect(Row.linked(URL(string: "https://artitail.example.ts.net/#../export")!) == nil)
}

@Test func versionChangeNotesAreOptional() throws {
    let old = #"{"version":1,"entry":"a.html","files":["a.html"],"created":"2026-12-12T00:00:00Z"}"#
    let new = #"{"version":2,"entry":"a.html","files":["a.html"],"created":"2026-12-12T00:00:00Z","change_note":"<b>説明</b>"}"#
    #expect(try API.decoder.decode(VersionInfo.self, from: Data(old.utf8)).changeNote == nil)
    let v = try API.decoder.decode(VersionInfo.self, from: Data(new.utf8))
    #expect(v.changeNote == "<b>説明</b>")
}

@Test func deliveryReadsOnlyTheSentComments() async throws {
    struct Reply: Transport {
        let body: String
        var status = 200
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            #expect(r.url?.path == "/api/artifacts/a1/delivery")
            #expect(r.httpMethod == "GET")
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: status, httpVersion: nil, headerFields: nil)!)
        }
    }
    let body = #"{"delivery":{"state":"dispatched","sent_at":"2026-12-12T00:00:00Z","dispatched_at":"2026-12-12T00:00:01.123456Z","comments":["c1"]}}"#
    let base = URL(string: "https://a.example")!
    let d = try #require(await API(base: base, transport: Reply(body: body)).commentDelivery("a1"))
    #expect(!d.queued && d.dispatchedAt! > d.sentAt)
    let c = Comment(id: "c1", version: 1, text: "please", by: "me", created: .now)
    #expect(d.includes(c))
    #expect(!d.includes(Comment(id: "new", version: 1, text: "later", by: "me", created: .now)))
    var done = c
    done.doneIn = 2
    #expect(!d.includes(done))
    #expect(try await API(base: base, transport: Reply(body: #"{"delivery":null}"#)).commentDelivery("a1") == nil)
    #expect(try await API(base: base, transport: Reply(body: "not found", status: 404)).commentDelivery("a1") == nil)
    await #expect(throws: APIError.self) { try await API(base: base, transport: Reply(body: "offline", status: 503)).commentDelivery("a1") }
}

@Test func boardReconnectsEndpointsWithoutLosingMetadata() throws {
    var b = try Board(Data(#"""
    {"nodes":[{"id":"a","type":"text","x":0,"y":0,"width":100,"height":100},{"id":"b","type":"text","x":300,"y":0,"width":100,"height":100},{"id":"c","type":"text","x":600,"y":0,"width":100,"height":100}],
    "edges":[{"id":"e","fromNode":"a","fromSide":"right","toNode":"b","toSide":"left","label":"keep","color":"4","fromEnd":"arrow","toEnd":"none","custom":{"keep":true}}]}
    """#.utf8))
    let original = b
    b.reconnect("e", end: .to, node: "c", side: "top")
    var expected = original.edges[0].raw
    expected["toNode"] = .string("c"); expected["toSide"] = .string("top")
    #expect(b.edges[0].raw == expected)
    #expect(try Board(b.data()) == b)
    b.reconnect("e", end: .from, node: "b", side: "bottom")
    #expect(b.edges[0].from == "b" && b.edges[0].fromSide == "bottom")
    b.reconnect("e", end: .to, node: "c", side: "right")
    #expect(b.edges[0].toSide == "right")
    let before = b
    for (node, side) in [("b", "left"), ("missing", "left"), ("c", "invalid")] {
        b.reconnect("e", end: .to, node: node, side: side)
        #expect(b == before)
    }
    b = original
    b.connect("a", "c")
    let duplicate = b
    b.reconnect("e", end: .to, node: "c", side: "left")
    #expect(b == duplicate)
    #expect(b.reconnectTarget("e", end: .to, at: CGPoint(x: 600, y: 50), margin: 22) == nil)
    b = original
    #expect(b.reconnectTarget("e", end: .to, at: CGPoint(x: 599, y: 50), margin: 22)?.node == "c")
    #expect(b.reconnectTarget("e", end: .to, at: CGPoint(x: 650, y: 101), margin: 22)?.side == "bottom")
    #expect(b.reconnectTarget("e", end: .from, at: CGPoint(x: 650, y: 0), margin: 22)?.node == "c")
    #expect(b.reconnectTarget("e", end: .to, at: CGPoint(x: 50, y: 50), margin: 22) == nil)
    #expect(b.reconnectTarget("e", end: .to, at: CGPoint(x: 950, y: 500), margin: 22) == nil)
    // A containing group stays behind the note under the finger.
    b.nodes.insert(Board.Node(raw: ["id": .string("group"), "type": .string("group"), "x": .number(500), "y": .number(-100), "width": .number(400), "height": .number(300)]), at: 0)
    #expect(b.reconnectTarget("e", end: .to, at: CGPoint(x: 650, y: 50), margin: 22)?.node == "c")
}

/// The phone can't keep what is written and not sent: said, till it can. A question asked is kept till a word of its
/// answer comes: the app closed meanwhile, it is there to ask again
@MainActor @Test func unsentStorageFailureAndRetry() throws {
    let dir = FileManager.default.temporaryDirectory.appending(path: "unsent-failure-\(UUID().uuidString)")
    defer { try? FileManager.default.removeItem(at: dir) }
    try Data("blocks directory creation".utf8).write(to: dir)
    let file = dir.appending(path: "a.json"), api = API(base: URL(string: "https://a.example")!)
    let lib = Library(api: api, drafts: file)
    #expect(!lib.unsentSaveFailed)
    lib.write("a") { $0.text = "大きく" }
    lib.keepUnsent()
    #expect(lib.unsentSaveFailed && lib.unsent["a"]?.text == "大きく")
    try FileManager.default.removeItem(at: dir)
    lib.write("b") { $0.asked = "なぜ" }
    lib.write("c") { $0.asked = "なぜ"; $0.question = "次" }
    lib.keepUnsent()
    #expect(!lib.unsentSaveFailed)
    let again = Library(api: api, drafts: file)
    #expect(again.unsent["a"]?.text == "大きく" && again.unsent["b"]?.question == "なぜ" && again.unsent["b"]?.asked == nil && again.unsent["c"]?.question == "次")
    try FileManager.default.setAttributes([.posixPermissions: 0], ofItemAtPath: file.appendingPathExtension("unsent").path(percentEncoded: false))
    let locked = Library(api: api, drafts: file) // there, and can't be read: what is written now isn't kept
    #expect(locked.unsentSaveFailed && !locked.draftsSaveFailed)
}

/// Of the boards sent and not heard, what can't be read is put aside, and the rest is written again at once; one that
/// can't be written is said
@MainActor @Test func unheardDamaged() throws {
    let dir = FileManager.default.temporaryDirectory.appending(path: "unheard-\(UUID().uuidString)"), fm = FileManager.default
    let file = dir.appending(path: "a.json"), sent = file.appendingPathExtension("sent"), api = API(base: URL(string: "https://a.example")!)
    defer { try? fm.setAttributes([.posixPermissions: 0o700], ofItemAtPath: dir.path); try? fm.removeItem(at: dir) }
    try fm.createDirectory(at: dir, withIntermediateDirectories: true)
    let s = SentBoard(draft: BoardDraft(base: 1, name: "b.canvas", board: Board()), over: nil, key: "k")
    var all = try JSONSerialization.jsonObject(with: JSONEncoder().encode(["a": s])) as! [String: Any]
    all["b"] = 1
    try JSONSerialization.data(withJSONObject: all).write(to: sent)
    #expect(Library(api: api, drafts: file).unheard["a"] == s)
    #expect(Library(api: api, drafts: file).unheard["a"] == s) // the app closed at once, and opened again
    let lib = Library(api: api, drafts: file)
    try fm.setAttributes([.posixPermissions: 0o500], ofItemAtPath: dir.path)
    lib.keep("a", draft: nil)
    #expect(lib.draftsSaveFailed)
    try fm.setAttributes([.posixPermissions: 0o700], ofItemAtPath: dir.path)
    lib.keepDrafts()
    #expect(!lib.draftsSaveFailed && !fm.fileExists(atPath: sent.path))
    // There, and can't be read now: said, and not written over
    try Data("later".utf8).write(to: sent)
    try fm.setAttributes([.posixPermissions: 0], ofItemAtPath: sent.path)
    let locked = Library(api: api, drafts: file)
    #expect(locked.draftsSaveFailed)
    locked.keep("a", draft: s.draft); locked.settle("a", s.draft, saved: 2)
    try fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: sent.path)
    #expect(try Data(contentsOf: sent) == Data("later".utf8))
}

/// A real storage failure keeps all edits in memory; a retry writes the latest edits, then clears the notice.
@MainActor @Test func boardDraftStorageFailureAndRetry() throws {
    let dir = FileManager.default.temporaryDirectory.appending(path: "draft-failure-\(UUID().uuidString)")
    defer { try? FileManager.default.removeItem(at: dir) }
    try Data("blocks directory creation".utf8).write(to: dir)
    let file = dir.appending(path: "drafts.json"), api = API(base: URL(string: "https://a.example")!)
    let lib = Library(api: api, drafts: file)
    let original = BoardDraft(base: 1, name: "b.canvas", board: Board())
    lib.keep("a", draft: original)
    lib.keepDrafts()
    #expect(lib.draftsSaveFailed && lib.drafts["a"] == original)
    var later = original
    later.board.rest["new"] = .bool(true)
    lib.keep("a", draft: later)
    lib.keep("b", draft: original)
    #expect(lib.draftsSaveFailed) // editing again is not proof that the phone kept it
    try FileManager.default.removeItem(at: dir)
    lib.keepDrafts()
    #expect(!lib.draftsSaveFailed)
    #expect(Library(api: api, drafts: file).drafts == ["a": later, "b": original])
}

/// Encoding failures used to remove the old file. Neither encoding nor atomic-write failures may do that.
@MainActor @Test func boardDraftFailurePreservesPreviousFile() throws {
    let dir = FileManager.default.temporaryDirectory.appending(path: "draft-previous-\(UUID().uuidString)")
    let fm = FileManager.default
    defer { try? fm.setAttributes([.posixPermissions: 0o700], ofItemAtPath: dir.path); try? fm.removeItem(at: dir) }
    let file = dir.appending(path: "drafts.json"), api = API(base: URL(string: "https://a.example")!)
    let lib = Library(api: api, drafts: file), original = BoardDraft(base: 1, name: "b.canvas", board: Board())
    lib.keep("a", draft: original); lib.keepDrafts()
    let bytes = try Data(contentsOf: file)
    var invalid = original
    invalid.board.rest["invalid"] = .number(.nan)
    lib.keep("a", draft: invalid); lib.keepDrafts()
    #expect(lib.draftsSaveFailed && lib.drafts["a"] != nil)
    #expect(try Data(contentsOf: file) == bytes)
    var later = original
    later.board.rest["later"] = .bool(true)
    try fm.setAttributes([.posixPermissions: 0o500], ofItemAtPath: dir.path)
    lib.keep("a", draft: later); lib.keepDrafts()
    #expect(lib.draftsSaveFailed && lib.drafts["a"] == later)
    #expect(try Data(contentsOf: file) == bytes)
    try fm.setAttributes([.posixPermissions: 0o700], ofItemAtPath: dir.path)
    lib.keepDrafts()
    #expect(!lib.draftsSaveFailed && Library(api: api, drafts: file).drafts["a"] == later)
}

/// A failed removal warns too: the old draft must not silently reappear after relaunch.
@MainActor @Test func boardDraftRemovalFailureAndRetry() throws {
    let dir = FileManager.default.temporaryDirectory.appending(path: "draft-remove-\(UUID().uuidString)")
    let fm = FileManager.default
    defer { try? fm.setAttributes([.posixPermissions: 0o700], ofItemAtPath: dir.path); try? fm.removeItem(at: dir) }
    let file = dir.appending(path: "drafts.json"), api = API(base: URL(string: "https://a.example")!)
    let lib = Library(api: api, drafts: file), original = BoardDraft(base: 1, name: "b.canvas", board: Board())
    lib.keep("a", draft: original); lib.keepDrafts()
    try fm.setAttributes([.posixPermissions: 0o500], ofItemAtPath: dir.path)
    lib.keep("a", draft: nil)
    #expect(lib.drafts.isEmpty && lib.draftsSaveFailed)
    #expect(Library(api: api, drafts: file).drafts["a"] == original)
    try fm.setAttributes([.posixPermissions: 0o700], ofItemAtPath: dir.path)
    lib.keepDrafts()
    #expect(!lib.draftsSaveFailed && !fm.fileExists(atPath: file.path))
    lib.keepDrafts() // already absent is success, not a new warning
    #expect(!lib.draftsSaveFailed)
}

@Test func boardConflictChangesKeepIdentityAndUnknownFields() throws {
    let base = try Board(Data(#"{"nodes":[{"id":"same","text":"<b>before</b>","x":0,"color":"1","extra":{"a":true}},{"id":"gone","text":"deleted note"}],"edges":[{"id":"same","fromNode":"same","toNode":"gone","label":"old"}],"plugin":{"v":1}}"#.utf8))
    let latest = try Board(Data(#"{"nodes":[{"id":"same","text":"after","x":12,"color":"2","extra":{"a":null}},{"id":"new","text":"new note"}],"edges":[{"id":"same","fromNode":"new","toNode":"same","label":"new","custom":true}],"plugin":{"v":2}}"#.utf8))
    var draft = base
    draft.nodes[0].raw["width"] = .number(100)
    draft.edges.removeAll()
    let changes = try BoardChanges(base: base, changed: latest)
    let node = try #require(changes.items.first { $0.id == "node/same" })
    #expect(node.change == .changed)
    #expect(Set(node.fields.map(\.category)) == [.content, .geometry, .other])
    #expect(node.fields.first { $0.id == "text" }?.before == .string("<b>before</b>"))
    #expect(node.fields.first { $0.id == "extra" }?.after == .object(["a": .null]))
    #expect(changes.items.first { $0.id == "node/gone" }?.change == .deleted)
    #expect(changes.items.first { $0.id == "node/gone" }?.fields.first { $0.id == "text" }?.before == .string("deleted note"))
    #expect(changes.items.first { $0.id == "node/new" }?.change == .added)
    #expect(changes.items.first { $0.id == "edge/same" }?.fields.first { $0.id == "fromNode" }?.category == .connections)
    #expect(changes.items.contains { $0.id == "board/fields" })
    #expect(!changes.items.contains { $0.id == "board/nodes" }) // an addition and a deletion are not a reorder
    #expect(changes.items.first { $0.id == "node/new" }?.title == "new note")
    #expect(changes.items.first { $0.id == "edge/same" }?.title == "new")
    let request = BoardConflictRequest(artifact: "a", draft: BoardDraft(base: 1, name: "b.canvas", board: draft), revision: 0)
    let review = BoardConflictReview(request: request, latestVersion: 2, latest: changes, draft: try BoardChanges(base: base, changed: draft))
    #expect(review.shared.contains("node/same") && review.shared.contains("edge/same")) // different fields still count; IDs are scoped by kind
    #expect(!review.shared.contains("node/gone"))
    #expect(BoardChanges.Field.text(.string("<script>**plain**</script>")) == "<script>**plain**</script>")
    #expect(try BoardChanges(base: base, changed: base).items.isEmpty)
    var reordered = base
    reordered.nodes.reverse()
    #expect(try BoardChanges(base: base, changed: reordered).items.map(\.id) == ["board/nodes"])
    #expect(try Board(base.data()) == base) // comparison did not change raw extension data
}

@Test func boardConflictRejectsMalformedOrAmbiguousBoards() throws {
    for text in [#"{}"#, #"{"nodes":null,"edges":null}"#] { #expect(try BoardChanges.read(Data(text.utf8)).nodes.isEmpty) } // none, as the server reads it
    for text in [#"[]"#, #"{"nodes":{}}"#, #"{"nodes":[null]}"#, #"{"nodes":[],"edges":false}"#] {
        #expect(throws: (any Error).self) { try BoardChanges.read(Data(text.utf8)) }
    }
    for text in [#"{"nodes":[{"id":"n"},{"id":"n"}]}"#, #"{"nodes":[{}]}"#, #"{"nodes":[],"edges":[{"id":""}]}"#] {
        let board = try BoardChanges.read(Data(text.utf8))
        #expect(throws: BoardReviewError.self) { try BoardChanges(base: Board(), changed: board) }
    }
}

private actor ConflictServer: Transport {
    var latest = 2
    var missingBase = false
    var failBase = false
    var requests: [URLRequest] = []
    var holdBase = false
    var baseGate: CheckedContinuation<Void, Never>?
    var baseArrival: CheckedContinuation<Void, Never>?
    func configure(latest: Int = 2, missingBase: Bool = false, failBase: Bool = false, holdBase: Bool = false) {
        self.latest = latest; self.missingBase = missingBase; self.failBase = failBase
        self.holdBase = holdBase
    }
    func waitForBase() async {
        if baseGate != nil { return }
        await withCheckedContinuation { baseArrival = $0 }
    }
    func releaseBase() { baseGate?.resume(); baseGate = nil }
    func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
        requests.append(r)
        let path = r.url!.path
        var status = 200
        let body: String
        if r.httpMethod == "POST" {
            status = 409
            body = "A newer version exists"
        } else if path.hasSuffix("/api/artifacts/a") {
            let versions = (missingBase ? [latest] : Array(Set([1, latest])).sorted()).map {
                #"{"version":\#($0),"entry":"v\#($0).canvas","files":["v\#($0).canvas"],"created":"2026-12-07T00:00:00Z"}"#
            }.joined(separator: ",")
            body = #"{"artifact":{"id":"a","title":"A","entry":"v\#(latest).canvas","version":\#(latest),"versions":[\#(versions)]}}"#
        } else if path.hasSuffix("/v1/v1.canvas") {
            if holdBase {
                await withCheckedContinuation { gate in
                    baseGate = gate
                    baseArrival?.resume(); baseArrival = nil
                }
            }
            status = failBase ? 404 : 200
            body = #"{"nodes":[{"id":"n","text":"persisted base"}]}"#
        } else {
            body = #"{"nodes":[{"id":"n","text":"latest"}]}"#
        }
        return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: status, httpVersion: nil, headerFields: nil)!)
    }
}

@MainActor @Test func boardConflictLoadsPersistedBaseAndPinsOverwrite() async throws {
    let server = ConflictServer()
    let lib = Library(api: API(base: URL(string: "https://api.example")!, transport: server))
    let restored = try Board(Data(#"{"nodes":[{"id":"n","text":"restored old version"}]}"#.utf8))
    var draft = BoardDraft(base: 1, name: "restore.canvas", board: restored)
    lib.keep("a", draft: draft)
    let request = try #require(lib.conflictRequest("a", draft: draft))
    let review = try await lib.review(request, files: URL(string: "https://files.example")!)
    #expect(review.latestVersion == 2)
    #expect(review.draft?.items.first { $0.id == "node/n" }?.fields.first { $0.id == "text" }?.before == .string("persisted base"))
    #expect(review.draft?.items.first { $0.id == "node/n" }?.fields.first { $0.id == "text" }?.after == .string("restored old version"))
    #expect(lib.drafts["a"] == draft)
    // Even a misleading cache must not replace the actual persisted base.
    draft.was = restored
    lib.keep("a", draft: draft)
    let second = try #require(lib.conflictRequest("a", draft: draft))
    let cached = try await lib.review(second, files: URL(string: "https://files.example")!)
    #expect(cached.draft?.items.first { $0.id == "node/n" }?.fields.first { $0.id == "text" }?.before == .string("persisted base"))
    await server.configure(latest: 3)
    await lib.open("a") // live metadata has advanced after the review
    #expect(lib.details["a"]?.version == 3)
    do { _ = try await lib.saveReviewed(cached); Issue.record("Expected a second 409") }
    catch let error as APIError { #expect(error.status == 409) }
    let requests = await server.requests
    let upload = try #require(requests.last { $0.httpMethod == "POST" })
    #expect(String(decoding: upload.httpBody ?? Data(), as: UTF8.self).contains("name=\"base_version\"\r\n\r\n2\r\n"))
    #expect(requests.contains { $0.url?.absoluteString == "https://files.example/a/v1/v1.canvas" })
    #expect(requests.contains { $0.url?.absoluteString == "https://files.example/a/v2/v2.canvas" })
    #expect(lib.drafts["a"] == draft)
    let retried = try await lib.review(second, files: URL(string: "https://files.example")!)
    #expect(retried.latestVersion == 3)
}

@MainActor @Test func boardConflictUnavailableBaseKeepsDraftAndCanRetry() async throws {
    let server = ConflictServer()
    let lib = Library(api: API(base: URL(string: "https://api.example")!, transport: server))
    let draft = BoardDraft(base: 1, name: "b.canvas", board: Board())
    lib.keep("a", draft: draft)
    let request = try #require(lib.conflictRequest("a", draft: draft))
    // The base deleted: nothing to compare, but the draft can be saved over the latest, not only thrown away
    await server.configure(missingBase: true)
    let bare = try await lib.review(request, files: URL(string: "https://files.example")!)
    #expect(bare.latest == nil && bare.draft == nil && bare.latestVersion == 2 && bare.shared.isEmpty)
    #expect(lib.drafts["a"] == draft && lib.isCurrent(request))
    // It couldn't be read: that may pass, so try again
    await server.configure(failBase: true)
    do { _ = try await lib.review(request, files: URL(string: "https://files.example")!); Issue.record("Expected a failed read to fail") }
    catch { #expect(lib.drafts["a"] == draft && lib.isCurrent(request)) }
    await server.configure()
    _ = try await lib.review(request, files: URL(string: "https://files.example")!)
    #expect(lib.drafts["a"] == draft)
}

/// v1 a board with handwriting, v2 a page an agent put over it
private actor PageOverBoard: Transport {
    var posted: Data?
    func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
        let path = r.url!.path
        var body = ""
        if r.httpMethod == "POST" {
            posted = r.httpBody
            body = #"{"artifact":{"id":"a","title":"A","entry":"b.canvas","version":3,"versions":[{"version":3,"entry":"b.canvas","files":["b.canvas"],"created":"2026-12-07T00:00:00Z"}]}}"#
        } else if path.hasSuffix("/api/artifacts/a") {
            body = #"{"artifact":{"id":"a","title":"A","entry":"index.html","version":2,"versions":[{"version":1,"entry":"b.canvas","files":["b.canvas","handwriting/h.png","handwriting/off.png"],"created":"2026-12-07T00:00:00Z"},{"version":2,"entry":"index.html","files":["index.html"],"created":"2026-12-07T00:00:00Z"}]}}"#
        } else if path == "/a/v1/handwriting/h.png" {
            body = "PNG-BYTES"
        } else {
            return (Data(), HTTPURLResponse(url: r.url!, statusCode: 404, httpVersion: nil, headerFields: nil)!)
        }
        return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
    }
}

/// Saved over a page without a comparison: the handwriting the draft shows of its base goes with it (keep_files
/// keeps the page's files alone), not one it doesn't show
@MainActor @Test func boardOverwriteOverPageCarriesBasePictures() async throws {
    let server = PageOverBoard()
    let lib = Library(api: API(base: URL(string: "https://api.example")!, transport: server))
    let board = try Board(Data(#"{"nodes":[{"id":"h","type":"file","file":"handwriting/h.png","x":0,"y":0,"width":10,"height":10}]}"#.utf8))
    let draft = BoardDraft(base: 1, name: "b.canvas", board: board)
    lib.keep("a", draft: draft)
    let request = try #require(lib.conflictRequest("a", draft: draft))
    let review = try await lib.review(request, files: URL(string: "https://files.example")!)
    #expect(review.latest == nil && review.latestVersion == 2)
    #expect(review.carry == ["handwriting/h.png": URL(string: "https://files.example/a/v1/handwriting/h.png")!])
    _ = try await lib.saveReviewed(review)
    let sent = String(decoding: try #require(await server.posted), as: UTF8.self)
    #expect(sent.contains(#"filename="handwriting/h.png""#) && sent.contains("PNG-BYTES") && !sent.contains("off.png"))
}

/// v1 a board with handwriting and a group's background, v2 a board without them, v3 a page (or a board)
private actor PagesOverBoards: Transport {
    var posted: Data?
    var patched = 0
    var page = true
    func set(page: Bool) { self.page = page }
    func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
        let path = r.url!.path
        let v1 = #"{"nodes":[{"id":"h","type":"file","file":"handwriting/h.png","x":0,"y":0,"width":10,"height":10},{"id":"g","type":"group","background":"bg.png","x":0,"y":0,"width":10,"height":10}]}"#
        var body = ""
        if r.httpMethod == "POST" {
            posted = r.httpBody
            body = #"{"artifact":{"id":"a","title":"A","entry":"b.canvas","version":4,"versions":[{"version":4,"entry":"b.canvas","files":["b.canvas"],"created":"2026-12-07T00:00:00Z"}],"comments":[{"id":"c2","version":1,"text":"x","by":"me","created":"2026-12-07T00:00:00Z","done_in":2},{"id":"c3","version":1,"text":"x","by":"me","created":"2026-12-07T00:00:00Z","done_in":3}]}}"#
        } else if r.httpMethod == "PATCH" {
            patched += 1
            body = #"{"artifact":{"id":"a","title":"A","entry":"b.canvas","version":4,"versions":[{"version":4,"entry":"b.canvas","files":["b.canvas"],"created":"2026-12-07T00:00:00Z"}]}}"#
        } else if path.hasSuffix("/api/artifacts/a") {
            // the page published with keep_files: the board's files, bg.png too, with it
            let top = page ? #""index.html","b.canvas","bg.png""# : #""b.canvas","bg.png""#
            let entry = page ? "index.html" : "b.canvas"
            body = #"{"artifact":{"id":"a","title":"A","entry":"\#(entry)","version":3,"versions":[{"version":1,"entry":"b.canvas","files":["b.canvas","handwriting/h.png","bg.png"],"created":"2026-12-07T00:00:00Z"},{"version":2,"entry":"b.canvas","files":["b.canvas"],"created":"2026-12-07T00:00:00Z"},{"version":3,"entry":"\#(entry)","files":[\#(top)],"created":"2026-12-07T00:00:00Z"}]}}"#
        } else if path == "/a/v1/b.canvas" {
            body = v1
        } else if path == "/a/v2/b.canvas" || path == "/a/v3/b.canvas" {
            body = #"{"nodes":[{"id":"t","type":"text","text":"remote","x":0,"y":0,"width":10,"height":10}]}"#
        } else if path == "/a/v1/handwriting/h.png" {
            body = "PNG-BYTES"
        } else if path == "/a/v1/bg.png" {
            body = "BG-BYTES"
        } else {
            return (Data(), HTTPURLResponse(url: r.url!, statusCode: 404, httpVersion: nil, headerFields: nil)!)
        }
        return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
    }
}

/// An older board restored over a page: the version's own draft (its pictures), compared with the board under the
/// page, saved over the page with the pictures it shows (a group's background, too)
@MainActor @Test func boardRestoredOverPageKeepsItsPictures() async throws {
    let server = PagesOverBoards()
    let lib = Library(api: API(base: URL(string: "https://api.example")!, transport: server))
    let board = try Board(Data(#"{"nodes":[{"id":"h","type":"file","file":"handwriting/h.png","x":0,"y":0,"width":10,"height":10},{"id":"g","type":"group","background":"bg.png","x":0,"y":0,"width":10,"height":10},{"id":"s","type":"file","file":"b.canvas","x":0,"y":0,"width":10,"height":10}]}"#.utf8))
    #expect(board.shows("bg.png"))
    await server.set(page: false)
    await lib.open("a")
    lib.restore("a", BoardDraft(base: 1, name: "b.canvas", board: board), latest: 3)
    #expect(lib.drafts["a"]?.base == 3, "over a board: the latest's draft")
    // Restored over a page that a board has since covered: that board's pictures of the same name win
    let covered = BoardDraft(base: 1, name: "b.canvas", board: board, top: 2)
    lib.keep("a", draft: covered)
    let over = try await lib.review(try #require(lib.conflictRequest("a", draft: covered)), files: URL(string: "https://files.example")!)
    #expect(Set(over.carry.keys) == ["handwriting/h.png"] && !over.page)
    lib.keep("a", draft: nil)
    await server.set(page: true)
    await lib.open("a")
    lib.restore("a", BoardDraft(base: 1, name: "b.canvas", board: board), latest: 3)
    let draft = try #require(lib.drafts["a"])
    #expect(draft.base == 1 && draft.top == 3, "over a page: the version's own")
    let kept = try JSONDecoder().decode(BoardDraft.self, from: JSONEncoder().encode(draft))
    #expect(kept.top == 3, "kept on the phone")
    let request = try #require(lib.conflictRequest("a", draft: draft))
    let review = try await lib.review(request, files: URL(string: "https://files.example")!)
    #expect(review.latest != nil && review.board == 2 && review.latestVersion == 3 && review.page, "compared with the board under the page")
    #expect(Set(review.carry.keys) == ["handwriting/h.png", "bg.png"], "the version's pictures, over the page's of the same name; the board itself once")
    _ = try await lib.saveReviewed(review)
    let sent = String(decoding: try #require(await server.posted), as: UTF8.self)
    #expect(sent.contains("PNG-BYTES") && sent.contains("BG-BYTES") && sent.contains(#"name="base_version""#))
    #expect(await server.patched == 0, "the comments done up to the page stay done")
    // The newest board restored over the page: nothing newer to compare, and said so (not a base gone)
    lib.keep("a", draft: nil)
    await lib.open("a")
    lib.restore("a", BoardDraft(base: 2, name: "b.canvas", board: board), latest: 3)
    let newest = try #require(lib.drafts["a"])
    let bare = try await lib.review(try #require(lib.conflictRequest("a", draft: newest)), files: URL(string: "https://files.example")!)
    #expect(bare.latest == nil && bare.page && bare.latestVersion == 3)
    // Its base gone: that's the reason, not the page
    let gone = BoardDraft(base: 9, name: "b.canvas", board: board)
    lib.keep("a", draft: gone)
    let lost = try await lib.review(try #require(lib.conflictRequest("a", draft: gone)), files: URL(string: "https://files.example")!)
    #expect(lost.latest == nil && !lost.page)
}

@MainActor @Test func boardConflictActionsRejectReplacedDrafts() async throws {
    let server = ConflictServer()
    let lib = Library(api: API(base: URL(string: "https://api.example")!, transport: server))
    let draft = BoardDraft(base: 1, name: "b.canvas", board: Board())
    lib.keep("a", draft: draft)
    lib.keep("b", draft: draft)
    let request = try #require(lib.conflictRequest("a", draft: draft))
    let review = try await lib.review(request, files: URL(string: "https://files.example")!)
    lib.keep("a", draft: nil)
    lib.keep("a", draft: draft) // replacement with identical contents still invalidates old actions
    #expect(!lib.isCurrent(request) && !lib.discard(request))
    do { _ = try await lib.saveReviewed(review); Issue.record("Expected stale draft") }
    catch { #expect(error is BoardReviewError) }
    #expect(await server.requests.allSatisfy { $0.httpMethod != "POST" })
    let replacement = BoardDraft(base: 2, name: "b.canvas", board: Board())
    lib.keep("a", draft: replacement)
    lib.settle(review.request.artifact, review.request.draft, saved: 3) // a draft on another base is not the one saved: left as it is
    #expect(lib.drafts["a"] == replacement && lib.drafts["b"] == draft)
    lib.keep("a", draft: draft)
    let fresh = try #require(lib.conflictRequest("a", draft: draft))
    #expect(lib.discard(fresh))
    #expect(lib.drafts["a"] == nil && lib.drafts["b"] == draft)
}

@MainActor @Test func boardReviewedSaveRebasesEditsMadeDuringUpload() async throws {
    let lib = Library(api: API(base: URL(string: "https://api.example")!, transport: ConflictServer()))
    let draft = BoardDraft(base: 1, name: "b.canvas", board: Board())
    lib.keep("a", draft: draft)
    let request = try #require(lib.conflictRequest("a", draft: draft))
    let review = try await lib.review(request, files: URL(string: "https://files.example")!)
    let edited = BoardDraft(base: 1, name: "b.canvas", board: try Board(Data(#"{"nodes":[{"id":"n","type":"text","text":"later","x":0,"y":0,"width":10,"height":10}]}"#.utf8)))
    lib.keep("a", draft: edited) // edited while the overwrite was on its way
    lib.settle(review.request.artifact, review.request.draft, saved: 3)
    #expect(lib.drafts["a"]?.base == 3 && lib.drafts["a"]?.board == edited.board) // not left on v1, to conflict with its own save
}

@MainActor @Test func boardConflictLoadingRejectsNewDraftAndCancellation() async throws {
    for cancel in [false, true] {
        let server = ConflictServer()
        await server.configure(holdBase: true)
        let lib = Library(api: API(base: URL(string: "https://api.example")!, transport: server))
        let draft = BoardDraft(base: 1, name: "b.canvas", board: Board())
        lib.keep("a", draft: draft)
        let request = try #require(lib.conflictRequest("a", draft: draft))
        let loading = Task { try await lib.review(request, files: URL(string: "https://files.example")!) }
        await server.waitForBase()
        if cancel { loading.cancel() } else { lib.keep("a", draft: draft) }
        await server.releaseBase()
        do { _ = try await loading.value; Issue.record("A stale or cancelled review must not become ready") }
        catch { #expect(cancel ? error is CancellationError : error is BoardReviewError) }
        #expect(lib.drafts["a"] == draft)
    }
}

/// A comment on a board says its node or edge: read from the server, sent to it, named and found on the board drawn
@Test func commentsOnABoardsNodeOrEdge() async throws {
    let one = #"{"artifact":{"id":"a1","title":"T","entry":"b.canvas","version":1,"versions":[],"comments":[{"id":"c1","version":1,"node":"n1","text":"x","by":"me","created":"2026-12-12T00:00:00Z"},{"id":"c2","version":1,"edge":"e1","text":"y","by":"me","created":"2026-12-12T00:00:00Z"},{"id":"c3","version":1,"text":"z","by":"me","created":"2026-12-12T00:00:00Z"}]}}"#
    let cs = try #require(try API.decoder.decode(ArtifactResponse.self, from: Data(one.utf8)).artifact.comments)
    #expect(cs.map(\.spot) == [.node("n1"), .edge("e1"), nil])

    final class Seen: Transport, @unchecked Sendable {
        var request: URLRequest?
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            request = r
            let body = #"{"artifact":{"id":"a1","title":"T","entry":"b.canvas","version":1,"files":[],"versions":[]}}"#
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let seen = Seen()
    _ = try await API(base: URL(string: "https://a.example")!, transport: seen).addComment("a1", version: 1, at: nil, on: .edge("e1"), text: "hi")
    #expect(try JSONSerialization.jsonObject(with: seen.request?.httpBody ?? Data()) as? [String: AnyHashable] == ["version": 1, "edge": "e1", "text": "hi"])

    let b = try Board(Data(#"{"nodes":[{"id":"n1","type":"text","x":0,"y":0,"width":10,"height":10,"text":"ログイン画面\nの説明"},{"id":"n2","type":"group","x":100,"y":50,"width":20,"height":20}],"edges":[{"id":"e1","fromNode":"n1","toNode":"n2","label":"次へ"},{"id":"e2","fromNode":"n1","toNode":"n2"}]}"#.utf8))
    #expect(b.name(.node("n1")) == "メモ「ログイン画面」")
    #expect(b.name(.node("n2")) == "グループ")
    #expect(b.name(.edge("e1")) == "線「次へ」")
    #expect(b.name(.edge("e2")) == "線")
    #expect(b.name(.node("gone")) == nil && b.frame(.node("gone")) == nil && b.frame(.edge("gone")) == nil)
    #expect(b.frame(.node("n1")) == CGRect(x: 0, y: 0, width: 10, height: 10))
    #expect(b.frame(.edge("e1")) == CGRect(x: 0, y: 0, width: 120, height: 70))
}

/// The board's search: words, a link's address and a file's path, case and width aside, in the file's order
@Test func boardSearchFindsNodes() throws {
    let b = try Board(Data(#"{"nodes":[{"id":"a","type":"text","x":0,"y":0,"width":10,"height":10,"text":"ＡＢＣ ログイン"},{"id":"g","type":"group","x":0,"y":0,"width":10,"height":10,"label":"abc の設定"},{"id":"l","type":"link","x":0,"y":0,"width":10,"height":10,"url":"https://example.com/ABC"},{"id":"f","type":"file","x":0,"y":0,"width":10,"height":10,"file":"images/x.webp"},{"id":"z","type":"text","x":0,"y":0,"width":10,"height":10,"text":"ほか"}],"edges":[]}"#.utf8))
    #expect(b.find("abc") == ["a", "g", "l"])
    #expect(b.find(" ログイン ") == ["a"])
    #expect(b.find("x.webp") == ["f"])
    #expect(b.find("  ").isEmpty && b.find("ない").isEmpty)
}

// MARK: ink (.ink: whiteboards, a board's handwriting), as internal/store/ink.go and ui/js/15-ink.js

private let inkOK = ##"{"ink":1,"strokes":[{"id":"a1","tool":"pen","color":"ink","width":4,"points":[0,0,100,0]},{"id":"b-2_","tool":"marker","color":"5","width":18,"points":[10,10]},{"id":"c","tool":"pen","color":"#A0B1C2","width":0.5,"points":[-5,-5,5,5,9,1]}]}"##

/// Read only as the server takes it: a file a backup brought back unchecked is a file, not a crash
@MainActor @Test func inkReadsAsTheServer() throws {
    let ss = try #require(Ink.parse(Data(inkOK.utf8)))
    #expect(ss.map(\.id) == ["a1", "b-2_", "c"] && ss[2].points == [-5, -5, 5, 5, 9, 1] && ss[1].tool == "marker" && ss[2].color == "#A0B1C2")
    #expect(Ink.bounds(ss) == CGRect(x: -21.25, y: -21.25, width: 139.25, height: 56.25), "as store.InkBounds")
    let shape = InkShapes() // drawn again at every step of a pinch: its paths made once, till the strokes change
    for _ in 0..<50 { #expect(shape.of(ss).bounds == Ink.bounds(ss)) }
    #expect(shape.made == 1 && shape.of(ss).paths == ss.map(Ink.path))
    #expect(shape.of(Array(ss.dropLast())).paths.count == ss.count - 1 && shape.made == 2)
    #expect(Ink.bounds([]) == CGRect(x: 0, y: 0, width: 1, height: 1))
    #expect(Ink.parse(Ink.empty) == [] && Ink.parse(Data(#"{"ink":1}"#.utf8)) == [], "a new whiteboard")
    #expect(Ink.parse(Data(#"{"ink":1.0,"strokes":[]}"#.utf8)) == [], "1.0 is 1")
    #expect(Ink.parse(Data(#"{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":4,"points":[\#(Array(repeating: "100000.5", count: 500_000).joined(separator: ","))]}]}"#.utf8)) == nil, "4 MB at most")
    let g = #""tool":"pen","color":"ink","width":4,"points":[0,0]"#
    for bad in [#"{"strokes":[]}"#, #"{"ink":2,"strokes":[]}"#, #"{"ink":"1","strokes":[]}"#, #"{"ink":1,"strokes":[],"svg":1}"#,
                #"{"ink":1,"strokes":[{"id":"a",\#(g),"d":"M"}]}"#, #"{"ink":1,"strokes":[{\#(g)}]}"#,
                #"{"ink":1,"strokes":[{"id":"a",\#(g)},{"id":"a",\#(g)}]}"#, #"{"ink":1,"strokes":[{"id":"a b",\#(g)}]}"#,
                #"{"ink":1,"strokes":[{"id":"\#(String(repeating: "x", count: 65))",\#(g)}]}"#, #"{"ink":1,"strokes":[{"id":7,\#(g)}]}"#,
                #"{"ink":1,"strokes":[{"id":"a","tool":"brush","color":"ink","width":4,"points":[0,0]}]}"#,
                #"{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"red","width":4,"points":[0,0]}]}"#,
                #"{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"7","width":4,"points":[0,0]}]}"#,
                #"{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":0,"points":[0,0]}]}"#,
                #"{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":201,"points":[0,0]}]}"#,
                #"{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":"4","points":[0,0]}]}"#,
                #"{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":4,"points":[0,0,1]}]}"#,
                #"{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":4,"points":[]}]}"#,
                #"{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":4,"points":[0,1e7]}]}"#,
                #"{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":4,"points":[0,"1"]}]}"#,
                #"{"ink":1,"strokes":{}}"#, #"{"ink":1,"strokes":null}"#, #"{"ink":null,"strokes":[]}"#, #"{"ink":1,"strokes":[null]}"#,
                #"{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":4,"points":[0,null]}]}"#,
                #"{"ink":1,"strokes":[{"id":"a","tool":"pen","color":null,"width":4,"points":[0,0]}]}"#,
                #"{"ink":1,"strokes":[]} x"#, #"{"ink":1,"strokes":[]}{}"#, "[1]", "x", ""] {
        #expect(Ink.parse(Data(bad.utf8)) == nil, "\(bad)")
    }
    let many = (0...20000).map { #"{"id":"s\#($0)",\#(g)}"# }.joined(separator: ",")
    #expect(Ink.parse(Data(#"{"ink":1,"strokes":[\#(many)]}"#.utf8)) == nil, "20000 strokes at most")
    let points = Array(repeating: "0", count: 1_000_002).joined(separator: ",")
    #expect(Ink.parse(Data(#"{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":4,"points":[\#(points)]}]}"#.utf8)) == nil, "500000 points at most")
}

@Test func inkWrittenReadsBack() throws {
    let ss = try #require(Ink.parse(Data(inkOK.utf8)))
    #expect(Ink.parse(Ink.data(ss)) == ss)
    #expect(String(decoding: Ink.data([ss[0]]), as: UTF8.self) == #"{"ink":1,"strokes":[{"id":"a1","tool":"pen","color":"ink","width":4,"points":[0,0,100,0]}]}"# + "\n")
    let odd = [InkStroke(id: "x", tool: "pen", color: "ink", width: 2.04, points: [0.04, -0.04, 1.26, 3])]
    #expect(Ink.parse(Ink.data(odd)) == odd, "as they are: one not drawn here comes back as it came (one drawn here is to a tenth already)")
}

/// A board's handwriting edited: a new file on the same node, its scale kept, moved as its strokes' box moved
@Test func boardHandwritingEditedStaysStill() throws {
    var b = try Board(Data(#"{"nodes":[{"id":"h","type":"file","file":"handwriting/old.ink","x":10,"y":20,"width":52,"height":27}],"edges":[]}"#.utf8))
    let old = [InkStroke(id: "s1", tool: "pen", color: "ink", width: 4, points: [0, 0, 68, 18])]
    let now = old + [InkStroke(id: "s2", tool: "pen", color: "1", width: 4, points: [-40, -10])]
    let r = Ink.moved(b.nodes[0].frame, was: Ink.bounds(old), now: Ink.bounds(now))
    #expect(b.putInk("handwriting/new.ink", r, node: "h") == "h")
    #expect(b.nodes.count == 1 && b.nodes[0].file == "handwriting/new.ink" && b.nodes[0].frame == CGRect(x: -10, y: 15, width: 72, height: 32))
    // A new one: in the middle, 480 across at most, not stretched to a note's size
    let wide = Ink.placed(Ink.bounds([InkStroke(id: "w", tool: "pen", color: "ink", width: 4, points: [0, 0, 1968, 0])]), at: CGPoint(x: 0, y: 0))
    let n = b.putInk("handwriting/w.ink", wide)
    #expect(b.nodes.last?.id == n && b.nodes.last?.frame.width == 480 && b.nodes.last?.frame.height == 9)
}


/// What the app's page says is heard from its own origin only: the scheme too, not the host and port alone
@Test func theAppsPageByItsOrigin() {
    let home = URL(string: "https://a.example.ts.net/?embed#w")
    #expect(sameOrigin(home, "https", "a.example.ts.net", 0))
    #expect(sameOrigin(home, "https", "a.example.ts.net", nil))
    #expect(!sameOrigin(home, "http", "a.example.ts.net", 0))
    #expect(!sameOrigin(home, "https", "b.example.ts.net", 0))
    #expect(!sameOrigin(home, "https", "a.example.ts.net", 8443))
    #expect(sameOrigin(URL(string: "http://127.0.0.1:8180/"), "http", "127.0.0.1", 8180))
    #expect(!sameOrigin(nil, "https", "a.example.ts.net", 0))
}

/// Two list reads at once: the older answer, come last, changes nothing (not the colors either)
@MainActor @Test func olderListAnswerIgnored() async {
    final class Server: Transport, @unchecked Sendable {
        var n = 0
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            n += 1
            let first = n == 1
            if first { try await Task.sleep(for: .milliseconds(300)) }
            let body = #"{"files_url":"https://f.example","colors":{"html":"\#(first ? "#111111" : "#222222")"},"artifacts":[]}"#
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let lib = Library(api: API(base: URL(string: "https://a.example")!, transport: Server()))
    async let older: Void = lib.load(Filter())
    try? await Task.sleep(for: .milliseconds(50))
    await lib.load(Filter(query: "x"))
    await older
    #expect(lib.colors["html"] == "#222222" && lib.shown == Filter(query: "x"))
}

/// The server left: its drafts aren't written to the phone again, by a write waiting or one asked for after
@MainActor @Test func closedLibraryWritesNoDrafts() throws {
    let file = FileManager.default.temporaryDirectory.appending(path: "drafts-\(UUID().uuidString)/a.json")
    defer { try? FileManager.default.removeItem(at: file.deletingLastPathComponent()) }
    let lib = Library(api: API(base: URL(string: "https://a.example")!), drafts: file)
    lib.keep("a", draft: BoardDraft(base: 1, name: "b.canvas", board: Board(nodes: [], edges: [], rest: [:])))
    lib.close()
    lib.keepDrafts()
    #expect(!FileManager.default.fileExists(atPath: file.path()))
}

/// A comment's pictures: how many it has (and their addresses), sent in base64, and drawn again before that: JPEG,
/// 1600 pixels at most, under the server's limit, with nothing of where the photo was taken
@Test func commentsTakePictures() async throws {
    final class Seen: Transport, @unchecked Sendable {
        var request: URLRequest?
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            request = r
            let body = #"{"artifact":{"id":"a1","title":"T","entry":"i.html","version":1,"files":[],"versions":[],"comments":[{"id":"c1","version":1,"text":"","by":"me","created":"2026-12-12T00:00:00Z","images":2},{"id":"c2","version":1,"text":"z","by":"me","created":"2026-12-12T00:00:00Z"}]}}"#
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let seen = Seen(), api = API(base: URL(string: "https://a.example")!, transport: seen)
    let cs = try #require(try await api.addComment("a1", version: 1, at: nil, text: "", images: [Data("ab".utf8), Data("c".utf8)]).comments)
    #expect(try JSONSerialization.jsonObject(with: seen.request?.httpBody ?? Data()) as? [String: AnyHashable] == ["version": 1, "text": "", "images": ["YWI=", "Yw=="]])
    #expect(seen.request?.timeoutInterval == 120)
    #expect(api.imageURLs("a1", cs[0]).map(\.absoluteString) == ["https://a.example/api/artifacts/a1/comments/c1/images/1", "https://a.example/api/artifacts/a1/comments/c1/images/2"])
    #expect(api.imageURLs("a1", cs[1]).isEmpty)

    // Noise, which JPEG makes large, with a place in it; its left half is clear
    let w = 2400, h = 1800
    var px = [UInt8](repeating: 0, count: w * h * 4)
    for y in 0..<h { for x in w / 2..<w { for c in 0..<3 { px[(y * w + x) * 4 + c] = .random(in: 0...255) }; px[(y * w + x) * 4 + 3] = 255 } }
    let img = try #require(CGImage(width: w, height: h, bitsPerComponent: 8, bitsPerPixel: 32, bytesPerRow: w * 4, space: CGColorSpaceCreateDeviceRGB(),
                                   bitmapInfo: CGBitmapInfo(rawValue: CGImageAlphaInfo.premultipliedLast.rawValue), provider: CGDataProvider(data: Data(px) as CFData)!, decode: nil, shouldInterpolate: false, intent: .defaultIntent))
    let file = NSMutableData()
    let dst = try #require(CGImageDestinationCreateWithData(file, "public.png" as CFString, 1, nil))
    CGImageDestinationAddImage(dst, img, [kCGImagePropertyGPSDictionary: [kCGImagePropertyGPSLatitude: 35.5, kCGImagePropertyGPSLatitudeRef: "N"]] as CFDictionary)
    #expect(CGImageDestinationFinalize(dst))
    func said(_ d: Data) -> [CFString: Any] { CGImageSourceCreateWithData(d as CFData, nil).flatMap { CGImageSourceCopyPropertiesAtIndex($0, 0, nil) } as? [CFString: Any] ?? [:] }
    #expect(said(file as Data)[kCGImagePropertyGPSDictionary] != nil)

    let p = try #require(await Pic.make(file as Data))
    #expect(p.jpeg.prefix(2) == Data([0xFF, 0xD8]) && p.jpeg.count < 1_000_000)
    #expect(said(p.jpeg)[kCGImagePropertyGPSDictionary] == nil)
    let side = try #require(said(p.jpeg)[kCGImagePropertyPixelWidth] as? Int)
    #expect(side <= 1600 && side >= 1100)
    // What was clear is white, as a page shows it: dark letters on nothing stay readable
    let out = try #require(CGImageSourceCreateWithData(p.jpeg as CFData, nil).flatMap { CGImageSourceCreateImageAtIndex($0, 0, nil) })
    var one = [UInt8](repeating: 0, count: 4)
    let ctx = try #require(CGContext(data: &one, width: 1, height: 1, bitsPerComponent: 8, bytesPerRow: 4, space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
    ctx.draw(out, in: CGRect(x: -100, y: -100, width: out.width, height: out.height))
    #expect(one[0] > 250 && one[1] > 250 && one[2] > 250)

    #expect(await Pic.make(Data("not a picture".utf8)) == nil)
}

/// A sound's script: found among its files, its lines split by who says them
@Test func scripts() {
    #expect(scriptFile(["news.mp3", "README.md", "script.txt"], of: "news.mp3") == "script.txt")
    #expect(scriptFile(["news.mp3", "script.txt", "text/News.md"], of: "news.mp3") == "text/News.md")
    #expect(scriptFile(["news.mp3", "cover.webp", "notes.md"], of: "news.mp3") == "notes.md")
    #expect(scriptFile(["news.mp3", "a.md", "b.md"], of: "news.mp3") == nil && scriptFile(["news.mp3"], of: "news.mp3") == nil)
    #expect(scriptFile(["description.md", "news.mp3", "script.md"], of: "news.mp3") == "script.md")
    #expect(scriptFile(["a.md", "news.mp3", "news_script-ja.md"], of: "news.mp3") == "news_script-ja.md")
    #expect(scriptLines("\u{FEFF}# 今日\n午後３：３０から") == [ScriptLine(who: "今日"), ScriptLine(text: "午後３：３０から")])
    #expect(scriptLines("# 今日\n\n**Muse**: こんにちは\r\nアレックス：はい\n---\n時刻は 12:30 です\nhttps://a.example/x\nただの行") == [
        ScriptLine(who: "今日"), ScriptLine(who: "Muse", text: "こんにちは"), ScriptLine(who: "アレックス", text: "はい"),
        ScriptLine(text: "時刻は 12:30 です"), ScriptLine(text: "https://a.example/x"), ScriptLine(text: "ただの行")])
}

/// When a script's sentences are said: numbers heard as figures, a word misheard, a title and a note nobody says
@Test func scriptStartTimes() {
    let lines = scriptSentences("# 今日の話\nMuse: こんにちは、今日は十二月十六日です。最初はオープンAIのスカイダイブですね。\nアレックス: 次はクロードの新しい機能の話です。\n参考にした記事の一覧")
    #expect(lines.map(\.who) == ["今日の話", "Muse", "", "アレックス", ""])
    let words = "こんにちは、今日は 12月 16日です。最初はオープンAIのスカイライブですね。次はクロードの新しい機能の話です。"
    let heard = words.enumerated().map { Heard(text: String($1), at: Double($0)) } // a letter a second
    let t = startTimes(lines.map(\.text), heard: heard)
    let second = Double(words.distance(from: words.startIndex, to: words.range(of: "最初")!.lowerBound))
    let third = Double(words.distance(from: words.startIndex, to: words.range(of: "次は")!.lowerBound))
    #expect(t == [nil, 0, second, third, nil])
    #expect(startTimes(["まったく別の話をしている台本です。", "天気は晴れ、気温は二十度でした。"], heard: heard) == nil)
    #expect(startTimes([], heard: heard) == nil && startTimes(lines.map(\.text), heard: []) == nil)
    let twice = startTimes(["同じことをもう一度言います。", "同じことをもう一度言います。"], heard: "同じことをもう一度言います。同じことをもう一度言います。".enumerated().map { Heard(text: String($1), at: Double($0)) })
    #expect(twice == [0, 14])
}

/// A sentence that starts with a number heard as figures, after music: it starts where it was said, not in the music
@Test func scriptStartAfterPause() {
    func said(_ s: String, from: Double) -> [Heard] { s.enumerated().map { Heard(text: String($1), at: from + Double($0) * 0.1) } }
    let script = ["今日のニュースをお届けします。", "十二月の売上はとても好調でした。"]
    #expect(startTimes(script, heard: said("今日のニュースをお届けします。", from: 3) + said("12月の売上はとても好調でした。", from: 20)) == [3, 20])
    #expect(startTimes(script, heard: said("今日のニュースをお届けします", from: 3) + said("12月の売上はとても好調でした", from: 20)) == [3, 20]) // no marks heard
    // Words nobody wrote before it, and a line left out that starts as the next one does
    #expect(startTimes(script, heard: said("今日のニュースをお届けします。", from: 3) + said("ここで少し寄り道をします。", from: 10) + said("12月の売上はとても好調でした。", from: 20)) == [3, 20])
    let left = startTimes(["Thanks for listening to the show.", "Next up, a word from our sponsor.", "Next up, the weather for tomorrow."], heard: said("Thanks for listening to the show. Next up, the weather for tomorrow.", from: 0))
    #expect(left.map { $0.compactMap(\.self) == $0.compactMap(\.self).sorted() } == true)
    // The first sentence, its number first; a point in a number ends no sentence
    let point = [Heard(text: " 27.3", at: 5)] + said("の新しい機能を紹介します。", from: 6)
    #expect(startTimes(["二十七点三の新しい機能を紹介します。"], heard: point) == [5])
}

/// The names in it don't make a script English
@Test func scriptLanguages() {
    #expect(scriptLanguage(["OpenAIがGPT-5.5とCodexを発表しました。", "Claude CodeはMCPとSkillsに対応です。", "GitHub CopilotもXcode 27.3で使えます。", "Google DeepMindのGemini Live Duplex 1もAI Studioで試せます。"]) == "ja")
    #expect(scriptLanguage(["Good morning. The team went to 東京 and had 寿司 for lunch, then worked on the release."]) == "en")
    #expect(scriptLanguage(["Les équipes ont publié une nouvelle version de leur agent aujourd'hui."]) == "fr")
}

/// A link in an artifact's page to another one: a file's on the files host (with a page's key in it), or the page's #<id>
@Test func linksToAnotherArtifact() {
    let files = URL(string: "https://files.example"), app = URL(string: "https://app.example"), me = "0123456789ab", other = "ba9876543210"
    func led(_ s: String) -> [String]? { Row.led(URL(string: s)!, from: me, files: files, app: app).map { [$0.id, $0.version.map(String.init) ?? "-", $0.file ?? "-"] } }
    #expect(led("https://files.example/\(other)/v1/index.html") == [other, "1", "index.html"])
    #expect(led("https://files.example/\(other)~00ff/latest/a/b%20c.html?x#y") == [other, "-", "a/b c.html"])
    #expect(led("https://files.example/\(other)/v12/") == [other, "12", "-"])
    #expect(led("https://app.example/#\(other)") == [other, "-", "-"])
    #expect(led("https://app.example#\(other)/v2") == [other, "2", "-"])
    #expect(led("https://app.example/#\(me)/v2") == [me, "2", "-"]) // its own older version
    for s in ["https://files.example/\(me)/v1/b.html", "https://files.example/\(me)~00ff/v1/b.html", "https://files.example/_/keys.js", "https://files.example/",
              "https://app.example/#\(me)", "https://app.example/api/export#\(other)", "https://app.example/", "https://evil.example/#\(other)", "https://files.example:8443/\(other)/v1/", "about:blank"] {
        #expect(led(s) == nil, "\(s)")
    }
}

/// A link pressed in a page that runs no scripts (Markdown's, a PDF) opens the artifact it leads to: there is no press
/// for its script to say
@Test func linksInScriptlessPages() {
    #expect(WebView.scriptless(URL(string: "https://files.example/0123456789ab/v1/notes.md?render")))
    #expect(WebView.scriptless(URL(string: "https://files.example/0123456789ab/v1/Report.PDF")))
    #expect(!WebView.scriptless(URL(string: "https://files.example/0123456789ab/v1/index.html")) && !WebView.scriptless(nil))
}

/// A board is drawn under what covers its trailing side (the side column), as a page is, but the size it fits itself
/// in (BoardView.fit, middle) is without it already: its right side isn't put under the column, and taking the column
/// off again (#209) would fit it narrower
@MainActor @Test func boardFitsBesideTheSideColumn() async throws {
    final class Box { var size = CGSize.zero, inset = EdgeInsets(), drawn = CGSize.zero }
    let box = Box()
    let scene = try #require(UIApplication.shared.connectedScenes.first as? UIWindowScene)
    let w = UIWindow(windowScene: scene)
    w.frame = scene.screen.bounds
    let host = UIHostingController(rootView: GeometryReader { g in Color.clear.onAppear { box.drawn = g.size } } // as BoardView's
        .ignoresSafeArea(edges: [.bottom, .trailing])
        .onGeometryChange(for: EdgeInsets.self) { $0.safeAreaInsets } action: { box.inset = $0 }
        .onGeometryChange(for: CGSize.self) { $0.size } action: { box.size = $0 })
    host.additionalSafeAreaInsets.right = 80 // a side column
    w.rootViewController = host
    w.isHidden = false
    defer { w.isHidden = true }
    for _ in 0..<50 where box.drawn == .zero { try await Task.sleep(for: .milliseconds(20)) }
    #expect(box.drawn.width == w.bounds.width, "drawn under the column")
    #expect(box.inset.trailing >= 80 && box.size.width == w.bounds.width - box.inset.trailing, "fitted beside it")
}

/// What a page may ask for (a photo taken, sound recorded, an image saved) is said, in both languages: without it iOS
/// stops the app
@Test func pagesMayAskForTheCameraMicrophoneAndPhotos() throws {
    let en = try #require(Bundle.main.path(forResource: "en", ofType: "lproj").flatMap(Bundle.init(path:)))
    for k in ["NSCameraUsageDescription", "NSMicrophoneUsageDescription", "NSPhotoLibraryAddUsageDescription"] {
        let ja = Bundle.main.object(forInfoDictionaryKey: k) as? String
        #expect(ja?.isEmpty == false, "\(k)")
        let said = en.localizedString(forKey: k, value: nil, table: "InfoPlist")
        #expect(said != k && said != ja, "\(k) in English")
    }
}

/// One of them isn't "1 files", in English
@Test func countedInEnglish() throws {
    let en = try #require(Bundle.main.path(forResource: "en", ofType: "lproj").flatMap(Bundle.init(path:)))
    func said(_ key: String, _ args: any CVarArg...) -> String {
        String(format: en.localizedString(forKey: key, value: nil, table: nil), locale: Locale(identifier: "en"), arguments: args)
    }
    #expect([1, 2].map { said("変わったファイル %lld", $0) } == ["1 file changed", "2 files changed"])
    #expect([1, 2].map { said("同じファイル %lld", $0) } == ["1 file unchanged", "2 files unchanged"])
    #expect([1, 2].map { said("⋯ %lld 行", $0) } == ["⋯ 1 line", "⋯ 2 lines"])
    #expect([1, 2].map { said("未対応のコメント %lld", $0) } == ["1 open comment", "2 open comments"])
    #expect([1, 2].map { said("画像 %lld 枚", $0) } == ["1 image", "2 images"])
    #expect([1, 2].map { said("ゴミ箱の %lld 件を完全に削除しますか？", $0) } == ["Delete the 1 item in the trash for good?", "Delete the 2 items in the trash for good?"])
    #expect([1, 2].map { said("残り %lld 日 · %@", $0, "3 MB") } == ["1 day left · 3 MB", "2 days left · 3 MB"])
}

/// A project's mark grows with the text beside it
@Test @MainActor func projectMarkGrowsWithText() throws {
    func size(_ s: DynamicTypeSize, in room: CGFloat = 200) -> CGSize {
        UIHostingController(rootView: ProjectBadge(name: "ArtiTail").environment(\.dynamicTypeSize, s)).sizeThatFits(in: CGSize(width: room, height: room))
    }
    #expect(size(.large).height == 18)
    #expect(size(.accessibility3).height > 25)
    #expect(size(.accessibility3, in: 12) == size(.accessibility3), "its box as large as its letters in a narrow row, too")
}

/// A row stays in the list's width at every text size, with all it can have on it: wider, it slid off the edge
@Test @MainActor func rowFitsAtEveryTextSize() {
    struct Host: View {
        @Namespace var zoom
        let row: Row, size: DynamicTypeSize, library: Library
        var body: some View { RowView(row: row, hit: nil, showProject: true, showBot: true, showShelf: true, zoom: zoom) { _ in }.environment(\.dynamicTypeSize, size).environment(library) }
    }
    let library = Library(api: API(base: URL(string: "https://a.example")!))
    let full = Row(id: "a", title: "週次レポート", tags: ["a", "b", "c"], project: "ArtiTail", bot: true, entry: "w.ink", version: 12, updated: .now.addingTimeInterval(-3000), openComments: 12, done: true)
    for size in DynamicTypeSize.allCases {
        let w = UIHostingController(rootView: Host(row: full, size: size, library: library)).sizeThatFits(in: CGSize(width: 342, height: 2000)).width
        #expect(w < 343, "\(size): \(w)") // under a point: rounded to a pixel
    }
}

/// The digest's card holds its words at every text size: more than the card is tall, they ran off its edge
@Test @MainActor func digestCardFitsAtEveryTextSize() {
    let library = Library(api: API(base: URL(string: "https://a.example")!))
    var row = Row(id: "a", title: "週次レポートの長い題名がここに入ります", tags: [], project: "ArtiTail", bot: true, entry: "w.pdf", version: 12, updated: .now.addingTimeInterval(-3000), openComments: 0)
    row.description = String(repeating: "今週の変更をまとめました。", count: 12)
    for size in DynamicTypeSize.allCases {
        let s = UIHostingController(rootView: DigestCardInside(row: row).environment(\.dynamicTypeSize, size).environment(library)).sizeThatFits(in: CGSize(width: 342, height: 480))
        #expect(s.height <= 480.5 && s.width < 343, "\(size): \(s)")
    }
}

/// What a comment is on stays readable at every text size: a chip on one line with the others, or on a line of its own
@Test @MainActor func commentFactsFitAtEveryTextSize() {
    let c = Comment(id: "a", version: 12, text: "x", by: "local", created: .now.addingTimeInterval(-3000), doneIn: 13)
    func height(_ size: DynamicTypeSize, spot: String?, sent: String? = nil) -> CGFloat {
        UIHostingController(rootView: CommentFacts(c: c, spot: spot, sent: sent) {}.environment(\.dynamicTypeSize, size)).sizeThatFits(in: CGSize(width: 300, height: 2000)).height
    }
    #expect(height(.large, spot: String(repeating: "長い名前", count: 9)) < 24, "a long name gives way on one line")
    #expect(height(.large, spot: "ボードの要素") < 24)
    #expect(height(.large, spot: "ボードの要素", sent: "配信済み") < 45, "the time under the chips at most")
    #expect(height(.large, spot: "Quarterly report", sent: "Delivered") < 45)
    for size in DynamicTypeSize.allCases where size.isAccessibilitySize {
        #expect(height(size, spot: "ボードの要素") > 80, "\(size): one under another")
    }
}

/// Text another app shares, however it made the item: as an object, as an archived one (Safari's selection), as bytes;
/// a file's, as the file
@Test @MainActor func sharedTextIsRead() async throws {
    let id = UTType.plainText.identifier
    #expect(try await sharedText(NSItemProvider(object: "選んだ文" as NSString)) == .words("選んだ文"))
    #expect(try await sharedText(NSItemProvider(item: "選んだ文" as NSString, typeIdentifier: id)) == .words("選んだ文"))
    #expect(try await sharedText(NSItemProvider(item: Data("選んだ文".utf8) as NSData, typeIdentifier: UTType.utf8PlainText.identifier)) == .words("選んだ文"))
    #expect(try await sharedText(NSItemProvider(item: NSAttributedString(string: "選んだ文"), typeIdentifier: id)) == .words("選んだ文"))
    for e in [String.Encoding.utf16, .utf16LittleEndian] { // with its order said, and not
        for s in ["選んだ文", "濾過した水"] { // 濾's first byte is one an order mark begins with
            #expect(try await sharedText(NSItemProvider(item: s.data(using: e)! as NSData, typeIdentifier: UTType.utf16PlainText.identifier)) == .words(s))
        }
    }
    #expect(try await sharedText(NSItemProvider(object: URL(string: "https://example.com")! as NSURL)) == nil) // a link: read as one
    // A file's, its text type alone (a .txt from Files): sent as the file, with its name, not as words pasted
    let txt = FileManager.default.temporaryDirectory.appending(path: "\(UUID().uuidString)/notes.txt")
    try FileManager.default.createDirectory(at: txt.deletingLastPathComponent(), withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: txt.deletingLastPathComponent()) }
    try Data("選んだ文".utf8).write(to: txt)
    let f = NSItemProvider()
    f.registerFileRepresentation(forTypeIdentifier: id, fileOptions: [], visibility: .all) { done in done(txt, false, nil); return nil }
    #expect(try await sharedText(f) == .file)
}

/// What the share sheet is given, one by one, as it is sent: a photo's name and kind, text, a link, a file of text
@Test @MainActor func sharedItemsAreRead() async throws {
    let dir = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString), into = dir.appending(path: "in")
    try FileManager.default.createDirectory(at: into, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: dir) }
    let image = try #require(UIGraphicsImageRenderer(size: CGSize(width: 40, height: 30)).image { UIColor.red.setFill(); $0.fill(CGRect(x: 0, y: 0, width: 40, height: 30)) }.cgImage)
    func file(_ name: String, _ t: UTType) throws -> URL {
        let u = dir.appending(path: name)
        if t.conforms(to: .image), t != .svg {
            let dst = try #require(CGImageDestinationCreateWithURL(u as CFURL, t.identifier as CFString, 1, nil))
            CGImageDestinationAddImage(dst, image, [kCGImagePropertyOrientation: 6] as CFDictionary)
            #expect(CGImageDestinationFinalize(dst))
        } else { try Data("<svg xmlns='http://www.w3.org/2000/svg'/>".utf8).write(to: u) }
        return u
    }
    func provider(_ u: URL, _ t: UTType, named: String?) -> NSItemProvider {
        let p = NSItemProvider()
        p.registerFileRepresentation(forTypeIdentifier: t.identifier, fileOptions: [], visibility: .all) { done in done(u, false, nil); return nil }
        p.suggestedName = named
        return p
    }
    // [the file, its type, the name the app sharing it says → the name sent, its type]
    for (on, t, said, name, sent) in [("a.heic", UTType.heic, "IMG_1", "IMG_1.jpg", UTType.jpeg), ("b.heic", .heic, "IMG_1.HEIC", "IMG_1.jpg", .jpeg), ("c.jpg", .jpeg, "IMG_2", "IMG_2.jpeg", .jpeg),
        ("d.png", .png, nil, "d.png", .png), ("e.tiff", .tiff, "scan.tiff", "scan.tiff", .tiff), ("f.svg", .svg, "f", "f.svg", .svg)] as [(String, UTType, String?, String, UTType)] {
        let u = try file(on, t)
        guard case .file(let f)? = try await SharedItem.read(provider(u, t, named: said), into: into) else { Issue.record("\(on): not a file"); continue }
        #expect(f.name == name && f.url.deletingLastPathComponent().lastPathComponent == "in", "\(on): \(f.name)")
        if sent == t { #expect(try Data(contentsOf: f.url) == Data(contentsOf: u), "\(on): as it is") } else {
            let src = try #require(CGImageSourceCreateWithURL(f.url as CFURL, nil)), props = CGImageSourceCopyPropertiesAtIndex(src, 0, nil) as? [CFString: Any]
            #expect(CGImageSourceGetType(src) as String? == sent.identifier && props?[kCGImagePropertyOrientation] as? Int == 6 && props?[kCGImagePropertyPixelWidth] as? Int == image.width, "\(on)")
        }
    }
    guard case .text(let words)? = try await SharedItem.read(NSItemProvider(object: "# 議事録" as NSString), into: into) else { Issue.record("words"); return }
    #expect(words.name == "note.md" && words.title == "議事録" && !words.onlyLink)
    guard case .text(let link)? = try await SharedItem.read(NSItemProvider(object: URL(string: "https://example.com/a")! as NSURL), into: into) else { Issue.record("a link"); return }
    #expect(link.onlyLink)
    let txt = dir.appending(path: "notes.txt")
    try Data("x".utf8).write(to: txt)
    guard case .file(let notes)? = try await SharedItem.read(provider(txt, .plainText, named: nil), into: into) else { Issue.record("a file of text"); return }
    #expect(notes.name == "notes.txt")
    // Several, one not read (in iCloud): the others go, its place said; a link alone is counted
    let gone = NSItemProvider()
    gone.registerFileRepresentation(forTypeIdentifier: UTType.png.identifier, fileOptions: [], visibility: .all) { done in done(nil, false, CocoaError(.fileReadUnknown)); return nil }
    let all = await SharedItem.files([provider(dir.appending(path: "d.png"), .png, named: nil), gone, NSItemProvider(object: "# 議事録" as NSString), NSItemProvider(object: URL(string: "https://example.com/a")! as NSURL)], into: into)
    #expect(all.files.map(\.name) == ["d.png", "note.md"] && all.title == "議事録" && all.links == 1 && all.left?.contains("2") == true)
    // The phone's storage full at one: its place and that reason, and those after it that fit still go
    let big = NSItemProvider()
    big.registerFileRepresentation(forTypeIdentifier: UTType.png.identifier, fileOptions: [], visibility: .all) { done in done(nil, false, CocoaError(.fileWriteOutOfSpace)); return nil }
    let some = await SharedItem.files([big, gone, provider(dir.appending(path: "d.png"), .png, named: nil)], into: into)
    #expect(some.files.map(\.name) == ["d.png"] && some.left?.contains("1") == true && some.left?.contains("2") == true && some.left?.contains(say(CocoaError(.fileWriteOutOfSpace))) == true)
}

/// A word being converted (kana, not settled) in the field typed in: the list isn't searched for it
@Test @MainActor func wordsBeingConverted() throws {
    let scene = try #require(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
    let before = scene.keyWindow, w = UIWindow(windowScene: scene), field = UISearchTextField(frame: CGRect(x: 0, y: 0, width: 200, height: 40)), page = UIViewController()
    w.rootViewController = page
    page.view.addSubview(field)
    w.makeKeyAndVisible()
    defer { w.isHidden = true; before?.makeKey() }
    #expect(field.becomeFirstResponder() && !UIApplication.shared.converting)
    field.setMarkedText("ぎじろく", selectedRange: NSRange(location: 4, length: 0))
    #expect(UIApplication.shared.converting && field.text == "ぎじろく")
    field.unmarkText()
    #expect(!UIApplication.shared.converting)
}

/// Only a lost connection is tried again: what can't be played would be read over and over
@Test func offlineErrors() {
    let lost = NSError(domain: NSURLErrorDomain, code: NSURLErrorCannotConnectToHost)
    #expect(offline(lost))
    #expect(offline(NSError(domain: AVFoundationErrorDomain, code: -11800, userInfo: [NSUnderlyingErrorKey: lost])))
    #expect(!offline(NSError(domain: AVFoundationErrorDomain, code: AVError.fileFormatNotRecognized.rawValue, userInfo: [NSUnderlyingErrorKey: NSError(domain: NSOSStatusErrorDomain, code: -12847)])))
    #expect(!offline(nil))
    #expect(!offline(NSError(domain: NSURLErrorDomain, code: NSURLErrorFileDoesNotExist))) // an answer: it isn't there
}

/// A player played, or paused part way, holds its version as a newer one comes (ViewState); one not begun, ended or
/// that can't be played doesn't
@Test @MainActor func aVersionPlayingStays() async throws {
    let u = FileManager.default.temporaryDirectory.appending(path: "\(UUID().uuidString).wav")
    defer { try? FileManager.default.removeItem(at: u) }
    let f = AVAudioFormat(standardFormatWithSampleRate: 8000, channels: 1)!, b = AVAudioPCMBuffer(pcmFormat: f, frameCapacity: 80_000)!
    b.frameLength = 80_000
    do { try AVAudioFile(forWriting: u, settings: f.settings).write(from: b) }
    let head = Playhead(), player = AVPlayer(url: u)
    #expect(!head.holding, "none")
    head.player = player
    for _ in 0..<100 where player.currentItem?.status != .readyToPlay { try await Task.sleep(for: .milliseconds(50)) }
    #expect(!head.holding, "not begun")
    await player.seek(to: CMTime(seconds: 4, preferredTimescale: 600), toleranceBefore: .zero, toleranceAfter: .zero)
    #expect(head.holding)
    await player.seek(to: CMTime(seconds: 10, preferredTimescale: 600), toleranceBefore: .zero, toleranceAfter: .zero)
    #expect(!head.holding, "ended")
    head.asked = true
    #expect(head.holding, "a comment about it is being written")
    head.asked = false
    let bad = FileManager.default.temporaryDirectory.appending(path: "\(UUID().uuidString).wav")
    defer { try? FileManager.default.removeItem(at: bad) }
    try Data("no sound".utf8).write(to: bad)
    let broken = AVPlayer(url: bad)
    head.player = broken
    broken.play()
    for _ in 0..<100 where broken.currentItem?.status != .failed { try await Task.sleep(for: .milliseconds(50)) }
    #expect(!head.holding, "can't be played")
}

/// A server on this machine whose answers wait till it is let go
private final class SlowHost: @unchecked Sendable {
    private let queue = DispatchQueue(label: "held"), listener: NWListener, body: Data
    private var asked: [(NWConnection, String)] = [], free = false // on the queue

    init(_ body: Data) throws {
        self.body = body
        listener = try NWListener(using: .tcp)
        listener.newConnectionHandler = { [self] c in c.start(queue: queue); read(c) }
    }

    func start() async throws -> URL {
        listener.start(queue: queue)
        for _ in 0..<100 where listener.port == nil || listener.port == 0 { try await Task.sleep(for: .milliseconds(20)) }
        return URL(string: "http://localhost:\(try #require(listener.port).rawValue)/a.wav")!
    }

    func letGo() { queue.async { self.free = true; self.asked.forEach(self.answer); self.asked = [] } }
    func stop() { listener.cancel() }

    private func read(_ c: NWConnection) {
        c.receive(minimumIncompleteLength: 1, maximumLength: 65536) { [self] d, _, _, _ in
            guard let d, !d.isEmpty else { return c.cancel() }
            let ask = (c, String(decoding: d, as: UTF8.self))
            if free { answer(ask) } else { asked.append(ask) }
            read(c)
        }
    }

    private func answer(_ ask: (NWConnection, String)) {
        let r = ask.1.firstMatch(of: /(?i)range: bytes=(\d+)-(\d*)/), from = r.flatMap { Int($0.1) } ?? 0, to = min(r.flatMap { Int($0.2) } ?? .max, body.count - 1)
        let head = "HTTP/1.1 \(r == nil ? "200 OK" : "206 Partial Content")\r\nContent-Type: audio/wav\r\nAccept-Ranges: bytes\r\nContent-Length: \(to - from + 1)\r\n"
            + (r == nil ? "" : "Content-Range: bytes \(from)-\(to)/\(body.count)\r\n") + "\r\n"
        ask.0.send(content: Data(head.utf8) + body[from...to], completion: .idempotent)
    }
}

/// A sound still on its way says so, and 再生 pressed meanwhile plays it as it comes: both were a gray button and no word
@MainActor @Test func aSoundOnItsWay() async throws {
    let u = FileManager.default.temporaryDirectory.appending(path: "\(UUID().uuidString).wav")
    defer { try? FileManager.default.removeItem(at: u) }
    let f = AVAudioFormat(standardFormatWithSampleRate: 8000, channels: 1)!, b = AVAudioPCMBuffer(pcmFormat: f, frameCapacity: 480_000)!
    b.frameLength = 480_000
    do { try AVAudioFile(forWriting: u, settings: f.settings).write(from: b) }
    let server = try SlowHost(Data(contentsOf: u)), url = try await server.start()
    defer { server.stop() }
    try speak()
    let head = Playhead(), window = UIWindow(windowScene: try #require(UIApplication.shared.connectedScenes.first as? UIWindowScene))
    window.frame = CGRect(x: 0, y: 0, width: 393, height: 700)
    window.rootViewController = UIHostingController(rootView: SoundView(url: url, title: "a", playhead: head))
    window.isHidden = false
    defer { window.isHidden = true }
    func said(_ w: String) -> NSObject? { heard(window).first { $0.accessibilityLabel == w } }
    let loading = String(localized: "読み込んでいます…"), play = String(localized: "再生"), length = "1:00"
    try await until { said(loading) != nil }
    #expect(said(length) == nil)
    let button = try #require(said(play))
    #expect(!button.accessibilityTraits.contains(.notEnabled))
    #expect(said(String(localized: "15 秒進む"))?.accessibilityTraits.contains(.notEnabled) == true, "nowhere to go yet")
    _ = button.accessibilityActivate()
    try await until { said(String(localized: "一時停止")) != nil }
    #expect(said(loading) != nil)
    server.letGo()
    try await until { said(length) != nil }
    #expect(head.player?.rate == 1, "played by itself")
    head.player?.pause()
    try await until { said(loading) == nil }
}

/// A sound that couldn't be reached is asked for again; on its way since, it isn't said to be out of reach any more
@MainActor @Test func aSoundAskedForAgain() async throws {
    let sound = Sound(try #require(URL(string: "http://localhost:1/a.wav")), title: "a")
    try await until { sound.player.currentItem?.status == .failed }
    sound.again()
    #expect(sound.trying)
    sound.again()
    #expect(!sound.trying)
}

/// A note as the page shows it (14-board.js, bdText): a heading bold, a list with bullets, the rest as written
@Test func notesAsWritten() {
    let s = "# 見出し *a*\n- 一つ\n  * 二つ\n2*3*4 = 24 __init__.py `x` [y](https://z.example) **b**"
    let a = boardText(s)
    #expect(String(a.characters) == "見出し *a*\n• 一つ\n• 二つ\n2*3*4 = 24 __init__.py `x` [y](https://z.example) **b**")
    #expect(a.runs.filter { $0.inlinePresentationIntent == .stronglyEmphasized }.map { String(a[$0.range].characters) } == ["見出し *a*"])
    #expect(a.runs.allSatisfy { $0.link == nil })
    #expect(String(boardText("# h\r\n- a").characters) == "h\n• a")
}
