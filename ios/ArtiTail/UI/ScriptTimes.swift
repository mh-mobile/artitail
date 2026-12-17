import AVFoundation
import CryptoKit
import NaturalLanguage
import Speech

/// When each text of a script is said in its sound: the phone itself listens to it (nothing is sent anywhere). Found
/// once, and kept by the script's address: a version doesn't change. Empty when the script isn't the sound's.
func scriptTimes(_ texts: [String], in sound: URL, script: URL) async throws -> [Double?] {
    let kept = URL.cachesDirectory.appending(path: "script-times-1/" + SHA256.hash(data: Data(script.absoluteString.utf8)).map { String(format: "%02x", $0) }.joined())
    if let d = try? Data(contentsOf: kept), let t = try? JSONDecoder().decode([Double?].self, from: d), t.isEmpty || t.count == texts.count { return t }

    guard let language = NLLanguageRecognizer.dominantLanguage(for: texts.joined(separator: "\n")) else { return [] }
    var file = sound
    if !sound.isFileURL { // the player's own copy can't be read
        let (f, r) = try await URLSession.artitail.download(from: sound)
        file = .temporaryDirectory.appending(path: UUID().uuidString + "." + sound.pathExtension)
        try FileManager.default.moveItem(at: f, to: file)
        guard (r as? HTTPURLResponse)?.statusCode == 200 else { try? FileManager.default.removeItem(at: file); throw URLError(.badServerResponse) }
    }
    defer { if file != sound { try? FileManager.default.removeItem(at: file) } }
    let times = startTimes(texts, heard: try await listen(to: file, in: language.rawValue)) ?? []
    try Task.checkCancellation()
    try FileManager.default.createDirectory(at: kept.deletingLastPathComponent(), withIntermediateDirectories: true)
    try JSONEncoder().encode(times).write(to: kept)
    return times
}

/// The words of a sound, with when each was said. The first time in a language, its model is downloaded from Apple.
private func listen(to file: URL, in language: String) async throws -> [Heard] {
    // The user's own variety of the language (en-GB), else the language's usual one
    let mine = Locale.preferredLanguages.first { Locale(identifier: $0).language.languageCode == Locale(identifier: language).language.languageCode }
    guard SpeechTranscriber.isAvailable, let locale = await SpeechTranscriber.supportedLocale(equivalentTo: Locale(identifier: mine ?? language)) else { throw CocoaError(.featureUnsupported) }
    let words = SpeechTranscriber(locale: locale, transcriptionOptions: [], reportingOptions: [], attributeOptions: [.audioTimeRange])
    if let models = try await AssetInventory.assetInstallationRequest(supporting: [words]) { try await models.downloadAndInstall() }
    let analyzer = SpeechAnalyzer(modules: [words])
    async let heard = words.results.reduce(into: [Heard]()) { all, r in
        all += r.text.runs.compactMap { run in run.audioTimeRange.map { Heard(text: String(r.text[run.range].characters), at: $0.start.seconds) } }
    }
    if let end = try await analyzer.analyzeSequence(from: AVAudioFile(forReading: file)) { try await analyzer.finalizeAndFinish(through: end) } else { await analyzer.cancelAndFinishNow() }
    return try await heard
}
