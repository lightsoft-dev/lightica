// Lightsoft fork (LIGH-834): the app's actions for the Shortcuts app, Siri
// and Spotlight. Compiled into the app target by ../plugin.js.
//
// - "Add Task" opens the app's new-issue screen with the quick-add defaults
//   filled in. It is the App Shortcut, so Spotlight, Siri and the Shortcuts
//   gallery offer it.
// - "Quick Add Task" creates the issue in the background without opening the
//   app. It takes the title as a parameter, for shortcuts and automations that
//   pass text in.
//
// Source strings are English; ko.lproj translates the labels and gives Siri
// Korean phrases. The system only offers an App Shortcut (Spotlight, the
// Shortcuts app's list, Siri) in languages that have an AppShortcuts.strings,
// so a language missing there hides the shortcut on devices set to it. The
// actions keep their English names in every language.
import AppIntents
import Foundation
import UIKit

struct LighticaQuickAddFailure: Error, CustomLocalizedStringResourceConvertible {
  let message: String
  var localizedStringResource: LocalizedStringResource { "\(message)" }
}

struct LighticaNewTaskIntent: AppIntent {
  static var title: LocalizedStringResource = "Add Task"
  static var description = IntentDescription(
    "Opens the new task screen with the project, status and assignee from Settings > Quick add in the app."
  )
  static var openAppWhenRun = true

  // The system has brought the app to the foreground by now. Opening the link
  // goes through the app's normal deep-link handling, which keeps the URL for
  // the router even if the JS side is still starting.
  @MainActor
  func perform() async throws -> some IntentResult {
    if let url = LighticaQuickAdd.newTaskURL() {
      _ = await UIApplication.shared.open(url)
    }
    return .result()
  }
}

struct LighticaAddTaskIntent: AppIntent {
  static var title: LocalizedStringResource = "Quick Add Task"
  static var description = IntentDescription(
    "Creates an issue without opening the app. The project, status and assignee come from Settings > Quick add in the app."
  )
  static var openAppWhenRun = false

  @Parameter(title: "Title", requestValueDialog: "What task should be added?")
  var taskTitle: String

  @Parameter(title: "Details")
  var details: String?

  static var parameterSummary: some ParameterSummary {
    Summary("Add \(\.$taskTitle)") {
      \.$details
    }
  }

  func perform() async throws -> some IntentResult & ReturnsValue<String> & ProvidesDialog {
    do {
      let issue = try await LighticaQuickAdd.createIssue(title: taskTitle, details: details)
      let label = issue.identifier.isEmpty ? issue.title : "\(issue.identifier) \(issue.title)"
      let done = LighticaQuickAdd.prefersKorean ? "추가했습니다: \(label)" : "Added: \(label)"
      return .result(value: issue.identifier, dialog: "\(done)")
    } catch let error as LighticaQuickAddError {
      throw LighticaQuickAddFailure(message: error.message)
    }
  }
}

struct LighticaShortcuts: AppShortcutsProvider {
  static var appShortcuts: [AppShortcut] {
    AppShortcut(
      intent: LighticaNewTaskIntent(),
      phrases: [
        "Add a task in \(.applicationName)",
        "Add task to \(.applicationName)",
        "\(.applicationName) add task",
      ],
      shortTitle: "Add Task",
      systemImageName: "plus.circle"
    )
  }
}
