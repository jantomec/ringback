import SwiftUI
import UIKit
import UserNotifications

@main
struct RingbackApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var delegate

    var body: some Scene {
        WindowGroup {
            RootView(state: delegate.state, push: delegate.push, calls: delegate.calls)
                .onContinueUserActivity(SiriCalls.activityType) { delegate.callFromSiri($0) }
                .task {
                    #if DEBUG
                    if Seed.isOn { return }  // screenshots: no system prompts over the app
                    #endif
                    SiriCalls.askOnce()
                }
        }
    }
}

final class AppDelegate: NSObject, UIApplicationDelegate, UNUserNotificationCenterDelegate {
    /// The one there is, for the car's screen (CarPlay.swift), which UIKit starts apart from
    /// SwiftUI's window, sometimes alone.
    static weak var shared: AppDelegate?
    let state = AppState()
    lazy var calls = CallService(state: state)
    lazy var push = PushService(calls: calls, state: state)

    func application(
        _ application: UIApplication,
        didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil
    ) -> Bool {
        Self.shared = self
        // The settings' defaults, before anything reads them (AppSettings).
        AppSettings.register()
        #if DEBUG
        if Seed.isOn { Seed.fill(state) }
        #endif
        // A VoIP push relaunches the app in the background, so PushKit must be set up at launch.
        _ = push
        UNUserNotificationCenter.current().delegate = self
        application.registerForRemoteNotifications()
        return true
    }

    /// What a session shows you shows while the app is open too, and joins its list; other
    /// notifications don't, since the app says the same.
    func userNotificationCenter(
        _ center: UNUserNotificationCenter, willPresent notification: UNNotification
    ) async -> UNNotificationPresentationOptions {
        guard notification.request.content.userInfo["shown"] != nil else { return [] }
        await state.refreshShown()
        return [.banner, .list, .sound]
    }

    /// Tapping what a session showed you opens it; text that's only a link opens the link, in
    /// Safari or the app that claims it.
    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse) async {
        let info = response.notification.request.content.userInfo
        guard let id = info["shown"] as? String else { return }
        if info["kind"] as? String == "text", let url = (info["url"] as? String).flatMap(ShownItem.webURL) {
            await MainActor.run { state.markSeen(id: id) }
            if await UIApplication.shared.open(url) { return }
        }
        await state.openShown(id: id)
    }

    func application(_ application: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        state.notificationToken = deviceToken.map { String(format: "%02x", $0) }.joined()
        Task { await push.connect() }
    }

    /// The hub's background push for a connection check, which also fetches the calls
    /// that wait. Work hours changed in the Settings app go with it, at the latest every 30 min.
    func application(
        _ application: UIApplication, didReceiveRemoteNotification userInfo: [AnyHashable: Any],
        fetchCompletionHandler completion: @escaping (UIBackgroundFetchResult) -> Void
    ) {
        guard userInfo["check"] != nil else { return completion(.noData) }
        let token = state.token
        Task { @MainActor [state] in
            let reached = await ConnectionCheck.run(token: token)
            if reached { await state.refreshWaiting() }
            completion(reached ? .newData : .failed)
        }
    }

    /// A call Siri hands over ("Call webshop on Ringback"), in case it comes here rather than
    /// to the window (onContinueUserActivity).
    func application(
        _ application: UIApplication, continue userActivity: NSUserActivity,
        restorationHandler: @escaping ([any UIUserActivityRestoring]?) -> Void
    ) -> Bool {
        guard userActivity.activityType == SiriCalls.activityType else { return false }
        callFromSiri(userActivity)
        return true
    }

    /// Calls the session Siri found, as the Sessions tab's green phone does. One already
    /// starting, or a call you're on, keeps it from starting twice.
    func callFromSiri(_ activity: NSUserActivity) {
        Task { @MainActor [state, calls] in
            if SiriCalls.contact(activity, in: state.contacts) == nil { await state.refreshContacts() }
            guard let contact = SiriCalls.contact(activity, in: state.contacts) else {
                state.callBackProblem = String(localized: "Can't call: Siri named a session that isn't in Sessions.")
                return
            }
            calls.callContact(contact)
        }
    }

    func applicationWillTerminate(_ application: UIApplication) {
        calls.appWillTerminate()
    }
}
