import Intents

/// Calling a session by Siri, the app's side ("Calling a session by Siri" in docs/design.md):
/// the extension (app/Intents) finds the session you named and hands the call here, and the
/// app starts it as the Sessions tab's green phone does.
enum SiriCalls {
    static let activityType = NSStringFromClass(INStartCallIntent.self)

    /// Asks once whether Siri may use Ringback, which Siri needs before it hands the app a call.
    static func askOnce() {
        guard INPreferences.siriAuthorizationStatus() == .notDetermined else { return }
        INPreferences.requestSiriAuthorization { _ in }
    }

    /// Tells Siri the names calls ring with, each session's project and title, so it hears
    /// "webshop" in "Call webshop on Ringback". Apple doesn't promise Siri uses them.
    static func teach(_ contacts: [Contact]) {
        guard INPreferences.siriAuthorizationStatus() == .authorized else { return }
        var seen = Set<String>()
        var names: [INSpeakableString] = []
        for contact in contacts {
            for part in contact.project.components(separatedBy: "·") {
                let name = part.trimmingCharacters(in: .whitespaces)
                guard !name.isEmpty, seen.insert(name.lowercased()).inserted else { continue }
                names.append(INSpeakableString(vocabularyIdentifier: contact.session, spokenPhrase: name, pronunciationHint: nil))
            }
        }
        INVocabulary.shared().setVocabulary(NSOrderedSet(array: names), of: .contactName)
    }

    /// The session a call from Siri is for: in Sessions now, or as the extension found it.
    static func contact(_ activity: NSUserActivity, in contacts: [Contact]) -> Contact? {
        let info = activity.userInfo ?? [:]
        let intent = activity.interaction?.intent as? INStartCallIntent
        guard let id = info["session"] as? String ?? intent?.contacts?.first?.customIdentifier else { return nil }
        if let listed = contacts.first(where: { $0.session == id }) { return listed }
        guard let project = info["project"] as? String, let voice = (info["voice"] as? String).flatMap(URL.init(string:))
        else { return nil }
        return Contact(session: id, project: project, voice: voice, subject: nil, briefedAt: nil, since: nil)
    }

    /// Tells Siri you called a session, so it learns the names you use for them.
    static func donate(_ contact: Contact) {
        let person = INPerson(
            personHandle: INPersonHandle(value: contact.session, type: .unknown), nameComponents: nil,
            displayName: contact.project, image: nil, contactIdentifier: nil, customIdentifier: contact.session)
        let intent = INStartCallIntent(
            callRecordFilter: nil, callRecordToCallBack: nil, audioRoute: .unknown, destinationType: .normal,
            contacts: [person], callCapability: .audioCall)
        let interaction = INInteraction(intent: intent, response: nil)
        interaction.direction = .outgoing
        interaction.donate(completion: nil)
    }
}
