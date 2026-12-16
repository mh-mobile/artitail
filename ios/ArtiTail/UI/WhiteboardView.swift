import SwiftUI

/// A whiteboard (an artifact whose entry is .ink): its strokes, moved with a finger, zoomed with two, a double tap to
/// see all. On the latest version 編集 draws on it (InkEditor); 完了 saves a new version of the one it was read from,
/// merged by stroke with one saved meanwhile when nothing is touched by both, else the owner says (save over it, or
/// keep drawing).
struct WhiteboardView: View {
    @Environment(Library.self) private var library
    let id: String
    let ver: VersionInfo
    let files: URL
    let title: String
    @State private var loaded: (version: Int, strokes: [InkStroke])? // shown only as the version's own: never another's
    @State private var asked = "" // the version (and attempt) being read: what comes for another isn't kept
    @State private var failed: String?
    @State private var attempt = 0
    @State private var editing: Editing? // what the editor was opened on: a version coming meanwhile doesn't change it
    @State private var scale: CGFloat = 1
    @State private var offset = CGPoint.zero // a stroke's point p is at p × scale + offset
    @State private var size = CGSize.zero
    @State private var pinchStart: (scale: CGFloat, offset: CGPoint)?
    @State private var panStart: (offset: CGPoint, at: CGSize)?
    @GestureState private var pinching = false
    @GestureState private var panning = false

    private var latest: Int { library.details[id]?.version ?? ver.version }

    var body: some View {
        Group {
            if let l = loaded, l.version == ver.version {
                let strokes = l.strokes
                Canvas { ctx, _ in drawInk(ctx, strokes, CGAffineTransform(translationX: offset.x, y: offset.y).scaledBy(x: scale, y: scale)) }
                    .contentShape(Rectangle())
                    .gesture(pan)
                    .simultaneousGesture(pinch)
                    .onTapGesture(count: 2) { withAnimation { fit() } }
                    .accessibilityLabel(Text(Kind.whiteboard.label))
                    .overlay(alignment: .bottom) { bar }
            } else if let failed { // not one the server would take (a backup's), or not read: the file, to open elsewhere
                ContentUnavailableView {
                    Label(ver.entry, systemImage: Kind.whiteboard.symbol)
                } description: {
                    Text(failed)
                } actions: {
                    ShareLink(item: fileURL(files, id, ver.version, ver.entry)) { Text("開く・共有") }
                    Button("もう一度") { attempt += 1 }
                }
            } else {
                ProgressView()
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color(uiColor: .systemBackground))
        .onGeometryChange(for: CGSize.self) { $0.size } action: { size = $0 }
        .onChange(of: pinching) { _, on in if !on { pinchStart = nil; panStart = nil } } // a finger left on: the pan goes on from here
        .onChange(of: panning) { _, on in if !on { panStart = nil } }
        .task(id: "\(ver.version)/\(attempt)") {
            // Read apart from this task (as a board's): SwiftUI may cancel it as it starts with the view still there
            let key = "\(ver.version)/\(attempt)", v = ver.version, (url, api) = (fileURL(files, id, ver.version, ver.entry), library.api)
            asked = key
            failed = nil
            let read = await Task { try await api.data(url) }.result
            guard asked == key else { return }
            switch read {
            case .success(let d):
                if let s = Ink.parse(d) { loaded = (v, s); fit() } else { failed = String(localized: "ホワイトボードとして読めません") }
            case .failure(let e):
                failed = Library.say(e)
            }
        }
        .fullScreenCover(item: $editing) { e in InkEditor(title: title, strokes: e.strokes) { mine, over in try await save(mine, e, over: over) } }
    }

    private var bar: some View {
        HStack(spacing: 12) {
            if ver.version == latest {
                Button("編集") { if let l = loaded, l.version == ver.version { editing = Editing(version: l.version, entry: ver.entry, strokes: l.strokes) } }.buttonStyle(.glassProminent)
            } else {
                Text("最新の版（v\(latest)）で編集できます").font(.footnote).foregroundStyle(.secondary).padding(.horizontal, 8)
            }
            Button("全体") { withAnimation { fit() } }.buttonStyle(.glass)
        }
        .padding(.bottom, 12)
    }

    /// All of it in sight (2× at most); none: the plane's 0 0 in the middle
    private func fit() {
        guard let s = loaded?.strokes, size.width > 0, size.height > 0 else { return }
        let b = Ink.bounds(s), k = s.isEmpty ? 1 : min(2, max(0.05, min(size.width / b.width, size.height / b.height)))
        scale = k
        offset = CGPoint(x: size.width / 2 - b.midX * k, y: size.height / 2 - b.midY * k)
    }

    private var pan: some Gesture {
        DragGesture(minimumDistance: 1)
            .updating($panning) { _, on, _ in on = true }
            .onChanged { v in
                guard pinchStart == nil else { return }
                let start = panStart ?? (offset, v.translation)
                panStart = start
                offset = CGPoint(x: start.offset.x + v.translation.width - start.at.width, y: start.offset.y + v.translation.height - start.at.height)
            }
    }

    private var pinch: some Gesture {
        MagnifyGesture()
            .updating($pinching) { _, on, _ in on = true }
            .onChanged { v in
                let start = pinchStart ?? (scale, offset)
                pinchStart = start
                panStart = nil
                let k = min(8, max(0.05, start.scale * v.magnification)), p = v.startLocation
                scale = k
                offset = CGPoint(x: p.x - (p.x - start.offset.x) * k / start.scale, y: p.y - (p.y - start.offset.y) * k / start.scale)
            }
    }

    private struct Editing: Identifiable {
        let id = UUID()
        let version: Int
        let entry: String
        let strokes: [InkStroke]
    }

    /// Saved as a new version of the one opened (over: of the one the owner said to save over). One saved meanwhile
    /// (409): merged with when the same file and no stroke touched by both, else asked
    private func save(_ mine: [InkStroke], _ e: Editing, over: Int?) async throws -> InkDone {
        do {
            try await post(mine, e.entry, on: over ?? e.version)
            return .close
        } catch let err as APIError where err.status == 409 {
            guard let a = await library.open(id) else { throw err }
            if over == nil, a.at(nil)?.entry == e.entry,
               let d = try? await library.api.data(fileURL(files, id, a.version, e.entry)), let theirs = Ink.parse(d),
               let merged = Ink.merge(base: e.strokes, mine: mine, theirs: theirs) {
                try await post(merged, e.entry, on: a.version)
                return .close
            }
            return .ask(a.version)
        }
    }

    private func post(_ ss: [InkStroke], _ entry: String, on v: Int) async throws {
        let dir = try Picked.dir()
        defer { try? FileManager.default.removeItem(at: dir) }
        let f = dir.appending(path: "ink")
        try Ink.data(ss).write(to: f)
        _ = try await library.upload([UploadFile(url: f, name: entry)], as: .board(of: id, entry: entry, base: v)) { _ in }
    }
}

/// Strokes drawn (as the page's inkPath): ink in the text's color, a marker see-through; t maps their plane onto the view
func drawInk(_ ctx: GraphicsContext, _ strokes: [InkStroke], _ t: CGAffineTransform) {
    var ctx = ctx
    ctx.concatenate(t)
    for s in strokes {
        let c = Ink.hex(s.color).map { Color(hex: $0) } ?? .primary
        let shade = GraphicsContext.Shading.color(s.tool == "marker" ? c.opacity(Ink.markerAlpha) : c)
        if let p = Ink.path(s) {
            ctx.stroke(Path(p), with: shade, style: StrokeStyle(lineWidth: s.width, lineCap: .round, lineJoin: .round))
        } else if let q = s.pairs.first { // a dot
            ctx.fill(Path(ellipseIn: CGRect(x: q.x - s.width / 2, y: q.y - s.width / 2, width: s.width, height: s.width)), with: shade)
        }
    }
}

/// A board's handwriting: its strokes over the node, their bounds its box (as the page's inkPicture)
struct InkFace: View {
    enum Source { case strokes([InkStroke]), url(URL) }
    let source: Source
    let name: String
    @Environment(Library.self) private var library
    @State private var read: [InkStroke]?? // .some(nil): couldn't be read

    var body: some View {
        let shown: [InkStroke]?? = if case .strokes(let s) = source { s } else { InkFiles.kept(url) ?? read }
        Group {
            switch shown {
            case .some(.some(let s)):
                Canvas { ctx, size in
                    let b = Ink.bounds(s)
                    drawInk(ctx, s, CGAffineTransform(scaleX: size.width / b.width, y: size.height / b.height).translatedBy(x: -b.minX, y: -b.minY))
                }
            case .some(.none):
                Label(name, systemImage: "scribble").font(.caption).padding(8)
            case .none:
                ProgressView()
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .task(id: url) {
            read = nil // another file's: not shown for this one
            guard let url, InkFiles.kept(url) == nil else { return }
            read = .some(await InkFiles.strokes(url, library.api))
        }
    }

    private var url: URL? { if case .url(let u) = source { u } else { nil } }
}

/// Ink of a version, read once (a version's file never changes), by its address
@MainActor enum InkFiles {
    private final class Box { let strokes: [InkStroke]; init(_ s: [InkStroke]) { strokes = s } }
    private static let cache = NSCache<NSURL, Box>()

    /// Read already: its strokes; nil: not yet
    static func kept(_ url: URL?) -> [InkStroke]?? {
        guard let url, let b = cache.object(forKey: url as NSURL) else { return nil }
        return .some(b.strokes)
    }

    /// Its strokes, or nil for a file not read or one the server would refuse (tried again next time)
    static func strokes(_ url: URL, _ api: API) async -> [InkStroke]? {
        if let b = cache.object(forKey: url as NSURL) { return b.strokes }
        guard let d = try? await api.data(url), let s = Ink.parse(d) else { return nil }
        cache.setObject(Box(s), forKey: url as NSURL)
        return s
    }
}
