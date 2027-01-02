import ImageIO
import SwiftUI

/// One artifact: the version picked (the latest unless another is), what it is, and its comments.
struct ArtifactView: View {
    @Environment(Library.self) private var library
    @Environment(Server.self) private var server
    let id: String
    @Binding var place: Place? // where a link led (here, once it's this one's): its version, and its file over it
    var covered = false // the digest's cards over it (the list's, beside it unfolded): not looked at
    let select: (String?) -> Void // another artifact (a related one), or none (this one deleted)
    var upTo: (Seen) -> Void = { _ in } // what 完了 here is up to, as it changes (the digest's card, under its page)
    var carded = false // the digest's card on top: its own 完了, which passes the card, is in the bar below
    @State private var view = ViewState() // the version shown, and why
    @State private var showComments = false
    @State private var deleting: Deleting? // what the dialog asks about, as it was when it opened
    @State private var editing = false
    @State private var asking = false
    @State private var diffing = false
    @State private var talk = AskTalk()
    @State private var playhead = Playhead()
    @State private var pick = BoardPick()
    @State private var held = Held() // while something on its board is in hand
    @State private var add: AddSource?
    @State private var opened: OpenedFile? // the file a link led to, not the version's entry
    @State private var error: String?
    @State private var readNow = "" // the version said read in this look: unread again meanwhile (on another device), it stays so
    @State private var full = false // the page alone on the screen: no bars, no list beside it
    @Environment(\.scenePhase) private var phase

    var body: some View {
        Group {
            if let a = held.of(library.details[id]), let files = library.filesURL, case let s = shown(a), let ver = a.at(s.version) {
                dialogs(sheets(bars(content(a, ver, s, files), a, ver, s), a, ver, s), a)
            } else if let i = library.saved.items.first(where: { $0.artifact == id }), library.detailErrors[id] != nil,
                      let url = library.saved.local(id, i.version) { // away from the Mac: the one saved here
                if Kind(of: i.entry) == .audio { SoundView(url: url, title: i.title, playhead: playhead).id(i.id) } else {
                    VideoView(url: url, playhead: playhead).id(i.id).ignoresSafeArea(edges: .bottom)
                }
            } else if let why = library.detailErrors[id] {
                failed(why)
            } else if let row = library.rows.first(where: { $0.id == id }) { // its picture while it loads, as Content's
                loading(row)
            } else {
                ProgressView()
            }
        }
        .navigationTitle(library.details[id]?.title ?? library.rows.first { $0.id == id }?.title ?? library.saved.items.first { $0.artifact == id }?.title ?? "")
        .navigationBarTitleDisplayMode(.inline)
        // Read apart from this task: SwiftUI cancels it as it starts (opened from the list, with the zoom) and doesn't
        // start it again, which was a spinner for good
        .task { Task { await library.open(id) } }
        .onChange(of: pick.inHand) { _, on in held.set(on, library.details[id]) }
        .onChange(of: library.refreshes) { Task { await library.reopen(id) } }
        .onDisappear {
            talk.stop() // another artifact, or back to the list: no one reads the answer
            if place?.id == id { place = nil } // a link's version never shown (it couldn't be read): not the next time it is opened
        }
    }

    // body's parts, each with its modifiers in the order they apply. Apart: in one expression they were more than
    // Xcode 26's compiler type-checks ("unable to type-check this expression in reasonable time", at any of them)

    private func content(_ a: Artifact, _ ver: VersionInfo, _ s: (version: Int, why: ViewState.Why), _ files: URL) -> some View {
        // The description over the page, as a bar the page scrolls under
        Content(id: a.id, ver: ver, latest: home(a), files: files, title: a.title, playhead: playhead, pick: pick, open: lead, typed: { view.wrote(in: ver.version) }) { newest(a) }
            .environment(\.openURL, OpenURLAction { u in // a board's link to another artifact: as a page's
                guard let other = Row.led(u, from: a.id, files: files, app: library.api.base) else { return .systemAction }
                lead(other)
                return .handled
            })
            .safeAreaBar(edge: .top) { if !full { Header(artifact: a, ver: ver, newest: newer(a, ver, s), select: select) } }
            .onChange(of: ver.version, initial: true) { _, v in view.drew(v) }
            .onChange(of: view.upTo(s, latest: a.version), initial: true) { _, v in upTo(v) }
            .onChange(of: place, initial: true) { _, p in if let p, p.id == id { place = nil; go(p) } }
            .sheet(item: $opened) { OpenedFileSheet(file: $0) }
            .onChange(of: showComments || asking) { _, on in playhead.asked = on }
            .ignoresSafeArea(.keyboard) // the search's keyboard beside it doesn't move the page
            // the latest, shown: read. Not while it isn't looked at (a video playing, locked, the digest over
            // it): the 30 s refresh brings a new version in
            .task(id: "\(a.id)/\(ver.version)/\(library.unread.contains(a.id))/\(looked)") {
                if let v = ViewState.read(ver.version, latest: a.version, looked: looked), readNow != "\(a.id)/\(v)", await library.seen(a.id, version: v) { readNow = "\(a.id)/\(v)" }
            }
            .onChange(of: looked) { readNow = "" }
    }

    /// Opens the latest, when one before it is shown unasked (ViewState.beside)
    private func newer(_ a: Artifact, _ ver: VersionInfo, _ s: (version: Int, why: ViewState.Why)) -> (() -> Void)? {
        view.beside(s, ver, latest: a.version) ? { view.pick(a.version, by: .menu, home: home(a), latest: a.version) } : nil
    }

    private func bars(_ page: some View, _ a: Artifact, _ ver: VersionInfo, _ s: (version: Int, why: ViewState.Why)) -> some View {
        page
            .navigationSubtitle(subtitle(a, ver)) // under the title, as Mail's: the page gets the rest
            .toolbar { toolbar(a, ver, s) }
            .toolbar(full ? .hidden : .automatic, for: .navigationBar)
            .statusBarHidden(full)
            .persistentSystemOverlays(full ? .hidden : .automatic)
            .safeAreaInset(edge: .top, spacing: 0) { // a strip of its own: over the page it covered the page's title
                if full {
                    HStack {
                        if let open = newer(a, ver, s) { NewerVersion(version: a.version, open: open).padding(.leading) }
                        Spacer()
                        Button { withAnimation { full = false } } label: { Label("全画面を終える", systemImage: "xmark").labelStyle(.iconOnly).frame(width: 44, height: 44) } // the system takes the taps in the top 20 pt of a screen with no bar over it (the Duo): its middle is below
                    }
                    .background(.bar)
                }
            }
            .preference(key: FullScreen.self, value: full)
            .overlay(alignment: .bottom) {
                if let f = library.saved.saving["\(a.id)/v\(ver.version)"] {
                    ProgressView(value: f) {
                        Text("オフライン用に保存中").font(.footnote)
                    } currentValueLabel: { Text(f, format: .percent.precision(.fractionLength(0))) }
                    .padding().frame(maxWidth: 360).glassEffect(in: .rect(cornerRadius: 16)).padding()
                }
            }
    }

    private func sheets(_ page: some View, _ a: Artifact, _ ver: VersionInfo, _ s: (version: Int, why: ViewState.Why)) -> some View {
        page
            .sheet(isPresented: $showComments) {
                let board = Kind(of: ver.entry) == .board
                CommentsView(id: a.id, shown: ver.version, playhead: Kind(of: ver.entry).plays ? playhead : nil, target: board ? pick.spot : nil, pick: board ? pick : nil)
            }
            .sheet(isPresented: $asking, onDismiss: { talk.stop() }) { // as the page's panel: closed, claude stops
                AskView(talk: talk, id: a.id, version: ver.version, playhead: Kind(of: ver.entry).plays ? playhead : nil)
                    .onAppear { talk.reset("\(a.id)/\(ver.version)") }
            }
            .sheet(isPresented: $editing) { EditSheet(artifact: a, draft: library.unsent[a.id]?.edit) }
            .sheet(isPresented: $diffing) { DiffView(id: a.id, version: ver.version) }
            .adding($add, versionOf: VersionTarget(id: a.id, title: a.title, latest: view.upTo(s, latest: a.version)), project: a.project) { added in
                if added.id == a.id { view.pick(added.version, by: .menu, home: home(added), latest: added.version) } else { select(added.id) } // its new version (pinned: a page over a draft's board), or a new one
            }
    }

    private func dialogs(_ page: some View, _ a: Artifact) -> some View {
        page
            .confirmationDialog("「\(deleting?.title ?? a.title)」を削除しますか？", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), titleVisibility: .visible, presenting: deleting) { d in
                if d.versions > 1 {
                    Button("この版（v\(d.version)）だけ削除", role: .destructive) { run { try await library.deleteVersion(d.id, d.version) } } // gone, the latest is shown
                }
                Button(d.versions > 1 ? "すべての版を削除" : "削除", role: .destructive) { run { try await library.delete(d.id, latest: d.latest); select(nil) } }
            } message: { d in
                if d.versions > 1 { Text("すべての版を削除したときは、30 日間ゴミ箱に残り、その間は持ち主が設定から戻せます。1 つの版だけの削除は、元に戻せません。公開リンクは使えなくなります。") }
                else { Text("30 日間ゴミ箱に残り、その間は持ち主が設定から戻せます。公開リンクは使えなくなります。") }
            }
            .alert("できませんでした", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {} message: { Text(error ?? "") }
            .feels(nil, error: error)
    }

    private func failed(_ why: String) -> some View {
        ContentUnavailableView {
            Label(why, systemImage: "questionmark.folder")
        } actions: {
            Button("もう一度") { Task { await library.open(id) } }
        }
        .task { // and by itself, till it comes. Not over a video saved here: it would begin again
            while !Task.isCancelled, !library.gone.contains(id) {
                try? await Task.sleep(for: .seconds(5))
                if !Task.isCancelled { await library.open(id) }
            }
        }
    }

    private func loading(_ row: Row) -> some View {
        Cover(id: id, version: row.version, kind: Kind(of: row.entry), picture: row.image != nil)
            .overlay { ProgressView().controlSize(.large).tint(.white).offset(y: 110) }
            // where the page's goes (as page()): under the whole screen, it reached under the list beside it
            // (open), its picture off the middle, then moved there, and the list took its colors (a flicker)
            .ignoresSafeArea(edges: [.bottom, .trailing])
            .accessibilityHidden(true)
    }

    /// Looked at: the app in use, the digest's cards not over it
    private var looked: Bool { phase == .active && !covered }

    private func shown(_ a: Artifact) -> (version: Int, why: ViewState.Why) {
        let plays = a.at(view.drawn).map { Kind(of: $0.entry).plays } ?? false // another's player (a video before a page) isn't its
        return view.shown(home: home(a), versions: a.versions.map(\.version), holding: plays && playhead.holding)
    }

    /// The one shown when none is picked (home), from one picked: a board's older one restored, as its draft; one saved
    private func newest(_ a: Artifact) { view.pick(nil, by: .menu, home: home(a), latest: a.version) }

    private func home(_ a: Artifact) -> Int { ViewState.home(a, board: library.drafts[a.id], ink: library.inkDrafts[a.id]) }

    @ToolbarContentBuilder
    private func toolbar(_ a: Artifact, _ ver: VersionInfo, _ s: (version: Int, why: ViewState.Why)) -> some ToolbarContent {
        if a.versions.count > 1 {
            ToolbarItem(placement: .topBarTrailing) {
                Menu {
                    Picker("版", selection: Binding(get: { ver.version }, set: { view.pick($0, by: .menu, home: home(a), latest: a.version) })) {
                        ForEach(a.versions.reversed()) { v in
                            Text(v.version == a.version ? "v\(v.version)（最新）" : "v\(v.version)")
                                .tag(v.version)
                        }
                    }
                    if a.versions.firstIndex(of: ver) ?? 0 > 0 { // the diff of the one shown: it has one before it
                        Divider()
                        Button { diffing = true } label: { Label("前の版との差分…", systemImage: "plus.forwardslash.minus") }
                    }
                } label: {
                    Text("v\(ver.version)").monospacedDigit()
                }
                .accessibilityLabel(Text("版 v\(ver.version)"))
            }
        }
        if library.ask?.usable == true {
            ToolbarItem(placement: .topBarTrailing) {
                Button { asking = true } label: { Label("AI に聞く", systemImage: "sparkles") }
            }
        }
        if library.isOwner {
            ToolbarItem(placement: .topBarTrailing) {
                Button { showComments = true } label: {
                    Label("コメント", systemImage: a.openComments > 0 ? "text.bubble.fill" : "text.bubble")
                }
                .badge(a.openComments)
            }
        }
        if library.isOwner, !carded { // off the inbox, or back in it: a new version takes a done one back by itself
            let on = a.done == true
            ToolbarItem(placement: .topBarTrailing) {
                Button { run { try await library.markDone(a.id, latest: view.upTo(s, latest: a.version), done: !on) } } label: {
                    Label(on ? "完了を外す" : "完了にする", systemImage: on ? "checkmark.circle.fill" : "checkmark.circle")
                }
            }
        }
        // No more than these five: what doesn't fit on an iPhone the system puts in a menu of its own, and this one in it
        ToolbarItem(placement: .topBarTrailing) {
            Menu {
                if let files = library.filesURL {
                    ShareLink(item: fileURL(files, a.id, ver.version, ver.entry)) { Label("共有", systemImage: "square.and.arrow.up") }
                }
                Button { editing = true } label: { Label("編集", systemImage: "pencil") }
                Menu { AddItems(source: $add) } label: { Label("新しい版を追加", systemImage: "plus.square.on.square") }
                if let u = server.url {
                    Button { openOnTheWeb(URL(string: "#\(a.id)" + (ver.version == a.version ? "" : "/v\(ver.version)"), relativeTo: u) ?? u) } label: {
                        Label("Web で開く", systemImage: "safari")
                    }
                }
                if Kind(of: ver.entry).plays, let files = library.filesURL { // to watch or hear away from the Mac
                    let saved = library.saved
                    if let item = saved.items.first(where: { $0.artifact == a.id && $0.version == ver.version }) {
                        Button(role: .destructive) { saved.remove(item) } label: { Label("オフライン用の保存を削除", systemImage: "arrow.down.circle.dotted") }
                    } else if saved.saving["\(a.id)/v\(ver.version)"] != nil {
                        Button { saved.cancel(a.id, ver.version) } label: { Label("保存をやめる", systemImage: "xmark.circle") }
                    } else {
                        Button {
                            saved.save(a.id, version: ver.version, title: a.title, entry: ver.entry, from: fileURL(files, a.id, ver.version, ver.entry)) { error = $0 }
                        } label: { Label("オフライン用に保存", systemImage: "arrow.down.circle") }
                    }
                }
                if ![.video, .audio, .file].contains(Kind(of: ver.entry)) { // a video has the player's own
                    Button { withAnimation { full = true } } label: { Label("全画面", systemImage: "arrow.up.left.and.arrow.down.right") }
                }
                if library.isOwner, library.keeps {
                    let kept = a.kept == true
                    Button { run { try await library.keep(a.id, !kept) } } label: {
                        Label(kept ? "ストックを外す" : "ストックする", systemImage: kept ? "bookmark.slash" : "bookmark")
                    }
                }
                Button(role: .destructive) { deleting = Deleting(id: a.id, title: a.title, version: ver.version, versions: a.versions.count, latest: view.upTo(s, latest: a.version)) } label: { Label("削除", systemImage: "trash") }
            } label: {
                Label("その他", systemImage: "ellipsis")
            }
        }
    }

    /// A link pressed in it
    private func lead(_ p: Place) {
        place = p
        if p.id != id { select(p.id) }
    }

    /// The version a link says (none: the latest, which follows new ones), and its file. One made since this was read: read first
    private func go(_ p: Place, read: Bool = false) {
        guard let a = library.details[id] else { return }
        if let v = p.version, a.at(v) == nil, !read {
            Task {
                do { try await library.read(id); go(p, read: true) } catch { self.error = Library.say(error) }
            }
            return
        }
        let ver = p.version.flatMap { a.at($0) }
        view.pick(ver?.version, by: .link, home: home(a), latest: a.version)
        if p.version != nil, ver == nil { error = String(localized: "この版はもうありません") }
        else if let f = p.file, let files = library.filesURL, let ver = ver ?? a.at(home(a)), f != ver.entry {
            guard ver.files.contains(f) else { error = String(localized: "このファイルはこの版にありません"); return }
            let u = fileURL(files, id, ver.version, f)
            opened = OpenedFile(url: [.doc, .board, .whiteboard].contains(Kind(of: f)) ? u.appending(queryItems: [URLQueryItem(name: "render", value: nil)]) : u, name: (f as NSString).lastPathComponent)
        }
    }

    private func run(_ f: @escaping () async throws -> Void) {
        Task {
            do { try await f() } catch { self.error = Library.say(error) }
        }
    }
}

/// The artifact and version 削除 was pressed on: a version read meanwhile doesn't change what is deleted
private struct Deleting {
    let id, title: String
    let version, versions: Int
    let latest: Seen
}

/// An artifact shown full screen: the list beside it hides too (RootView)
struct FullScreen: PreferenceKey {
    static let defaultValue = false
    static func reduce(value: inout Bool, nextValue: () -> Bool) { value = value || nextValue() }
}

/// What it is and from where: its kind, version, when, who, its project and tags
private func subtitle(_ a: Artifact, _ ver: VersionInfo) -> String {
    let pics = ver.files.filter { Kind(of: $0) == .image }.count
    let kind = Kind(of: ver.entry)
    var parts = [kind == .image && pics > 1 ? String(localized: "画像 \(pics) 枚") : kind.label, "v\(ver.version)",
                 ver.created.formatted(.relative(presentation: .named))]
    if let by = ver.createdBy { parts.append(ver.bot == true ? String(localized: "\(by)（ボット）") : by) }
    if let p = a.project { parts.append(p) }
    if a.shelf != .inbox { parts.append(a.shelf.label) }
    parts += (a.tags ?? []).map { "#\($0)" }
    return parts.joined(separator: " · ")
}

/// Beside a version that stays as a newer one came
private struct NewerVersion: View {
    let version: Int
    let open: () -> Void

    var body: some View {
        HStack {
            Text("新しい版 v\(version) が出ています").font(.footnote).foregroundStyle(Color.accentColor)
            Button("開く", action: open).font(.footnote).buttonStyle(.bordered).buttonBorderShape(.capsule)
        }
    }
}

/// Over the page, when it has them: its description (two lines; a tap shows all) and the artifacts related to it.
private struct Header: View {
    @Environment(Library.self) private var library
    let artifact: Artifact
    let ver: VersionInfo
    let newest: (() -> Void)? // opens the latest, when one before it is shown unasked (ViewState.beside)
    let select: (String?) -> Void
    @State private var expanded = false

    var body: some View {
        let a = artifact
        // Related both ways, as the server finds them: those it names, and those naming it
        let related = library.related[a.id] ?? []
        let d = a.description?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let note = ver.changeNote ?? ""
        if !d.isEmpty || !related.isEmpty || !note.isEmpty || newest != nil {
            VStack(alignment: .leading, spacing: 6) {
                if let newest {
                    NewerVersion(version: a.version, open: newest)
                }
                if !d.isEmpty {
                    Text(d).font(.footnote).foregroundStyle(.secondary).lineLimit(expanded ? nil : 2)
                        .onTapGesture { withAnimation { expanded.toggle() } }
                }
                if !note.isEmpty {
                    Text("この版の変更：\(note)").font(.footnote).foregroundStyle(.secondary)
                        .textSelection(.enabled)
                }
                if !related.isEmpty {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack {
                            Text("関連").font(.caption).foregroundStyle(.secondary)
                            ForEach(related) { r in
                                Button(r.title) { select(r.id) }.font(.caption).buttonStyle(.bordered).buttonBorderShape(.capsule)
                            }
                        }
                    }
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal).padding(.vertical, 8)
            .background(.bar)
        }
    }
}

/// The version's entry, shown as its kind is: a page or notes in a web view (the files host's own sandbox),
/// a video in the system player (picture in picture), photos one under another.
private struct Content: View {
    @Environment(Library.self) private var library
    let id: String
    let ver: VersionInfo
    let latest: Int
    let files: URL
    let title: String
    let playhead: Playhead
    let pick: BoardPick
    let open: (Place) -> Void // where a link in the page led
    let typed: () -> Void // something was written in the page
    let toLatest: () -> Void // the latest version picked (a board's older one restored, as its draft)
    @State private var covered = EdgeInsets() // the side column and the bottom, over a page that runs under them
    @State private var drawn = false // the page loaded (or took long): its picture over it till then

    var body: some View {
        let url = fileURL(files, id, ver.version, ver.entry)
        switch Kind(of: ver.entry) {
        case .html, .pdf:
            page(url) // to the screen's edges beside and below (as Kindle): under the side column's buttons
        case .doc: // the server's script-free rendering
            page(url.appending(queryItems: [URLQueryItem(name: "render", value: nil)]))
        case .board:
            BoardView(id: id, ver: ver, latest: latest, files: files, pick: pick, toLatest: toLatest)
        case .whiteboard:
            WhiteboardView(id: id, ver: ver, latest: latest, toLatest: toLatest)
        case .audio:
            SoundView(url: library.saved.local(id, ver.version) ?? url, title: title, playhead: playhead,
                      script: scriptFile(ver.files, of: ver.entry).map { fileURL(files, id, ver.version, $0) }).id("\(id)/\(ver.version)")
        case .video where !others.isEmpty:
            Photos(urls: others.filter { Kind(of: $0) == .image }.map { fileURL(files, id, ver.version, $0) },
                   films: [library.saved.local(id, ver.version) ?? url] + others.filter { Kind(of: $0) == .video }.map { fileURL(files, id, ver.version, $0) }, playhead: playhead)
                .id("\(id)/\(ver.version)")
        case .video:
            VideoView(url: library.saved.local(id, ver.version) ?? url, playhead: playhead).id("\(id)/\(ver.version)") // saved here: from the phone
                .ignoresSafeArea(edges: .bottom) // under the bars the buttons would cover the picture
        case .image where ver.entry.lowercased().hasSuffix(".svg"):
            page(url)
        case .image:
            Photos(urls: ver.files.filter { Kind(of: $0) == .image && !$0.lowercased().hasSuffix(".svg") }
                .sorted(by: byStem)
                .map { fileURL(files, id, ver.version, $0) })
        case .file:
            ContentUnavailableView {
                Label(ver.entry, systemImage: Kind.file.symbol)
            } actions: {
                ShareLink(item: url) { Text("開く・共有") }
            }
        }
    }
}

extension Content {
    /// Photos and videos that came with the version's video: under it, as it is only one of them (its poster isn't)
    var others: [String] {
        ver.files.filter {
            $0 != ver.entry && (Kind(of: $0) == .video || Kind(of: $0) == .image && !$0.lowercased().hasSuffix(".svg")
                && $0.wholeMatch(of: /(poster|thumb|thumbnail|cover)\.[^\/]+/.ignoresCase()) == nil)
        }.sorted(by: byStem)
    }

    func page(_ url: URL) -> some View {
        WebView(url: url, covered: covered, loaded: { withAnimation(.easeOut(duration: 0.25)) { drawn = true } },
                leads: { Row.led($0, from: id, files: files, app: library.api.base) }, open: open, typed: typed)
            .overlay {
                // Not a black page while it loads: the picture the card or the list showed, the page fading in over it
                if !drawn {
                    Cover(id: id, version: ver.version, kind: Kind(of: ver.entry), picture: false)
                        .overlay { ProgressView().controlSize(.large).tint(.white).offset(y: 110) }
                        .transition(.opacity)
                        .accessibilityHidden(true)
                }
            }
            .ignoresSafeArea(edges: [.bottom, .trailing]) // from under the bars (WebKit won't keep a page's top below them)
            .onGeometryChange(for: EdgeInsets.self) { $0.safeAreaInsets } action: { covered = $0 }
            .task { // a slow page (big images): shown as it comes in, after a moment
                try? await Task.sleep(for: .seconds(4))
                withAnimation(.easeOut(duration: 0.25)) { drawn = true }
            }
    }
}

/// Photos uploaded together: all of them, in order. A tap or a pinch shows one full screen, to zoom.
private struct Photos: View {
    let urls: [URL]
    var films: [URL] = [] // videos over them, the first the version's entry
    var playhead = Playhead()
    @State private var open: URL?

    var body: some View {
        ScrollView {
            ForEach(films.indices, id: \.self) { i in
                VideoView(url: films[i], playhead: playhead, lead: i == 0)
                    .containerRelativeFrame(.vertical) { h, _ in h * 0.6 }
            }
            LazyVStack(spacing: 8) {
                ForEach(urls, id: \.self) { u in
                    CachedImage(url: u) { phase in
                        if let image = phase.image {
                            image.resizable().scaledToFit()
                                .contentShape(Rectangle())
                                .onTapGesture { open = u }
                                .simultaneousGesture(MagnifyGesture().onChanged { if $0.magnification > 1.1 { open = u } })
                                .accessibilityLabel(Text(verbatim: u.lastPathComponent))
                                .accessibilityAddTraits(.isButton)
                        } else if phase.error != nil {
                            Link(u.lastPathComponent, destination: u).padding()
                        } else {
                            ProgressView().frame(height: 200)
                        }
                    }
                }
            }
            .padding(.vertical, 8)
        }
        .fullScreenCover(isPresented: Binding { open != nil } set: { if !$0 { open = nil } }) {
            if let open { PhotoPager(urls: urls, page: open) }
        }
    }
}

/// The photos full screen, one at a time as in Photos: swipe for the next, pinch or double-tap to zoom
struct PhotoPager: View {
    let urls: [URL]
    @State var page: URL
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        TabView(selection: $page) {
            ForEach(urls, id: \.self) { ZoomPhoto(url: $0).ignoresSafeArea().tag($0) }
        }
        .tabViewStyle(.page(indexDisplayMode: urls.count > 1 ? .automatic : .never))
        .background(.black)
        .ignoresSafeArea()
        .overlay(alignment: .topTrailing) {
            Button("閉じる", systemImage: "xmark") { dismiss() }
                .labelStyle(.iconOnly)
                .buttonStyle(.glass)
                .padding()
        }
    }
}

/// One photo, loaded here (the zoom view takes a UIImage); a page swiped away stops loading
struct ZoomPhoto: View {
    let url: URL
    @State private var image: UIImage?
    @State private var failed = false

    var body: some View {
        Group {
            if let image {
                ZoomImage(image: image)
            } else if failed {
                ContentUnavailableView("読み込めませんでした", systemImage: "photo")
            } else {
                ProgressView().tint(.white)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .task(id: url) {
            while !Task.isCancelled {
                if let (data, _) = try? await URLSession.images.data(from: url) {
                    image = Self.image(data)
                    failed = image == nil
                    return
                }
                failed = !Task.isCancelled
                try? await Task.sleep(for: .seconds(10)) // not reached: again while it is shown
            }
        }
    }

    /// 4096 pixels on its long side at most: enough to zoom into, and a huge picture (anyone who publishes can send
    /// one) doesn't take all of the phone's memory, as the whole of it decoded would
    nonisolated static func image(_ data: Data) -> UIImage? {
        let opts = [kCGImageSourceCreateThumbnailFromImageAlways: true, kCGImageSourceThumbnailMaxPixelSize: 4096,
                    kCGImageSourceCreateThumbnailWithTransform: true] as CFDictionary
        guard let src = CGImageSourceCreateWithData(data as CFData, nil), let cg = CGImageSourceCreateThumbnailAtIndex(src, 0, opts) else { return nil }
        return UIImage(cgImage: cg)
    }
}
