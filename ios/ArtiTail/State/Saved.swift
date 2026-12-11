import Foundation
import Observation

/// Videos kept on this phone to watch away from the Mac (no Tailscale, a plane): a version's file in the app's own
/// files, listed in saved.json beside them. One server's, as its drafts are (Server.forget takes them away).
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

    /// Newest saved first
    private(set) var items: [Item] = []
    /// Being saved, by Item.id: how far (0 to 1)
    private(set) var saving: [String: Double] = [:]
    @ObservationIgnored private var tasks: [String: Task<Void, Never>] = [:]
    @ObservationIgnored private let dir: URL?

    init(dir: URL?) {
        self.dir = dir
        if let dir, let d = try? Data(contentsOf: dir.appending(path: "saved.json")),
           let kept = try? JSONDecoder().decode([Item].self, from: d) {
            items = kept.filter { FileManager.default.fileExists(atPath: dir.appending(path: $0.file).path(percentEncoded: false)) }
        }
    }

    /// The file of a version saved here, to play from
    func local(_ artifact: String, _ version: Int) -> URL? {
        guard let dir, let i = items.first(where: { $0.artifact == artifact && $0.version == version }) else { return nil }
        return dir.appending(path: i.file)
    }

    /// Saves a version's file (url) here; the error, if it couldn't
    func save(_ artifact: String, version: Int, title: String, entry: String, from url: URL, failed: @escaping (String) -> Void) {
        let item = Item(artifact: artifact, version: version, title: title, entry: entry, bytes: 0)
        guard let dir, saving[item.id] == nil, local(artifact, version) == nil else { return }
        let watch = Watch()
        saving[item.id] = 0
        // Read here, twice a second: a ProgressView given the Progress itself locked up the app with the download
        // (SwiftUI's watching of it and the download's updating of it, each waiting on the other)
        let ticks = Task {
            while !Task.isCancelled {
                try? await Task.sleep(for: .milliseconds(500))
                if saving[item.id] != nil { saving[item.id] = watch.progress.fractionCompleted }
            }
        }
        tasks[item.id] = Task {
            defer { ticks.cancel(); saving[item.id] = nil; tasks[item.id] = nil }
            do {
                // ponytail: a foreground download, the app open till it's done; a background URLSession if long ones need it
                let (tmp, response) = try await URLSession.shared.download(from: url, delegate: watch)
                guard (response as? HTTPURLResponse)?.statusCode == 200 else {
                    try? FileManager.default.removeItem(at: tmp)
                    throw APIError(status: (response as? HTTPURLResponse)?.statusCode ?? 0, message: String(localized: "保存できませんでした"))
                }
                try prepare(dir)
                let to = dir.appending(path: item.file)
                try? FileManager.default.removeItem(at: to)
                try FileManager.default.moveItem(at: tmp, to: to)
                try (to as NSURL).setResourceValue(URLFileProtection.completeUntilFirstUserAuthentication, forKey: .fileProtectionKey)
                let bytes = (try? to.resourceValues(forKeys: [.fileSizeKey]).fileSize).map(Int64.init) ?? 0
                items.removeAll { $0.id == item.id }
                items.insert(Item(artifact: artifact, version: version, title: title, entry: entry, bytes: bytes), at: 0)
                write()
            } catch is CancellationError {
            } catch let e as URLError where e.code == .cancelled {
            } catch {
                failed(Library.say(error))
            }
        }
    }

    /// Stops a save on its way
    func cancel(_ artifact: String, _ version: Int) { tasks["\(artifact)/v\(version)"]?.cancel() }

    func remove(_ item: Item) {
        if let dir { try? FileManager.default.removeItem(at: dir.appending(path: item.file)) }
        items.removeAll { $0.id == item.id }
        write()
    }

    private func write() {
        guard let dir, let d = try? JSONEncoder().encode(items) else { return }
        try? prepare(dir)
        try? d.write(to: dir.appending(path: "saved.json"), options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
    }

    /// Its folder, made, and off backups (what is on the Mac stays off them, as drafts are)
    private func prepare(_ dir: URL) throws {
        var dir = dir
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        var off = URLResourceValues()
        off.isExcludedFromBackup = true
        try dir.setResourceValues(off)
    }
}

/// A download's progress, as its task tells it
private final class Watch: NSObject, URLSessionTaskDelegate, @unchecked Sendable {
    let progress = Progress(totalUnitCount: 1)
    func urlSession(_ session: URLSession, didCreateTask task: URLSessionTask) {
        progress.addChild(task.progress, withPendingUnitCount: 1)
    }
}
