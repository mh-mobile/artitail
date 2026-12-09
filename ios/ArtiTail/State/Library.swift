import Foundation
import Observation

/// Everything the screens read about one server: the list, the artifacts opened, the owner's colors.
@MainActor @Observable final class Library {
    enum Phase: Equatable { case idle, loading, loaded(Date), failed(String) }

    private(set) var phase: Phase = .idle
    /// The page read so far of the list for shown, newest first
    private(set) var rows: [Row] = []
    /// What the list is narrowed to (the server narrows it): set by the list, read again by refresh
    private(set) var filter = Filter()
    /// The filter rows answer (until a new filter's first page comes, the last one's rows stay)
    private(set) var shown: Filter?
    /// The cursor for the next page; nil: all read
    private(set) var next: String?
    /// What the pickers offer, of the status shown
    private(set) var facets = Facets()
    /// The words a text search found in the files of rows read
    private(set) var hits: [String: Hit] = [:]
    private(set) var filesURL: URL?
    private(set) var colors: [String: String] = [:]
    private(set) var ask: AskStatus?
    var isOwner: Bool { ask?.owner == true }
    /// The artifacts opened, with their versions and comments (the list's rows have neither)
    private(set) var details: [String: Artifact] = [:]
    /// What's related to the artifacts opened, both ways
    private(set) var related: [String: [Related]] = [:]
    /// How the last 直してもらう of an opened artifact went (the owner's only)
    private(set) var revisions: [String: Revise] = [:]
    /// Opened artifacts whose 直してもらう may be asked: Ask AI on, an HTML, Markdown or SVG page
    private(set) var revisable: Set<String> = []
    /// Reads of an artifact under way: one answered after a later one (or after a tap's answer) is older, and dropped
    @ObservationIgnored private var reads: [String: Int] = [:]
    /// Ones that couldn't be read, and why (deleted elsewhere: not found)
    private(set) var detailErrors: [String: String] = [:]

    @ObservationIgnored let api: API
    /// The newest read of the list: an older one's answer (another filter, or overtaken) is dropped
    @ObservationIgnored private var seq = 0
    /// The artifacts opened whose latest version the owner hasn't seen (the server says it to the owner only)
    private(set) var unread: Set<String> = []
    /// The version seen here, by artifact: read in a list read before the server heard of it
    @ObservationIgnored private var seenHere: [String: Int] = [:]
    @ObservationIgnored private var reading = false

    init(api: API) { self.api = api }

    /// Each project once, whatever its case (of the status shown)
    var projects: [String] { facets.projects.map(\.name) }

    func color(_ kind: Kind) -> String { colors[kind.rawValue] ?? kind.defaultColor }

    // MARK: reading

    /// The list for f, from its first page
    func load(_ f: Filter) async {
        filter = f
        await read()
    }

    /// This phone told of what's published, the owner's only: Apple's token for it, and the app's team (the key
    /// the Mac signs with is of it)
    func registerPush(_ token: Data) async {
        guard isOwner, let team = pushTeam(Bundle.main.object(forInfoDictionaryKey: "ArtiTailKeychainGroup") as? String) else { return }
        #if DEBUG
        let env = "sandbox" // a build from Xcode: Apple's sandbox
        #else
        let env = "production"
        #endif
        _ = try? await api.registerPush(token: token.map { String(format: "%02x", $0) }.joined(), team: team, env: env)
    }

    /// The list again, as far as it was read; an opened artifact with a new version, read again
    func refresh() async {
        await read()
        for (id, a) in details {
            if revisions[id]?.isRunning == true || rows.first(where: { $0.id == id }).map({ $0.version != a.version || ($0.openComments ?? 0) != a.openComments }) == true {
                await open(id)
            }
        }
        if let a = try? await api.askStatus(), a != ask {
            let was = ask?.usable
            ask = a
            if was != nil, was != a.usable { for id in details.keys { await open(id) } } // whether 直してもらう may be asked
        }
    }

    private func read() async {
        seq += 1
        let s = seq, f = filter
        if rows.isEmpty { phase = .loading }
        do {
            // ponytail: read again as far as it was read, 200 at most (as the page): past that, the rest comes again
            // as the end comes in sight
            let p = try await api.list(f, limit: f == shown ? min(200, max(50, rows.count)) : 50)
            filesURL = p.filesURL
            colors = p.colors ?? [:]
            guard s == seq else { return }
            rows = p.artifacts.map(readHere)
            next = p.next?.isEmpty == false ? p.next : nil // the last page: "" (or none)
            facets = p.facets ?? Facets()
            hits = p.hits ?? [:]
            shown = f
            phase = .loaded(.now)
        } catch {
            // Cancelled (the list asked anew, or gone): URLSession says so with its own error
            if s == seq, !Task.isCancelled, (error as? URLError)?.code != .cancelled, !(error is CancellationError) {
                phase = .failed(Library.say(error))
            }
        }
    }

    /// The page after the last read (the list's end in sight); failed, it's tried again when the end comes back
    func loadMore() async {
        guard let after = next, !reading, shown == filter else { return }
        reading = true
        defer { reading = false }
        let s = seq
        guard let p = try? await api.list(filter, after: after, limit: 50), s == seq else { return }
        let have = Set(rows.map(\.id))
        rows += p.artifacts.filter { !have.contains($0.id) }.map(readHere)
        next = p.next?.isEmpty == false ? p.next : nil // the last page: "" (or none)
        hits.merge(p.hits ?? [:]) { $1 }
    }

    func open(_ id: String) async {
        reads[id, default: 0] += 1
        let n = reads[id]
        do {
            let r = try await api.artifact(id)
            guard reads[id] == n else { return }
            details[id] = r.artifact
            related[id] = r.related ?? []
            revisions[id] = r.revise
            if r.revisable == true { revisable.insert(id) } else { revisable.remove(id) }
            if r.unread == true, (seenHere[id] ?? 0) < r.artifact.version { unread.insert(id) } else { unread.remove(id) }
            detailErrors[id] = nil
        } catch is CancellationError {
        } catch let e as APIError where e.status == 404 {
            details[id] = nil
            revisions[id] = nil
            detailErrors[id] = String(localized: "見つかりません")
        } catch {
            if details[id] == nil { detailErrors[id] = Library.say(error) }
        }
    }

    /// 直してもらう: claude on the Mac revises `id` from its open comments; read again every few seconds until it ends
    func revise(_ id: String) async throws {
        do {
            let r = try await api.revise(id)
            reads[id, default: 0] += 1 // a read sent before the tap says it isn't running
            revisions[id] = r
        } catch {
            await open(id) // refused: maybe running from another device, which then shows
            throw error
        }
        var tries = 0 // ponytail: polls; the server's 5 minutes are 100 of them
        while revisions[id]?.isRunning == true, tries < 120 {
            tries += 1
            try await Task.sleep(for: .seconds(3))
            await open(id)
        }
        await refresh() // its row: the new version and the comments left
    }

    /// The owner saw version `version` of `id`, the latest: read here at once, and on the server for the other devices
    func seen(_ id: String, version: Int) async {
        guard unread.contains(id), details[id]?.version == version, (seenHere[id] ?? 0) < version else { return }
        seenHere[id] = version
        do { try await api.seen(id, version: version) } catch { seenHere[id] = nil; return } // tried again when shown again
        unread.remove(id)
        if let i = rows.firstIndex(where: { $0.id == id }) { rows[i] = readHere(rows[i]) }
    }

    private func readHere(_ r: Row) -> Row {
        guard r.unread == true, let v = seenHere[r.id], v >= r.version else { return r }
        var r = r
        r.unread = nil
        return r
    }

    // MARK: changing (each answers with the artifact as it is now)

    func addComment(_ id: String, version: Int, at: Double?, text: String) async throws {
        put(try await api.addComment(id, version: version, at: at, text: text))
    }

    func setDone(_ id: String, comment: String, done: Bool) async throws {
        put(try await api.setDone(id, comment: comment, done: done))
    }

    /// Done: off the list shown at once (a search keeps it, marked), until a new version; or back again
    func markDone(_ id: String, latest: Int, done: Bool) async throws {
        put(try await api.markDone(id, latest: latest, done: done))
        await refresh()
    }

    func deleteComment(_ id: String, comment: String) async throws {
        put(try await api.deleteComment(id, comment: comment))
    }

    /// Sends the files; the artifact made (or given a version), read into the list
    func upload(_ files: [UploadFile], as target: UploadTarget, progress: @escaping @Sendable (Double) -> Void) async throws -> Artifact {
        let a = try await api.upload(files, as: target, progress: progress)
        details[a.id] = a
        await open(a.id) // whether 直してもらう may be asked of the new entry, and how it went no longer applies
        await refresh()
        return a
    }

    func edit(_ id: String, title: String?, description: String?, tags: [String]?, project: String?) async throws {
        put(try await api.edit(id, title: title, description: description, tags: tags, project: project))
        await refresh()
    }

    func deleteVersion(_ id: String, _ v: Int) async throws {
        put(try await api.deleteVersion(id, v))
        await open(id) // how 直してもらう went is about a version: maybe this one
        await refresh()
    }

    func delete(_ id: String, latest: Int) async throws {
        try await api.delete(id, latest: latest)
        details[id] = nil
        revisions[id] = nil
        rows.removeAll { $0.id == id }
        await refresh()
    }

    private func put(_ a: Artifact) {
        details[a.id] = a
        guard let i = rows.firstIndex(where: { $0.id == a.id }) else { return }
        rows[i].openComments = a.openComments
        rows[i].done = a.done
        if (a.done ?? false) != filter.done, filter.query.trimmingCharacters(in: .whitespaces).isEmpty { rows.remove(at: i) }
    }

    /// What to tell the person: the server's words, or that the tailnet isn't reached
    static func say(_ error: any Error) -> String { ArtiTail.say(error) }
}
