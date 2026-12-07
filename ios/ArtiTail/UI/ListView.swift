import SwiftUI

/// The artifacts, newest first, by day: narrowed by project, by the device that first published them, by tags
/// (tokens in the search field: type "#"), and by the search text (their fields, and their files' text).
struct ListView: View {
    @Environment(Library.self) private var library
    @Binding var selected: Row.ID?
    // Remembered on this phone, as the page remembers them
    @AppStorage("filter.project") private var project = ""
    @AppStorage("filter.device") private var device = ""
    @State private var tags: [TagToken] = []
    @State private var query = ""
    @State private var showSettings = false
    @State private var add: AddSource?
    @Environment(\.colorScheme) private var scheme
    @Environment(\.displayScale) private var displayScale

    private var filter: Filter { Filter(project: project, device: device, tags: tags.map(\.id), query: query) }

    var body: some View {
        let f = filter
        let rows = library.visible(f)
        let days = Dictionary(grouping: rows) { Day($0.updated, now: .now, calendar: .current) }
        List(selection: $selected) {
            suggestions(f)
            ForEach(Day.allCases, id: \.self) { day in
                if let rs = days[day] {
                    Section(day.label) {
                        ForEach(rs) { row in
                            RowView(row: row, hit: library.hit(row.id, f), showProject: project.isEmpty, showBot: device.isEmpty) { pick($0) }
                                .tag(row.id)
                        }
                    }
                }
            }
        }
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
        .textInputAutocapitalization(.never)
        .task(id: f.scoped.text) {
            try? await Task.sleep(for: .milliseconds(300)) // typing on: this one is cancelled
            if !Task.isCancelled { await library.search(f) }
        }
        .refreshable { await library.refresh() }
        .navigationTitle("ArtiTail")
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button { showSettings = true } label: { Label("設定", systemImage: "gearshape") }
            }
            // As Notes: the search and adding at the bottom, in reach of the thumb
            DefaultToolbarItem(kind: .search, placement: .bottomBar)
            ToolbarSpacer(.fixed, placement: .bottomBar)
            ToolbarItem(placement: .bottomBar) {
                Menu { AddItems(source: $add) } label: { Label("追加", systemImage: "plus") }
            }
        }
        .sheet(isPresented: $showSettings) { SettingsView() }
        .adding($add, project: project.isEmpty || project == Filter.noProject ? nil : project) { a in
            follow(a)
            selected = a.id
        }
        .onChange(of: library.rows) { forgetGone() }
    }

    /// The filters as T3 Code's: a menu button each under the title, filled when it narrows the list, and ⓧ to let
    /// them go
    @ViewBuilder
    private var filters: some View {
        let devices = library.deviceCounts
        let none = library.rows.filter { $0.project == nil }.count
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                pill(on: !project.isEmpty,
                     project.isEmpty ? String(localized: "プロジェクト") : project == Filter.noProject ? String(localized: "プロジェクトなし") : project,
                     badge: project.isEmpty || project == Filter.noProject ? nil : project) {
                    // With their marks, as the page's: a Picker checks the one picked beside its mark
                    Picker(selection: Binding(get: { project }, set: { p in still { project = p } })) {
                        Label { Text("すべて（\(library.rows.count)）") } icon: { Image(systemName: "square.grid.2x2") }.tag("")
                        ForEach(projectCounts(library.rows), id: \.self) { c in
                            Label { Text("\(c.name)（\(c.n)）") } icon: { mark(c.name) }.tag(c.name)
                        }
                        if none > 0 {
                            Label { Text("プロジェクトなし（\(none)）") } icon: { Image(systemName: "square.dashed") }.tag(Filter.noProject)
                        }
                    } label: { EmptyView() }
                    .pickerStyle(.inline)
                }
                if devices.count > 1 || !device.isEmpty {
                    pill(on: !device.isEmpty, device.isEmpty ? String(localized: "端末") : "@\(device)") {
                        Section("最初の版を追加した端末") {
                            pick($device, "", "すべて（\(library.rows.count)）")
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
        .padding(.vertical, 4)
    }

    private func pill<Items: View>(on: Bool, _ name: String, badge: String? = nil, @ViewBuilder items: () -> Items) -> some View {
        Menu {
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
            .foregroundStyle(on ? AnyShapeStyle(.white) : AnyShapeStyle(.primary))
            .padding(.horizontal, 12).padding(.vertical, 6)
            .background(on ? AnyShapeStyle(.tint) : AnyShapeStyle(.fill.tertiary), in: Capsule())
            .overlay { if !on { Capsule().strokeBorder(.separator) } }
        }
        .buttonStyle(.plain)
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
            let all = by == "#" ? library.tagCounts.filter { c in !tags.contains { $0.id == c.name } } : library.deviceCounts.filter { $0.name != device }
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
        if library.rows.isEmpty {
            switch library.phase {
            case .idle, .loading: ProgressView()
            case .failed(let why):
                ContentUnavailableView {
                    Label("読み込めませんでした", systemImage: "wifi.exclamationmark")
                } description: { Text(why) } actions: {
                    Button("もう一度") { Task { await library.refresh() } }
                }
            case .loaded: ContentUnavailableView("まだありません", systemImage: "tray", description: Text("エージェントに publish_artifact を頼むと、ここに並びます。"))
            }
        } else if none && filter.scoped.by == nil {
            if !query.trimmingCharacters(in: .whitespaces).isEmpty {
                ContentUnavailableView.search(text: query)
            } else {
                ContentUnavailableView {
                    Label("この絞り込みの成果物はありません", systemImage: "line.3.horizontal.decrease.circle")
                } actions: {
                    Button("絞り込みを解除") { project = ""; device = ""; tags = [] }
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
        query = ""
    }

    /// A project or device whose last artifact went: back to all
    private func forgetGone() {
        guard case .loaded = library.phase else { return }
        if project == Filter.noProject {
            if !library.rows.contains(where: { $0.project == nil }) { project = "" }
        } else if !project.isEmpty {
            // Any case is the project: kept as it's spelled now (a person's spelling replaced a bot's)
            project = library.projects.first { $0.lowercased() == project.lowercased() } ?? ""
        }
        if !device.isEmpty, !library.rows.contains(where: { $0.device == device }) { device = "" }
    }
}

/// A tag in the search field
struct TagToken: Identifiable, Hashable { let id: String }

/// One row: its picture (or its kind's icon), its title and when, then its open comments, project, who made it,
/// what it is and its tags (a tap on one narrows the list to it).
struct RowView: View {
    let row: Row
    let hit: Hit?
    let showProject: Bool
    let showBot: Bool
    let onTag: (String) -> Void

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            Lead(row: row)
            VStack(alignment: .leading, spacing: 4) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(row.title).font(.headline).lineLimit(2)
                    Spacer(minLength: 0)
                    Text(row.updated, format: .relative(presentation: .named, unitsStyle: .narrow))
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
        HStack(spacing: 6) {
            if let n = row.openComments, n > 0 {
                Label("\(n)", systemImage: "text.bubble").labelStyle(Tight()).foregroundStyle(.tint).fontWeight(.semibold)
                    .accessibilityLabel(Text("未対応のコメント \(n)"))
            }
            if showProject, let p = row.project {
                ProjectBadge(name: p)
                Text(p).lineLimit(1).layoutPriority(1) // before the tags: they give way, not the name
            }
            if showBot, row.bot == true {
                Image(systemName: "gearshape.2").accessibilityLabel(Text("ボット"))
            }
            Text(Kind(of: row.entry).label + (row.version > 1 ? " · v\(row.version)" : "")).lineLimit(1).fixedSize()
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
    let name: String

    var body: some View {
        let b = projectMark(name), h = Double(b.hue) / 360
        // The page's hsl(h 60% 38% / 72%) on hsl(h 60% 50% / .18), in HSB
        let fg = scheme == .dark ? Color(hue: h, saturation: 0.38, brightness: 0.89) : Color(hue: h, saturation: 0.75, brightness: 0.61)
        Text(b.text)
            .font(.system(size: 10, weight: .bold))
            .foregroundStyle(fg)
            .padding(.horizontal, 3)
            .frame(minWidth: 18, minHeight: 18)
            .background(Color(hue: h, saturation: 0.75, brightness: 0.8).opacity(0.18), in: RoundedRectangle(cornerRadius: 5))
            .accessibilityHidden(true)
    }
}

/// The row's picture: a photo or a video's still from the server, else the kind's icon in its color
struct Lead: View {
    @Environment(Library.self) private var library
    let row: Row

    var body: some View {
        let kind = Kind(of: row.entry)
        let icon = RoundedRectangle(cornerRadius: 12)
            .fill(Color(hex: library.color(kind)).gradient)
            .overlay { Image(systemName: kind.symbol).font(.title3).foregroundStyle(.white).accessibilityHidden(true) }
        Group {
            if row.image != nil || kind == .video {
                AsyncImage(url: library.api.thumbURL(row.id, version: row.version)) { phase in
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
