import ImageIO
import PhotosUI
import SwiftUI
import UniformTypeIdentifiers

/// An artifact a new version would be for
struct VersionTarget: Hashable {
    let id: String
    let title: String
    let latest: Seen // what its page was up to: a version come after it is told of first
}

/// The files picked, before they're sent: a sheet asks what they become
private struct Adding: Identifiable {
    let id = UUID()
    let files: [UploadFile]
    let title: String
    var ofText = false // the paste sheet's text: added, it is gone from there
    var left: String? // what of those picked couldn't be read, and was left out
}

/// Where files to add come from. A menu sets it (AddItems); the view that has .adding(…) shows the picker, then
/// asks what they become. (A picker or sheet inside a menu would go away with the menu.)
enum AddSource: Identifiable {
    case photos, files, paste, board, whiteboard
    var id: Self { self }
}

/// The menu items: photos, files, or text copied from a chat app
struct AddItems: View {
    @Binding var source: AddSource?
    var board = false // 新しいボード and 新しいホワイトボード too (a new artifact: not in a version's menu)

    var body: some View {
        Button { source = .photos } label: { Label("写真や動画を選ぶ", systemImage: "photo.on.rectangle") }
        Button { source = .files } label: { Label("ファイルを選ぶ", systemImage: "folder") }
        Button { source = .paste } label: { Label("コピーした HTML や画像を貼り付け", systemImage: "doc.on.clipboard") }
        if board {
            Button { source = .board } label: { Label("新しいボード", systemImage: "rectangle.on.rectangle") }
            Button { source = .whiteboard } label: { Label("新しいホワイトボード", systemImage: Kind.whiteboard.symbol) }
        }
    }
}

extension View {
    /// Adds what source brings, as a new artifact (in project) or, when versionOf, a new version of it
    func adding(_ source: Binding<AddSource?>, versionOf: VersionTarget? = nil, project: String? = nil, onAdded: @escaping (Artifact) -> Void) -> some View {
        modifier(AddFlow(source: source, versionOf: versionOf, project: project, onAdded: onAdded))
    }
}

private struct AddFlow: ViewModifier {
    @Environment(Library.self) private var library
    @Binding var source: AddSource?
    let versionOf: VersionTarget?
    let project: String?
    let onAdded: (Artifact) -> Void

    @State private var photos: [PhotosPickerItem] = []
    @State private var adding: Adding?
    @State private var copies: [UploadFile] = [] // its files, till its sheet is gone
    @State private var target: VersionTarget? // versionOf as 新しい版 was tapped: the page goes on under the picker
    @State private var again = false // the paste sheet back by itself: no tap
    @State private var error: String?
    @State private var added: Artifact? // another artifact, opened once its sheet is gone: this page goes then
    @State private var backToPaste = false // what came of the paste sheet (次へ, an image pasted over it) done with: back to its text (library.pasted)

    func body(content: Content) -> some View {
        content
            .photosPicker(isPresented: shown(.photos), selection: $photos, matching: .any(of: [.images, .videos]), preferredItemEncoding: .compatible)
            .onChange(of: photos) { _, items in
                guard !items.isEmpty else { return }
                photos = []
                Task {
                    let (files, left) = await Picked.photos(items)
                    await take(left: left) { files }
                }
            }
            .fileImporter(isPresented: shown(.files), allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
                Task {
                    let r = Result { try Picked.files(result.get()) }
                    await take(left: (try? r.get())?.left) { try r.get().files }
                }
            }
            .sheet(isPresented: shown(.paste)) {
                PasteSheet { p in
                    backToPaste = true // not added after all: written still
                    Task { await take(title: p.title, ofText: true) { [try Picked.text(p.text, name: p.name)] } }
                } images: { providers in
                    nonisolated(unsafe) let ps = providers // handed over: the paste button doesn't touch them again
                    backToPaste = true // the text there isn't in it: kept, added or not
                    Task {
                        let (files, left) = await Picked.images(ps)
                        await take(left: left) { files }
                    }
                }
            }
            .onChange(of: source) { _, s in
                if s != nil {
                    if !again || target == nil { target = versionOf }
                    again = false
                }
                if s == .board {
                    source = nil
                    Task { await take(title: String(localized: "新しいボード")) { [try Picked.text(#"{"edges":[],"nodes":[]}"# + "\n", name: "board.canvas")] } }
                } else if s == .whiteboard { // an empty one, the same way (編集 then draws on it)
                    source = nil
                    Task { await take(title: String(localized: "新しいホワイトボード")) { [try Picked.text(String(decoding: Ink.empty, as: UTF8.self), name: "whiteboard.ink")] } }
                }
            }
            .sheet(item: $adding, onDismiss: dismissed) { a in
                UploadSheet(files: a.files, title: a.title, versionOf: target ?? versionOf, project: project ?? "", typed: library.add.typed(for: a.files), left: a.left) { made in
                    target = nil // another added after it: after this one
                    if a.ofText { library.pasted = "" }
                    library.keepUnsent() // at once: not there to be added again
                    if versionOf.map({ $0.id == made.id }) ?? true { onAdded(made) } else { added = made } // another's page: once this sheet is gone
                }
            }
            .task { // handed over by the page that added this one (dismissed)
                guard library.pasteAgain else { return }
                try? await Task.sleep(for: .milliseconds(400)) // its sheet goes first: one sheet at a time
                if !Task.isCancelled, adding == nil, library.takePasteAgain() { source = .paste }
            }
            .alert("追加できませんでした", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil; Task { try? await Task.sleep(for: .milliseconds(400)); back() } } })) {} message: { Text(error ?? "") } // after it is gone
            .feels(nil, error: error)
    }

    private func shown(_ s: AddSource) -> Binding<Bool> {
        Binding(get: { source == s }, set: { if !$0, source == s { source = nil } })
    }

    /// From the paste sheet, sent, cancelled or with nothing to add: back to what is written there, if anything
    private func back() {
        guard backToPaste else { return }
        backToPaste = false
        if !library.pasted.isEmpty { (again, source) = (true, .paste) }
    }

    /// The upload sheet gone: back to the paste sheet; or, an artifact's page that added another, that one opened,
    /// and this page goes (its state with it): the paste sheet comes back there
    private func dismissed() {
        Picked.remove(copies) // sent or not, they aren't needed again
        copies = []
        guard let a = added else { return back() }
        added = nil
        if backToPaste { backToPaste = false; library.pasteAgain = true }
        onAdded(a)
    }

    /// The files, named for the server, then the sheet; a lone file's name is its title
    /// left: what of those picked couldn't be read: said on the sheet (alone, nothing is left to add)
    private func take(title: String = "", ofText: Bool = false, left: String? = nil, _ get: () async throws -> [UploadFile]) async {
        do {
            let files = uploadable(try await get())
            guard !files.isEmpty else { error = left ?? String(localized: "追加できるファイルがありません（. で始まる名前は送りません）"); return }
            let t = defaultTitle(files, pasted: title)
            // One sheet at a time: the picker's goes first; and one up by now, or coming (these were slow to come)
            repeat {
                while !copies.isEmpty || source != nil { try await Task.sleep(for: .milliseconds(400)) }
                try await Task.sleep(for: .milliseconds(400))
            } while !copies.isEmpty || source != nil
            copies = files
            adding = Adding(files: files, title: t, ofText: ofText, left: left)
        } catch {
            self.error = Library.say(error)
        }
    }
}

/// Files picked, copied where this app may read them until they're sent
enum Picked {
    static func dir() throws -> URL {
        let d = FileManager.default.temporaryDirectory.appending(path: "add-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: d, withIntermediateDirectories: true)
        return d
    }

    /// Those the app left, closed (or its page gone) with the sheet up: as it starts, when none is in use
    static func removeLeft() {
        let tmp = FileManager.default.temporaryDirectory
        for f in (try? FileManager.default.contentsOfDirectory(atPath: tmp.path(percentEncoded: false))) ?? [] where f.hasPrefix("add-") {
            try? FileManager.default.removeItem(at: tmp.appending(path: f))
        }
    }

    static func remove(_ files: [UploadFile]) {
        for d in Set(files.map { $0.url.deletingLastPathComponent() }) where d.lastPathComponent.hasPrefix("add-") {
            try? FileManager.default.removeItem(at: d)
        }
    }

    /// What can't be read is left out, said by name: a folder shown as a file (.rtfd), too, which can't be sent as one
    static func files(_ urls: [URL]) throws -> (files: [UploadFile], left: String?) {
        let d = try dir()
        var out: [UploadFile] = [], failed: [String] = [], why: (any Error)?
        for u in urls {
            let ok = u.startAccessingSecurityScopedResource()
            defer { if ok { u.stopAccessingSecurityScopedResource() } }
            let to = d.appending(path: UUID().uuidString)
            do {
                if try u.resourceValues(forKeys: [.isDirectoryKey]).isDirectory == true { throw CocoaError(.fileReadUnknown) }
                try FileManager.default.copyItem(at: u, to: to)
                out.append(UploadFile(url: to, name: u.lastPathComponent))
            } catch {
                failed.append(u.lastPathComponent)
                if why.map(full) != true { why = error }
            }
        }
        return (out, leftOut(failed, why: why))
    }

    /// Photos in a type browsers show, as they are (PNG, GIF, WebP, JPEG; another, HEIC, a JPEG, as the share sheet
    /// sends it), and videos as the system makes them compatible (the page's own choice on iPhone). What can't be read
    /// is left out, said by its place among those picked
    static func photos(_ items: [PhotosPickerItem]) async -> (files: [UploadFile], left: String?) {
        var out: [UploadFile] = [], failed: [Int] = [], why: (any Error)?
        for (i, item) in items.enumerated() {
            let movie = item.supportedContentTypes.contains { $0.conforms(to: .movie) }
            do {
                guard let f = movie ? try await item.loadTransferable(type: Movie.self)?.file : try await item.loadTransferable(type: Photo.self)?.file
                else { throw CocoaError(.fileReadUnknown) }
                out.append(f)
            } catch {
                failed.append(i + 1)
                if why.map(full) != true { why = error }
            }
        }
        return (out, leftOut(failed, why: why))
    }

    /// Images pasted, in a type browsers show (PNG, JPEG, GIF, WebP); another (HEIC) becomes JPEG. What can't be read is
    /// left out, said
    static func images(_ providers: [NSItemProvider]) async -> (files: [UploadFile], left: String?) {
        let d = try? dir()
        var out: [UploadFile] = [], failed: [Int] = [], why: (any Error)?
        for (i, p) in providers.enumerated() {
            let stem = i == 0 ? "image" : "image-\(i + 1)"
            // the first the clipboard offers (its best: a GIF's still PNG comes after it)
            let t = p.registeredContentTypes.lazy.compactMap { r in [UTType.png, .jpeg, .gif, .webP].first { r.conforms(to: $0) } }.first
            var got: (data: Data, ext: String)?
            if let t, let data = try? await p.data(t) { got = (data, t.preferredFilenameExtension ?? "png") }
            else if let data = try? await p.data(.image), let jpeg = UIImage(data: data)?.jpegData(compressionQuality: 0.9) { got = (jpeg, "jpg") }
            do {
                guard let got, let to = d?.appending(path: "\(stem).\(got.ext)") else { throw CocoaError(.fileReadUnknown) }
                try got.data.write(to: to)
                out.append(UploadFile(url: to, name: to.lastPathComponent))
            } catch {
                failed.append(i + 1)
                if why.map(full) != true { why = error }
            }
        }
        return (out, leftOut(failed, why: why))
    }

    static func text(_ text: String, name: String) throws -> UploadFile {
        let to = try dir().appending(path: name)
        try Data(text.utf8).write(to: to)
        return UploadFile(url: to, name: name)
    }

    static func copy(_ received: ReceivedTransferredFile) throws -> UploadFile {
        let to = try dir().appending(path: received.file.lastPathComponent)
        try FileManager.default.copyItem(at: received.file, to: to)
        return UploadFile(url: to, name: received.file.lastPathComponent)
    }

    struct Photo: Transferable {
        let file: UploadFile
        static var transferRepresentation: some TransferRepresentation {
            FileRepresentation(importedContentType: .image) { Photo(file: try image($0.file)) }
        }
    }

    /// A photo picked, as browsers show it: PNG, GIF, WebP and JPEG as they are, named for their type (withoutPlace
    /// knows an image by its name); another (HEIC, RAW, TIFF) a JPEG
    static func image(_ from: URL) throws -> UploadFile {
        guard let src = CGImageSourceCreateWithURL(from as CFURL, nil), let t = CGImageSourceGetType(src).flatMap({ UTType($0 as String) }) else {
            throw CocoaError(.fileReadCorruptFile)
        }
        let d = try dir(), stem = from.deletingPathExtension().lastPathComponent
        if let shown = [UTType.png, .gif, .webP, .jpeg].first(where: { t.conforms(to: $0) }) {
            let ext = UTType(filenameExtension: from.pathExtension)?.conforms(to: shown) == true ? from.pathExtension : shown.preferredFilenameExtension ?? "png"
            let to = d.appending(path: "\(stem).\(ext)")
            try FileManager.default.copyItem(at: from, to: to)
            return UploadFile(url: to, name: to.lastPathComponent)
        }
        let to = d.appending(path: "\(stem).jpg")
        try asJPEG(from, to: to)
        return UploadFile(url: to, name: to.lastPathComponent)
    }

    struct Movie: Transferable {
        let file: UploadFile
        static var transferRepresentation: some TransferRepresentation {
            FileRepresentation(importedContentType: .movie) { Movie(file: try copy($0)) }
        }
    }
}

/// Text copied from Claude or ChatGPT (a page, an SVG, notes), or an image: pasted here, no file app in between
private struct PasteSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(Library.self) private var library // the text is its (add): back to it after an image pasted over it, the upload sheet cancelled, or the app closed
    let done: (Pasted) -> Void
    let images: ([NSItemProvider]) -> Void
    @State private var leaving = false

    private var text: String { get { library.pasted } nonmutating set { library.pasted = newValue } }

    var body: some View {
        let p = Pasted(text, as: library.add.kind) // by hand; else the text tells
        NavigationStack {
            TextEditor(text: Bindable(library).pasted)
                .font(.system(.footnote, design: .monospaced))
                .autocorrectionDisabled()
                .textInputAutocapitalization(.never)
                .padding(.horizontal, 8)
                .overlay(alignment: .topLeading) {
                    if text.isEmpty {
                        Text("ここに貼り付け（HTML、SVG、Markdown、画像）").foregroundStyle(.tertiary).padding(.horizontal, 13).padding(.vertical, 8).allowsHitTesting(false)
                    }
                }
                .safeAreaInset(edge: .top, spacing: 0) { if library.unsentSaveFailed { DraftWarning() } }
                .safeAreaInset(edge: .bottom) {
                    HStack {
                        // The system's paste: what was copied, without iOS asking to allow it
                        PasteButton(supportedContentTypes: [.image, .plainText]) { providers in
                            Task { @MainActor in
                                // An image goes as it is; text with an image of itself (Excel, Word copy both) stays
                                // text: lines of it
                                let s = await withCheckedContinuation { c in
                                    guard let p = providers.first, p.canLoadObject(ofClass: String.self) else { return c.resume(returning: String?.none) }
                                    _ = p.loadObject(ofClass: String.self) { s, _ in c.resume(returning: s) }
                                }
                                let pics = providers.filter { $0.hasItemConformingToTypeIdentifier(UTType.image.identifier) }
                                if !pics.isEmpty && !(s ?? "").contains("\n") { dismiss(); images(pics) } else if let s { text = text.isEmpty ? s : text + "\n" + s } // not over what is there
                            }
                        }
                        .labelStyle(.titleAndIcon)
                        Spacer()
                        if !p.text.isEmpty {
                            Picker("種類", selection: Binding(get: { p.kind }, set: { k in library.write { $0.kind = k } })) {
                                Text(verbatim: "HTML").tag(Pasted.Kind.html)
                                Text(verbatim: "SVG").tag(Pasted.Kind.svg)
                                Text(verbatim: "Markdown").tag(Pasted.Kind.md)
                            }
                        }
                    }
                    .padding(8)
                }
                .navigationTitle("貼り付け")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("やめる") { if text.isEmpty { dismiss() } else { leaving = true } }
                            .confirmationDialog("入力したものを捨てますか？", isPresented: $leaving, titleVisibility: .visible) {
                                Button("捨てる", role: .destructive) { text = ""; library.keepUnsent(); dismiss() }
                            }
                    }
                    ToolbarItem(placement: .confirmationAction) {
                        Button("次へ") { dismiss(); done(p) }.disabled(p.text.isEmpty)
                    }
                }
                .interactiveDismissDisabled(!text.isEmpty)
        }
    }
}

/// What the files become: a new artifact (its title, tags and project), or a new version of the one open.
/// Sending shows how far it got; closing stops it.
private struct UploadSheet: View {
    @Environment(Library.self) private var library
    @Environment(\.dismiss) private var dismiss
    let files: [UploadFile]
    let versionOf: VersionTarget?
    let onAdded: (Artifact) -> Void
    @State private var asVersion: Bool
    @State private var base: Int? // as it opened (the page goes on under it); told of a newer one, that
    @State private var title: String
    @State private var tags = ""
    @State private var project: String
    @State private var progress: Double?
    @State private var sending: Task<Void, Never>?
    @State private var error: String?
    @State private var leaving = false
    @State private var asked = "" // what it asks, as it was asked: the send may end meanwhile
    @State private var key = UploadKey()
    @State private var refused: Set<UploadFile> = [] // whose place can't be taken out: the rest go
    private let given: (title: String, project: String) // as it opened: what is typed since is asked about before it goes

    /// typed: what was typed for these files before, and not added (the app closed)
    init(files: [UploadFile], title: String, versionOf: VersionTarget?, project: String, typed: AddDraft.Typed? = nil, left: String? = nil, onAdded: @escaping (Artifact) -> Void) {
        self.files = files
        self.versionOf = versionOf
        self.onAdded = onAdded
        given = (title, project)
        _error = State(initialValue: left) // what of those picked couldn't be read
        _asVersion = State(initialValue: versionOf != nil)
        _base = State(initialValue: versionOf?.latest.version)
        _title = State(initialValue: typed?.title ?? title)
        _tags = State(initialValue: typed?.tags ?? "")
        _project = State(initialValue: typed?.project ?? project)
    }

    /// What is typed here, to be kept till it is added or thrown away
    private var typed: AddDraft.Typed? {
        title == given.title && project == given.project && tags.isEmpty ? nil : AddDraft.Typed(files: AddDraft.names(files), title: title, tags: tags, project: project)
    }

    /// Added or thrown away. (Nothing typed: what is kept is another file's, let be)
    private func forget() { if typed != nil { library.write { $0.typed = nil } } }

    /// What closing it now asks: with something typed, or several files picked, or on its way
    private var losing: String? {
        askedToClose(sent: sending == nil ? nil : progress ?? 0, changed: title != given.title || project != given.project || !tags.isEmpty || files.count > 1)
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    ForEach(files.prefix(5), id: \.self) {
                        Text($0.name).lineLimit(1).strikethrough(refused.contains($0))
                            .accessibilityValue(refused.contains($0) ? Text("外しました") : Text(verbatim: "")) // the line through it isn't read
                    }
                    if files.count > 5 { Text("ほか \(files.count - 5) 個").foregroundStyle(.secondary) }
                }
                if let v = versionOf {
                    Picker("追加先", selection: $asVersion) {
                        Text("新しい成果物").tag(false)
                        Text("「\(v.title)」の新しい版").tag(true)
                    }
                    .pickerStyle(.inline)
                    .labelsHidden()
                    .disabled(sending != nil)
                }
                if !asVersion {
                    Group { Section {
                        TextField("タイトル", text: $title)
                        TextField("タグ（カンマ区切り）", text: $tags).textInputAutocapitalization(.never)
                        HStack {
                            TextField("プロジェクト（なし）", text: $project).textInputAutocapitalization(.never).autocorrectionDisabled()
                            if !library.projects.isEmpty {
                                Menu {
                                    ForEach(library.projects, id: \.self) { p in Button(p) { project = p } }
                                } label: { Image(systemName: "chevron.up.chevron.down") }
                                .accessibilityLabel(Text("プロジェクトを選ぶ"))
                            }
                        }
                    } }.disabled(sending != nil) // as it was sent
                } else {
                    // a board replaced too: said so
                    (versionOf.flatMap { library.details[$0.id] }.map { Kind(of: $0.at(nil)?.entry ?? "") == .board } ?? false
                        ? Text("新しい版では、ボードもほかのファイルも全部入れ替わります。今の版は版の一覧に残ります。タイトルやタグはそのままです。")
                        : Text("新しい版では、ファイルが全部入れ替わります。タイトルやタグはそのままです。")).font(.footnote).foregroundStyle(.secondary)
                }
                if let progress {
                    ProgressView(value: progress) { Text("送っています…") }
                }
                if let error { Text(error).foregroundStyle(.red) }
                if library.unsentSaveFailed { DraftWarning() }
            }
            .navigationTitle(asVersion ? "新しい版" : "追加")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("やめる") { if let l = losing { (asked, leaving) = (l, true) } else { dismiss() } }
                        .confirmationDialog(asked, isPresented: $leaving, titleVisibility: .visible) {
                            Button(sending == nil ? "捨てる" : "閉じる", role: .destructive) { sending?.cancel(); forget(); library.keepUnsent(); dismiss() }
                        }
                }
                ToolbarItem(placement: .confirmationAction) { Button("追加", action: send).disabled(sending != nil || refused.count == files.count) }
            }
            .interactiveDismissDisabled() // a swipe down lost the files picked, and what was typed
            .onChange(of: typed) { _, t in library.write { $0.typed = t } }
        }
        // Nothing on disappearing: a sheet that comes as the paste sheet goes is told so while it is on the screen (its
        // copies were gone before 追加). It closes by やめる or once added only: AddFlow's dismissed
    }

    private func send() {
        let target: UploadTarget = asVersion && versionOf != nil
            ? .version(of: versionOf!.id, base: base)
            : .new(title: title.trimmingCharacters(in: .whitespaces), tags: EditSheet.tags(tags, was: nil, known: library.facets.tags.map(\.name)) ?? [],
                   project: project.trimmingCharacters(in: .whitespaces))
        error = nil
        progress = 0
        let k = key.key(target)
        sending = Task {
            defer { sending = nil }
            do {
                let a = try await library.upload(files.filter { !refused.contains($0) }, as: target, key: k) { p in Task { @MainActor in progress = p } }
                UINotificationFeedbackGenerator().notificationOccurred(.success) // the sheet goes: felt now
                forget()
                dismiss()
                onAdded(a)
            } catch is CancellationError {
            } catch let e as URLError where e.code == .cancelled {
            } catch let e as PlaceStays { // nothing sent: the next 追加 sends the rest
                refused.insert(e.file)
                progress = nil
                self.error = e.localizedDescription
            } catch let e as APIError where e.status == 409 && asVersion { // another version came: told of it, the next goes after that one
                await library.open(versionOf!.id)
                base = library.details[versionOf!.id]?.version ?? base
                progress = nil
                self.error = String(localized: "最新の版が変わったので、追加していません。もう一度「追加」を押すと、最新の版の次に追加します。")
            } catch {
                key.failed(error)
                progress = nil
                self.error = Library.say(error)
            }
        }
    }
}

/// What is typed in the add sheets and not added yet
struct AddDraft: Codable, Equatable {
    /// The upload sheet's, for the files it was typed for: the files themselves aren't kept, and the same picked again have it
    struct Typed: Codable, Equatable { let files: [String]; let title: String; let tags: String; let project: String }
    var pasted = ""
    var kind: Pasted.Kind? // of the text, picked by hand
    var typed: Typed?

    func typed(for files: [UploadFile]) -> Typed? { typed.flatMap { $0.files == Self.names(files) ? $0 : nil } }

    /// Files as they are told apart: by name and size
    static func names(_ files: [UploadFile]) -> [String] {
        files.map { "\($0.name) \((try? FileManager.default.attributesOfItem(atPath: $0.url.path(percentEncoded: false))[.size] as? Int) ?? 0)" }
    }
}

/// What is changed in an artifact's edit sheet and not saved yet: each field as it was found and as it is now (none: not changed)
struct EditDraft: Codable, Equatable {
    struct Field<Was: Codable & Equatable>: Codable, Equatable { let was: Was; let now: String }
    var title, description, project: Field<String>?
    var tags: Field<[String]>?

    /// nil: nothing is changed. a: as it was found
    init?(_ a: Artifact, title: String, description: String, tags: String, project: String) {
        let field = { (was: String, now: String) in was == now ? nil : Field(was: was, now: now) }
        self.title = field(a.title, title)
        self.description = field(a.description ?? "", description)
        self.project = field(a.project ?? "", project)
        self.tags = (a.tags ?? []).joined(separator: ", ") == tags ? nil : Field(was: a.tags ?? [], now: tags)
        if self.title == nil, self.description == nil, self.project == nil, self.tags == nil { return nil }
    }

    /// The sheet opened again on a, as it is now: a with its tags as they were found, if changed here (so one an agent added
    /// meanwhile isn't one taken off here; the other fields as they are now, or one typed as it was before an agent changed
    /// it wouldn't be sent), what to show, and whether one of them was changed elsewhere meanwhile. nil:
    /// a has it all already
    func on(_ a: Artifact) -> (found: Artifact, draft: EditDraft, newer: Bool)? {
        var f = a, newer = false
        let tagsNow = a.tags ?? []
        for (x, now) in [(title, a.title), (description, a.description ?? ""), (project, a.project ?? "")] {
            if let x, x.now != now, x.was != now { newer = true }
        }
        if let tags, tags.now != tagsNow.joined(separator: ", ") {
            if tags.was != tagsNow { newer = true }
            f.tags = tags.was
        }
        return EditDraft(f, title: title?.now ?? a.title, description: description?.now ?? a.description ?? "", tags: tags?.now ?? tagsNow.joined(separator: ", "),
                         project: project?.now ?? a.project ?? "").map { (f, $0, newer) }
    }
}

/// Title, description, tags and project; only what changed is sent (an agent may change the rest meanwhile)
struct EditSheet: View {
    @Environment(Library.self) private var library
    @Environment(\.dismiss) private var dismiss
    @State private var artifact: Artifact // as it was when the sheet opened: what changed here is told by it, not by a newer one read meanwhile
    @State private var title: String
    @State private var description: String
    @State private var tags: String
    @State private var project: String
    @State private var saving = false
    @State private var asking = false
    @State private var error: String?

    @State private var again: String? // what was changed before is back

    /// draft: what was changed here before, and not saved (the app closed)
    init(artifact: Artifact, draft: EditDraft? = nil) {
        let k = draft?.on(artifact), a = k?.found ?? artifact, d = k?.draft
        _artifact = State(initialValue: a)
        _title = State(initialValue: d?.title?.now ?? a.title)
        _description = State(initialValue: d?.description?.now ?? a.description ?? "")
        _tags = State(initialValue: d?.tags?.now ?? (a.tags ?? []).joined(separator: ", "))
        _project = State(initialValue: d?.project?.now ?? a.project ?? "")
        _again = State(initialValue: k.map { $0.newer ? String(localized: "書きかけの内容を戻しました。その間に、ほかで変更されています") : String(localized: "書きかけの内容を戻しました") })
    }

    private var draft: EditDraft? { EditDraft(artifact, title: title, description: description, tags: tags, project: project) }

    /// Saved or thrown away: gone from the phone at once
    private func leave() {
        library.write(artifact.id) { $0.edit = nil }
        library.keepUnsent()
        dismiss()
    }

    var body: some View {
        NavigationStack {
            Form {
                if let again { Text(again).font(.footnote).foregroundStyle(.secondary) }
                TextField("タイトル", text: $title)
                TextField("説明", text: $description, axis: .vertical).lineLimit(2...8)
                TextField("タグ（カンマ区切り）", text: $tags).textInputAutocapitalization(.never)
                HStack {
                    TextField("プロジェクト（なし）", text: $project).textInputAutocapitalization(.never).autocorrectionDisabled()
                    if !library.projects.isEmpty {
                        Menu {
                            ForEach(library.projects, id: \.self) { p in Button(p) { project = p } }
                        } label: { Image(systemName: "chevron.up.chevron.down") }
                        .accessibilityLabel(Text("プロジェクトを選ぶ"))
                    }
                }
                if let error { Text(error).foregroundStyle(.red) }
                if library.unsentSaveFailed { DraftWarning() }
            }
            .navigationTitle("編集")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("やめる") { if changed { asking = true } else { dismiss() } }
                        .confirmationDialog("変更を捨てますか？", isPresented: $asking, titleVisibility: .visible) {
                            Button("変更を捨てる", role: .destructive) { leave() }
                        }
                }
                ToolbarItem(placement: .confirmationAction) { Button("保存", action: save).disabled(saving) }
            }
            .interactiveDismissDisabled(changed) // a swipe down lost what was written
            .onChange(of: draft, initial: true) { _, d in library.write(artifact.id) { $0.edit = d } } // (at first: what it has all of already goes)
        }
    }

    private var changed: Bool { draft != nil }

    /// The tags to send, typed in the field: none when it is as it opened (split again, a tag with a comma in it would be
    /// two), or says the same tags. One there already in another case is that one, not a second, as on the page (known: all there are)
    nonisolated static func tags(_ text: String, was: [String]?, known: [String] = []) -> [String]? {
        guard text != (was ?? []).joined(separator: ", ") else { return nil }
        var t: [String] = []
        for s in text.split(whereSeparator: { $0 == "," || $0 == "、" }).map({ $0.trimmingCharacters(in: .whitespaces) }) where !s.isEmpty {
            let same = { (x: String) in x.lowercased() == s.lowercased() }
            let tag = was?.contains(s) == true || known.contains(s) ? s : known.first(where: same) ?? s
            if !t.contains(tag), was?.contains(tag) == true || !t.contains(where: same) { t.append(tag) } // two it had already stay two
        }
        return t == was ?? [] ? nil : t
    }

    private func save() {
        let a = artifact
        let t = title.trimmingCharacters(in: .whitespaces), p = project.trimmingCharacters(in: .whitespaces)
        let tg = Self.tags(tags, was: a.tags, known: library.facets.tags.map(\.name)), d = description.trimmingCharacters(in: .whitespacesAndNewlines)
        let sent = draft
        saving = true
        error = nil
        Task {
            defer { saving = false }
            do {
                try await library.edit(a.id, title: t == a.title ? nil : t, description: d == (a.description ?? "") ? nil : d,
                                       tags: tg, tagsWas: a.tags ?? [], project: p == (a.project ?? "") ? nil : p)
                if library.unsent[a.id]?.edit == sent { return leave() }
                // Written on (or this closed meanwhile, and maybe opened again): kept, and told by what is saved now
                (artifact.title, artifact.description, artifact.project) = (t, d, p)
                if let tg { artifact.tags = tg }
            } catch {
                self.error = Library.say(error)
            }
        }
    }
}

extension NSItemProvider {
    /// What it holds as type t (a pasted image)
    nonisolated(nonsending) func data(_ t: UTType) async throws -> Data {
        try await withCheckedThrowingContinuation { c in
            _ = loadDataRepresentation(for: t) { d, e in
                if let d { c.resume(returning: d) } else { c.resume(throwing: e ?? CocoaError(.fileReadUnknown)) }
            }
        }
    }
}
