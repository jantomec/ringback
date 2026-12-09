import SwiftUI

// Switching ringback on and off from the phone ("Starting a session from the phone" in
// docs/design.md). Sessions lists the sessions running with ringback off below the cards you
// can call, each with Turn On; a card's menu and its details turn it off. The new state shows
// once the Mac has it: meanwhile the card or row says what it's doing, and a failure stays on
// it until you try again or dismiss it.

/// A session running with ringback off, on a Mac that's awake.
struct OffSession: Identifiable, Equatable {
    let session: String
    /// What its calls would ring as: "project · title".
    let project: String
    let mac: String
    var id: String { session }
}

/// Ringback switched from the phone, until Sessions shows it so.
struct Switching: Equatable {
    let on: Bool
    let mac: String
    let at: Date
    /// Why it didn't happen, shown on the card or row.
    var problem: String?

    /// How long the Mac has before it counts as not done: off takes a second, on up to 5 s,
    /// as the session checks in.
    static let patience: TimeInterval = 12
}

/// A session with ringback off, in Sessions: Turn On where a card has its green phone.
struct OffSessionRow: View {
    let session: OffSession
    let switching: Switching?
    let severalMacs: Bool
    let turnOn: () -> Void
    let dismiss: () -> Void

    private var pending: Bool { switching?.on == true && switching?.problem == nil }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 12) {
                Monogram(name: session.project, size: 40)
                    .opacity(0.6)
                VStack(alignment: .leading, spacing: 2) {
                    Text(session.project).font(.body.weight(.semibold)).lineLimit(2)
                    Text(pending ? "Turning on ringback on \(session.mac)…" : status)
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                Button(action: turnOn) {
                    if pending {
                        ProgressView().frame(minWidth: 60)
                    } else {
                        Text("Turn On")
                    }
                }
                .buttonStyle(.bordered)
                .disabled(pending)
                .accessibilityLabel("Turn on ringback in \(session.project)")
            }
            if let problem = switching?.problem {
                SwitchProblem(text: problem, retry: turnOn, dismiss: dismiss)
            }
        }
        .padding(14)
        .background(Color(.secondarySystemGroupedBackground), in: .rect(cornerRadius: 18))
        .accessibilityElement(children: .contain)
    }

    private var status: String {
        severalMacs ? String(localized: "Ringback off · \(session.mac)") : String(localized: "Ringback off")
    }
}

/// Why switching didn't happen, on the card or row it was for, with Try Again and a ✕.
struct SwitchProblem: View {
    let text: String
    let retry: () -> Void
    let dismiss: () -> Void

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.orange)
            Text(text).font(.footnote).frame(maxWidth: .infinity, alignment: .leading)
            Button("Try Again", action: retry).font(.footnote.weight(.semibold))
            Button("Dismiss", systemImage: "xmark", action: dismiss)
                .labelStyle(.iconOnly)
                .font(.footnote)
                .foregroundStyle(.secondary)
        }
        .padding(.top, 8)
        .overlay(alignment: .top) { Divider() }
        .accessibilityElement(children: .contain)
    }
}
