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
        inset(v)
        v.load(URLRequest(url: url))
        context.coordinator.home = url
        return v
    }

    func updateUIView(_ v: WKWebView, context: Context) {
        inset(v)
        guard context.coordinator.home != url else { return }
        context.coordinator.home = url
        v.load(URLRequest(url: url))
    }

    /// The page runs under the side column and the bottom: WebKit is told what covers it there. Not the top: WebKit
    /// puts a page back at offset 0 while it loads, which a top inset leaves under the bars.
    private func inset(_ v: WKWebView) {
        let i = UIEdgeInsets(top: 0, left: 0, bottom: covered.bottom, right: covered.trailing)
        if v.obscuredContentInsets != i { v.obscuredContentInsets = i }
    }

    @MainActor final class Coordinator: NSObject, WKNavigationDelegate, WKUIDelegate {
        var home: URL?

        // The artifact's own pages stay here; any other site opens in Safari
        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
            guard let u = action.request.url else { return .cancel }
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
