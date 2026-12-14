import SwiftUI

/// The sessions you can call: every session with ringback on, on any of your Macs, by
/// project. There are a handful, not hundreds as in the Phone app's Contacts, so each is a
/// card: what its latest briefing was about and when, whether a call of its waits, and how
/// many of the things it showed you you haven't opened. Tapping a card opens what it showed
/// you; its green phone calls it; holding it offers its details. Fetched from the hub every
/// 3 s while it shows, and on pull to refresh; an agent tells the hub within a
/// second of a session starting or stopping to listen, and every 30 s. The banners Recents
/// shows when something's wrong, as calls that can't reach the phone, show above the cards too.
struct SessionsView: View {
    let state: AppState
    let push: PushService
    let calls: CallService
    @Environment(\.scenePhase) private var scenePhase
    @State private var opened: Opened?
    /// The sheet that starts a session on a Mac (StartSession.swift).
    @State private var startsSession = false
    /// A session whose ringback you're turning off while a call or question of its waits:
    /// asked first, as that won't ring (SwitchRingback.swift).
    @State private var turningOff: Contact?

    /// What a card opens: what its session showed you, or its details.
    enum Opened: Hashable {
        case shown(String)
        case details(String)
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                LazyVStack(spacing: 12) {
                    Banners(state: state, push: push, onCards: true)
                    ForEach(state.starting.filter { s in !state.contacts.contains { $0.session == s.id } }) { starting in
                        StartingCard(starting: starting) { state.starting.removeAll { $0.id == starting.id } }
                    }
                    if !state.contacts.isEmpty && !state.offSessions.isEmpty {
                        SectionTitle("Ringback On")
                    }
                    ForEach(state.contacts) { contact in
                        SessionCard(
                            contact: contact, waiting: state.waiting.first { $0.session == contact.session },
                            unseen: state.shown.filter { $0.session == contact.session && !state.hasSeen($0) }.count,
                            switching: state.switching[contact.session],
                            open: { opened = .shown(contact.session) }, call: { calls.callContact(contact) },
                            retry: { turnOff(contact) }, dismiss: { state.switching[contact.session] = nil },
                            canCall: !calls.onCall
                        )
                        .contentShape(.contextMenuPreview, .rect(cornerRadius: SessionCard.corner))
                        .contextMenu {
                            Button("Call", systemImage: "phone.fill") { calls.callContact(contact) }
                                .disabled(calls.onCall)
                            Button("Details", systemImage: "info.circle") { opened = .details(contact.session) }
                            // Not during a call: what the voice passes on would stop reaching it.
                            if contact.mac != nil && !calls.onCall {
                                Divider()
                                Button("Turn Ringback Off", systemImage: "phone.down") { askTurnOff(contact) }
                            }
                        }
                        .accessibilityAction(named: "Turn Ringback Off") { askTurnOff(contact) }
                    }
                    if !state.offSessions.isEmpty {
                        SectionTitle("Ringback Off")
                        ForEach(state.offSessions) { off in
                            OffSessionRow(
                                session: off, switching: state.switching[off.session],
                                severalMacs: Set(state.offSessions.map(\.mac) + state.contacts.compactMap(\.mac)).count > 1,
                                turnOn: { Task { await state.switchRingback(off.session, mac: off.mac, on: true) } },
                                dismiss: { state.switching[off.session] = nil })
                        }
                    }
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 8)
            }
            // The tabs and the hold switch float over the end of the list.
            .contentMargins(.bottom, BottomBar.clearance, for: .scrollContent)
            .background(Color(.systemGroupedBackground))
            .overlay {
                if state.contacts.isEmpty && state.starting.isEmpty && state.offSessions.isEmpty {
                    ContentUnavailableView {
                        Label("No Sessions", systemImage: "terminal")
                    } description: {
                        Text("Sessions show here while ringback is on in them. Run /ringback in a session, or start one on a Mac.")
                    } actions: {
                        Button("Start a Session") { startsSession = true }
                    }
                }
            }
            .navigationTitle("Sessions")
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Start a Session", systemImage: "plus") { startsSession = true }
                }
                ToolbarItem(placement: .topBarTrailing) { SettingsButton(state: state) }
            }
            .sheet(isPresented: $startsSession) { StartSessionSheet(state: state) }
            .sensoryFeedback(.error, trigger: state.failures)
            .confirmationDialog(
                "Turn Off Ringback in \(turningOff?.project ?? "")?", isPresented: Binding(get: { turningOff != nil }, set: { if !$0 { turningOff = nil } }),
                titleVisibility: .visible, presenting: turningOff
            ) { contact in
                Button("Turn Off Ringback", role: .destructive) { turnOff(contact) }
                Button("Keep It On", role: .cancel) {}
            } message: { contact in
                Text(state.waiting.first { $0.session == contact.session }?.question == true
                     ? "Its question goes to the terminal on its computer, and its waiting call won't ring."
                     : "Its waiting call won't ring.")
            }
            .refreshable { await state.refreshContacts() }
            // While it shows and the app is in front: the task ends when either stops.
            .task(id: scenePhase) {
                guard scenePhase == .active else { return }
                while !Task.isCancelled {
                    await state.refreshContacts()
                    await state.refreshWaiting()
                    try? await Task.sleep(for: .seconds(3))
                }
            }
            .navigationDestination(item: $opened) { opened in
                switch opened {
                case .shown(let session):
                    ShownGallery(state: state, session: session, call: calls.onCall ? nil : state.contacts.first { $0.session == session }.map { contact in
                        { calls.callContact(contact) }
                    })
                case .details(let session):
                    SessionDetailsView(session: session, state: state, calls: calls)
                }
            }
        }
    }
}

extension SessionsView {
    /// Turns ringback off in the session, asking first if a call or question of its waits.
    private func askTurnOff(_ contact: Contact) {
        if state.waiting.contains(where: { $0.session == contact.session }) {
            turningOff = contact
        } else {
            turnOff(contact)
        }
    }

    private func turnOff(_ contact: Contact) {
        guard let mac = contact.mac else { return }
        Task { await state.switchRingback(contact.session, mac: mac, on: false) }
    }
}

/// A section's title in Sessions, as a grouped list's header.
private struct SectionTitle: View {
    let text: LocalizedStringKey
    init(_ text: LocalizedStringKey) { self.text = text }

    var body: some View {
        Text(text)
            .font(.footnote.weight(.semibold))
            .foregroundStyle(.secondary)
            .textCase(.uppercase)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 16)
            .padding(.top, 8)
            .accessibilityAddTraits(.isHeader)
    }
}

/// A session as a card: its project's monogram, with how many things it showed you you
/// haven't opened, its project, what its latest briefing was about, when, and a call of its
/// that waits. Tapping it opens what it showed you; its green phone calls it.
private struct SessionCard: View {
    static let corner: CGFloat = 22
    let contact: Contact
    let waiting: WaitingCall?
    let unseen: Int
    /// Ringback being switched off from the phone, or why it couldn't be.
    let switching: Switching?
    let open: () -> Void
    let call: () -> Void
    let retry: () -> Void
    let dismiss: () -> Void
    /// Not while you're on a call.
    var canCall = true

    private var turningOff: Bool { switching?.on == false && switching?.problem == nil }

    var body: some View {
        VStack(spacing: 0) {
            card
            if let problem = switching?.problem {
                SwitchProblem(text: problem, retry: retry, dismiss: dismiss).padding(.top, 12)
            }
        }
        .padding(16)
        .background(Color(.secondarySystemGroupedBackground), in: .rect(cornerRadius: Self.corner))
    }

    private var card: some View {
        HStack(spacing: 14) {
            Button(action: open) { summary }
                .buttonStyle(CardStyle())
                .accessibilityIdentifier("Session")
                .accessibilityHint("Opens what \(contact.project) showed you")
            Button(action: call) {
                Image(systemName: "phone.fill")
                    .font(.title3)
                    .foregroundStyle(.white)
                    .frame(width: 46, height: 46)
                    .background(.green.gradient, in: .circle)
            }
            .disabled(!canCall || turningOff)
            .opacity(canCall && !turningOff ? 1 : 0.4)
            .buttonStyle(CardStyle())
            .accessibilityLabel("Call \(contact.project)")
        }
        .foregroundStyle(.primary)
    }

    private var summary: some View {
        HStack(spacing: 14) {
            Monogram(name: contact.project)
                .overlay(alignment: .topTrailing) {
                    if unseen > 0 {
                        Text(unseen, format: .number)
                            .font(.caption2.weight(.semibold))
                            .foregroundStyle(.white)
                            .padding(.horizontal, 5)
                            .frame(minWidth: 20, minHeight: 20)
                            .background(.red, in: .capsule)
                            .offset(x: 4, y: -4)
                    }
                }
            VStack(alignment: .leading, spacing: 4) {
                Text(contact.project).font(.title3.weight(.semibold)).lineLimit(1)
                Text(contact.subject ?? "No briefing yet")
                    .font(.subheadline)
                    .foregroundStyle(contact.subject == nil ? .tertiary : .secondary)
                    .lineLimit(2)
                    .multilineTextAlignment(.leading)
                if turningOff {
                    Label {
                        Text("Turning off ringback…")
                    } icon: {
                        ProgressView().controlSize(.mini)
                    }
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .padding(.top, 2)
                } else {
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 12) { when; waitingLabel }
                        VStack(alignment: .leading, spacing: 2) { when; waitingLabel }
                    }
                    .font(.footnote)
                    .padding(.top, 2)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
        .accessibilityValue(unseen > 0 ? "\(unseen) new" : "")
    }

    private var when: some View {
        Group {
            if let at = contact.briefedAt {
                Label(Calendar.current.isDateInToday(at) ? "Briefed at \(Self.time(at))" : "Briefed \(Self.time(at))",
                      systemImage: "text.bubble")
            } else if let since = contact.since {
                Label("Ringback on since \(Self.time(since))", systemImage: "power")
            }
        }
        .foregroundStyle(.secondary)
        .lineLimit(1)
    }

    @ViewBuilder private var waitingLabel: some View {
        if let waiting {
            Label(waiting.question ? "Question waiting" : "Call waiting", systemImage: "clock.fill")
                .foregroundStyle(.orange)
                .fontWeight(.medium)
                .lineLimit(1)
        }
    }

    /// "14:32" today, otherwise with the day: "Thu 14:32".
    private static func time(_ date: Date) -> String {
        if Calendar.current.isDateInToday(date) { return date.formatted(date: .omitted, time: .shortened) }
        return date.formatted(.dateTime.weekday(.abbreviated).hour().minute())
    }
}

/// A project's initials on a circle in its own colour, as the Phone app shows a contact
/// without a photo: "ringback-trial" is RT. The colour comes from the name, so it stays.
struct Monogram: View {
    let name: String
    var size: CGFloat = 52
    private static let colors: [Color] = [.blue, .indigo, .purple, .pink, .red, .orange, .green, .mint, .teal, .cyan, .brown]

    var body: some View {
        Text(initials)
            .font(size < 52 ? .callout.weight(.semibold) : .title3.weight(.semibold))
            .foregroundStyle(.white)
            .frame(width: size, height: size)
            .background(color.gradient, in: .circle)
            .accessibilityHidden(true)
    }

    private var initials: String {
        let words = name.split { !$0.isLetter && !$0.isNumber }
        return String(words.prefix(2).compactMap(\.first)).uppercased()
    }

    /// FNV-1a of the name: the same colour on every launch, unlike `hashValue`.
    private var color: Color {
        let hash = name.utf8.reduce(UInt32(2_166_136_261)) { ($0 ^ UInt32($1)) &* 16_777_619 }
        return Self.colors[Int(hash % UInt32(Self.colors.count))]
    }
}

/// A card you tap: it shrinks a little while pressed.
struct CardStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed ? 0.97 : 1)
            .opacity(configuration.isPressed ? 0.85 : 1)
            .animation(.spring(duration: 0.2), value: configuration.isPressed)
    }
}

/// A session's details: its project, a button to call it, what its latest briefing was about
/// and when, since when ringback has been on, and its Mac.
struct SessionDetailsView: View {
    let session: String
    let state: AppState
    let calls: CallService

    var body: some View {
        List {
            if let contact {
                Section {
                    DetailsHeader(name: contact.project, subtitle: nil)
                    ActionButtons {
                        ActionButton(title: "call", systemImage: "phone.fill", enabled: !calls.onCall) { calls.callContact(contact) }
                    }
                }
                .listRowBackground(Color.clear)
                .listRowSeparator(.hidden)
                Section("Latest Briefing") {
                    if let subject = contact.subject {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(subject)
                            if let at = contact.briefedAt {
                                Text("\(at.dayLabel), \(at.formatted(date: .omitted, time: .shortened))")
                                    .font(.subheadline).foregroundStyle(.secondary)
                            }
                        }
                    } else {
                        Text("None yet").foregroundStyle(.secondary)
                    }
                }
                if let mac = contact.mac {
                    Section {
                        Toggle(isOn: Binding(get: { state.switching[session]?.on ?? true }, set: { on in
                            Task { await state.switchRingback(session, mac: mac, on: on) }
                        })) {
                            Text("Ringback")
                        }
                        .disabled(calls.onCall)
                        if let problem = state.switching[session]?.problem {
                            SwitchProblem(text: problem, retry: { Task { await state.switchRingback(session, mac: mac, on: false) } },
                                          dismiss: { state.switching[session] = nil })
                        }
                    } footer: {
                        Text(calls.onCall
                             ? "Not during a call."
                             : "Off, the session keeps running on \(mac), but can't call you, and you can't call it.")
                    }
                }
                Section {
                    if let since = contact.since {
                        LabeledContent("Ringback On Since", value: "\(since.dayLabel), \(since.formatted(date: .omitted, time: .shortened))")
                    }
                    LabeledContent("Computer", value: contact.mac ?? contact.voice.host() ?? contact.voice.absoluteString)
                    LabeledContent("Session", value: String(contact.session.prefix(8)))
                }
                ShownSection(items: state.shown.filter { $0.session == contact.session }, state: state)
            } else if let off = state.offSessions.first(where: { $0.session == session }) {
                Section {
                    DetailsHeader(name: off.project, subtitle: nil)
                }
                .listRowBackground(Color.clear)
                .listRowSeparator(.hidden)
                Section {
                    Toggle(isOn: Binding(get: { state.switching[session]?.on ?? false }, set: { on in
                        Task { await state.switchRingback(session, mac: off.mac, on: on) }
                    })) {
                        Text("Ringback")
                    }
                } footer: {
                    Text("Off: it runs on \(off.mac), but can't call you, and you can't call it.")
                }
                ShownSection(items: state.shown.filter { $0.session == session }, state: state)
            } else {
                Text("This session isn't listening any more.").foregroundStyle(.secondary)
                ShownSection(items: state.shown.filter { $0.session == session }, state: state)
            }
        }
        .listStyle(.insetGrouped)
        .navigationBarTitleDisplayMode(.inline)
    }

    private var contact: Contact? { state.contacts.first { $0.session == session } }
}
