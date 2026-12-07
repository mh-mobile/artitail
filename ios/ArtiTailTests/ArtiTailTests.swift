import Foundation
import Testing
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

    let s = try API.decoder.decode(SearchResponse.self, from: Data(#"{"hits":{"a1":{"file":"index.html","text":"…words…"}},"partial":false}"#.utf8))
    #expect(s.hits["a1"]?.file == "index.html")
}

@Test func kinds() {
    #expect(Kind(of: "a/Index.HTML") == .html)
    #expect(Kind(of: "x.mov") == .video)
    #expect(Kind(of: "notes.md") == .doc)
    #expect(Kind(of: "p.heic") == .image)
    #expect(Kind(of: "data.csv") == .file)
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

@Test func searchesTheRowsFields() {
    let r = Row(id: "a", title: "設計メモ", description: "Tailnet の図", tags: ["arch"], project: "artitail", entry: "i.html", version: 1, updated: .now)
    #expect(matches(r, "メモ") && matches(r, "TAILNET") && matches(r, "arch") && matches(r, "Artitail") && matches(r, " "))
    #expect(!matches(r, "動画"))
}

/// The app's requests carry its header (the server's uiOnly) and JSON
@Test func writesSayTheyAreTheApp() async throws {
    final class Seen: Transport, @unchecked Sendable {
        var request: URLRequest?
        func send(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
            request = r
            let body = #"{"artifact":{"id":"a1","title":"T","entry":"i.html","version":1,"files":[],"versions":[]}}"#
            return (Data(body.utf8), HTTPURLResponse(url: r.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
    }
    let seen = Seen()
    _ = try await API(base: URL(string: "https://a.example")!, transport: seen).addComment("a1", version: 1, at: nil, text: "hi")
    let r = try #require(seen.request)
    #expect(r.url?.absoluteString == "https://a.example/api/artifacts/a1/comments")
    #expect(r.httpMethod == "POST")
    #expect(r.value(forHTTPHeaderField: "Artitail-App") == "1")
    #expect(r.value(forHTTPHeaderField: "Content-Type") == "application/json")
    #expect(try JSONSerialization.jsonObject(with: r.httpBody ?? Data()) as? [String: AnyHashable] == ["version": 1, "text": "hi"])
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
    } catch {
        Issue.record("\(error)")
    }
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

@Test func diffFiles() throws {
    let d = try API.decoder.decode(DiffResponse.self, from: Data(#"{"from":1,"to":3,"files":[{"name":"a.html","status":"changed","size":10,"was_size":2000000},{"name":"b.md","status":"changed","size":5,"was_size":4},{"name":"c.png","status":"changed"},{"name":"n.txt","was":"o.txt","status":"same"}]}"#.utf8))
    #expect(d.files.map(\.comparable) == [false, true, false, false])
    #expect(d.files[3].was == "o.txt")
}

/// The list's filter, as the page's: a project (any case, or none), the first version's device, every tag picked,
/// and the query ("#" tags only, "@" the device only, else the fields or the files' text)
@Test func filtering() {
    let a = Row(id: "a", title: "設計メモ", tags: ["arch", "ios"], project: "ArtiTail", device: "mac", entry: "i.html", version: 1, updated: .now)
    let b = Row(id: "b", title: "議事録", tags: ["memo"], device: "iphone", entry: "n.md", version: 1, updated: .now)
    let both = [a, b]
    func ids(_ f: Filter, hits: Set<String> = []) -> [String] { both.filter { f.keeps($0, hit: hits.contains($0.id)) }.map(\.id) }
    #expect(ids(Filter()) == ["a", "b"])
    #expect(ids(Filter(project: "artitail")) == ["a"])
    #expect(ids(Filter(project: Filter.noProject)) == ["b"])
    #expect(ids(Filter(device: "iphone")) == ["b"])
    #expect(ids(Filter(tags: ["arch", "ios"])) == ["a"])
    #expect(ids(Filter(tags: ["arch", "memo"])) == [])
    #expect(ids(Filter(query: "#mem")) == ["b"])
    #expect(ids(Filter(query: "#")) == ["a", "b"])
    #expect(ids(Filter(query: "@ma")) == ["a"])
    #expect(ids(Filter(query: "議事")) == ["b"])
    #expect(ids(Filter(query: "#議事")) == []) // a tag, not the title
    #expect(ids(Filter(query: "zz"), hits: ["a"]) == ["a"]) // the files' text
    #expect(Filter(query: "zz").searchesFiles && !Filter(query: "#zz").searchesFiles && !Filter(query: "@zz").searchesFiles && !Filter(query: "z").searchesFiles)
}

/// One project per name whatever its case, spelled as a person spelled it; devices and tags most used first
@Test func pickerCounts() {
    func row(_ id: String, _ p: String?, bot: Bool = false, device: String? = nil) -> Row {
        Row(id: id, title: id, project: p, device: device, bot: bot, entry: "i.html", version: 1, updated: .now)
    }
    let rows = [row("1", "ARTITAIL", bot: true, device: "m"), row("2", "ArtiTail", device: "p"), row("3", "zeta", device: "p"), row("4", nil)]
    #expect(projectCounts(rows) == [Count(name: "ArtiTail", n: 2), Count(name: "zeta", n: 1)])
    #expect(projectCounts(rows.reversed()) == [Count(name: "ArtiTail", n: 2), Count(name: "zeta", n: 1)])
    #expect(counts(["m", "p", "p", "a"]) == [Count(name: "p", n: 2), Count(name: "a", n: 1), Count(name: "m", n: 1)])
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
