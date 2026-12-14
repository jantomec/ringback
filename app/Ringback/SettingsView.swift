import AVFAudio
import Intents
import SwiftUI
import UserNotifications

/// Ringback's settings, all in the app, from the gear on Recents and Sessions ("The app" in
/// docs/design.md): as Apple's guidelines put it, only the most rarely changed options belong in
/// the Settings app, and none of these is: work hours want a time picker, the sliders their
/// ends named, the model a list that comes from your Macs, and the hub's address a check that it
/// answers. What iOS owns (the microphone, notifications, Siri) stays in iOS's Settings, shown
/// here and linked. Values are kept under the keys the Settings app used, so they carry over, and
/// each change reaches the hub at once (PushService.settingsChanged, as UserDefaults says).
struct SettingsSheet: View {
    let state: AppState
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @AppStorage(Switchboard.urlKey) private var address = ""
    @AppStorage(WorkHours.onKey) private var workHours = false
    @AppStorage(WorkHours.fromKey) private var from = WorkHours.defaultFrom
    @AppStorage(WorkHours.toKey) private var to = WorkHours.defaultTo
    @AppStorage(AudioLink.sensitivityKey) private var sensitivity = AudioLink.defaultSensitivity
    @AppStorage(AudioLink.backgroundFilterOnKey) private var filterOn = true
    @AppStorage(AudioLink.backgroundFilterKey) private var filter = AudioLink.defaultBackgroundFilter
    @AppStorage(OnDeviceVoice.key) private var onDevice = false
    @State private var permissions = Permissions()

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    NavigationLink {
                        HubAddressView(state: state)
                    } label: {
                        LabeledContent("Address", value: address.isEmpty ? String(localized: "Not set") : address)
                    }
                    ConnectionRow(connection: state.connection)
                } header: {
                    Text("Hub")
                }

                Section {
                    Toggle("Work Hours", isOn: $workHours)
                    if workHours {
                        DatePicker("From", selection: time($from), displayedComponents: .hourAndMinute)
                        DatePicker("To", selection: time($to), displayedComponents: .hourAndMinute)
                    }
                    NavigationLink {
                        ModelPicker(state: state)
                    } label: {
                        LabeledContent("Model for Conversation", value: ModelChoices.saved?.label ?? String(localized: "Default"))
                    }
                } header: {
                    Text("Calls")
                } footer: {
                    Text(workHours
                         ? "Claude calls only between these times; a call outside them waits until they start. From later than To runs past midnight, and the same time means any time."
                         : "Claude calls at any time. With work hours, a call outside them waits until they start.")
                }

                Section {
                    VStack(alignment: .leading, spacing: 6) {
                        Text("Interruption Sensitivity")
                        Slider(value: $sensitivity, in: 0...1) {
                            Text("Interruption Sensitivity")
                        } minimumValueLabel: {
                            Text("Less").font(.footnote).foregroundStyle(.secondary)
                        } maximumValueLabel: {
                            Text("More").font(.footnote).foregroundStyle(.secondary)
                        }
                    }
                    Toggle("Ignore Background Noise", isOn: $filterOn)
                    if filterOn {
                        Slider(value: $filter, in: 0.1...1) {
                            Text("Background Noise Filter")
                        } minimumValueLabel: {
                            Text("Gentle").font(.footnote).foregroundStyle(.secondary)
                        } maximumValueLabel: {
                            Text("Strong").font(.footnote).foregroundStyle(.secondary)
                        }
                    }
                } header: {
                    Text("Listening")
                } footer: {
                    Text("How easily you stop Claude by speaking: turn it down in noisy places. Voices and sounds quieter than yours, like people nearby or a TV, won't stop Claude; if Claude misses what you say, make the filter gentler or turn it off. Applies from the next call.")
                }

                Section {
                    Toggle("On-device Voice", isOn: $onDevice)
                } footer: {
                    Text(onDeviceFooter)
                }

                Section {
                    LabeledContent("Microphone", value: permissions.microphone)
                    LabeledContent("Notifications", value: permissions.notifications)
                    LabeledContent("Siri", value: permissions.siri)
                    Button("Change in iOS Settings") {
                        if let url = URL(string: UIApplication.openSettingsURLString) { openURL(url) }
                    }
                } header: {
                    Text("Permissions")
                } footer: {
                    Text("The microphone lets Claude hear you; notifications say when calls can't reach this iPhone and bring a waiting call's question; Siri calls a session by name, in the car too.")
                }

                UpdateSection(state: state)
            }
            .navigationTitle("Settings")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button(role: .close) { dismiss() }
                }
            }
            // Also when you come back from iOS's Settings.
            .task(id: state.microphoneOff) { permissions = await Permissions.now() }
        }
    }

    private var onDeviceFooter: String {
        var text = String(localized: "When your speech computer is offline, your iPhone hears and speaks calls itself, and only text goes to your hub. It gets more of your words wrong than the speech computer does, and speaks with the best English voice on this iPhone: better ones are in Accessibility settings.")
        if onDevice, let problem = state.onDeviceProblem { text += "\n\n" + problem }
        return text
    }

    /// A time kept as "HH:MM", as the hub reads work hours, for a time picker.
    private func time(_ text: Binding<String>) -> Binding<Date> {
        Binding {
            let parts = text.wrappedValue.split(separator: ":").compactMap { Int($0) }
            return Calendar.current.date(
                bySettingHour: parts.first ?? 8, minute: parts.count > 1 ? parts[1] : 0, second: 0, of: .now) ?? .now
        } set: { date in
            let parts = Calendar.current.dateComponents([.hour, .minute], from: date)
            text.wrappedValue = String(format: "%02d:%02d", parts.hour ?? 0, parts.minute ?? 0)
        }
    }
}

/// Whether calls can reach this phone, as the hub last answered: under the address.
private struct ConnectionRow: View {
    let connection: Connection

    var body: some View {
        switch connection {
        case .connected:
            Label("Connected", systemImage: "checkmark.circle.fill").foregroundStyle(.green)
        case .connecting, .waitingForToken:
            Label("Connecting…", systemImage: "ellipsis.circle").foregroundStyle(.secondary)
        case .notPaired:
            Label("Not paired with this iPhone", systemImage: "lock.iphone").foregroundStyle(.orange)
        case .failed:
            Label("Can't reach the hub", systemImage: "exclamationmark.triangle.fill").foregroundStyle(.orange)
        case .notSetUp:
            Label("Enter your hub's address", systemImage: "gearshape").foregroundStyle(.secondary)
        }
    }
}

/// The hub's address, checked as you leave the field: the hub answers, and has paired this
/// iPhone, or the page says why not; Pair This iPhone opens the portal's pairing page.
private struct HubAddressView: View {
    let state: AppState
    @AppStorage(Switchboard.urlKey) private var address = ""
    @State private var draft = ""
    @FocusState private var editing: Bool
    @Environment(\.openURL) private var openURL

    var body: some View {
        Form {
            Section {
                TextField("10.0.0.1", text: $draft)
                    .keyboardType(.URL)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .submitLabel(.done)
                    .focused($editing)
                    .onSubmit(save)
            } footer: {
                // Verbatim: an example address, not a link to follow.
                Text(verbatim: "Your hub's address, such as 10.0.0.1, which uses port 8787, or 10.0.0.1:9000. A hub that serves HTTPS needs its whole address, such as https://hub.example.com. Pairing from the hub's portal sets it for you.")
            }
            Section {
                ConnectionRow(connection: state.connection)
                switch state.connection {
                case .failed(let reason):
                    Text(reason).font(.footnote).foregroundStyle(.secondary)
                case .notPaired:
                    Button("Pair This iPhone") {
                        if let url = Switchboard.url?.appending(path: "portal/pair") { openURL(url) }
                    }
                default:
                    EmptyView()
                }
            } footer: {
                if case .connected(let at) = state.connection {
                    Text("The hub confirmed this iPhone at \(at.formatted(date: .omitted, time: .shortened)).")
                }
            }
        }
        .navigationTitle("Hub")
        .navigationBarTitleDisplayMode(.inline)
        .onAppear { draft = address }
        .onDisappear(perform: save)
        .onChange(of: editing) { _, now in if !now { save() } }
    }

    /// Keeps the address as you typed it, if it's one; the app then registers with that hub at
    /// once.
    private func save() {
        let typed = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard typed != address, typed.isEmpty || Switchboard.normalize(typed) != nil else { return }
        address = typed
    }
}

/// What iOS lets Ringback do, as its Settings say: shown here, changed there.
private struct Permissions {
    var microphone = "–", notifications = "–", siri = "–"

    static func now() async -> Permissions {
        var p = Permissions()
        #if DEBUG
        // Screenshots: their build has no Siri entitlement, without which asking about Siri aborts.
        if Seed.isOn { return Permissions(microphone: "On", notifications: "On", siri: "On") }
        #endif
        switch AVAudioApplication.shared.recordPermission {
        case .granted: p.microphone = String(localized: "On")
        case .denied: p.microphone = String(localized: "Off")
        default: p.microphone = String(localized: "Not asked yet")
        }
        switch await UNUserNotificationCenter.current().notificationSettings().authorizationStatus {
        case .authorized, .provisional, .ephemeral: p.notifications = String(localized: "On")
        case .denied: p.notifications = String(localized: "Off")
        default: p.notifications = String(localized: "Not asked yet")
        }
        switch INPreferences.siriAuthorizationStatus() {
        case .authorized: p.siri = String(localized: "On")
        case .denied, .restricted: p.siri = String(localized: "Off")
        default: p.siri = String(localized: "Not asked yet")
        }
        return p
    }
}
