import SwiftUI
import WidgetKit

@main
struct RecentWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "recent", provider: Provider()) { RecentView(entry: $0) }
            .configurationDisplayName("最近の成果物")
            .description("新しいものから並べます。タップで開きます。")
            .supportedFamilies([.systemSmall, .systemMedium, .systemLarge])
    }
}

struct Entry: TimelineEntry {
    let date: Date
    var items: [Recent] = []
    /// Why nothing is shown (no items), or that these are the last ones read (some)
    var note: String?
    var locked = false // since the restart: asked again soon
}

struct Provider: TimelineProvider {
    func placeholder(in _: Context) -> Entry {
        Entry(date: .now, items: (1...6).map { Recent(id: "\($0)", title: "ArtiTail", entry: "index.html", version: 1, updated: .now, color: Kind.html.defaultColor) })
    }

    func getSnapshot(in context: Context, completion: @escaping @Sendable (Entry) -> Void) {
        if context.isPreview { return completion(placeholder(in: context)) }
        Task { completion(await Provider.load()) }
    }

    func getTimeline(in _: Context, completion: @escaping @Sendable (Timeline<Entry>) -> Void) {
        // ponytail: every 15 minutes (WidgetKit's budget allows about that); the app and the share sheet also ask
        // for a new one when something changes
        Task {
            let e = await Provider.load()
            completion(Timeline(entries: [e], policy: .after(.now.addingTimeInterval(e.locked ? 60 : 15 * 60))))
        }
    }

    /// The last ones read, for when the tailnet can't be reached (Tailscale off): with the server they came from
    private struct Cached: Codable { let server: URL; let items: [Recent] }
    private static let cache = URL.cachesDirectory.appending(path: "recent.json")

    static func load() async -> Entry {
        let address: URL?
        do { address = try SharedAddress.read() } catch { // what was read last stays
            let locked = (error as NSError).code == Int(errSecInteractionNotAllowed)
            return Entry(date: .now, note: locked ? String(localized: "iPhone のロックを解除すると表示されます") : error.localizedDescription, locked: locked)
        }
        guard let server = address else {
            try? FileManager.default.removeItem(at: cache) // the app left the server: its titles and pictures go too
            return Entry(date: .now, note: String(localized: "先に ArtiTail アプリでサーバーに接続してください"))
        }
        let last = (try? Data(contentsOf: cache)).flatMap { try? JSONDecoder().decode(Cached.self, from: $0) }
        let kept = last?.server == server ? last?.items ?? [] : []
        do {
            let items = try await API(base: server).recent(limit: 6, kept: kept)
            try? JSONEncoder().encode(Cached(server: server, items: items)).write(to: cache, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
            return Entry(date: .now, items: items)
        } catch {
            if !kept.isEmpty { return Entry(date: .now, items: kept, note: say(error)) }
            return Entry(date: .now, note: say(error))
        }
    }
}

struct RecentView: View {
    @Environment(\.widgetFamily) private var family
    let entry: Entry

    var body: some View {
        Group {
            if entry.items.isEmpty {
                Text(entry.note ?? String(localized: "まだありません"))
                    .font(.footnote).foregroundStyle(.secondary).multilineTextAlignment(.center)
            } else if family == .systemSmall, let r = entry.items.first {
                Small(r: r).widgetURL(open(r))
            } else {
                list
            }
        }
        .privacySensitive() // the titles and pictures hidden while the phone is locked (StandBy, the lock screen)
        .containerBackground(.fill.tertiary, for: .widget)
    }

    private var list: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text("ArtiTail").font(.caption.bold()).foregroundStyle(.secondary)
                Spacer()
                if entry.note != nil {
                    Image(systemName: "wifi.slash").font(.caption2).foregroundStyle(.secondary).accessibilityLabel(Text("つながりません"))
                }
            }
            ForEach(entry.items.prefix(family == .systemLarge ? 6 : 3)) { r in
                Link(destination: open(r)) {
                    HStack(spacing: 10) {
                        Lead(r: r, side: 36)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(r.title).font(.subheadline.weight(.medium)).lineLimit(1)
                            Text(r.updated, format: .relative(presentation: .named)).font(.caption2).foregroundStyle(.secondary)
                        }
                    }
                }
            }
            Spacer(minLength: 0)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }

    /// The app's notification link: it opens the artifact
    private func open(_ r: Recent) -> URL {
        var c = URLComponents(string: "artitail://open")!
        c.queryItems = [URLQueryItem(name: "id", value: r.id)]
        return c.url!
    }
}

/// The newest one alone: its picture, its title over it
private struct Small: View {
    let r: Recent

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Lead(r: r, side: 56)
            Spacer(minLength: 0)
            Text(r.title).font(.subheadline.weight(.semibold)).lineLimit(3)
            Text(r.updated, format: .relative(presentation: .named)).font(.caption2).foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// The list's picture: the thumbnail, else the kind's icon in its color (as the app's Lead)
private struct Lead: View {
    let r: Recent
    let side: CGFloat

    var body: some View {
        let kind = Kind(of: r.entry)
        Group {
            if let d = r.thumb, let img = UIImage(data: d) {
                Image(uiImage: img).resizable().scaledToFill()
            } else {
                Rectangle().fill(Color(hex: r.color).gradient).overlay { Image(systemName: kind.symbol).font(side > 40 ? .title3 : .footnote).foregroundStyle(.white) }
            }
        }
        .frame(width: side, height: side)
        .clipShape(RoundedRectangle(cornerRadius: side / 4))
        .accessibilityHidden(true)
    }
}
