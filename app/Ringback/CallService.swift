import AVFoundation
import CallKit
import Foundation
import UIKit
import UserNotifications

/// Rings through CallKit for each call the hub rings, and reports back what happened.
/// Any call in the history can be called back, calls that wait for your work hours called now,
/// and sessions called from the Sessions tab, as outgoing calls.
final class CallService: NSObject, CXProviderDelegate {
    /// How long the phone rings before the call counts as missed.
    static let ringTimeout: TimeInterval = 30
    /// How long after you answer the app keeps trying to reach the hub before the
    /// call's audio fails. Nebula took more than 15 s once after the phone left Wi-Fi.
    static let reachTimeout: TimeInterval = 45
    /// While you're on a call, the app notes every few seconds that it still is, so a call
    /// cut short by the app being closed can be recorded with about the right duration.
    private static let heartbeat: TimeInterval = 2
    private static let liveCallKey = "liveCall"
    private static let liveCallAtKey = "liveCallAt"

    private let provider: CXProvider
    private let controller = CXCallController()
    private let observer = CXCallObserver()
    private let state: AppState
    /// CallKit's UUID for each live call → the call's ID.
    private var callIDs: [UUID: String] = [:]
    /// Where each call's audio comes from: the hub's address, as the call names it.
    private var voiceURLs: [UUID: URL] = [:]
    /// Each call's audio, one link at a time: a new offer goes only after the last one has
    /// failed and its link is closed. WebRTC to the hub, or, while the hub has no speech
    /// computer and On-device voice is on, the phone's own speech (PhoneSpeech).
    private var links: [UUID: any CallLink] = [:]
    /// CallKit has activated the audio session, which the phone's own speech waits for.
    private var audioSessionActive = false
    /// Reaching the hub from when the phone rings, then connecting the call's
    /// audio while it still rings. Its value is when the hub answered and after how
    /// many tries; nil if it never did.
    private var connecting: [UUID: Task<(at: Date, tries: Int)?, Never>] = [:]
    /// How each call's audio fared while the phone rang, for when you answer.
    private var ringingAudio: [UUID: RingingAudio] = [:]
    /// Each call back's record, or a waiting call's you called now, from tapping it until
    /// CallKit starts it.
    private var startingCallBacks: [UUID: CallRecord] = [:]
    /// The call each live call back calls back, by its ID.
    private var callingBack: [UUID: String] = [:]
    /// The live calls you called while they waited.
    private var callingNow: Set<UUID> = []
    /// The live calls you made from Sessions, or that became such a call (a call back the agent
    /// no longer remembered).
    private var callingContact: Set<UUID> = []
    /// Calls whose audio connected, so a call back that never did ends as not connected.
    private var connected: Set<UUID> = []
    /// For each call you're on, the end of the wait for its audio (giveUpAfter).
    private var giveUps: [UUID: Task<Void, Never>] = [:]
    /// The phone saying why a call can't go on, before it ends it.
    private var farewells: [UUID: AVSpeechSynthesizer] = [:]
    /// How long a call you're on may stay silent, its audio not yet connected, before it ends and
    /// the app says why: you'd hang up long before the network's own timeouts.
    static let giveUpAfter: TimeInterval = 20
    private var heartbeatTimer: Timer?

    private struct RingingAudio {
        /// The offer went while the phone rang, so the hub waits to hear you answered.
        var offered = false
        /// When the audio connected, if that was before you answered.
        var connectedAt: Date?
        /// Why connecting while ringing failed, if it did. Answering then makes a new offer.
        var failure: String?
        /// The same, as the app tells you.
        var problem: String?
    }

    init(state: AppState) {
        let config = CXProviderConfiguration()
        config.supportsVideo = false
        config.maximumCallGroups = 1
        config.maximumCallsPerCallGroup = 1
        config.supportedHandleTypes = [.generic]
        config.includesCallsInRecents = false
        provider = CXProvider(configuration: config)
        self.state = state
        super.init()
        provider.setDelegate(self, queue: nil)  // main queue
        recoverInterruptedCalls()
    }

    /// Reports the call a VoIP push announced; Apple requires a call for every push. During
    /// another call it rings as call waiting and you choose: answering, declining and not
    /// answering all work as usual.
    func reportIncoming(_ payload: [AnyHashable: Any], completion: @escaping () -> Void) {
        let callID = payload["call_id"] as? String ?? UUID().uuidString
        let project = payload["project"] as? String ?? "Claude Code"
        let subject = payload["subject"] as? String
        let onAnotherCall = observer.calls.contains { !$0.hasEnded }
        let uuid = UUID()
        let voiceURL = (payload["voice"] as? String).flatMap { URL(string: $0) }
        let record = CallRecord(
            id: callID, project: project, subject: subject, ringAt: .now, outcome: .ringing,
            onAnotherCall: onAnotherCall, voice: voiceURL, session: payload["session_id"] as? String)

        // The lock screen shows who's calling, so the voice doesn't have to say it.
        let update = CXCallUpdate()
        update.remoteHandle = CXHandle(type: .generic, value: project)
        update.localizedCallerName = record.callerName
        update.hasVideo = false
        update.supportsHolding = false
        update.supportsGrouping = false
        update.supportsUngrouping = false
        update.supportsDTMF = false

        callIDs[uuid] = callID
        if let voice = voiceURL {
            voiceURLs[uuid] = voice
            // Brings the Nebula tunnel to the hub up while the phone rings, then connects the
            // call's audio, so the voice can start as soon as you answer.
            let deadline = Date.now + Self.ringTimeout + Self.reachTimeout
            connecting[uuid] = Task { @MainActor [self] in
                let task = UIApplication.shared.beginBackgroundTask(withName: "connect while ringing")
                defer { UIApplication.shared.endBackgroundTask(task) }
                guard let reached = await AudioLink.reach(voice, until: deadline), callIDs[uuid] != nil
                else { return nil }
                reportReached(callID, reached)
                await connectWhileRinging(uuid, callID, voice)
                return reached
            }
        }
        state.add(record)
        provider.reportNewIncomingCall(with: uuid, update: update) { [self] error in
            defer { completion() }
            if let error {
                finish(uuid, .failed, event: "failed", extra: ["error": error.localizedDescription])
            } else {
                // Also brings up the Nebula tunnel to the hub while the phone rings.
                Switchboard.report(
                    callID: callID, event: "ringing", extra: onAnotherCall ? ["on_another_call": "yes"] : [:])
                DispatchQueue.main.asyncAfter(deadline: .now() + Self.ringTimeout) { [self] in
                    guard isRinging(uuid) else { return }
                    provider.reportCall(with: uuid, endedAt: nil, reason: .unanswered)
                    finish(uuid, .missed, event: "missed")
                }
            }
        }
    }

    /// You're on a call, so no other can start: their buttons are dimmed.
    var onCall: Bool { state.activeCall != nil }

    /// Calls a call in the history, as the Phone app does: answered or not, it calls its
    /// session back, through the hub, to the agent that has the call. A call without an address
    /// for its audio calls its session from the Sessions tab, if it's there.
    func call(_ call: CallRecord) {
        if call.voice != nil {
            callBack(call)
        } else if let contact = state.contact(for: call) {
            callContact(contact)
        }
    }

    /// Calls back a call in the history, straight away, as an outgoing call without ringing:
    /// its audio goes to the hub, for the agent that has it, with that call's ID, and the voice
    /// picks up. It's a new record of its own, which keeps the ID of the call it calls back. If
    /// the agent no longer remembers the call, it calls the session from the Sessions tab.
    func callBack(_ call: CallRecord) {
        guard let voice = call.voice, state.activeCall == nil, startingCallBacks.isEmpty else { return }
        let uuid = UUID()
        let record = CallRecord(
            id: UUID().uuidString.lowercased(), project: call.project, subject: call.subject, ringAt: .now,
            outcome: .onCall, voice: voice, callsBack: call.callsBack ?? call.id, session: call.session)
        startCall(uuid, record)
    }

    /// Calls a session from the Sessions tab, straight away, as an outgoing call without ringing: its
    /// audio goes to the hub, and that session's agent answers at once with a new call, under
    /// an ID made here, and the voice picks up with the session's latest briefing.
    func callContact(_ contact: Contact) {
        guard state.activeCall == nil, startingCallBacks.isEmpty else { return }
        let record = CallRecord(
            id: UUID().uuidString.lowercased(), project: contact.project, subject: contact.subject, ringAt: .now,
            outcome: .onCall, voice: contact.voice, contact: true, session: contact.session)
        startCall(UUID(), record)
        SiriCalls.donate(contact)
    }

    /// Calls a call that waits for your work hours now, straight away, as a call back does: its
    /// audio goes to the hub, for the agent that placed it, with its ID, and the voice picks
    /// up. It's recorded under that ID, as the call itself.
    func callNow(_ call: WaitingCall) {
        guard state.activeCall == nil, startingCallBacks.isEmpty else { return }
        let record = CallRecord(
            id: call.id, project: call.project, subject: call.subject, ringAt: .now, outcome: .onCall,
            voice: call.voice, calledNow: true, session: call.session)
        startCall(UUID(), record)
    }

    private func startCall(_ uuid: UUID, _ record: CallRecord) {
        startingCallBacks[uuid] = record
        let start = CXStartCallAction(call: uuid, handle: CXHandle(type: .generic, value: record.callerName))
        controller.request(CXTransaction(action: start)) { [self] error in
            guard let error else { return }
            DispatchQueue.main.async { [self] in
                startingCallBacks[uuid] = nil
                let what = record.callsBack != nil ? "Can't call back" : "Can't call"
                state.callBackProblem = "\(what): \(error.localizedDescription)"
            }
        }
    }

    // MARK: The in-call screen's buttons, through CallKit so iOS and AirPods stay in step

    func endActiveCall() {
        guard let uuid = state.activeCall?.uuid else { return }
        end(uuid)
    }

    private func end(_ uuid: UUID) {
        controller.request(CXTransaction(action: CXEndCallAction(call: uuid))) { [self] error in
            // If CallKit no longer knows the call, end our side anyway.
            if error != nil { DispatchQueue.main.async { [self] in finish(uuid, endedOutcome(uuid), event: "ended") } }
        }
    }

    /// How a call you were on ended: answered, or for a call you made whose audio never
    /// connected, failed.
    private func endedOutcome(_ uuid: UUID) -> CallRecord.Outcome {
        isOutgoing(uuid) && !connected.contains(uuid) ? .failed : .answered
    }

    /// A call back, a waiting call you called now, or a call from Sessions.
    private func isOutgoing(_ uuid: UUID) -> Bool {
        callingBack[uuid] != nil || callingNow.contains(uuid) || callingContact.contains(uuid)
    }

    func setMuted(_ muted: Bool) {
        guard let uuid = state.activeCall?.uuid else { return }
        controller.request(CXTransaction(action: CXSetMutedCallAction(call: uuid, muted: muted))) { _ in }
    }

    /// iOS is closing the app: note the exact time, for the record made at the next launch.
    func appWillTerminate() {
        if state.activeCall != nil { UserDefaults.standard.set(Date.now, forKey: Self.liveCallAtKey) }
    }

    // MARK: Ending calls

    /// Ends our record of a call and tells the hub, with what its audio did.
    private func finish(
        _ uuid: UUID, _ outcome: CallRecord.Outcome, event: String, extra: [String: String] = [:],
        then: (@MainActor () async -> Void)? = nil
    ) {
        let link = links.removeValue(forKey: uuid)
        connecting.removeValue(forKey: uuid)?.cancel()
        ringingAudio[uuid] = nil
        voiceURLs[uuid] = nil
        callingBack[uuid] = nil
        callingNow.remove(uuid)
        callingContact.remove(uuid)
        connected.remove(uuid)
        giveUps.removeValue(forKey: uuid)?.cancel()
        farewells[uuid]?.stopSpeaking(at: .immediate)
        farewells[uuid] = nil
        if state.activeCall?.uuid == uuid { endHeartbeat() }
        guard let callID = callIDs.removeValue(forKey: uuid) else {
            link?.stop()
            return
        }
        var extra = extra
        state.update(callID) { call in
            call.outcome = outcome
            call.endedAt = .now
            if let duration = call.duration { extra["duration_s"] = String(format: "%.1f", duration) }
        }
        guard let link else { return Switchboard.report(callID: callID, event: event, extra: extra, then: then) }
        link.stop { [extra] stats in
            Switchboard.report(callID: callID, event: event, extra: extra.merging(stats) { mine, _ in mine }, then: then)
        }
    }

    /// Calls left open because the app was closed (killed, crashed, or iOS ran out of
    /// memory) are recorded as ended at the last heartbeat, and the hub is told.
    private func recoverInterruptedCalls() {
        let defaults = UserDefaults.standard
        let liveID = defaults.string(forKey: Self.liveCallKey)
        let liveAt = defaults.object(forKey: Self.liveCallAtKey) as? Date
        for call in state.calls where call.outcome == .onCall || call.outcome == .ringing {
            let answered = call.answeredAt != nil
            let end = (call.id == liveID ? liveAt : nil) ?? call.answeredAt ?? call.ringAt
            var extra = ["note": "the app was closed during the call"]
            state.update(call.id) { call in
                call.outcome = answered ? .answered : .missed
                call.endedAt = end
                if let duration = call.duration { extra["duration_s"] = String(format: "%.1f", duration) }
            }
            Switchboard.report(callID: call.id, event: answered ? "ended" : "missed", extra: extra, at: end)
        }
        defaults.removeObject(forKey: Self.liveCallKey)
        defaults.removeObject(forKey: Self.liveCallAtKey)
    }

    private func startHeartbeat(_ callID: String) {
        let defaults = UserDefaults.standard
        defaults.set(callID, forKey: Self.liveCallKey)
        defaults.set(Date.now, forKey: Self.liveCallAtKey)
        heartbeatTimer = Timer.scheduledTimer(withTimeInterval: Self.heartbeat, repeats: true) { _ in
            defaults.set(Date.now, forKey: Self.liveCallAtKey)
        }
    }

    private func endHeartbeat() {
        heartbeatTimer?.invalidate()
        heartbeatTimer = nil
        state.activeCall = nil
        UserDefaults.standard.removeObject(forKey: Self.liveCallKey)
        UserDefaults.standard.removeObject(forKey: Self.liveCallAtKey)
    }

    // MARK: The call's audio

    /// Whether the call still rings: not yet answered, declined or missed.
    private func isRinging(_ uuid: UUID) -> Bool {
        guard let callID = callIDs[uuid] else { return false }
        return state.calls.first(where: { $0.id == callID })?.outcome == .ringing
    }

    /// Connects the call's audio if the phone still rings. If you answer before the offer
    /// goes, it goes as it would after answering. If connecting fails before you answer, the
    /// link is dropped and answering makes a new offer.
    @MainActor
    private func connectWhileRinging(_ uuid: UUID, _ callID: String, _ voiceURL: URL) async {
        guard isRinging(uuid) else { return }
        AudioLink.useManualAudio(keepingCallAudio: state.activeCall != nil)
        ringingAudio[uuid] = RingingAudio()
        do {
            let started = try await startLink(uuid, callID, voiceURL, CallOffer(callID: callID), ringing: true)
            if links[uuid] === started.link { ringingAudio[uuid]?.offered = started.ringing }
        } catch {
            guard let failed = error as? LinkFailed else { return }
            dropRingingLink(uuid, failed.link, failed.error.localizedDescription)
            ringingAudio[uuid]?.problem = Self.problem(failed.error)
        }
    }

    /// Starts the call's audio: a WebRTC offer to the hub, or, if the hub has no speech
    /// computer (503) and On-device voice is on, the phone's own speech instead, which says
    /// hello as the offer would. Returns the link, and whether the phone still rang as the offer
    /// or hello went. Throws `LinkFailed`.
    @MainActor
    private func startLink(
        _ uuid: UUID, _ callID: String, _ hub: URL, _ offer: CallOffer, ringing: Bool = false
    ) async throws -> (link: any CallLink, ringing: Bool) {
        let link = makeLink(uuid, callID)
        link.ringing = ringing
        do {
            let rang = try await link.start(
                voiceURL: hub, callID: offer.callID, back: offer.kind == "back", now: offer.kind == "now",
                contact: offer.session)
            return (link, rang)
        } catch is NoSpeech where OnDeviceVoice.isOn && links[uuid] === link {
            links[uuid] = nil
            link.stop()
        } catch {
            throw LinkFailed(link: link, error: error)
        }
        let speech = makeSpeech(uuid, callID)
        // You may have answered while the offer went.
        speech.ringing = isRinging(uuid)
        do {
            return (speech, try await speech.start(hub: hub, offer: offer))
        } catch {
            throw LinkFailed(link: speech, error: error)
        }
    }

    private func dropRingingLink(_ uuid: UUID, _ link: any CallLink, _ reason: String) {
        guard links[uuid] === link else { return }
        links[uuid] = nil
        link.stop()
        ringingAudio[uuid] = RingingAudio(failure: reason)
    }

    /// Once you've answered: tells the hub, if the offer went while the phone rang,
    /// so it starts talking. Otherwise connects the call's audio as a new offer. It first waits
    /// for reaching the hub and for an offer still on its way. (The phone's own speech
    /// tells the hub itself, over its link.)
    private func startAudio(_ uuid: UUID, _ callID: String, _ voiceURL: URL) {
        let answeredAt = Date.now
        Task { @MainActor [self] in
            let reached = await connecting[uuid]?.value
            guard callIDs[uuid] != nil else { return }
            if let link = links[uuid] {
                if ringingAudio[uuid]?.offered == true, link is AudioLink { await tellAnswered(uuid, callID, voiceURL) }
                return
            }
            // The offer goes once the hub has answered, so a retry can't start a
            // second conversation.
            guard let reached, reached.at.timeIntervalSince(answeredAt) < Self.reachTimeout else {
                audioFailed(uuid, callID, ReachError().localizedDescription, note: nil)
                return callFailed(uuid, ConnectionCheck.message)
            }
            do {
                _ = try await startLink(uuid, callID, voiceURL, CallOffer(callID: callID))
            } catch {
                guard let failed = error as? LinkFailed, links[uuid] === failed.link else { return }
                audioFailed(uuid, callID, failed.error.localizedDescription, note: offerNote(uuid))
                callFailed(uuid, Self.problem(failed.error))
            }
        }
    }

    /// A call back's audio: reaches the hub, then offers with the ID of the call it
    /// calls back. If the agent no longer knows that call (a day after it ended, or after a
    /// restart without its state), the call goes on as a call to its session from the Sessions
    /// tab, if the session is there now; otherwise it ends and the app says why.
    private func callBackAudio(_ uuid: UUID, _ callID: String, _ original: String, _ voiceURL: URL) {
        let deadline = Date.now + Self.reachTimeout
        connecting[uuid] = Task { @MainActor [self] in
            let task = UIApplication.shared.beginBackgroundTask(withName: "call back")
            defer { UIApplication.shared.endBackgroundTask(task) }
            let reached = await AudioLink.reach(voiceURL, until: deadline)
            guard callIDs[uuid] != nil else { return reached }
            guard let reached else {
                audioFailed(uuid, callID, ReachError().localizedDescription, note: offerNote(uuid))
                callFailed(uuid, ConnectionCheck.message)
                return nil
            }
            reportReached(callID, reached)
            do {
                _ = try await startLink(uuid, callID, voiceURL, CallOffer(callID: original, kind: "back"))
            } catch {
                guard let failed = error as? LinkFailed, links[uuid] === failed.link else { return reached }
                guard let refused = failed.error as? RefusedCall else {
                    audioFailed(uuid, callID, failed.error.localizedDescription, note: offerNote(uuid))
                    callFailed(uuid, Self.problem(failed.error))
                    return reached
                }
                await state.refreshContacts()
                guard callIDs[uuid] != nil, links[uuid] === failed.link else { return reached }
                let call = state.calls.first { $0.id == callID }
                if let call, let contact = state.contact(for: call) {
                    await callInstead(uuid, callID, contact)
                } else {
                    audioFailed(uuid, callID, refused.localizedDescription, note: offerNote(uuid))
                    state.callBackProblem = """
                        Claude can't take this call back: its Mac no longer remembers it, and \
                        \(call?.project ?? "its session") isn't in Sessions now.
                        """
                    end(uuid)
                }
            }
            return reached
        }
    }

    /// A call back the agent no longer remembers goes on as a call to its session from
    /// Sessions, under the call back's own ID.
    @MainActor
    private func callInstead(_ uuid: UUID, _ callID: String, _ contact: Contact) async {
        links.removeValue(forKey: uuid)?.stop()  // the refused offer's
        callingBack[uuid] = nil
        callingContact.insert(uuid)
        voiceURLs[uuid] = contact.voice
        state.update(callID) { call in
            call.callsBack = nil
            call.contact = true
            call.session = contact.session
            call.voice = contact.voice
        }
        Switchboard.report(
            callID: callID, event: "called contact",
            extra: ["note": "the computer no longer remembers the call, so it calls session \(contact.session.prefix(8))"])
        await offerContact(uuid, callID, contact)
    }

    /// A call from Sessions: reaches the hub, then offers with the call's ID,
    /// made here, and the session's. If the session isn't listening any more, or its agent
    /// refuses the call for another reason, the call ends, the app says why, and the sessions
    /// are fetched again.
    private func contactAudio(_ uuid: UUID, _ callID: String, _ contact: Contact) {
        let deadline = Date.now + Self.reachTimeout
        connecting[uuid] = Task { @MainActor [self] in
            let task = UIApplication.shared.beginBackgroundTask(withName: "call a contact")
            defer { UIApplication.shared.endBackgroundTask(task) }
            let reached = await AudioLink.reach(contact.voice, until: deadline)
            guard callIDs[uuid] != nil else { return reached }
            guard let reached else {
                audioFailed(uuid, callID, ReachError().localizedDescription, note: offerNote(uuid))
                state.callBackProblem = ConnectionCheck.message
                end(uuid)
                return nil
            }
            reportReached(callID, reached)
            await offerContact(uuid, callID, contact)
            return reached
        }
    }

    @MainActor
    private func offerContact(_ uuid: UUID, _ callID: String, _ contact: Contact) async {
        do {
            _ = try await startLink(
                uuid, callID, contact.voice, CallOffer(callID: callID, kind: "contact", session: contact.session))
        } catch {
            guard let failed = error as? LinkFailed, links[uuid] === failed.link else { return }
            guard let refused = failed.error as? RefusedCall else {
                audioFailed(uuid, callID, failed.error.localizedDescription, note: offerNote(uuid))
                return callFailed(uuid, Self.problem(failed.error))
            }
            audioFailed(uuid, callID, refused.localizedDescription, note: offerNote(uuid))
            state.callBackProblem = refused.reason == "not listening"
                ? "\(contact.project) isn't listening any more: ringback is off in that session, or it has ended."
                : "\(contact.project)'s computer didn't take the call."
            end(uuid)
            await state.refreshContacts()
        }
    }

    /// The audio of a waiting call you called now: reaches the hub, then offers with
    /// the call's ID, marked `now`. If the hub can't be reached, or the call no longer
    /// waits (it rang meanwhile and was forgotten, or it's gone), the call ends, the app
    /// says why, and the waiting calls are fetched again.
    private func callNowAudio(_ uuid: UUID, _ callID: String, _ voiceURL: URL) {
        let deadline = Date.now + Self.reachTimeout
        connecting[uuid] = Task { @MainActor [self] in
            let task = UIApplication.shared.beginBackgroundTask(withName: "call now")
            defer { UIApplication.shared.endBackgroundTask(task) }
            let reached = await AudioLink.reach(voiceURL, until: deadline)
            guard callIDs[uuid] != nil else { return reached }
            guard let reached else {
                audioFailed(uuid, callID, ReachError().localizedDescription, note: offerNote(uuid))
                callNowFailed(uuid, ConnectionCheck.message)
                return nil
            }
            reportReached(callID, reached)
            do {
                _ = try await startLink(uuid, callID, voiceURL, CallOffer(callID: callID, kind: "now"))
            } catch {
                guard let failed = error as? LinkFailed, links[uuid] === failed.link else { return reached }
                if failed.error is RefusedCall {
                    audioFailed(uuid, callID, RefusedCall().localizedDescription, note: offerNote(uuid))
                    callNowFailed(uuid, "This call isn't waiting any more.")
                } else {
                    audioFailed(uuid, callID, failed.error.localizedDescription, note: offerNote(uuid))
                    callNowFailed(uuid, Self.problem(failed.error))
                }
            }
            return reached
        }
    }

    private func callNowFailed(_ uuid: UUID, _ problem: String) {
        state.callBackProblem = problem
        end(uuid)
        Task { await state.refreshWaiting() }
    }

    /// A call you're on whose audio couldn't connect, or was lost: rather than staying on,
    /// silent, it ends, and the app says why, on its banner and, as the phone may be locked,
    /// in a notification.
    private func callFailed(_ uuid: UUID, _ problem: String) {
        guard farewells[uuid] == nil else { return }
        tellWhy(problem, title: "The call ended")
        let check = ConnectionCheck.overVPN ? "Check that your VPN is on." : "Check the phone's connection."
        sayThenEnd(uuid, problem == ConnectionCheck.message
            ? "Ringback can't reach your hub. \(check)" : "This call can't go on. The app says why.")
    }

    /// Says why on the app's banner and, as the phone may be locked, in a notification.
    private func tellWhy(_ problem: String, title: String) {
        state.callBackProblem = problem
        Task {
            let content = UNMutableNotificationContent()
            content.title = title
            content.body = problem
            content.sound = .default
            try? await UNUserNotificationCenter.current().add(
                UNNotificationRequest(identifier: "call-failed", content: content, trigger: nil))
        }
    }

    /// Says words on the call, through its own audio, then ends it: so a call that can't go on
    /// tells you why in your ear, not only on the screen.
    private func sayThenEnd(_ uuid: UUID, _ words: String) {
        guard audioSessionActive else { return end(uuid) }
        let synthesizer = AVSpeechSynthesizer()
        synthesizer.usesApplicationAudioSession = true
        let utterance = AVSpeechUtterance(string: words)
        utterance.voice = OnDeviceVoice.bestVoice()
        farewells[uuid] = synthesizer
        synthesizer.speak(utterance)
        // About as long as the words take to say, as the synthesizer's own end isn't awaited.
        let seconds = 1.5 + 0.4 * Double(words.split(separator: " ").count)
        DispatchQueue.main.asyncAfter(deadline: .now() + seconds) { [self] in
            guard farewells[uuid] === synthesizer else { return }
            end(uuid)
        }
    }

    /// A call you're on that stays silent, its audio not connected, ends after giveUpAfter, saying
    /// why: what failed, if anything has, else that the hub can't be reached.
    private func giveUpUnlessConnected(_ uuid: UUID, _ callID: String) {
        giveUps[uuid]?.cancel()
        giveUps[uuid] = Task { @MainActor [self] in
            try? await Task.sleep(for: .seconds(Self.giveUpAfter))
            guard !Task.isCancelled, callIDs[uuid] != nil, !connected.contains(uuid) else { return }
            audioFailed(uuid, callID, "no audio \(Int(Self.giveUpAfter)) s after the call began", note: offerNote(uuid))
            callFailed(uuid, ringingAudio[uuid]?.problem ?? ConnectionCheck.message)
        }
    }

    /// What to tell you when a call's audio failed: the hub out of reach, as the connection
    /// check says it, or the error itself.
    private static func problem(_ error: Error) -> String {
        let unreachable: [URLError.Code] = [
            .timedOut, .cannotConnectToHost, .cannotFindHost, .networkConnectionLost, .notConnectedToInternet,
        ]
        if error is ReachError || (error as? URLError).map({ unreachable.contains($0.code) }) == true {
            return ConnectionCheck.message
        }
        return "Its audio failed: \(error.localizedDescription)."
    }

    /// A new link for the call, which tells the in-call screen and the hub when its
    /// audio connects or fails. While the phone rings, a failure only drops it. When the voice
    /// hangs up, the call ends as the other side hanging up.
    private func makeLink(_ uuid: UUID, _ callID: String) -> AudioLink {
        let link = AudioLink()
        links[uuid] = link
        if state.activeCall?.uuid == uuid, state.activeCall?.muted == true { link.setMuted(true) }
        link.onConnected = { [self, weak link] at in
            guard let link, links[uuid] === link else { return }
            if isRinging(uuid) {
                ringingAudio[uuid]?.connectedAt = at
            } else {
                audioConnected(uuid, callID, at: at)
            }
        }
        link.onFailed = { [self, weak link] reason in
            guard let link, links[uuid] === link else { return }
            if isRinging(uuid) {
                dropRingingLink(uuid, link, reason)
            } else {
                audioFailed(uuid, callID, reason, note: offerNote(uuid))
                callFailed(uuid, "Its audio was lost: the connection to your hub failed.")
            }
        }
        link.onEnded = { [self, weak link] in
            guard let link, links[uuid] === link, !isRinging(uuid) else { return }
            provider.reportCall(with: uuid, endedAt: nil, reason: .remoteEnded)
            finish(uuid, endedOutcome(uuid), event: "ended", extra: ["note": "the voice hung up"])
        }
        return link
    }

    /// The phone's own speech for the call, which tells the in-call screen and the hub
    /// when it connects or fails, as a link does. While the phone rings, a failure only drops it,
    /// and answering makes a new offer. Once you've answered, its failing ends the call, as does
    /// the hub ending it (`end`): nothing more can be said on it.
    @MainActor
    private func makeSpeech(_ uuid: UUID, _ callID: String) -> PhoneSpeech {
        let speech = PhoneSpeech()
        links[uuid] = speech
        if state.activeCall?.uuid == uuid, state.activeCall?.muted == true { speech.setMuted(true) }
        speech.audioActive = audioSessionActive
        speech.onConnected = { [self, weak speech] at in
            guard let speech, links[uuid] === speech else { return }
            if isRinging(uuid) {
                ringingAudio[uuid]?.connectedAt = at
            } else {
                audioConnected(uuid, callID, at: at)
            }
        }
        speech.onFailed = { [self, weak speech] reason in
            guard let speech, links[uuid] === speech else { return }
            if isRinging(uuid) { return dropRingingLink(uuid, speech, reason) }
            audioFailed(uuid, callID, reason, note: offerNote(uuid))
            state.callBackProblem = "The call ended. \(reason)"
            provider.reportCall(with: uuid, endedAt: nil, reason: .failed)
            finish(uuid, endedOutcome(uuid), event: "ended", extra: ["error": reason])
        }
        speech.onEnded = { [self, weak speech] in
            guard let speech, links[uuid] === speech else { return }
            let rang = isRinging(uuid)
            provider.reportCall(with: uuid, endedAt: nil, reason: .remoteEnded)
            finish(uuid, rang ? .missed : endedOutcome(uuid), event: rang ? "missed" : "ended", extra: ["note": "the hub ended it"])
        }
        return speech
    }

    /// Tells the hub you answered, and reports it as an event if that didn't get through.
    @MainActor
    private func tellAnswered(_ uuid: UUID, _ callID: String, _ voiceURL: URL) async {
        let task = UIApplication.shared.beginBackgroundTask(withName: "tell the voice you answered")
        defer { UIApplication.shared.endBackgroundTask(task) }
        do {
            try await AudioLink.answered(voiceURL, callID: callID)
        } catch {
            guard callIDs[uuid] != nil else { return }
            Switchboard.report(
                callID: callID, event: "answer not delivered", extra: ["error": error.localizedDescription])
        }
    }

    /// Tells the hub when it was reached, after the ring and after you
    /// answered, if you had.
    private func reportReached(_ callID: String, _ reached: (at: Date, tries: Int)) {
        guard let call = state.calls.first(where: { $0.id == callID }) else { return }
        let answered = call.answeredAt.map {
            String(format: "%.1f s after answering", max(0, reached.at.timeIntervalSince($0)))
        }
        let calling = call.contact ? "calling from Sessions" : call.calledNow ? "calling it now" : "calling back"
        let note = call.isOutgoing
            ? String(format: "%.1f s after \(calling), \(reached.tries) tries", reached.at.timeIntervalSince(call.ringAt))
            : String(format: "%.1f s after ringing, ", reached.at.timeIntervalSince(call.ringAt))
                + (answered ?? "before answering") + ", \(reached.tries) tries"
        Switchboard.report(callID: callID, event: "voice reached", extra: ["note": note])
    }

    /// The call's audio connected. `since_answer_s` is how long after you answered it could
    /// flow: 0 if it was ready when you did. A call back connects as an outgoing call does.
    private func audioConnected(_ uuid: UUID, _ callID: String, at: Date) {
        connected.insert(uuid)
        giveUps.removeValue(forKey: uuid)?.cancel()
        if state.activeCall?.uuid == uuid { state.activeCall?.audio = .connected }
        if isOutgoing(uuid) { provider.reportOutgoingCall(with: uuid, connectedAt: at) }
        guard let call = state.calls.first(where: { $0.id == callID }), let answeredAt = call.answeredAt else { return }
        let start =
            call.callsBack != nil ? "calling back" : call.calledNow ? "calling it now"
            : call.contact ? "calling from Sessions" : "ringing"
        var note = offerNote(uuid) + String(format: ", connected %.1f s after \(start)", at.timeIntervalSince(call.ringAt))
        if let link = links[uuid] { note += ", addresses: \(link.addresses)" }
        if at < answeredAt { note += String(format: ", %.1f s before answering", answeredAt.timeIntervalSince(at)) }
        Switchboard.report(
            callID: callID, event: "audio connected",
            extra: ["since_answer_s": String(format: "%.2f", max(0, at.timeIntervalSince(answeredAt))), "note": note])
    }

    private func audioFailed(_ uuid: UUID, _ callID: String, _ reason: String, note: String?) {
        if state.activeCall?.uuid == uuid { state.activeCall?.audio = .failed(reason) }
        var extra = ["error": reason]
        extra["note"] = note
        Switchboard.report(callID: callID, event: "audio failed", extra: extra)
        // What the hub says now, so a banner can say why.
        Task { @MainActor in await state.refreshWaiting() }
    }

    /// When the call's offer went, for the hub's log.
    private func offerNote(_ uuid: UUID) -> String {
        if let original = callingBack[uuid] { return "a call back of \(original.prefix(8))" }
        if callingNow.contains(uuid) { return "called now, while it waited" }
        if callingContact.contains(uuid) { return "called from Sessions" }
        guard let ringing = ringingAudio[uuid] else { return "offered after answering" }
        if let failure = ringing.failure { return "offered after answering, as connecting while ringing failed (\(failure))" }
        return ringing.offered ? "offered while ringing" : "offered after answering"
    }

    // MARK: CXProviderDelegate

    func providerDidReset(_ provider: CXProvider) {
        startingCallBacks.removeAll()
        for uuid in callIDs.keys { finish(uuid, .failed, event: "failed", extra: ["error": "CallKit reset"]) }
    }

    func provider(_ provider: CXProvider, perform action: CXAnswerCallAction) {
        AudioLink.prepareAudioSession()
        let uuid = action.callUUID
        if let callID = callIDs[uuid] {
            state.update(callID) { call in
                call.outcome = .onCall
                call.answeredAt = .now
            }
            if let call = state.calls.first(where: { $0.id == callID }) {
                state.activeCall = ActiveCall(
                    uuid: uuid, id: callID, callerName: call.callerName, subject: call.subject,
                    answeredAt: call.answeredAt ?? .now, audio: voiceURLs[uuid] == nil ? .none : .connecting)
            }
            startHeartbeat(callID)
            giveUpUnlessConnected(uuid, callID)
            Switchboard.report(callID: callID, event: "answered")
            // A link made while ringing now sends your microphone and plays the voice.
            links[uuid]?.ringing = false
            if let at = ringingAudio[uuid]?.connectedAt { audioConnected(uuid, callID, at: at) }
            if let voiceURL = voiceURLs[uuid] { startAudio(uuid, callID, voiceURL) }
        }
        action.fulfill()
    }

    /// A call back you tapped in the call history, a waiting call, or a session in the Sessions tab:
    /// it's on at once, connecting, and the voice picks up once its audio connects. A call back
    /// or a call from Sessions is reported to the hub under its own ID; a waiting call
    /// under the call's, which takes it off the hub's waiting calls.
    func provider(_ provider: CXProvider, perform action: CXStartCallAction) {
        let uuid = action.callUUID
        guard var record = startingCallBacks.removeValue(forKey: uuid), let voiceURL = record.voice,
            record.callsBack != nil || record.calledNow || record.contact
        else { return action.fail() }
        AudioLink.prepareAudioSession()
        record.answeredAt = .now
        if state.calls.contains(where: { $0.id == record.id }) {
            state.update(record.id) { $0 = record }  // called again, after it didn't connect
        } else {
            state.add(record)
        }
        callIDs[uuid] = record.id
        voiceURLs[uuid] = voiceURL
        state.activeCall = ActiveCall(
            uuid: uuid, id: record.id, callerName: record.callerName, subject: record.subject,
            answeredAt: record.answeredAt ?? .now, audio: .connecting)
        startHeartbeat(record.id)
        giveUpUnlessConnected(uuid, record.id)
        if let original = record.callsBack {
            callingBack[uuid] = original
            Switchboard.report(callID: record.id, event: "called back", extra: ["note": "calls back \(original.prefix(8))"])
        } else if record.contact {
            callingContact.insert(uuid)
            let session = record.session.map { " \($0.prefix(8))" } ?? ""
            Switchboard.report(callID: record.id, event: "called contact", extra: ["note": "calls session\(session)"])
        } else {
            callingNow.insert(uuid)
            state.waiting.removeAll { $0.id == record.id }
            Switchboard.report(callID: record.id, event: "called now")
        }
        action.fulfill()
        provider.reportOutgoingCall(with: uuid, startedConnectingAt: .now)
        // The same caller name as the calls that ring.
        let update = CXCallUpdate()
        update.remoteHandle = action.handle
        update.localizedCallerName = record.callerName
        update.hasVideo = false
        update.supportsHolding = false
        update.supportsGrouping = false
        update.supportsUngrouping = false
        update.supportsDTMF = false
        provider.reportCall(with: uuid, updated: update)
        if let original = record.callsBack {
            callBackAudio(uuid, record.id, original, voiceURL)
        } else if record.contact, let session = record.session {
            let contact = Contact(
                session: session, project: record.project, voice: voiceURL, subject: record.subject, briefedAt: nil,
                since: nil)
            contactAudio(uuid, record.id, contact)
        } else {
            callNowAudio(uuid, record.id, voiceURL)
        }
    }

    func provider(_ provider: CXProvider, perform action: CXEndCallAction) {
        if let callID = callIDs[action.callUUID] {
            let answeredAt = state.calls.first(where: { $0.id == callID })?.answeredAt
            let answered = answeredAt != nil
            // You hung up a call that never got its audio: still say why, unless you hung up
            // while it was connecting as it should, in its first seconds.
            let uuid = action.callUUID
            if let answeredAt, !connected.contains(uuid), farewells[uuid] == nil {
                let problem = ringingAudio[uuid]?.problem
                if problem != nil || Date.now.timeIntervalSince(answeredAt) > 5 {
                    tellWhy(problem ?? ConnectionCheck.message, title: "The call didn't connect")
                }
            }
            let outcome = answered ? endedOutcome(action.callUUID) : .declined
            if answered {
                finish(action.callUUID, outcome, event: "ended")
            } else {
                // Declining puts your calls on hold, as the hub does when it hears of it: the pill
                // shows it at once, and what the hub says once it has.
                state.hold = HoldSwitch.remember(HoldState(on: true, until: nil))
                finish(action.callUUID, outcome, event: "declined") { [state] in await state.refreshWaiting() }
            }
        }
        action.fulfill()
    }

    func provider(_ provider: CXProvider, perform action: CXSetMutedCallAction) {
        links[action.callUUID]?.setMuted(action.isMuted)
        if state.activeCall?.uuid == action.callUUID { state.activeCall?.muted = action.isMuted }
        action.fulfill()
    }

    func provider(_ provider: CXProvider, didActivate audioSession: AVAudioSession) {
        AudioLink.activate(audioSession)
        audioSessionActive = true
        for case let speech as PhoneSpeech in links.values { speech.audioActive = true }
    }

    func provider(_ provider: CXProvider, didDeactivate audioSession: AVAudioSession) {
        AudioLink.deactivate(audioSession)
        audioSessionActive = false
        for case let speech as PhoneSpeech in links.values { speech.audioActive = false }
    }
}

/// The hub didn't answer in time.
private struct ReachError: LocalizedError {
    var errorDescription: String? { "Can't reach the hub" }
}

/// A call's audio link: WebRTC to the hub (AudioLink), or the phone's own speech, which sends
/// the hub only text (PhoneSpeech). Used on the main queue.
protocol CallLink: AnyObject {
    /// True while the phone rings: the link neither hears you nor plays the voice.
    var ringing: Bool { get set }
    /// Called once, on the main queue, when the call's audio is connected; with when.
    var onConnected: ((Date) -> Void)? { get set }
    var onFailed: ((String) -> Void)? { get set }
    /// Called once, on the main queue, when the hub ends the call: the phone's own speech is told
    /// whenever it does; an audio link, when the voice hangs up.
    var onEnded: (() -> Void)? { get set }
    /// How it connected, for the hub's log.
    var addresses: String { get }
    func setMuted(_ muted: Bool)
    func stop()
    /// Stops, and gives `done` what the call's audio did, for the call's report.
    func stop(reporting done: @escaping ([String: String]) -> Void)
}

extension AudioLink: CallLink {}

/// A call's link failed to start: which one, which the caller compares with the call's link
/// now (another may have taken its place), and why.
private struct LinkFailed: Error {
    let link: any CallLink
    let error: Error
}
