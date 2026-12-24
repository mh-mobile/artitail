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
    private(set) var left: String? // what of it couldn't be read, and was left out
    var title = ""

    @ObservationIgnored private let api: API?
    @ObservationIgnored private let finish: (Bool) -> Void
    @ObservationIgnored private var sending: Task<Void, Never>?
    @ObservationIgnored private var key = UploadKey() // while this share lasts
    @ObservationIgnored private var dir: URL? // the copies

    init(server: URL?, finish: @escaping (Bool) -> Void) {
        api = server.map { API(base: $0) }
        self.finish = finish
    }

    var canSend: Bool { api != nil && !files.isEmpty && (phase == .ready || phase.isFailed) }

    func load(_ providers: [NSItemProvider]) async {
        guard api != nil else { phase = .failed(String(localized: "先に ArtiTail アプリでサーバーに接続してください")); return }
        do {
            let dir = FileManager.default.temporaryDirectory.appending(path: "share-\(UUID().uuidString)")
            self.dir = dir
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            let got = await SharedItem.files(providers, into: dir)
            files = uploadable(got.files)
            title = defaultTitle(files, pasted: got.title)
            left = files.isEmpty ? nil : got.left
            phase = !files.isEmpty ? .ready
                : .failed(got.left ?? (got.links > 0 ? String(localized: "リンクだけでは追加できません。ページの中身（HTML、画像、ファイル）を共有してください。")
                    : String(localized: "追加できるものがありません")))
        } catch {
            phase = .failed(say(error))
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
            } catch let e as PlaceStays { // nothing sent: 追加 again sends the rest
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
        if let dir { try? FileManager.default.removeItem(at: dir) }
    }
}

extension Share.Phase {
    var isFailed: Bool { if case .failed = self { true } else { false } }
}
