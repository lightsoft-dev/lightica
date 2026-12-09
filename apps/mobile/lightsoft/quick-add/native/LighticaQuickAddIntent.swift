// Lightsoft fork (LIGH-834): the "Add task" action in the Shortcuts app and
// Siri. It runs in the app's process in the background, without opening the
// app. Compiled into the app target by ../plugin.js. Copy is Korean, the
// language of the team this build is for.
import AppIntents
import Foundation

struct LighticaQuickAddFailure: Error, CustomLocalizedStringResourceConvertible {
  let message: String
  var localizedStringResource: LocalizedStringResource { "\(message)" }
}

struct LighticaAddTaskIntent: AppIntent {
  static var title: LocalizedStringResource = "할 일 추가"
  static var description = IntentDescription(
    "앱을 열지 않고 이슈를 만듭니다. 프로젝트, 상태, 담당자는 앱의 설정 > Quick add에서 고른 기본값을 따릅니다."
  )
  static var openAppWhenRun = false

  @Parameter(title: "제목", requestValueDialog: "어떤 할 일을 추가할까요?")
  var taskTitle: String

  @Parameter(title: "내용")
  var details: String?

  static var parameterSummary: some ParameterSummary {
    Summary("\(\.$taskTitle) 추가") {
      \.$details
    }
  }

  func perform() async throws -> some IntentResult & ReturnsValue<String> & ProvidesDialog {
    do {
      let issue = try await LighticaQuickAdd.createIssue(title: taskTitle, details: details)
      let label = issue.identifier.isEmpty ? issue.title : "\(issue.identifier) \(issue.title)"
      return .result(value: issue.identifier, dialog: "추가했습니다: \(label)")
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
        "\(.applicationName)에 할 일 추가",
        "\(.applicationName) 할 일 추가",
        "Add a task in \(.applicationName)",
      ],
      shortTitle: "할 일 추가",
      systemImageName: "plus.circle"
    )
  }
}
