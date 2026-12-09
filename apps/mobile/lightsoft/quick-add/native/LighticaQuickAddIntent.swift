// Lightsoft fork (LIGH-834): the "Add task" action in the Shortcuts app and
// Siri. It runs in the app's process in the background, without opening the
// app. Compiled into the app target by ../plugin.js.
//
// Source strings are English; ko.lproj translates the labels and gives Siri
// Korean phrases. The system only offers an App Shortcut (Spotlight, the
// Shortcuts app's list, Siri) in languages that have an AppShortcuts.strings,
// so a language missing there hides the shortcut on devices set to it. The
// action keeps its English name in every language.
import AppIntents
import Foundation

struct LighticaQuickAddFailure: Error, CustomLocalizedStringResourceConvertible {
  let message: String
  var localizedStringResource: LocalizedStringResource { "\(message)" }
}

struct LighticaAddTaskIntent: AppIntent {
  static var title: LocalizedStringResource = "Add Task"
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
      intent: LighticaAddTaskIntent(),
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
