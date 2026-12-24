import PhotosUI
import SwiftUI

/// The owner's comments on an artifact, for their agent to address: open ones first, marked done or deleted
/// with a swipe, written for the version shown.
struct CommentsView: View {
    @Environment(Library.self) private var library
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    let id: String
    let shown: Int
    let playhead: Playhead? // a video's: a comment says which scene it's about
    var target: CommentSpot? = nil // a board's node or edge selected: the comment is about it (till 指定をやめる)
    var pick: BoardPick? = nil // the board's: a comment's node or edge named, and shown there
    @State private var dropped = false
    @Environment(\.scenePhase) private var phase
    @State private var delivery: CommentDelivery?
    @State private var deliveryFailed = false
    @State private var deliverySequence = 0
    private var text: String { library.unsent[id]?.text ?? "" } // what is written: the library's, kept till it is sent
    private var pics: [Pic] { library.unsent[id]?.pics ?? [] }
    @State private var picked: [PhotosPickerItem] = []
    private var reading: Int { library.adding[id] ?? 0 } // pictures on their way: a photo may still come from iCloud
    private final class Here { var gone = false }
    @State private var here = Here() // closed: what goes wrong then is said without this sheet
    @State private var canPaste = false
    @State private var viewed: Viewed?
    private var sending: Bool { library.sending.contains(id) }
    @State private var error: String?
    @State private var deleting: Comment? // asked first: a full swipe deleted it at once
    @State private var sent: LocalizedStringKey?
    @State private var feel: Feel?
    @FocusState private var typing: Bool

    var body: some View {
        let all = library.details[id]?.comments ?? []
        let open = all.filter(\.isOpen), done = all.filter { !$0.isOpen }
        NavigationStack {
            List {
                Section {
                    Text("次の版への要望を書いておけます。あなたのエージェント（Claude Code など）に頼むと、ArtiTail の MCP で読んで直し、対応した版がここに出ます。")
                        .font(.footnote).foregroundStyle(.secondary)
                    if !open.isEmpty {
                        // To the owner's agent waiting in wait_for_comments: the comments, nothing to paste
                        Button {
                            run {
                                let waiting = try await library.sendToAgent(id)
                                await readDelivery()
                                feel = Feel(waiting ? .success : .warning)
                                sent = waiting
                                    ? "待っているエージェントに送りました。"
                                    : "この成果物を受け取るエージェントは、まだ待っていません。待ちはじめたら渡ります。"
                            }
                        } label: { Label("待っているエージェントに送る", systemImage: "paperplane") }
                        // As the page: only the id goes (the agent reads the comments itself); the sheet also copies
                        let ask = String(localized: "ArtiTail の成果物 \(id) の未対応のコメントを get_artifact で読み、反映した次の版を publish_artifact で出してください（id を付け、resolves に対応したコメントの id を入れる）。")
                        if let u = grokURL(ask) {
                            Link(destination: u) { Label("Grok Bot に頼む", systemImage: "arrow.up.forward.app") }
                        } else if by("muse"), !ProcessInfo.processInfo.isiOSAppOnMac, let u = URL(string: "hatch://") {
                            // Muse's app takes no text: it's copied, to paste there (there's no Muse for the Mac)
                            Button {
                                UIPasteboard.general.string = ask
                                openURL(u)
                            } label: { Label("頼む文をコピーして Muse を開く", systemImage: "arrow.up.forward.app") }
                        }
                        ShareLink(item: ask) { Label("エージェントに頼む文を送る", systemImage: "square.and.arrow.up") } // to any other agent
                    }
                }
                if deliveryFailed, !open.isEmpty { // none open: nothing to deliver
                    Section { Text("配信状況を取得できません").foregroundStyle(.secondary) }
                } else if let delivery, open.contains(where: delivery.includes) {
                    Section {
                        VStack(alignment: .leading, spacing: 4) {
                            Text(delivery.queued ? "待機中" : "配信済み").font(.subheadline)
                            Text(delivery.dispatchedAt ?? delivery.sentAt, format: .dateTime.month().day().hour().minute()).font(.caption).foregroundStyle(.secondary)
                            if !delivery.queued { Text("受領・着手は未確認です。").font(.caption).foregroundStyle(.secondary) }
                        }
                    }
                }
                if !open.isEmpty { Section("未対応 \(open.count)") { ForEach(open) { row($0) } } }
                if !done.isEmpty { Section("対応済み \(done.count)") { ForEach(done) { row($0) } } }
            }
            .safeAreaBar(edge: .bottom) {
                VStack(spacing: 0) {
                    if library.unsentSaveFailed { DraftWarning() }
                    compose
                }
            }
            .navigationTitle("コメント")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("閉じる") { dismiss() } } }
            .confirmationDialog("このコメントを削除しますか？", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), titleVisibility: .visible, presenting: deleting) { c in
                Button("削除", role: .destructive) { run { try await library.deleteComment(id, comment: c.id) } }
            } message: { _ in Text("元に戻せません。") }
            .alert("送りました", isPresented: Binding(get: { sent != nil }, set: { if !$0 { sent = nil } })) {} message: { Text(sent ?? "") }
            .alert("できませんでした", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {} message: { Text(error ?? "") }
            .feels(feel, error: error)
            .fullScreenCover(item: $viewed) { PhotoPager(urls: $0.urls, page: $0.id) }
        }
        .onChange(of: picked) { _, items in
            guard !items.isEmpty else { return }
            picked = []
            attach(items.count) { try await items[$0].loadTransferable(type: Data.self) }
        }
        .onAppear { here.gone = false }
        .onDisappear { here.gone = true }
        .onReceive(NotificationCenter.default.publisher(for: UIPasteboard.changedNotification)) { _ in canPaste = UIPasteboard.general.hasImages }
        .onChange(of: phase, initial: true) { canPaste = UIPasteboard.general.hasImages } // copied in another app
        .task(id: phase == .active) {
            guard phase == .active else { return }
            repeat {
                await readDelivery()
                try? await Task.sleep(for: .seconds(5))
            } while !Task.isCancelled
        }
        .presentationDetents([.medium, .large])
        .presentationBackground(Color(uiColor: .systemGroupedBackground)) // glass let the page show through the comments
    }

    /// A late read cannot overwrite the status fetched after sending again. Failed reads remove stale status.
    private func readDelivery() async {
        deliverySequence += 1
        let sequence = deliverySequence
        do {
            let next = try await library.api.commentDelivery(id)
            guard sequence == deliverySequence, !Task.isCancelled else { return }
            delivery = next
            deliveryFailed = false
        } catch {
            guard sequence == deliverySequence, !Task.isCancelled else { return }
            delivery = nil
            deliveryFailed = true
        }
    }

    /// A bot whose name starts so published a version
    private func by(_ bot: String) -> Bool {
        (library.details[id]?.versions ?? []).contains { $0.bot == true && $0.createdBy?.hasPrefix(bot) == true }
    }

    /// Grok Bot's app opened on its chat with the request typed in (not sent), when a Grok bot published a version
    private func grokURL(_ text: String) -> URL? {
        guard by("grokbot") else { return nil }
        var c = URLComponents(string: "grokbot://app/v1/prompt")
        c?.queryItems = [URLQueryItem(name: "text", value: text)]
        return c?.url
    }

    private func row(_ c: Comment) -> some View {
        HStack(alignment: c.text.isEmpty ? .top : .firstTextBaseline, spacing: 12) {
            // As Reminders: the circle marks it done (and back)
            Button { toggle(c) } label: {
                Image(systemName: c.isOpen ? "circle" : "checkmark.circle.fill")
                    .font(.title3)
                    .foregroundStyle(c.isOpen ? AnyShapeStyle(.secondary) : AnyShapeStyle(.tint))
            }
            .buttonStyle(.borderless)
            .accessibilityLabel(Text(c.isOpen ? "対応済みにする" : "未対応に戻す"))
            VStack(alignment: .leading, spacing: 6) {
                if !c.text.isEmpty { Text(c.text).foregroundStyle(c.isOpen ? .primary : .secondary) }
                if (c.images ?? 0) > 0 { thumbs(library.api.imageURLs(id, c)) }
                CommentFacts(c: c, spot: c.spot.map(name), sent: delivery.flatMap { $0.includes(c) ? String(localized: $0.queued ? "待機中" : "配信済み") : nil }) {
                    if let s = c.spot, pick?.show?(s) == true { dismiss() } else { error = String(localized: "いまのボードにはありません") }
                }
                if c.byHand != true, let v = c.doneIn, let note = library.details[id]?.at(v)?.changeNote, !note.isEmpty {
                    Text("v\(v) の変更説明：\(note)").font(.caption).foregroundStyle(.secondary)
                }
            }
        }
        .padding(.vertical, 2)
        .contextMenu { // the same as the swipes, for one who doesn't know them
            Button { toggle(c) } label: {
                c.isOpen ? Label("対応済みにする", systemImage: "checkmark") : Label("未対応に戻す", systemImage: "arrow.uturn.backward")
            }
            Button(role: .destructive) { deleting = c } label: { Label("削除", systemImage: "trash") }
        }
        .swipeActions(edge: .trailing, allowsFullSwipe: false) { // not destructive: the row would go before the answer
            Button { deleting = c } label: { Label("削除", systemImage: "trash") }.tint(.red)
        }
        .swipeActions(edge: .leading) {
            Button { toggle(c) } label: {
                c.isOpen ? Label("対応済みにする", systemImage: "checkmark") : Label("未対応に戻す", systemImage: "arrow.uturn.backward")
            }
            .tint(c.isOpen ? .filledGreen : .filled)
        }
    }

    /// Done (felt as a success), or open again
    private func toggle(_ c: Comment) {
        run {
            try await library.setDone(id, comment: c.id, done: c.isOpen)
            feel = Feel(c.isOpen ? .success : .selection)
        }
    }

    /// A comment's node or edge, as the board drawn has it
    private func name(_ s: CommentSpot) -> String {
        if let n = pick?.board?.name(s) { return n }
        if case .edge = s { return String(localized: "線") }
        return String(localized: "ボードの要素")
    }


    /// What the comment is about: the node or edge selected, or the version, the moment, the node it was begun on. A node
    /// the board drawn no longer has is let go, but not one's sent already (as it was, or it is another comment)
    private func about(_ u: Unsent) -> CommentAbout {
        var to = u.about(shown: shown, versions: library.details[id]?.versions.map(\.version) ?? [], now: playhead?.seconds, selected: dropped ? nil : target)
        if u.cid == nil, to.version == shown, let s = to.spot, let b = pick?.board, b.name(s) == nil { to.spot = nil }
        return to
    }
    private var about: CommentAbout { about(library.unsent[id] ?? Unsent()) }

    /// The comment changed, and what it is about kept with it
    private func write(_ f: (inout Unsent) -> Void) {
        library.write(id) {
            f(&$0)
            $0.on = about($0)
        }
    }

    private var compose: some View {
        VStack(alignment: .leading, spacing: 4) {
            let to = about
            if to.version == shown, let s = to.spot {
                HStack(spacing: 8) {
                    Text("\(name(s)) へのコメントになります").lineLimit(1)
                    Button("指定をやめる") { dropped = true; library.write(id) { $0.on?.spot = nil } }.buttonStyle(.borderless)
                }
                .font(.caption).foregroundStyle(.secondary).padding(.horizontal)
            } else if library.unsent[id]?.on != nil, let begun = to.begun(shown: shown, now: playhead?.seconds) {
                HStack(spacing: 8) { // a new version came, or it plays on: said, and it can be made now's
                    Text("書きはじめた \(begun) へのコメントになります").lineLimit(2)
                    Button("いま見ているところにする") { write { $0.on = nil } }.buttonStyle(.borderless)
                }
                .font(.caption).foregroundStyle(.secondary).padding(.horizontal)
            }
            if !pics.isEmpty || reading > 0 || canPaste { strip }
            composeBar
        }
    }

    /// A comment's pictures; one tapped is shown full screen, the others a swipe away
    private func thumbs(_ urls: [URL]) -> some View {
        HStack(spacing: 8) {
            ForEach(Array(urls.enumerated()), id: \.element) { i, u in
                Button { viewed = Viewed(id: u, urls: urls) } label: {
                    CachedImage(url: u) { phase in
                        if let image = phase.image { image.resizable().scaledToFill() } else { Rectangle().fill(.fill.tertiary) }
                    }
                    .frame(width: 56, height: 56).clipShape(.rect(cornerRadius: 8))
                }
                .buttonStyle(.borderless)
                .accessibilityLabel(Text("画像 \(i + 1)"))
                .accessibilityHint(Text("大きく見る"))
            }
        }
    }

    /// The pictures of the comment being written, each taken off by its ×, and the system's paste while a picture is copied
    private var strip: some View {
        ScrollView(.horizontal) {
            HStack(spacing: 10) {
                ForEach(Array(pics.enumerated()), id: \.element.id) { i, p in
                    Image(uiImage: p.image).resizable().scaledToFill()
                        .frame(width: 56, height: 56).clipShape(.rect(cornerRadius: 8))
                        .accessibilityLabel(Text("画像 \(i + 1)"))
                        .overlay(alignment: .topTrailing) {
                            Button { write { $0.pics.removeAll { $0.id == p.id } } } label: {
                                Image(systemName: "xmark.circle.fill").font(.title3).symbolRenderingMode(.palette).foregroundStyle(.white, .black.opacity(0.6))
                                    .frame(width: 32, height: 32).contentShape(.rect)
                            }
                            .offset(x: 8, y: -8)
                            .accessibilityLabel(Text("画像 \(i + 1) を外す"))
                        }
                        .opacity(sending ? 0.5 : 1)
                }
                if reading > 0 || sending && !pics.isEmpty { ProgressView().frame(width: 40, height: 56) }
                if canPaste, pics.count + reading < Pic.most {
                    PasteButton(supportedContentTypes: [.image]) { providers in
                        nonisolated(unsafe) let ps = providers // handed over: the paste button doesn't touch them again
                        attach(ps.count) { try await ps[$0].data(.image) }
                    }
                    .labelStyle(.titleAndIcon).buttonBorderShape(.capsule)
                }
            }
            .padding(.horizontal).padding(.top, 8)
        }
        .scrollIndicators(.hidden)
        .disabled(sending)
    }

    /// Reads n pictures and puts them on the comment, made small; one that can't be read, or is past the most, is said
    private func attach(_ n: Int, _ read: @escaping (Int) async throws -> Data?) {
        let room = max(0, Pic.most - pics.count - reading), take = min(n, room)
        if n > room { error = String(localized: "1 つのコメントに付けられる画像は \(Pic.most) 枚までです") }
        library.adding[id, default: 0] += take
        Task {
            for i in 0..<take {
                if let d = try? await read(i), let p = await Pic.make(d) { write { $0.pics.append(p) } } else { error = String(localized: "この画像は付けられません") }
                library.adding[id, default: 1] -= 1
            }
        }
    }

    private var composeBar: some View {
        ComposeBar(text: Binding { text } set: { t in write { $0.text = t } }, prompt: Text("v\(shown) へのコメント（次の版への要望）"), lines: 3...6) {
            VStack(spacing: 8) {
                PhotosPicker(selection: $picked, maxSelectionCount: max(1, Pic.most - pics.count - reading), matching: .images) {
                    Image(systemName: "photo").font(.body).frame(width: 26, height: 26)
                }
                .buttonStyle(.glass).buttonBorderShape(.circle)
                .disabled(sending || pics.count + reading >= Pic.most)
                .accessibilityLabel(Text("画像を付ける"))
                RoundButton(symbol: "arrow.up", label: "送る") {
                    let to = about
                    Task {
                        do {
                            try await library.sendComment(id, about: to)
                            feel = Feel(.impact(weight: .light))
                        } catch {
                            if here.gone { library.unsentWhy = Library.say(error) } else { self.error = Library.say(error) }
                        }
                    }
                }
                .disabled(sending || reading > 0 || pics.isEmpty && text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
        }
        .focused($typing)
        .onChange(of: typing) { if typing { playhead?.player?.pause() } } // as the page: the moment it is about stays
    }

    private func run(_ f: @escaping () async throws -> Void) {
        Task {
            do { try await f() } catch { self.error = Library.say(error) }
        }
    }
}

/// The pictures of a comment, shown full screen from one of them
private struct Viewed: Identifiable {
    let id: URL
    let urls: [URL]
}

/// The version a comment is about, its video's moment, or its board's node or edge
struct CommentAbout: Codable, Equatable {
    var version: Int
    var at: Double?
    var spot: CommentSpot?

    /// Which it was begun on, where that isn't what is shown now
    func begun(shown: Int, now: Double?) -> String? {
        let old = version != shown, moved = at.map { old || Int($0) != Int(now ?? $0) } ?? false
        let parts = (old ? ["v\(version)"] : []) + (moved ? [mmss(at ?? 0)] : [])
        return parts.isEmpty ? nil : parts.joined(separator: " ")
    }
}

/// What is written on an artifact and not sent: a comment, its pictures, a question to AI, what is changed in its edit sheet
struct Unsent: Codable {
    var text = ""
    var pics: [Pic] = []
    var question = ""
    /// The question sent, till a word of its answer comes: the app closed meanwhile, it is the question again
    var asked: String?
    /// What the comment is about, from when it was begun
    var on: CommentAbout?
    /// Sent, and no answer heard yet: its own id (8 hex), to be sent again with it (the server adds it once)
    var cid: String?
    /// Sent with no id (to a server before v0.107, or by v0.106), and no answer heard yet: the comments there were before it
    var tried: [String]?
    var edit: EditDraft?
    var isEmpty: Bool { text.isEmpty && pics.isEmpty && question.isEmpty && asked == nil && edit == nil }

    init() {}

    /// What it is about if sent now, on version shown (now: its video's moment): what is selected there, or what it was
    /// begun on, if that version is still there (or it was sent, its answer not heard: the server may have it)
    func about(shown: Int, versions: [Int], now: Double?, selected: CommentSpot? = nil) -> CommentAbout {
        if cid != nil, let on, on.version > 0, selected == nil || selected == on.spot { return on } // sent again: as it was sent, its moment (or none) too
        if let selected, cid == nil || on?.spot != selected { return CommentAbout(version: shown, spot: selected) } // sent again on it: as it was
        if let on, on.version > 0, on.version != shown { return versions.contains(on.version) ? on : CommentAbout(version: shown, at: now) }
        return CommentAbout(version: shown, at: on?.at ?? now, spot: on?.spot)
    }

    private enum Old: String, CodingKey { case at, spot }

    // Each read for itself: a picture that can't be takes none of the words with it
    init(from d: any Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        text = (try? c.decode(String.self, forKey: .text)) ?? ""
        pics = ((try? c.decode([Readable<Pic>].self, forKey: .pics)) ?? []).compactMap(\.read)
        question = (try? c.decode(String.self, forKey: .question)) ?? ""
        asked = try? c.decode(String.self, forKey: .asked)
        on = try? c.decode(CommentAbout.self, forKey: .on)
        if on == nil, let o = try? d.container(keyedBy: Old.self) { // an older app's, which kept no version (0: the one shown)
            let at = try? o.decode(Double.self, forKey: .at), spot = try? o.decode(CommentSpot.self, forKey: .spot)
            if at != nil || spot != nil { on = CommentAbout(version: 0, at: at, spot: spot) }
        }
        cid = try? c.decode(String.self, forKey: .cid)
        tried = try? c.decode([String].self, forKey: .tried)
        edit = try? c.decode(EditDraft.self, forKey: .edit)
    }
}

/// A picture for the comment being written
struct Pic: Identifiable, Codable {
    static let most = 4
    let id: UUID
    let jpeg: Data
    let image: UIImage

    init(jpeg: Data, image: UIImage) {
        id = UUID()
        self.jpeg = jpeg
        self.image = image
    }

    // Kept on the phone as its JPEG
    init(from d: any Decoder) throws {
        let jpeg = try d.singleValueContainer().decode(Data.self)
        guard let image = UIImage(data: jpeg) else { throw CocoaError(.fileReadCorruptFile) } // decoded when drawn, not as the app opens
        self.init(jpeg: jpeg, image: image)
    }

    func encode(to e: any Encoder) throws {
        var c = e.singleValueContainer()
        try c.encode(jpeg)
    }

    /// JPEG, which every agent's model reads, 1600 pixels on its long side at most and under 1 MB (the server takes 1.5)
    @concurrent static func make(_ data: Data) async -> Pic? {
        for (side, quality) in [(1600, 0.8), (1100, 0.7), (1100, 0.4)] {
            guard let jpeg = shrink(data, side: side, quality: quality) else { return nil }
            if jpeg.count < 1_000_000, let small = shrink(jpeg, side: 200).flatMap(UIImage.init(data:)) { return Pic(jpeg: jpeg, image: small) }
        }
        return nil
    }
}

/// What a comment is on and where it stands, on one line, or the time on the next; one under another where they don't
/// fit (large text)
struct CommentFacts: View {
    @ScaledMetric(relativeTo: .caption) private var short = 90.0 // room for a name's first words
    let c: Comment
    let spot: String? // the board's node or edge, by its name
    let sent: String?
    let show: () -> Void

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 6) { chips; Spacer(minLength: 0); time }
            VStack(alignment: .leading, spacing: 4) { HStack(spacing: 6) { chips }; time }
            VStack(alignment: .leading, spacing: 4) { chips; time }
        }
        .font(.caption).foregroundStyle(.secondary)
    }

    @ViewBuilder private var chips: some View {
        chip("v\(c.version)")
        if let at = c.at { chip(Duration.seconds(at).formatted(.time(pattern: .minuteSecond))) }
        if let spot {
            Button(action: show) { chip(spot).foregroundStyle(.tint) }
                .buttonStyle(.borderless)
                .frame(idealWidth: short, alignment: .leading).layoutPriority(-1) // a long name gives way, down to this
                .accessibilityHint(Text("ボードで見る"))
        }
        if let d = c.doneIn { chip(c.byHand == true ? String(localized: "対応済み") : String(localized: "v\(d) で対応")) }
        if let sent { chip(sent) }
    }

    private var time: some View { Text(c.created, format: .relative(presentation: .named, unitsStyle: .narrow)).monospacedDigit().lineLimit(1) }

    private func chip(_ s: String) -> some View {
        Text(s).lineLimit(1).padding(.horizontal, 7).padding(.vertical, 1).background(.fill.tertiary, in: Capsule())
    }
}
