import SwiftUI

/// The unread, one card at a time: swiped right (or 完了) it's done, left (or あとで) it stays as it is; a tap reads it,
/// with the same two under the page. Each goes on to the next card; ↩ takes the last one back.
struct DigestView: View {
    @Environment(Library.self) private var library
    @Environment(\.dismiss) private var dismiss
    /// The list's project and device: the cards are of them
    let filter: Filter
    @State private var deck: Deck?
    @State private var failed: String?
    @State private var reading: String?
    @State private var opened: Set<String> = [] // cards whose page was read here: read on the server since
    @State private var drag = CGSize.zero
    @State private var busy = false
    @State private var error: String?

    var body: some View {
        NavigationStack {
            Group {
                if let deck {
                    if let row = deck.top {
                        cards(row, behind: deck.next)
                    } else if deck.rows.isEmpty {
                        ContentUnavailableView {
                            Label("未読はありません", systemImage: "checkmark.circle")
                        } actions: {
                            Button("閉じる") { dismiss() }
                        }
                    } else { // all gone through: the later ones are unread still
                        let done = deck.past.filter { $0 }.count
                        ContentUnavailableView {
                            Label("最後まで見ました", systemImage: "checkmark.circle")
                        } description: {
                            Text("完了 \(done)・あとで \(deck.past.count - done)")
                        } actions: {
                            if done < deck.past.count {
                                Button("あとでにしたものをもう一度") { Task { await load() } }.buttonStyle(.borderedProminent)
                            }
                            Button("閉じる") { dismiss() }
                        }
                    }
                } else if let failed {
                    ContentUnavailableView("読み込めませんでした", systemImage: "wifi.exclamationmark", description: Text(failed))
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
                ArtifactView(id: id, select: { other in
                    // a related one; this one deleted (the card's: on to the next)
                    if let other {
                        reading = other
                    } else if id == deck?.top?.id {
                        withAnimation(.snappy) { deck?.drop() } // gone: nothing to take back
                        reading = nil
                    } else {
                        reading = nil
                    }
                })
                .id(id)
                .onAppear { opened.insert(id) }
                .toolbar {
                    if id == deck?.top?.id {
                        ToolbarItemGroup(placement: .bottomBar) { choices }
                    }
                }
            }
            .alert("できませんでした", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {} message: { Text(error ?? "") }
        }
        .presentationBackground(Color(uiColor: .systemBackground)) // glass let the list show through, back from a page
        .task { await load() }
        .onDisappear { Task { await library.refresh() } } // what was done, off the list: once, not on each card
    }

    private func load() async {
        deck = nil
        do {
            // ponytail: the 200 newest of the list's project and device, as the list's page holds at most: the
            // unread are new versions, so newest
            let p = try await library.api.list(Filter(project: filter.project, device: filter.device), limit: 200)
            deck = Deck(p.artifacts.filter { $0.unread == true })
        } catch {
            failed = Library.say(error)
        }
    }

    private func cards(_ row: Row, behind: Row?) -> some View {
        VStack(spacing: 24) {
            ZStack {
                if let behind {
                    DigestCard(row: behind).scaleEffect(0.94).offset(y: 14).opacity(0.5).allowsHitTesting(false)
                }
                DigestCard(row: row)
                    .overlay(alignment: drag.width < 0 ? .topTrailing : .topLeading) { stamp }
                    .offset(x: drag.width, y: drag.height / 4)
                    .rotationEffect(.degrees(drag.width / 24))
                    .onTapGesture { reading = row.id }
                    .gesture(DragGesture(minimumDistance: 20)
                        .onChanged { drag = $0.translation }
                        .onEnded { v in
                            if abs(v.translation.width) > 110 { pass(done: v.translation.width > 0) } else { withAnimation(.snappy) { drag = .zero } }
                        })
                    .accessibilityAction(named: Text("完了")) { pass(done: true) }
                    .accessibilityAction(named: Text("あとで")) { pass(done: false) }
                    .id(row.id)
                    .transition(.opacity)
            }
            HStack(spacing: 16) { choices }
                .buttonStyle(.glass).controlSize(.large)
        }
        .padding(20)
        .frame(maxWidth: 560, maxHeight: .infinity)
        .disabled(busy)
    }

    /// What letting go of the card now does
    @ViewBuilder
    private var stamp: some View {
        if abs(drag.width) > 40 {
            let done = drag.width > 0
            Label(done ? "完了" : "あとで", systemImage: done ? "checkmark" : "clock")
                .font(.headline).foregroundStyle(.white)
                .padding(.horizontal, 14).padding(.vertical, 8)
                .background(done ? Color.green : Color.orange, in: Capsule())
                .padding(16)
                .opacity(min(1, (abs(drag.width) - 40) / 70))
        }
    }

    @ViewBuilder
    private var choices: some View {
        // As the swipes: あとで on the left, 完了 on the right
        Button { pass(done: false) } label: { Label("あとで", systemImage: "clock") }
        Button { pass(done: true) } label: { Label("完了", systemImage: "checkmark") }
    }

    /// The card on top gone by, done or kept; done, the server's told (and it's back on top if it can't be)
    private func pass(done: Bool) {
        guard !busy, let row = deck?.top else { return }
        withAnimation(.snappy) { deck?.pass(done: done) }
        drag = .zero
        reading = nil
        if !done && opened.contains(row.id) { // its page made it read: later is unread still
            Task {
                do { try await library.setRead(row, read: false) } catch { self.error = Library.say(error) }
            }
        }
        guard done else { return }
        mark(row, done: true) { _ = deck?.back() }
    }

    /// The last card back on top; it was done: not any more. Left for later after its page was read: read again
    private func undo() {
        guard !busy, let (row, done) = withAnimation(.snappy, { deck?.back() }) else { return }
        if done { mark(row, done: false) { deck?.pass(done: true) } } else if opened.contains(row.id) {
            Task {
                do { try await library.setRead(row, read: true) } catch { self.error = Library.say(error) }
            }
        }
    }

    private func mark(_ row: Row, done: Bool, else undo: @escaping () -> Void) {
        busy = true
        Task {
            // Read, a newer version may have come: the latest the page showed
            do { try await library.markDone(row.id, latest: library.details[row.id]?.version ?? row.version, done: done, refresh: false) } catch {
                withAnimation(.snappy) { undo() }
                self.error = Library.say(error)
            }
            busy = false
        }
    }
}

/// One unread artifact: its picture over its colors, its title, what it is, and where from
private struct DigestCard: View {
    @Environment(Library.self) private var library
    let row: Row

    var body: some View {
        let kind = Kind(of: row.entry)
        VStack(alignment: .leading, spacing: 0) {
            ZStack {
                Rectangle().fill(Color(hex: library.color(kind)).gradient)
                if row.image != nil || kind == .video || kind == .html {
                    // The list's 176 px picture: sharp small, and its colors spread behind
                    CachedImage(url: library.api.thumbURL(row.id, version: row.version), now: true) { phase in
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
            .frame(height: 200)
            .clipped()
            .accessibilityHidden(true)

            VStack(alignment: .leading, spacing: 10) {
                Text(row.title).font(.title2.bold()).lineLimit(4)
                if let d = row.description, !d.isEmpty {
                    Text(d).font(.body).foregroundStyle(.secondary).lineLimit(5)
                }
                Spacer(minLength: 0)
                HStack(spacing: 6) {
                    if let p = row.project {
                        ProjectBadge(name: p)
                        Text(p).lineLimit(1)
                    }
                    Text(kind.label + (row.version > 1 ? " · v\(row.version)" : "")).lineLimit(1).fixedSize()
                    Spacer(minLength: 0)
                    Text(row.updated, format: .relative(presentation: .named, unitsStyle: .narrow)).monospacedDigit().lineLimit(1).fixedSize()
                }
                .font(.footnote).foregroundStyle(.secondary)
            }
            .padding(20)
        }
        .frame(maxWidth: .infinity, maxHeight: 520)
        .background(.background.secondary)
        .clipShape(.rect(cornerRadius: 28))
        .shadow(color: .black.opacity(0.15), radius: 16, y: 6)
        .contentShape(.rect(cornerRadius: 28))
        .accessibilityElement(children: .combine)
        .accessibilityHint(Text("タップで開く"))
    }
}
