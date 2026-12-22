import Foundation
import Observation

/// Videos kept on this phone to watch away from the Mac (no Tailscale, a plane): a version's file in the app's own
/// files, listed in saved.json beside them. One server's, as its drafts are (Server.forget takes them away). Saved by
/// the system (Downloads): on with the app in the background or closed.
@MainActor @Observable final class Saved {
    struct Item: Codable, Identifiable, Hashable, Sendable {
        let artifact: String
        let version: Int
        let title: String
        let entry: String
        let bytes: Int64
        var id: String { "\(artifact)/v\(version)" }
        /// Its file's name in dir (an id is hex, a version a number: nothing of a name from elsewhere in it)
        var file: String { "\(artifact)-v\(version).\(URL(filePath: entry).pathExtension.filter { $0.isASCII && ($0.isLetter || $0.isNumber) }.prefix(8))" }
    }

    /// Where each server's folder is
    nonisolated static let root = URL.applicationSupportDirectory.appending(path: "saved")

    /// Newest saved first
    private(set) var items: [Item] = []
    /// Being saved, by Item.id: how far (0 to 1)
    private(set) var saving: [String: Double] = [:]
    /// Begun here, till they end: what to do if one can't be saved
    @ObservationIgnored private var failed: [String: (String) -> Void] = [:]
    @ObservationIgnored private var watching: Task<Void, Never>?
    @ObservationIgnored let dir: URL?

    init(dir: URL?) {
        self.dir = dir
        guard let dir else { return }
        items = Saved.read(dir)
        Downloads.shared.saved = self
        watch() // one begun before the app was closed: how far it is
    }

    /// The file of a version saved here, to play from
    func local(_ artifact: String, _ version: Int) -> URL? {
        guard let dir, let i = items.first(where: { $0.artifact == artifact && $0.version == version }) else { return nil }
        return dir.appending(path: i.file)
    }

    /// Saves a version's file (url) here; the error, if it couldn't (told while the app is open)
    func save(_ artifact: String, version: Int, title: String, entry: String, from url: URL, failed: @escaping (String) -> Void) {
        let item = Item(artifact: artifact, version: version, title: title, entry: entry, bytes: 0)
        guard let dir, saving[item.id] == nil, local(artifact, version) == nil else { return }
        saving[item.id] = 0
        self.failed[item.id] = failed
        Downloads.shared.start(url, Downloads.Note(item: item, dir: dir.lastPathComponent))
        watch()
    }

    /// Stops a save on its way
    func cancel(_ artifact: String, _ version: Int) {
        guard let dir else { return }
        Downloads.shared.cancel(in: dir.lastPathComponent, "\(artifact)/v\(version)")
    }

    func remove(_ item: Item) {
        guard let dir else { return }
        try? FileManager.default.removeItem(at: dir.appending(path: item.file))
        items = (try? Saved.update(dir) { $0.removeAll { $0.id == item.id } }) ?? Saved.read(dir) // its file gone: not listed
    }

    /// A save of this server's ended: kept (its list read again), or not (why; none: stopped)
    func ended(_ id: String, failure: String?) {
        guard let dir else { return }
        items = Saved.read(dir)
        if let failure { failed[id]?(failure) }
        failed[id] = nil
        saving[id] = nil
    }

    /// How far the saves on their way are, read twice a second while there are any (a ProgressView given the
    /// download's Progress locked up the app: its watching and the download's updating each waited on the other)
    private func watch() {
        guard watching == nil, let dir else { return }
        watching = Task {
            repeat {
                let now = await Downloads.shared.running(in: dir.lastPathComponent)
                for id in saving.keys where now[id] == nil && failed[id] == nil { saving[id] = nil } // ended while away
                saving.merge(now) { $1 }
                try? await Task.sleep(for: .milliseconds(500))
            } while !saving.isEmpty && !Task.isCancelled
            watching = nil
        }
    }

    /// The list in a server's folder: those in it whose file is there
    nonisolated static func read(_ dir: URL) -> [Item] {
        let list = (try? Data(contentsOf: dir.appending(path: "saved.json"))).flatMap { try? JSONDecoder().decode([Item].self, from: $0) } ?? []
        return list.filter { FileManager.default.fileExists(atPath: dir.appending(path: $0.file).path(percentEncoded: false)) }
    }

    /// The list, changed by f and written back, in its folder (not made again: one forgotten meanwhile stays gone)
    nonisolated static func update(_ dir: URL, _ f: (inout [Item]) -> Void) throws -> [Item] {
        try locked { try write(dir, f) }
    }

    /// update's, in locked
    fileprivate nonisolated static func write(_ dir: URL, _ f: (inout [Item]) -> Void) throws -> [Item] {
        var items = read(dir)
        f(&items)
        try JSONEncoder().encode(items).write(to: dir.appending(path: "saved.json"), options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        return items
    }

    /// One at a time: a save that ends writes from the system's thread, and a server forgotten takes its folder away
    nonisolated static func locked<T>(_ f: () throws -> T) rethrows -> T {
        disk.lock()
        defer { disk.unlock() }
        return try f()
    }
    private nonisolated static let disk = NSLock()

    /// Its folder, made, and off backups (what is on the Mac stays off them, as drafts are)
    nonisolated static func prepare(_ dir: URL) throws {
        var dir = dir
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        var off = URLResourceValues()
        off.isExcludedFromBackup = true
        try dir.setResourceValues(off)
    }
}

/// The saves, made by the system: on while the app is in the background or closed (it is woken for the end). What
/// each is for is in its task's description (an app opened again has nothing else of it).
final class Downloads: NSObject, URLSessionDownloadDelegate, @unchecked Sendable {
    static let shared = Downloads()

    /// A save: what (its list entry) and where (its server's folder in Saved.root)
    struct Note: Codable {
        let item: Saved.Item
        let dir: String
        init(item: Saved.Item, dir: String) { (self.item, self.dir) = (item, dir) }
        init?(_ s: String?) {
            guard let s, let n = try? JSONDecoder().decode(Note.self, from: Data(s.utf8)) else { return nil }
            self = n
        }
    }

    /// This server's list, told when one ends
    @MainActor weak var saved: Saved?
    /// The system's, to call once it has told all that ended while the app was closed
    @MainActor var whenDone: (() -> Void)?
    private var session: URLSession!

    override private init() {
        super.init()
        let c = URLSessionConfiguration.background(withIdentifier: (Bundle.main.bundleIdentifier ?? "artitail") + ".saved")
        c.sessionSendsLaunchEvents = true
        c.isDiscretionary = false
        session = URLSession(configuration: c, delegate: self, delegateQueue: nil)
    }

    func start(_ url: URL, _ note: Note) {
        let t = session.downloadTask(with: url)
        t.taskDescription = (try? JSONEncoder().encode(note)).map { String(decoding: $0, as: UTF8.self) }
        t.resume()
    }

    /// How far a folder's saves on their way are, by Item.id
    func running(in dir: String) async -> [String: Double] {
        var out: [String: Double] = [:]
        for t in await session.allTasks where t.state != .completed {
            guard let n = Note(t.taskDescription), n.dir == dir else { continue }
            out[n.item.id] = t.countOfBytesExpectedToReceive > 0 ? Double(t.countOfBytesReceived) / Double(t.countOfBytesExpectedToReceive) : 0
        }
        return out
    }

    /// Stops a folder's save (id), or all of them (nil: its server forgotten)
    func cancel(in dir: String, _ id: String? = nil) {
        session.getAllTasks { tasks in
            for t in tasks { if let n = Note(t.taskDescription), n.dir == dir, id == nil || n.item.id == id { t.cancel() } }
        }
    }

    /// The file of a save that ended, moved into its folder (in root) and put in its list; false if it isn't the
    /// file (an answer but 200: its body) or its server isn't the one kept now (current: its folder; forgotten
    /// meanwhile); thrown if it couldn't be kept, listed too (a full phone). All in one step against a forget taking
    /// the folder away (current: read in it, as the forget's removal comes after the address goes)
    static func keep(_ tmp: URL, status: Int?, _ note: Note, root: URL, current: () -> String?) throws -> Bool {
        guard status == 200 else { return false }
        let dir = root.appending(path: note.dir), to = dir.appending(path: note.item.file)
        return try Saved.locked {
            var moved = false
            do {
                guard current() == note.dir else { return false }
                try Saved.prepare(dir)
                try? FileManager.default.removeItem(at: to)
                try FileManager.default.moveItem(at: tmp, to: to)
                moved = true
                try (to as NSURL).setResourceValue(URLFileProtection.completeUntilFirstUserAuthentication, forKey: .fileProtectionKey)
                let i = note.item, bytes = (try? to.resourceValues(forKeys: [.fileSizeKey]).fileSize).map(Int64.init) ?? 0
                _ = try Saved.write(dir) { items in
                    items.removeAll { $0.id == i.id }
                    items.insert(Saved.Item(artifact: i.artifact, version: i.version, title: i.title, entry: i.entry, bytes: bytes), at: 0)
                }
                return true
            } catch {
                if moved { try? FileManager.default.removeItem(at: to) } // not listed: not kept unseen
                throw error
            }
        }
    }

    /// Tells this server's list, if it is the one open, that a save ended
    private func ended(_ n: Note, failure: String?) {
        Task { @MainActor in
            guard let s = Downloads.shared.saved, s.dir?.lastPathComponent == n.dir else { return }
            s.ended(n.item.id, failure: failure)
        }
    }

    // The file is taken away once this returns: kept before
    func urlSession(_: URLSession, downloadTask t: URLSessionDownloadTask, didFinishDownloadingTo tmp: URL) {
        guard let n = Note(t.taskDescription) else { return }
        do {
            let ok = try Downloads.keep(tmp, status: (t.response as? HTTPURLResponse)?.statusCode, n, root: Saved.root) { Server.folder() }
            ended(n, failure: ok ? nil : String(localized: "保存できませんでした"))
        } catch { ended(n, failure: say(error)) } // the phone full: said so
    }

    func urlSession(_: URLSession, task t: URLSessionTask, didCompleteWithError error: (any Error)?) {
        guard let error, let n = Note(t.taskDescription) else { return } // ended well: told above
        ended(n, failure: (error as NSError).code == NSURLErrorCancelled ? nil : say(error))
    }

    func urlSessionDidFinishEvents(forBackgroundURLSession _: URLSession) {
        Task { @MainActor in
            let done = Downloads.shared.whenDone
            Downloads.shared.whenDone = nil
            done?()
        }
    }
}
