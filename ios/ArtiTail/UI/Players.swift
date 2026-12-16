import AVKit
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
        context.coordinator.loaded = loaded
        context.coordinator.inPlace = inPlace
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
        var inPlace = false
        var loaded: () -> Void = {}

        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) { loaded() }
        func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: any Error) { loaded() }
        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: any Error) { loaded() }

        // The artifact's own pages stay here; any other site opens in Safari, for a link tapped only: a page's script
        // (anyone on the tailnet can publish one) doesn't open Safari or another app (a universal link) unasked
        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
            guard let u = action.request.url else { return .cancel }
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
