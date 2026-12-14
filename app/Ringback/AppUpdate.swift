import SwiftUI
import UIKit

// Updating the app from the hub ("Updating the app from the hub" in docs/design.md). A Mac
// uploads each build to the hub (app/publish.sh), and the hub says which it keeps with the
// waiting calls. One newer than this is offered by a card above Recents' calls and Sessions'
// cards, below any problem, and by a row in Settings that stays. Update asks the hub for a link
// that has iOS install it: iOS asks to confirm, then installs it in place of this one, keeping
// its settings and pairing. Researched before building (Apple's guidelines on alerts, Google
// Play's flexible updates, Signal's update banner, Sparkle): not an alert, nothing while a call
// is on, hidden for a day with Not Now, and not promising the app closes, as iOS 26 was seen
// leaving it open.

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

    /// Asks the hub for the install link and opens it: iOS asks to confirm.
    @MainActor
    static func start(_ app: AppOnHub, state: AppState) async {
        guard let token = state.token else { return }
        state.updateProblem = nil
        state.updating = true
        defer { state.updating = false }
        do {
            let link = try await Switchboard.installLink(token: token)
            if await UIApplication.shared.open(link) {
                state.updateStarted = app.build
            } else {
                state.updateProblem = String(localized: "iOS didn't open the install link.")
            }
        } catch {
            state.updateProblem = error.localizedDescription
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
                Text("Update Available").font(.headline)
                Text(message(app)).font(.subheadline).foregroundStyle(.secondary)
                if let problem = state.updateProblem {
                    Text(problem).font(.footnote).foregroundStyle(.orange)
                }
                HStack(spacing: 10) {
                    if state.updating {
                        ProgressView()
                    } else {
                        Button(state.updateStarted == app.build ? "Update Again" : "Update") {
                            Task { await AppUpdate.start(app, state: state) }
                        }
                        .buttonStyle(.borderedProminent)
                    }
                    Button("Not Now") {
                        hiddenBuild = app.build
                        hiddenUntil = Date.now.addingTimeInterval(AppUpdate.hiddenFor).timeIntervalSince1970
                    }
                    .buttonStyle(.bordered)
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
        if state.updateStarted == app.build {
            return String(localized: "Tap Install when iOS asks. If Ringback stays open afterwards, swipe it away in the app switcher to finish installing.")
        }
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
                if state.updating {
                    HStack(spacing: 10) {
                        ProgressView()
                        Text("Asking your hub…").foregroundStyle(.secondary)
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
        return text + String(localized: "iOS asks you to confirm, then installs it in place of this one, keeping your settings.")
    }
}
