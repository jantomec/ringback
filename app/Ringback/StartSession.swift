import SwiftUI

// Starting a session from the phone ("Starting a session from the phone" in docs/design.md):
// the + on Sessions lists the projects where sessions have had ringback on, on each Mac
// that's awake, the most recently used first. A project offers a new session, and its past
// sessions that aren't running to resume. The Mac opens a Ghostty window there and starts
// Claude Code with ringback on; the sheet closes at once, and a card in Sessions says it's
// starting until the session listens and its own card takes its place.

/// A Mac that's awake, with what it can start.
struct StartableMac: Identifiable {
    let name: String
    let projects: [StartableProject]
    /// False if it didn't answer the hub in time.
    let answered: Bool
    var id: String { name }
}

/// A folder on a Mac where sessions have had ringback on.
struct StartableProject: Identifiable, Hashable {
    /// Its folder's ID, made by the Mac's agent: the phone never sends a path.
    let id: String
    let mac: String
    /// The folder's name, as calls from there ring.
    let name: String
    /// Most recent first.
    let sessions: [PastSession]

    var lastUsed: Date? { sessions.compactMap(\.seen).max() }
    var resumable: [PastSession] { sessions.filter { !$0.running } }
    var running: [PastSession] { sessions.filter(\.running) }
}

struct PastSession: Identifiable, Hashable {
    let id: String
    let title: String
    let seen: Date?
    /// It runs now: it's in Sessions, or open without ringback.
    let running: Bool
    /// Ringback is on in it: it's in Sessions.
    let ringback: Bool
}

/// A session you started from the phone, until it listens and Sessions lists it.
struct StartingSession: Identifiable, Equatable {
    let id: String
    let project: String
    let title: String?
    let mac: String
    let at: Date

    /// How long it may take before the card says it may be waiting at the Mac: Claude Code
    /// starts in a few seconds, but can stop to ask in Ghostty, as for an update or a login.
    static let patience: TimeInterval = 30
}

/// The sheet the + on Sessions opens.
struct StartSessionSheet: View {
    let state: AppState
    @Environment(\.dismiss) private var dismiss
    @State private var macs: [StartableMac]?
    @State private var problem: String?
    @State private var refusal: (title: String, message: String)?
    @State private var starting = false

    private var projects: [StartableProject] {
        (macs ?? []).flatMap(\.projects).sorted { ($0.lastUsed ?? .distantPast) > ($1.lastUsed ?? .distantPast) }
    }

    private var severalMacs: Bool { (macs ?? []).count > 1 }

    var body: some View {
        NavigationStack {
            list
                .navigationTitle("Start a Session")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .topBarLeading) {
                        Button("Close", systemImage: "xmark") { dismiss() }
                    }
                }
                .navigationDestination(for: StartableProject.self) { project in
                    ProjectPage(project: project, severalMacs: severalMacs, starting: starting) { session in
                        Task { await start(project, session) }
                    } turnOn: { session in
                        // Rather than a second copy: it runs already, with ringback off. Its row in
                        // Sessions shows it turning on.
                        Task { await state.switchRingback(session.id, mac: project.mac, on: true) }
                        dismiss()
                    }
                }
                .task { await load() }
                .refreshable { await load() }
                .alert(
                    refusal?.title ?? "", isPresented: Binding(get: { refusal != nil }, set: { if !$0 { refusal = nil } })
                ) {
                    Button("OK") { refusal = nil }
                } message: {
                    Text(refusal?.message ?? "")
                }
        }
    }

    @ViewBuilder private var list: some View {
        if macs == nil && problem == nil {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let problem {
            ContentUnavailableView("Can't Reach Your Hub", systemImage: "wifi.exclamationmark", description: Text(problem))
        } else if projects.isEmpty {
            ContentUnavailableView(
                "Nothing to Start", systemImage: "terminal",
                description: Text(
                    (macs ?? []).isEmpty
                        ? "No computer is awake and linked to your hub."
                        : "Projects show here once a session in them has had ringback on."))
        } else {
            List {
                Section {
                    ForEach(projects) { project in
                        NavigationLink(value: project) { ProjectRow(project: project, severalMacs: severalMacs) }
                    }
                } footer: {
                    let silent = (macs ?? []).filter { !$0.answered }.map(\.name)
                    if !silent.isEmpty {
                        Text("\(silent.formatted(.list(type: .and))) didn't answer.")
                    } else {
                        Text("Computers that are asleep or offline aren't listed.")
                    }
                }
            }
        }
    }

    private func load() async {
        guard let token = state.token else {
            problem = "This iPhone isn't set up with a hub yet."
            return
        }
        do {
            macs = try await Switchboard.projects(token: token)
            problem = nil
        } catch {
            problem = error.localizedDescription
        }
    }

    private func start(_ project: StartableProject, _ session: PastSession?) async {
        guard let token = state.token, !starting else { return }
        starting = true
        defer { starting = false }
        do {
            let id = try await Switchboard.start(token: token, mac: project.mac, project: project.id, session: session?.id)
            state.starting.append(
                StartingSession(id: id, project: project.name, title: session?.title, mac: project.mac, at: .now))
            dismiss()
        } catch {
            refusal = ("Couldn't Start \(project.name)", error.localizedDescription)
        }
    }
}

/// A project in the sheet's list: when a session last ran in it, and on which Mac if there
/// are several.
private struct ProjectRow: View {
    let project: StartableProject
    let severalMacs: Bool

    var body: some View {
        HStack(spacing: 12) {
            Monogram(name: project.name, size: 40)
            VStack(alignment: .leading, spacing: 2) {
                Text(project.name).font(.body.weight(.semibold)).lineLimit(1)
                Text(subtitle).font(.subheadline).foregroundStyle(.secondary).lineLimit(1)
            }
        }
    }

    private var subtitle: String {
        let when = project.lastUsed.map(lastRan) ?? ""
        return severalMacs ? [project.mac, when].filter { !$0.isEmpty }.joined(separator: " · ") : when
    }
}

/// "09:12" today, "Yesterday", the weekday this week, otherwise the date.
private func lastRan(_ date: Date) -> String {
    let calendar = Calendar.current
    if calendar.isDateInToday(date) { return date.formatted(date: .omitted, time: .shortened) }
    if calendar.isDateInYesterday(date) { return String(localized: "Yesterday") }
    if let days = calendar.dateComponents([.day], from: date, to: .now).day, days < 7 {
        return date.formatted(.dateTime.weekday(.wide))
    }
    return date.formatted(.dateTime.day().month(.abbreviated))
}

/// A project: a new session, or one of its past sessions resumed.
private struct ProjectPage: View {
    let project: StartableProject
    let severalMacs: Bool
    let starting: Bool
    let start: (PastSession?) -> Void
    let turnOn: (PastSession) -> Void

    var body: some View {
        List {
            if !project.running.isEmpty {
                Section {
                    ForEach(project.running) { session in
                        HStack {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(session.title.isEmpty ? String(localized: "Untitled session") : session.title).lineLimit(2)
                                Text(session.ringback ? "Ringback on: it's in Sessions" : "Ringback off")
                                    .font(.subheadline).foregroundStyle(.secondary)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                            if !session.ringback {
                                Button("Turn On") { turnOn(session) }
                                    .buttonStyle(.bordered)
                                    .accessibilityLabel("Turn on ringback in \(session.title.isEmpty ? project.name : session.title)")
                            }
                        }
                    }
                } header: {
                    Text("Running")
                }
            }
            Section {
                Button { start(nil) } label: {
                    Label("New Session", systemImage: "plus.circle.fill")
                }
                .disabled(starting)
            }
            if !project.resumable.isEmpty {
                Section {
                    ForEach(project.resumable) { session in
                        Button { start(session) } label: {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(session.title.isEmpty ? String(localized: "Untitled session") : session.title)
                                    .foregroundStyle(.primary)
                                    .lineLimit(2)
                                if let seen = session.seen {
                                    Text(lastRan(seen)).font(.subheadline).foregroundStyle(.secondary)
                                }
                            }
                        }
                        .disabled(starting)
                    }
                } header: {
                    Text("Resume")
                }
            }
            Section {
            } footer: {
                Text("Opens in Ghostty on \(project.mac), with ringback on.")
            }
        }
        .overlay { if starting { ProgressView() } }
        .navigationTitle(project.name)
        .navigationBarTitleDisplayMode(.inline)
    }
}

/// A session you started, in Sessions until it listens: then its own card takes its place.
/// After `patience` it says it may be waiting at the Mac, and can be closed.
struct StartingCard: View {
    let starting: StartingSession
    let close: () -> Void

    var body: some View {
        TimelineView(.periodic(from: starting.at, by: 1)) { context in
            let late = context.date.timeIntervalSince(starting.at) > StartingSession.patience
            HStack(spacing: 14) {
                Monogram(name: starting.project)
                VStack(alignment: .leading, spacing: 4) {
                    Text(starting.project).font(.title3.weight(.semibold)).lineLimit(1)
                    if let title = starting.title, !title.isEmpty {
                        Text(title).font(.subheadline).foregroundStyle(.secondary).lineLimit(2)
                    }
                    Text(late
                         ? "Not listening yet. It may be waiting for an answer in Ghostty on \(starting.mac)."
                         : "Starting on \(starting.mac)…")
                        .font(.footnote)
                        .foregroundStyle(late ? .orange : .secondary)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if late {
                    Button("Hide", action: close)
                        .buttonStyle(.bordered)
                } else {
                    ProgressView().frame(width: 46, height: 46)
                }
            }
            .padding(16)
            .background(Color(.secondarySystemGroupedBackground), in: .rect(cornerRadius: 22))
        }
        .accessibilityElement(children: .combine)
    }
}
