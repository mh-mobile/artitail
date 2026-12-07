import Foundation

/// The one thing tests replace: send a request, get its body and status.
protocol Transport: Sendable {
    func send(_ request: URLRequest) async throws -> (Data, HTTPURLResponse)
}

extension URLSession: Transport {
    func send(_ request: URLRequest) async throws -> (Data, HTTPURLResponse) {
        let (data, response) = try await data(for: request)
        guard let http = response as? HTTPURLResponse else { throw URLError(.badServerResponse) }
        return (data, http)
    }
}

/// The server's answer when it isn't 2xx: its text says why (in the phone's language).
struct APIError: LocalizedError, Sendable {
    let status: Int
    let message: String
    var errorDescription: String? { message.isEmpty ? "HTTP \(status)" : message }
}

/// ArtiTail's JSON API (internal/server/api.go), over the tailnet like the page.
struct API: Sendable {
    let base: URL
    var transport: any Transport = URLSession.shared

    // MARK: reads

    func list() async throws -> ListResponse { try await get("api/artifacts") }
    func artifact(_ id: String) async throws -> Artifact { try await (get("api/artifacts/\(id)") as ArtifactResponse).artifact }
    func search(_ q: String) async throws -> SearchResponse { try await get("api/search", query: ["q": q]) }

    /// Whether this phone is the owner's (only the owner comments): GET /api/ask says
    func isOwner() async throws -> Bool {
        struct Out: Decodable { let owner: Bool }
        return try await (get("api/ask") as Out).owner
    }

    func thumbURL(_ id: String, version: Int) -> URL {
        url("api/artifacts/\(id)/thumb", query: ["v": String(version), "k": "3"])
    }

    // MARK: comments (the owner's)

    func addComment(_ id: String, version: Int, at: Double?, text: String) async throws -> Artifact {
        struct In: Encodable { let version: Int; let at: Double?; let text: String }
        return try await write("POST", "api/artifacts/\(id)/comments", In(version: version, at: at, text: text))
    }

    func setDone(_ id: String, comment: String, done: Bool) async throws -> Artifact {
        struct In: Encodable { let done: Bool }
        return try await write("PATCH", "api/artifacts/\(id)/comments/\(comment)", In(done: done))
    }

    func deleteComment(_ id: String, comment: String) async throws -> Artifact {
        try await write("DELETE", "api/artifacts/\(id)/comments/\(comment)", Optional<Int>.none)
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

    // MARK: plumbing

    func url(_ path: String, query: [String: String] = [:]) -> URL {
        let u = base.appending(path: path)
        return query.isEmpty ? u : u.appending(queryItems: query.sorted { $0.key < $1.key }.map { URLQueryItem(name: $0.key, value: $0.value) })
    }

    private func request(_ method: String, _ url: URL) -> URLRequest {
        var r = URLRequest(url: url)
        r.httpMethod = method
        r.setValue("1", forHTTPHeaderField: "Artitail-App") // the server's uiOnly: this app is the page
        r.setValue(Locale.preferredLanguages.first ?? "ja", forHTTPHeaderField: "Accept-Language")
        r.timeoutInterval = 30
        return r
    }

    private func get<T: Decodable>(_ path: String, query: [String: String] = [:]) async throws -> T {
        try decode(await send(request("GET", url(path, query: query))))
    }

    /// A JSON write; the server answers with the artifact as it is now
    private func write<In: Encodable>(_ method: String, _ path: String, _ body: In?) async throws -> Artifact {
        var r = request(method, url(path))
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        if let body { r.httpBody = try JSONEncoder().encode(body) }
        return try (decode(await send(r)) as ArtifactResponse).artifact
    }

    private func send(_ r: URLRequest) async throws -> Data {
        let (data, http) = try await transport.send(r)
        guard (200..<300).contains(http.statusCode) else {
            throw APIError(status: http.statusCode, message: String(decoding: data, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines))
        }
        return data
    }

    private func decode<T: Decodable>(_ data: Data) throws -> T {
        try API.decoder.decode(T.self, from: data)
    }

    /// Go's times: RFC 3339, with fractions of a second or none (and an offset such as +09:00 or Z)
    static let decoder: JSONDecoder = {
        let d = JSONDecoder()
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
