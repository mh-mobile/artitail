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
