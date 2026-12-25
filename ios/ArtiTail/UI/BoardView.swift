import SwiftUI

/// A board's side of a comment, as Playhead is a video's: the node or edge selected (one of the version shown as
/// saved: one only in the draft isn't in it yet), the board drawn (to name a comment's), and a way to show one there
@MainActor @Observable final class BoardPick { // observed: a comment sheet open as the selection or the version changes
    var spot: CommentSpot?
    var board: Board?
    var show: ((CommentSpot) -> Bool)?
    var inHand = false // a line being drawn on it, or something being written: a version come waits (Held)
}

/// A board (.canvas), drawn here: moved with a finger, zoomed with two, a double tap to see all of it. On the
/// latest version it is edited (a note added, handwriting put on it, a node moved, resized, written, colored, joined
/// or deleted) and saved as a
/// new version of the version it was read from. The draft stays (Library.drafts) until saved or thrown away: a
/// version an agent publishes meanwhile is said to be there, never put in its place, and the save is refused
/// (409) until the owner says to save over it.
struct BoardView: View {
    @Environment(Library.self) private var library
    @Environment(\.openURL) private var openURL
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityVoiceOverEnabled) private var voiceOver
    let id: String
    let ver: VersionInfo
    let latest: Int
    let files: URL
    let pick: BoardPick
    let toLatest: () -> Void

    @State private var stored: BoardDraft? // the version shown, as read (base: its number)
    @State private var failed: String?
    @State private var failures = 0 // each one waits, then asks again: not while it is being read
    @State private var opened: OpenedFile? // a file node's other file, opened
    @State private var attempt = 0 // もう一度: read again
    @State private var asked = "" // the version (and attempt) being read: what comes for another isn't kept
    @State private var scale: CGFloat = 1
    @State private var offset = CGPoint.zero // a board's point p is at p × scale + offset
    @State private var size = CGSize.zero
    @State private var inset = EdgeInsets() // the bars and the side column over it
    @State private var fitted = false
    @State private var pinchStart: (scale: CGFloat, offset: CGPoint)?
    @State private var panStart: (offset: CGPoint, at: CGSize)?
    @State private var moving: BoardDraft? // as a move or a resize found it (its undo step)
    @State private var pinched = false // a second finger came during a move: the move is taken back, the rest is a pinch
    // On while a gesture is: they go off when it ends and when it is cancelled (a call, a swipe from the edge),
    // which calls no onEnded, so what a gesture left is cleared either way
    @GestureState private var dragging = false
    @GestureState private var pinching = false
    @GestureState private var panning = false
    @State private var past: [Board] = []
    /// Files made here (handwriting) till saved: an undo back to the version (no draft) and a redo bring them back
    @State private var pics: [String: Data] = [:]
    @State private var next: [BoardDraft] = [] // undone: done again (やり直す) till another change, on the draft undone
    @State private var linking: (from: String, side: String, at: CGPoint)? // a line being drawn from a dot, to where the finger is
    @GestureState private var drawing = false
    @State private var drawingCancelled = false // a second finger came: no line, the rest is a pinch
    @State private var selected: String?
    @State private var many: Set<String> = [] // nodes selected together (more than one): moved, colored or deleted as one
    @State private var lassoing = false // 囲む: a drag around nodes asked for
    @State private var lasso: (from: CGPoint, to: CGPoint)? // that drag, on the screen
    @State private var joining: String? // the node an arrow goes from, till the one it goes to is tapped
    @State private var writing: Writing?
    @State private var sheet = false // its sheet, till it is gone: its words are put on the board then
    @State private var inking: Inking? // the editor, on new handwriting or a node's
    @State private var line: String? // an edge selected (its words written, or taken off)
    private struct Reconnection {
        let edge: String
        let end: Board.EdgeEnd
        let source: BoardDraft
        var at: CGPoint
    }
    @State private var reconnecting: Reconnection?
    @GestureState private var reconnectingGesture = false
    @State private var reconnectCancelled = false
    @State private var cutting = false // 線を外す: a line to tap asked for
    @State private var finding: String? // ボード内を検索: what is looked for (nil: closed). It never selects or edits
    @State private var found: String? // the match brought into sight
    @State private var hits: [String] = [] // the nodes the search finds: found again as the words or the board change, not each frame
    @State private var findKeyboard = false // the keyboard up is the search's (not a note's or a comment's in a sheet over it)
    @FocusState private var findFocused: Bool
    @State private var keyboard: CGFloat = 0 // how much of the board's bottom the keyboard covers (the page doesn't make room)
    @State private var onScreen = CGRect.zero // where the board is on the screen
    @State private var overTop: CGFloat = 0 // what is over its top (the search, the draft's line)
    @State private var overBottom: CGFloat = 0 // and its bottom (the tools)
    @State private var busy = false
    @State private var conflict: BoardConflictRequest?
    @State private var discarding = false // 下書きを捨てる, asked first
    @State private var saved: Int?
    @State private var comments = false
    @State private var feel: Feel?
    @State private var error: String?

    private var draft: BoardDraft? { library.drafts[id] }
    /// The draft, on the latest version; an older one picked from the menu shows that one as it was
    private var showsDraft: Bool { draft != nil && ver.version == latest }
    private var current: BoardDraft? { showsDraft ? draft : stored }
    private var editable: Bool { showsDraft || draft == nil && Self.newest(read: stored?.base, latest: latest) }
    /// What is read is the newest the page is up to, or past it: a save of this phone's answered while something is in hand
    /// (Held: the page is still on the one before)
    nonisolated static func newest(read: Int?, latest: Int) -> Bool { (read ?? 0) >= latest }
    /// The node or edge selected, for a comment on the version shown: one that version has
    private var commentSpot: CommentSpot? {
        guard editable, many.isEmpty, let s = stored, s.base == ver.version else { return nil }
        if let l = line, s.board.edges.contains(where: { $0.id == l }) { return .edge(l) }
        if let n = selected, s.board.nodes.contains(where: { $0.id == n }) { return .node(n) }
        return nil
    }

    /// Not read: again by itself after a while
    private func later() async {
        try? await Task.sleep(for: .seconds(5))
        if !Task.isCancelled { attempt += 1 }
    }

    var body: some View {
        GeometryReader { geo in
            ZStack(alignment: .topLeading) {
                Color(uiColor: .systemGroupedBackground)
                if let b = current?.board {
                    plane(b)
                    if let l = linking, let n = b.nodes.first(where: { $0.id == l.from }) {
                        let p = Board.side(n.frame, l.side)
                        Path { $0.move(to: CGPoint(x: p.x * scale + offset.x, y: p.y * scale + offset.y)); $0.addLine(to: l.at) }
                            .stroke(Color.accentColor, style: StrokeStyle(lineWidth: 2.5, dash: [6, 4])).allowsHitTesting(false)
                    }
                    if let l = lasso {
                        let r = CGRect(x: min(l.from.x, l.to.x), y: min(l.from.y, l.to.y), width: abs(l.to.x - l.from.x), height: abs(l.to.y - l.from.y))
                        Rectangle().fill(Color.accentColor.opacity(0.1)).stroke(Color.accentColor, style: StrokeStyle(lineWidth: 1.5, dash: [6, 4]))
                            .frame(width: r.width, height: r.height).position(x: r.midX, y: r.midY).allowsHitTesting(false)
                    }
                } else if let failed {
                    ContentUnavailableView {
                        Label(failed, systemImage: "rectangle.on.rectangle.slash")
                    } actions: {
                        Button("もう一度") { attempt += 1 }
                    }
                    .frame(width: geo.size.width, height: geo.size.height)
                    .task(id: failures) { await later() }
                } else {
                    ProgressView().frame(width: geo.size.width, height: geo.size.height)
                }
            }
            .coordinateSpace(.named("board"))
            .contentShape(Rectangle())
            .gesture(pan)
            .simultaneousGesture(pinch)
            .onTapGesture(count: 2) { fit(animated: true) }
            .onTapGesture { p in tapped(p) }
        }
        .ignoresSafeArea(edges: [.bottom, .trailing]) // as a page: under the side column and the bottom
        .onGeometryChange(for: EdgeInsets.self) { $0.safeAreaInsets } action: { inset = $0; if !fitted { fit() } }
        .onGeometryChange(for: CGSize.self) { $0.size } action: { size = $0; if !fitted { fit() } }
        .overlay(alignment: .top) {
            VStack(spacing: 0) { if finding != nil { search }; banner }.onGeometryChange(for: CGFloat.self) { $0.size.height } action: { overTop = $0 }
        }
        .overlay(alignment: .bottom) { tools.padding(.bottom, 8).onGeometryChange(for: CGFloat.self) { $0.size.height } action: { overBottom = $0; if !fitted { fit() } } }
        .onDisappear { conflict = nil }
        .background { picking } // apart: one more modifier here and the body was too long to type-check
        .task(id: "\(ver.version)/\(attempt)") {
            // Read apart from this task: opened again (its details known), SwiftUI cancels it as it starts while the
            // board stays on the screen, and it was a spinner for good. What comes is kept unless another version (or
            // もう一度) was asked for meanwhile.
            let key = "\(ver.version)/\(attempt)", (id, ver, library) = (id, ver, library)
            asked = key
            let read = await Task { try await library.board(id, ver) }.result
            guard asked == key else { return }
            do {
                stored = BoardDraft(base: ver.version, name: ver.entry, board: try read.get())
                failed = nil // fitted once its tools are there (their height: overBottom)
            } catch {
                failed = Library.say(error)
                failures += 1
            }
        }
        .onChange(of: dragging) { _, on in if !on { ended() } }
        .onChange(of: reconnectingGesture) { _, on in if !on { reconnecting = nil; reconnectCancelled = false } }
        .onChange(of: ver.version) { _, _ in if reconnectingGesture { reconnectCancelled = true }; reconnecting = nil }
        .onChange(of: drawing) { _, on in if !on { linking = nil; drawingCancelled = false } } // cancelled (a call, a swipe from the edge): no onEnded
        .onChange(of: pinching) { _, on in if !on { pinchStart = nil; panStart = nil } } // a finger left on: the pan goes on from here
        .onChange(of: panning) { _, on in if !on { panStart = nil; if let l = lasso { around(l) } } }
        // saved or thrown away: nothing to undo to (undone back to the version itself: what was can be done again)
        .onChange(of: draft == nil) { _, gone in if gone { if !past.isEmpty { next = [] }; past = [] } }
        .onChange(of: editable) { _, on in if !on { if reconnectingGesture { reconnectCancelled = true }; reconnecting = nil; selected = nil; joining = nil; line = nil; cutting = false; many = []; lassoing = false } } // an older version picked
        .onChange(of: selected) { _, s in if s != nil { line = nil; cutting = false; many = []; lassoing = false } }
        .onChange(of: current?.board.edges.contains { $0.id == line } ?? false) { _, there in if !there { line = nil } } // taken off, or undone
        .sheet(item: $writing, onDismiss: { sheet = false }) { w in
            // cancelled: as it was (written as the app went to the background, too)
            let type = current?.board.nodes.first { $0.id == w.id }?.type
            BoardText(text: w.text, title: w.line ? "線の文字" : type == "group" ? "グループの名前" : type == "file" ? "名前" : "メモ") { t in written(w, t) } cancelled: { kept in
                if w.new { unadd(w.id) } else if kept { edit(w.put(w.text)) } // else nothing to put back (a version come meanwhile may have changed it)
                if let from = w.from, draft?.board == from.board { library.keep(id, draft: nil) } // written as the app went away, on the one read
            }
            .onAppear { sheet = true }
        }
        .fullScreenCover(item: $inking) { e in InkWeb(draft: "\(id)/\(e.file ?? "")", strokes: e.strokes) { ss in try inked(ss, e) } }
        .sheet(item: $opened) { OpenedFileSheet(file: $0) }
        .sheet(isPresented: $comments) { CommentsView(id: id, shown: saved ?? ver.version, playhead: nil, pick: pick) }
        .sheet(item: $conflict) { request in
            BoardConflictSheet(request: request, files: files) { review in
                guard conflict?.id == request.id, library.isCurrent(request) else { return }
                conflict = nil
                save(review: review)
            } discard: {
                guard conflict?.id == request.id, library.discard(request) else { return }
                conflict = nil
                past = []; next = []; selected = nil; joining = nil; many = []
            }
        }
        .alert("できませんでした", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {} message: { Text(error ?? "") }
        .feels(feel, error: error)
    }

    // MARK: drawing

    /// The nodes near what is seen (a board may have 2,000), groups under the edges, the others over them
    @ViewBuilder private func plane(_ b: Board) -> some View {
        let seen = CGRect(x: -offset.x / scale, y: -offset.y / scale, width: size.width / scale, height: size.height / scale)
            .insetBy(dx: -200 / scale, dy: -200 / scale)
        let near = voiceOver ? b.nodes : b.nodes.filter { $0.frame.intersects(seen) } // VoiceOver goes through all of them
        let on = line, together = many, target = reconnectTarget()?.node, lit = Set(hits) // a set: not the list searched for each node
        ForEach(near.filter { $0.type == "group" }) { node($0, target: target, hit: lit.contains($0.id)) }
        Canvas { ctx, _ in edges(ctx, b, on, together) }.allowsHitTesting(false).accessibilityHidden(true)
        // the one selected over the others while it is (its place in the file stays)
        ForEach(near.filter { $0.type != "group" && $0.id != selected } + near.filter { $0.type != "group" && $0.id == selected }) { node($0, target: target, hit: lit.contains($0.id)) }
        if editable, !busy, let e = b.edges.first(where: { $0.id == line }),
           let a = b.nodes.first(where: { $0.id == e.from }), let z = b.nodes.first(where: { $0.id == e.to }) {
            let c = edgeCurve(e, a.frame, z.frame, b)
            endpoint(e, .from, c.p0)
            endpoint(e, .to, c.p3)
        }
        if editable, joining == nil, let s = selected, let n = b.nodes.first(where: { $0.id == s }) {
            handle(n)
            ForEach(["top", "right", "bottom", "left"], id: \.self) { dot(n, $0) }
        }
    }

    private func node(_ n: Board.Node, target: String?, hit: Bool) -> some View {
        let r = n.frame, target = target == n.id
        let on = selected == n.id || joining == n.id || many.contains(n.id) || target
        return NodeFace(node: n, scale: scale, ink: ink(n), picture: picture(n), drawn: drawn(n), card: card(n))
            .frame(width: r.width * scale, height: r.height * scale)
            .overlay {
                if hit { // as the page's: the one in sight wider
                    RoundedRectangle(cornerRadius: 10 * scale, style: .continuous)
                        .stroke(Color(red: 0.89, green: 0.64, blue: 0.21), lineWidth: found == n.id ? 6 : 3)
                        .padding(found == n.id ? -3 : -1.5)
                }
                if on {
                    RoundedRectangle(cornerRadius: 10 * scale, style: .continuous)
                        .stroke(Color.accentColor, style: StrokeStyle(lineWidth: 3, dash: joining == n.id || target ? [6, 4] : []))
                }
            }
            .contentShape(Rectangle())
            .onTapGesture { tap(n) }
            // Only the one selected moves (those selected together, all of them): a drag elsewhere, on notes or groups, moves the board
            .gesture(move(n), including: editable && (selected == n.id || many.contains(n.id)) ? .all : .subviews)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(n.words.isEmpty ? String(localized: "空のメモ") : n.words))
            .accessibilityAddTraits(on ? [.isButton, .isSelected] : .isButton)
            .accessibilityActions {
                if editable {
                    if n.type == "text" || n.type == "group" { Button("書く") { write(n) } }
                    if n.type == "file", picture(n) == nil, drawn(n) == nil, ink(n) == nil { Button("名前") { write(n) } }
                    if ink(n) != nil { Button("手書きを編集") { editInk(n) } }
                    Button("つなぐ") { joining = n.id; selected = nil }
                    ForEach(current?.board.edges.filter { $0.from == n.id || $0.to == n.id } ?? []) { e in // its lines: not tapped with VoiceOver
                        Button("線の文字：\(other(e, n.id))") { writing = Writing(id: e.id, text: e.label ?? "", from: draft == nil ? stored : nil, line: true) }
                        Button("線を外す：\(other(e, n.id))") { edit { $0.disconnect(e.id) } }
                    }
                    Button("削除") { delete(n) }
                }
            }
            .position(x: r.midX * scale + offset.x, y: r.midY * scale + offset.y)
    }

    /// An image a file node names, of the version the board was read from; nil for another file, or a name that
    /// would leave the version (/x, ../x)
    private func picture(_ n: Board.Node) -> URL? {
        guard n.type == "file", let f = n.file, let v = version(of: f), !f.hasPrefix("/"),
              !f.split(separator: "/").contains(".."), Kind(of: f) == .image, !f.lowercased().hasSuffix(".svg") else { return nil }
        return fileURL(files, id, v, f)
    }

    /// A file node's other file, in the version shown: opened in the app, Markdown and boards as pages (as board.go links it)
    private func opening(_ n: Board.Node) -> URL? {
        guard n.type == "file", let f = n.file, let v = version(of: f), !f.hasPrefix("/"), !f.split(separator: "/").contains(".."),
              picture(n) == nil, Kind(of: f) != .whiteboard, library.details[id]?.at(v)?.files.contains(f) == true else { return nil }
        let u = fileURL(files, id, v, f)
        return [.doc, .board].contains(Kind(of: f)) ? u.appending(queryItems: [URLQueryItem(name: "render", value: nil)]) : u
    }

    /// A file node's card, for a file of the version shown that isn't a picture: a PDF's or a video's cover (the server's)
    private func card(_ n: Board.Node) -> NodeFace.Card? {
        guard opening(n) != nil, let f = n.file, let v = current?.base else { return nil }
        let k = Kind(of: f)
        return .init(cover: [.pdf, .video].contains(k) ? library.api.coverURL(id, version: v, file: f) : nil, color: library.color(k))
    }

    /// A file node's ink (.ink: handwriting): the draft's own, not saved yet, else the version's file; nil for another
    /// file, or a name that would leave the version
    private func ink(_ n: Board.Node) -> InkFace.Source? {
        guard n.type == "file", let f = n.file, Kind(of: f) == .whiteboard, !f.hasPrefix("/"), !f.split(separator: "/").contains("..") else { return nil }
        if let d = current?.files[f] { return BoardInks.strokes(f, d).map { .strokes($0) } }
        return version(of: f).map { .url(fileURL(files, id, $0, f)) }
    }

    /// The version a file the board shows is read from: the one it was read from, or a restored draft's (この版に戻す)
    /// for one the latest left out (handwriting edited since)
    private func version(of f: String) -> Int? {
        guard let d = current else { return nil }
        let has = { (v: Int) in library.details[id]?.at(v)?.files.contains(f) == true }
        if showsDraft, let r = d.restored, !has(d.base), let v = library.details[id]?.version(with: f, restored: r) { return v }
        return d.base
    }

    /// Handwriting not saved yet, from before it was ink: the draft's own picture
    private func drawn(_ n: Board.Node) -> UIImage? {
        guard n.type == "file", let f = n.file, let png = current?.files[f] else { return nil }
        return BoardInks.of(f, png)
    }

    /// on: the line selected; together: nodes selected together (a line to one of them is moved or deleted with it, drawn as selected)
    private func edges(_ ctx: GraphicsContext, _ b: Board, _ on: String?, _ together: Set<String>) {
        var at: [String: CGRect] = [:]
        for n in b.nodes where at[n.id] == nil { at[n.id] = n.frame }
        let s = { (p: CGPoint) in CGPoint(x: p.x * scale + offset.x, y: p.y * scale + offset.y) }
        let seen = CGRect(x: -offset.x / scale, y: -offset.y / scale, width: size.width / scale, height: size.height / scale).insetBy(dx: -40, dy: -40)
        for e in b.edges {
            guard let f = at[e.from], let t = at[e.to] else { continue } // a node not there: nothing to join
            let c = edgeCurve(e, f, t, b)
            let xs = [c.p0.x, c.c1.x, c.c2.x, c.p3.x], ys = [c.p0.y, c.c1.y, c.c2.y, c.p3.y] // the curve is inside them
            guard CGRect(x: xs.min()!, y: ys.min()!, width: xs.max()! - xs.min()!, height: ys.max()! - ys.min()!).intersects(seen) else { continue }
            var path = Path()
            path.move(to: s(c.p0))
            path.addCurve(to: s(c.p3), control1: s(c.c1), control2: s(c.c2))
            let lit = e.id == on || together.contains(e.from) || together.contains(e.to)
            let shade: GraphicsContext.Shading = lit ? .color(.accentColor) : Board.hex(e.color).map { .color(Color(hex: $0)) } ?? .style(.secondary)
            ctx.stroke(path, with: shade, lineWidth: lit ? max(3, 5 * scale) : max(1, 2.5 * scale))
            if e.toArrow { arrow(ctx, s(c.p3), from: s(c.c2), shade) }
            if e.fromArrow { arrow(ctx, s(c.p0), from: s(c.c1), shade) }
            if let l = e.label, !l.isEmpty, 14 * scale >= 3 {
                let m = CGPoint(x: (c.p0.x + 3 * c.c1.x + 3 * c.c2.x + c.p3.x) / 8, y: (c.p0.y + 3 * c.c1.y + 3 * c.c2.y + c.p3.y) / 8)
                let text = ctx.resolve(Text(l).font(.system(size: 14 * scale)))
                let sz = text.measure(in: CGSize(width: 400, height: 100)), p = s(m)
                let box = CGRect(x: p.x - sz.width / 2 - 4, y: p.y - sz.height / 2 - 2, width: sz.width + 8, height: sz.height + 4)
                ctx.fill(Path(roundedRect: box, cornerRadius: 4), with: .color(Color(uiColor: .systemGroupedBackground)))
                ctx.draw(text, at: p)
            }
        }
    }

    private func arrow(_ ctx: GraphicsContext, _ tip: CGPoint, from c: CGPoint, _ shade: GraphicsContext.Shading) {
        let d = hypot(tip.x - c.x, tip.y - c.y)
        guard d > 0 else { return }
        let (ux, uy) = ((tip.x - c.x) / d, (tip.y - c.y) / d), l = max(6, 14 * scale), w = l / 2
        var p = Path()
        p.move(to: tip)
        p.addLine(to: CGPoint(x: tip.x - ux * l - uy * w, y: tip.y - uy * l + ux * w))
        p.addLine(to: CGPoint(x: tip.x - ux * l + uy * w, y: tip.y - uy * l - ux * w))
        p.closeSubpath()
        ctx.fill(p, with: shade)
    }

    private func reconnectTarget() -> (node: String, side: String)? {
        guard let g = reconnecting, g.source == current else { return nil }
        let p = CGPoint(x: (g.at.x - offset.x) / scale, y: (g.at.y - offset.y) / scale)
        return g.source.board.reconnectTarget(g.edge, end: g.end, at: p, margin: 22 / scale)
    }

    /// Preview only: the draft changes once, when a valid endpoint is released.
    private func edgeCurve(_ e: Board.Edge, _ a: CGRect, _ z: CGRect, _ b: Board) -> (p0: CGPoint, c1: CGPoint, c2: CGPoint, p3: CGPoint) {
        guard let g = reconnecting, g.edge == e.id, g.source == current else { return Board.curve(a, e.fromSide, z, e.toSide) }
        if let t = reconnectTarget(), let n = b.nodes.first(where: { $0.id == t.node }) {
            return g.end == .from ? Board.curve(n.frame, t.side, z, e.toSide) : Board.curve(a, e.fromSide, n.frame, t.side)
        }
        var c = Board.curve(a, e.fromSide, z, e.toSide)
        let p = CGPoint(x: (g.at.x - offset.x) / scale, y: (g.at.y - offset.y) / scale)
        if g.end == .from { c.p0 = p; c.c1 = p } else { c.p3 = p; c.c2 = p }
        return c
    }

    private func endpoint(_ e: Board.Edge, _ end: Board.EdgeEnd, _ p: CGPoint) -> some View {
        Circle().fill(Color(uiColor: .systemBackground)).stroke(Color.accentColor, lineWidth: 2.5)
            .frame(width: 16, height: 16).frame(width: 44, height: 44)
            .contentShape(Rectangle())
            .gesture(DragGesture(minimumDistance: 4, coordinateSpace: .named("board"))
                .updating($reconnectingGesture) { _, on, _ in on = true }
                .onChanged { v in
                    guard pinchStart == nil, !reconnectCancelled, editable, !busy, let source = current else { return }
                    if reconnecting == nil { reconnecting = Reconnection(edge: e.id, end: end, source: source, at: v.location) }
                    reconnecting?.at = v.location
                }
                .onEnded { v in
                    defer { reconnecting = nil; reconnectCancelled = false }
                    guard !reconnectCancelled, pinchStart == nil, editable, !busy, let g = reconnecting, g.source == current else { return }
                    reconnecting?.at = v.location
                    guard let t = reconnectTarget() else { return }
                    edit { $0.reconnect(g.edge, end: g.end, node: t.node, side: t.side) }
                    feel = Feel(.selection)
                })
            .position(x: p.x * scale + offset.x, y: p.y * scale + offset.y)
            .accessibilityLabel(Text(end == .from ? "始点をドラッグして移す" : "終点をドラッグして移す"))
    }

    /// The selected node's corner, dragged to resize it
    private func handle(_ n: Board.Node) -> some View {
        Circle().fill(Color(uiColor: .systemBackground)).stroke(Color.accentColor, lineWidth: 2.5).frame(width: 20, height: 20)
            .frame(width: 44, height: 44)
            .contentShape(Rectangle())
            .gesture(DragGesture(minimumDistance: 1, coordinateSpace: .global) // the corner moves with it: not its own space
                .updating($dragging) { _, on, _ in on = true }
                .onChanged { v in
                    guard pinchStart == nil, !pinched else { return }
                    if moving == nil { moving = current }
                    guard var d = moving, let o = d.board.nodes.first(where: { $0.id == n.id }) else { return }
                    d.board.resize(n.id, to: CGSize(width: o.frame.width + v.translation.width / scale, height: o.frame.height + v.translation.height / scale))
                    put(d, was: moving?.board)
                })
            .position(x: n.frame.maxX * scale + offset.x, y: n.frame.maxY * scale + offset.y)
            .accessibilityHidden(true)
    }

    /// A dot on a side of the node selected: a line drawn from it, to another node or to a new note where it ends
    private func dot(_ n: Board.Node, _ side: String) -> some View {
        let p = Board.side(n.frame, side)
        return Circle().fill(Color.accentColor).stroke(Color(uiColor: .systemBackground), lineWidth: 2.5).frame(width: 16, height: 16)
            .frame(width: 44, height: 44)
            .contentShape(Rectangle())
            .gesture(DragGesture(minimumDistance: 4, coordinateSpace: .named("board"))
                .updating($drawing) { _, on, _ in on = true }
                .onChanged { v in if pinchStart == nil, !drawingCancelled { linking = (n.id, side, v.location) } }
                .onEnded { v in linked(n.id, side, v.location, far: hypot(v.translation.width, v.translation.height) > 20) })
            // a little out from the side: over a small node they hid it (it is moved by a drag on it)
            .position(x: p.x * scale + offset.x + (side == "right" ? 14 : side == "left" ? -14 : 0),
                      y: p.y * scale + offset.y + (side == "bottom" ? 14 : side == "top" ? -14 : 0))
            .accessibilityHidden(true) // つなぐ, and a line's VoiceOver actions, do it
    }

    /// A line drawn from a side of a node, let go at (on the screen): joined to the node there, or (far enough from
    /// the dot, on nothing) to a new note there, to write at once (taken back with its line if nothing is written)
    private func linked(_ from: String, _ side: String, _ at: CGPoint, far: Bool) {
        linking = nil
        guard pinchStart == nil, !drawingCancelled, let b = current?.board else { return }
        let p = CGPoint(x: (at.x - offset.x) / scale, y: (at.y - offset.y) / scale)
        if let to = b.joinable(from: from, at: p) {
            edit { $0.connect(from, to.id, fromSide: side) }
            selected = to.id
            feel = Feel(.selection)
        } else if far {
            let w = 130.0, h = 60.0
            let c = side == "right" ? CGPoint(x: p.x + w, y: p.y) : side == "left" ? CGPoint(x: p.x - w, y: p.y)
                : side == "top" ? CGPoint(x: p.x, y: p.y - h) : CGPoint(x: p.x, y: p.y + h)
            var n = ""
            let read = draft == nil ? stored : nil
            edit { n = $0.addNote(at: c); $0.connect(from, n, fromSide: side, toSide: Board.opposite[side]) }
            selected = n
            writing = Writing(id: n, text: "", new: true, from: read)
            feel = Feel(.impact(weight: .light))
        }
    }

    // MARK: moving around

    private var pan: some Gesture {
        DragGesture(minimumDistance: 1)
            .updating($panning) { _, on, _ in on = true }
            .onChanged { v in
                guard pinchStart == nil else { return } // two fingers: the pinch moves it
                if lassoing, editable { return lasso = (v.startLocation, v.location) } // 囲む: around nodes, not the board moved
                let s = panStart ?? (offset, v.translation)
                panStart = s
                offset = CGPoint(x: s.offset.x + v.translation.width - s.at.width, y: s.offset.y + v.translation.height - s.at.height)
            }
    }

    /// Zoomed about where the fingers began: what is under them stays there
    private var pinch: some Gesture {
        MagnifyGesture()
            .updating($pinching) { _, on, _ in on = true }
            .onChanged { v in
                if reconnectingGesture { reconnecting = nil; reconnectCancelled = true }
                if drawing { linking = nil; drawingCancelled = true }
                lasso = nil // a second finger: not a drag around nodes
                if pinchStart == nil, let m = moving { // a finger on a node first: it isn't moved
                    put(m)
                    moving = nil
                    pinched = true
                }
                let g = pinchStart ?? (scale, offset)
                pinchStart = g
                let s = min(max(g.scale * v.magnification, 0.05), 4), a = v.startLocation
                offset = CGPoint(x: a.x - (a.x - g.offset.x) * s / g.scale, y: a.y - (a.y - g.offset.y) * s / g.scale)
                scale = s
            }
    }

    /// All of it in what is seen, at 1.5× at most: size is that already, without the list, the side column and the bottom
    /// covered: the bottom it may not use (the keyboard, which the page doesn't make room for)
    private func fit(_ area: CGRect? = nil, animated: Bool = false, covered: CGFloat = 0) {
        guard let b = current?.board, size.width > 0, overBottom > 0 else { return } // its tools measured (8 with none)
        fitted = true
        let r = (area ?? b.bounds).insetBy(dx: -40, dy: -40)
        let top = seenTop
        let w = size.width, h = max(size.height - top - max(overBottom, covered), 80) // over its bottom: the tools or the keyboard
        let s = max(min(w / r.width, h / r.height, 1.5), 0.05)
        let o = CGPoint(x: (w - r.width * s) / 2 - r.minX * s, y: top + (h - r.height * s) / 2 - r.minY * s)
        withAnimation(animated && !reduceMotion ? .snappy : nil) {
            scale = s
            offset = o
        }
    }

    /// What a comment written now is about, kept in pick as it changes (gone with the board)
    private var picking: some View {
        Color.clear
            .onChange(of: drawing || reconnectingGesture || writing != nil || sheet || inking != nil, initial: true) { _, on in pick.inHand = on }
            .onDisappear { if inking == nil { pick.inHand = false } } // (the handwriting's editor covers it: there still)
            // made again with each version: what it reads (current, editable) is of the struct it was made in
            .onChange(of: "\(id)/\(ver.version)/\(latest)", initial: true) { _, _ in pick.show = { show($0) } }
            .onAppear { pick.spot = commentSpot; pick.board = current?.board; pick.show = { show($0) } } // back from 手書き too
            .onDisappear { pick.spot = nil; pick.board = nil; pick.show = nil }
            .onChange(of: commentSpot, initial: true) { _, s in pick.spot = s }
            .onChange(of: current?.board, initial: true) { _, b in pick.board = b; refind() }
            .onChange(of: finding) { refind() }
            // A version came after the one a save not answered was made from: maybe that save's. Sent again to know
            // (behind now, it is answered as it was or refused: nothing is published), not taken for another's
            .task(id: "\(library.details[id]?.version ?? latest)/\(ver.version)/\(busy)") {
                guard !busy, showsDraft, let s = library.unheard[id], (library.details[id]?.version ?? 0) > s.over ?? s.draft.base else { return }
                do { if let c = try await library.resend(id) { came(c) } } catch let e as APIError where e.status == 410 || e.status == 400 { error = Library.say(e) } catch {}
            }
            .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { onScreen = $0 }
            .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillChangeFrameNotification)) { n in
                // its frame is the screen's; on the phone the window is the screen (a hardware keyboard: the bar only)
                // ponytail: a window that isn't the screen (iPad Stage Manager) is measured off; a floating keyboard counts as none
                guard let f = n.userInfo?[UIResponder.keyboardFrameEndUserInfoKey] as? CGRect else { return }
                let was = findKeyboard
                keyboard = f.height > 0 && f.width >= size.width ? max(0, onScreen.maxY - f.minY) : 0
                if keyboard > 0 { findKeyboard = findFocused }
                // the search's keyboard up, or down (Return): the match stays in sight. Not for a sheet's over the board
                if finding != nil, let f = found, keyboard > 0 ? findFocused : was { bring(f) }
            }
    }

    /// A comment's node or edge in sight, and selected where it can be (the latest version); false: the board drawn
    /// hasn't it
    private func show(_ spot: CommentSpot) -> Bool {
        guard let r = current?.board.frame(spot) else { return false }
        fit(r, animated: true)
        if editable {
            switch spot {
            case .node(let n): selected = n
            case .edge(let e): selected = nil; many = []; line = e
            }
        }
        return true
    }

    // MARK: editing

    private func move(_ n: Board.Node) -> some Gesture {
        // A tap that wobbles a little isn't a move. Measured on the screen: in the node's own space, which moves with it,
        // each step took back the one before (it shook between two places, and lagged behind the finger)
        DragGesture(minimumDistance: 6, coordinateSpace: .global)
            .updating($dragging) { _, on, _ in on = true }
            .onChanged { v in
                guard pinchStart == nil, !pinched else { return }
                if moving == nil { moving = current }
                guard var d = moving else { return }
                d.board.move(many.contains(n.id) ? many : [n.id], by: CGSize(width: v.translation.width / scale, height: v.translation.height / scale))
                put(d, was: moving?.board)
            }
    }

    private func ended() {
        if let m = moving, m.board != current?.board { past.append(m.board); next = [] }
        moving = nil
        pinched = false
    }

    private func tap(_ n: Board.Node) {
        if let j = joining {
            if j != n.id {
                edit { $0.connect(j, n.id) }
                feel = Feel(.success)
            }
            joining = nil
            selected = n.id
        } else if !many.isEmpty { // one more, or one fewer
            var s = many
            if s.remove(n.id) == nil { s.insert(n.id) }
            pick(s)
        } else if selected == n.id, editable, n.type == "text" || n.type == "group" {
            write(n) // tapped again: write it
        } else {
            selected = n.id
            feel = Feel(.selection)
        }
    }

    /// The words of the node at a line's other end (its arrow: which way)
    private func other(_ e: Board.Edge, _ id: String) -> String {
        (e.from == id ? "→ " : "← ") + String((current?.board.nodes.first { $0.id == (e.from == id ? e.to : e.from) }?.words ?? "").prefix(30))
    }

    /// A tap on the board, not on a node: a line near it is selected (a finger's width), else nothing is
    private func tapped(_ p: CGPoint) {
        let at = CGPoint(x: (p.x - offset.x) / scale, y: (p.y - offset.y) / scale)
        if editable, joining == nil, !lassoing, let e = current?.board.edge(at: at, within: 22 / scale) {
            selected = nil
            many = []
            line = e
            cutting = false
            feel = Feel(.selection)
        } else {
            selected = nil; joining = nil; line = nil; cutting = false; many = []; lassoing = false
        }
    }

    /// A drag after 囲む ended: the nodes it went around are selected
    private func around(_ l: (from: CGPoint, to: CGPoint)) {
        lasso = nil
        lassoing = false
        let a = CGPoint(x: (min(l.from.x, l.to.x) - offset.x) / scale, y: (min(l.from.y, l.to.y) - offset.y) / scale)
        pick(Set(current?.board.around(CGRect(origin: a, size: CGSize(width: abs(l.to.x - l.from.x) / scale, height: abs(l.to.y - l.from.y) / scale))) ?? []))
    }

    /// Nodes selected together; one alone is the node selected
    private func pick(_ ids: Set<String>) {
        if ids.count == 1 { selected = ids.first } else { selected = nil; many = ids }
        if !ids.isEmpty { feel = Feel(.selection) }
    }

    private func write(_ n: Board.Node) {
        writing = Writing(id: n.id, text: n.type == "text" ? n.text : n.type == "file" ? n.given ?? "" : n.label ?? "", from: draft == nil ? stored : nil)
    }

    /// The text written goes on the board it was read from: a version come meanwhile (with no draft, the one
    /// shown) doesn't take it (it may have deleted that note). The draft is made on the one read, and says the
    /// other is there; saving asks first
    private func written(_ w: Writing, _ text: String) {
        defer { library.keepDrafts() } // the words written: on the phone at once
        guard draft == nil, !w.new, var d = w.from, d.base != latest else { return edit(w.put(text)) } // latest: before it is read, too
        d.was = d.board
        w.put(text)(&d.board)
        if d.board != d.was { library.keep(id, draft: d); saved = nil }
    }

    private func delete(_ n: Board.Node) {
        edit { $0.delete(n.id) }
        selected = nil
        feel = Feel(.impact(weight: .medium))
    }

    /// Where what is seen of the board starts, under what is over it. Its safe area's top is the screen's (116 under the
    /// bars, though the board starts there; and its bottom's the home indicator's, though it ends above it, over the tools)
    private var seenTop: CGFloat { max(inset.top - onScreen.minY, 0) + overTop } // and under the search and the draft's line

    /// The middle of what is seen, on the board: between what is over its top and its tools
    private var middle: CGPoint {
        CGPoint(x: (size.width / 2 - offset.x) / scale,
                y: (seenTop + (size.height - seenTop - overBottom) / 2 - offset.y) / scale)
    }

    /// A note in the middle of what is seen, to write at once
    private func add() {
        var n = ""
        let from = draft == nil ? stored : nil
        edit { n = $0.addNote(at: middle) }
        selected = n
        writing = Writing(id: n, text: "", new: true, from: from)
        feel = Feel(.impact(weight: .light))
    }

    /// The handwriting editor on a node's strokes (read first, once saved)
    private func editInk(_ n: Board.Node) {
        switch ink(n) {
        case .strokes(let ss): inking = Inking(node: n.id, file: n.file, strokes: ss)
        case .url(let u):
            Task {
                if let ss = try? await InkFiles.strokes(u, library.api) { inking = Inking(node: n.id, file: n.file, strokes: ss) }
                else { error = String(localized: "この手書きを読み込めませんでした") }
            }
        case nil: break
        }
    }

    /// Handwriting written: a new file (handwriting/<id>.ink: a version's file never changes) the node shows, saved
    /// with the board. A new one in the middle of what is seen, 480 across at most; a node's keeps its id and scale,
    /// moved as its strokes' box moved, so the strokes kept stay still (from where it is now: moved or resized
    /// meanwhile too). Gone meanwhile, or showing another file: the strokes a new node, that one left alone. Selected,
    /// to move. All erased: the node goes. Not editable now (an older version picked): said, the editor stays open.
    private func inked(_ ss: [InkStroke], _ e: Inking) throws {
        guard ss != e.strokes else { return } // nothing written, or nothing changed
        guard editable, current != nil else { throw InkRefused() }
        let node = e.node.flatMap { id in current?.board.nodes.first { $0.id == id && $0.type == "file" && $0.file == e.file } }
        if ss.isEmpty {
            if let node { edit { $0.delete(node.id) }; selected = nil }
            return
        }
        let name = Board.handwriting + Board.newID() + ".ink", now = Ink.bounds(ss)
        let r = node.map { Ink.moved($0.frame, was: Ink.bounds(e.strokes), now: now) } ?? Ink.placed(now, at: middle)
        var n = ""
        edit({ n = $0.putInk(name, r, node: node?.id) }, files: [name: Ink.data(ss)])
        selected = n
        feel = Feel(.impact(weight: .light))
    }

    /// A note added, then its writing cancelled: not left empty (taken back, or deleted if written meanwhile)
    private func unadd(_ id: String) {
        if past.last?.nodes.contains(where: { $0.id == id }) == false { undo() } else { edit { $0.delete(id) } }
        selected = nil
    }

    /// One change, as one undo step; files: images it shows, made here
    private func edit(_ f: (inout Board) -> Void, files: [String: Data] = [:]) {
        guard editable, var d = current else { return }
        let before = d.board
        f(&d.board)
        guard d.board != before else { return }
        d.files.merge(files) { $1 }
        pics.merge(files) { $1 }
        past.append(before)
        if past.count > 100 { past.removeFirst() }
        next = []
        put(d, was: before)
    }

    /// The draft as it is now (before: the board before this change, when there is none); none when its board is
    /// the one it was made from again, or the version shown (one come meanwhile, too: nothing to save; images it no
    /// longer shows go too). It builds on the draft's version (a redo with none left: the one undone's), or the one
    /// d was made from: under a finger, maybe not the one shown now (came: the version saved, for a move begun before)
    private func put(_ d: BoardDraft, was before: Board? = nil, undone: BoardDraft? = nil) {
        let files = d.files.merging(pics.filter { d.board.shows($0.key) }) { a, _ in a }
        let next = BoardDraft(d, files: files, on: draft ?? undone, before: before)
        library.edited(id, next, stored: stored?.board, underPage: Self.underPage(library.details[id]))
        saved = nil
    }

    /// The newest is a page (or another kind), and this board is under it. Told by its kind, not by its number: a board's
    /// number is past the one shown too, while something is in hand (Held)
    nonisolated static func underPage(_ a: Artifact?) -> Bool { a.map { Kind(of: $0.at(nil)?.entry ?? "") != .board } ?? false }

    private func undo() {
        guard var d = current, let b = past.popLast() else { return }
        next.append(d)
        d.board = b
        put(d)
        selected = nil
        many = []
    }

    private func redo() {
        guard var d = current, let b = next.popLast() else { return }
        past.append(d.board)
        let before = d.board
        d.board = b.board
        put(d, was: before, undone: b)
        selected = nil
        many = []
    }

    /// The nodes again, a little lower right, with the lines between them: the copies selected
    private func duplicate(_ ids: Set<String>) {
        var made: [String] = []
        edit { made = $0.duplicate(ids) }
        pick(Set(made))
    }

    /// The next note from it, to write at once (taken back with its line if nothing is written)
    private func next(_ from: String) {
        var n: String?
        let read = draft == nil ? stored : nil
        edit { n = $0.addNext(from) }
        guard let n else { return }
        selected = n
        writing = Writing(id: n, text: "", new: true, from: read)
    }

    /// A group around them, its name to write at once
    private func group(_ ids: Set<String>) {
        var g: String?
        edit { g = $0.group(ids) }
        guard let g else { return }
        many = []
        selected = g
        writing = Writing(id: g, text: "")
    }

    /// An older version (as read) made the draft, to edit and save as a new version (Library.restore). ponytail: of
    /// the latest, its pictures are the latest's (a file the latest left out isn't brought back; it never drops one a
    /// board shows)
    private func restore(_ s: BoardDraft) {
        library.restore(id, s, latest: latest)
        past = []
        next = []
        toLatest()
        feel = Feel(.success)
    }

    private func discard() {
        library.keep(id, draft: nil)
        past = []
        next = []
        selected = nil
        joining = nil
        many = []
    }

    /// Reviewed saves use the captured draft and exact reviewed version, even if live metadata advances.
    private func save(review: BoardConflictReview? = nil) {
        guard !busy, let d = review?.request.draft ?? draft else { return }
        let artifact = review?.request.artifact ?? id
        if let review, !library.isCurrent(review.request) { return } // the draft changed since it was reviewed
        busy = true
        selected = nil
        many = []
        Task {
            defer { busy = false }
            do {
                came(try await library.send(artifact, d, review: review))
            } catch let e as APIError where e.status == 409 {
                // The draft as it is now, edited while it was sent too: its review, not a warning alone
                if let now = library.drafts[artifact] { conflict = library.conflictRequest(artifact, draft: now) }
                feel = Feel(.warning)
                Task { await library.open(artifact) } // the review fetches its own metadata; don't keep its save busy
            } catch {
                self.error = Library.say(error)
            }
        }
    }

    /// Saved as version v: at once, with the draft settled, not the version before (nor the draft with the new number
    /// beside it) while the new one is read. Not over a newer one read meanwhile
    private func came(_ c: (version: Int, sent: BoardDraft)) {
        for f in c.sent.shown.keys { pics[f] = nil } // in the version now (one it doesn't show isn't: an undo may show it again)
        if (stored?.base ?? 0) < c.version { stored = BoardDraft(base: c.version, name: c.sent.name, board: c.sent.board) }
        moving = moving?.after(c)
        if draft == nil { past = []; next = [] } // what was undone before is of the version before: not done again over this one
        saved = c.version
        error = nil // the save said to have failed is this one
        feel = Feel(.success)
    }

    // MARK: controls

    /// The draft: from which version, whether another came since, and its save. Or the version just saved, to
    /// tell the agent with a comment.
    @ViewBuilder private var banner: some View {
        if let d = draft, showsDraft {
            HStack(spacing: 12) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("下書き").font(.subheadline.bold())
                    let newest = max(library.details[id]?.version ?? 0, latest) // a page over it, too
                    let newer = newest > (d.top ?? d.base) // restored over a page: that one was there
                    Text(newer ? "新しい版 v\(newest) が出ています" : "v\(d.base) から")
                        .font(.caption).foregroundStyle(newer ? AnyShapeStyle(Color.accentColor) : AnyShapeStyle(.secondary))
                    if let failed, stored?.base != ver.version { // the latest under the draft: what is compared with, and commented on
                        Text("v\(ver.version) を読み込めていません：\(failed)").font(.caption).foregroundStyle(.secondary).task(id: failures) { await later() }
                    }
                }
                Spacer(minLength: 0)
                Button { undo() } label: { Label("取り消す", systemImage: "arrow.uturn.backward") }
                    .labelStyle(.iconOnly).disabled(past.isEmpty)
                if !next.isEmpty {
                    Button { redo() } label: { Label("やり直す", systemImage: "arrow.uturn.forward") }.labelStyle(.iconOnly)
                }
                Menu {
                    Button("下書きを捨てる", systemImage: "trash", role: .destructive) { discarding = true }
                } label: { Label("その他", systemImage: "ellipsis") }
                    .labelStyle(.iconOnly).disabled(busy) // being sent: the version comes anyway
                    .confirmationDialog("下書きを捨てますか？", isPresented: $discarding, titleVisibility: .visible) {
                        Button("下書きを捨てる", role: .destructive, action: discard)
                    }
                Button { save() } label: { if busy { ProgressView().tint(.primary) } else { Text("保存") } }
                    .buttonStyle(.glassProminent).tint(.filled).disabled(busy)
            }
            .padding(.leading, 16).padding(.trailing, 8).padding(.vertical, 8)
            .glassEffect(.regular, in: .capsule)
            .padding(.horizontal).padding(.top, 8)
        } else if !next.isEmpty && editable { // undone back to the version itself: done again from here
            Button { redo() } label: { Label("やり直す", systemImage: "arrow.uturn.forward") }
                .buttonStyle(.glass).padding(.top, 8)
        } else if let v = saved {
            HStack(spacing: 12) {
                Label("v\(v) を保存しました", systemImage: "checkmark.circle.fill").font(.subheadline).foregroundStyle(Color.saved)
                Button("コメントで伝える") { comments = true }.buttonStyle(.glass)
                Button { saved = nil } label: { Label("閉じる", systemImage: "xmark") }.labelStyle(.iconOnly)
            }
            .padding(.leading, 16).padding(.trailing, 8).padding(.vertical, 8)
            .glassEffect(.regular, in: .capsule)
            .padding(.top, 8)
        }
    }

    /// The nodes the search finds on the board drawn (the draft, or the version shown)
    private func refind() { hits = finding.map { current?.board.find($0) ?? [] } ?? [] }

    /// ボード内を検索: over the board (the keyboard covers the bottom), the matches outlined, one brought into sight
    private var search: some View {
        let all = hits, i = found.flatMap { all.firstIndex(of: $0) }
        return HStack(spacing: 4) {
            Image(systemName: "magnifyingglass").foregroundStyle(.secondary).padding(.leading, 12)
            TextField("ボード内を検索", text: Binding(get: { finding ?? "" }, set: { finding = $0; found = nil }))
                .focused($findFocused).submitLabel(.search).onSubmit { step(1) }
                .autocorrectionDisabled()
            if !(finding ?? "").trimmingCharacters(in: .whitespaces).isEmpty {
                Text(all.isEmpty ? String(localized: "見つかりません") : i.map { String(localized: "\($0 + 1) / \(all.count) 件") } ?? String(localized: "\(all.count) 件"))
                    .font(.footnote).monospacedDigit().foregroundStyle(.secondary)
            }
            Button { step(-1) } label: { Label("前の検索結果", systemImage: "chevron.up") }.disabled(all.isEmpty)
            Button { step(1) } label: { Label("次の検索結果", systemImage: "chevron.down") }.disabled(all.isEmpty)
            Button { finding = nil; found = nil } label: { Label("検索を閉じる", systemImage: "xmark") }
        }
        .labelStyle(BoardTool())
        .padding(4)
        .glassEffect(.regular, in: .capsule)
        .padding(.horizontal).padding(.top, 8)
        .onAppear { findFocused = true }
        // brought into sight once the typing stops: a word being converted (かな) moved the board at each letter
        .task(id: finding) { try? await Task.sleep(for: .milliseconds(400)); if !Task.isCancelled, found == nil { step(0) } }
    }

    /// The match by (0: the first, if the one in sight is gone) brought into sight
    private func step(_ by: Int) {
        let all = hits
        guard !all.isEmpty else { found = nil; return }
        let i = found.flatMap { all.firstIndex(of: $0) }
        let j = i.map { ($0 + by + all.count) % all.count } ?? 0
        found = all[j]
        bring(all[j])
        AccessibilityNotification.Announcement(String(localized: "\(j + 1) / \(all.count) 件")).post()
    }

    /// A match in sight, above the keyboard
    private func bring(_ id: String) {
        if let r = current?.board.frame(.node(id)) { fit(r, animated: true, covered: keyboard) }
    }

    @ViewBuilder private var tools: some View {
        if let b = current?.board {
            let several = b.nodes.filter { many.contains($0.id) }
            toolRow(b, several)
            .labelStyle(BoardTool())
            .controlSize(.large)
            .padding(6)
            .glassEffect(.regular, in: .capsule)
            .padding(.horizontal)
        }
    }

    /// Icons only, scrolled when wider than the phone (nine: a file with lines). Not a row with words: it wraps them
    private func fitting<C: View>(@ViewBuilder _ row: () -> C) -> some View {
        let row = row()
        return ViewThatFits(in: .horizontal) {
            HStack(spacing: 4) { row }
            ScrollView(.horizontal, showsIndicators: false) { HStack(spacing: 4) { row } }
        }
    }

    @ViewBuilder private func toolRow(_ b: Board, _ several: [Board.Node]) -> some View {
        HStack(spacing: 4) {
            if let failed, !showsDraft, stored?.base != ver.version { // the one shown is another version's
                Text(failed).font(.footnote).foregroundStyle(.secondary).padding(.leading, 12).task(id: failures) { await later() }
                Button("もう一度") { attempt += 1 }.buttonStyle(.glass)
            } else if !editable {
                Text(draft != nil ? "下書きは v\(latest) にあります"
                     : Kind(of: library.details[id]?.at(nil)?.entry ?? "") != .board ? "この版に戻すと編集できます" : "最新の版（v\(latest)）で編集できます")
                    .font(.footnote).foregroundStyle(.secondary).padding(.horizontal, 12)
                if draft == nil, let s = stored, s.base == ver.version { // this one, as the latest's draft: saved, it is the latest
                    Button("この版に戻す") { restore(s) }.buttonStyle(.glass)
                }
                if !b.nodes.isEmpty, finding == nil { Button { finding = "" } label: { Label("ボード内を検索", systemImage: "magnifyingglass") } }
            } else if joining != nil {
                Text("つなぐ先をタップ").font(.subheadline).padding(.horizontal, 12)
                Button("やめる") { joining = nil }.buttonStyle(.glass)
            } else if cutting {
                Text("外す線をタップ").font(.subheadline).padding(.horizontal, 12)
                Button("やめる") { cutting = false }.buttonStyle(.glass)
            } else if lassoing {
                Text("囲むところをドラッグ").font(.subheadline).padding(.horizontal, 12)
                Button("やめる") { lassoing = false }.buttonStyle(.glass)
            } else if several.count > 1 {
                fitting {
                    Button { many = [] } label: { Label("選択をやめる", systemImage: "xmark") }
                    Text("\(several.count) 個").font(.subheadline).monospacedDigit().padding(.horizontal, 6)
                    colors(several)
                    Button { duplicate(Set(several.map(\.id))) } label: { Label("複製", systemImage: "plus.square.on.square") }
                    Button { group(Set(several.map(\.id))) } label: { Label("グループにする", systemImage: "rectangle.3.group") }
                    Menu {
                        let ids = Set(several.map(\.id))
                        ForEach([[("左揃え", "left"), ("左右中央", "center"), ("右揃え", "right"), ("上揃え", "top"), ("上下中央", "middle"), ("下揃え", "bottom")],
                                 [("横に等間隔", "h"), ("縦に等間隔", "v")]], id: \.first?.1) { part in
                            Section { ForEach(part, id: \.1) { name, how in Button(LocalizedStringKey(name)) { edit { $0.align(ids, how) } } } }
                        }
                    } label: { Label("整列", systemImage: "align.horizontal.left") }
                    Button(role: .destructive) {
                        edit { b in for n in several { b.delete(n.id) } }
                        many = []
                        feel = Feel(.impact(weight: .medium))
                    } label: { Label("削除", systemImage: "trash") }
                }
            } else if let l = line, let e = b.edges.first(where: { $0.id == l }) {
                Text("両端をドラッグして移動").font(.caption).padding(.horizontal, 6)
                Button { line = nil } label: { Label("選択をやめる", systemImage: "xmark") }
                Button { writing = Writing(id: e.id, text: e.label ?? "", from: draft == nil ? stored : nil, line: true) } label: { Label("文字", systemImage: "character.cursor.ibeam") }
                Menu { // its arrows: none, at the end it goes to, both; or the other way round
                    Picker("矢印", selection: Binding(get: { e.fromArrow ? 2 : e.toArrow ? 1 : 0 }, set: { k in edit { $0.setEnds(e.id, from: k == 2, to: k > 0) } })) {
                        Label("矢印なし", systemImage: "minus").tag(0)
                        Label("片方に矢印", systemImage: "arrow.right").tag(1)
                        Label("両方に矢印", systemImage: "arrow.left.and.right").tag(2)
                    }
                    if e.toArrow != e.fromArrow { Button { edit { $0.reverse(e.id) } } label: { Label("向きを逆に", systemImage: "arrow.left.arrow.right") } }
                } label: { Label("矢印", systemImage: e.fromArrow ? "arrow.left.and.right" : e.toArrow ? "arrow.right" : "minus") }
                palette(e.color) { b, c in b.setEdgeColor(e.id, c) }
                Button(role: .destructive) { edit { $0.disconnect(e.id) }; line = nil } label: { Label("外す", systemImage: "scissors") }
            } else if let s = selected, let n = b.nodes.first(where: { $0.id == s }) {
                fitting { picked(n, b) }
            } else {
                Button { inking = Inking(node: nil, file: nil, strokes: []) } label: { Label("手書き", systemImage: "scribble.variable") }
                    .labelStyle(.titleAndIcon).padding(.horizontal, 8) // a squiggle alone wasn't found
                if !b.nodes.isEmpty { Button { lassoing = true } label: { Label("囲む", systemImage: "rectangle.dashed") } }
                if !b.nodes.isEmpty, finding == nil { Button { finding = "" } label: { Label("ボード内を検索", systemImage: "magnifyingglass") } }
                Button { add() } label: { Label("メモを追加", systemImage: "plus") }.buttonStyle(.glassProminent).tint(.filled)
                    .labelStyle(.iconOnly) // its own shape is large enough
            }
        }
    }

    /// One color for them all (なし: none); checked, the one they all have
    private func colors(_ ns: [Board.Node]) -> some View {
        palette(Set(ns.map(\.color)).count == 1 ? ns.first?.color : nil) { b, c in for n in ns { b.setColor(n.id, c) } }
    }

    /// The colors to pick from (なし: none), now checked
    private func palette(_ now: String?, _ set: @escaping (inout Board, String?) -> Void) -> some View {
        Menu {
            Button("なし") { edit { set(&$0, nil) } }
            ForEach(Array(zip(Board.presets, [String(localized: "赤"), String(localized: "オレンジ"), String(localized: "黄"),
                                                 String(localized: "緑"), String(localized: "水色"), String(localized: "紫")])), id: \.0) { c, name in
                Button { edit { set(&$0, c) } } label: {
                    Label { Text(name) } icon: { Image(systemName: now == c ? "checkmark.circle.fill" : "circle.fill").foregroundStyle(Color(hex: Board.hex(c) ?? "")) }
                }
            }
        } label: { Label("色", systemImage: "paintpalette") }
    }

    /// What can be done to the node selected
    @ViewBuilder private func picked(_ n: Board.Node, _ b: Board) -> some View {
        Button { selected = nil } label: { Label("選択をやめる", systemImage: "xmark") } // away from 削除, at the other end
        if n.type == "text" || n.type == "group" {
            Button { write(n) } label: { Label("書く", systemImage: "pencil") }
        }
        if n.type == "file", picture(n) == nil, drawn(n) == nil, ink(n) == nil { // the name on its card
            Button { write(n) } label: { Label("名前", systemImage: "character.cursor.ibeam") }
        }
        if ink(n) != nil {
            Button { editInk(n) } label: { Label("手書きを編集", systemImage: "pencil.tip.crop.circle") }
        }
        if n.type == "link", let u = n.url.flatMap(URL.init(string:)), ["http", "https"].contains(u.scheme?.lowercased() ?? "") {
            Button { openURL(u) } label: { Label("開く", systemImage: "safari") }
        }
        if let u = opening(n), let f = n.file {
            Button { opened = OpenedFile(url: u, name: (f as NSString).lastPathComponent, title: n.given) } label: { Label("開く", systemImage: "doc.viewfinder") }
        }
        colors([n])
        Button { joining = n.id; selected = nil } label: { Label("つなぐ", systemImage: "arrow.right") }
        Button { next(n.id) } label: { Label("次のメモ", systemImage: "arrow.turn.down.right") }
        Button { duplicate([n.id]) } label: { Label("複製", systemImage: "plus.square.on.square") }
        if b.edges.contains(where: { $0.from == n.id || $0.to == n.id }) { // which one: tapped on the board
            Button { cutting = true } label: { Label("線を外す", systemImage: "scissors") }
        }
        Button(role: .destructive) { delete(n) } label: { Label("削除", systemImage: "trash") }
    }
}

struct OpenedFile: Identifiable {
    let url: URL
    let name: String
    var title: String? // the name given its node (名前)
    var id: URL { url }
}

/// A file node's file (or one a link leads to), as its artifact would show it: a page (its links to the files host kept here), a video in
/// the system's player, anything else to share or open in another app (WebKit would show a blank page)
struct OpenedFileSheet: View {
    let file: OpenedFile
    @State private var drawn = false
    @State private var playhead = Playhead()
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            Group {
                switch Kind(of: file.name) {
                case .video where !file.name.lowercased().hasSuffix(".webm"): // AVPlayer plays no WebM; the page does
                    VideoView(url: file.url, playhead: playhead)
                case .audio:
                    SoundView(url: file.url, title: file.title ?? file.name, playhead: playhead)
                case .file:
                    ContentUnavailableView {
                        Label(file.title ?? file.name, systemImage: Kind.file.symbol)
                    } actions: {
                        ShareLink(item: file.url) { Text("開く・共有") }
                    }
                default:
                    WebView(url: file.url, inPlace: true) { drawn = true }
                        .overlay { if !drawn { ProgressView() } }
                }
            }
            .ignoresSafeArea(edges: .bottom)
            .navigationTitle(file.title ?? file.name).navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("閉じる") { dismiss() } } }
        }
    }
}

/// A tool's icon in a 44-point square, its name for VoiceOver (a bare icon button is the icon's size)
private struct BoardTool: LabelStyle {
    func makeBody(configuration: Configuration) -> some View {
        Label(configuration).labelStyle(.iconOnly).frame(minWidth: 44, minHeight: 44).contentShape(Rectangle())
    }
}

/// The handwriting editor open: on a node's strokes (and the file it showed), or none (new handwriting)
private struct Inking: Identifiable {
    let id = UUID()
    let node: String?
    let file: String?
    let strokes: [InkStroke]
}

private struct InkRefused: LocalizedError {
    var errorDescription: String? { String(localized: "いまはこのボードを編集できません（新しい版を読み込み中か、最新の版ではありません）。少し待って、もう一度「完了」を押してください。") }
}

private struct Writing: Identifiable {
    let id: String
    let text: String
    var new = false // a note just added
    var from: BoardDraft? // the version read, when it was written with no draft
    var line = false // an edge's words, not a node's text

    /// The text put on a board: the node's, or the edge's words
    func put(_ text: String) -> (inout Board) -> Void {
        { line ? $0.setLabel(id, text) : $0.setText(id, text) }
    }
}

/// A node's text, written in a sheet. Kept when the sheet is swiped away, as with 完了, and as the app goes to
/// the background (iOS may close it there); not with キャンセル.
private struct BoardText: View {
    @State var text: String
    var title: LocalizedStringKey = "メモ"
    let done: (String) -> Void
    let cancelled: (_ kept: Bool) -> Void // kept: written as the app went to the background
    @Environment(Library.self) private var library
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.dismiss) private var dismiss
    @FocusState private var focused: Bool
    @State private var cancel = false
    @State private var kept = false
    @State private var opened: String?

    var body: some View {
        NavigationStack {
            TextEditor(text: $text)
                .focused($focused)
                .padding(.horizontal)
                .navigationTitle(title)
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) { Button("キャンセル") { cancel = true; dismiss() } }
                    ToolbarItem(placement: .confirmationAction) { Button("完了") { dismiss() } }
                }
        }
        .presentationDetents([.medium, .large])
        .onAppear { focused = true; opened = opened ?? text }
        .onDisappear { if cancel { cancelled(kept) } else { done(text) } }
        .onChange(of: scenePhase) { _, now in
            if now == .background { if text != opened { kept = true }; done(text); library.keepDrafts() } // after the app's own keepDrafts, maybe
        }
    }
}

/// A node as the server's page draws it: a note's text (its headings bold, its lists with bullets), a group's
/// label over its tint, a file's picture (drawn here and not saved yet, or the version's) or name, a link
private struct NodeFace: View {
    let node: Board.Node
    let scale: CGFloat
    let ink: InkFace.Source?
    let picture: URL?
    let drawn: UIImage?
    let card: Card?

    /// A file of the version shown, not a picture: its cover (none for most kinds, or where the server can't make
    /// one), and its kind's color
    struct Card { let cover: URL?; let color: String }

    var body: some View {
        let s = scale, tint = Board.hex(node.color).map { Color(hex: $0) }
        let shape = RoundedRectangle(cornerRadius: 10 * s, style: .continuous)
        ZStack(alignment: .topLeading) {
            if node.type == "group" {
                shape.fill((tint ?? .secondary).opacity(0.08))
            } else {
                shape.fill(Color(uiColor: .secondarySystemGroupedBackground))
                shape.fill((tint ?? .clear).opacity(0.14))
            }
            if 15 * s >= 3 { // smaller can't be read: not laid out
                switch node.type {
                case "group":
                    Text(node.label ?? "").font(.system(size: 17 * s, weight: .semibold)).padding(10 * s)
                case "file":
                    if let ink {
                        InkFace(source: ink, name: name)
                    } else if let drawn {
                        Image(uiImage: drawn).resizable().scaledToFit().frame(maxWidth: .infinity, maxHeight: .infinity)
                    } else if let picture {
                        CachedImage(url: picture) { p in
                            if let i = p.image { i.resizable().scaledToFit() } else if p.error == nil { ProgressView() }
                        }
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                    } else if let card {
                        cardFace(card)
                    } else {
                        Label(given ?? name, systemImage: "doc").font(.system(size: 14 * s)).padding(10 * s)
                    }
                case "link":
                    Label(node.url ?? "", systemImage: "link").font(.system(size: 14 * s)).foregroundStyle(.tint).padding(10 * s)
                default: // a note, and a kind of node this app doesn't know (its box)
                    Text(BoardTexts.of(node.text)).font(.system(size: 15 * s)).padding(.horizontal, 12 * s).padding(.vertical, 10 * s)
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .clipShape(shape)
        .overlay { shape.strokeBorder(tint ?? Color(uiColor: .separator), lineWidth: max(1, 2 * s)) }
    }

    /// A file node's name: its file's, without folders, as the page's card says it
    private var name: String { ((node.file ?? "") as NSString).lastPathComponent }
    private var given: String? { node.given }

    /// As the page's card: the cover from its top, under it the kind's symbol, the name and the kind
    private func cardFace(_ card: Card) -> some View {
        let s = scale, kind = Kind(of: name), ext = (name as NSString).pathExtension, title = (name as NSString).deletingPathExtension
        return VStack(spacing: 0) {
            if let cover = card.cover {
                Color.clear // takes the room left, whatever the picture's own size (filled, it would push the card past its node)
                    .overlay(alignment: .top) {
                        CachedImage(url: cover) { p in
                            if let i = p.image { i.resizable().scaledToFill().background(.white) }
                            else if p.error == nil { ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity) }
                            else { Image(systemName: kind.symbol).font(.system(size: 40 * s)).foregroundStyle(.secondary).frame(maxWidth: .infinity, maxHeight: .infinity) }
                        }
                    }
                    .clipped()
                Divider()
            }
            HStack(spacing: 8 * s) {
                Image(systemName: kind.symbol).font(.system(size: 20 * s)).foregroundStyle(Color(hex: card.color))
                VStack(alignment: .leading, spacing: 1 * s) {
                    Text(given ?? (title.isEmpty ? name : title)).font(.system(size: 14 * s, weight: .semibold)).lineLimit(1)
                    Text(kind == .file && !ext.isEmpty ? ext.uppercased() : kind.label).font(.system(size: 12 * s)).foregroundStyle(.secondary)
                }
            }
            .padding(10 * s)
            .frame(maxWidth: .infinity, maxHeight: card.cover == nil ? .infinity : nil, alignment: .leading)
        }
    }
}

/// Handwriting not saved yet, read once (a pinch draws each node again at every step); a name is one file
@MainActor private enum BoardInks {
    private static let kept = NSCache<NSString, UIImage>()
    private final class Box { let strokes: [InkStroke]?; init(_ s: [InkStroke]?) { strokes = s } }
    private static let inks = NSCache<NSString, Box>()

    static func strokes(_ name: String, _ data: Data) -> [InkStroke]? {
        if let b = inks.object(forKey: name as NSString) { return b.strokes }
        let s = Ink.parse(data)
        inks.setObject(Box(s), forKey: name as NSString)
        return s
    }

    static func of(_ name: String, _ png: Data) -> UIImage? {
        if let i = kept.object(forKey: name as NSString) { return i }
        guard let i = UIImage(data: png) else { return nil }
        kept.setObject(i, forKey: name as NSString)
        return i
    }
}

/// Notes' text as drawn, kept: a pinch draws each note again at every step
@MainActor private enum BoardTexts {
    private final class Box { let text: AttributedString; init(_ t: AttributedString) { text = t } }
    private static let kept = NSCache<NSString, Box>()

    static func of(_ s: String) -> AttributedString {
        if let b = kept.object(forKey: s as NSString) { return b.text }
        let t = boardText(s)
        kept.setObject(Box(t), forKey: s as NSString)
        return t
    }
}

/// A note's Markdown as a note shows it: inline marks, a heading's line bold, a list's lines with bullets
func boardText(_ s: String) -> AttributedString {
    var out = AttributedString()
    for (i, line) in s.split(separator: "\n", omittingEmptySubsequences: false).enumerated() {
        if i > 0 { out += AttributedString("\n") }
        var l = String(line), heading = false
        if let r = l.range(of: #"^#{1,6}\s+"#, options: .regularExpression) {
            l.removeSubrange(r)
            heading = true
        } else if let r = l.range(of: #"^\s*[-*+]\s+"#, options: .regularExpression) {
            l.replaceSubrange(r, with: "• ")
        }
        var a = (try? AttributedString(markdown: l, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace))) ?? AttributedString(l)
        a.link = nil // a board is anyone's on the tailnet: its links (tel:, shortcuts:, this app's) aren't taps here
        if heading { a.inlinePresentationIntent = .stronglyEmphasized }
        out += a
    }
    return out
}

/// Read-only comparison. Both branches start at the persisted base; overlap is not a claim of contradiction.
private struct BoardConflictSheet: View {
    @Environment(Library.self) private var library
    @Environment(\.dismiss) private var dismiss
    let request: BoardConflictRequest
    let files: URL
    let overwrite: (BoardConflictReview) -> Void
    let discard: () -> Void
    @State private var review: BoardConflictReview?
    @State private var failure: String?
    @State private var attempt = 0
    @State private var discarding = false

    var body: some View {
        NavigationStack {
            List {
                Section {
                    Text("下書きはそのままです。上書きしても、出た版は版の一覧に残ります。")
                    Text("自動では統合しません。同じ項目の両方での変更は、矛盾するとは限りません。上書きすると下書きのボード全体を保存します。")
                }
                if !library.isCurrent(request) {
                    Text(BoardReviewError.stale.localizedDescription).foregroundStyle(Color.accentColor)
                } else if let review {
                    if let latest = review.latest, let draft = review.draft {
                        let board = review.board ?? review.latestVersion
                        if review.page { Section { Text("最新版 v\(review.latestVersion) はボードではないため、ボードの v\(board) と比べます。") } }
                        changes(latest, title: review.page ? String(localized: "元の版 v\(request.draft.base) → v\(board)") : String(localized: "元の版 v\(request.draft.base) → 最新 v\(board)"), shared: review.shared)
                        changes(draft, title: String(localized: "元の版 v\(request.draft.base) → 下書き"), shared: review.shared)
                    } else {
                        Section {
                            Text(review.page ? String(localized: "最新版はボードではないため比較できません") : BoardReviewError.unavailable.localizedDescription)
                            Text("比較せずに上書きできます。")
                        }
                    }
                } else if let failure {
                    Section {
                        Text("比較できません。下書きを残したまま、もう一度試せます。")
                        Text(verbatim: failure).font(.caption).foregroundStyle(.secondary)
                        Button("もう一度") { attempt += 1 }
                    }
                } else {
                    ProgressView("変更を読み込み中…")
                }
                Section {
                    Button("上書きして保存", role: .destructive) { if let review { overwrite(review) } }
                        .disabled(review == nil || !library.isCurrent(request))
                    Button("下書きを捨てる", role: .destructive) { discarding = true }
                        .disabled(!library.isCurrent(request))
                        .confirmationDialog("下書きを捨てますか？", isPresented: $discarding, titleVisibility: .visible) {
                            Button("下書きを捨てる", role: .destructive, action: discard)
                        }
                }
            }
            .navigationTitle("変更を確認")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("キャンセル") { dismiss() } } }
            .task(id: attempt) {
                review = nil
                failure = nil
                do {
                    let result = try await library.review(request, files: files)
                    try Task.checkCancellation()
                    review = result
                } catch {
                    if !Task.isCancelled { failure = Library.say(error) }
                }
            }
        }
    }

    private func changes(_ changes: BoardChanges, title: String, shared: Set<String>) -> some View {
        Section {
            if changes.items.isEmpty { Text("変更なし").foregroundStyle(.secondary) }
            ForEach(changes.items) { item in
                DisclosureGroup {
                    ForEach(BoardChanges.Category.allCases, id: \.self) { category in
                        let fields = item.fields.filter { $0.category == category }
                        if !fields.isEmpty {
                            Text(category.label).font(.subheadline.bold())
                            ForEach(fields) { field in
                                VStack(alignment: .leading, spacing: 6) {
                                    Text(verbatim: field.id).font(.caption.monospaced()).foregroundStyle(.secondary)
                                    Text("変更前").font(.caption.bold())
                                    Text(verbatim: BoardChanges.Field.text(field.before))
                                    Text("変更後").font(.caption.bold())
                                    Text(verbatim: BoardChanges.Field.text(field.after))
                                }
                                .font(.callout).textSelection(.enabled)
                            }
                        }
                    }
                } label: {
                    VStack(alignment: .leading, spacing: 4) {
                        if let title = item.title { Text(verbatim: title).lineLimit(2) }
                        Text(verbatim: "\(item.label) · \(item.key) · \(item.action)")
                            .font(item.title == nil ? .body : .caption)
                            .foregroundStyle(item.title == nil ? .primary : .secondary)
                        Text(item.fields.map(\.category).reduce(into: [String]()) { result, category in
                            if !result.contains(category.label) { result.append(category.label) }
                        }.joined(separator: " / ")).font(.caption).foregroundStyle(.secondary)
                        if shared.contains(item.id) { Text("両方で変更").font(.caption.bold()).foregroundStyle(Color.accentColor) }
                    }
                }
            }
        } header: { Text(verbatim: title) }
    }
}
