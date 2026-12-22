import Foundation
import ImageIO
import Observation
import UniformTypeIdentifiers
import WidgetKit

/// What was shared, read into files this extension may send, then sent as a new artifact
@MainActor @Observable final class Share {
    enum Phase: Equatable {
        case loading
        case ready
        case sending(Double)
        case done
        case failed(String)
    }

    private(set) var phase = Phase.loading
    private(set) var files: [UploadFile] = []
    var title = ""

    @ObservationIgnored private let api: API?
    @ObservationIgnored private let finish: (Bool) -> Void
    @ObservationIgnored private var sending: Task<Void, Never>?
    @ObservationIgnored private var key = UploadKey() // while this share lasts

    init(server: URL?, finish: @escaping (Bool) -> Void) {
        api = server.map { API(base: $0) }
        self.finish = finish
    }

    var canSend: Bool { api != nil && !files.isEmpty && (phase == .ready || phase.isFailed) }

    func load(_ providers: [NSItemProvider]) async {
        guard api != nil else { phase = .failed(String(localized: "先に ArtiTail アプリでサーバーに接続してください")); return }
        do {
            let dir = FileManager.default.temporaryDirectory.appending(path: "share-\(UUID().uuidString)")
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            var got: [UploadFile] = [], pastedTitle = "", links = 0
            for p in providers {
                switch try await Item.read(p, into: dir) {
                case .file(let f): got.append(f)
                case .text(let t) where t.onlyLink: links += 1
                case .text(let t):
                    let to = dir.appending(path: UUID().uuidString)
                    try Data(t.text.utf8).write(to: to)
                    got.append(UploadFile(url: to, name: t.name))
                    if pastedTitle.isEmpty { pastedTitle = t.title }
                case nil: continue
                }
            }
            files = uploadable(got)
            title = defaultTitle(files, pasted: pastedTitle)
            phase = !files.isEmpty ? .ready
                : .failed(links > 0 ? String(localized: "リンクだけでは登録できません。ページの中身（HTML、画像、ファイル）を共有してください。")
                    : String(localized: "登録できるものがありません"))
        } catch {
            phase = .failed(error.localizedDescription)
        }
    }

    func send() {
        guard let api, canSend else { return }
        let target = UploadTarget.new(title: title.trimmingCharacters(in: .whitespaces), tags: [], project: "")
        phase = .sending(0)
        let k = key.key(target)
        sending = Task {
            do {
                _ = try await api.upload(files, as: target, key: k) { p in Task { @MainActor in if case .sending = self.phase { self.phase = .sending(p) } } }
                phase = .done
                cleanUp()
                WidgetCenter.shared.reloadAllTimelines()
                try? await Task.sleep(for: .milliseconds(700)) // the check, seen
                finish(true)
            } catch is CancellationError {
            } catch let e as URLError where e.code == .cancelled {
            } catch let e as PlaceStays { // nothing sent: 登録 again sends the rest
                files.removeAll { $0 == e.file }
                try? FileManager.default.removeItem(at: e.file.url) // its copy: cleanUp goes by what is left
                phase = .failed(e.localizedDescription)
            } catch {
                key.failed(error)
                phase = .failed(say(error))
            }
        }
    }

    func cancel() {
        sending?.cancel()
        cleanUp()
        finish(false)
    }

    private func cleanUp() {
        for d in Set(files.map { $0.url.deletingLastPathComponent() }) where d.lastPathComponent.hasPrefix("share-") {
            try? FileManager.default.removeItem(at: d)
        }
    }
}

extension Share.Phase {
    var isFailed: Bool { if case .failed = self { true } else { false } }
}

/// One shared item: a file (copied out: the system deletes its own when the handler returns), or text
private enum Item {
    case file(UploadFile)
    case text(Pasted)

    /// Text and links only: no file behind them
    private static let textual: [UTType] = [.plainText, .utf8PlainText, .utf16PlainText, .text, .url]
    /// The same text with its looks, beside the plain one
    private static let styled: [UTType] = [.rtf, .rtfd, .flatRTFD, .html]

    @MainActor static func read(_ p: NSItemProvider, into dir: URL) async throws -> Item? {
        let types = p.registeredContentTypes
        if types.allSatisfy({ textual.contains($0) || styled.contains($0) && types.contains { $0.conforms(to: .plainText) } }) {
            switch try await sharedText(p) {
            case .words(let s): return .text(Pasted(s))
            case .file: break // as the file it is, below
            case nil:
                if let u = try await url(p) { return .text(Pasted(u.absoluteString)) } // a link alone
                return nil
            }
        }
        guard let type = types.first(where: { $0.conforms(to: .data) && !$0.conforms(to: .url) }) else { return nil }
        let heic = type.conforms(to: .heic) || type.conforms(to: .heif)
        // Its own name: Files gives it on the copy it hands over, not in suggestedName; without one, by kind
        let ext = type.preferredFilenameExtension ?? "bin"
        let byKind = (type.conforms(to: .image) ? "image" : type.conforms(to: .audiovisualContent) ? "video" : "file") + "." + ext
        let to = dir.appending(path: UUID().uuidString)
        let given: String = try await withCheckedThrowingContinuation { c in
            _ = p.loadFileRepresentation(for: type, openInPlace: false) { url, _, error in
                guard let url else { return c.resume(throwing: error ?? CocoaError(.fileReadUnknown)) }
                // A photo as JPEG, as the app's picker sends it (any browser shows it; the server makes its thumbnail),
                // its metadata kept (the orientation turns it upright) but where it was taken (withoutPlace, as it is sent)
                c.resume(with: Result { try heic ? jpeg(url, to: to) : FileManager.default.copyItem(at: url, to: to); return url.lastPathComponent })
            }
        }
        var name = p.suggestedName ?? given
        if name.isEmpty { name = byKind }
        if (name as NSString).pathExtension.isEmpty { name += "." + ext }
        if heic { name = (name as NSString).deletingPathExtension + ".jpg" }
        return .file(UploadFile(url: to, name: name))
    }

    private static func jpeg(_ from: URL, to: URL) throws {
        guard let src = CGImageSourceCreateWithURL(from as CFURL, nil),
              let dst = CGImageDestinationCreateWithURL(to as CFURL, UTType.jpeg.identifier as CFString, 1, nil) else { throw CocoaError(.fileReadCorruptFile) }
        CGImageDestinationAddImageFromSource(dst, src, 0, [kCGImageDestinationLossyCompressionQuality: 0.9] as CFDictionary)
        guard CGImageDestinationFinalize(dst) else { throw CocoaError(.fileWriteUnknown) }
    }

    @MainActor private static func url(_ p: NSItemProvider) async throws -> URL? {
        try await withCheckedThrowingContinuation { c in
            _ = p.loadObject(ofClass: URL.self) { u, error in
                if let error { c.resume(throwing: error) } else { c.resume(returning: u) }
            }
        }
    }
}
