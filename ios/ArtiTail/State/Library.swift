import Foundation
import Observation

/// Everything the screens read about one server: the list, the artifacts opened, the owner's colors.
@MainActor @Observable final class Library {
    enum Phase: Equatable { case idle, loading, loaded(Date), failed(String) }

    private(set) var phase: Phase = .idle
    private(set) var rows: [Row] = []
    private(set) var filesURL: URL?
    private(set) var colors: [String: String] = [:]
    private(set) var ask: AskStatus?
    var isOwner: Bool { ask?.owner == true }
    /// The artifacts opened, with their versions and comments (the list's rows have neither)
    private(set) var details: [String: Artifact] = [:]
    /// Ones that couldn't be read, and why (deleted elsewhere: not found)
    private(set) var detailErrors: [String: String] = [:]
    /// Full-text hits for hitsFor (the query they answer)
    private(set) var hits: [String: Hit] = [:]
    private(set) var hitsFor = ""

    @ObservationIgnored let api: API

    init(api: API) { self.api = api }

    /// Each project once, whatever its case
    var projects: [String] { projectCounts(rows).map(\.name) }
    var deviceCounts: [Count] { counts(rows.compactMap(\.device)) }
    var tagCounts: [Count] { counts(rows.flatMap { $0.tags ?? [] }) }

    /// The rows to show: by the filter (the list's fields, or the files' text for the query searched)
    func visible(_ f: Filter) -> [Row] {
        let hit = f.searchesFiles && hitsFor == f.scoped.text
        return rows.filter { f.keeps($0, hit: hit && hits[$0.id] != nil) }
    }

    /// The words found in a row's files, for the query shown
    func hit(_ id: String, _ f: Filter) -> Hit? { f.searchesFiles && hitsFor == f.scoped.text ? hits[id] : nil }

    func color(_ kind: Kind) -> String { colors[kind.rawValue] ?? kind.defaultColor }

    // MARK: reading

    func refresh() async {
        if rows.isEmpty { phase = .loading }
        do {
            let list = try await api.list()
            rows = list.artifacts
            filesURL = list.filesURL
            colors = list.colors ?? [:]
            phase = .loaded(.now)
            // An opened one with a new version (or one less): read again
            for (id, a) in details {
                if let r = rows.first(where: { $0.id == id }), r.version != a.version || (r.openComments ?? 0) != a.openComments {
                    await open(id)
                }
            }
            if let a = try? await api.askStatus() { ask = a }
        } catch is CancellationError {
        } catch {
            phase = .failed(Library.say(error))
        }
    }

    func open(_ id: String) async {
        do {
            details[id] = try await api.artifact(id)
            detailErrors[id] = nil
        } catch is CancellationError {
        } catch let e as APIError where e.status == 404 {
            details[id] = nil
            detailErrors[id] = String(localized: "見つかりません")
        } catch {
            if details[id] == nil { detailErrors[id] = Library.say(error) }
        }
    }

    /// The files' text: asked of the server for two characters or more (not for "#tag" or "@device")
    func search(_ f: Filter) async {
        guard f.searchesFiles else { hits = [:]; hitsFor = ""; return }
        let q = f.scoped.text
        do {
            let r = try await api.search(q)
            hits = r.hits
            hitsFor = q
        } catch {}
    }

    // MARK: changing (each answers with the artifact as it is now)

    func addComment(_ id: String, version: Int, at: Double?, text: String) async throws {
        put(try await api.addComment(id, version: version, at: at, text: text))
    }

    func setDone(_ id: String, comment: String, done: Bool) async throws {
        put(try await api.setDone(id, comment: comment, done: done))
    }

    func deleteComment(_ id: String, comment: String) async throws {
        put(try await api.deleteComment(id, comment: comment))
    }

    /// Sends the files; the artifact made (or given a version), read into the list
    func upload(_ files: [UploadFile], as target: UploadTarget, progress: @escaping @Sendable (Double) -> Void) async throws -> Artifact {
        let a = try await api.upload(files, as: target, progress: progress)
        details[a.id] = a
        await refresh()
        return a
    }

    func edit(_ id: String, title: String?, description: String?, tags: [String]?, project: String?) async throws {
        put(try await api.edit(id, title: title, description: description, tags: tags, project: project))
        await refresh()
    }

    func deleteVersion(_ id: String, _ v: Int) async throws {
        put(try await api.deleteVersion(id, v))
        await refresh()
    }

    func delete(_ id: String, latest: Int) async throws {
        try await api.delete(id, latest: latest)
        details[id] = nil
        rows.removeAll { $0.id == id }
        await refresh()
    }

    private func put(_ a: Artifact) {
        details[a.id] = a
        if let i = rows.firstIndex(where: { $0.id == a.id }) { rows[i].openComments = a.openComments }
    }

    /// What to tell the person: the server's words, or that the tailnet isn't reached
    static func say(_ error: any Error) -> String {
        if let e = error as? APIError { return e.message.isEmpty ? "HTTP \(e.status)" : e.message }
        if error is URLError { return String(localized: "つながりません。Tailscale がオンか確かめてください。") }
        return error.localizedDescription
    }
}
