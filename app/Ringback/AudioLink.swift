import AVFoundation
import Foundation
import Network
import WebRTC

/// A call's audio: a WebRTC connection that the phone opens to the hub, over Nebula or
/// another VPN, or straight to a hub on a public address. (On mobile data only the phone can
/// open a Nebula tunnel.) It's made while the phone rings, so the voice can start as soon as
/// you answer.
///
/// CallKit owns the audio session, so WebRTC runs in manual-audio mode: CallKit activates
/// the session and `activate`/`deactivate` hand it to WebRTC.
///
/// Beside the audio, a data channel, "call", on which the hub says when the voice has hung up
/// (`{"type": "end"}`), so the call ends as the other side hanging up, not as audio lost.
final class AudioLink: NSObject, RTCPeerConnectionDelegate, RTCDataChannelDelegate {
    /// The one WebRTC factory, which a model's live view shares (ModelLink).
    static let factory: RTCPeerConnectionFactory = {
        RTCInitializeSSL()
        return RTCPeerConnectionFactory()
    }()

    /// How easily your speech stops the voice, from 0 to 1, set in the app and sent with each
    /// call. The speech node, or the phone's own speech, turns it into the thresholds of its
    /// voice-activity detection.
    static let sensitivityKey = "interruptionSensitivity"
    static let defaultSensitivity = 0.5
    /// Whether the voice ignores speech quieter than yours, such as people nearby, and how
    /// strongly, from 0.1 to 1. Set in the app and sent with each call, as 0 when it's off.
    /// The speech node, or the phone's own speech, turns it into a volume threshold.
    static let backgroundFilterOnKey = "ignoreBackgroundNoise"
    static let backgroundFilterKey = "backgroundFilter"
    static let defaultBackgroundFilter = 0.5

    /// The background filter to send: 0 when it's off.
    static var backgroundFilter: Double {
        let defaults = UserDefaults.standard
        guard defaults.object(forKey: backgroundFilterOnKey) as? Bool ?? true else { return 0 }
        return defaults.object(forKey: backgroundFilterKey) as? Double ?? defaultBackgroundFilter
    }

    private var peer: RTCPeerConnection?
    private var channel: RTCDataChannel?
    private var microphone: RTCAudioTrack?
    /// What the hub sends: the voice.
    private var voice: RTCMediaStreamTrack?
    private var muted = false
    private var stopped = false
    /// Waits for the call's stats while the link stops (`stop(reporting:)`).
    private var reporting: (([String: String]) -> Void)?
    /// Which addresses the offer gave, for the hub's log.
    private(set) var addresses = ""
    /// True while the phone rings. The link then neither sends your microphone nor plays the
    /// voice: a call you're on may be using them (call waiting). An offer that goes while it's
    /// true says so, and the hub then waits for `answered` before it talks.
    var ringing = false {
        didSet { updateTracks() }
    }
    /// Called once, on the main queue, when audio is connected; with when.
    var onConnected: ((Date) -> Void)?
    var onFailed: ((String) -> Void)?
    /// Called once, on the main queue, when the hub says the voice has hung up.
    var onEnded: (() -> Void)?

    /// Tries to reach the hub over Nebula until it answers or `deadline` passes, and
    /// returns when it answered and after how many tries; nil if it never did. Any HTTP answer
    /// counts. After the phone moves from Wi-Fi to mobile data, its Nebula tunnel to the hub
    /// can stay stale for more than 15 s; each try sends fresh packets, so Nebula notices
    /// sooner and goes through the lighthouse's relay. It starts when the phone rings. Each
    /// try waits longer, 3 s, then 6, then 12: a try takes two round trips, and on Very Bad
    /// Network one is 1.1 s, or 2.1 s with Nebula's packets slowed twice ("Weak signal" in
    /// docs/design.md).
    static func reach(_ voiceURL: URL, until deadline: Date) async -> (at: Date, tries: Int)? {
        var tries = 0
        while Date.now < deadline, !Task.isCancelled {
            tries += 1
            let wait = 3 * pow(2, Double(min(tries, 3) - 1))
            let request = URLRequest(url: voiceURL.appending(path: "ping"), timeoutInterval: wait)
            if (try? await URLSession.shared.data(for: request)) != nil { return (.now, tries) }
            try? await Task.sleep(for: .milliseconds(500))
        }
        return nil
    }

    /// Before a connection is made while the phone rings: WebRTC must not start audio by
    /// itself, because CallKit owns the audio session until you answer and then hands it over
    /// (`activate`). This sets only WebRTC's own flags, not the audio session, so the ringtone
    /// and CallKit carry on as before. While you're on another ringback call, its audio stays on.
    static func useManualAudio(keepingCallAudio: Bool) {
        let config = RTCAudioSessionConfiguration.webRTC()
        config.category = AVAudioSession.Category.playAndRecord.rawValue
        config.mode = AVAudioSession.Mode.voiceChat.rawValue
        config.categoryOptions = [.allowBluetoothHFP]
        RTCAudioSessionConfiguration.setWebRTC(config)

        let session = RTCAudioSession.sharedInstance()
        session.useManualAudio = true
        if !keepingCallAudio { session.isAudioEnabled = false }
    }

    /// When you answer, before CallKit activates the audio session: WebRTC must not start
    /// audio by itself, and uses the same voice-chat settings as the call.
    static func prepareAudioSession() {
        useManualAudio(keepingCallAudio: false)
        let session = RTCAudioSession.sharedInstance()
        session.lockForConfiguration()
        try? session.setConfiguration(RTCAudioSessionConfiguration.webRTC())
        session.unlockForConfiguration()
    }

    static func activate(_ audioSession: AVAudioSession) {
        RTCAudioSession.sharedInstance().audioSessionDidActivate(audioSession)
        RTCAudioSession.sharedInstance().isAudioEnabled = true
    }

    static func deactivate(_ audioSession: AVAudioSession) {
        RTCAudioSession.sharedInstance().audioSessionDidDeactivate(audioSession)
        RTCAudioSession.sharedInstance().isAudioEnabled = false
    }

    /// Offers audio to the hub and applies its answer. The hub doesn't
    /// take ICE candidates one by one, so the offer waits until they're all gathered. The
    /// offer also carries your interruption sensitivity and background filter, and whether the
    /// phone still rings (`ringing` as the offer goes). Returns whether it did. On the main
    /// actor, as `stop` is, so once the link is stopped no offer goes and no answer is applied.
    /// `back` calls back the call `callID`, `now` calls it while it waits, held outside your
    /// work hours, and `contact` calls that session, from Sessions, as a new call `callID`. The
    /// hub answers each at once, as the call's agent says, and throws `RefusedCall`, with its
    /// reason, if the agent doesn't know the call, it no longer waits, or the session isn't
    /// listening.
    @MainActor
    func start(
        voiceURL: URL, callID: String, back: Bool = false, now: Bool = false, contact: String? = nil
    ) async throws -> Bool {
        let overVPN = await Self.overVPN(voiceURL)
        guard !stopped else { throw CancellationError() }
        var local = try await gather(nebulaOnly: overVPN)
        guard !stopped else { throw CancellationError() }
        var found = Self.candidates(local)
        addresses = overVPN ? "Nebula only (\(found))" : "every adapter (\(found)), for a hub on a public address"
        if overVPN && found == 0 {
            // iOS didn't show Nebula to WebRTC as a VPN: offer every adapter instead.
            peer?.close()
            local = try await gather(nebulaOnly: false)
            found = Self.candidates(local)
            addresses = "every adapter (\(found)), as Nebula alone gave none"
        }
        guard !stopped else { throw CancellationError() }

        let ringing = ringing
        var body: [String: Any] = [
            "sdp": local.sdp, "type": "offer", "call_id": callID,
            "sensitivity": UserDefaults.standard.object(forKey: Self.sensitivityKey) as? Double ?? Self.defaultSensitivity,
            "background_filter": Self.backgroundFilter,
        ]
        if ringing { body["ringing"] = true }
        if back { body["back"] = true }
        if now { body["now"] = true }
        body["contact"] = contact
        var request = URLRequest(url: voiceURL.appending(path: "offer"), timeoutInterval: 15)
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try JSONSerialization.data(withJSONObject: body)
        let (data, response) = try await URLSession.shared.data(for: request)
        guard !stopped else { throw CancellationError() }
        if (response as? HTTPURLResponse)?.statusCode == 403 {
            throw RefusedCall(reason: (try? JSONSerialization.jsonObject(with: data) as? [String: Any])?["error"] as? String)
        }
        if (response as? HTTPURLResponse)?.statusCode == 503 { throw NoSpeech() }
        guard let answer = try JSONSerialization.jsonObject(with: data) as? [String: Any],
            let sdp = answer["sdp"] as? String
        else { throw URLError(.badServerResponse) }
        guard let peer else { throw CancellationError() }
        try await peer.setRemoteDescription(RTCSessionDescription(type: .answer, sdp: sdp))
        return ringing
    }

    /// Makes the peer connection and its offer, with all its addresses gathered: with
    /// `nebulaOnly`, for a hub on a private address, only the VPN's. Nebula shows to WebRTC as a
    /// VPN adapter, and the offer reaches the hub over Nebula, so that path is known to work. With every adapter, WebRTC also checks pairs of addresses that can't
    /// connect, such as mobile data against the other side's Wi-Fi; audio then took 2.5–2.8 s
    /// to connect over Nebula.
    @MainActor
    private func gather(nebulaOnly: Bool) async throws -> RTCSessionDescription {
        let options = RTCPeerConnectionFactoryOptions()
        if nebulaOnly {
            options.ignoreWiFiNetworkAdapter = true
            options.ignoreCellularNetworkAdapter = true
            options.ignoreEthernetNetworkAdapter = true
            options.ignoreLoopbackNetworkAdapter = true
        }
        Self.factory.setOptions(options)
        let config = RTCConfiguration()
        config.sdpSemantics = .unifiedPlan
        config.continualGatheringPolicy = .gatherOnce
        let none = RTCMediaConstraints(mandatoryConstraints: nil, optionalConstraints: nil)
        guard let peer = Self.factory.peerConnection(with: config, constraints: none, delegate: self) else {
            throw URLError(.cannotConnectToHost)
        }
        self.peer = peer
        let track = Self.factory.audioTrack(with: Self.factory.audioSource(with: none), trackId: "mic")
        peer.add(track, streamIds: ["call"])
        microphone = track
        voice = peer.transceivers.first { $0.mediaType == .audio }?.receiver.track
        updateTracks()
        channel = peer.dataChannel(forLabel: "call", configuration: RTCDataChannelConfiguration())
        channel?.delegate = self

        let offer = try await peer.offer(for: none)
        try await peer.setLocalDescription(offer)
        for _ in 0..<60 where peer.iceGatheringState != .complete {
            try await Task.sleep(for: .milliseconds(50))
        }
        guard let local = peer.localDescription else { throw URLError(.cannotConnectToHost) }
        return local
    }

    private static func candidates(_ description: RTCSessionDescription) -> Int {
        description.sdp.components(separatedBy: "a=candidate:").count - 1
    }

    /// Whether the hub is reached over a VPN, so the call offers only the VPN's addresses: its
    /// address, looked up if it's a name, is a private one, as Nebula's is. A hub on a public
    /// address gets every one of the phone's, since a VPN that's on, such as a work one, may
    /// not reach it. If the lookup fails, the hub counts as private, as before public hubs.
    /// A lookup that worked is kept for what the app says when it can't reach the hub
    /// (`ConnectionCheck.hint`); one that failed, as while the phone is offline, isn't.
    static func overVPN(_ voiceURL: URL) async -> Bool {
        guard let host = voiceURL.host() else { return true }
        let found = await Task.detached { lookUp(host) }.value
        if found.isEmpty {
            return true
        }
        let overVPN = found.contains(where: isPrivate)
        UserDefaults.standard.set(overVPN, forKey: ConnectionCheck.overVPNKey)
        return overVPN
    }

    /// The addresses a host name stands for (or the address itself), as text.
    static func lookUp(_ host: String) -> [String] {
        var hints = addrinfo()
        hints.ai_socktype = SOCK_STREAM
        var first: UnsafeMutablePointer<addrinfo>?
        guard getaddrinfo(host, nil, &hints, &first) == 0 else { return [] }
        defer { freeaddrinfo(first) }
        var found: [String] = []
        var next = first
        while let info = next {
            var text = [CChar](repeating: 0, count: Int(NI_MAXHOST))
            if getnameinfo(info.pointee.ai_addr, info.pointee.ai_addrlen, &text, socklen_t(text.count), nil, 0, NI_NUMERICHOST) == 0 {
                found.append(text.withUnsafeBufferPointer { String(cString: $0.baseAddress!) })
            }
            next = info.pointee.ai_next
        }
        return found
    }

    /// Whether an address is a private one: 10/8, 172.16/12, 192.168/16, 100.64/10 (shared, as
    /// some VPNs use), loopback and link-local; for IPv6, unique local (fc00::/7), loopback and
    /// link-local.
    static func isPrivate(_ address: String) -> Bool {
        if let v4 = IPv4Address(address) {
            let b = [UInt8](v4.rawValue)
            return b[0] == 10 || (b[0] == 172 && b[1] & 0xF0 == 16) || (b[0] == 192 && b[1] == 168)
                || (b[0] == 100 && b[1] & 0xC0 == 64) || b[0] == 127 || (b[0] == 169 && b[1] == 254)
        }
        if let v6 = IPv6Address(address) {
            return [UInt8](v6.rawValue)[0] & 0xFE == 0xFC || v6.isLoopback || v6.isLinkLocal
        }
        return false
    }

    /// Tells the hub you answered a call whose offer went while the phone rang, so
    /// it starts talking. Tries four times within about 15 s. A 404 means the hub
    /// wasn't offered the call, so that isn't retried.
    static func answered(_ voiceURL: URL, callID: String) async throws {
        var request = URLRequest(url: voiceURL.appending(path: "answered"), timeoutInterval: 3)
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try JSONSerialization.data(withJSONObject: ["call_id": callID])
        var failure: Error = URLError(.badServerResponse)
        for delay in [0, 0.5, 1, 2] {
            try await Task.sleep(for: .seconds(delay))
            do {
                let (_, response) = try await URLSession.shared.data(for: request)
                switch (response as? HTTPURLResponse)?.statusCode {
                case 200: return
                case 404: throw UnknownCall()
                default: failure = URLError(.badServerResponse)
                }
            } catch let error as UnknownCall {
                throw error
            } catch {
                failure = error
            }
        }
        throw failure
    }

    func setMuted(_ muted: Bool) {
        self.muted = muted
        updateTracks()
    }

    func stop() {
        stopped = true
        onConnected = nil
        onFailed = nil
        onEnded = nil
        channel?.close()
        channel = nil
        peer?.close()
        peer = nil
        microphone = nil
        voice = nil
    }

    /// Stops the link once it has read the call's audio stats (`stats`), and gives them to
    /// `done` on the main queue, for the call's report to the hub. Without an answer
    /// from WebRTC within 2 s, it stops anyway, and `done` gets none.
    func stop(reporting done: @escaping ([String: String]) -> Void) {
        guard let peer, !stopped else {
            stop()
            return done([:])
        }
        stopped = true
        onConnected = nil
        onFailed = nil
        onEnded = nil
        reporting = done
        peer.statistics { report in
            let stats = Self.stats(report)
            DispatchQueue.main.async { [self] in stopReporting(stats) }
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + 2) { [self] in stopReporting([:]) }
    }

    private func stopReporting(_ stats: [String: String]) {
        guard let done = reporting else { return }
        reporting = nil
        stop()
        done(stats)
    }

    /// What the call's audio did, from WebRTC's stats, as fields for the hub (see "Weak signal"
    /// in docs/design.md): each way, the bytes of Opus and of RTP headers and
    /// the packets, the packets lost and the jitter as the receiving end saw them, how much of
    /// the voice the phone made up for lost or late packets, and the round trip. A share of the
    /// made-up sound is the silence between replies, when the hub sends nothing, so the sound
    /// that wasn't silent is given by itself, with the packets that came too late to play and
    /// how much the phone stretched the voice to wait for more.
    private static func stats(_ report: RTCStatisticsReport) -> [String: String] {
        let all = Array(report.statistics.values)
        func audio(_ type: String) -> [String: NSObject] {
            all.first { $0.type == type && ($0.values["kind"] as? String ?? "audio") == "audio" }?.values ?? [:]
        }
        var fields: [String: String] = [:]
        func add(_ key: String, _ value: NSObject?, scale: Double = 1) {
            if let number = value as? NSNumber { fields[key] = String(format: "%.0f", number.doubleValue * scale) }
        }
        let sent = audio("outbound-rtp"), far = audio("remote-inbound-rtp"), received = audio("inbound-rtp")
        add("sent_bytes", sent["bytesSent"])
        add("sent_header_bytes", sent["headerBytesSent"])
        add("sent_packets", sent["packetsSent"])
        add("sent_lost", far["packetsLost"])
        add("sent_jitter_ms", far["jitter"], scale: 1000)
        add("received_bytes", received["bytesReceived"])
        add("received_header_bytes", received["headerBytesReceived"])
        add("received_packets", received["packetsReceived"])
        add("received_lost", received["packetsLost"])
        add("received_jitter_ms", received["jitter"], scale: 1000)
        if let concealed = received["concealedSamples"] as? NSNumber,
            let total = received["totalSamplesReceived"] as? NSNumber, total.doubleValue > 0
        {
            fields["concealed_pct"] = String(format: "%.1f", 100 * concealed.doubleValue / total.doubleValue)
            let silent = (received["silentConcealedSamples"] as? NSNumber)?.doubleValue ?? 0
            fields["made_up_ms"] = String(format: "%.0f", (concealed.doubleValue - silent) / 48)
        }
        add("made_up_times", received["concealmentEvents"])
        add("stretched_ms", received["insertedSamplesForDeceleration"], scale: 1 / 48.0)
        add("received_too_late", received["packetsDiscarded"])
        // The hub's reports give the round trip; failing that, the connection's own checks.
        add("rtt_ms", far["roundTripTime"], scale: 1000)
        if fields["rtt_ms"] == nil {
            let pair = all.first { $0.type == "candidate-pair" && ($0.values["nominated"] as? NSNumber)?.boolValue == true }
            add("rtt_ms", pair?.values["currentRoundTripTime"], scale: 1000)
        }
        return fields
    }

    private func updateTracks() {
        microphone?.isEnabled = !ringing && !muted
        voice?.isEnabled = !ringing
    }

    // MARK: RTCPeerConnectionDelegate (called on WebRTC's signalling thread)

    func peerConnection(_ peer: RTCPeerConnection, didChange newState: RTCIceConnectionState) {
        let at = Date.now
        DispatchQueue.main.async { [self] in
            switch newState {
            case .connected:
                onConnected?(at)
                onConnected = nil
            case .failed:
                onFailed?("ICE failed")
                onFailed = nil
            default: break
            }
        }
    }

    func peerConnection(_ peer: RTCPeerConnection, didChange stateChanged: RTCSignalingState) {}
    func peerConnection(_ peer: RTCPeerConnection, didAdd stream: RTCMediaStream) {}
    func peerConnection(_ peer: RTCPeerConnection, didRemove stream: RTCMediaStream) {}
    func peerConnectionShouldNegotiate(_ peer: RTCPeerConnection) {}
    func peerConnection(_ peer: RTCPeerConnection, didChange newState: RTCIceGatheringState) {}
    func peerConnection(_ peer: RTCPeerConnection, didGenerate candidate: RTCIceCandidate) {}
    func peerConnection(_ peer: RTCPeerConnection, didRemove candidates: [RTCIceCandidate]) {}
    func peerConnection(_ peer: RTCPeerConnection, didOpen dataChannel: RTCDataChannel) {}

    // MARK: RTCDataChannelDelegate (called on WebRTC's signalling thread)

    func dataChannelDidChangeState(_ dataChannel: RTCDataChannel) {}

    func dataChannel(_ dataChannel: RTCDataChannel, didReceiveMessageWith buffer: RTCDataBuffer) {
        guard let message = try? JSONSerialization.jsonObject(with: buffer.data) as? [String: Any],
            message["type"] as? String == "end"
        else { return }
        DispatchQueue.main.async { [self] in
            onEnded?()
            onEnded = nil
        }
    }
}

/// The hub answered `answered` with 404: it wasn't offered this call.
private struct UnknownCall: LocalizedError {
    var errorDescription: String? { "Ringback doesn't know this call" }
}

/// The hub answered an offer 503: no speech computer is linked to it, so the call can't be
/// talked through.
struct NoSpeech: LocalizedError {
    var errorDescription: String? { "The speech computer is offline" }
}

/// The hub refused an offer (403), as the call's agent said: the agent didn't place the call,
/// or for a call back, no longer remembers it (a day after it ended, or after a restart without
/// its state), or for a call from Sessions, the session isn't listening. `reason` is what it
/// said: "unknown call", or "not listening".
struct RefusedCall: LocalizedError {
    var reason: String?
    var errorDescription: String? {
        reason == "not listening" ? "The session isn't listening" : "Ringback doesn't know this call"
    }
}
