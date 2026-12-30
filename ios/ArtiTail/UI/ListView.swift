import SwiftUI

/// The artifacts, newest first, by day, 50 at a time (the next as the end comes in sight): narrowed by the server to
/// one of the three places (the inbox, the kept, the done), a project, the device that first published them, tags (tokens in the search field: type
/// "#"), and the search text (their fields, and their files' text).
struct ListView: View {
    @Environment(Library.self) private var library
    @Binding var selected: Row.ID?
    @Binding var digesting: Bool // RootView's: the artifact beside the list isn't looked at under the cards
    let zoom: Namespace.ID
    // Remembered on this phone, as the page remembers them
    @AppStorage("filter.project") private var project = ""
    @AppStorage("filter.device") private var device = ""
    @State private var shelf = Shelf.inbox
    @State private var tags: [TagToken] = []
    @State private var query = ""
    @State private var error: String?
    @State private var showSettings = false
    @State private var add: AddSource?
    @State private var showSaved = false
    @State private var feel: Feel?
    @Environment(\.colorScheme) private var scheme
    @Environment(\.displayScale) private var displayScale
    @Environment(\.dynamicTypeSize) private var textSize

    private static let partly: LocalizedStringKey = "ファイルの中身は一部だけを探しました。プロジェクトやタグで絞ると、もっと探せることがあります。"
    private var filter: Filter { Filter(shelf: shelf, project: project, device: device, tags: tags.map(\.id), query: query.trimmingCharacters(in: .whitespaces)) }

    var body: some View {
        let f = filter
        let rows = library.rows
        let days = Dictionary(grouping: rows) { Day($0.updated, now: .now, calendar: .current) }
        List(selection: $selected) {
            suggestions(f)
            ForEach(Day.allCases, id: \.self) { day in
                if let rs = days[day] {
                    Section(day.label) {
                        ForEach(rs) { row in
                            RowView(row: row, hit: library.hits[row.id], showProject: project.isEmpty, showBot: device.isEmpty, showShelf: library.shown?.shelf == .inbox, zoom: zoom) { pick($0) }
                                .tag(row.id)
                                .swipeActions(edge: .leading) {
                                    if library.isOwner {
                                        let on = row.unread == true
                                        Button { read(row, on) } label: { // unread: read; read: unread again
                                            Label(on ? "既読にする" : "未読に戻す", systemImage: on ? "envelope.open" : "envelope.badge")
                                        }
                                        .tint(.filledBlue)
                                    }
                                }
                                .swipeActions(edge: .trailing) {
                                    if library.isOwner {
                                        moves(row, swiped: true)
                                    }
                                }
                                // Held: the card it'd be among the unread, and what the swipes do
                                .contextMenu {
                                    if library.isOwner {
                                        moves(row, swiped: false)
                                        Button { read(row, row.unread == true) } label: {
                                            Label(row.unread == true ? "既読にする" : "未読に戻す", systemImage: row.unread == true ? "envelope.open" : "envelope.badge")
                                        }
                                    }
                                } preview: {
                                    DigestCard(row: row).frame(width: 340, height: 440).environment(library)
                                }
                        }
                    }
                }
            }
            if library.next != nil { // the list's end in sight: the next page
                ProgressView().frame(maxWidth: .infinity).listRowSeparator(.hidden)
                    .task(id: library.next) { await library.loadMore() }
            } else if library.partial, library.shown == f, !rows.isEmpty {
                Text(Self.partly).font(.footnote).foregroundStyle(.secondary).listRowSeparator(.hidden)
            }
        }
        .id(library.shown) // another place or filter: from its top, not from as far down as the one before was
        .listStyle(.plain)
        .safeAreaBar(edge: .top) { filters } // under the title, still as the list scrolls (always there: a bar emptied and filled again drew nothing)
        .overlay { empty(rows.isEmpty) }
        .safeAreaInset(edge: .bottom) {
            // Shown over a list already read: it stays, the reason is a line under it
            if case .failed(let why) = library.phase, !library.rows.isEmpty {
                Text(why).font(.footnote).foregroundStyle(.secondary).padding(8).frame(maxWidth: .infinity).background(.bar)
            }
        }
        .searchable(text: $query, tokens: $tags, prompt: Text("検索（#タグ、@端末）")) { Text("#\($0.id)") }
        .searchPresentationToolbarBehavior(.avoidHidingContent) // the bar (the sidebar's button, the title) stays while searching
        .textInputAutocapitalization(.never)
        .task(id: f) {
            if f.query != library.filter.query {
                repeat { // typing on: this one is cancelled. A word still being converted isn't searched, as on the page
                    try? await Task.sleep(for: .milliseconds(300))
                    if Task.isCancelled { return }
                } while UIApplication.shared.converting
            }
            await library.load(f)
        }
        .refreshable { await library.refresh() }
        .navigationTitle("ArtiTail")
        .toolbar {
            if library.isOwner { // the unread: the server tells the owner only
                ToolbarItem(placement: .topBarTrailing) {
                    Button { digesting = true } label: { Label("未読をさばく", systemImage: "rectangle.stack") }
                }
            }
            if !library.saved.items.isEmpty { // watched away from the Mac
                ToolbarItem(placement: .topBarTrailing) {
                    Button { showSaved = true } label: { Label("保存した動画・音声", systemImage: "arrow.down.circle") }
                }
            }
            ToolbarItem(placement: .topBarTrailing) {
                Button { showSettings = true } label: { Label("設定", systemImage: "gearshape") }
            }
            // As Notes: the search and adding at the bottom, in reach of the thumb
            DefaultToolbarItem(kind: .search, placement: .bottomBar)
            ToolbarSpacer(.fixed, placement: .bottomBar)
            ToolbarItem(placement: .bottomBar) {
                Menu { AddItems(source: $add, board: true) } label: { Label("追加", systemImage: "plus") }
            }
        }
        .sheet(isPresented: $showSettings) { SettingsView() }
        .sheet(isPresented: $showSaved) { SavedView() }
        .fullScreenCover(isPresented: $digesting) { DigestView(filter: filter) }
        .onChange(of: selected) { digesting = false } // a notification or a widget opened one: shown, not under the cards
        .adding($add, project: project.isEmpty || project == Filter.noProject ? nil : library.facets.spelled(project)) { a in
            follow(a)
            selected = a.id
        }
        .alert("できませんでした", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {} message: { Text(error ?? "") }
        .feels(feel, error: error)
    }

    /// Read, or unread again
    private func read(_ row: Row, _ read: Bool) {
        Task {
            do {
                try await library.setRead(row, read: read)
                feel = Feel(.selection)
            } catch { self.error = Library.say(error) }
        }
    }

    /// Where a row can go from where it is, the first by a full swipe: from the inbox done, from the others back
    @ViewBuilder
    private func moves(_ row: Row, swiped: Bool) -> some View {
        let at = row.shelf
        if at != .inbox {
            Button { move(row, to: .inbox) } label: { Label("戻す", systemImage: "arrow.uturn.backward") }.tint(swiped ? .filled : nil)
        }
        if at != .done {
            Button { move(row, to: .done) } label: { Label("完了", systemImage: "checkmark") }.tint(swiped ? .filledGreen : nil)
        }
        if at != .kept, library.keeps {
            Button { move(row, to: .kept) } label: { Label("ストック", systemImage: "bookmark") }.tint(swiped ? .filledIndigo : nil)
        }
    }

    private func move(_ row: Row, to shelf: Shelf) {
        Task {
            do {
                try await library.move(row.id, from: row.shelf, to: shelf, latest: .row(row))
                feel = Feel(shelf == .inbox ? .impact(weight: .light) : .success)
            } catch { self.error = Library.say(error) }
        }
    }

    /// The filters as T3 Code's: a menu button each under the title, filled when it narrows the list, and ⓧ to let
    /// them go; over them the three places, once anything is out of the inbox. A project or device picked stays picked
    /// with none of the place shown.
    @ViewBuilder
    private var filters: some View {
        let facets = library.facets
        VStack(spacing: 8) {
            if facets.done > 0 || facets.count(.kept) > 0 || shelf != .inbox {
                places(facets).padding(.horizontal, 16)
            }
            narrowing(facets)
        }
        .padding(.vertical, 4)
    }

    @ViewBuilder
    private func places(_ facets: Facets) -> some View {
        let all = Shelf.allCases.filter { $0 != .kept || library.keeps }
        let words = { (s: Shelf) in
            let new = s == .kept ? facets.keptUnread ?? 0 : 0
            return new > 0 ? String(localized: "\(s.label) \(facets.count(s))、未読 \(new)") : "\(s.label) \(facets.count(s))"
        }
        let picked = Binding(get: { shelf }, set: { s in still { shelf = s } })
        if textSize.isAccessibilitySize { // the segments' letters stay small
            Picker("置き場所", selection: picked) { ForEach(all, id: \.self) { Text(verbatim: words($0)).tag($0) } }
                .pickerStyle(.menu).buttonStyle(.glass)
        } else {
            // The segments say their letters alone: spoken, how many are unread in place of the dot
            Picker("置き場所", selection: picked) {
                ForEach(all, id: \.self) { s in
                    Text(verbatim: "\(s.label) \(facets.count(s))" + (s == .kept && facets.keptUnread ?? 0 > 0 ? " •" : "")).tag(s)
                }
            }
            .pickerStyle(.segmented)
            .accessibilityRepresentation {
                HStack(spacing: 0) {
                    ForEach(all, id: \.self) { s in
                        Button { picked.wrappedValue = s } label: { Text(verbatim: words(s)).lineLimit(1) }
                            .buttonStyle(.plain)
                            .frame(maxWidth: .infinity, minHeight: 32).contentShape(.accessibility, .rect) // as the segments are: else over what is under them
                            .accessibilityAddTraits(s == shelf ? .isSelected : [])
                    }
                }
            }
            .accessibilitySortPriority(1) // before what is under it
        }
    }

    private func narrowing(_ facets: Facets) -> some View {
        let devices = facets.devices
        return ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                pill(on: !project.isEmpty,
                     project.isEmpty ? String(localized: "プロジェクト") : project == Filter.noProject ? String(localized: "プロジェクトなし") : facets.spelled(project),
                     badge: project.isEmpty || project == Filter.noProject ? nil : facets.spelled(project)) {
                    // With their marks, as the page's: a Picker checks the one picked beside its mark (spelled as the
                    // server spells it: any case is the project)
                    Picker(selection: Binding(get: { facets.spelled(project) }, set: { p in still { project = p } })) {
                        Label { Text("すべて（\(facets.all)）") } icon: { Image(systemName: "square.grid.2x2") }.tag("")
                        ForEach(facets.projects, id: \.self) { c in
                            Label { Text("\(c.name)（\(c.n)）") } icon: { mark(c.name) }.tag(c.name)
                        }
                        if facets.noProject > 0 {
                            Label { Text("プロジェクトなし（\(facets.noProject)）") } icon: { Image(systemName: "square.dashed") }.tag(Filter.noProject)
                        }
                    } label: { EmptyView() }
                    .pickerStyle(.inline)
                }
                if devices.count > 1 || !device.isEmpty {
                    pill(on: !device.isEmpty, device.isEmpty ? String(localized: "端末") : "@\(device)") {
                        Section("最初の版を追加した端末") {
                            pick($device, "", String(localized: "すべて（\(facets.all)）"))
                            ForEach(devices, id: \.self) { c in pick($device, c.name, "@\(c.name)（\(c.n)）") }
                        }
                    }
                }
                if !project.isEmpty || !device.isEmpty {
                    Button { still { project = ""; device = "" } } label: {
                        Image(systemName: "xmark.circle.fill").font(.title3).foregroundStyle(Color.secondary)
                    }
                    .buttonStyle(.borderless)
                    .accessibilityLabel(Text("絞り込みを解除"))
                }
            }
        }
        .contentMargins(.horizontal, 16, for: .scrollContent)
    }

    /// The system's glass button: the menu grows out of it and shrinks back into it (a button drawn here came back
    /// from a little above)
    @ViewBuilder
    private func pill<Items: View>(on: Bool, _ name: String, badge: String? = nil, @ViewBuilder items: () -> Items) -> some View {
        let menu = Menu {
            items()
        } label: {
            HStack(spacing: 4) {
                if let badge { // on white: on the tint its own colors fade
                    ProjectBadge(name: badge).environment(\.colorScheme, .light).background(.white, in: RoundedRectangle(cornerRadius: 5))
                }
                Text(name).lineLimit(1)
                Image(systemName: "chevron.down").font(.caption.weight(.semibold))
            }
            .font(.subheadline.weight(on ? .semibold : .regular))
        }
        if on { menu.buttonStyle(.glassProminent).tint(.filled) } else { menu.buttonStyle(.glass) }
    }

    /// A project's mark as an image: a menu shows images, not views
    private func mark(_ name: String) -> Image {
        let r = ImageRenderer(content: ProjectBadge(name: name).environment(\.colorScheme, scheme))
        r.scale = displayScale
        return r.uiImage.map { Image(uiImage: $0.withRenderingMode(.alwaysOriginal)) } ?? Image(systemName: "square")
    }

    /// The list shown anew, not animated: its rows sliding in and out made it jump
    private func still(_ change: () -> Void) {
        var t = Transaction()
        t.disablesAnimations = true
        withTransaction(t, change)
    }

    /// One choice in the filter menu, checked when it's the one (a Picker's inline section drops the menu's heading)
    private func pick(_ value: Binding<String>, _ v: String, _ label: String) -> some View {
        Button { still { value.wrappedValue = v } } label: {
            if value.wrappedValue == v { Label(label, systemImage: "checkmark") } else { Text(label) }
        }
    }

    /// Typing "#" or "@": the tags or devices that match, the most used first; picking one narrows to it
    @ViewBuilder
    private func suggestions(_ f: Filter) -> some View {
        let (by, q) = f.scoped
        if let by {
            let all = by == "#" ? library.facets.tags.filter { c in !tags.contains { $0.id == c.name } } : library.facets.devices.filter { $0.name != device }
            let found = all.filter { q.isEmpty || $0.name.localizedStandardContains(q) }
            if !found.isEmpty {
                Section(by == "#" ? "タグ" : "端末") {
                    ForEach(found, id: \.self) { c in
                        Button {
                            if by == "#" { tags.append(TagToken(id: c.name)) } else { device = c.name }
                            query = ""
                        } label: {
                            HStack {
                                Text("\(String(by))\(c.name)")
                                Spacer()
                                Text("\(c.n)").foregroundStyle(.secondary).monospacedDigit()
                            }
                        }
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func empty(_ none: Bool) -> some View {
        if none {
            switch library.phase {
            case .idle, .loading: ProgressView()
            case .failed(let why):
                ContentUnavailableView {
                    Label("読み込めませんでした", systemImage: "wifi.exclamationmark")
                } description: { Text(why) } actions: {
                    Button("もう一度") { Task { await library.refresh() } }
                    if !library.saved.items.isEmpty { Button("保存した動画・音声を開く") { showSaved = true } }
                }
            case .loaded:
                if library.shown != filter {
                    ProgressView() // the filter's first page on its way
                } else if filter.scoped.by != nil {
                    EmptyView() // the suggestions say what there is
                } else if !query.trimmingCharacters(in: .whitespaces).isEmpty {
                    if library.partial { ContentUnavailableView("見つかりません", systemImage: "magnifyingglass", description: Text(Self.partly)) }
                    else { ContentUnavailableView.search(text: query) }
                } else if !project.isEmpty || !device.isEmpty || !tags.isEmpty {
                    ContentUnavailableView {
                        Label("この絞り込みの成果物はありません", systemImage: "line.3.horizontal.decrease.circle")
                    } actions: {
                        Button("絞り込みを解除") { project = ""; device = ""; tags = [] }
                    }
                } else if shelf == .done {
                    ContentUnavailableView("完了にした成果物はありません", systemImage: "checkmark.circle")
                } else if shelf == .kept {
                    ContentUnavailableView("ストックした成果物はありません", systemImage: "bookmark")
                } else if library.facets.done + library.facets.count(.kept) > 0 {
                    ContentUnavailableView("一覧に成果物はありません", systemImage: "checkmark.circle", description: Text("ほかはストックか完了にあります。"))
                } else {
                    ContentUnavailableView("まだありません", systemImage: "tray", description: Text("エージェントに publish_artifact を頼むと、ここに並びます。"))
                }
            }
        }
    }

    /// A row's tag tapped: narrowed to it too
    private func pick(_ tag: String) {
        if !tags.contains(where: { $0.id == tag }) { tags.append(TagToken(id: tag)) }
    }

    /// After an upload, the artifact stays in sight: the filters that would hide it are let go
    private func follow(_ a: Artifact) {
        if !device.isEmpty, a.versions.first?.createdBy != device { device = "" }
        if !project.isEmpty, a.project?.lowercased() != project.lowercased(), !(project == Filter.noProject && a.project == nil) { project = "" }
        if !tags.allSatisfy({ (a.tags ?? []).contains($0.id) }) { tags = [] }
        shelf = a.shelf
        query = ""
    }
}

extension Shelf {
    var label: String {
        switch self {
        case .inbox: String(localized: "一覧")
        case .kept: String(localized: "ストック")
        case .done: String(localized: "完了")
        }
    }
}

/// A tag in the search field
struct TagToken: Identifiable, Hashable { let id: String }

/// One row: its picture (or its kind's icon), its title and when, then its open comments, project, who made it,
/// what it is and its tags (a tap on one narrows the list to it).
struct RowView: View {
    @Environment(\.dynamicTypeSize) private var textSize
    let row: Row
    let hit: Hit?
    let showProject: Bool
    let showBot: Bool
    /// The mark of its place on one out of the inbox (a search there finds them): not in that place's own list, nor in
    /// its rows still shown while the inbox's first page comes
    let showShelf: Bool
    let zoom: Namespace.ID
    let onTag: (String) -> Void

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            Lead(row: row).matchedTransitionSource(id: row.id, in: zoom)
            VStack(alignment: .leading, spacing: 4) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    if row.unread == true {
                        Circle().fill(.tint).frame(width: 8, height: 8).alignmentGuide(.firstTextBaseline) { $0[VerticalAlignment.center] + 6 } // its middle at the letters' middle
                            .accessibilityLabel(Text("未読"))
                    }
                    Text(row.title).font(.headline).lineLimit(2)
                    Spacer(minLength: 0)
                    // Drawn again each minute: a row read again unchanged isn't, and "3分前" would stay
                    TimelineView(.everyMinute) { _ in
                        Text(row.updated, format: .relative(presentation: .named, unitsStyle: .narrow))
                    }
                    .font(.caption).foregroundStyle(.secondary).monospacedDigit().lineLimit(1).fixedSize()
                }
                meta
                if let hit {
                    Text(hit.text).font(.caption).foregroundStyle(.secondary).lineLimit(2)
                }
            }
        }
        .padding(.vertical, 4)
        .accessibilityElement(children: .combine) // one row to VoiceOver; its tags' buttons become its actions
    }

    private var meta: some View {
        // At the accessibility text sizes one under another: on one line they were wider than the row, which slid off its edge
        let tall = textSize.isAccessibilitySize
        let line = tall ? AnyLayout(VStackLayout(alignment: .leading, spacing: 2)) : AnyLayout(HStackLayout(spacing: 6))
        return line {
            if let n = row.openComments, n > 0 {
                Label("\(n)", systemImage: "text.bubble").labelStyle(Tight()).foregroundStyle(.tint).fontWeight(.semibold).fixedSize()
                    .accessibilityLabel(Text("未対応のコメント \(n)"))
            }
            if showProject, let p = row.project {
                HStack(spacing: 6) { ProjectBadge(name: p); Text(p).lineLimit(1) }.layoutPriority(1) // before the tags: they give way, not the name
            }
            if showBot, row.bot == true {
                Image(systemName: "gearshape.2").accessibilityLabel(Text("ボット"))
            }
            Text(Kind(of: row.entry).label + (row.version > 1 ? " · v\(row.version)" : "")).lineLimit(1).layoutPriority(2)
            if showShelf, row.shelf != .inbox {
                Text(row.shelf.label).foregroundStyle(.tint).lineLimit(1).fixedSize()
                    .padding(.horizontal, 6).padding(.vertical, 1).background(.tint.opacity(0.12), in: Capsule())
            }
            // As many whole tags as fit (two at most), the rest as "+N": a tag cut to "r…" says nothing
            ViewThatFits(in: .horizontal) {
                tags(2)
                tags(1)
                tags(0)
            }
        }
        .font(.caption)
        .foregroundStyle(.secondary)
    }
}

extension RowView {
    private func tags(_ k: Int) -> some View {
        let all = row.tags ?? []
        return HStack(spacing: 6) {
            ForEach(all.prefix(k), id: \.self) { t in
                Button(t) { onTag(t) }
                    .buttonStyle(.borderless)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .padding(.horizontal, 7).padding(.vertical, 1)
                    .background(.fill.tertiary, in: Capsule())
                    .accessibilityLabel(Text("#\(t) で絞り込み"))
            }
            if all.count > k { Text("+\(all.count - k)") }
        }
        .fixedSize()
    }
}

/// An icon and a number close together
private struct Tight: LabelStyle {
    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: 2) { configuration.icon; configuration.title }
    }
}

/// A project's mark: two letters in a color of its name, as on the page
struct ProjectBadge: View {
    @Environment(\.colorScheme) private var scheme
    @ScaledMetric(relativeTo: .caption2) private var size = 10.0 // with the text beside it
    let name: String

    var body: some View {
        let b = projectMark(name), h = Double(b.hue) / 360
        // The page's hsl(h 60% 38% / 72%) on hsl(h 60% 50% / .18), in HSB
        let fg = scheme == .dark ? Color(hue: h, saturation: 0.38, brightness: 0.89) : Color(hue: h, saturation: 0.75, brightness: 0.61)
        Text(b.text)
            .font(.system(size: size, weight: .bold)).lineLimit(1)
            .foregroundStyle(fg)
            .padding(.horizontal, 3)
            .frame(minWidth: 18, minHeight: 18)
            .background(Color(hue: h, saturation: 0.75, brightness: 0.8).opacity(0.18), in: RoundedRectangle(cornerRadius: 5))
            .fixedSize() // in a narrow row, the name beside it gives way
            .accessibilityHidden(true)
    }
}

/// AsyncImage's, read through URLSession.images (kept between runs). now: one it keeps is drawn at once, not after
/// the placeholder (for a small one: it's read on the main thread)
struct CachedImage<Content: View>: View {
    let url: URL
    @ViewBuilder let content: (AsyncImagePhase) -> Content
    @State private var phase: AsyncImagePhase

    init(url: URL, now: Bool = false, @ViewBuilder content: @escaping (AsyncImagePhase) -> Content) {
        self.url = url
        self.content = content
        let kept = now ? URLCache.artifacts.cachedResponse(for: URLRequest(url: url)).flatMap { UIImage(data: $0.data) } : nil
        _phase = State(initialValue: kept.map { .success(Image(uiImage: $0)) } ?? .empty)
    }

    var body: some View {
        content(phase).task(id: url) {
            while !Task.isCancelled {
                do {
                    let (d, _) = try await URLSession.images.data(from: url) // kept: no network
                    guard let i = UIImage(data: d) else { throw URLError(.cannotDecodeContentData) } // e.g. none for a new version
                    phase = .success(Image(uiImage: i))
                    return
                } catch {
                    if Task.isCancelled { return }
                    phase = .failure(error)
                    if (error as? URLError)?.code == .cannotDecodeContentData { return }
                }
                try? await Task.sleep(for: .seconds(10)) // not reached: again while it is in view
            }
        }
    }
}

/// The row's picture: a photo, a video's still or a page as drawn, from the server, else the kind's icon in its color
struct Lead: View {
    @Environment(Library.self) private var library
    let row: Row

    var body: some View {
        let kind = Kind(of: row.entry)
        let icon = RoundedRectangle(cornerRadius: 12)
            .fill(Color(hex: library.color(kind)).gradient)
            .overlay { Image(systemName: kind.symbol).font(.title3).foregroundStyle(.white).accessibilityHidden(true) }
        Group {
            if row.image != nil || [.video, .html, .whiteboard].contains(kind) { // a whiteboard's: drawn by the server
                CachedImage(url: library.api.thumbURL(row.id, version: row.version), now: true) { phase in
                    if let image = phase.image { image.resizable().scaledToFill() } else { icon }
                }
                .clipShape(RoundedRectangle(cornerRadius: 12))
            } else {
                icon
            }
        }
        .frame(width: 48, height: 48)
        .accessibilityHidden(true)
    }
}

extension UIApplication {
    /// A word is being converted (kana, not settled yet) in the field typed in
    var converting: Bool {
        func typedIn(_ v: UIView) -> UIView? { v.isFirstResponder ? v : v.subviews.lazy.compactMap(typedIn).first }
        let windows = connectedScenes.compactMap { ($0 as? UIWindowScene)?.keyWindow }
        return windows.lazy.compactMap(typedIn).contains { ($0 as? any UITextInput)?.markedTextRange != nil }
    }
}
