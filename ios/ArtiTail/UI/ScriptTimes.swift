import AVFoundation
import CryptoKit
import NaturalLanguage
import Speech

let scriptTimesKept = URL.cachesDirectory.appending(path: "script-times-2") // another number when they are found another way

/// When each text of a script is said in its sound: the phone itself listens to it (nothing is sent anywhere). Found
/// once, and kept by the script's address: a version doesn't change. Empty when the script isn't the sound's.
func scriptTimes(_ texts: [String], in sound: URL, script: URL) async throws -> [Double?] {
    let kept = scriptTimesKept.appending(path: SHA256.hash(data: Data(script.absoluteString.utf8)).map { String(format: "%02x", $0) }.joined())
    if let d = try? Data(contentsOf: kept), let t = try? JSONDecoder().decode([Double?].self, from: d), t.isEmpty || t.count == texts.count { return t }

    // Before the sound is downloaded for it
    guard SpeechTranscriber.isAvailable, let language = scriptLanguage(texts),
          let locale = await SpeechTranscriber.supportedLocale(equivalentTo: Locale(identifier: ownVariety(of: language))) else { return [] }
    var file = sound
    if !sound.isFileURL { // the player's own copy can't be read
        let (f, r) = try await URLSession.artitail.download(from: sound)
        file = .temporaryDirectory.appending(path: UUID().uuidString + "." + sound.pathExtension)
        try FileManager.default.moveItem(at: f, to: file)
        guard (r as? HTTPURLResponse)?.statusCode == 200 else { try? FileManager.default.removeItem(at: file); throw URLError(.badServerResponse) }
    }
    defer { if file != sound { try? FileManager.default.removeItem(at: file) } }
    let times = startTimes(texts, heard: try await listen(to: file, in: locale)) ?? []
    try Task.checkCancellation()
    try FileManager.default.createDirectory(at: kept.deletingLastPathComponent(), withIntermediateDirectories: true)
    try JSONEncoder().encode(times).write(to: kept)
    return times
}

/// The language a script is in, not taken for English by the names in it (「Claude CodeはMCPに対応です」): told by its
/// letters that aren't Latin, when they are a fifth of it
func scriptLanguage(_ texts: [String]) -> String? {
    let all = texts.joined(separator: "\n"), letters = all.unicodeScalars.filter(\.properties.isAlphabetic)
    let others = String(String.UnicodeScalarView(letters.filter { $0.value > 0x24F }))
    return NLLanguageRecognizer.dominantLanguage(for: others.unicodeScalars.count * 5 >= letters.count ? others : all)?.rawValue
}

/// The user's own variety of a language (en-GB) of the same writing (zh-Hans isn't heard as zh-Hant), else the language
private func ownVariety(of language: String) -> String {
    let l = Locale(identifier: language).language
    return Locale.preferredLanguages.first { let m = Locale(identifier: $0).language; return m.languageCode == l.languageCode && m.script == l.script } ?? language
}

/// The words of a sound, with when each was said. The first time in a language, its model is downloaded from Apple.
private func listen(to file: URL, in locale: Locale) async throws -> [Heard] {
    let sound = try AVAudioFile(forReading: file)
    let words = SpeechTranscriber(locale: locale, transcriptionOptions: [], reportingOptions: [], attributeOptions: [.audioTimeRange])
    if let models = try await AssetInventory.assetInstallationRequest(supporting: [words]) { try await models.downloadAndInstall() }
    let analyzer = SpeechAnalyzer(modules: [words])
    async let heard = words.results.reduce(into: [Heard]()) { all, r in
        all += r.text.runs.compactMap { run in run.audioTimeRange.map { Heard(text: String(r.text[run.range].characters), at: $0.start.seconds) } }
    }
    try await withTaskCancellationHandler { // it listens on to the end otherwise
        if let end = try await analyzer.analyzeSequence(from: sound) { try await analyzer.finalizeAndFinish(through: end) } else { await analyzer.cancelAndFinishNow() }
    } onCancel: { Task { await analyzer.cancelAndFinishNow() } }
    return try await heard
}
