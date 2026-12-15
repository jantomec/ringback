import Foundation
import UIKit

/// Talks to the hub, over Nebula or another VPN: registers this phone's push tokens, reports
/// what happened to each call, answers connection checks, and fetches the calls that wait and
/// the sessions you can call.
enum Switchboard {
    /// Its address, as you typed it in the Settings app ("10.0.0.1"); before that, the app
    /// kept the whole URL here, which reads the same.
    static let urlKey = "switchboardURL"
    static let defaultPort = 8787

    static var url: URL? {
        UserDefaults.standard.string(forKey: urlKey).flatMap(normalize)
    }

    /// The address as you'd type it: no http://, and no port when it's the default.
    static var displayHost: String? {
        url.flatMap(displayHost(of:))
    }

    /// A hub's URL as you'd type it in the Settings app; a hub that isn't plain http keeps its
    /// whole URL.
    static func displayHost(of url: URL) -> String? {
        guard let host = url.host() else { return nil }
        guard url.scheme == "http" else { return url.absoluteString }
        guard let port = url.port, port != defaultPort else { return host }
        return "\(host):\(port)"
    }

    /// Turns what you type ("10.0.0.1", "10.0.0.1:9000" or a full URL) into the hub's
    /// URL, adding http:// and the default port. A hub that serves HTTPS keeps the port its
    /// URL has, 443 if none. Nil if there's no host.
    static func normalize(_ input: String) -> URL? {
        let text = input.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, var parts = URLComponents(string: text.contains("://") ? text : "http://\(text)"),
            let host = parts.host, !host.isEmpty
        else { return nil }
        if parts.scheme != "https" {
            parts.port = parts.port ?? defaultPort
        }
        parts.path = ""
        return parts.url
    }

    /// Waits between attempts to report an event. After the phone changes network, Nebula can
    /// take a while to reach the hub again (16 s in one test), so a report keeps trying for
    /// about a minute.
    private static let retryDelays: [Double] = [0, 2, 4, 8, 15, 30]

    /// The notification token is for connection checks (ConnectionCheck), once iOS has
    /// given it. `hours` are the work hours as WorkHours.fields gives them. `onDevice` is On-device
    /// voice: the hub then rings calls while no speech computer is linked, and the phone talks
    /// them through itself (PhoneSpeech).
    /// The hub takes it only from a paired phone, with its key: otherwise it throws NotPaired.
    static func register(token: String, notificationToken: String?, hours: [String: String], onDevice: Bool) async throws {
        var body = await registration(token: token, notificationToken: notificationToken, hours: hours, onDevice: onDevice)
        body["key"] = Shared.key
        try await post("register", body)
    }

    /// Pairs this phone with the hub: trades the one-time code from the portal's pairing link
    /// for the phone's key, which it returns, registering as `register` does. Throws
    /// PairingRefused for a code that's wrong, used or expired.
    static func pair(code: String, token: String, notificationToken: String?, hours: [String: String], onDevice: Bool) async throws -> String {
        var body = await registration(token: token, notificationToken: notificationToken, hours: hours, onDevice: onDevice)
        body["code"] = code
        let data = try await post("pair", body)
        guard let key = (try JSONSerialization.jsonObject(with: data) as? [String: Any])?["key"] as? String, !key.isEmpty
        else { throw URLError(.cannotParseResponse) }
        return key
    }

    private static func registration(token: String, notificationToken: String?, hours: [String: String], onDevice: Bool) async -> [String: Any] {
        var body: [String: Any] = hours.merging(["token": token, "environment": environment, "device": await UIDevice.current.name]) { $1 }
        body["notification_token"] = notificationToken
        body["on_device"] = onDevice
        return body.merging(appFields) { $1 }
    }

    /// Which build of the app this is, sent each time the phone checks in, so the portal's
    /// Setup can say when the hub has a newer one.
    private static var appFields: [String: Any] {
        ["app_build": AppUpdate.installedBuild, "app_version": AppUpdate.installedVersion]
    }

    /// Reaches the hub on a connection check. The VoIP token, if it has arrived yet, with the
    /// phone's key, tells it which phone checked in. The work hours come along, so a new time
    /// zone reaches it within the half hour between checks when you travel. NotPaired means
    /// the hub was reached, but hasn't paired with this phone.
    static func check(token: String?) async throws {
        var body: [String: Any] = WorkHours.fields
        body["token"] = token
        if token != nil { body.merge(["key": Shared.key ?? ""].merging(appFields) { $1 }) { $1 } }
        try await post("check", body, timeout: 5)
    }

    /// The calls that wait to ring, held while your phone holds calls, soonest first, with
    /// whether each has a question and why it waits; the hold switch; and what the hub says
    /// about what calls need (each nil if the answer leaves it out). The hub gives them only to a
    /// paired phone, by its VoIP token and key: a call's ID lets whoever has it take the call.
    static func waiting(token: String) async throws -> (calls: [WaitingCall], hold: HoldState?, status: HubStatus?) {
        let data = try await post("waiting", ["token": token, "key": Shared.key ?? ""].merging(appFields) { $1 }, timeout: 5)
        guard let answer = try JSONSerialization.jsonObject(with: data) as? [String: Any],
            let calls = answer["calls"] as? [[String: Any]]
        else { throw URLError(.cannotParseResponse) }
        let iso = ISO8601DateFormatter()
        let waiting = calls.compactMap { call -> WaitingCall? in
            guard let id = call["call_id"] as? String, let project = call["project"] as? String,
                let voice = (call["voice"] as? String).flatMap(URL.init(string:))
            else { return nil }
            return WaitingCall(
                id: id, project: project, subject: call["subject"] as? String, voice: voice,
                heldUntil: (call["held_until"] as? String).flatMap(iso.date(from:)),
                question: call["question"] as? Bool ?? false, session: call["session_id"] as? String,
                reason: call["reason"] as? String)
        }
        let hold = (answer["hold"] as? [String: Any]).flatMap { hold in
            (hold["hold"] as? Bool).map { HoldState(on: $0, until: (hold["until"] as? String).flatMap(iso.date(from:))) }
        }
        let status = (answer["status"] as? [String: Any]).map { status in
            let speech = status["speech"] as? [String: Any]
            let push = status["push"] as? [String: Any]
            let app = (answer["app"] as? [String: Any]).flatMap { app -> AppOnHub? in
                guard let build = app["build"] as? Int, let version = app["version"] as? String else { return nil }
                return AppOnHub(version: version, build: build, note: (app["note"] as? String).flatMap { $0.isEmpty ? nil : $0 })
            }
            return HubStatus(
                speechOK: speech?["ok"] as? Bool ?? true, waitingForSpeech: speech?["waiting"] as? Int ?? 0,
                pushProblem: push?["ok"] as? Bool == false ? push?["problem"] as? String ?? "apple" : nil, app: app)
        }
        return (waiting, hold, status)
    }

    /// A link that has iOS install the build of the app the hub keeps (AppUpdate.swift): good for
    /// 30 minutes, and the install's name for `progress`, from a hub that follows it. Throws
    /// UpdateRefused with the hub's reason if it can't give one.
    static func installLink(token: String) async throws -> (link: URL, install: String?) {
        let data = try await post("app/install", ["token": token, "key": Shared.key ?? ""], timeout: 10)
        guard let answer = try JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            throw URLError(.cannotParseResponse)
        }
        if let link = (answer["url"] as? String).flatMap(URL.init(string:)) { return (link, answer["install"] as? String) }
        throw UpdateRefused(reason: answer["error"] as? String ?? "your hub gave no install link")
    }

    /// How far iOS is with an install: "asked", "read" (what it's about, to ask you),
    /// "downloading" or "downloaded". `closing` tells the hub the app is about to close for it,
    /// so it sends a notification to open it again.
    static func progress(token: String, install: String, closing: Bool = false) async throws -> String? {
        var body: [String: Any] = ["token": token, "key": Shared.key ?? "", "install": install]
        if closing { body["closing"] = true }
        let data = try await post("app/progress", body, timeout: 5)
        return (try JSONSerialization.jsonObject(with: data) as? [String: Any])?["state"] as? String
    }

    /// The models for conversation and your choice, kept by the hub. With `set` it changes the
    /// choice, and with `refresh` the hub asks your Macs again, for what it answers next.
    static func models(token: String, set: String? = nil, refresh: Bool = false) async throws -> ModelChoices {
        var body: [String: Any] = ["token": token, "key": Shared.key ?? ""]
        if let set { body["model"] = set }
        if refresh { body["refresh"] = true }
        let data = try await post("model", body, timeout: 5)
        return try JSONDecoder().decode(ModelChoices.self, from: data)
    }

    /// The sessions you can call, with ringback on, on every Mac, by project, each with where
    /// its call's audio goes (the hub). As for the waiting calls, only a paired phone gets them:
    /// a session's ID lets whoever has it call the session.
    /// With them, the sessions running with ringback off on each Mac that's awake, from a hub
    /// that lists them.
    static func sessions(token: String) async throws -> ([Contact], [OffSession]) {
        let data = try await post("contacts", ["token": token, "key": Shared.key ?? ""], timeout: 5)
        guard let answer = try JSONSerialization.jsonObject(with: data) as? [String: Any],
            let listed = answer["contacts"] as? [[String: Any]]
        else { throw URLError(.cannotParseResponse) }
        let iso = ISO8601DateFormatter()
        let off = (answer["off"] as? [[String: Any]] ?? []).compactMap { session -> OffSession? in
            guard let id = session["session_id"] as? String, let project = session["project"] as? String,
                let mac = session["mac"] as? String
            else { return nil }
            return OffSession(session: id, project: project, mac: mac)
        }
        let contacts = listed.compactMap { contact -> Contact? in
            guard let session = contact["session_id"] as? String, let project = contact["project"] as? String,
                let voice = (contact["voice"] as? String).flatMap(URL.init(string:))
            else { return nil }
            let subject = (contact["subject"] as? String).flatMap { $0.isEmpty ? nil : $0 }
            return Contact(
                session: session, project: project, voice: voice, subject: subject,
                briefedAt: (contact["briefed_at"] as? String).flatMap(iso.date(from:)),
                since: (contact["since"] as? String).flatMap(iso.date(from:)), mac: contact["mac"] as? String)
        }
        return (contacts, off)
    }

    /// Switches ringback on or off in a session running on that Mac; throws StartRefused with
    /// the hub's or the Mac's reason.
    static func switchRingback(token: String, mac: String, session: String, on: Bool) async throws {
        _ = try await askMac(
            "ringback", ["token": token, "key": Shared.key ?? "", "mac": mac, "session_id": session, "on": on], mac: mac,
            timeout: 10)
    }

    /// Reports a call event, stamped with when it happened here, and retries until the
    /// hub confirms it. Asks iOS for background time so a report from a locked phone
    /// can finish.
    /// then runs once the hub has it, as to fetch the hold a decline put on.
    static func report(
        callID: String, event: String, extra: [String: String] = [:], at: Date = .now,
        then: (@MainActor () async -> Void)? = nil
    ) {
        var body = extra
        body["call_id"] = callID
        body["event"] = event
        body["at"] = at.ISO8601Format()
        Task { @MainActor in
            let task = UIApplication.shared.beginBackgroundTask(withName: "report \(event)")
            defer { UIApplication.shared.endBackgroundTask(task) }
            for delay in retryDelays {
                try? await Task.sleep(for: .seconds(delay))
                if (try? await post("events", body)) != nil {
                    await then?()
                    return
                }
            }
        }
    }

    /// Development builds get their pushes from the APNs sandbox.
    private static var environment: String {
        #if DEBUG
        "sandbox"
        #else
        "production"
        #endif
    }

    /// What you can start from the phone ("Starting a session from the phone" in
    /// docs/design.md): each linked Mac's projects, the folders where sessions have had
    /// ringback on, with their past sessions. A Mac that's asleep isn't linked, so isn't there.
    static func projects(token: String) async throws -> [StartableMac] {
        let data = try await post("projects", ["token": token, "key": Shared.key ?? ""], timeout: 12)
        guard let macs = (try JSONSerialization.jsonObject(with: data) as? [String: Any])?["macs"] as? [[String: Any]]
        else { throw URLError(.cannotParseResponse) }
        let iso = ISO8601DateFormatter()
        return macs.compactMap { mac in
            guard let name = mac["name"] as? String else { return nil }
            let projects = (mac["projects"] as? [[String: Any]] ?? []).compactMap { project -> StartableProject? in
                guard let id = project["id"] as? String, let folder = project["project"] as? String else { return nil }
                let sessions = (project["sessions"] as? [[String: Any]] ?? []).compactMap { session -> PastSession? in
                    guard let id = session["session_id"] as? String else { return nil }
                    return PastSession(
                        id: id, title: session["title"] as? String ?? "",
                        seen: (session["seen"] as? String).flatMap(iso.date(from:)), running: session["running"] as? Bool ?? false,
                        ringback: session["ringback"] as? Bool ?? false)
                }
                return StartableProject(id: id, mac: name, name: folder, sessions: sessions)
            }
            return StartableMac(name: name, projects: projects, answered: mac["error"] == nil)
        }
    }

    /// Has the Mac open a Ghostty window in the project's folder and start Claude Code there
    /// with ringback on: a new session, or the one named, resumed. Returns the session's ID;
    /// throws StartRefused with the hub's or the Mac's reason.
    static func start(token: String, mac: String, project: String, session: String?) async throws -> String {
        var body: [String: Any] = ["token": token, "key": Shared.key ?? "", "mac": mac, "project_id": project]
        if let session { body["session_id"] = session }
        guard let started = try await askMac("start", body, mac: mac, timeout: 16)["session_id"] as? String else {
            throw StartRefused(mac: mac, reason: "the hub didn't say which session")
        }
        return started
    }

    /// A request a Mac answers, through the hub: its answer, or StartRefused with the hub's or
    /// the Mac's reason.
    private static func askMac(_ path: String, _ body: [String: Any], mac: String, timeout: TimeInterval) async throws
        -> [String: Any]
    {
        guard let base = url else { throw URLError(.badURL) }
        var request = URLRequest(url: base.appending(path: path), timeoutInterval: timeout)
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try JSONSerialization.data(withJSONObject: body)
        let (data, response) = try await URLSession.shared.data(for: request)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        let answer = (try? JSONSerialization.jsonObject(with: data) as? [String: Any]) ?? [:]
        let error = answer["error"] as? String
        if status == 401, error == "not paired" { throw NotPaired() }
        guard status == 200 else { throw StartRefused(mac: mac, reason: error ?? "the hub answered \(status)") }
        return answer
    }

    @discardableResult
    private static func post(_ path: String, _ body: [String: Any], timeout: TimeInterval = 10) async throws -> Data {
        guard let base = url else { throw URLError(.badURL) }
        var request = URLRequest(url: base.appending(path: path), timeoutInterval: timeout)
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try JSONSerialization.data(withJSONObject: body)
        let (data, response) = try await URLSession.shared.data(for: request)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        let error = (try? JSONSerialization.jsonObject(with: data) as? [String: Any])?["error"] as? String
        if status == 401, error == "not paired" { throw NotPaired() }
        if status == 403, error == "pairing code not valid" { throw PairingRefused() }
        guard status == 200 else { throw URLError(.badServerResponse) }
        return data
    }
}

/// The hub was reached, but hasn't paired with this phone, or doesn't know its key: the
/// phone pairs from the hub's portal (the banner's Pair).
struct NotPaired: LocalizedError {
    var errorDescription: String? { "Your hub hasn't paired with this iPhone" }
}

/// A Mac couldn't start a session, in words for the app's alert.
struct StartRefused: LocalizedError {
    let mac: String
    let reason: String

    var errorDescription: String? {
        switch reason {
        case "the Mac isn't linked": "\(mac) is asleep or offline."
        case "unknown project", "unknown session": "That's no longer on \(mac)."
        case "the Mac didn't answer": "\(mac) didn't answer. It may be asleep."
        case "it isn't running": "It's no longer running on \(mac)."
        case "that session can't be switched from the phone until it reloads ringback":
            "That session runs an older ringback. Switch it in its terminal on \(mac)."
        default: reason.prefix(1).uppercased() + reason.dropFirst() + "."
        }
    }
}

/// The hub refused a pairing link's code: wrong, used already, or older than 10 minutes.
struct PairingRefused: LocalizedError {
    var errorDescription: String? { "That pairing link doesn't work any more: each works once, for 10 minutes" }
}

/// The hours Claude may call you, set in the Settings app. Outside them the hub doesn't
/// ring the phone: a call waits until they start. From later than To wraps past midnight, and
/// equal ones mean any time. Kept as "HH:MM", in 15-minute steps (the Settings app has lists,
/// not time pickers), so they stay the same hours when you travel; the hub reads them
/// in the phone's time zone.
enum WorkHours {
    static let onKey = "workHours"
    static let fromKey = "workHoursFrom"
    static let toKey = "workHoursTo"
    static let defaultFrom = "08:00"
    static let defaultTo = "20:00"

    /// What the hub gets with /register and /check: empty hours while they're off,
    /// which means any time.
    static var fields: [String: String] {
        let defaults = UserDefaults.standard
        let on = defaults.bool(forKey: onKey)
        return [
            "hours_from": on ? defaults.string(forKey: fromKey) ?? defaultFrom : "",
            "hours_to": on ? defaults.string(forKey: toKey) ?? defaultTo : "",
            "time_zone": TimeZone.current.identifier,
        ]
    }

    /// "HH:MM" on the nearest 15-minute step, at most 23:45; nil if it isn't a time.
    static func quarter(_ time: String) -> String? {
        let parts = time.split(separator: ":").compactMap { Int($0) }
        guard parts.count == 2, (0..<24).contains(parts[0]), (0..<60).contains(parts[1]) else { return nil }
        let minutes = min((parts[0] * 60 + parts[1] + 7) / 15 * 15, 23 * 60 + 45)
        return String(format: "%02d:%02d", minutes / 60, minutes % 60)
    }
}
