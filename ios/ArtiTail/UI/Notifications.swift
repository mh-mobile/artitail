import SwiftUI
import UserNotifications

/// The app's side of push notifications: the token Apple gives this phone, and the artifact a tapped one opens
@MainActor @Observable final class AppDelegate: NSObject, UIApplicationDelegate, @preconcurrency UNUserNotificationCenterDelegate {
    private(set) var token: Data?
    private(set) var refused: String? // why Apple gave none (offline as the app opened, say); asked again as the app is shown
    /// A tapped notification's artifact, until the list picks it up
    var opened: String?

    func application(_: UIApplication, didFinishLaunchingWithOptions _: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        UNUserNotificationCenter.current().delegate = self
        return true
    }

    /// Woken for videos being saved for offline that ended while the app was closed: told to Downloads (made with
    /// its session), which calls this once it has kept them
    func application(_: UIApplication, handleEventsForBackgroundURLSession _: String, completionHandler: @escaping () -> Void) {
        Downloads.shared.whenDone = completionHandler
    }

    func application(_: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        (token, refused) = (deviceToken, nil)
    }

    func application(_: UIApplication, didFailToRegisterForRemoteNotificationsWithError error: any Error) { refused = error.localizedDescription }

    /// Asked once (the system keeps the answer); then this phone is registered with Apple, and its token comes above
    func ask() async {
        guard (try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound])) == true else { return }
        UIApplication.shared.registerForRemoteNotifications()
    }

    // The completion-handler forms, answered on the main thread: the async ones answer from another thread, and
    // UIKit stops the app when a tapped notification is answered so
    func userNotificationCenter(_: UNUserNotificationCenter, willPresent _: UNNotification,
                                withCompletionHandler done: @escaping (UNNotificationPresentationOptions) -> Void) {
        done([.banner, .list, .sound])
    }

    func userNotificationCenter(_: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
                                withCompletionHandler done: @escaping () -> Void) {
        opened = (response.notification.request.content.userInfo["id"] as? String).flatMap { Row.isID($0) ? $0 : nil }
        done()
    }
}
