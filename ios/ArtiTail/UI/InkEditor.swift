import PencilKit
import SwiftUI

/// What 完了 came to: saved (the editor closes), or a newer version saved elsewhere, to save over or not (asked)
enum InkDone: Sendable { case close, ask(Int) }

/// Ink (a whiteboard, or handwriting on a board) drawn on, full screen (a sheet would close on a stroke down): a
/// finger or Apple Pencil, on paper drawn light whatever the phone's mode, so the colors kept are light mode's.
/// PencilKit's own data is never kept: Done turns its strokes into the .ink format (InkPK).
struct InkEditor: View {
    let title: String
    let strokes: [InkStroke]
    /// The strokes written; over: the version the owner said to save over. Thrown: said, and the editor stays open
    let done: @MainActor ([InkStroke], _ over: Int?) async throws -> InkDone
    @Environment(\.dismiss) private var dismiss
    @State private var box = InkBox()
    @State private var changed = false
    @State private var asking = false
    @State private var busy = false
    @State private var newer: (version: Int, strokes: [InkStroke])?
    @State private var error: String?

    var body: some View {
        NavigationStack {
            InkCanvas(box: box, strokes: strokes, changed: $changed)
                .allowsHitTesting(!busy) // being saved: what it saves is what is drawn
                .ignoresSafeArea(edges: .bottom)
                .navigationTitle(title)
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("キャンセル") { if changed { asking = true } else { dismiss() } }
                            .disabled(busy)
                            .confirmationDialog("書いたものを捨てますか？", isPresented: $asking, titleVisibility: .visible) {
                                Button("捨てる", role: .destructive) { dismiss() }
                            }
                    }
                    ToolbarItem(placement: .confirmationAction) {
                        Button { finish() } label: { if busy { ProgressView() } else { Text("完了") } }.disabled(busy)
                    }
                }
                .alert(Text("ほかで新しい版 v\(newer?.version ?? 0) が保存されています。この下書きで上書きしますか？"),
                       isPresented: Binding(get: { newer != nil }, set: { if !$0 { newer = nil } })) {
                    Button("上書き", role: .destructive) { if let n = newer { finish(n.strokes, over: n.version) } }
                    Button("キャンセル", role: .cancel) {}
                }
                .alert("保存できませんでした", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {} message: { Text(error ?? "") }
        }
        .preferredColorScheme(.light) // white paper, in this cover only
        .interactiveDismissDisabled()
        .task { box.canvas.becomeFirstResponder() } // the tool picker shows with it
    }

    private func finish(_ given: [InkStroke]? = nil, over: Int? = nil) {
        let ss = given ?? InkPK.strokes(box.canvas.drawing.strokes, box.seed)
        guard Ink.parse(Ink.data(ss)) != nil else { // one the server would refuse: still here to take some away
            error = String(localized: "線か点が多すぎて保存できません（線は 20000 本、点は 50 万個まで）")
            return
        }
        busy = true
        Task {
            defer { busy = false }
            do {
                switch try await done(ss, over) {
                case .close: dismiss()
                case .ask(let v): newer = (v, ss)
                }
            } catch {
                self.error = Library.say(error)
            }
        }
    }
}

/// The canvas, its tool picker, and what it was seeded with (kept for Done)
@MainActor final class InkBox {
    let canvas = InkCanvasView()
    let picker = InkPK.picker()
    var seed = InkPK.Seed(strokes: [])
}

/// PencilKit's canvas, first shown with all its strokes in sight
final class InkCanvasView: PKCanvasView {
    var showing: CGRect? // to fit once it has a size

    override func layoutSubviews() {
        super.layoutSubviews()
        guard let r = showing, bounds.width > 0 else { return }
        showing = nil
        let k = min(maximumZoomScale, max(minimumZoomScale, min(1, bounds.width / r.width, bounds.height / r.height)))
        zoomScale = k
        contentOffset = CGPoint(x: r.midX * k - bounds.width / 2, y: r.midY * k - bounds.height / 2)
    }
}

/// Any finger draws (by default only Apple Pencil does while the tool picker is hidden); two move and zoom
private struct InkCanvas: UIViewRepresentable {
    let box: InkBox
    let strokes: [InkStroke]
    @Binding var changed: Bool

    func makeUIView(context: Context) -> InkCanvasView {
        let canvas = box.canvas
        box.seed = InkPK.Seed(strokes: strokes)
        canvas.drawing = box.seed.drawing
        canvas.contentSize = box.seed.size
        canvas.minimumZoomScale = 0.2
        canvas.maximumZoomScale = 5
        canvas.showing = box.seed.shown
        canvas.drawingPolicy = .anyInput
        canvas.overrideUserInterfaceStyle = .light
        canvas.backgroundColor = .white
        canvas.isOpaque = true
        canvas.delegate = context.coordinator
        box.picker.colorUserInterfaceStyle = .light
        box.picker.overrideUserInterfaceStyle = .light
        box.picker.addObserver(canvas)
        box.picker.setVisible(true, forFirstResponder: canvas)
        return canvas
    }

    func updateUIView(_ canvas: InkCanvasView, context: Context) {}

    func makeCoordinator() -> Coordinator { Coordinator(changed: $changed) }

    @MainActor final class Coordinator: NSObject, PKCanvasViewDelegate {
        let changed: Binding<Bool>
        init(changed: Binding<Bool>) { self.changed = changed }

        func canvasViewDrawingDidChange(_ canvas: PKCanvasView) {
            changed.wrappedValue = true
            // Room to go on to the right and below (the left and the top have InkPK.margin)
            let b = canvas.drawing.bounds, k = canvas.zoomScale, m = InkPK.margin / 2
            let want = CGSize(width: max(canvas.contentSize.width, (b.maxX + m) * k), height: max(canvas.contentSize.height, (b.maxY + m) * k))
            if !b.isNull, want != canvas.contentSize { canvas.contentSize = want }
        }
    }
}

/// Our strokes in PencilKit and back. PencilKit can't show a point left of or above its top left: the strokes go in
/// shifted by margin past their box, and come back shifted back. A stroke not touched in the editor comes back as it
/// went in (PencilKit's path is a B-spline, sampled again it would change every time): each one goes in with
/// randomSeed its place + 1, which PencilKit keeps.
enum InkPK {
    /// Room around the strokes. ponytail: fixed on the left and the top; shift the drawing on the fly if it is short
    static let margin: CGFloat = 1500
    static let sample: CGFloat = 2 // points apart, as a changed stroke is read (farther on a long one: 20000 at most)
    static let simplify: CGFloat = 0.35

    struct Seed {
        let strokes: [InkStroke]
        let shift: CGVector
        let drawing: PKDrawing
        let size: CGSize // the canvas's
        let shown: CGRect // the strokes, on it

        init(strokes: [InkStroke]) {
            self.strokes = strokes
            let b = Ink.bounds(strokes)
            shift = CGVector(dx: margin - b.minX, dy: margin - b.minY)
            size = CGSize(width: b.width + 2 * margin, height: b.height + 2 * margin)
            shown = CGRect(x: margin, y: margin, width: b.width, height: b.height)
            let shift = shift
            drawing = PKDrawing(strokes: strokes.enumerated().map { i, s in
                PKStroke(ink: PKInk(InkPK.type(s.tool), color: InkPK.color(s.color)), path: InkPK.path(s, shift), randomSeed: UInt32(i + 1))
            })
        }
    }

    static func type(_ tool: String) -> PKInk.InkType { tool == "marker" ? .marker : .monoline }
    /// Ours of PencilKit's: a marker, else a pen (monoline comes back from PencilKit's data as pen)
    static func tool(_ type: PKInk.InkType) -> String { type == .marker ? "marker" : "pen" }

    /// A stroke's points as PencilKit's (a dot: the point twice)
    static func path(_ s: InkStroke, _ shift: CGVector) -> PKStrokePath {
        let p = s.pairs, pts = p.count == 1 ? p + p : p
        return PKStrokePath(controlPoints: pts.enumerated().map { i, q in
            PKStrokePoint(location: CGPoint(x: q.x + shift.dx, y: q.y + shift.dy), timeOffset: TimeInterval(i) * 0.01,
                          size: CGSize(width: s.width, height: s.width), opacity: 1, force: 1, azimuth: 0, altitude: .pi / 2)
        }, creationDate: Date(timeIntervalSince1970: 0))
    }

    /// Ink is the text's color: black on the light paper
    static func color(_ c: String) -> UIColor {
        guard let h = Ink.hex(c), let v = UInt32(h.dropFirst(), radix: 16) else { return .black }
        return UIColor(red: CGFloat(v >> 16 & 0xff) / 255, green: CGFloat(v >> 8 & 0xff) / 255, blue: CGFloat(v & 0xff) / 255, alpha: 1)
    }

    /// A color as a stroke's: near black is ink, near a preset that preset, else #rrggbb (light mode's, in sRGB)
    static func id(_ c: UIColor) -> String {
        var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0, a: CGFloat = 0
        c.resolvedColor(with: UITraitCollection(userInterfaceStyle: .light)).getRed(&r, green: &g, blue: &b, alpha: &a)
        let v = [r, g, b].map { min(1, max(0, $0)) }
        if v.allSatisfy({ $0 < 0.2 }) { return "ink" }
        for p in Board.presets {
            var q: CGFloat = 0, w: CGFloat = 0, e: CGFloat = 0
            color(p).getRed(&q, green: &w, blue: &e, alpha: &a)
            if zip(v, [q, w, e]).allSatisfy({ abs($0 - $1) <= 0.04 }) { return p }
        }
        return String(format: "#%02x%02x%02x", Int((v[0] * 255).rounded()), Int((v[1] * 255).rounded()), Int((v[2] * 255).rounded()))
    }

    /// The tools, ours only: a pen of one width (monoline), a marker, the erasers (whole strokes, or what is rubbed),
    /// the lasso. None of a width that varies within a stroke, which the format can't keep.
    @MainActor static func picker() -> PKToolPicker {
        PKToolPicker(toolItems: [PKToolPickerInkingItem(type: .monoline, color: .black, width: 4), PKToolPickerInkingItem(type: .marker, color: color("3"), width: 18),
                                 PKToolPickerEraserItem(type: .vector), PKToolPickerEraserItem(type: .bitmap), PKToolPickerLassoItem()])
    }

    /// The canvas's strokes as ours: one that went in, seen for the first time and not changed, as it went in; one
    /// changed (moved, resized, recolored) read again, its id kept; one partly erased in pieces, a copy (the lasso's)
    /// and a new one with ids of their own
    static func strokes(_ pk: [PKStroke], _ seed: Seed) -> [InkStroke] {
        var seen = Set<Int>(), out: [InkStroke] = []
        for s in pk {
            let i = Int(s.randomSeed) - 1
            let known = seed.strokes.indices.contains(i) && seen.insert(i).inserted
            if known, untouched(s, seed.strokes[i], seed.shift) {
                out.append(seed.strokes[i])
                continue
            }
            let t = s.transform, scale = sqrt(abs(t.a * t.d - t.b * t.c))
            let kind = tool(s.ink.inkType), color = id(s.ink.color)
            let clamp = { (v: CGFloat) in Ink.round(min(Ink.maxCoord, max(-Ink.maxCoord, v))) }
            // One that went in, moved, resized or recolored (its path as it went in): its own points, moved as it was
            if known, s.mask == nil, s.path.count == max(2, seed.strokes[i].points.count / 2) {
                let o = seed.strokes[i]
                let pts = stride(from: 0, to: o.points.count - 1, by: 2).map { CGPoint(x: o.points[$0], y: o.points[$0 + 1]) }
                out.append(InkStroke(id: o.id, tool: kind, color: color, width: t == .identity ? o.width : Ink.round(min(200, max(0.5, o.width * scale))),
                                     points: pts.flatMap { p in
                                         let q = CGPoint(x: p.x + seed.shift.dx, y: p.y + seed.shift.dy).applying(t)
                                         return t == .identity ? [p.x, p.y] : [clamp(q.x - seed.shift.dx), clamp(q.y - seed.shift.dy)]
                                     }))
                continue
            }
            let sizes = s.path.map { max($0.size.width, $0.size.height) }
            let width = Ink.round(min(200, max(0.5, (sizes.isEmpty ? 4 : sizes.reduce(0, +) / CGFloat(sizes.count)) * scale)))
            // Read again every 2 points, farther on a long path (20000 points at most): a long one isn't read into millions
            var length: CGFloat = 0
            for k in s.path.indices.dropFirst() { length += hypot(s.path[k].location.x - s.path[k - 1].location.x, s.path[k].location.y - s.path[k - 1].location.y) }
            let step = max(sample, length / 20000)
            let pieces = s.mask == nil ? [s.path.interpolatedPoints(by: .distance(step))]
                : s.maskedPathRanges.map { s.path.interpolatedPoints(in: $0, by: .distance(step)) }
            for piece in pieces {
                var pts = Ink.simplify(piece.map { p in
                    let q = p.location.applying(t)
                    return CGPoint(x: clamp(q.x - seed.shift.dx), y: clamp(q.y - seed.shift.dy))
                }, simplify)
                if pts.count == 2, pts[0] == pts[1] { pts.removeLast() } // a dot
                guard !pts.isEmpty else { continue }
                out.append(InkStroke(id: Board.newID(), tool: kind, color: color, width: width,
                                     points: pts.flatMap { [$0.x, $0.y] }))
            }
        }
        return out
    }

    /// As it went in: the same kind, color, place and points, not masked
    private static func untouched(_ s: PKStroke, _ o: InkStroke, _ shift: CGVector) -> Bool {
        guard s.transform == .identity, s.mask == nil, tool(s.ink.inkType) == o.tool, id(s.ink.color) == id(color(o.color)),
              s.path.count == max(2, o.points.count / 2), let first = s.path.first else { return false }
        return abs(first.location.x - (o.points[0] + shift.dx)) < 0.01 && abs(first.location.y - (o.points[1] + shift.dy)) < 0.01
    }
}
