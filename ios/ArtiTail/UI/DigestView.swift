import SwiftUI

/// The inbox's unread, one card at a time: swiped right (or 完了) it's done, left (or あとで) it stays as it is, ストック
/// keeps it to come back to; a tap reads it, with the same three under the page. Each goes on to the next card; ↩ takes the last one back.
struct DigestView: View {
    @Environment(Library.self) private var library
    @Environment(\.dismiss) private var dismiss
    /// The list's project and device: the cards are of them
    let filter: Filter
    @State private var deck: Deck?
    @State private var failed: String?
    @State private var reading: String?
    @State private var place: Place?
    @State private var opened: Set<String> = [] // cards whose page was read here: read on the server since
    @State private var pages: [String: Seen] = [:] // what each card's page was up to (ViewState.upTo), as it was last open
    @State private var drag = CGSize.zero
    @GestureState private var dragging = false
    @State private var busy = false
    @State private var error: String?
    /// The side the card going (or coming back) is on: 1 right (done), -1 left (later)
    @State private var side: CGFloat = 1
    @Namespace private var zoom // a card opens into its page
    /// Passed, for the feel of it: how many, and the last's way
    @State private var passed = (count: 0, way: Deck.Way.later)
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        NavigationStack {
            Group {
                if let deck {
                    // The end over the cards (none left): the last one flies off as the others did
                    ZStack {
                        cards(deck.upcoming)
                        if deck.top == nil { end(deck) }
                    }
                } else if let failed {
                    ContentUnavailableView {
                        Label("読み込めませんでした", systemImage: "wifi.exclamationmark")
                    } description: { Text(failed) } actions: {
                        Button("もう一度") { Task { await load() } }
                    }
                } else {
                    ProgressView()
                }
            }
            .navigationTitle(deck.map { String(localized: "未読 \($0.left)") } ?? "")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button { dismiss() } label: { Label("閉じる", systemImage: "xmark") }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button(action: undo) { Label("取り消す", systemImage: "arrow.uturn.backward") }
                        .disabled(busy || deck?.past.isEmpty != false)
                }
            }
            .navigationDestination(item: $reading) { id in
                ArtifactView(id: id, place: $place, select: { other in
                    // a related one; this one deleted (the card's: on to the next)
                    if let other {
                        reading = other
                    } else if id == deck?.top?.id {
                        withAnimation(.snappy) { deck?.drop() } // gone: nothing to take back
                        reading = nil
                    } else {
                        reading = nil
                    }
                }, upTo: { pages[id] = $0 })
                .id(id)
                .onAppear { opened.insert(id) }
                .navigationTransition(.zoom(sourceID: id, in: zoom))
                .toolbar {
                    if id == deck?.top?.id {
                        ToolbarItemGroup(placement: .bottomBar) { choices }
                    }
                }
            }
            .alert("できませんでした", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {} message: { Text(error ?? "") }
            .feels(nil, error: error)
        }
        .presentationBackground(Color(uiColor: .systemBackground)) // glass let the list show through, back from a page
        .task { await load() }
        .onDisappear { Task { await library.refresh() } } // what was done, off the list: once, not on each card
    }

    @ViewBuilder
    private func end(_ deck: Deck) -> some View {
        if deck.rows.isEmpty {
            ContentUnavailableView {
                Label { Text("一覧に未読はありません") } icon: { DrawnCheck() }
            } actions: {
                Button("閉じる") { dismiss() }
            }
        } else { // all gone through: the later ones are unread still
            let done = deck.past.filter { $0 == .done }.count, kept = deck.past.filter { $0 == .kept }.count, later = deck.past.count - done - kept
            ContentUnavailableView {
                Label { Text("最後まで見ました") } icon: { DrawnCheck() }
            } description: {
                kept > 0 ? Text("完了 \(done)・ストック \(kept)・あとで \(later)") : Text("完了 \(done)・あとで \(later)")
            } actions: {
                if later > 0 {
                    Button("「あとで」にしたものをもう一度") { Task { await load() } }.buttonStyle(.borderedProminent).tint(.filled)
                }
                Button("閉じる") { dismiss() }
            }
        }
    }

    private func load() async {
        deck = nil
        failed = nil
        pages = [:] // read anew: what is on the cards now
        do {
            // ponytail: the 200 newest of the list's project and device, as the list's page holds at most: the
            // unread are new versions, so newest
            let p = try await library.api.list(Filter(project: filter.project, device: filter.device), limit: 200)
            deck = Deck(p.artifacts.filter { $0.unread == true })
        } catch {
            failed = Library.say(error)
        }
    }

    /// The top card over the next two, each a step smaller and lower: passed, it flies off to its side and the next
    /// comes forward; taken back, it comes in from the side it went to
    private func cards(_ rows: ArraySlice<Row>) -> some View {
        let lift = min(1, abs(drag.width) / 110) // the next grows forward as the top is dragged off
        return VStack(spacing: 24) {
            ZStack {
                // k: the place in the whole deck, so the one leaving (or coming back) stays over the next
                ForEach(Array(zip(rows.indices, rows)), id: \.1.id) { k, row in
                    let i = k - rows.startIndex
                    let step = max(0, CGFloat(i) - (i > 0 ? lift : 0))
                    DigestCard(row: row)
                        .matchedTransitionSource(id: row.id, in: zoom)
                        .overlay { // darker under, not see-through: the one under it doesn't show through
                            RoundedRectangle(cornerRadius: 28).fill(.black.opacity(step * 0.25)).allowsHitTesting(false)
                        }
                        .overlay(alignment: drag.width < 0 ? .topTrailing : .topLeading) { if i == 0 { stamp } }
                        .scaleEffect(1 - step * 0.05)
                        .offset(y: step * 28)
                        .offset(x: i == 0 ? drag.width : 0, y: i == 0 ? drag.height / 4 : 0)
                        .rotationEffect(.degrees(i == 0 && !reduceMotion ? drag.width / 24 : 0))
                        .zIndex(-Double(k))
                        .allowsHitTesting(i == 0)
                        .accessibilityHidden(i > 0)
                        .transition(i == 0 && !reduceMotion ? .offset(x: side * 700) : .opacity)
                        .onTapGesture { reading = row.id }
                        .gesture(DragGesture(minimumDistance: 20)
                            .updating($dragging) { _, on, _ in on = true }
                            .onChanged { drag = $0.translation }
                            .onEnded { v in
                                if abs(v.translation.width) > 110 { pass(v.translation.width > 0 ? .done : .later) }
                            })
                        .accessibilityAction(named: Text("完了")) { pass(.done) }
                        .accessibilityAction(named: Text("ストック")) { if library.keeps { pass(.kept) } }
                        .accessibilityAction(named: Text("あとで")) { pass(.later) }
                }
            }
            // Three: on a narrow screen the words alone, at the largest text sizes the icons (each still says its name)
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 16) { choices }.fixedSize()
                HStack(spacing: 8) { choices }.labelStyle(.titleOnly).fixedSize()
                HStack(spacing: 16) { choices }.labelStyle(.iconOnly)
            }
                .buttonStyle(.glass).controlSize(.large)
                .opacity(rows.isEmpty ? 0 : 1)
                .accessibilityHidden(rows.isEmpty)
                .allowsHitTesting(!rows.isEmpty)
        }
        .padding(20)
        .frame(maxWidth: 560, maxHeight: .infinity)
        // no .disabled(busy): it went with the done card's flight (a fade in place); pass and undo wait for busy
        // Let go and not passed (too short, the last one still on its way), or the touch taken away (no onEnded): back
        .onChange(of: dragging) { _, on in if !on && drag != .zero { withAnimation(.snappy) { drag = .zero } } }
        // Past the point where letting go passes it: a tap; passed, done a success, later a tick
        .sensoryFeedback(.impact(weight: .light), trigger: abs(drag.width) > 110) { _, armed in armed }
        .sensoryFeedback(trigger: passed.count) { _, _ in passed.way == .later ? .selection : .success }
    }

    /// What letting go of the card now does
    @ViewBuilder
    private var stamp: some View {
        if abs(drag.width) > 40 {
            let done = drag.width > 0
            Label(done ? "完了" : "あとで", systemImage: done ? "checkmark" : "clock")
                .font(.headline).foregroundStyle(.white)
                .padding(.horizontal, 14).padding(.vertical, 8)
                .background(done ? Color.filledGreen : .filled, in: Capsule())
                .padding(16)
                .opacity(min(1, (abs(drag.width) - 40) / 70))
        }
    }

    @ViewBuilder
    private var choices: some View {
        // As the swipes: あとで on the left, 完了 on the right
        Button { pass(.later) } label: { Label("あとで", systemImage: "clock") }
        if library.keeps { Button { pass(.kept) } label: { Label("ストック", systemImage: "bookmark") } }
        Button { pass(.done) } label: { Label("完了", systemImage: "checkmark") }
    }

    /// The card on top gone by; done or kept, the server's told (and it's back on top if it can't be)
    private func pass(_ way: Deck.Way) {
        guard !busy, let row = deck?.top else { return }
        let seen = Seen.card(row, page: pages[row.id])
        side = way == .later ? -1 : 1 // before: the card leaves to it
        withAnimation(.snappy) {
            deck?.pass(way)
            drag = .zero
        }
        passed = (passed.count + 1, way)
        reading = nil
        if way == .later && opened.contains(row.id) { // its page made it read: later is unread still
            Task {
                do { try await library.setRead(row, read: false) } catch { self.error = Library.say(error) }
            }
        }
        guard way != .later else { return }
        tell({ way == .kept ? try await library.keep(row.id, true, refresh: false) : try await library.markDone(row.id, latest: seen, done: true, refresh: false) }) { _ = deck?.back() }
    }

    /// The last card back on top; it was done or kept: not any more. Left for later after its page was read: read again
    private func undo() {
        guard !busy, let last = deck?.past.last else { return }
        side = last == .later ? -1 : 1 // it comes back from the side it went to
        guard let (row, way) = withAnimation(.snappy, { deck?.back() }) else { return }
        if way != .later {
            tell({ way == .kept ? try await library.keep(row.id, false, refresh: false) : try await library.markDone(row.id, latest: .row(row), done: false, refresh: false) }) { deck?.pass(way) }
        } else if opened.contains(row.id) {
            Task {
                do { try await library.setRead(row, read: true) } catch { self.error = Library.say(error) }
            }
        }
    }

    private func tell(_ f: @escaping () async throws -> Void, else undo: @escaping () -> Void) {
        busy = true
        Task {
            do { try await f() } catch {
                withAnimation(.snappy) { undo() }
                self.error = Library.say(error)
            }
            busy = false
        }
    }
}

/// One unread artifact: its picture over its colors, its title, what it is, and where from
struct DigestCard: View {
    let row: Row

    var body: some View {
        DigestCardInside(row: row)
            .frame(maxWidth: .infinity, maxHeight: 520)
            .background(Color(uiColor: .secondarySystemBackground)) // opaque: a card under doesn't show through
            .clipShape(.rect(cornerRadius: 28))
            .shadow(color: .black.opacity(0.15), radius: 16, y: 6)
            .contentShape(.rect(cornerRadius: 28))
            .accessibilityElement(children: .combine)
            .accessibilityHint(Text("タップで開く"))
    }
}

struct DigestCardInside: View {
    @Environment(Library.self) private var library
    @Environment(\.dynamicTypeSize) private var textSize
    let row: Row

    var body: some View {
        let kind = Kind(of: row.entry)
        // One under another at the accessibility text sizes, as a row's (RowView)
        let tall = textSize.isAccessibilitySize
        let line = tall ? AnyLayout(VStackLayout(alignment: .leading, spacing: 2)) : AnyLayout(HStackLayout(spacing: 6))
        VStack(alignment: .leading, spacing: 0) {
            Cover(id: row.id, version: row.version, kind: kind, picture: row.image != nil)
                .frame(height: tall ? 80 : 200) // the words need the room
                .clipped()
                .accessibilityHidden(true)

            VStack(alignment: .leading, spacing: 10) {
                Text(row.title).font(.title2.bold()).lineLimit(4)
                if let d = row.description, !d.isEmpty {
                    Text(d).font(.body).foregroundStyle(.secondary).lineLimit(5)
                }
                Spacer(minLength: 0)
                line {
                    if let p = row.project { HStack(spacing: 6) { ProjectBadge(name: p); Text(p).lineLimit(1) } }
                    Text(kind.label + (row.version > 1 ? " · v\(row.version)" : "")).lineLimit(1).layoutPriority(1)
                    if !tall { Spacer(minLength: 0) }
                    Text(row.updated, format: .relative(presentation: .named, unitsStyle: .narrow)).monospacedDigit().lineLimit(1).fixedSize()
                }
                .font(.footnote).foregroundStyle(.secondary)
            }
            .padding(20)
        }
    }
}

/// An artifact's picture over its colors: its thumbnail sharp and small, and its colors spread behind; a symbol for
/// one without. The cards' top, and a page's while it loads (the card it opened from grows into it)
struct Cover: View {
    @Environment(Library.self) private var library
    let id: String
    let version: Int
    let kind: Kind
    let picture: Bool // an image in it: a thumbnail of it (pages and videos have one of their own)

    var body: some View {
        ZStack {
            Rectangle().fill(Color(hex: library.color(kind)).gradient)
            if picture || [.video, .html, .whiteboard].contains(kind) {
                // The list's 176 px picture: sharp small, and its colors spread behind
                CachedImage(url: library.api.thumbURL(id, version: version), now: true) { phase in
                    if let image = phase.image {
                        ZStack {
                            image.resizable().scaledToFill().blur(radius: 30).opacity(0.8)
                            image.resizable().scaledToFill().frame(width: 120, height: 120).clipShape(.rect(cornerRadius: 18))
                                .shadow(radius: 12, y: 4)
                        }
                    } else {
                        Image(systemName: kind.symbol).font(.system(size: 48)).foregroundStyle(.white)
                    }
                }
            } else {
                Image(systemName: kind.symbol).font(.system(size: 48)).foregroundStyle(.white)
            }
        }
    }
}

/// The end's check mark, drawn as it comes in
private struct DrawnCheck: View {
    @State private var drawn = false

    var body: some View {
        Image(systemName: "checkmark.circle")
            .symbolEffect(.drawOn, isActive: !drawn)
            .task {
                try? await Task.sleep(for: .milliseconds(200))
                drawn = true
            }
    }
}
