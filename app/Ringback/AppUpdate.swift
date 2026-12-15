import CallKit
import SwiftUI
import UIKit

// Updating the app from the hub ("Updating the app from the hub" in docs/design.md). A Mac
// uploads each build to the hub (app/publish.sh), and the hub says which it keeps with the
// waiting calls. One newer than this is offered by a card above Recents' calls and Sessions'
// cards, below any problem, and by a row in Settings that stays. Update asks the hub for a link
// that has iOS install it: iOS asks to confirm, then installs it in place of this one, keeping
// its settings and pairing. iOS doesn't install while the app is open (seen on iOS 27, and
// reported on iOS 26: "Waiting…" until it's force-quit), so the app closes itself once the hub
// says iOS has the build, and the hub sends a notification to open it again. Researched before building (Apple's guidelines on alerts, Google
// Play's flexible updates, Signal's update banner, Sparkle): not an alert, nothing while a call
// is on, hidden for a day with Not Now.

/// The build of the app the hub keeps, as it says with the waiting calls.
struct AppOnHub: Equatable {
    let version: String
    let build: Int
    /// What changed for the app since the build before it, a line for each commit.
    let note: String?
}

enum AppUpdate {
    /// This app's build number, which each build the hub keeps has higher than the one before.
    static var installedBuild: Int {
        Int(Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? "") ?? 0
    }

    static var installedVersion: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "?"
    }

    /// The build the hub has, if it's newer than this one.
    @MainActor
    static func offered(_ state: AppState) -> AppOnHub? {
        guard let app = state.status?.app, app.build > installedBuild else { return nil }
        return app
    }

    /// How far an update is. iOS tells the app nothing after Install, and doesn't install while
    /// it's open, so the hub says when iOS fetched the build: that's after you tapped Install.
    enum Step: Equatable {
        case none
        /// Getting the link from the hub.
        case linking
        /// iOS is asking you to confirm.
        case asking
        /// You tapped Install: iOS is downloading the build.
        case downloading
        /// iOS has the build, and waits for the app to close.
        case closing
        /// A hub from before it said: close the app yourself.
        case byHand

        var isUnderWay: Bool { self != .none && self != .byHand }
    }

    /// Asks the hub for the install link and opens it: iOS asks to confirm. Then follows the
    /// install, and closes the app once iOS has the build.
    @MainActor
    static func start(_ app: AppOnHub, state: AppState) async {
        guard let token = state.token, !state.update.isUnderWay else { return }
        state.updateProblem = nil
        state.update = .linking
        do {
            let (link, install) = try await Switchboard.installLink(token: token)
            guard await UIApplication.shared.open(link) else {
                state.update = .none
                state.updateProblem = String(localized: "iOS didn't open the install link.")
                return
            }
            guard let install else {
                state.update = .byHand
                return
            }
            state.update = .asking
            following?.cancel()
            following = Task { await follow(install, token: token, state: state) }
        } catch {
            state.update = .none
            state.updateProblem = error.localizedDescription
        }
    }

    @MainActor private static var following: Task<Void, Never>?

    /// How long the app is in front, iOS's question gone, before Update is offered again: you
    /// tapped Cancel. Were you to tap Install later after all, it's still followed.
    private static let cancelledAfter: TimeInterval = 5
    private static let downloadsWithin: TimeInterval = 180

    @MainActor
    private static func follow(_ install: String, token: String, state: AppState) async {
        let started = Date.now
        var inFront: Date?
        var downloading: Date?
        while !Task.isCancelled, Date.now.timeIntervalSince(started) < 10 * 60 {
            switch try? await Switchboard.progress(token: token, install: install) {
            case "downloaded":
                await close(install, token: token, state: state)
                return
            case "downloading":
                state.update = .downloading
                downloading = downloading ?? .now
                if let since = downloading, Date.now.timeIntervalSince(since) > downloadsWithin {
                    state.update = .none
                    state.updateProblem = String(localized: "iOS didn't finish downloading the update.")
                    return
                }
            default:
                // iOS's question takes the app out of front; back there with nothing fetched,
                // you cancelled.
                if UIApplication.shared.applicationState == .active {
                    inFront = inFront ?? .now
                    if let since = inFront, Date.now.timeIntervalSince(since) > cancelledAfter { state.update = .none }
                } else {
                    inFront = nil
                }
            }
            try? await Task.sleep(for: .seconds(state.update == .none ? 2 : 0.5))
        }
        if state.update.isUnderWay { state.update = .none }
    }

    /// Closes the app, which iOS waits for before it installs: not during a call, yours or
    /// another app's. The hub then sends a notification to open it again, as iOS doesn't.
    @MainActor
    private static func close(_ install: String, token: String, state: AppState) async {
        state.update = .closing
        let calls = CXCallObserver()
        while state.activeCall != nil || calls.calls.contains(where: { !$0.hasEnded }) {
            try? await Task.sleep(for: .seconds(1))
        }
        _ = try? await Switchboard.progress(token: token, install: install, closing: true)
        try? await Task.sleep(for: .seconds(1.5))  // to read the card
        // To the Home Screen first, as if you went there, so it doesn't look like a crash.
        UIApplication.shared.perform(#selector(NSXPCConnection.suspend))
        try? await Task.sleep(for: .milliseconds(600))
        exit(0)
    }

    /// What the card and Settings say while it's under way.
    static func words(_ step: Step, build: Int) -> String {
        switch step {
        case .none, .linking: String(localized: "Asking your hub…")
        case .asking: String(localized: "Tap Install when iOS asks.")
        case .downloading: String(localized: "Downloading build \(build). Ringback closes by itself to install it.")
        case .closing: String(localized: "Closing to install build \(build). A notification says when to open it again.")
        case .byHand: String(localized: "Tap Install when iOS asks. If Ringback stays open afterwards, swipe it away in the app switcher to finish installing.")
        }
    }

    static let hiddenBuildKey = "updateHiddenBuild"
    static let hiddenUntilKey = "updateHiddenUntil"
    /// How long Not Now hides the card, unless a newer build comes meanwhile.
    static let hiddenFor: TimeInterval = 24 * 3600
}

/// The hub refused the install link, or had none: its reason.
struct UpdateRefused: LocalizedError {
    let reason: String
    var errorDescription: String? { reason.prefix(1).uppercased() + reason.dropFirst() + "." }
}

/// The card above the calls and the sessions: a newer build is on the hub, with Update and Not
/// Now. Hidden during a call.
struct UpdateCard: View {
    let state: AppState
    @AppStorage(AppUpdate.hiddenBuildKey) private var hiddenBuild = 0
    @AppStorage(AppUpdate.hiddenUntilKey) private var hiddenUntil = 0.0
    @Environment(\.bannerOnCards) private var onCards

    var body: some View {
        if let app = AppUpdate.offered(state), state.activeCall == nil,
            !(hiddenBuild == app.build && Date.now.timeIntervalSince1970 < hiddenUntil)
        {
            card(app)
        }
    }

    private func card(_ app: AppOnHub) -> some View {
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: "arrow.down.app.fill").font(.title2).foregroundStyle(.tint).frame(width: 32)
            VStack(alignment: .leading, spacing: 6) {
                Text(state.update.isUnderWay ? "Updating Ringback" : "Update Available").font(.headline)
                Text(message(app)).font(.subheadline).foregroundStyle(.secondary)
                if let problem = state.updateProblem {
                    Text(problem).font(.footnote).foregroundStyle(.orange)
                }
                HStack(spacing: 10) {
                    if state.update.isUnderWay {
                        ProgressView()
                    } else {
                        Button(state.update == .byHand ? "Update Again" : "Update") {
                            Task { await AppUpdate.start(app, state: state) }
                        }
                        .buttonStyle(.borderedProminent)
                        Button("Not Now") {
                            hiddenBuild = app.build
                            hiddenUntil = Date.now.addingTimeInterval(AppUpdate.hiddenFor).timeIntervalSince1970
                        }
                        .buttonStyle(.bordered)
                    }
                }
                .controlSize(.small)
            }
            Spacer(minLength: 0)
        }
        .padding(14)
        .background(Color(onCards ? .secondarySystemGroupedBackground : .secondarySystemBackground), in: RoundedRectangle(cornerRadius: 16))
        .listRowSeparator(.hidden)
        .listRowInsets(EdgeInsets(top: 6, leading: 16, bottom: 6, trailing: 16))
        .accessibilityElement(children: .contain)
    }

    private func message(_ app: AppOnHub) -> String {
        if state.update != .none { return AppUpdate.words(state.update, build: app.build) }
        var text = String(localized: "Build \(app.build) is ready to install from your hub.")
        if let first = app.note?.split(separator: "\n").first {
            text += " " + String(localized: "New: \(String(first)).")
        }
        return text
    }
}

/// Settings' App section: this build, and Update while the hub has a newer one, whether or not
/// the card was hidden.
struct UpdateSection: View {
    let state: AppState

    var body: some View {
        let app = AppUpdate.offered(state)
        Section {
            LabeledContent("Version", value: "\(AppUpdate.installedVersion) (build \(AppUpdate.installedBuild))")
            if let app {
                if state.update.isUnderWay {
                    HStack(spacing: 10) {
                        ProgressView()
                        Text(AppUpdate.words(state.update, build: app.build)).foregroundStyle(.secondary)
                    }
                } else {
                    Button("Update to Build \(app.build)") { Task { await AppUpdate.start(app, state: state) } }
                        .disabled(state.activeCall != nil)
                }
                if let problem = state.updateProblem {
                    Text(problem).font(.footnote).foregroundStyle(.orange)
                }
            }
        } header: {
            Text("App")
        } footer: {
            if let app {
                Text(footer(app))
            } else if state.status?.app != nil {
                Text("Up to date with the build on your hub.")
            }
        }
    }

    private func footer(_ app: AppOnHub) -> String {
        var text = state.activeCall != nil ? String(localized: "Not during a call. ") : ""
        if let note = app.note, !note.isEmpty {
            text += String(localized: "New in build \(app.build):") + "\n" + note.split(separator: "\n").map { "• " + $0 }.joined(separator: "\n") + "\n\n"
        }
        return text + String(localized: "iOS asks you to confirm. Then Ringback closes, and iOS installs the new build in its place, keeping your settings.")
    }
}
