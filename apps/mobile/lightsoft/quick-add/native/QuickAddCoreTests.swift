// Run by test.sh; not part of the app target.
import Foundation

final class StubProtocol: URLProtocol {
  nonisolated(unsafe) static var status = 201
  nonisolated(unsafe) static var body = Data()
  nonisolated(unsafe) static var seen: URLRequest?
  nonisolated(unsafe) static var seenBody = Data()

  override class func canInit(with request: URLRequest) -> Bool { true }
  override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
  override func startLoading() {
    StubProtocol.seen = request
    if let stream = request.httpBodyStream {
      stream.open()
      var data = Data()
      var buffer = [UInt8](repeating: 0, count: 4096)
      while stream.hasBytesAvailable {
        let n = stream.read(&buffer, maxLength: buffer.count)
        if n <= 0 { break }
        data.append(buffer, count: n)
      }
      StubProtocol.seenBody = data
    } else {
      StubProtocol.seenBody = request.httpBody ?? Data()
    }
    let response = HTTPURLResponse(
      url: request.url!, statusCode: StubProtocol.status, httpVersion: nil, headerFields: nil)!
    client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
    client?.urlProtocol(self, didLoad: StubProtocol.body)
    client?.urlProtocolDidFinishLoading(self)
  }
  override func stopLoading() {}
}

@main
struct Tests {
  static var failures = 0

  static func check(_ condition: Bool, _ name: String) {
    if condition {
      print("ok   \(name)")
    } else {
      failures += 1
      print("FAIL \(name)")
    }
  }

  static func reader(_ values: [String: String]) -> LighticaSecretReader {
    { values[$0] }
  }

  static func failure(_ run: () async throws -> Void) async -> LighticaQuickAddError? {
    do {
      try await run()
      return nil
    } catch {
      return error as? LighticaQuickAddError
    }
  }

  static func main() async {
    let configuration = URLSessionConfiguration.ephemeral
    configuration.protocolClasses = [StubProtocol.self]
    let session = URLSession(configuration: configuration)

    let config = """
      {"version":1,"apiUrl":"https://api.example.test","workspaces":{"acme":\
      {"projectId":"p1","status":"backlog","assigneeType":"agent","assigneeId":"a1"}}}
      """
    let stored = [
      LighticaQuickAdd.tokenKey: "tok",
      LighticaQuickAdd.workspaceSlugKey: "acme",
      LighticaQuickAdd.configKey: config,
    ]

    // Created with the stored defaults.
    StubProtocol.status = 201
    StubProtocol.body = Data(#"{"identifier":"ACM-7","title":"Buy milk"}"#.utf8)
    let created = try? await LighticaQuickAdd.createIssue(
      title: "  Buy milk ", details: " two litres ", session: session, read: reader(stored))
    check(created == LighticaCreatedIssue(identifier: "ACM-7", title: "Buy milk"), "returns the created issue")
    let request = StubProtocol.seen
    check(request?.url?.absoluteString == "https://api.example.test/api/issues", "posts to /api/issues")
    check(request?.httpMethod == "POST", "uses POST")
    check(request?.value(forHTTPHeaderField: "Authorization") == "Bearer tok", "sends the bearer token")
    check(request?.value(forHTTPHeaderField: "X-Workspace-Slug") == "acme", "scopes to the workspace")
    let sent = (try? JSONSerialization.jsonObject(with: StubProtocol.seenBody)) as? [String: String]
    check(
      sent == [
        "title": "Buy milk", "description": "two litres", "status": "backlog",
        "project_id": "p1", "assignee_type": "agent", "assignee_id": "a1",
      ], "sends trimmed text and the stored defaults")

    // A workspace without stored defaults gets a bare Todo issue.
    var other = stored
    other[LighticaQuickAdd.workspaceSlugKey] = "other"
    _ = try? await LighticaQuickAdd.createIssue(
      title: "Plain", details: nil, session: session, read: reader(other))
    let plain = (try? JSONSerialization.jsonObject(with: StubProtocol.seenBody)) as? [String: String]
    check(plain == ["title": "Plain", "status": "todo"], "falls back to Todo with nothing attached")

    // Proxy headers from the stored document go on the request.
    var proxied = stored
    proxied[LighticaQuickAdd.configKey] = config.replacingOccurrences(
      of: #""workspaces""#, with: #""headers":{"X-Proxy-Id":"abc"},"workspaces""#)
    _ = try? await LighticaQuickAdd.createIssue(
      title: "Plain", details: nil, session: session, read: reader(proxied))
    check(StubProtocol.seen?.value(forHTTPHeaderField: "X-Proxy-Id") == "abc", "sends proxy headers")
    check(
      StubProtocol.seen?.value(forHTTPHeaderField: "Authorization") == "Bearer tok",
      "keeps the bearer token alongside them")

    // A base URL with a path prefix keeps it.
    var prefixed = stored
    prefixed[LighticaQuickAdd.configKey] = config.replacingOccurrences(
      of: "https://api.example.test", with: "https://example.test/base/")
    _ = try? await LighticaQuickAdd.createIssue(
      title: "Plain", details: nil, session: session, read: reader(prefixed))
    check(
      StubProtocol.seen?.url?.absoluteString == "https://example.test/base/api/issues",
      "keeps a base path")

    // Local preconditions.
    var e = await failure {
      _ = try await LighticaQuickAdd.createIssue(title: " ", details: nil, session: session, read: reader(stored))
    }
    check(e == .emptyTitle, "rejects an empty title")
    e = await failure {
      _ = try await LighticaQuickAdd.createIssue(
        title: "x", details: nil, session: session,
        read: reader(stored.filter { $0.key != LighticaQuickAdd.tokenKey }))
    }
    check(e == .signedOut, "reports signed out")
    e = await failure {
      _ = try await LighticaQuickAdd.createIssue(
        title: "x", details: nil, session: session,
        read: reader(stored.filter { $0.key != LighticaQuickAdd.workspaceSlugKey }))
    }
    check(e == .noWorkspace, "reports a missing workspace")
    e = await failure {
      _ = try await LighticaQuickAdd.createIssue(
        title: "x", details: nil, session: session,
        read: reader(stored.filter { $0.key != LighticaQuickAdd.configKey }))
    }
    check(e == .notConfigured, "reports missing configuration")
    e = await failure {
      _ = try await LighticaQuickAdd.createIssue(
        title: "x", details: nil, session: session, read: { _ in throw LighticaQuickAddError.locked })
    }
    check(e == .locked, "reports a locked keychain")

    // Server responses.
    StubProtocol.status = 401
    StubProtocol.body = Data(#"{"error":"unauthorized"}"#.utf8)
    e = await failure {
      _ = try await LighticaQuickAdd.createIssue(title: "x", details: nil, session: session, read: reader(stored))
    }
    check(e == .sessionExpired, "maps 401 to an expired session")
    StubProtocol.status = 400
    StubProtocol.body = Data(#"{"error":"project not found"}"#.utf8)
    e = await failure {
      _ = try await LighticaQuickAdd.createIssue(title: "x", details: nil, session: session, read: reader(stored))
    }
    check(e == .rejected(status: 400, message: "project not found"), "surfaces the server's reason")
    StubProtocol.status = 502
    StubProtocol.body = Data("<html>".utf8)
    e = await failure {
      _ = try await LighticaQuickAdd.createIssue(title: "x", details: nil, session: session, read: reader(stored))
    }
    check(e == .rejected(status: 502, message: ""), "tolerates a non-JSON error body")

    // Link to the new-issue screen.
    check(
      LighticaQuickAdd.newTaskURL(scheme: "dev.example.app", slug: "acme")?.absoluteString
        == "dev.example.app://acme/new-issue?quick_add=1",
      "links to the new-issue screen of the workspace")
    check(LighticaQuickAdd.newTaskURL(scheme: "dev.example.app", slug: nil) == nil, "no link when signed out")
    check(LighticaQuickAdd.newTaskURL(scheme: "dev.example.app", slug: "") == nil, "no link for an empty slug")

    if failures > 0 {
      print("\(failures) failed")
      exit(1)
    }
    print("all passed")
  }
}
