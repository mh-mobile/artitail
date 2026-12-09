import Foundation
import UserNotifications

/// A notification from the Mac names only an artifact and a version (Apple never sees a title): the title and
/// its thumbnail (a photo, a video's still, a page as drawn) are read here, over the tailnet, before it shows. Tailscale off or too
/// slow: it shows as sent ("新しい版").
final class NotificationService: UNNotificationServiceExtension {
    private let shown = Once()

    override func didReceive(_ request: UNNotificationRequest, withContentHandler contentHandler: @escaping (UNNotificationContent) -> Void) {
        guard let content = request.content.mutableCopy() as? UNMutableNotificationContent else { return contentHandler(request.content) }
        shown.set(content, contentHandler)
        guard let id = content.userInfo["id"] as? String, Row.isID(id), let server = SharedAddress.get() else { return shown.fire() }
        content.threadIdentifier = id // one artifact's versions, together
        let shown = shown
        let v = content.userInfo["v"] as? Int
        Task {
            let api = API(base: server)
            if let a = try? await api.artifact(id).artifact {
                shown.title(a.title)
                if let d = try? await api.send(api.request("GET", api.thumbURL(id, version: v ?? a.version))) {
                    shown.attach(d) // none: an artifact with no picture (404)
                }
            }
            shown.fire()
        }
    }

    override func serviceExtensionTimeWillExpire() {
        shown.fire()
    }
}

/// The content, handed over once: by the read, or by the system's time running out, whichever comes first
private final class Once: @unchecked Sendable {
    private let lock = NSLock()
    private var content: UNMutableNotificationContent?
    private var handler: ((UNNotificationContent) -> Void)?

    func set(_ c: UNMutableNotificationContent, _ h: @escaping (UNNotificationContent) -> Void) {
        lock.withLock { (content, handler) = (c, h) }
    }

    func title(_ t: String) {
        lock.withLock { content?.title = t }
    }

    /// A JPEG as the notification's picture: the system moves the file into its own store
    func attach(_ jpeg: Data) {
        let url = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString + ".jpg")
        guard (try? jpeg.write(to: url)) != nil, let a = try? UNNotificationAttachment(identifier: "thumb", url: url) else { return }
        lock.withLock { content?.attachments = [a] }
    }

    func fire() {
        let (c, h) = lock.withLock {
            defer { (content, handler) = (nil, nil) } // handed over: a read that comes later changes nothing
            return (content, handler)
        }
        if let c, let h { h(c) }
    }
}
