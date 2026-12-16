import XCTest

/// Screenshots the app with sample calls (the app's debug-only Seed), in the simulator's
/// current appearance: Recents, a waiting call swiped open, what sessions showed you (all of
/// it, an image pinched to zoom, a PDF and a model, which connects to no computer here), what
/// one session showed, from its card, a call's and a waiting call's
/// details, Sessions and a session's details, the connection banner, the banner of a phone
/// that isn't set up, and Ringback's page in the Settings app. Saves each as
/// `<look>-<name>.png` in APP_SCREENS_OUT (run.sh sets it, and APP_SCREENS_LOOK), and prints
/// one line per screen ("APP-SCREENS …") saying whether what it looked for was there.
final class AppScreensUITests: XCTestCase {
    private var out: URL!
    private var look = "light"

    override func setUp() {
        continueAfterFailure = true
        let env = ProcessInfo.processInfo.environment
        out = URL(fileURLWithPath: env["APP_SCREENS_OUT"] ?? NSTemporaryDirectory())
        look = env["APP_SCREENS_LOOK"] ?? "light"
    }

    func testScreens() throws {
        let app = launch("calls")
        note("recents", app.navigationBars["Recents"].waitForExistence(timeout: 10))
        sleep(8)  // a simulator just booted shows a notification of its own over the top for a while
        shot("recents")

        // The gear opens the app's settings; Model for Conversation, the models your Macs offer.
        app.buttons["Settings"].firstMatch.tap()
        note("settings", app.navigationBars["Settings"].waitForExistence(timeout: 5))
        sleep(1)
        shot("settings")
        app.swipeUp()
        sleep(1)
        shot("settings-more")
        app.swipeDown()
        // A row's label also holds its value: "Model for Conversation, Default (Opus 5.5)".
        app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Model for Conversation'")).firstMatch.tap()
        note("model setting", app.navigationBars["Model for Conversation"].waitForExistence(timeout: 5))
        sleep(1)
        shot("model-setting")
        back(in: app)
        sleep(1)
        app.buttons["Close"].firstMatch.tap()
        sleep(1)

        // The waiting call with a question, swiped open to its Claude App action.
        let question = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Question'")).firstMatch
        note("waiting call with a question", question.waitForExistence(timeout: 5))
        question.swipeLeft()
        note("Claude App action", app.buttons["Claude App"].waitForExistence(timeout: 5))
        sleep(1)  // the swipe's animation
        shot("recents-swipe")
        question.swipeRight()
        sleep(1)

        // Details: the rows' ⓘ, in order: the three waiting calls, then the calls.
        let details = app.buttons.matching(identifier: "Details")
        details.element(boundBy: 4).tap()  // the second call: an answered one
        note("call details", app.staticTexts["Incoming Call"].waitForExistence(timeout: 5))
        shot("call-details")
        back(in: app)
        details.element(boundBy: 3).tap()  // the first call: one made from Sessions
        note("outgoing call details", app.staticTexts["Called from Sessions"].waitForExistence(timeout: 5))
        shot("call-details-outgoing")
        back(in: app)
        details.element(boundBy: 0).tap()  // the waiting call with a question
        note("waiting call details", app.staticTexts["Rings"].waitForExistence(timeout: 5))
        shot("waiting-details")
        back(in: app)

        // What sessions showed you: See All, then the image, pinched to zoom.
        app.buttons["See All"].firstMatch.tap()
        note("all that was shown", app.navigationBars["Shown"].waitForExistence(timeout: 5))
        sleep(1)
        shot("shown-all")
        tile("The render after the lighting fix", in: app).tap()
        let image = app.descendants(matching: .any)["shown-image"]
        note("the image", image.waitForExistence(timeout: 5))
        shot("shown-image")
        let unzoomed = image.value as? String ?? ""  // "Zoomed 1.0×", in the simulator's language
        image.pinch(withScale: 3, velocity: 2)
        sleep(1)
        let zoom = image.value as? String ?? ""
        note("pinching zooms it (\(zoom))", zoom != unzoomed && !zoom.isEmpty)
        shot("shown-image-zoomed")
        image.swipeLeft()
        sleep(1)
        note("zoomed, it pans (\(image.value as? String ?? ""))", (image.value as? String) == zoom)
        image.doubleTap()
        sleep(1)
        note("double-tap zooms back out", (image.value as? String) == unzoomed)
        app.buttons["Done"].tap()
        tile("Release plan", in: app).tap()
        sleep(2)
        shot("shown-pdf")
        app.buttons["Done"].tap()
        tile("The bracket", in: app).tap()
        sleep(2)
        shot("shown-model")
        app.buttons["Done"].tap()
        // Text sent to you: notes, with code and a table, and a link alone.
        tile("How to try the fix", in: app).tap()
        note("text", app.staticTexts["Trying the fix"].waitForExistence(timeout: 5))
        sleep(1)
        shot("shown-text")
        app.buttons["Done"].tap()
        tile("The docs preview", in: app).tap()
        note("a link", app.buttons["Open Link"].waitForExistence(timeout: 5))
        shot("shown-link")
        app.buttons["Done"].tap()
        back(in: app)

        app.buttons["Sessions"].firstMatch.tap()
        note("sessions", app.navigationBars["Sessions"].waitForExistence(timeout: 5))
        shot("sessions")
        // Tapped, a card opens what its session showed you: ringback, two things.
        app.buttons.matching(identifier: "Session").element(boundBy: 2).tap()
        note("what a session showed", app.navigationBars["ringback"].waitForExistence(timeout: 5))
        sleep(1)
        shot("session-shown")
        back(in: app)
        // Held, a card offers its details: ringback, with a briefing.
        app.buttons.matching(identifier: "Session").element(boundBy: 2).press(forDuration: 1.2)
        note("session menu", app.buttons["Details"].waitForExistence(timeout: 5))
        shot("session-menu")
        app.buttons["Details"].tap()
        note("session details", app.staticTexts["Latest Briefing"].waitForExistence(timeout: 5)
            || app.staticTexts["LATEST BRIEFING"].exists)
        shot("session-details")
        app.terminate()

        // During a call: its screen, minimised to the pill, an item opened meanwhile, the call
        // brought back over it, and swiped down again.
        let onCall = launch("oncall")
        let minimise = onCall.buttons["Minimise"]
        note("call screen", minimise.waitForExistence(timeout: 10))
        shot("call")
        minimise.tap()
        // The app's pill and, over it, an open item's: the one on top is the one to tap.
        let pills = onCall.buttons.matching(identifier: "Return to the call")
        let pill = pills.firstMatch
        note("minimised, the pill", pill.waitForExistence(timeout: 5))
        sleep(1)
        shot("call-minimised")
        tile("The render after the lighting fix", in: onCall).tap()
        note("an item during the call", onCall.descendants(matching: .any)["shown-image"].waitForExistence(timeout: 5)
            && pill.exists)
        shot("call-shown")
        (pills.allElementsBoundByIndex.last { $0.isHittable } ?? pill).tap()
        note("the call over it", minimise.waitForExistence(timeout: 5))
        shot("call-over-shown")
        onCall.swipeDown(velocity: .fast)
        note("swiped down, the item again", pill.waitForExistence(timeout: 5)
            && onCall.descendants(matching: .any)["shown-image"].exists)
        onCall.buttons["Done"].tap()
        note("closed, the pill stays", pill.waitForExistence(timeout: 5))
        onCall.terminate()

        let problem = launch("problem")
        note("connection banner", problem.buttons["Try Again"].waitForExistence(timeout: 10))
        shot("banner")
        problem.buttons["Sessions"].firstMatch.tap()
        note("connection banner in Sessions", problem.buttons["Try Again"].waitForExistence(timeout: 5))
        shot("sessions-banner")
        problem.terminate()

        let paired = launch("paired")
        note("paired sheet", paired.buttons["Done"].waitForExistence(timeout: 10))
        sleep(1)  // the checkmark's bounce
        shot("paired")
        paired.terminate()

        let speech = launch("speech")
        note("speech banner", speech.staticTexts["Claude can't talk on calls"].waitForExistence(timeout: 10)
            && speech.buttons["1 More Problem"].exists)
        shot("speech-banner")
        speech.buttons["1 More Problem"].tap()
        note("every problem", speech.staticTexts["Microphone is off"].waitForExistence(timeout: 5))
        shot("speech-banner-all")
        speech.terminate()

        let update = launch("update")
        note("update card", update.staticTexts["Update Available"].waitForExistence(timeout: 10) && update.buttons["Update"].exists)
        shot("update")
        update.terminate()
        let updating = launch("updating")
        note("updating, with no Update button", updating.staticTexts["Updating Ringback"].waitForExistence(timeout: 10)
            && !updating.buttons["Update"].exists && !updating.buttons["Not Now"].exists)
        shot("updating")
        updating.terminate()

        let setup = launch("setup")
        let open = setup.buttons["Open Settings"]
        note("set-up banner", open.waitForExistence(timeout: 10))
        shot("setup")
        // Open Settings: the app's settings, where you enter the hub's address.
        open.tap()
        note("settings from the banner", setup.navigationBars["Settings"].waitForExistence(timeout: 5))
        sleep(1)
        shot("setup-settings")
        setup.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Address'")).firstMatch.tap()
        note("hub address", setup.navigationBars["Hub"].waitForExistence(timeout: 5))
        sleep(1)
        shot("setup-hub")
        setup.terminate()
    }

    private func launch(_ seed: String) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-RingbackSeed", seed]
        app.launch()
        return app
    }

    /// What a session showed, by its caption, as a picture in Recents or See All.
    private func tile(_ caption: String, in app: XCUIApplication) -> XCUIElement {
        app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", caption)).firstMatch
    }

    /// Back to the page before: in the navigation bar, or on a simulator whose bar is a rail at
    /// the side (iPhone Duo), there.
    private func back(in app: XCUIApplication) {
        let inBar = app.navigationBars.buttons.element(boundBy: 0)
        if inBar.exists { return inBar.tap() }
        app.buttons.matching(NSPredicate(format: "identifier == 'BackButton' OR label == 'Back'")).firstMatch.tap()
    }

    private func shot(_ name: String) {
        let file = out.appending(path: "\(look)-\(name).png")
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: file)
    }

    private func note(_ what: String, _ found: Bool) {
        print("APP-SCREENS \(look): \(what): \(found ? "shown" : "NOT FOUND")")
    }
}
