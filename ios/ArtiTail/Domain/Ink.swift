import CoreGraphics
import Foundation

/// One stroke of ink (a .ink file: a whiteboard, or the owner's handwriting on a board), as store.ParseInk reads it.
/// tool: pen or marker (drawn at 35 %). color: "ink" (the text's), "1"–"6" (the board's presets) or #rrggbb.
/// points: x0, y0, x1, y1, …
struct InkStroke: Sendable, Hashable {
    var id: String
    var tool: String
    var color: String
    var width: Double
    var points: [Double]

    var pairs: [CGPoint] { stride(from: 0, to: points.count - 1, by: 2).map { CGPoint(x: points[$0], y: points[$0 + 1]) } }
}

/// The .ink format (internal/store/ink.go, ui/js/15-ink.js): read only as the server would take it, written the same,
/// bounded and drawn alike, merged by stroke
enum Ink {
    static let empty = Data(#"{"ink":1,"strokes":[]}"#.utf8 + [0x0a])
    static let maxBytes = 4 << 20, maxStrokes = 20000, maxPoints = 500_000, maxCoord = 1e6
    static let markerAlpha = 0.35

    /// The strokes of a .ink file, or nil for one the server would refuse (a backup's may not have been checked).
    /// JSONDecoder refuses what follows the JSON, and null where a value is decoded.
    static func parse(_ data: Data) -> [InkStroke]? {
        guard data.count <= maxBytes, let f = try? JSONDecoder().decode(File.self, from: data) else { return nil }
        var ids = Set<String>(), n = 0
        for s in f.strokes {
            guard s.id.wholeMatch(of: /[A-Za-z0-9_-]{1,64}/) != nil, ids.insert(s.id).inserted, ["pen", "marker"].contains(s.tool),
                  s.color == "ink" || Board.hex(s.color) != nil, s.width >= 0.5, s.width <= 200,
                  s.points.count >= 2, s.points.count % 2 == 0, s.points.allSatisfy({ abs($0) <= maxCoord }) else { return nil }
            n += s.points.count / 2
            if n > maxPoints { return nil }
        }
        return f.strokes
    }

    /// The file of strokes, their numbers as they are: one drawn here is to a tenth already (round), one not
    /// touched as it came
    static func data(_ strokes: [InkStroke]) -> Data {
        func num(_ v: Double) -> String { v == v.rounded() && abs(v) < 1e15 ? String(Int(v)) : String(v) }
        let body = strokes.map { s in
            #"{"id":"\#(s.id)","tool":"\#(s.tool)","color":"\#(s.color)","width":\#(num(s.width)),"points":[\#(s.points.map(num).joined(separator: ","))]}"#
        }
        return Data((#"{"ink":1,"strokes":["# + body.joined(separator: ",") + "]}\n").utf8)
    }

    /// To a tenth, as written (no -0)
    static func round(_ v: Double) -> Double { (v * 10).rounded() / 10 + 0 }

    /// The box the strokes take, their widths and 16 around (as store.InkBounds); 0 0 1 1 for none
    static func bounds(_ strokes: [InkStroke]) -> CGRect {
        var x0 = Double.infinity, y0 = Double.infinity, x1 = -Double.infinity, y1 = -Double.infinity
        for s in strokes {
            let r = s.width / 2
            for i in stride(from: 0, to: s.points.count - 1, by: 2) {
                x0 = min(x0, s.points[i] - r); y0 = min(y0, s.points[i + 1] - r)
                x1 = max(x1, s.points[i] + r); y1 = max(y1, s.points[i + 1] + r)
            }
        }
        guard x0.isFinite else { return CGRect(x: 0, y: 0, width: 1, height: 1) }
        return CGRect(x: x0 - 16, y: y0 - 16, width: x1 - x0 + 32, height: y1 - y0 + 32)
    }

    /// A curve through the points' midpoints (as store.inkPath): a quadratic to each midpoint, the point between its
    /// control, a line to the last. One point: nil (a dot, drawn as a circle)
    static func path(_ s: InkStroke) -> CGPath? {
        let p = s.pairs
        guard p.count > 1 else { return nil }
        let path = CGMutablePath()
        path.move(to: p[0])
        for i in 1..<(p.count - 1) {
            path.addQuadCurve(to: CGPoint(x: (p[i].x + p[i + 1].x) / 2, y: (p[i].y + p[i + 1].y) / 2), control: p[i])
        }
        path.addLine(to: p[p.count - 1])
        return path
    }

    /// A stroke's color as #rrggbb; nil for ink (the text's color, dark or light)
    static func hex(_ color: String) -> String? { color == "ink" ? nil : Board.hex(color) }

    /// Distance from p to the segment a–b
    private static func distance(_ p: CGPoint, _ a: CGPoint, _ b: CGPoint) -> CGFloat {
        let dx = b.x - a.x, dy = b.y - a.y, l = dx * dx + dy * dy
        let t = l > 0 ? max(0, min(1, ((p.x - a.x) * dx + (p.y - a.y) * dy) / l)) : 0
        return hypot(p.x - a.x - t * dx, p.y - a.y - t * dy)
    }

    /// Fewer points, the line kept within eps (Ramer–Douglas–Peucker, without recursion)
    static func simplify(_ pts: [CGPoint], _ eps: CGFloat) -> [CGPoint] {
        guard pts.count > 2 else { return pts }
        var keep = [Bool](repeating: false, count: pts.count), stack = [(0, pts.count - 1)]
        keep[0] = true; keep[pts.count - 1] = true
        while let (i, j) = stack.popLast() {
            var far: CGFloat = 0, at = -1
            for k in (i + 1)..<j { let d = distance(pts[k], pts[i], pts[j]); if d > far { far = d; at = k } }
            if far > eps { keep[at] = true; stack += [(i, at), (at, j)] }
        }
        return pts.indices.filter { keep[$0] }.map { pts[$0] }
    }

    /// Three ways merged (as the page's inkMerge): base (what the editor opened), mine (the editor's), theirs (the
    /// latest). Each stroke touched (added, removed or changed) on one side at most, else nil (the owner is asked).
    /// The result: theirs, less what I removed, mine where I changed, then what I added.
    static func merge(base: [InkStroke], mine: [InkStroke], theirs: [InkStroke]) -> [InkStroke]? {
        func map(_ l: [InkStroke]) -> [String: InkStroke] { Dictionary(l.map { ($0.id, $0) }) { a, _ in a } }
        let b = map(base), m = map(mine), t = map(theirs)
        func touched(_ x: [String: InkStroke]) -> Set<String> { Set(b.keys).union(x.keys).filter { b[$0] != x[$0] } }
        let tm = touched(m), tt = touched(t)
        guard tm.isDisjoint(with: tt) else { return nil }
        return theirs.compactMap { tm.contains($0.id) ? m[$0.id] : $0 } + mine.filter { b[$0.id] == nil && t[$0.id] == nil }
    }

    /// Where a board's handwriting node goes once its strokes changed from was to now (their bounds): the same scale,
    /// moved as the strokes' box moved, so the strokes kept stay still
    static func moved(_ node: CGRect, was: CGRect, now: CGRect) -> CGRect {
        let s = node.width / was.width
        return CGRect(x: node.minX + (now.minX - was.minX) * s, y: node.minY + (now.minY - was.minY) * s, width: now.width * s, height: now.height * s)
    }

    /// A new handwriting node: its middle at center, 480 across at most
    static func placed(_ now: CGRect, at center: CGPoint) -> CGRect {
        let s = min(1, 480 / max(now.width, now.height))
        return CGRect(x: center.x - now.width * s / 2, y: center.y - now.height * s / 2, width: now.width * s, height: now.height * s)
    }

    // MARK: reading, keys checked

    private struct Key: CodingKey {
        let stringValue: String
        init(stringValue: String) { self.stringValue = stringValue }
        var intValue: Int? { nil }
        init?(intValue: Int) { nil }
    }

    private struct File: Decodable {
        let strokes: [InkStroke]

        init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: Key.self)
            guard Set(c.allKeys.map(\.stringValue)).isSubset(of: ["ink", "strokes"]), try c.decode(Double.self, forKey: Key(stringValue: "ink")) == 1 else {
                throw DecodingError.dataCorrupted(.init(codingPath: [], debugDescription: "not ink"))
            }
            let key = Key(stringValue: "strokes")
            var out: [InkStroke] = []
            if c.contains(key) { // none: none. null (here or anywhere) refused, as the server does
                var l = try c.nestedUnkeyedContainer(forKey: key)
                while !l.isAtEnd {
                    guard out.count < Ink.maxStrokes else { throw DecodingError.dataCorrupted(.init(codingPath: [], debugDescription: "too many")) }
                    out.append(try l.decode(Stroke.self).stroke)
                }
            }
            strokes = out
        }
    }

    private struct Stroke: Decodable {
        let stroke: InkStroke

        init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: Key.self)
            guard Set(c.allKeys.map(\.stringValue)) == ["id", "tool", "color", "width", "points"] else {
                throw DecodingError.dataCorrupted(.init(codingPath: [], debugDescription: "keys"))
            }
            func k(_ s: String) -> Key { Key(stringValue: s) }
            stroke = InkStroke(id: try c.decode(String.self, forKey: k("id")), tool: try c.decode(String.self, forKey: k("tool")),
                               color: try c.decode(String.self, forKey: k("color")), width: try c.decode(Double.self, forKey: k("width")),
                               points: try c.decode([Double].self, forKey: k("points")))
        }
    }
}
