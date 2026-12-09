import CarPlay
import UIKit

/// Ringback on the car's screen ("In the car" in docs/design.md): Recents and Sessions as two
/// tabs of lists, as the Phone app's own, and a tap calls, through CallKit, so the car shows its
/// own call screen. Sessions starts with Siri's "Call…" (the assistant cell), which Ringback's
/// Siri extension answers. What sessions show you stays on the phone: the car shows names and
/// times only. The app may be started for the car alone, with no window on the phone.
final class CarPlaySceneDelegate: UIResponder, CPTemplateApplicationSceneDelegate {
    private var interface: CPInterfaceController?
    private var recents: CPListTemplate?
    private var sessions: CPListTemplate?
    /// Fetches the sessions and the waiting calls from the hub while the car shows Ringback, as
    /// the phone's Sessions tab does while it shows.
    private var refreshing: Task<Void, Never>?
    /// What the lists show, so they're redrawn only when it changes.
    private var shown = ""

    func templateApplicationScene(
        _ templateApplicationScene: CPTemplateApplicationScene, didConnect interfaceController: CPInterfaceController
    ) {
        interface = interfaceController
        let recents = CPListTemplate(title: "Recents", sections: [])
        recents.tabTitle = "Recents"
        recents.tabImage = UIImage(systemName: "clock.fill")
        recents.emptyViewTitleVariants = ["No Recent Calls"]
        let sessions = CPListTemplate(
            title: "Sessions", sections: [],
            assistantCellConfiguration: CPAssistantCellConfiguration(position: .top, visibility: .always, assistantAction: .startCall))
        sessions.tabTitle = "Sessions"
        sessions.tabImage = UIImage(systemName: "terminal.fill")
        sessions.emptyViewTitleVariants = ["No Sessions"]
        sessions.emptyViewSubtitleVariants = ["Sessions with ringback on show here."]
        self.recents = recents
        self.sessions = sessions
        interfaceController.setRootTemplate(CPTabBarTemplate(templates: [recents, sessions]), animated: false, completion: nil)
        update()
        refreshing = Task { @MainActor [weak self] in
            while !Task.isCancelled {
                if let state = AppDelegate.shared?.state {
                    await state.refreshContacts()
                    await state.refreshWaiting()
                }
                self?.update()
                try? await Task.sleep(for: .seconds(3))
            }
        }
    }

    func templateApplicationScene(
        _ templateApplicationScene: CPTemplateApplicationScene,
        didDisconnectInterfaceController interfaceController: CPInterfaceController
    ) {
        refreshing?.cancel()
        refreshing = nil
        interface = nil
        recents = nil
        sessions = nil
        shown = ""
    }

    /// Redraws the lists from what the app knows now, if it's changed.
    @MainActor private func update() {
        guard let app = AppDelegate.shared else { return }
        let state = app.state, calls = app.calls
        let onCall = calls.onCall
        let limit = max(CPListTemplate.maximumItemCount, 1)
        let history = Array(state.calls.prefix(limit))
        let key = [
            state.contacts.map { "\($0.session)\($0.project)\($0.subject ?? "")" }.joined(),
            state.waiting.map { "\($0.id)\($0.project)" }.joined(),
            history.map { "\($0.id)\($0.outcome.rawValue)" }.joined(),
            "\(onCall)",
        ].joined(separator: "|")
        guard key != shown else { return }
        shown = key

        let sessionItems = state.contacts.prefix(limit).map { contact -> CPListItem in
            let item = CPListItem(text: contact.project, detailText: contact.subject ?? "No briefing yet", image: Self.monogram(contact.project))
            item.isEnabled = !onCall
            item.handler = { _, done in
                calls.callContact(contact)
                done()
            }
            return item
        }
        sessions?.updateSections([CPListSection(items: Array(sessionItems))])

        var sections: [CPListSection] = []
        if !state.waiting.isEmpty {
            let items = state.waiting.prefix(limit).map { waiting -> CPListItem in
                let item = CPListItem(
                    text: waiting.callerName, detailText: waiting.question ? "Question waiting" : "Call waiting",
                    image: Self.monogram(waiting.callerName))
                item.isEnabled = !onCall
                item.handler = { _, done in
                    calls.callNow(waiting)
                    done()
                }
                return item
            }
            sections.append(CPListSection(items: Array(items), header: "Waiting", sectionIndexTitle: nil))
        }
        let items = history.map { call -> CPListItem in
            let item = CPListItem(text: call.callerName, detailText: Self.summary(call), image: Self.monogram(call.callerName))
            // A call rung by hand, with no address for its audio, can be called only through its session.
            item.isEnabled = !onCall && (call.voice != nil || state.contact(for: call) != nil)
            item.handler = { _, done in
                calls.call(call)
                done()
            }
            return item
        }
        sections.append(CPListSection(items: items, header: state.waiting.isEmpty ? nil : "Calls", sectionIndexTitle: nil))
        recents?.updateSections(sections)
    }

    /// "Missed · 14:32", "Called · Yesterday", as Recents says it.
    private static func summary(_ call: CallRecord) -> String {
        let what: String
        switch call.outcome {
        case .missed, .busy: what = "Missed"
        case .declined: what = "Declined"
        case .failed: what = "Didn't connect"
        case .ringing: what = "Ringing"
        case .onCall: what = "On a call"
        case .answered: what = call.isOutgoing ? "Called" : "Answered"
        }
        let calendar = Calendar.current
        let when: String
        if calendar.isDateInToday(call.ringAt) {
            when = call.ringAt.formatted(date: .omitted, time: .shortened)
        } else if calendar.isDateInYesterday(call.ringAt) {
            when = String(localized: "Yesterday")
        } else {
            when = call.ringAt.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated))
        }
        return "\(what) · \(when)"
    }

    /// The project's initials on a circle in its colour, as the app's Monogram draws it.
    private static func monogram(_ name: String) -> UIImage {
        let colors: [UIColor] = [.systemBlue, .systemIndigo, .systemPurple, .systemPink, .systemRed, .systemOrange,
                                 .systemGreen, .systemMint, .systemTeal, .systemCyan, .systemBrown]
        let hash = name.utf8.reduce(UInt32(2_166_136_261)) { ($0 ^ UInt32($1)) &* 16_777_619 }
        let color = colors[Int(hash % UInt32(colors.count))]
        let words = name.split { !$0.isLetter && !$0.isNumber }
        let initials = String(words.prefix(2).compactMap(\.first)).uppercased()
        let size = CGSize(width: 44, height: 44)
        return UIGraphicsImageRenderer(size: size).image { _ in
            color.setFill()
            UIBezierPath(ovalIn: CGRect(origin: .zero, size: size)).fill()
            let text = NSAttributedString(string: initials, attributes: [
                .font: UIFont.systemFont(ofSize: 17, weight: .semibold), .foregroundColor: UIColor.white,
            ])
            let bounds = text.size()
            text.draw(at: CGPoint(x: (size.width - bounds.width) / 2, y: (size.height - bounds.height) / 2))
        }
    }
}
