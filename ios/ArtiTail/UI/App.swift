import AVFoundation
import SwiftUI
import WidgetKit

@main
struct ArtiTailApp: App {
    @UIApplicationDelegateAdaptor private var delegate: AppDelegate
    @State private var server = Server()

    init() {
        // Videos keep playing in picture in picture, and with the ring switch on silent
        try? AVAudioSession.sharedInstance().setCategory(.playback, mode: .moviePlayback)
        URLCache.shared.removeAllCachedResponses() // the system's cache: not kept between runs
        Picked.removeLeft()
    }

    var body: some Scene {
        WindowGroup {
            if let library = server.library {
                RootView()
                    .environment(server)
                    .environment(library)
                    .environment(delegate)
                    .id(server.url) // another server: nothing of the last one's kept
            } else {
                SetupView().environment(server)
            }
        }
    }
}

/// What is drawn or written isn't kept on this phone: over the page, and in the sheet where it is written
struct DraftWarning: View {
    @Environment(Library.self) private var library

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label("この端末に下書きの変更を保存できていません", systemImage: "exclamationmark.triangle")
                .font(.subheadline.bold())
            Text("アプリを閉じると、編集内容が失われたり、古い下書きが戻る場合があります。")
                .font(.caption)
            Button("端末保存を再試行") { library.keepDrafts(); library.keepUnsent() }.buttonStyle(.bordered)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(12).background(.regularMaterial)
    }
}

/// The list and the artifact picked: side by side on an unfolded phone, one at a time folded.
struct RootView: View {
    @Environment(Library.self) private var library
    @Environment(AppDelegate.self) private var delegate
    @Environment(\.scenePhase) private var scenePhase
    @State private var selected: Row.ID?
    @State private var place: Place? // a link's version and file, till its artifact shows them
    @State private var digesting = false // the unread's cards over the list, and the artifact beside it
    @State private var columns = NavigationSplitViewVisibility.automatic
    @State private var before: NavigationSplitViewVisibility? // the columns as they were, while one is full screen
    @Namespace private var zoom // a row's picture opens into its page

    @ViewBuilder private var draftWarning: some View {
        if library.draftsSaveFailed || library.unsentSaveFailed { DraftWarning() }
    }

    var body: some View {
        NavigationSplitView(columnVisibility: $columns) {
            ListView(selected: $selected, digesting: $digesting, zoom: zoom)
                .safeAreaInset(edge: .top, spacing: 0) { if selected == nil { draftWarning } }
        } detail: {
            if let id = selected {
                ArtifactView(id: id, place: $place, covered: digesting, select: { selected = $0 }).id(id)
                    .safeAreaInset(edge: .top, spacing: 0) { draftWarning }
                    .navigationTransition(.zoom(sourceID: id, in: zoom))
            } else {
                ContentUnavailableView("左の一覧から選んでください", systemImage: "sidebar.left")
            }
        }
        .onPreferenceChange(FullScreen.self) { on in
            if on, before == nil { before = columns; columns = .detailOnly } else if !on, let b = before { columns = b; before = nil }
        }
        .task {
            // A new artifact or version shows up within half a minute while the app is open (and at once: whether
            // this phone is the owner's)
            while !Task.isCancelled {
                await library.refresh()
                try? await Task.sleep(for: .seconds(30))
            }
        }
        .task(id: scenePhase == .active && library.isOwner) { // and at once: what's published (the owner's)
            if scenePhase == .active && library.isOwner { await library.listen() }
        }
        .onChange(of: scenePhase) { _, now in
            if now == .active {
                Task {
                    await library.refresh()
                    if let t = delegate.token { await library.registerPush(t) } // Apple may have refused it meanwhile: the Mac forgot it
                    else if delegate.refused != nil { await delegate.ask() }
                }
            }
            if now == .background {
                WidgetCenter.shared.reloadAllTimelines() // what was added or done here, on the home screen
                library.keepDrafts() // iOS may close the app now: its board drafts stay
                library.keepUnsent()
            }
        }
        // Notifications: asked of the owner only (the server tells no one else); a tapped one opens its artifact
        .onChange(of: library.isOwner, initial: true) { _, owner in
            guard owner else { return }
            Task {
                await delegate.ask()
                if let t = delegate.token { await library.registerPush(t) } // another server: the token is the same, so it won't change
            }
            Task { await library.sweep() } // the list read: what is kept for artifacts removed for good elsewhere
        }
        .onChange(of: delegate.token, initial: true) { _, t in if let t { Task { await library.registerPush(t) } } }
        .onChange(of: delegate.opened, initial: true) { _, id in
            if let id {
                selected = id
                delegate.opened = nil
            }
        }
        .alert("コメントを送れませんでした", isPresented: Binding(get: { library.unsentWhy != nil }, set: { if !$0 { library.unsentWhy = nil } })) {} message: {
            Text("\(library.unsentWhy ?? "")\n書いたものは残っています。")
        }
        .onOpenURL { url in if let p = Row.linked(url) { place = p; selected = p.id } }
    }
}

/// The first launch: which ArtiTail (the address Safari opens it at).
struct SetupView: View {
    @Environment(Server.self) private var server
    @Environment(\.scenePhase) private var scenePhase
    @State private var text = ""
    @State private var error: String?
    @State private var trying = false

    var body: some View {
        ScrollView {
            VStack(spacing: 28) {
                VStack(spacing: 12) {
                    Image("Logo").resizable().frame(width: 96, height: 96)
                        .clipShape(.rect(cornerRadius: 22))
                        .shadow(color: .pink.opacity(0.35), radius: 18, y: 6)
                        .accessibilityHidden(true)
                    Text("ArtiTail").font(.largeTitle.bold())
                }
                .padding(.top, 48)

                VStack(alignment: .leading, spacing: 8) {
                    Text("ArtiTail のアドレス").font(.footnote.weight(.semibold)).foregroundStyle(.secondary)
                    HStack(spacing: 10) {
                        Image(systemName: "globe").foregroundStyle(.secondary)
                        TextField("artitail.example.ts.net", text: $text)
                            .textContentType(.URL)
                            .keyboardType(.URL)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .submitLabel(.go)
                            .onSubmit(go)
                    }
                    .padding(.horizontal, 16).frame(minHeight: 52) // larger text: taller
                    .background(.fill.tertiary, in: .rect(cornerRadius: 14))
                    if let error {
                        Label(error, systemImage: "exclamationmark.triangle.fill").font(.footnote).foregroundStyle(.red)
                    }
                }

                Button(action: go) {
                    ZStack {
                        Text("接続").opacity(trying ? 0 : 1)
                        if trying { ProgressView().tint(.white) }
                    }
                    .font(.headline).frame(maxWidth: .infinity, minHeight: 52)
                }
                .buttonStyle(.borderedProminent).tint(.filled).buttonBorderShape(.roundedRectangle(radius: 14))
                .disabled(trying || text.trimmingCharacters(in: .whitespaces).isEmpty)

                VStack(alignment: .leading, spacing: 14) {
                    Step(n: 1, "この端末の Tailscale をオンにします。")
                    Step(n: 2, "Safari で ArtiTail を開いているアドレスを入れます。")
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(.horizontal, 24)
            .frame(maxWidth: 480)
            .frame(maxWidth: .infinity)
        }
        .scrollDismissesKeyboard(.interactively)
        .task(id: scenePhase) { if scenePhase == .active { server.look(unlocked: UIApplication.shared.isProtectedDataAvailable) } }
    }

    private func go() {
        trying = true
        error = nil
        Task {
            do { try await server.connect(text) } catch { self.error = Library.say(error) }
            trying = false
        }
    }
}

/// A numbered step of the first launch
private struct Step: View {
    @ScaledMetric(relativeTo: .footnote) private var circle = 22.0
    let n: Int, text: LocalizedStringKey
    init(n: Int, _ text: LocalizedStringKey) { (self.n, self.text) = (n, text) }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            Text("\(n)").font(.footnote.bold()).foregroundStyle(.white)
                .frame(width: circle, height: circle).background(Color.filled, in: .circle)
            Text(text).font(.subheadline).foregroundStyle(.secondary)
        }
        .accessibilityElement(children: .combine)
    }
}
