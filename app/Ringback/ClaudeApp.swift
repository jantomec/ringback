import Foundation
import UIKit

/// Sends a waiting call's question to the Claude app instead of the call. The hub passes it to
/// the calling Mac's agent, which releases the question to the session's own dialog, which
/// Remote Control shows in the Claude app (ringback turns it on in the session), and forgets
/// the call, so it never rings. It goes to the hub, as a call's audio does, with the call's ID.
enum ClaudeApp {
    private static let unreachable = ConnectionCheck.message
    /// Why the agent didn't take it, as it says.
    private static let refusals = [
        "not waiting": "This call isn't waiting any more.",
        "not listening": "The session isn't listening any more: ringback is off in it, or it has ended.",
        "no question": "This call has no question any more.",
    ]

    /// Sends it. Taken, the call leaves the list, here and at the hub ("claude app");
    /// otherwise an alert says why. Either way the list is fetched again, for the badge and
    /// the widget. It first reaches the hub,
    /// as a call does, for a Nebula tunnel that's gone stale.
    @MainActor
    static func send(_ call: WaitingCall, state: AppState) async {
        let task = UIApplication.shared.beginBackgroundTask(withName: "to the Claude app")
        defer { UIApplication.shared.endBackgroundTask(task) }
        guard await AudioLink.reach(call.voice, until: .now + 20) != nil else {
            state.callBackProblem = unreachable
            return
        }
        do {
            var request = URLRequest(url: call.voice.appending(path: "claude-app"), timeoutInterval: 10)
            request.httpMethod = "POST"
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            request.httpBody = try JSONSerialization.data(withJSONObject: ["call_id": call.id])
            let (data, response) = try await URLSession.shared.data(for: request)
            let status = (response as? HTTPURLResponse)?.statusCode ?? 0
            if status == 200 {
                state.waiting.removeAll { $0.id == call.id }
                Switchboard.report(callID: call.id, event: "claude app")
            } else {
                let error = (try? JSONSerialization.jsonObject(with: data) as? [String: Any])?["error"] as? String
                state.callBackProblem = refusals[error ?? ""] ?? "The computer that's calling didn't take it (HTTP \(status))."
            }
        } catch {
            state.callBackProblem = unreachable
        }
        await state.refreshWaiting()
    }
}
