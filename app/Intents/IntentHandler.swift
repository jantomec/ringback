import Intents

/// Siri's "Call webshop on Ringback": finds the session you named among those you can call,
/// as the app's Sessions tab lists them, and hands the call to the app, which starts it
/// through CallKit as the Sessions tab's green phone does ("Calling a session by Siri" in
/// docs/design.md). The extension, rather than the app, as Apple's calling sample does: the
/// app would otherwise have to support several windows to take the intent itself.
final class IntentHandler: INExtension, INStartCallIntentHandling {
    /// The sessions, fetched once for a request's resolve, confirm and handle, which follow
    /// each other within seconds; nil if the hub couldn't be reached. The extension may stay
    /// running between requests, so they're fetched again after 20 s.
    private var sessions: [Session]?
    private var fetchedAt = Date.distantPast

    override func handler(for intent: INIntent) -> Any? { self }

    func resolveContacts(for intent: INStartCallIntent) async -> [INStartCallContactResolutionResult] {
        guard let people = intent.contacts, !people.isEmpty else { return [.needsValue()] }
        guard people.count == 1, let person = people.first else {
            return [.unsupported(forReason: .multipleContactsUnsupported)]
        }
        guard let sessions = await listed() else {
            // The hub can't be reached: say so when handling, rather than that nobody's called that.
            return [.success(with: person)]
        }
        if let id = person.customIdentifier, let session = sessions.first(where: { $0.id == id }) {
            return [.success(with: session.person)]
        }
        let found = SpokenName.matches(Self.spoken(person), in: sessions.map(\.name)).map { sessions[$0] }
        switch found.count {
        case 0: return [.unsupported(forReason: .noContactFound)]
        case 1: return [.success(with: found[0].person)]
        case 2...5: return [.disambiguation(with: found.map(\.person))]
        default: return [.needsValue()]
        }
    }

    func resolveCallCapability(for intent: INStartCallIntent) async -> INStartCallCallCapabilityResolutionResult {
        intent.callCapability == .videoCall ? .unsupported(forReason: .videoCallUnsupported) : .success(with: .audioCall)
    }

    func resolveDestinationType(for intent: INStartCallIntent) async -> INCallDestinationTypeResolutionResult {
        .success(with: .normal)
    }

    /// Hands the call to the app with the session it's for. Apple: "Don't try to initiate the
    /// call directly from this method", and an extension can't use CallKit's call controller.
    func handle(intent: INStartCallIntent) async -> INStartCallIntentResponse {
        guard let id = intent.contacts?.first?.customIdentifier,
            let session = await listed()?.first(where: { $0.id == id })
        else { return INStartCallIntentResponse(code: .failureCallingServiceNotAvailable, userActivity: nil) }
        let activity = NSUserActivity(activityType: NSStringFromClass(INStartCallIntent.self))
        activity.userInfo = ["session": session.id, "project": session.name, "voice": session.voice.absoluteString]
        return INStartCallIntentResponse(code: .continueInApp, userActivity: activity)
    }

    private func listed() async -> [Session]? {
        if Date.now.timeIntervalSince(fetchedAt) > 20 {
            sessions = try? await Session.fetch()
            fetchedAt = .now
        }
        return sessions
    }

    /// The name as Siri heard it.
    private static func spoken(_ person: INPerson) -> String {
        if let name = person.nameComponents.map({ PersonNameComponentsFormatter().string(from: $0) }), !name.isEmpty {
            return name
        }
        return person.displayName.isEmpty ? person.personHandle?.value ?? "" : person.displayName
    }
}

/// A session you can call, as the hub lists them for the app's Sessions tab (`/contacts`).
struct Session {
    let id: String
    /// What its calls ring as: "project · title".
    let name: String
    /// Where the call's audio goes: the hub.
    let voice: URL

    var person: INPerson {
        INPerson(
            personHandle: INPersonHandle(value: id, type: .unknown), nameComponents: nil, displayName: name,
            image: nil, contactIdentifier: nil, customIdentifier: id)
    }

    /// From the hub, with the address, token and key the app shares (Shared). Throws if it
    /// can't be reached or the phone isn't set up.
    static func fetch() async throws -> [Session] {
        guard let base = Shared.switchboard, let token = Shared.token else { throw URLError(.userAuthenticationRequired) }
        var request = URLRequest(url: base.appending(path: "contacts"), timeoutInterval: 5)
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try JSONSerialization.data(withJSONObject: ["token": token, "key": Shared.key ?? ""])
        let (data, response) = try await URLSession.shared.data(for: request)
        guard (response as? HTTPURLResponse)?.statusCode == 200,
            let listed = (try JSONSerialization.jsonObject(with: data) as? [String: Any])?["contacts"] as? [[String: Any]]
        else { throw URLError(.badServerResponse) }
        return listed.compactMap { contact in
            guard let id = contact["session_id"] as? String, let name = contact["project"] as? String,
                let voice = (contact["voice"] as? String).flatMap(URL.init(string:))
            else { return nil }
            return Session(id: id, name: name, voice: voice)
        }
    }
}
