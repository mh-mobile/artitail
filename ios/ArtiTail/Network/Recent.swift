import Foundation
import ImageIO
import UniformTypeIdentifiers

/// A row as the widget shows it: its kind's color and a small thumbnail are read with it (a widget can't load
/// one as it draws)
struct Recent: Identifiable, Hashable, Sendable, Codable {
    let id: String
    let title: String
    let entry: String
    let version: Int
    let updated: Date
    let color: String
    var thumb: Data?
}

extension API {
    /// The list's first rows (the open ones, newest first), each with its thumbnail when it has one; a thumbnail
    /// that fails is left out (the kind's icon instead). One kept (the last rows read) for the same version isn't
    /// read again: a version's thumbnail never changes
    func recent(limit: Int, side: Int = 200, kept: [Recent] = []) async throws -> [Recent] {
        let p = try await list(Filter(), limit: limit)
        let had = Dictionary(kept.compactMap { r in r.thumb.map { ("\(r.id)/\(r.version)", $0) } }, uniquingKeysWith: { a, _ in a })
        var out = p.artifacts.map { r in
            let kind = Kind(of: r.entry)
            return Recent(id: r.id, title: r.title, entry: r.entry, version: r.version, updated: r.updated,
                          color: p.colors?[kind.rawValue] ?? kind.defaultColor, thumb: had["\(r.id)/\(r.version)"])
        }
        await withTaskGroup(of: (Int, Data?).self) { g in
            for (i, r) in p.artifacts.enumerated() where out[i].thumb == nil && (r.image != nil || [.video, .html, .whiteboard].contains(Kind(of: r.entry))) {
                g.addTask { (i, try? shrink(await send(request("GET", thumbURL(r.id, version: r.version))), side: side)) }
            }
            for await (i, d) in g { out[i].thumb = d }
        }
        return out
    }
}

/// A JPEG no wider or taller than side pixels: a widget refuses large images. A new picture: nothing the photo's
/// file said (where it was taken) is in it
func shrink(_ data: Data, side: Int, quality: Double = 0.8) -> Data? {
    guard let src = CGImageSourceCreateWithData(data as CFData, nil),
          let img = CGImageSourceCreateThumbnailAtIndex(src, 0, [kCGImageSourceCreateThumbnailFromImageAlways: true,
                                                                 kCGImageSourceThumbnailMaxPixelSize: side,
                                                                 kCGImageSourceCreateThumbnailWithTransform: true] as CFDictionary)
    else { return nil }
    let out = NSMutableData()
    guard let dst = CGImageDestinationCreateWithData(out, UTType.jpeg.identifier as CFString, 1, nil) else { return nil }
    CGImageDestinationAddImage(dst, img, [kCGImageDestinationLossyCompressionQuality: quality] as CFDictionary)
    return CGImageDestinationFinalize(dst) ? out as Data : nil
}
