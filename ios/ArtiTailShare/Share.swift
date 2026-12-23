import Foundation
import Observation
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
                switch try await SharedItem.read(p, into: dir) {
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
