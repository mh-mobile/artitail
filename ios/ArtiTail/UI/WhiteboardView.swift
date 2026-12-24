import SwiftUI

/// A whiteboard (an artifact whose entry is .ink): the web app's own, drawn on where it is shown (one editor, on the
/// web and here). Its draft stays in the web view's storage, and the page says whether there is one ({draft: id, base,
/// entry}: Library.ink); 保存 there says saved (the version read again here), この版から書く
/// says latest (the latest picked here).
struct WhiteboardView: View {
    @Environment(Library.self) private var library
    let id: String
    let ver: VersionInfo
    let latest: Int
    let toLatest: () -> Void

    var body: some View {
        WebView(url: inkPage(library.api.base, ver.version == latest ? id : "\(id)/v\(ver.version)"), said: { m in
            if let d = m as? [String: Any], let of = d["draft"] as? String {
                await library.ink(of, draft: (d["base"] as? Int).flatMap { b in (d["entry"] as? String).map { InkDraft(base: b, entry: $0) } })
            } else if m as? String == "latest" { toLatest() } else { await library.open(id) }
            return nil
        })
        .ignoresSafeArea(edges: .bottom) // the page keeps its tools above the home indicator itself
    }
}

/// A whiteboard's draft kept by its page: the version and the file it was made from
struct InkDraft: Codable, Equatable { let base: Int; let entry: String }

/// A board's handwriting drawn on: the web app's editor (inkEdit), its 完了 the strokes given to done (thrown: said
/// there, and the editor stays open), its キャンセル closing this. Till it is open (the page not come, or the strokes
/// too many for it), 閉じる here. What is drawn is kept in the web view's storage till either, under draft (artifact/file).
struct InkWeb: View {
    @Environment(Library.self) private var library
    @Environment(\.dismiss) private var dismiss
    let draft: String
    let strokes: [InkStroke]
    let done: @MainActor ([InkStroke]) throws -> Void
    @State private var open = false
    @State private var unread = false
    @State private var missing = false // the page didn't come (the server can't be reached): it says so itself, with もう一度

    var body: some View {
        let quoted = { (s: String) in String(decoding: (try? JSONEncoder().encode(s)) ?? Data(#""""#.utf8), as: UTF8.self) }
        WebView(url: inkPage(library.api.base, nil), loaded: { (open, missing) = (false, false) /* till the editor says so: 閉じる there meanwhile */ }, said: { m in
            switch m as? String {
            case "open": open = true
            case "unread": unread = true
            case "closed": dismiss()
            default:
                guard let t = (m as? [String: Any])?["ink"] as? String else { return nil }
                guard let ss = Ink.parse(Data(t.utf8)) else { throw InkUnread() }
                try done(ss)
                return true
            }
            return nil
        }, then: """
            { const ss = inkRead(\(quoted(String(decoding: Ink.data(strokes), as: UTF8.self)))), say = m => webkit.messageHandlers.artitail.postMessage(m);
              if (!ss) say("unread"); // not opened empty: its 完了 would throw them away
              else { inkEdit(ss, { title: t("手書き"), draft: \(quoted(draft)), done: async ss => (await say({ ink: inkText(ss) })) === true }).addEventListener("close", () => say("closed")); say("open"); } }
            """, missed: { missing = true })
        .ignoresSafeArea() // the page keeps to the safe areas itself
        .overlay {
            if !open {
                VStack(spacing: 16) {
                    if unread { Text("この手書きは大きすぎて、ここでは開けません").multilineTextAlignment(.center) } else if !missing { ProgressView() }
                    Button("閉じる") { dismiss() }.buttonStyle(.bordered)
                }
                .padding()
                .frame(maxHeight: .infinity, alignment: missing ? .bottom : .center) // not over what the page says
            }
        }
        .interactiveDismissDisabled()
    }

    private struct InkUnread: LocalizedError {
        var errorDescription: String? { String(localized: "線か点が多すぎて保存できません（線は 20000 本、点は 50 万個まで）") }
    }
}

/// The web app alone (?embed: no list, no header), at #hash
func inkPage(_ base: URL, _ hash: String?) -> URL {
    var c = URLComponents(url: base, resolvingAgainstBaseURL: false) ?? URLComponents()
    c.path = "/"
    c.query = "embed"
    c.fragment = hash
    return c.url ?? base
}

/// Strokes with what drawing them takes. A value, each edit another: a Canvas is drawn again only when what it holds changed
struct InkShape {
    fileprivate(set) var strokes: [InkStroke]
    let paths: [CGPath?], bounds: CGRect
}

/// The last one, made once: a pinch draws it again at every step
@MainActor final class InkShapes {
    private var last: InkShape?
    private(set) var made = 0

    func of(_ s: [InkStroke]) -> InkShape {
        if last?.strokes == s { last?.strokes = s } // (read again, the same: this array from now on, told at once)
        else { last = InkShape(strokes: s, paths: s.map(Ink.path), bounds: Ink.bounds(s)); made += 1 }
        return last!
    }
}

/// Strokes drawn (as the page's inkPath): ink in the text's color, a marker see-through; t maps their plane onto the view
func drawInk(_ ctx: GraphicsContext, _ ink: InkShape, _ t: CGAffineTransform) {
    var ctx = ctx
    ctx.concatenate(t)
    for (s, path) in zip(ink.strokes, ink.paths) {
        let c = Ink.hex(s.color).map { Color(hex: $0) } ?? .primary
        let shade = GraphicsContext.Shading.color(s.tool == "marker" ? c.opacity(Ink.markerAlpha) : c)
        if let p = path {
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
    @State private var shapes = InkShapes()
    @State private var read: [InkStroke]?? // .some(nil): couldn't be read

    var body: some View {
        let shown: [InkStroke]?? = if case .strokes(let s) = source { s } else { InkFiles.kept(url) ?? read }
        Group {
            switch shown {
            case .some(.some(let s)):
                let ink = shapes.of(s), b = ink.bounds
                Canvas { ctx, size in
                    drawInk(ctx, ink, CGAffineTransform(scaleX: size.width / b.width, y: size.height / b.height).translatedBy(x: -b.minX, y: -b.minY))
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
            while !Task.isCancelled {
                do { read = .some(try await InkFiles.strokes(url, library.api)); return } catch { if !Task.isCancelled { read = .some(nil) } }
                try? await Task.sleep(for: .seconds(10)) // not reached: again while it is in view
            }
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

    /// Its strokes, or nil for a file the server would refuse; thrown: not read
    static func strokes(_ url: URL, _ api: API) async throws -> [InkStroke]? {
        if let b = cache.object(forKey: url as NSURL) { return b.strokes }
        guard let s = Ink.parse(try await api.data(url)) else { return nil }
        cache.setObject(Box(s), forKey: url as NSURL)
        return s
    }
}
