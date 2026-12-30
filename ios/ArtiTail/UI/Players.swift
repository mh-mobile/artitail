import AVKit
import MediaPlayer
import SwiftUI
import WebKit

/// A page of the files host. Its CSP sandboxes it there, as in the browser; here it also keeps nothing (no
/// cookies or storage between artifacts), and a link to another site opens in Safari, not in this view.
struct WebView: UIViewRepresentable {
    let url: URL
    /// What covers the page where it runs under the bars (SwiftUI's safe area, which UIKit isn't given)
    var covered = EdgeInsets()
    /// A new window (target=_blank, window.open) for the files host opens here, not in Safari
    var inPlace = false
    /// The page loaded, or failed to
    var loaded: () -> Void = {}
    /// The app's own page (the web app, not an artifact's): its storage kept (a whiteboard's draft), no swipe back
    /// (a stroke from the edge), and what it says (webkit.messageHandlers.artitail.postMessage) answered here
    var said: (@MainActor (Any) async throws -> Any?)?
    /// The other artifact a link leads to (Row.led), and what opens it: not this view, whose title, comments and questions
    /// are this one's
    var leads: ((URL) -> Place?)?
    var open: (Place) -> Void = { _ in }
    /// Something was written in the page (an artifact's), by its reader: not by a script
    var typed: (() -> Void)?
    /// Run once the page has loaded (the app's page only)
    var then: String?
    /// The page didn't come: that is said in its place, with もう一度 (after loaded)
    var missed: () -> Void = {}

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> WKWebView {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = said == nil ? .nonPersistent() : .default()
        config.allowsInlineMediaPlayback = true
        if leads != nil { // when the reader last pressed something in it (a press a script makes isn't one), where the page can't change it
            config.userContentController.addUserScript(WKUserScript(source: "var pressed = 0; addEventListener('click', e => { if (e.isTrusted) pressed = Date.now() }, true)",
                                                                    injectionTime: .atDocumentStart, forMainFrameOnly: false, in: .defaultClient))
        }
        if typed != nil {
            config.userContentController.addUserScript(WKUserScript(source: "addEventListener('input', e => { if (e.isTrusted) webkit.messageHandlers.typed.postMessage(0) }, true)",
                                                                    injectionTime: .atDocumentStart, forMainFrameOnly: true, in: .defaultClient))
            config.userContentController.addScriptMessageHandler(context.coordinator, contentWorld: .defaultClient, name: "typed")
        }
        if said != nil { config.userContentController.addScriptMessageHandler(context.coordinator, contentWorld: .page, name: "artitail") }
        let v = said == nil ? WKWebView(frame: .zero, configuration: config) : AppPage(frame: .zero, configuration: config)
        if said != nil { v.isOpaque = false; v.backgroundColor = .clear; v.scrollView.backgroundColor = .clear } // no white till the page draws (dark mode)
        v.navigationDelegate = context.coordinator
        v.uiDelegate = context.coordinator
        v.allowsBackForwardNavigationGestures = said == nil
        v.isInspectable = false
        inset(v)
        v.load(URLRequest(url: url))
        context.coordinator.home = url
        context.coordinator.loaded = loaded
        context.coordinator.inPlace = inPlace
        context.coordinator.leads = leads
        context.coordinator.open = open
        context.coordinator.typed = typed
        context.coordinator.said = said
        context.coordinator.then = then
        context.coordinator.first = then
        context.coordinator.missed = missed
        return v
    }

    static func dismantleUIView(_ v: WKWebView, coordinator: Coordinator) {
        coordinator.again?.cancel()
        v.configuration.userContentController.removeAllScriptMessageHandlers() // it holds the coordinator
    }

    func updateUIView(_ v: WKWebView, context: Context) {
        inset(v)
        context.coordinator.leads = leads
        context.coordinator.open = open
        context.coordinator.typed = typed
        context.coordinator.said = said // another artifact's (the view kept, its id another): said to the one shown
        guard context.coordinator.home != url else { return }
        context.coordinator.home = url
        context.coordinator.came = false
        v.load(URLRequest(url: url))
    }

    /// The page runs under the side column and the bottom: WebKit is told what covers it there. Not the top: WebKit
    /// puts a page back at offset 0 while it loads, which a top inset leaves under the bars.
    private func inset(_ v: WKWebView) {
        let i = UIEdgeInsets(top: 0, left: 0, bottom: covered.bottom, right: covered.trailing)
        if v.obscuredContentInsets != i { v.obscuredContentInsets = i }
    }

    /// A page that runs no scripts, so says no press (Markdown's rendering, a PDF): its links are only pressed
    nonisolated static func scriptless(_ page: URL?) -> Bool { page.map { [.doc, .pdf].contains(Kind(of: $0.lastPathComponent)) } ?? false }

    @MainActor final class Coordinator: NSObject, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandlerWithReply {
        var home: URL?
        var inPlace = false
        var loaded: () -> Void = {}
        var leads: ((URL) -> Place?)?
        var open: (Place) -> Void = { _ in }
        var typed: (() -> Void)?
        var said: (@MainActor (Any) async throws -> Any?)?
        var then: String?
        var missed: () -> Void = {}
        var first: String? // then, for the page loaded again from nothing
        var came = false // the page has been shown: what fails after it (a link) leaves it there
        var again: Task<Void, Never>?
        private var blank: UIView?
        private var stopped = Date.distantPast

        /// The page didn't come (offline, the Mac asleep): said, not a white page, and asked for again every 5 s till
        /// it comes. once: not by itself
        private func missing(_ v: WKWebView, _ why: String?, once: Bool = false) {
            again?.cancel()
            if !once {
                again = Task { [weak self, weak v] in
                    try? await Task.sleep(for: .seconds(5))
                    if !Task.isCancelled, let v { self?.load(v) }
                }
            }
            missed()
            guard blank == nil else { return }
            var c = UIContentUnavailableConfiguration.empty()
            c.image = UIImage(systemName: "wifi.exclamationmark")
            c.text = String(localized: "読み込めませんでした")
            c.secondaryText = why
            c.button = .tinted()
            c.button.title = String(localized: "もう一度")
            c.buttonProperties.primaryAction = UIAction { [weak self, weak v] _ in if let v { self?.load(v) } }
            c.background.backgroundColor = .systemBackground
            c.directionalLayoutMargins.trailing += v.obscuredContentInsets.right // not under the side column
            let b = UIContentUnavailableView(configuration: c)
            b.frame = v.bounds
            b.autoresizingMask = [.flexibleWidth, .flexibleHeight]
            v.addSubview(b)
            blank = b
        }

        private func load(_ v: WKWebView) {
            again?.cancel()
            then = first
            if let home { v.load(URLRequest(url: home)) }
        }

        private func failed(_ v: WKWebView, _ error: any Error) {
            loaded()
            let e = error as NSError
            // Cancelled: another load took its place. WebKit's own: a link given to Safari, a download
            guard !came, (error as? URLError)?.code != .cancelled, e.domain != "WebKitErrorDomain" else { return }
            missing(v, Library.say(error))
        }

        // iOS stopped the page (memory): white till loaded again. One that stops again within two minutes isn't, by itself
        func webViewWebContentProcessDidTerminate(_ v: WKWebView) {
            came = false
            defer { stopped = .now }
            loaded()
            if stopped.timeIntervalSinceNow > -120 { missing(v, nil, once: true) } else { load(v) }
        }

        func webView(_ webView: WKWebView, didCommit navigation: WKNavigation!) {
            blank?.removeFromSuperview()
            blank = nil
        }

        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
            came = true
            again?.cancel()
            loaded()
            if let s = then, let u = webView.url, sameOrigin(home, u.scheme, u.host(), u.port) { then = nil; webView.evaluateJavaScript(s) }
        }

        // From the app's page only: not a frame in it, nor another site it went to
        func userContentController(_ c: WKUserContentController, didReceive m: WKScriptMessage) async -> (Any?, String?) {
            if m.name == "typed" { typed?(); return (nil, nil) }
            let o = m.frameInfo.securityOrigin
            guard let said, m.frameInfo.isMainFrame, sameOrigin(home, o.protocol, o.host, o.port) else { return (nil, "refused") }
            do { return (try await said(m.body), nil) } catch { return (nil, Library.say(error)) }
        }
        func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: any Error) { failed(webView, error) }
        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: any Error) { failed(webView, error) }

        // The artifact's own pages stay here; any other site opens in Safari, for a link tapped only: a page's script
        // (anyone on the tailnet can publish one) doesn't open Safari or another app (a universal link) unasked
        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
            guard let u = action.request.url else { return .cancel }
            if action.targetFrame?.isMainFrame != false, let other = leads?(u) {
                // A link, or a button whose script goes there; a page doesn't take the screen away by itself
                let plain = action.navigationType == .linkActivated && WebView.scriptless(action.sourceFrame.request.url)
                let pressed = try? await webView.evaluateJavaScript("Date.now() - pressed < 2000", in: action.sourceFrame, contentWorld: .defaultClient)
                if plain || pressed as? Bool == true { open(other) }
                return .cancel
            }
            let ours = u.host() == home?.host() && u.port == home?.port || u.scheme == "about" || u.scheme == "blob" || u.scheme == "data"
            if ours || action.targetFrame?.isMainFrame == false { return .allow }
            if action.navigationType == .linkActivated, u.scheme == "http" || u.scheme == "https" || u.scheme == "mailto" {
                await UIApplication.shared.open(u)
            }
            return .cancel
        }

        // target=_blank and window.open: Safari (inPlace, the files host's: here, as a link tapped is)
        func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration, for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
            guard let u = action.request.url, u.scheme == "http" || u.scheme == "https" else { return nil }
            if let other = leads?(u) { open(other); return nil }
            if inPlace, u.scheme == home?.scheme, u.host() == home?.host(), u.port == home?.port { webView.load(action.request) } else { UIApplication.shared.open(u) }
            return nil
        }

        // A page's alert and confirm (a whiteboard's 全部消す asks first): WebKit shows none by itself, and a confirm
        // nobody answers is false, so the button did nothing
        func webView(_ webView: WKWebView, runJavaScriptAlertPanelWithMessage message: String, initiatedByFrame frame: WKFrameInfo) async {
            _ = await ask(webView, message, cancel: nil)
        }

        func webView(_ webView: WKWebView, runJavaScriptConfirmPanelWithMessage message: String, initiatedByFrame frame: WKFrameInfo) async -> Bool {
            await ask(webView, message, cancel: String(localized: "キャンセル"))
        }

        /// The message with OK (true) and cancel (false) when given; nothing to show it on: false
        private func ask(_ webView: WKWebView, _ message: String, cancel: String?) async -> Bool {
            guard var top = webView.window?.rootViewController else { return false }
            while let p = top.presentedViewController { top = p }
            return await withCheckedContinuation { done in
                let a = UIAlertController(title: nil, message: message, preferredStyle: .alert)
                if let cancel { a.addAction(UIAlertAction(title: cancel, style: .cancel) { _ in done.resume(returning: false) }) }
                a.addAction(UIAlertAction(title: "OK", style: .default) { _ in done.resume(returning: true) })
                top.present(a, animated: true)
            }
        }
    }
}

/// The app's page: drawn on, so what a stroke would set off around it is off while it is shown: the swipe back from
/// anywhere (iOS 26's), and the swipe that closes a page opened with a zoom. The edge's swipe back stays.
final class AppPage: WKWebView {
    /// Turned off, by how many pages shown (one comes into the window before the one it replaces leaves)
    private static var held: [ObjectIdentifier: (g: UIGestureRecognizer, n: Int)] = [:]
    private var mine: [ObjectIdentifier] = []

    override func didMoveToWindow() {
        super.didMoveToWindow()
        for k in mine {
            guard var h = Self.held[k] else { continue }
            h.n -= 1
            if h.n == 0 { h.g.isEnabled = true; Self.held[k] = nil } else { Self.held[k] = h }
        }
        mine = []
        guard window != nil else { return }
        let nav = sequence(first: self as UIResponder, next: \.next).lazy.compactMap { $0 as? UINavigationController }.first
        let around = sequence(first: superview, next: { $0?.superview }).compactMap { $0 }.flatMap { $0.gestureRecognizers ?? [] }
        for g in around + [nav?.interactiveContentPopGestureRecognizer].compactMap({ $0 }) where g is UIPanGestureRecognizer && !(g is UIScreenEdgePanGestureRecognizer) {
            let k = ObjectIdentifier(g)
            guard !mine.contains(k) else { continue }
            if let h = Self.held[k] { Self.held[k] = (h.g, h.n + 1) } else if g.isEnabled { g.isEnabled = false; Self.held[k] = (g, 1) } else { continue }
            mine.append(k)
        }
    }
}

/// The system's player: full screen, AirPlay, and picture in picture (the app goes on in the background). It keeps
/// its first url (one saved for offline meanwhile plays on): another video is another view (id)
struct VideoView: UIViewControllerRepresentable {
    let url: URL
    let playhead: Playhead
    var lead = true // the playhead's from the start; another beside it, once it is played

    func makeCoordinator() -> Again { Again() }

    func makeUIViewController(context: Context) -> AVPlayerViewController {
        let c = AVPlayerViewController()
        let player = AVPlayer(url: url)
        c.player = player
        context.coordinator.task = Task { [url, weak player] in
            var lost = Lost()
            while !Task.isCancelled, let p = player {
                p.retry(&lost) { AVPlayerItem(url: url) }
                try? await Task.sleep(for: .seconds(5))
            }
        }
        if lead { (playhead.player, playhead.aside) = (player, false) } else { player.currentItem?.preferredForwardBufferDuration = 1 } // not all of it read till it is played
        context.coordinator.playing = player.observe(\.timeControlStatus) { [weak playhead, lead] p, _ in
            Task { @MainActor in
                guard p.timeControlStatus != .paused else { return }
                playhead?.player = p
                playhead?.aside = !lead
                p.currentItem?.preferredForwardBufferDuration = 0
            }
        }
        c.allowsPictureInPicturePlayback = true
        c.canStartPictureInPictureAutomaticallyFromInline = true
        return c
    }

    func updateUIViewController(_ c: AVPlayerViewController, context: Context) {
        if lead, playhead.player == nil { playhead.player = c.player }
    }

    static func dismantleUIViewController(_ c: AVPlayerViewController, coordinator: Again) {
        coordinator.task?.cancel()
        coordinator.playing = nil
        c.player?.pause()
    }

    @MainActor final class Again {
        var task: Task<Void, Never>?
        var playing: NSKeyValueObservation?
    }
}

/// What AVPlayer.retry saw as it last looked
struct Lost {
    var at = CMTime.invalid, read = CMTime.invalid // where it waited, and what it had read
    var rounds = 0, wait = 2 // looks since with neither moved, and how many till it is asked again
    var from = CMTime.invalid // where that began
    var looked = ContinuousClock.now
}

extension AVPlayer {
    /// Looked at every 5 s: what couldn't be read for want of a connection is asked for again, from where it was. What
    /// can't be played isn't: it would be read over and over.
    @discardableResult func retry(_ lost: inout Lost, _ item: () -> AVPlayerItem) -> Bool {
        let now = ContinuousClock.now
        // The app was asleep meanwhile: what waited to play doesn't begin by itself as it is opened again, hours later
        if now - lost.looked > .seconds(60), timeControlStatus == .waitingToPlayAtSpecifiedRate { pause() }
        lost.looked = now
        guard let was = currentItem else { return false }
        // The connection lost while it plays: AVPlayer says nothing and waits for good, unless it is asked again
        if was.status == .readyToPlay, timeControlStatus == .waitingToPlayAtSpecifiedRate {
            let read = was.loadedTimeRanges.last?.timeRangeValue.end ?? .zero
            lost.rounds = lost.at == currentTime() && lost.read == read ? lost.rounds + 1 : 0
            (lost.at, lost.read) = (currentTime(), read)
            if lost.rounds >= lost.wait {
                (lost.rounds, lost.wait) = (0, min(lost.wait * 2, 6)) // a slow link is given longer
                // Just past what it has, and not where it is: to a time read, or its own, it asks for nothing
                let now = currentTime()
                if !(abs((now - lost.from).seconds) < 1) { lost.from = abs((now - read).seconds) < 1 ? read : now } // moved there by hand, what is read is elsewhere
                let past = lost.from + CMTime(seconds: 0.1, preferredTimescale: 600)
                seek(to: now == past ? past + CMTime(seconds: 0.1, preferredTimescale: 600) : past, toleranceBefore: .zero, toleranceAfter: .zero)
            }
            return false
        }
        (lost.rounds, lost.wait, lost.from) = (0, 2, .invalid)
        guard was.status == .failed, offline(was.error) else { return false }
        let at = currentTime(), on = timeControlStatus != .paused
        replaceCurrentItem(with: item())
        if at.seconds > 0 { seek(to: at) }
        if on { play() }
        return true
    }
}

/// The connection's error, however deep in it (AVFoundation wraps it): not an answer that it isn't there
func offline(_ error: (any Error)?) -> Bool {
    guard let e = error as NSError? else { return false }
    let lost: [URLError.Code] = [.timedOut, .cannotFindHost, .cannotConnectToHost, .networkConnectionLost, .dnsLookupFailed, .notConnectedToInternet,
                                 .secureConnectionFailed, .internationalRoamingOff, .callIsActive, .dataNotAllowed]
    return e.domain == NSURLErrorDomain && lost.contains { $0.rawValue == e.code } || e.domain == NSPOSIXErrorDomain || offline(e.userInfo[NSUnderlyingErrorKey] as? any Error)
}

/// A sound (a spoken summary, a voice memo): its buttons always in view, where the system's player shows them only
/// after a tap. It plays on with the screen locked, with the lock screen's own buttons.
struct SoundView: View {
    let url: URL
    let title: String
    let playhead: Playhead
    var script: URL? = nil // what is said, under the buttons
    @State private var sound: Sound?
    @State private var lines: [ScriptLine] = []
    @State private var times: [Double?] = [] // when each line is said, once found
    @State private var finding = false
    @State private var current: Int? // the line being said
    @State private var following = true // it is kept in view, till the reader scrolls
    @Environment(\.accessibilityReduceMotion) private var still
    @State private var dragged: Double? // where the slider is held
    @State private var waiting: Date? // since when the sound hasn't come

    var body: some View {
        VStack(spacing: 0) {
            controls
            if !lines.isEmpty {
                Divider()
                said
            }
        }
        .onAppear {
            if sound == nil { sound = Sound(url, title: title) } // its first url: one saved meanwhile plays on
            (playhead.player, playhead.aside) = (sound?.player, false)
        }
        .onDisappear { sound?.player.pause() }
        .task { // not read: again by itself, till it comes
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(5))
                sound?.again()
            }
        }
        .task(id: script) {
            guard let script else { return }
            var got: (Data, URLResponse)?
            while got == nil, !Task.isCancelled { // as the sound: again, till there is a connection
                got = try? await URLSession.artitail.data(from: script)
                if got == nil { try? await Task.sleep(for: .seconds(5)) }
            }
            guard let (d, r) = got, (r as? HTTPURLResponse)?.statusCode == 200 else { return }
            lines = scriptSentences(String(decoding: d, as: UTF8.self))
            finding = true
            times = (try? await scriptTimes(lines.map(\.text), in: url, script: script)) ?? []
            finding = false
        }
    }

    /// The script: the sentence being said marked and kept in view, one tapped played from
    private var said: some View {
        ScrollViewReader { scroll in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 2) {
                    ForEach(Array(lines.enumerated()), id: \.offset) { i, l in
                        VStack(alignment: .leading, spacing: 2) {
                            if !l.who.isEmpty { Text(l.who).font(l.text.isEmpty ? .headline : .caption.weight(.semibold)).foregroundStyle(l.text.isEmpty ? .primary : .secondary).padding(.horizontal, 8) }
                            if !l.text.isEmpty {
                                Text(l.text).textSelection(.enabled)
                                    .padding(.horizontal, 8).padding(.vertical, 4)
                                    .background(Color.accentColor.opacity(i == current ? 0.22 : 0), in: .rect(cornerRadius: 8))
                            }
                        }
                        .padding(.top, l.who.isEmpty ? 0 : 12)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .contentShape(.rect)
                        .onTapGesture { play(from: i) }
                        .accessibilityElement(children: .combine)
                        .accessibilityAddTraits(i == current ? .isSelected : [])
                        .accessibilityAction { play(from: i) }
                    }
                }
                .frame(maxWidth: 680).padding(.horizontal, 12).padding(.bottom, 60)
                .frame(maxWidth: .infinity)
            }
            .onScrollPhaseChange { _, now in if now == .interacting { following = false } }
            .onChange(of: current) { if following { show(scroll) } }
            .onChange(of: following) { if following { show(scroll) } }
        }
        .overlay(alignment: .bottom) {
            Group {
                if finding {
                    HStack { ProgressView(); Text("音声と台本を合わせています…") }.padding(.horizontal, 16).padding(.vertical, 10).glassEffect()
                } else if !following, current != nil {
                    Button("再生中の文へ", systemImage: "text.line.first.and.arrowtriangle.forward") { following = true }.buttonStyle(.glassProminent).tint(.filled)
                }
            }
            .font(.footnote).padding(.bottom, 12)
        }
    }

    private func show(_ scroll: ScrollViewProxy) {
        guard let current else { return } // an id of the same type as the rows', or it finds none
        withAnimation(still ? nil : .default) { scroll.scrollTo(current, anchor: UnitPoint(x: 0.5, y: 0.3)) }
    }

    private func play(from line: Int) {
        guard times.indices.contains(line), let at = times[line], let sound else { return }
        current = line // before it is followed: else the one said till now is scrolled to first
        following = true
        sound.seek(at) { sound.play() }
    }

    private var controls: some View {
        // The player says where it is when asked: asked four times a second, nothing to observe
        TimelineView(.periodic(from: .now, by: 0.25)) { now in
            let item = sound?.player.currentItem
            let length = item.map { $0.duration.seconds }.flatMap { $0.isFinite && $0 > 0 ? $0 : nil }
            let at = min(dragged ?? sound?.player.currentTime().seconds ?? 0, length ?? 0)
            let playing = sound.map { $0.player.timeControlStatus != .paused } ?? false
            let waits = item?.status != .readyToPlay || sound?.player.timeControlStatus == .waitingToPlayAtSpecifiedRate
            let waited = waiting.map { now.date.timeIntervalSince($0) } ?? 0
            VStack(spacing: lines.isEmpty ? 28 : 8) {
                if lines.isEmpty { // else the room is the script's
                    Image(systemName: Kind.audio.symbol)
                        .font(.system(size: 64)).foregroundStyle(.tint)
                        .accessibilityHidden(true)
                }
                if item?.status == .failed || sound?.trying == true && item?.status != .readyToPlay {
                    let lost = item?.status == .failed ? offline(item?.error) : true // else asked for again
                    Group {
                        if lost { Text("つながりません。Tailscale がオンか確かめてください。") } else { Text("再生できませんでした") }
                    }
                    .foregroundStyle(.secondary).multilineTextAlignment(.center)
                    if lost { Button("もう一度") { sound?.again() } }
                    ShareLink(item: url) { Text("開く・共有") }
                } else {
                    VStack(spacing: 4) {
                        Slider(value: Binding(get: { at }, set: { dragged = $0 }), in: 0...(length ?? 1)) { Text("再生位置") } onEditingChanged: { held in
                            if !held, let to = dragged { sound?.seek(to) { dragged = nil } }
                        }
                        .disabled(length == nil)
                        .accessibilityValue(Text(mmss(at)))
                        HStack {
                            Text(mmss(at))
                            Spacer()
                            Text(length.map(mmss) ?? "–:––")
                        }
                        .font(.caption).monospacedDigit().foregroundStyle(.secondary)
                        Group {
                            if waits, waited > 0.5 { // not at each start and tap
                                HStack {
                                    ProgressView().controlSize(.small)
                                    Group {
                                        if waited > 15 { Text("まだ届いていません。Tailscale がオンか確かめてください。") } else { Text("読み込んでいます…") }
                                    }
                                    .fixedSize(horizontal: false, vertical: true)
                                }
                            } else { Text(verbatim: " ") } // its room is kept, or the buttons would move
                        }
                        .font(.caption).foregroundStyle(.secondary).frame(minHeight: 20)
                        .dynamicTypeSize(...DynamicTypeSize.accessibility1) // larger, on the folded Duo it ran over the times and buttons
                    }
                    HStack(spacing: 32) {
                        Button("15 秒戻る", systemImage: "gobackward.15") { sound?.skip(-Sound.step) }.font(.title).disabled(length == nil)
                        Button(playing ? "一時停止" : "再生", systemImage: playing ? "pause.circle.fill" : "play.circle.fill") { sound?.toggle() }.font(.system(size: lines.isEmpty ? 72 : 52))
                        Button("15 秒進む", systemImage: "goforward.15") { sound?.skip(Sound.step) }.font(.title).disabled(length == nil)
                    }
                    .labelStyle(.iconOnly).buttonStyle(.plain) // 再生 before it has come: it begins as it comes
                    Menu {
                        Picker("再生速度", selection: Binding(get: { sound?.player.defaultRate ?? 1 }, set: { sound?.rate($0) })) {
                            ForEach([0.75, 1, 1.25, 1.5, 2] as [Float], id: \.self) { Text(verbatim: "\($0.formatted())×").tag($0) }
                        }
                    } label: { Text(verbatim: "\((sound?.player.defaultRate ?? 1).formatted())×").monospacedDigit().frame(minWidth: 60, minHeight: 44) }
                    .accessibilityLabel(Text("再生速度"))
                }
            }
            .frame(maxWidth: 480).padding(.horizontal, 32).padding(.vertical, 8)
            .frame(maxWidth: .infinity, maxHeight: lines.isEmpty ? .infinity : nil)
            .onChange(of: waits, initial: true) { waiting = waits ? .now : nil }
            .onChange(of: times.lastIndex { $0.map { $0 <= at + 0.05 } ?? false }, initial: true) { _, i in current = i }
        }
    }
}

/// A sound being played, and what the lock screen says and does of it
@MainActor final class Sound {
    static let step = 15.0
    let player: AVPlayer
    private(set) var trying = false // just asked for again: what is said of it stays till the next look
    private let session: MPNowPlayingSession
    private let item: () -> AVPlayerItem
    private var lost = Lost()

    init(_ url: URL, title: String) {
        item = {
            // Exact times: guessed from the bit rate, a tapped sentence played another place (.aac, some .mp3)
            let item = AVPlayerItem(asset: AVURLAsset(url: url, options: [AVURLAssetPreferPreciseDurationAndTimingKey: true]))
            item.audioTimePitchAlgorithm = .timeDomain // a voice, also when faster
            item.nowPlayingInfo = [MPMediaItemPropertyTitle: title]
            return item
        }
        player = AVPlayer(playerItem: item())
        session = MPNowPlayingSession(players: [player])
        session.automaticallyPublishesNowPlayingInfo = true
        let c = session.remoteCommandCenter
        on(c.playCommand) { $0.play() }
        on(c.pauseCommand) { $0.player.pause() }
        on(c.togglePlayPauseCommand) { $0.toggle() }
        c.skipForwardCommand.preferredIntervals = [NSNumber(value: Sound.step)]
        c.skipBackwardCommand.preferredIntervals = [NSNumber(value: Sound.step)]
        on(c.skipForwardCommand) { $0.skip(Sound.step) }
        on(c.skipBackwardCommand) { $0.skip(-Sound.step) }
        c.changePlaybackPositionCommand.addTarget { [weak self] e in
            guard let to = (e as? MPChangePlaybackPositionCommandEvent)?.positionTime else { return .commandFailed }
            Task { @MainActor in self?.seek(to) }
            return .success
        }
    }

    private func on(_ c: MPRemoteCommand, _ f: @escaping @MainActor @Sendable (Sound) -> Void) {
        c.addTarget { [weak self] _ in
            Task { @MainActor in if let self { f(self) } }
            return .success
        }
    }

    func again() { trying = player.retry(&lost, item) }

    func toggle() { player.timeControlStatus == .paused ? play() : player.pause() }

    /// From its start again, once it has ended
    func play() {
        session.becomeActiveIfPossible { _ in }
        if let d = player.currentItem?.duration.seconds, d.isFinite, player.currentTime().seconds >= d - 0.1 { player.seek(to: .zero) }
        player.play()
    }

    func rate(_ r: Float) {
        player.defaultRate = r
        if player.timeControlStatus != .paused { player.rate = r }
    }

    func skip(_ by: Double) { seek(player.currentTime().seconds + by) }

    func seek(_ to: Double, done: @escaping @MainActor @Sendable () -> Void = {}) {
        let end = player.currentItem?.duration.seconds ?? 0
        player.seek(to: CMTime(seconds: max(0, end.isFinite ? min(to, end) : to), preferredTimescale: 600), toleranceBefore: .zero, toleranceAfter: .zero) { _ in
            Task { @MainActor in done() }
        }
    }
}

/// A photo the size of the screen: pinch or double-tap to zoom (UIScrollView's own zoom, as in Photos)
struct ZoomImage: UIViewRepresentable {
    let image: UIImage

    func makeUIView(context: Context) -> Zoom { Zoom(image) }
    func updateUIView(_ v: Zoom, context: Context) {}

    final class Zoom: UIScrollView, UIScrollViewDelegate {
        private let view: UIImageView
        private var fitted = CGSize.zero // the size the photo was last fitted to

        init(_ image: UIImage) {
            view = UIImageView(image: image)
            super.init(frame: .zero)
            delegate = self
            maximumZoomScale = 5
            showsHorizontalScrollIndicator = false
            showsVerticalScrollIndicator = false
            contentInsetAdjustmentBehavior = .never
            addSubview(view)
            let tap = UITapGestureRecognizer(target: self, action: #selector(doubleTap))
            tap.numberOfTapsRequired = 2
            addGestureRecognizer(tap)
        }

        required init?(coder: NSCoder) { nil }

        // A new size (turned, or the Duo opened): the photo fits it again
        override func layoutSubviews() {
            super.layoutSubviews()
            guard bounds.size != fitted, bounds.width > 0, let size = view.image?.size, size.width > 0 else { return }
            fitted = bounds.size
            zoomScale = 1
            let s = min(bounds.width / size.width, bounds.height / size.height)
            view.frame = CGRect(x: 0, y: 0, width: size.width * s, height: size.height * s)
            contentSize = view.frame.size
            center()
        }

        func viewForZooming(in _: UIScrollView) -> UIView? { view }
        func scrollViewDidZoom(_: UIScrollView) { center() }

        /// Smaller than the screen: in its middle
        private func center() {
            let x = max(0, (bounds.width - contentSize.width) / 2), y = max(0, (bounds.height - contentSize.height) / 2)
            contentInset = UIEdgeInsets(top: y, left: x, bottom: y, right: x)
        }

        @objc private func doubleTap(_ g: UITapGestureRecognizer) {
            if zoomScale > 1 { return setZoomScale(1, animated: true) }
            let p = g.location(in: view), w = bounds.width / 2.5, h = bounds.height / 2.5
            zoom(to: CGRect(x: p.x - w / 2, y: p.y - h / 2, width: w, height: h), animated: true)
        }
    }
}
