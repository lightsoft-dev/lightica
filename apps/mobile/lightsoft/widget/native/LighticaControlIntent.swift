// Shared by the app and the widget extension (LIGH-1550).
import AppIntents
import Foundation
#if !LIGHTICA_WIDGET
import UIKit
#endif

enum LighticaWidgetLink {
  static let path = "new-task"

  static var newTask: URL? {
    #if LIGHTICA_WIDGET
    // The extension has its own bundle ID. The plugin supplies the app's.
    let scheme = Bundle.main.object(forInfoDictionaryKey: "LighticaAppURLScheme") as? String
    #else
    let scheme = Bundle.main.bundleIdentifier
    #endif
    guard let scheme, !scheme.isEmpty else { return nil }
    return URL(string: "\(scheme)://\(path)")
  }
}

@available(iOS 18.0, *)
enum LighticaDestination: String, AppEnum {
  case newTask

  static let typeDisplayRepresentation: TypeDisplayRepresentation = "Screen"
  static let caseDisplayRepresentations: [Self: DisplayRepresentation] = [.newTask: "Add Task"]
}

@available(iOS 18.0, *)
struct LighticaControlIntent: OpenIntent {
  static let title: LocalizedStringResource = "Add Task"
  static let authenticationPolicy: IntentAuthenticationPolicy = .requiresLocalDeviceAuthentication
  // The existing Add Task shortcut is the user-facing action in Shortcuts.
  static let isDiscoverable = false

  @Parameter(title: "Screen", default: .newTask)
  var target: LighticaDestination

  #if !LIGHTICA_WIDGET
  // OpenIntent foregrounds the app. Only the app can open its custom URL
  // scheme, which Expo Router handles for both cold and warm starts.
  @MainActor
  func perform() async throws -> some IntentResult {
    if let url = LighticaWidgetLink.newTask {
      _ = await UIApplication.shared.open(url)
    }
    return .result()
  }
  #endif
}
