import Foundation
import Observation
import UIKit
import UserNotifications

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
    /// The server has a place for what is kept (0.108 on)
    var keeps: Bool { facets.kept != nil }
    /// The words a text search found in the files of rows read
    private(set) var hits: [String: Hit] = [:]
    private(set) var partial = false // the search didn't read all the files
    private(set) var filesURL: URL?
    /// The server's release, as the list says it (v0.107.0, dev)
    @ObservationIgnored private var release: String?
    private(set) var colors: [String: String] = [:]
    private(set) var ask: AskStatus?
    var isOwner: Bool { ask?.owner == true }
    /// The artifacts opened, with their versions and comments (the list's rows have neither)
    private(set) var details: [String: Artifact] = [:]
    /// What's related to the artifacts opened, both ways
    private(set) var related: [String: [Related]] = [:]
    /// Ones that couldn't be read, and why (deleted elsewhere: not found)
    private(set) var detailErrors: [String: String] = [:]
    /// Those of them not there (deleted): not asked for again by itself
    private(set) var gone: Set<String> = []
    /// Boards being edited, by artifact, until saved or thrown away: another artifact opened and this one again,
    /// or the app closed and opened again, the draft is there
    private(set) var drafts: [String: BoardDraft] = [:]
    private var draftRevisions: [String: Int] = [:]
    /// The drafts sent whose answer wasn't heard (the line cut, the app closed): sent again as they were, with their
    /// key, before anything else is, so the version one made isn't taken for another's
    @ObservationIgnored private(set) var unheard: [String: SentBoard] = [:]
    /// The in-memory edits/removals (or what was sent and not heard) have not reached the phone. Cleared only by a
    /// successful write or removal.
    var draftsSaveFailed: Bool { draftsUnsaved || unheardUnsaved }
    private var draftsUnsaved = false
    private var unheardUnsaved = false
    /// What is written and not sent hasn't either
    private(set) var unsentSaveFailed = false
    /// Where this server's drafts are kept on the phone (nil: not kept), and what is written and not sent
    @ObservationIgnored private let draftsFile: URL?
    @ObservationIgnored private let unsentFile: URL?
    @ObservationIgnored private let addFile: URL?
    @ObservationIgnored private let sentFile: URL?

    @ObservationIgnored let api: API
    /// The newest read of the list: an older one's answer (another filter, or overtaken) is dropped
    @ObservationIgnored private var seq = 0
    /// The newest read or change of each artifact: an open whose answer comes after a newer one's is dropped
    @ObservationIgnored private var turn: [String: Int] = [:]
    /// Changes sent and not answered, by artifact; those that overlapped another (their answers may come in another order)
    @ObservationIgnored private var changing: [String: Int] = [:]
    @ObservationIgnored private var overlapped: Set<String> = []
    /// The artifacts opened whose latest version the owner hasn't seen (the server says it to the owner only)
    private(set) var unread: Set<String> = []
    /// The version seen here, by artifact: read in a list read before the server heard of it
    @ObservationIgnored private var seenHere: [String: Int] = [:]
    @ObservationIgnored private var reading = false

    /// Videos kept on this phone to watch away from the Mac
    let saved: Saved
    /// What is typed in the add sheets (AddFlow), till it is added or thrown away: here, as an image pasted over the
    /// paste sheet's text and added as a new artifact opens that one's page, and the page it was typed on goes; and on the
    /// phone, as what isn't sent is
    private(set) var add = AddDraft()
    var pasted: String { get { add.pasted } set { write { $0.pasted = newValue } } }
    /// That page's paste sheet opens again on the one opened (takePasteAgain)
    var pasteAgain = false

    /// The whiteboards with a draft in the web view's storage, as its page says (WhiteboardView): shown on, as a board's
    /// is, under a page an agent put over it. Kept beside the drafts, as the page isn't there to ask
    private(set) var inkDrafts: [String: InkDraft] = [:]
    @ObservationIgnored private var inkTold: [String: Int] = [:]
    @ObservationIgnored private let inkFile: URL?

    /// The page's word that whiteboard id has a draft, or none any more: saved just now, maybe, so its versions are
    /// read before it is let go of (the version saved is shown next, not the page it was under)
    func ink(_ id: String, draft: InkDraft?) async {
        inkTold[id, default: 0] += 1
        let told = inkTold[id]
        if draft == nil {
            guard inkDrafts[id] != nil else { return }
            try? await read(id) // not open: the page's "saved" just after it reads too, and an answer overtaken is dropped
            guard told == inkTold[id] else { return } // drawn on again meanwhile
        }
        guard inkDrafts[id] != draft else { return }
        inkDrafts[id] = draft
        guard !closed, let inkFile else { return }
        // Not written: the draft is on this phone still, only not shown by itself after the app is opened again
        if let d = try? JSONEncoder().encode(inkDrafts) { try? writeDrafts(d, to: inkFile) }
    }

    init(api: API, drafts file: URL? = nil, saved dir: URL? = nil) {
        self.api = api
        inkFile = file?.appendingPathExtension("ink")
        inkDrafts = inkFile.flatMap { try? Data(contentsOf: $0) }.flatMap { try? JSONDecoder().decode([String: InkDraft].self, from: $0) } ?? [:]
        saved = Saved(dir: dir)
        let typed = file?.appendingPathExtension("unsent")
        let boards = file.flatMap { f in Self.kept(f) { try JSONDecoder().decode([String: Readable<BoardDraft>].self, from: $0) } }
        let texts = typed.flatMap { f in Self.kept(f) { try PropertyListDecoder().decode([String: Readable<Unsent>].self, from: $0) } }
        draftsFile = boards?.good == nil ? nil : file
        unsentFile = texts?.good == nil ? nil : typed
        let adding = file?.appendingPathExtension("add")
        let words = adding.flatMap { f in Self.kept(f) { try JSONDecoder().decode([String: Readable<AddDraft>].self, from: $0) } }
        addFile = words?.good == nil ? nil : adding
        add = words?.good["add"] ?? AddDraft()
        drafts = boards?.good ?? [:]
        unsent = texts?.good ?? [:]
        // Not read while the drafts can't be: settled, the draft on the phone would keep its old base
        let to = draftsFile?.appendingPathExtension("sent")
        let sent = to.flatMap { f in Self.kept(f) { try JSONDecoder().decode([String: Readable<SentBoard>].self, from: $0) } }
        sentFile = sent?.good == nil ? nil : to
        unheard = sent?.good ?? [:]
        unheardUnsaved = to != nil && sentFile == nil
        unsentSaveFailed = typed != nil && (unsentFile == nil || addFile == nil)
        draftsUnsaved = file != nil && draftsFile == nil // said: what is drawn now won't be kept
        // Asked, and the app closed before a word of the answer: to ask again
        for (id, u) in unsent { if let q = u.asked { unsent[id]?.asked = nil; if u.question.isEmpty { unsent[id]?.question = q } } }
        if boards?.aside == true { keepDrafts() }
        if texts?.aside == true { keepUnsent() }
        if sent?.aside == true { keepUnheard() }
    }

    /// What is kept in file. What can't be read of it (an older app's, a damaged file) is put aside as it was, not
    /// written over by the next write. nil: the file couldn't be read, or put aside, now: it is let be
    private static func kept<T>(_ file: URL, _ decode: (Data) throws -> [String: Readable<T>]) -> (good: [String: T], aside: Bool)? {
        guard FileManager.default.fileExists(atPath: file.path(percentEncoded: false)) else { return ([:], false) }
        guard let d = try? Data(contentsOf: file) else { return nil }
        let all = try? decode(d), good = all?.compactMapValues(\.read) ?? [:]
        if let all, good.count == all.count { return (good, false) }
        do { try FileManager.default.moveItem(at: file, to: file.appendingPathExtension("unread-\(Int(Date.now.timeIntervalSince1970))")) } catch { return nil }
        return (good, true)
    }

    /// Whether to open the paste sheet again, once
    func takePasteAgain() -> Bool {
        defer { pasteAgain = false }
        return pasteAgain && !pasted.isEmpty
    }

    /// What the add and edit sheets offer, of every place: each project once, whatever its case; the tags, most used
    /// first, less an artifact's own that no other has (its case can be changed)
    var projects: [String] { (facets.allProjects ?? facets.projects).map(\.name) }
    func tags(own: [String] = []) -> [String] {
        guard let every = facets.allTags else { return facets.tags.map(\.name) }
        return every.filter { $0.n != 1 || !own.contains($0.name) }.map(\.name)
    }

    func color(_ kind: Kind) -> String { colors[kind.rawValue] ?? kind.defaultColor }

    // MARK: reading

    /// The list for f, from its first page
    func load(_ f: Filter) async {
        filter = f
        await read()
    }

    /// This phone told of what's published, the owner's only: Apple's token for it, the app's team (the key the Mac
    /// signs with is of it) and its bundle id (each one who builds the app has their own)
    func registerPush(_ token: Data) async {
        pushToken = token
        guard isOwner, let team = pushTeam(Bundle.main.object(forInfoDictionaryKey: "ArtiTailKeychainGroup") as? String),
              let topic = Bundle.main.bundleIdentifier else { return }
        #if DEBUG
        let env = "sandbox" // a build from Xcode: Apple's sandbox
        #else
        let env = "production"
        #endif
        pushOn = (try? await api.registerPush(token: token.map { String(format: "%02x", $0) }.joined(), team: team, env: env, topic: topic)) // failed: nil, asked again by refresh
    }
    /// Whether the Mac tells this phone of what's published; false: it has no key for it; nil: not said yet
    private(set) var pushOn: Bool?
    @ObservationIgnored private var pushToken: Data?

    /// How many times the list was read again: an artifact on the screen reads itself again then, if the list
    /// (narrowed, done, further down) doesn't have it to say there's a new version
    private(set) var refreshes = 0
    func reopen(_ id: String) async {
        if case .loaded = phase, details[id] != nil, !rows.contains(where: { $0.id == id }) { await open(id, keep: true) }
    }

    /// While the app is in use: the list, and an artifact open, read again as soon as a version is published (on this
    /// phone, the Mac or by an agent), as the server says (api.events)
    func listen() async {
        while !Task.isCancelled {
            var heard = false
            do {
                for try await l in try await api.events() where l.hasPrefix("data:") {
                    heard = true
                    await refresh()
                }
            } catch {}
            try? await Task.sleep(for: .seconds(heard ? 1 : 30)) // ended: another; refused or offline: later
        }
    }

    /// The list again, as far as it was read; an opened artifact with a new version, read again
    func refresh() async {
        await read()
        for (id, a) in details {
            if let r = rows.first(where: { $0.id == id }), r.version != a.version || (r.openComments ?? 0) != a.openComments || r.shelf != a.shelf {
                await open(id)
            }
        }
        refreshes += 1
        if pushOn == nil, let t = pushToken { await registerPush(t) } // not reached the last time
        if let a = try? await api.askStatus() { ask = a }
        tidying?.cancel()
        tidying = Task { await tidy() } // not waited for: a request for each notification, and a write waits for this
    }
    @ObservationIgnored private(set) var tidying: Task<Void, Never>?

    /// The notifications of what was read elsewhere, too (the owner known). One the list hasn't (kept, done, further
    /// down) is asked for by itself: a small request for each there still is
    private func tidy() async {
        guard isOwner else { return }
        var seen = Dictionary(rows.filter { $0.unread != true }.map { ($0.id, $0.version) }) { max($0, $1) }
        for id in await delivered().subtracting(rows.map(\.id)) where Row.isID(id) {
            do {
                let r = try await api.artifact(id)
                if r.unread != true { seen[id] = r.artifact.version }
            } catch let e as APIError where e.status == 404 { seen[id] = .max // deleted
            } catch { break } // no answer: not each one's wait in turn
        }
        await unnotify(seen)
    }
    /// The artifacts the notifications there are tell of (a test's: what it is given)
    @ObservationIgnored var delivered: @MainActor () async -> Set<String> = {
        Set(await UNUserNotificationCenter.current().deliveredNotifications().compactMap { $0.request.content.userInfo["id"] as? String })
    }

    private func read() async {
        seq += 1
        let s = seq, f = filter
        if rows.isEmpty { phase = .loading }
        do {
            // ponytail: read again as far as it was read, 200 at most (as the page): past that, the rest comes again
            // as the end comes in sight
            let p = try await api.list(f, limit: f == shown ? min(200, max(50, rows.count)) : 50)
            guard s == seq else { return } // an older answer, come last: none of it
            filesURL = p.filesURL
            release = p.version
            colors = p.colors ?? [:]
            rows = p.artifacts.map(readHere)
            next = p.next?.isEmpty == false ? p.next : nil // the last page: "" (or none)
            facets = p.facets ?? Facets()
            hits = p.hits ?? [:]
            partial = p.partial == true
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
        partial = partial || p.partial == true
    }

    /// The artifact read and put, if this read is still the newest
    /// keep: one on the screen stays there though it is deleted (what is drawn or written on it can still be taken)
    @discardableResult func open(_ id: String, keep: Bool = false) async -> Artifact? {
        turn[id, default: 0] += 1
        let t = turn[id]
        do {
            let r = try await api.artifact(id)
            guard turn[id] == t else { return nil }
            took(id, r)
            return r.artifact
        } catch is CancellationError {
        } catch let e as URLError where e.code == .cancelled { // gone back before it came: no failure
        } catch let e as APIError where e.status == 404 {
            guard turn[id] == t, !keep else { return nil }
            details[id] = nil
            gone.insert(id)
            detailErrors[id] = String(localized: "見つかりません")
            await letGo(id)
        } catch {
            if turn[id] == t, details[id] == nil { detailErrors[id] = Library.say(error) }
        }
        return nil
    }

    /// The artifact as it is now, whatever other reads are under way (open is overtaken by a later one, and says nothing)
    func read(_ id: String) async throws {
        let r = try await api.artifact(id)
        turn[id, default: 0] += 1
        took(id, r)
    }

    private func took(_ id: String, _ r: ArtifactResponse) {
        details[id] = r.artifact
        related[id] = r.related ?? []
        forget(seen: id, r.artifact.version, unread: r.unread == true)
        if r.unread == true, (seenHere[id] ?? 0) < r.artifact.version { unread.insert(id) } else { unread.remove(id) }
        detailErrors[id] = nil
        gone.remove(id)
    }

    /// The owner saw version `version` of `id`, the latest: read here at once, and on the server for the other devices
    /// true: said to the server now
    @discardableResult func seen(_ id: String, version: Int) async -> Bool {
        guard unread.contains(id), details[id]?.version == version, (seenHere[id] ?? 0) < version else { return false }
        seenHere[id] = version
        do { try await api.seen(id, version: version) } catch { seenHere[id] = nil; return false } // tried again when shown again
        unread.remove(id)
        if let i = rows.firstIndex(where: { $0.id == id }) { rows[i] = readHere(rows[i]) }
        await unnotify([id: version])
        if details[id]?.kept == true { Task { await read() } } // how many of them are unread (apart: the view cancels this one's task)
        return true
    }

    /// The server says the version seen here is read: unread again after that, the owner said so on another device
    private func forget(seen id: String, _ version: Int, unread: Bool) {
        if !unread, let v = seenHere[id], version >= v { seenHere[id] = nil }
    }

    /// A row read or unread, as the owner asks from the list. Unread, the artifact shown beside it stays so (it's
    /// read again when opened again)
    func setRead(_ row: Row, read: Bool) async throws {
        try await api.seen(row.id, version: row.version, unread: !read)
        if read { seenHere[row.id] = row.version; unread.remove(row.id) } else { seenHere[row.id] = nil }
        if let i = rows.firstIndex(where: { $0.id == row.id }) { rows[i].unread = read ? nil : true }
        if read { await unnotify([row.id: row.version]) }
        if row.kept == true { await self.read() } // how many of them are unread
    }

    /// The notifications of what is read, done or deleted now (by artifact, the version up to which), off the
    /// Notification Center. The owner's: no one else is told
    private func unnotify(_ seen: [String: Int]) async {
        guard isOwner, !seen.isEmpty else { return }
        await takeOff(seen)
    }
    /// What takes them off (a test's: what it is given)
    @ObservationIgnored var takeOff: @MainActor ([String: Int]) async -> Void = { seen in
        let c = UNUserNotificationCenter.current()
        let ids = await c.deliveredNotifications().filter { Library.told($0.request.content.userInfo, of: seen) }.map(\.request.identifier)
        if !ids.isEmpty { c.removeDeliveredNotifications(withIdentifiers: ids) }
    }

    /// Whether a notification (the Mac's: the artifact's id and the version) told of one of seen
    nonisolated static func told(_ info: [AnyHashable: Any], of seen: [String: Int]) -> Bool {
        guard let id = info["id"] as? String, let up = seen[id] else { return false }
        return info["v"] as? Int ?? 0 <= up
    }

    private func readHere(_ r: Row) -> Row {
        forget(seen: r.id, r.version, unread: r.unread == true)
        guard r.unread == true, let v = seenHere[r.id], v >= r.version else { return r }
        var r = r
        r.unread = nil
        return r
    }

    // MARK: changing (each answers with the artifact as it is now)

    func addComment(_ id: String, cid: String? = nil, version: Int, at: Double?, on spot: CommentSpot? = nil, text: String, images: [Data] = []) async throws {
        try await change(id) { try await api.addComment(id, cid: cid, version: version, at: at, on: spot, text: text, images: images) }
    }

    func setDone(_ id: String, comment: String, done: Bool) async throws {
        try await change(id) { try await api.setDone(id, comment: comment, done: done) }
    }

    /// Done: off the list shown at once (a search keeps it, marked), until a new version; or back again.
    /// refresh false: the list read again later, by the caller (the cards, when closed)
    func markDone(_ id: String, latest: Seen, done: Bool, refresh: Bool = true) async throws {
        try await change(id) { try await api.markDone(id, latest: latest.version, done: done) }
        if done { await unnotify([id: latest.version]) }
        if refresh { await self.refresh() }
    }

    /// Kept to come back to, or back in the inbox: off the list shown at once, as done
    func keep(_ id: String, _ kept: Bool, refresh: Bool = true) async throws {
        try await change(id) { try await api.keep(id, kept) }
        if refresh { await self.refresh() }
    }

    /// From one of the three places to another. latest: what 完了 is up to
    func move(_ id: String, from: Shelf, to: Shelf, latest: Seen, refresh: Bool = true) async throws {
        if to == .kept || to == .inbox && from == .kept {
            try await keep(id, to == .kept, refresh: refresh)
        } else {
            try await markDone(id, latest: latest, done: to == .done, refresh: refresh)
        }
    }

    /// The open comments to the agent waiting for them; whether one is
    func sendToAgent(_ id: String) async throws -> Bool { try await api.sendToAgent(id) }
    func agentWaiting() async throws -> AgentsWaiting { try await api.agentWaiting() }
    func stopAgents() async throws { try await api.stopAgents() }

    func deleteComment(_ id: String, comment: String) async throws {
        try await change(id) { try await left(id) { try await api.deleteComment(id, comment: comment) } }
    }

    /// Sends the files; the artifact made (or given a version), read into the list. key: as API.upload's
    func upload(_ files: [UploadFile], as target: UploadTarget, key: String, progress: @escaping @Sendable (Double) -> Void) async throws -> Artifact {
        let a = try await api.upload(files, as: target, key: key, progress: progress).artifact
        turn[a.id, default: 0] += 1
        details[a.id] = a
        await refresh()
        return a
    }

    /// A board of a version as it is stored
    func board(_ id: String, _ ver: VersionInfo) async throws -> Board {
        guard let files = filesURL else { throw CancellationError() }
        return try Board(Data(try await api.text(fileURL(files, id, ver.version, ver.entry)).utf8))
    }

    // MARK: written and not sent

    /// What is written on each artifact and not sent (a comment, a question): a sheet closed, another artifact opened
    /// or the app closed, it's there
    private(set) var unsent: [String: Unsent] = [:]
    /// The artifacts whose comment is on its way
    private(set) var sending: Set<String> = []
    /// Pictures on their way to each artifact's comment (from iCloud, a while): it isn't sent without them
    var adding: [String: Int] = [:]
    /// Why a comment wasn't sent, its sheet closed meanwhile: said by RootView
    var unsentWhy: String?
    @ObservationIgnored private var unsentWrite: Task<Void, Never>?

    /// Changed as it is typed; on the phone a second after the last change, and as the app goes to the background
    func write(_ id: String, _ f: (inout Unsent) -> Void) {
        var u = unsent[id] ?? Unsent()
        f(&u)
        if u.text.isEmpty && u.pics.isEmpty { u.on = nil; u.cid = nil; u.tried = nil } // no comment: about nothing
        unsent[id] = u.isEmpty ? nil : u
        keepSoon()
    }

    /// What is typed in the add sheets, the same
    func write(_ f: (inout AddDraft) -> Void) {
        var d = add
        f(&d)
        if d.pasted.isEmpty { d.kind = nil }
        guard d != add else { return }
        add = d
        keepSoon()
    }

    private func keepSoon() {
        unsentWrite?.cancel()
        unsentWrite = Task {
            try? await Task.sleep(for: .seconds(1))
            if !Task.isCancelled { keepUnsent() }
        }
    }

    func keepUnsent() {
        unsentWrite?.cancel()
        unsentWrite = nil
        guard !closed, unsentFile != nil || addFile != nil else { return }
        // ponytail: one file, written whole (4 pictures: up to 4 MB); a file per artifact if many are left unsent
        var failed = unsentFile == nil || addFile == nil // (one not read as the app opened: let be)
        if let file = unsentFile {
            do {
                if unsent.isEmpty { try remove(file) } else {
                    let e = PropertyListEncoder()
                    e.outputFormat = .binary
                    try writeDrafts(try e.encode(unsent), to: file)
                }
            } catch { failed = true }
        }
        if let file = addFile {
            do { if add == AddDraft() { try remove(file) } else { try writeDrafts(try JSONEncoder().encode(["add": add]), to: file) } } catch { failed = true }
        }
        unsentSaveFailed = failed // said (DraftWarning); written again with the next change
    }

    private func remove(_ file: URL) throws {
        do { try FileManager.default.removeItem(at: file) }
        catch let error as CocoaError where error.code == .fileNoSuchFile { /* already removed */ }
    }

    /// The comment written on id, sent: what was sent is taken off it, what was written meanwhile stays. Here, not in
    /// its sheet: closed meanwhile, the answer is still heard
    func sendComment(_ id: String, about: CommentAbout) async throws {
        guard let u = unsent[id], !sending.contains(id) else { return }
        sending.insert(id)
        // The app left right after 送る: a while more from iOS, to hear the answer
        var more = UIBackgroundTaskIdentifier.invalid
        more = UIApplication.shared.beginBackgroundTask { UIApplication.shared.endBackgroundTask(more); more = .invalid }
        defer {
            sending.remove(id)
            if more != .invalid { UIApplication.shared.endBackgroundTask(more) }
        }
        let text = u.text.trimmingCharacters(in: .whitespacesAndNewlines), sent = Set(u.pics.map(\.id)), ids = await current(unknown: u.cid != nil)
        // ponytail: sent with no id (tried: by v0.106, or to a server before v0.107) and its answer lost: looked for
        // among the comments that came since (the same words and pictures), as v0.106 did; there, it isn't sent again.
        // Delete a release on, with v0.106's, unless servers before v0.107 are still met. One kept with its id was
        // sent to a server that takes them: so taken while the list can't be read
        var there = false
        if let before = u.tried {
            let a = try await api.artifact(id).artifact
            there = (a.comments ?? []).contains { !before.contains($0.id) && $0.text == text && ($0.images ?? 0) == u.pics.count }
            if there { put(a) }
        }
        // Its own id, kept with it (and what it is about) till it is answered: sent again, its answer lost, it is added
        // once. One the server has with other words (changed since): this one is another, sent with a new id
        var cid = u.cid ?? Self.commentID()
        let tried = u.tried ?? (details[id]?.comments ?? []).map(\.id)
        for again in [false, true] where !there {
            write(id) { $0.cid = ids ? cid : nil; $0.tried = ids ? nil : tried; $0.on = about }
            keepUnsent() // before it goes: iOS may close the app meanwhile
            do {
                try await addComment(id, cid: ids ? cid : nil, version: about.version, at: about.at, on: about.spot, text: text, images: u.pics.map(\.jpeg))
                break
            } catch let e as APIError where e.status == 409 && ids && !again {
                cid = Self.commentID()
            } catch let e as APIError where e.status < 500 && e.status != 408 { // refused: it isn't there, so nothing to send again
                write(id) { $0.cid = nil; $0.tried = nil }
                keepUnsent()
                if e.status == 404 { Task { await open(id) } } // its version deleted: 送る again is about the one shown then
                throw e
            }
        }
        write(id) {
            $0.cid = nil
            $0.tried = nil
            if $0.text.trimmingCharacters(in: .whitespacesAndNewlines) == text { $0.text = "" }
            $0.pics.removeAll { sent.contains($0.id) }
        }
        keepUnsent() // at once: not there to be sent again
    }

    static func commentID() -> String { String(format: "%08x", UInt32.random(in: .min ... .max)) }

    /// The server takes a comment's own id and a board's over (v0.107 on, and a dev build), and since's what it takes; an older one refuses them.
    /// The list read first if it wasn't (the app just opened); unknown (not read): as an older one, or as said
    private func current(_ since: String = "0.107.0", unknown: Bool = false) async -> Bool {
        if filesURL == nil { await refresh() }
        return release.map { String($0.trimmingPrefix("v")).compare(since, options: .numeric) != .orderedAscending } ?? unknown
    }

    /// The draft as it is now (a move: many times a second). Written to the phone a second after the last change
    /// (an app ended without going to the background, a crash or an update, keeps it), and as the app goes to the
    /// background (keepDrafts); one saved or thrown away, at once, so it doesn't come back; one with a file more
    /// (handwriting: its editor lets its own copy go then), at once too
    func keep(_ id: String, draft: BoardDraft?) {
        let had = drafts[id]?.files ?? [:]
        draftRevisions[id, default: 0] += 1
        drafts[id] = draft
        draftsWrite?.cancel()
        if let draft, draft.files.contains(where: { had[$0.key] == nil }) { return keepDrafts() }
        if draft == nil {
            if unheard[id] != nil { hear(id, nil) }
            return keepDrafts()
        }
        draftsWrite = Task {
            try? await Task.sleep(for: .seconds(1))
            if !Task.isCancelled { keepDrafts() }
        }
    }
    /// The draft edited: none when its board is the one stored, or the one it was made from, again. Not under a page
    /// (home): it stays till saved or thrown away, else the page would take the board's place. Nor while one sent isn't
    /// answered: it may be saved, and then this takes it back
    func edited(_ id: String, _ d: BoardDraft, stored: Board?, underPage: Bool) {
        keep(id, draft: !underPage && unheard[id] == nil && (d.board == stored || d.board == d.was) ? nil : d)
    }
    @ObservationIgnored private var draftsWrite: Task<Void, Never>?
    @ObservationIgnored private var closed = false

    /// The server left (Server.forget): nothing written to the phone after it, by a write waiting or a save ending
    func close() {
        closed = true
        draftsWrite?.cancel()
        draftsWrite = nil
        unsentWrite?.cancel()
    }

    /// The drafts written to the phone, in the app's own files
    func keepDrafts() {
        draftsWrite?.cancel()
        draftsWrite = nil
        guard !closed, let draftsFile else { return }
        do {
            if drafts.isEmpty { try remove(draftsFile) } else {
                // Encode before touching the previous file: a failed encoding must never remove a good draft.
                try writeDrafts(try JSONEncoder().encode(drafts), to: draftsFile)
            }
            if unheardUnsaved { keepUnheard() }
            draftsUnsaved = false
        } catch {
            draftsUnsaved = true // edits stay in drafts, including changes made after this failure
        }
    }

    private func hear(_ id: String, _ s: SentBoard?) {
        unheard[id] = s
        keepUnheard()
    }

    private func keepUnheard() {
        guard !closed, let sentFile else { return }
        do {
            if unheard.isEmpty { try remove(sentFile) } else { try writeDrafts(try JSONEncoder().encode(unheard), to: sentFile) }
            unheardUnsaved = false
        } catch { unheardUnsaved = true }
    }

    private func writeDrafts(_ d: Data, to file: URL) throws {
        var dir = file.deletingLastPathComponent()
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        var off = URLResourceValues()
        off.isExcludedFromBackup = true
        try? dir.setResourceValues(off)
        try d.write(to: file, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
    }

    /// The draft saved (as reviewed, or on its base) and settled: the version it is, and the draft as sent. One sent
    /// before and not answered goes first, as it was: what was changed since goes on from the version it is
    func send(_ id: String, _ draft: BoardDraft, review: BoardConflictReview? = nil) async throws -> (version: Int, sent: BoardDraft) {
        var d = draft, review = review
        do {
            if let c = try await resend(id) {
                guard let now = drafts[id] else { return c }
                (d, review) = (now, nil)
            }
        } catch let e as APIError where e.status == 409 && review != nil {} // that one never came, another's did: saved over, as reviewed
        let v = try await review == nil ? save(id, d).version : saveReviewed(review!).version
        settle(id, d, saved: v) // edits made while it was sent go on the version saved
        return (v, d)
    }

    /// The draft sent before whose answer wasn't heard, sent again as it was: the version it is (the server makes it
    /// once), settled; nil: none waits. Refused (a version came after its base and it never did, 409; it was saved
    /// and that version deleted since, 410), it is let go and the draft stays
    func resend(_ id: String) async throws -> (version: Int, sent: BoardDraft)? {
        guard let s = unheard[id] else { return nil }
        guard let v = try await (s.key == nil ? legacy(id, s) : post(id, s).version) else { return nil }
        if unheard[id] == s { settle(id, s.draft, saved: v) } // else settled meanwhile (the board's view sent it too)
        return (v, s.draft)
    }

    /// ponytail: one sent by the app before keys (v0.106), its answer not heard: looked for among the versions after
    /// its base as that app did (the same board); not there, it never came. Delete a release on
    private func legacy(_ id: String, _ s: SentBoard) async throws -> Int? {
        if filesURL == nil { await refresh() } // the app just opened
        guard let files = filesURL else { throw URLError(.cannotConnectToHost) }
        let a = try await api.artifact(id).artifact
        for v in a.versions where v.version > s.over ?? s.draft.base && v.entry == s.draft.name {
            let data = try await api.data(fileURL(files, id, v.version, v.entry)) // not read: not known yet
            guard let b = try? Board(data), b == s.draft.board else { continue }
            put(await reopenDone(a, s))
            return v.version
        }
        if unheard[id] == s { hear(id, nil) }
        return nil
    }

    /// Saved over a version, by a server before v0.107 (or not the owner's): what the versions after the draft's
    /// addressed isn't in it, so their comments are open again. One not opened again stays as it was, and is still
    /// open in the app to undo
    private func reopenDone(_ a: Artifact, _ s: SentBoard) async -> Artifact {
        var a = a
        guard let over = s.over else { return a }
        for c in a.comments ?? [] where c.byHand != true && (c.doneIn ?? 0) > max(s.draft.base, s.draft.top ?? 0) && (c.doneIn ?? 0) <= over {
            if let b = try? await api.setDone(a.id, comment: c.id, done: false) { a = b }
        }
        return a
    }

    /// A draft as a new version, its other files kept and it their entry. Not if a version came after the one it
    /// was read from (409), unless saved over latest, the version the owner was told of (409 again if another came
    /// since): then the draft is the latest, that one stays among the versions, and the comments the versions
    /// after the draft's addressed are open again (what addressed them isn't in it). The draft stays till the
    /// caller settles it.
    @discardableResult func save(_ id: String, _ d: BoardDraft, over latest: Int? = nil) async throws -> (artifact: Artifact, version: Int) {
        var d = d
        if let r = d.restored, let a = details[id], let files = filesURL { // what the restored version showed that the latest hasn't
            let have = Set(a.at(nil)?.files ?? [])
            for f in Set(a.versions.flatMap(\.files)).subtracting(have) where d.board.shows(f) && d.files[f] == nil && f != d.name {
                if let v = a.version(with: f, restored: r) { d.files[f] = try await api.data(fileURL(files, id, v, f)) }
            }
        }
        let s = SentBoard(draft: d, over: latest, key: UUID().uuidString) // with what was read for it: sent again, the same
        keepDrafts() // the draft on the phone as new as it: read again after a crash, an older one would be taken for edits made since
        hear(id, s) // before it goes: iOS may close the app meanwhile
        return try await post(id, s)
    }

    /// s sent (again: as it was, its files in order): the artifact as it is now, and the version s made. Refused, it
    /// is let go (not saved; 410: its version deleted since; 400: its key another's). An answer not heard (offline,
    /// 5xx, 408: it stalled) says nothing: it stays, to be sent again
    private func post(_ id: String, _ s: SentBoard) async throws -> (artifact: Artifact, version: Int) {
        let d = s.draft
        let tmp = FileManager.default.temporaryDirectory.appending(path: "board-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: tmp, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: tmp) }
        var files = [UploadFile(url: tmp.appending(path: "board"), name: d.name)]
        try d.board.data().write(to: files[0].url)
        for (name, data) in d.shown.sorted(by: { $0.key < $1.key }) { // one drawn, then deleted: not sent
            let f = tmp.appending(path: "\(files.count)")
            try data.write(to: f)
            files.append(UploadFile(url: f, name: name))
        }
        // Saved over: the comments the versions after the draft's addressed open again in the same write (an older
        // server's, or another's than the owner's, after: reopenDone)
        let n = max(d.base, d.top ?? 0), over = await current() && isOwner ? s.over.flatMap { n < $0 ? n : nil } : nil
        var a: Artifact, v: Int
        do { (a, v) = try await api.upload(files, as: .board(of: id, entry: d.name, base: s.over ?? d.base, over: over), key: s.key ?? "") { _ in } }
        catch let e as APIError where e.status < 500 && e.status != 408 {
            if unheard[id] == s { hear(id, nil) }
            throw e
        }
        if over == nil { a = await reopenDone(a, s) }
        turn[a.id, default: 0] += 1
        details[a.id] = a
        Task { await refresh() }
        return (a, v)
    }

    /// After d was saved as version v: the draft gone, or, edited while it was sent, building on v (with the
    /// images it sent there, not here)
    func settle(_ id: String, _ d: BoardDraft, saved v: Int) {
        hear(id, nil)
        if let now = drafts[id], now.base == d.base, now.name == d.name {
            draftRevisions[id, default: 0] += 1
            let sent = d.shown
            drafts[id] = now.board == d.board ? nil : BoardDraft(base: v, name: d.name, board: now.board, files: now.files.filter { sent[$0.key] == nil }, was: d.board, restored: now.restored ?? d.base) // what it shows again that v hasn't (handwriting taken off, then undone): from there
        }
        keepDrafts()
    }

    /// An older version's board (s, as read) made the draft, to edit and save as a new version: the latest's (its
    /// pictures the latest's), or over a page the version's own (drawn with its pictures, saved over the page with them)
    func restore(_ id: String, _ s: BoardDraft, latest: Int) {
        let page = details[id].map { Kind(of: $0.at(nil)?.entry ?? "") != .board } ?? false
        keep(id, draft: BoardDraft(base: page ? s.base : latest, name: s.name, board: s.board, top: page ? details[id]?.version : nil, restored: s.base))
    }

    func conflictRequest(_ id: String, draft: BoardDraft) -> BoardConflictRequest? {
        guard drafts[id] == draft else { return nil }
        return BoardConflictRequest(artifact: id, draft: draft, revision: draftRevisions[id, default: 0])
    }

    func isCurrent(_ request: BoardConflictRequest) -> Bool {
        drafts[request.artifact] == request.draft && draftRevisions[request.artifact, default: 0] == request.revision
    }

    func discard(_ request: BoardConflictRequest) -> Bool {
        guard isCurrent(request) else { return false }
        keep(request.artifact, draft: nil)
        return true
    }

    /// Always fetch the persisted base: old restore drafts can have no `was`, or a misleading cached one.
    /// Metadata and both file URLs name exact versions. Never substitute the draft for a missing base.
    func review(_ request: BoardConflictRequest, files: URL) async throws -> BoardConflictReview {
        guard isCurrent(request) else { throw BoardReviewError.stale }
        let a = try await api.artifact(request.artifact).artifact
        guard a.id == request.artifact, let latest = a.at(a.version) else { throw BoardReviewError.unavailable }
        // Compared with the newest board (a page over it: the board under it), saved over the latest. The pictures the
        // draft shows of its base go with it (keep_files keeps the latest's files alone): a board's of the same name win, a page's don't
        let was = a.at(request.draft.base)
        let newest = a.versions.filter { Kind(of: $0.entry) == .board }.max { $0.version < $1.version }
        var carry: [String: URL] = [:]
        for f in was?.files ?? [] where request.draft.board.shows(f) && request.draft.files[f] == nil && f != request.draft.name && (Kind(of: latest.entry) != .board || !latest.files.contains(f)) {
            carry[f] = fileURL(files, request.artifact, request.draft.base, f)
        }
        // Won't pass by trying again: no comparison, but the draft can still be saved over the latest (not only thrown away)
        guard let base = was, Kind(of: base.entry) == .board, let newest, newest == latest || newest.version > base.version else {
            guard isCurrent(request) else { throw BoardReviewError.stale }
            return BoardConflictReview(request: request, latestVersion: latest.version, latest: nil, draft: nil, carry: carry, page: Kind(of: latest.entry) != .board && was.map { Kind(of: $0.entry) == .board } == true)
        }
        func read(_ version: VersionInfo) async throws -> Board {
            let text = try await api.text(fileURL(files, request.artifact, version.version, version.entry))
            return try BoardChanges.read(Data(text.utf8))
        }
        let baseline = try await read(base)
        let board = try await read(newest)
        try Task.checkCancellation()
        guard isCurrent(request) else { throw BoardReviewError.stale }
        return BoardConflictReview(request: request, latestVersion: latest.version,
                                   latest: try BoardChanges(base: baseline, changed: board),
                                   draft: try BoardChanges(base: baseline, changed: request.draft.board), carry: carry, board: newest.version, page: newest != latest)
    }

    @discardableResult func saveReviewed(_ review: BoardConflictReview) async throws -> (artifact: Artifact, version: Int) {
        guard isCurrent(review.request) else { throw BoardReviewError.stale }
        var d = review.request.draft
        for (f, url) in review.carry { d.files[f] = try await api.data(url) }
        return try await save(review.request.artifact, d, over: review.latestVersion)
    }

    func edit(_ id: String, title: String?, description: String?, tags: [String]?, tagsWas: [String], project: String?) async throws {
        let merged = tags != nil ? await current("0.107.4") : false // an older server refuses tags_was
        try await change(id) { try await api.edit(id, title: title, description: description, tags: tags, tagsWas: merged ? tagsWas : nil, project: project) }
        await refresh()
    }

    func deleteVersion(_ id: String, _ v: Int) async throws {
        try await change(id) { try await left(id) { try await api.deleteVersion(id, v) } }
        await refresh()
    }

    /// What a delete of a part leaves. The part there no more (404: deleted before, its answer lost, or elsewhere): as it is
    private func left(_ id: String, _ f: () async throws -> Artifact) async throws -> Artifact {
        do { return try await f() } catch let e as APIError where e.status == 404 { return try await api.artifact(id).artifact }
    }

    func delete(_ id: String, latest: Seen) async throws {
        do { try await api.delete(id, latest: latest.version) } catch let e as APIError where e.status == 404 {} // gone already: as asked
        turn[id, default: 0] += 1
        details[id] = nil
        rows.removeAll { $0.id == id }
        await unnotify([id: .max])
        await refresh()
    }

    func trash() async throws -> [Trashed] { try await api.trash() }
    func expiring() async throws -> [ExpiringNode] { try await api.expiring() }

    func restore(_ t: Trashed) async throws {
        try await api.restore(t.key)
        gone.remove(t.id)
        if detailErrors.removeValue(forKey: t.id) != nil { await open(t.id) } // looked for while it was deleted: it may still be on the screen
        await refresh()
    }

    /// For good, and what is kept on the phone for it with it
    func purge(_ t: Trashed) async throws {
        do { try await api.purge(t.key) } catch let e as APIError where e.status == 404 {} // gone already: as asked
        await letGo(t.id)
    }

    /// What is kept on the phone for artifacts removed for good elsewhere (the Mac, the page, an agent), let go: once
    /// a launch, the list read (the owner's: no one else can read the trash)
    func sweep() async {
        for id in Set(drafts.keys).union(unheard.keys).union(unsent.keys) where details[id] == nil && !rows.contains(where: { $0.id == id }) {
            await letGo(id)
        }
    }

    /// What is kept on the phone for id (its board's draft, one sent and not heard, a comment written), let go once it
    /// can't come back: not found, nor in the trash, and still not found (put back meanwhile). Not while it may: a
    /// trash that can't be read (not the owner's) or a failure says nothing, and a comment on its way is let be
    private func letGo(_ id: String) async {
        func missing() async -> Bool {
            do { _ = try await api.artifact(id) } catch let e as APIError where e.status == 404 { return true } catch {}
            return false
        }
        guard drafts[id] != nil || unheard[id] != nil || unsent[id] != nil, await missing(),
              let t = try? await api.trash(), !t.contains(where: { $0.id == id }), await missing(), !sending.contains(id) else { return }
        keep(id, draft: nil)
        unsent[id] = nil
        keepUnsent()
    }

    /// A change to artifact id, its answer the artifact after it, put; changes that overlapped: none of their
    /// answers (an older one may come last), but the artifact read again once the last ends
    private func change(_ id: String, _ f: () async throws -> Artifact) async throws {
        changing[id, default: 0] += 1
        if changing[id, default: 0] > 1 { overlapped.insert(id) }
        var answer: Result<Artifact, any Error>
        do { answer = .success(try await f()) } catch { answer = .failure(error) }
        changing[id, default: 1] -= 1
        if changing[id] == 0 {
            changing[id] = nil
            if overlapped.remove(id) != nil {
                // not read, or a newer read came: nothing put again (nor a newer read made stale)
                if let a = await open(id), let i = rows.firstIndex(where: { $0.id == id }) { row(i, a) }
            } else if case let .success(a) = answer { put(a) }
        }
        _ = try answer.get()
    }

    private func put(_ a: Artifact) {
        turn[a.id, default: 0] += 1
        details[a.id] = a
        if let i = rows.firstIndex(where: { $0.id == a.id }) { row(i, a) }
    }

    private func row(_ i: Int, _ a: Artifact) {
        rows[i].openComments = a.openComments
        rows[i].done = a.done
        rows[i].kept = a.kept
        // A search in the inbox finds all three
        if a.shelf != filter.shelf, filter.shelf != .inbox || filter.query.trimmingCharacters(in: .whitespaces).isEmpty { rows.remove(at: i) }
    }

    /// What to tell the person: the server's words, or that the tailnet isn't reached
    static func say(_ error: any Error) -> String { ArtiTail.say(error) }
}

/// One of several kept together, or nil for one that can't be read (the others can)
struct Readable<T: Decodable>: Decodable {
    let read: T?
    init(from d: any Decoder) throws { read = try? T(from: d) }
}
