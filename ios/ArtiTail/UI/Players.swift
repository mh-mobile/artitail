import AVKit
import SwiftUI
import WebKit

/// A page of the files host. Its CSP sandboxes it there, as in the browser; here it also keeps nothing (no
/// cookies or storage between artifacts), and a link to another site opens in Safari, not in this view.
struct WebView: UIViewRepresentable {
    let url: URL
    /// What covers the page where it runs under the bars (SwiftUI's safe area, which UIKit isn't given)
    var covered = EdgeInsets()

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> WKWebView {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.allowsInlineMediaPlayback = true
        let v = WKWebView(frame: .zero, configuration: config)
        v.navigationDelegate = context.coordinator
        v.uiDelegate = context.coordinator
        v.allowsBackForwardNavigationGestures = true
        v.isInspectable = false
        inset(v, context.coordinator)
        v.load(URLRequest(url: url))
        context.coordinator.home = url
        context.coordinator.watch(v)
        return v
    }

    func updateUIView(_ v: WKWebView, context: Context) {
        inset(v, context.coordinator)
        guard context.coordinator.home != url else { return }
        context.coordinator.home = url
        context.coordinator.pinned = true
        v.load(URLRequest(url: url))
    }

    /// The page starts under the bars and scrolls up beneath them: WebKit is told what covers it
    private func inset(_ v: WKWebView, _ c: Coordinator) {
        let i = UIEdgeInsets(top: covered.top, left: 0, bottom: covered.bottom, right: covered.trailing)
        guard v.obscuredContentInsets != i else { return }
        v.obscuredContentInsets = i
        if c.pinned { v.scrollView.contentOffset.y = -i.top } // the description grew (or shrank) over a page at its top
    }

    @MainActor final class Coordinator: NSObject, WKNavigationDelegate, WKUIDelegate {
        var home: URL?
        /// At the page's top (-the inset over it): WebKit drops that when the insets change (a fold), so it's put back
        var pinned = true
        private var watching: NSKeyValueObservation?

        func watch(_ v: WKWebView) {
            watching = v.scrollView.observe(\.contentOffset) { [weak self, weak v] sv, _ in
                MainActor.assumeIsolated {
                    guard let self, let v else { return }
                    let top = -v.obscuredContentInsets.top
                    if sv.isTracking || sv.isDragging || sv.isDecelerating || sv.isZooming { self.pinned = sv.contentOffset.y <= top + 1 } // the person scrolled
                    else if self.pinned, sv.contentOffset.y > top + 1 { sv.contentOffset.y = top }
                }
            }
        }

        // The artifact's own pages stay here; any other site opens in Safari
        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
            guard let u = action.request.url else { return .cancel }
            if action.navigationType == .linkActivated { pinned = false } // a link (one in the page too) moves it where it says
            let ours = u.host() == home?.host() && u.port == home?.port || u.scheme == "about" || u.scheme == "blob" || u.scheme == "data"
            if ours || action.targetFrame?.isMainFrame == false { return .allow }
            if u.scheme == "http" || u.scheme == "https" || u.scheme == "mailto" { await UIApplication.shared.open(u) }
            return .cancel
        }

        // target=_blank and window.open: Safari
        func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration, for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
            if let u = action.request.url, u.scheme == "http" || u.scheme == "https" { UIApplication.shared.open(u) }
            return nil
        }
    }
}

/// The system's player: full screen, AirPlay, and picture in picture (the app goes on in the background)
struct VideoView: UIViewControllerRepresentable {
    let url: URL
    let playhead: Playhead

    func makeUIViewController(context: Context) -> AVPlayerViewController {
        let c = AVPlayerViewController()
        c.player = AVPlayer(url: url)
        playhead.player = c.player
        c.allowsPictureInPicturePlayback = true
        c.canStartPictureInPictureAutomaticallyFromInline = true
        return c
    }

    func updateUIViewController(_ c: AVPlayerViewController, context: Context) {
        if (c.player?.currentItem?.asset as? AVURLAsset)?.url != url { c.player = AVPlayer(url: url) }
        playhead.player = c.player
    }

    static func dismantleUIViewController(_ c: AVPlayerViewController, coordinator: ()) {
        c.player?.pause()
    }
}
