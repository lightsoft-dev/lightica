// Lightsoft fork (LIGH-834): creates an issue from the Shortcuts action without
// starting the JS runtime. Foundation and Security only, so `test.sh` can
// compile and run it on macOS; the App Intents surface is in
// LighticaQuickAddIntent.swift.
//
// Everything is read from the Keychain items the app already writes through
// expo-secure-store: the session token, the last open workspace, and the
// defaults document described in ../config.ts.
import Foundation
import Security

enum LighticaQuickAddError: Error, Equatable {
  case signedOut
  case locked
  case noWorkspace
  case notConfigured
  case emptyTitle
  case sessionExpired
  case rejected(status: Int, message: String)
  case unreachable(String)

  /// Shown by Shortcuts when the action fails, in Korean or English.
  var message: String {
    let ko = LighticaQuickAdd.prefersKorean
    switch self {
    case .signedOut:
      return ko ? "로그인되어 있지 않습니다. 앱을 열어 로그인해 주세요." : "Not signed in. Open the app and sign in."
    case .locked:
      return ko ? "iPhone 잠금을 해제한 뒤 다시 실행해 주세요." : "Unlock your iPhone and run this again."
    case .noWorkspace:
      return ko ? "워크스페이스를 찾지 못했습니다. 앱을 한 번 열어 주세요." : "No workspace found. Open the app once."
    case .notConfigured:
      return ko ? "빠른 추가 설정이 없습니다. 앱을 한 번 열어 주세요." : "Quick add is not set up. Open the app once."
    case .emptyTitle:
      return ko ? "제목이 비어 있습니다." : "The title is empty."
    case .sessionExpired:
      return ko ? "로그인이 만료되었습니다. 앱을 열어 다시 로그인해 주세요." : "Your session expired. Open the app and sign in again."
    case .rejected(let status, let message):
      if message.isEmpty {
        return ko ? "서버가 요청을 거부했습니다 (\(status))." : "The server rejected the request (\(status))."
      }
      return ko ? "추가하지 못했습니다: \(message)" : "Could not add the task: \(message)"
    case .unreachable(let detail):
      return ko ? "서버에 연결하지 못했습니다. \(detail)" : "Could not reach the server. \(detail)"
    }
  }
}

struct LighticaQuickAddDefaults: Decodable, Equatable {
  var projectId: String?
  var status: String?
  var assigneeType: String?
  var assigneeId: String?
}

struct LighticaQuickAddConfig: Decodable {
  var apiUrl: String
  var headers: [String: String]?
  var workspaces: [String: LighticaQuickAddDefaults]
}

struct LighticaCreatedIssue: Equatable {
  var identifier: String
  var title: String
}

/// Reads one stored value; nil when absent.
typealias LighticaSecretReader = (String) throws -> String?

enum LighticaQuickAdd {
  static let tokenKey = "multica_token"
  static let workspaceSlugKey = "multica_current_workspace_slug"
  static let configKey = "lightica_quick_add"

  static var prefersKorean: Bool {
    Locale.preferredLanguages.first?.hasPrefix("ko") ?? false
  }

  /// Query parameter that tells the new-issue screen to start from the
  /// quick-add defaults (`lightsoft/quick-add/draft-preset.ts`).
  static let newTaskParam = "quick_add"

  /// The link that opens the app's new-issue screen in the given workspace.
  /// The scheme is the bundle identifier, which Expo registers for every build,
  /// so the link cannot open another installed variant of the app. Nil without
  /// a workspace (signed out): the app then just opens.
  static func newTaskURL(scheme: String, slug: String?) -> URL? {
    guard let slug, !slug.isEmpty else { return nil }
    var components = URLComponents()
    components.scheme = scheme
    components.host = slug
    components.path = "/new-issue"
    components.queryItems = [URLQueryItem(name: newTaskParam, value: "1")]
    return components.url
  }

  static func newTaskURL(read: LighticaSecretReader = LighticaQuickAdd.keychainValue) -> URL? {
    guard let scheme = Bundle.main.bundleIdentifier else { return nil }
    return newTaskURL(scheme: scheme, slug: (try? read(workspaceSlugKey)) ?? nil)
  }

  /// expo-secure-store keeps each value as a generic password whose account is
  /// the key. Current versions use the first service; the bare one is where
  /// older versions wrote.
  static let keychainServices = ["app:no-auth", "app"]

  static func keychainValue(_ key: String) throws -> String? {
    for service in keychainServices {
      let query: [String: Any] = [
        kSecClass as String: kSecClassGenericPassword,
        kSecAttrService as String: service,
        kSecAttrAccount as String: Data(key.utf8),
        kSecMatchLimit as String: kSecMatchLimitOne,
        kSecReturnData as String: true,
      ]
      var item: CFTypeRef?
      let status = SecItemCopyMatching(query as CFDictionary, &item)
      if status == errSecSuccess, let data = item as? Data {
        return String(data: data, encoding: .utf8)
      }
      if status == errSecInteractionNotAllowed { throw LighticaQuickAddError.locked }
    }
    return nil
  }

  static func makeRequest(
    title: String,
    details: String?,
    read: LighticaSecretReader
  ) throws -> URLRequest {
    let trimmedTitle = title.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !trimmedTitle.isEmpty else { throw LighticaQuickAddError.emptyTitle }
    guard let token = try read(tokenKey), !token.isEmpty else { throw LighticaQuickAddError.signedOut }
    guard let slug = try read(workspaceSlugKey), !slug.isEmpty else {
      throw LighticaQuickAddError.noWorkspace
    }
    guard
      let json = try read(configKey),
      let config = try? JSONDecoder().decode(LighticaQuickAddConfig.self, from: Data(json.utf8)),
      let base = URL(string: config.apiUrl), base.scheme != nil
    else { throw LighticaQuickAddError.notConfigured }

    // A workspace the app has not seeded yet still gets a plain Todo issue.
    let defaults = config.workspaces[slug] ?? LighticaQuickAddDefaults()
    var body: [String: Any] = [
      "title": trimmedTitle,
      "status": defaults.status ?? "todo",
    ]
    if let details = details?.trimmingCharacters(in: .whitespacesAndNewlines), !details.isEmpty {
      body["description"] = details
    }
    if let projectId = defaults.projectId { body["project_id"] = projectId }
    if let type = defaults.assigneeType, let id = defaults.assigneeId {
      body["assignee_type"] = type
      body["assignee_id"] = id
    }

    var request = URLRequest(url: base.appendingPathComponent("api/issues"))
    request.httpMethod = "POST"
    request.timeoutInterval = 30
    request.httpBody = try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])
    request.setValue("application/json", forHTTPHeaderField: "Content-Type")
    request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
    request.setValue(slug, forHTTPHeaderField: "X-Workspace-Slug")
    request.setValue("mobile", forHTTPHeaderField: "X-Client-Platform")
    request.setValue("ios", forHTTPHeaderField: "X-Client-OS")
    // Whatever the server's access proxy requires (see ../../edge-access.ts).
    for (name, value) in config.headers ?? [:] {
      request.setValue(value, forHTTPHeaderField: name)
    }
    return request
  }

  static func parseResponse(status: Int, data: Data, title: String) throws -> LighticaCreatedIssue {
    let object = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any]
    if status == 401 { throw LighticaQuickAddError.sessionExpired }
    guard (200..<300).contains(status) else {
      throw LighticaQuickAddError.rejected(status: status, message: object?["error"] as? String ?? "")
    }
    return LighticaCreatedIssue(
      identifier: object?["identifier"] as? String ?? "",
      title: object?["title"] as? String ?? title
    )
  }

  static func createIssue(
    title: String,
    details: String?,
    session: URLSession = .shared,
    read: LighticaSecretReader = LighticaQuickAdd.keychainValue
  ) async throws -> LighticaCreatedIssue {
    let request = try makeRequest(title: title, details: details, read: read)
    let data: Data
    let response: URLResponse
    do {
      (data, response) = try await session.data(for: request)
    } catch {
      throw LighticaQuickAddError.unreachable(error.localizedDescription)
    }
    let status = (response as? HTTPURLResponse)?.statusCode ?? 0
    return try parseResponse(status: status, data: data, title: title)
  }
}
