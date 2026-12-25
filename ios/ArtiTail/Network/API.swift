import Foundation

/// The one thing tests replace: send a request, get its body and status.
protocol Transport: Sendable {
    func send(_ request: URLRequest) async throws -> (Data, HTTPURLResponse)
    /// The body as lines while they come (an answer streamed)
    func lines(_ request: URLRequest) async throws -> (HTTPURLResponse, AsyncThrowingStream<String, any Error>)
    /// The body from a file, saying how much of it has gone (0...1)
    func upload(_ request: URLRequest, fromFile: URL, progress: @escaping @Sendable (Double) -> Void) async throws -> (Data, HTTPURLResponse)
}

extension Transport {
    func lines(_ request: URLRequest) async throws -> (HTTPURLResponse, AsyncThrowingStream<String, any Error>) {
        let (data, http) = try await send(request)
        let all = String(decoding: data, as: UTF8.self).split(separator: "\n").map(String.init)
        return (http, AsyncThrowingStream { c in all.forEach { c.yield($0) }; c.finish() })
    }

    func upload(_ request: URLRequest, fromFile file: URL, progress: @escaping @Sendable (Double) -> Void) async throws -> (Data, HTTPURLResponse) {
        var r = request
        r.httpBody = try Data(contentsOf: file)
        return try await send(r)
    }
}

extension URLSession: Transport {
    /// The API's: nothing kept on the disk (no cache, no cookies), in the app and its extensions alike
    static let artitail = URLSession(configuration: .ephemeral)
    /// Thumbnails and photos, kept in URLCache.artifacts. Named here: setting URLCache.shared at launch didn't reach
    /// AsyncImage, which kept them in the system's cache (emptied at each launch)
    static let images: URLSession = {
        let c = URLSessionConfiguration.default
        c.urlCache = .artifacts
        return URLSession(configuration: c)
    }()

    func send(_ request: URLRequest) async throws -> (Data, HTTPURLResponse) {
        let (data, response) = try await data(for: request)
        guard let http = response as? HTTPURLResponse else { throw URLError(.badServerResponse) }
        return (data, http)
    }

    func lines(_ request: URLRequest) async throws -> (HTTPURLResponse, AsyncThrowingStream<String, any Error>) {
        let (bytes, response) = try await bytes(for: request)
        guard let http = response as? HTTPURLResponse else { throw URLError(.badServerResponse) }
        let stream = AsyncThrowingStream<String, any Error> { c in
            let t = Task {
                do {
                    for try await line in bytes.lines { c.yield(line) }
                    c.finish()
                } catch { c.finish(throwing: error) }
            }
            c.onTermination = { _ in t.cancel() } // stopped: the connection goes, and claude on the Mac with it
        }
        return (http, stream)
    }

    func upload(_ request: URLRequest, fromFile file: URL, progress: @escaping @Sendable (Double) -> Void) async throws -> (Data, HTTPURLResponse) {
        let (data, response) = try await upload(for: request, fromFile: file, delegate: Sent(progress))
        guard let http = response as? HTTPURLResponse else { throw URLError(.badServerResponse) }
        return (data, http)
    }
}

/// Tells how much of a body has been sent
private final class Sent: NSObject, URLSessionTaskDelegate, Sendable {
    let report: @Sendable (Double) -> Void
    init(_ report: @escaping @Sendable (Double) -> Void) { self.report = report }

    func urlSession(_ session: URLSession, task: URLSessionTask, didSendBodyData _: Int64, totalBytesSent: Int64, totalBytesExpectedToSend: Int64) {
        if totalBytesExpectedToSend > 0 { report(Double(totalBytesSent) / Double(totalBytesExpectedToSend)) }
    }
}

/// The server's answer when it isn't 2xx: its text says why (in the phone's language).
struct APIError: LocalizedError, Sendable {
    let status: Int
    let message: String
    var errorDescription: String? { message.isEmpty ? "HTTP \(status)" : message }
}

extension APIError {
    /// The server's words, said as they are; a page of HTML isn't them (a proxy's): the status alone, as the page (errWords)
    init(status: Int, body: String) {
        let s = body.trimmingCharacters(in: .whitespacesAndNewlines)
        self.init(status: status, message: s.hasPrefix("<") ? "" : s)
    }
}

/// ArtiTail's JSON API (internal/server/api.go), over the tailnet like the page.
struct API: Sendable {
    let base: URL
    var transport: any Transport = URLSession.artitail

    // MARK: reads

    /// A page of the list for f, limit rows after the cursor
    func list(_ f: Filter, after: String? = nil, limit: Int) async throws -> ListResponse {
        try decode(await send(request("GET", url("api/artifacts", items: f.items(after: after, limit: limit)))))
    }

    func artifact(_ id: String) async throws -> ArtifactResponse { try await get("api/artifacts/\(id)") }

    /// The server's word, a line "data: …", each time a version is published (and once at once), till it ends the
    /// stream (after 5 minutes); the owner's only
    func events() async throws -> AsyncThrowingStream<String, any Error> {
        var r = request("GET", url("api/events"))
        r.timeoutInterval = 60 // the server says it is there every 15 s
        let (http, lines) = try await transport.lines(r)
        guard http.statusCode == 200 else { throw APIError(status: http.statusCode, message: "") }
        return lines
    }

    /// Whether this phone is the owner's (only the owner comments and asks AI), and Ask AI is on
    func askStatus() async throws -> AskStatus { try await get("api/ask") }

    /// Asks claude on the Mac about a version: the answer's text as it comes (NDJSON: {"t"}, then {"done"} or
    /// {"error"}). Stopping the stream stops the answer.
    func ask(_ id: String, version: Int, question: String, history: [AskTurn], at: Double?) async throws -> AsyncThrowingStream<String, any Error> {
        struct In: Encodable { let question: String; let history: [AskTurn]; let at: Double? }
        var r = request("POST", url("api/artifacts/\(id)/versions/\(version)/ask"))
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.httpBody = try JSONEncoder().encode(In(question: question, history: history, at: at))
        r.timeoutInterval = 300 // an answer can be slow to start
        let (http, lines) = try await transport.lines(r)
        guard (200..<300).contains(http.statusCode) else {
            var body = ""
            for try await l in lines { body += l + "\n" }
            throw APIError(status: http.statusCode, body: body)
        }
        return AsyncThrowingStream { c in
            let t = Task {
                do {
                    for try await line in lines {
                        switch AskEvent(line: line) {
                        case .text(let s): c.yield(s)
                        case .done: c.finish(); return
                        case .failed(let why): c.finish(throwing: APIError(status: 200, message: why)); return
                        case nil: continue
                        }
                    }
                    c.finish(throwing: APIError(status: 0, message: String(localized: "途中で切れました")))
                } catch { c.finish(throwing: error) }
            }
            c.onTermination = { _ in t.cancel() }
        }
    }

    /// Version v's files against the version before it
    func diff(_ id: String, version: Int) async throws -> DiffResponse { try await get("api/artifacts/\(id)/diff", query: ["v": String(version)]) }

    /// A file of a version as text (the files host)
    func text(_ url: URL) async throws -> String {
        String(decoding: try await data(url), as: UTF8.self)
    }

    /// A file of a version (the files host)
    func data(_ url: URL) async throws -> Data { try await send(URLRequest(url: url)) }

    func thumbURL(_ id: String, version: Int) -> URL {
        url("api/artifacts/\(id)/thumb", query: ["v": String(version), "k": "4"]) // k: as the page's (a board's: the first picture it shows)
    }

    /// A PDF's first page or a video's first frame, for its node on a board (file: its path in the version)
    func coverURL(_ id: String, version: Int, file: String) -> URL {
        url("api/artifacts/\(id)/cover", query: ["v": String(version), "f": file, "k": "1"]) // k: as the page's
    }

    // MARK: comments (the owner's)

    /// images: JPEGs (commentPicture's), 4 at most. cid: its own id (8 hex), the same each time it is sent: the
    /// server adds it once (a server before v0.107 refuses it)
    func addComment(_ id: String, cid: String? = nil, version: Int, at: Double?, on spot: CommentSpot? = nil, text: String, images: [Data] = []) async throws -> Artifact {
        struct In: Encodable { let id: String?; let version: Int; let at: Double?; var node: String?; var edge: String?; let text: String; let images: [Data]? }
        var body = In(id: cid, version: version, at: at, text: text, images: images.isEmpty ? nil : images)
        switch spot {
        case .node(let n): body.node = n
        case .edge(let e): body.edge = e
        case nil: break
        }
        return try await write("POST", "api/artifacts/\(id)/comments", body, timeout: images.isEmpty ? 30 : 120) // pictures: a while, on a slow line
    }

    /// A comment's pictures, small enough to be shown as they are
    func imageURLs(_ id: String, _ c: Comment) -> [URL] {
        (0..<max(0, c.images ?? 0)).map { url("api/artifacts/\(id)/comments/\(c.id)/images/\($0 + 1)") }
    }

    func setDone(_ id: String, comment: String, done: Bool) async throws -> Artifact {
        struct In: Encodable { let done: Bool }
        return try await write("PATCH", "api/artifacts/\(id)/comments/\(comment)", In(done: done))
    }

    /// The owner saw version `version` (the latest, shown): it is read then, on every device. unread: the latest
    /// unread again, as the owner asked
    func seen(_ id: String, version: Int, unread: Bool = false) async throws {
        struct In: Encodable { let version: Int; let unread: Bool? } // left out when false: as before
        var r = request("POST", url("api/artifacts/\(id)/seen"))
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.httpBody = try JSONEncoder().encode(In(version: version, unread: unread ? true : nil))
        _ = try await send(r)
    }

    /// The artifact done (off the list until a new version) or back; latest: the newest version seen (a newer one
    /// meanwhile: 409, not marked)
    func markDone(_ id: String, latest: Int, done: Bool) async throws -> Artifact {
        struct In: Encodable { let done: Bool; let latest: Int }
        return try await write("PATCH", "api/artifacts/\(id)/done", In(done: done, latest: latest))
    }

    /// The artifact kept to come back to (a new version stays there), or back in the inbox
    func keep(_ id: String, _ kept: Bool) async throws -> Artifact {
        struct In: Encodable { let kept: Bool }
        return try await write("PATCH", "api/artifacts/\(id)/kept", In(kept: kept))
    }

    /// The open comments to the owner's agent waiting for them (wait_for_comments), or the next one to wait;
    /// whether one is waiting
    func sendToAgent(_ id: String) async throws -> Bool {
        struct Out: Decodable { let waiting: Bool }
        var r = request("POST", url("api/artifacts/\(id)/send"))
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.httpBody = Data("{}".utf8)
        return try (decode(await send(r)) as Out).waiting
    }

    /// Older servers have no status endpoint; no record also means no send on this server run.
    func commentDelivery(_ id: String) async throws -> CommentDelivery? {
        struct Out: Decodable { let delivery: CommentDelivery? }
        do {
            let out: Out = try await get("api/artifacts/\(id)/delivery")
            return out.delivery
        } catch let e as APIError where e.status == 404 { return nil }
    }

    /// Whether the owner's agent waits for comments (wait_for_comments)
    func agentWaiting() async throws -> AgentsWaiting { try await get("api/agents/waiting") }

    /// Every agent waiting for comments told to stop
    func stopAgents() async throws {
        var r = request("POST", url("api/agents/stop"))
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.httpBody = Data("{}".utf8)
        _ = try await send(r)
    }

    func deleteComment(_ id: String, comment: String) async throws -> Artifact {
        try await write("DELETE", "api/artifacts/\(id)/comments/\(comment)", Optional<Int>.none)
    }

    // MARK: adding and editing

    /// A new artifact, or a new version of one (POST /api/artifacts, multipart): the artifact as it is now, and the
    /// version this request made. key: the same for the same upload sent again (its answer lost): the server makes it
    /// once, and answers a retry with the version it made then (a newer one may have come since)
    func upload(_ files: [UploadFile], as target: UploadTarget, key: String, progress: @escaping @Sendable (Double) -> Void) async throws -> (artifact: Artifact, version: Int) {
        let body = FileManager.default.temporaryDirectory.appending(path: "upload-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: body) }
        let board = if case .board = target { true } else { false }
        let boundary = try writeMultipart(fields: target.fields, files: files, to: body, renaming: !board) // a board names its files
        var r = request("POST", url("api/artifacts"))
        r.setValue("multipart/form-data; boundary=\(boundary)", forHTTPHeaderField: "Content-Type")
        r.setValue(key, forHTTPHeaderField: "Idempotency-Key")
        r.timeoutInterval = 120 // the server drops one that stops sending for two minutes
        let (data, http) = try await transport.upload(r, fromFile: body, progress: progress)
        let o: ArtifactResponse = try decode(check(data, http))
        return (o.artifact, o.version ?? o.artifact.version) // a server before v0.107 doesn't say
    }

    /// Title, description, tags, project: nil ones are kept as they are (PATCH /api/artifacts/{id}). tagsWas: the tags as
    /// they were shown: only what was added and taken off is done to those there now (nil: tags replaces them all)
    func edit(_ id: String, title: String? = nil, description: String? = nil, tags: [String]? = nil, tagsWas: [String]? = nil, project: String? = nil) async throws -> Artifact {
        struct In: Encodable { let title: String?; let description: String?; let tags: [String]?; let tags_was: [String]?; let project: String? }
        return try await write("PATCH", "api/artifacts/\(id)", In(title: title, description: description, tags: tags, tags_was: tags == nil ? nil : tagsWas, project: project))
    }

    // MARK: deleting

    /// One version; the artifact as it is left
    func deleteVersion(_ id: String, _ v: Int) async throws -> Artifact {
        try await write("DELETE", "api/artifacts/\(id)/versions/\(v)", Optional<Int>.none)
    }

    /// All of it; latest: the newest version seen (a newer one meanwhile: 409, nothing deleted)
    func delete(_ id: String, latest: Int) async throws {
        var r = request("DELETE", url("api/artifacts/\(id)", query: ["latest": String(latest)]))
        r.httpBody = nil
        _ = try await send(r)
    }

    // MARK: the trash (the owner's)

    func trash() async throws -> [Trashed] {
        struct Out: Decodable { let trash: [Trashed] }
        let o: Out = try await get("api/trash")
        return o.trash
    }

    /// Back in the list as it was
    func restore(_ key: String) async throws { try await trash("POST", "api/trash/\(key)/restore") }

    /// Removed for good
    func purge(_ key: String) async throws { try await trash("DELETE", "api/trash/\(key)") }

    private func trash(_ method: String, _ path: String) async throws {
        var r = request(method, url(path))
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        _ = try await send(r)
    }

    /// The Mac's nodes whose Tailscale key runs out in under 30 days (the owner's)
    func expiring() async throws -> [ExpiringNode] {
        struct Node: Decodable { let name: String; let expires: Date? }
        struct Out: Decodable { let nodes: [Node] }
        let o: Out = try await get("api/isolation")
        return o.nodes.compactMap { n in n.expires.map { ExpiringNode(name: n.name, expires: $0) } }
    }

    // MARK: notifications

    /// This phone, told of each artifact and version published (the owner's; the server refuses the rest); false:
    /// the Mac has no APNs key
    func registerPush(token: String, team: String, env: String, topic: String) async throws -> Bool {
        struct In: Encodable { let token, team, env, topic: String }
        struct Out: Decodable { let on: Bool }
        var r = request("POST", url("api/push"))
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.httpBody = try JSONEncoder().encode(In(token: token, team: team, env: env, topic: topic))
        return try (decode(await send(r)) as Out).on
    }

    // MARK: plumbing

    func url(_ path: String, query: [String: String] = [:]) -> URL {
        url(path, items: query.sorted { $0.key < $1.key }.map { URLQueryItem(name: $0.key, value: $0.value) })
    }

    /// Each value escaped but for the unreserved characters: Go reads a "+" left as it is as a space
    func url(_ path: String, items: [URLQueryItem]) -> URL {
        let u = base.appending(path: path)
        guard !items.isEmpty, var c = URLComponents(url: u, resolvingAgainstBaseURL: false) else { return u }
        c.percentEncodedQueryItems = items.map { URLQueryItem(name: $0.name, value: $0.value?.addingPercentEncoding(withAllowedCharacters: API.unreserved)) }
        return c.url ?? u
    }

    /// The build (project.yml: the commits it has), never empty
    static let build = (Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String).flatMap { $0.isEmpty ? nil : $0 } ?? "1"

    private static let unreserved = CharacterSet(charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~")

    func request(_ method: String, _ url: URL) -> URLRequest {
        var r = URLRequest(url: url)
        r.httpMethod = method
        r.setValue(API.build, forHTTPHeaderField: "Artitail-App") // the server's uiOnly: this app is the page (and its build)
        r.setValue(Locale.preferredLanguages.first ?? "ja", forHTTPHeaderField: "Accept-Language")
        r.timeoutInterval = 30
        return r
    }

    private func get<T: Decodable>(_ path: String, query: [String: String] = [:]) async throws -> T {
        try decode(await send(request("GET", url(path, query: query))))
    }

    /// A JSON write; the server answers with the artifact as it is now
    private func write<In: Encodable>(_ method: String, _ path: String, _ body: In?, timeout: TimeInterval = 30) async throws -> Artifact {
        var r = request(method, url(path))
        r.timeoutInterval = timeout
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        if let body { r.httpBody = try JSONEncoder().encode(body) }
        return try (decode(await send(r)) as ArtifactResponse).artifact
    }

    func send(_ r: URLRequest) async throws -> Data {
        let (data, http) = try await transport.send(r)
        return try check(data, http)
    }

    private func check(_ data: Data, _ http: HTTPURLResponse) throws -> Data {
        guard (200..<300).contains(http.statusCode) else {
            throw APIError(status: http.statusCode, body: String(decoding: data, as: UTF8.self))
        }
        return data
    }

    private func decode<T: Decodable>(_ data: Data) throws -> T {
        try API.decoder.decode(T.self, from: data)
    }

    /// snake_case keys, and Go's times: RFC 3339, with fractions of a second or none (and an offset such as +09:00 or Z)
    static let decoder: JSONDecoder = {
        let d = JSONDecoder()
        d.keyDecodingStrategy = .convertFromSnakeCase
        d.dateDecodingStrategy = .custom { dec in
            let s = try dec.singleValueContainer().decode(String.self)
            guard let t = ISO8601DateFormatter.fractional.date(from: s) ?? ISO8601DateFormatter.whole.date(from: s) else {
                throw DecodingError.dataCorrupted(.init(codingPath: dec.codingPath, debugDescription: "not a date: \(s)"))
            }
            return t
        }
        return d
    }()
}

// Only read after they're made (date(from:) is thread-safe)
private extension ISO8601DateFormatter {
    nonisolated(unsafe) static let fractional: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f
    }()
    nonisolated(unsafe) static let whole = ISO8601DateFormatter()
}

/// An error as a person reads it: the server's words, or what to check
func say(_ error: any Error) -> String {
    if let e = error as? APIError { return e.message.isEmpty ? "HTTP \(e.status)" : e.message }
    if full(error) { return String(localized: "この端末に保存できませんでした。空き容量を確かめてください。") }
    guard let e = error as? URLError else { return error.localizedDescription }
    switch e.code {
    case .notConnectedToInternet, .cannotFindHost, .cannotConnectToHost, .networkConnectionLost, .dnsLookupFailed, .dataNotAllowed, .internationalRoamingOff:
        return String(localized: "つながりません。Tailscale がオンか確かめてください。")
    case .timedOut: return String(localized: "時間内に答えがありませんでした。Tailscale がオンか、サーバーが動いているか確かめてください。")
    case .appTransportSecurityRequiresSecureConnection: return String(localized: "http のアドレスにはつなげません。https のアドレスにしてください。")
    case .secureConnectionFailed, .serverCertificateHasBadDate, .serverCertificateUntrusted, .serverCertificateHasUnknownRoot,
         .serverCertificateNotYetValid, .clientCertificateRejected, .clientCertificateRequired:
        return String(localized: "安全につなげませんでした（証明書）。アドレスが ArtiTail の https のものか確かめてください。")
    default: return e.localizedDescription
    }
}

/// The phone's storage is full (a file a download writes, too), however deep in the error that is said
func full(_ error: any Error) -> Bool {
    let e = error as NSError
    return e.domain == NSCocoaErrorDomain && e.code == NSFileWriteOutOfSpaceError || e.domain == NSPOSIXErrorDomain && e.code == Int(ENOSPC)
        || e.domain == NSURLErrorDomain && [NSURLErrorCannotWriteToFile, NSURLErrorCannotCreateFile].contains(e.code)
        || (e.userInfo[NSUnderlyingErrorKey] as? any Error).map(full) == true
}

extension URLCache {
    /// Thumbnails and photos, kept between runs so they aren't sent again over the phone's data: their URLs name a
    /// version (it never changes, the server says immutable). The API isn't in it (URLSession.artitail is
    /// ephemeral), nor pages (the web view's store isn't persistent). In Caches (not backed up), unreadable while
    /// the phone is locked, 500 MB at most; leaving the server empties it (Server.forget).
    static let artifacts: URLCache = {
        let dir = URL.cachesDirectory.appending(path: "artifacts", directoryHint: .isDirectory)
        let complete: [FileAttributeKey: Any] = [.protectionKey: FileProtectionType.complete]
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true, attributes: complete)
        try? FileManager.default.setAttributes(complete, ofItemAtPath: dir.path) // made by an earlier run: files made in it take its class
        return URLCache(memoryCapacity: 64 << 20, diskCapacity: 500 << 20, directory: dir)
    }()
}

/// waiting: an agent waits for comments; recent: or did a while ago (it may be addressing them, to wait again);
/// stopped: the owner told them to stop
struct AgentsWaiting: Decodable, Equatable {
    let waiting: Bool
    let recent: Bool
    let stopped: Bool
}
