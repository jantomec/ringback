import Foundation

/// The app's settings are in the app (SettingsSheet, from the gear): the hub's address, work
/// hours, the model for conversation, interruption sensitivity, the background filter and
/// On-device voice. Until 2026-12-09 all but the model were in the Settings app; they're kept
/// under the same keys, so values carry over. Their defaults are registered at launch.
enum AppSettings {
    private static let migratedKey = "settingsMigrated"

    static func register() {
        UserDefaults.standard.register(defaults: [
            WorkHours.onKey: false,
            WorkHours.fromKey: WorkHours.defaultFrom,
            WorkHours.toKey: WorkHours.defaultTo,
            AudioLink.sensitivityKey: AudioLink.defaultSensitivity,
            AudioLink.backgroundFilterOnKey: true,
            AudioLink.backgroundFilterKey: AudioLink.defaultBackgroundFilter,
            OnDeviceVoice.key: false,
        ])
        migrate()
    }

    /// Once, what the app's own settings screen kept, as the Settings app shows it: work hours
    /// on its 15-minute steps (the app's time pickers took any minute), and the hub's
    /// address as you'd type it, rather than as a URL.
    private static func migrate() {
        let defaults = UserDefaults.standard
        guard defaults.integer(forKey: migratedKey) < 1 else { return }
        for key in [WorkHours.fromKey, WorkHours.toKey] {
            if let time = defaults.string(forKey: key), let step = WorkHours.quarter(time), step != time {
                defaults.set(step, forKey: key)
            }
        }
        if defaults.string(forKey: Switchboard.urlKey)?.contains("://") == true, let host = Switchboard.displayHost {
            defaults.set(host, forKey: Switchboard.urlKey)
        }
        defaults.set(1, forKey: migratedKey)
    }
}
