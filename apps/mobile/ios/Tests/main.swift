import Foundation

let origin = try Origin(" HTTPS://EXAMPLE.COM:443/ ")
assert(origin.url.absoluteString == "https://example.com")
assert(origin.matches(URL(string: "https://example.com:443/api/spaces?folder=1")))
assert(!origin.matches(URL(string: "https://example.com:9443/api/spaces")))
assert(!origin.matches(URL(string: "https://files.example.com/api/spaces")))
assert(!origin.matches(URL(string: "http://example.com/api/spaces")))
for invalid in ["http://localhost", "https://user@example.com", "https://example.com/base",
                "https://example.com?query=1", "https://example.com/#fragment", "https://"] {
    do {
        _ = try Origin(invalid)
        fatalError("Unsafe origin accepted")
    } catch MobileError.invalidOrigin {}
}

let portOrigin = try Origin("https://example.com:7443")
let credentials = Credentials(origin: portOrigin, account: Account(id: 1, username: "test"),
                              access: "dummy-access", refresh: "dummy-refresh",
                              accessExpires: Date().addingTimeInterval(600))
let endpoint = "/api/spaces/1/files/upload-sessions"
let cookie = try UploadCookies.accessCookie(credentials, for: endpoint)
let jar = URLSessionConfiguration.ephemeral.httpCookieStorage!
jar.setCookie(cookie)
assert(jar.cookies(for: portOrigin.endpoint(endpoint))?.map(\.name) == [Credentials.accessName])
for address in [
    "https://example.com:9443" + endpoint, "https://sub.example.com:7443" + endpoint,
    "https://elsewhere.invalid:7443" + endpoint, "http://example.com:7443" + endpoint,
    "https://example.com:7443/api/spaces/1/browse",
] {
    assert(jar.cookies(for: URL(string: address)!)?.isEmpty != false)
}
let file = URL(fileURLWithPath: "/private/movie.mp4")
assert(Store.filename(suggestedName: "여행 영상", file: file, fallbackName: "Video", fallbackExtension: "mov") == "여행 영상.mp4")
assert(Store.filename(suggestedName: "../unsafe.mov", file: file, fallbackName: "Video", fallbackExtension: "mov") == "Video.mp4")
let extensionless = URL(fileURLWithPath: "/private/document")
assert(Store.filename(suggestedName: nil, file: extensionless, fallbackName: "Photo", fallbackExtension: "png") == "Photo.png")
assert(Store.filename(suggestedName: "보관", file: extensionless, fallbackName: "File", fallbackExtension: nil) == "보관")
print("PASS: canonical HTTPS origin, system cookie selection, shared file naming")

func expectError(_ expected: MobileError, _ operation: () throws -> Void) throws {
    do {
        try operation()
        fatalError("Expected \(expected)")
    } catch let error as MobileError {
        precondition(error == expected, "Expected \(expected), got \(error)")
    }
}

func response(_ status: Int, path: String = "/api/auth/refresh", headers: [String: String] = [:]) -> HTTPURLResponse {
    HTTPURLResponse(url: portOrigin.endpoint(path), statusCode: status, httpVersion: "HTTP/1.1", headerFields: headers)!
}

let cookieDate = DateFormatter()
cookieDate.locale = Locale(identifier: "en_US_POSIX")
cookieDate.timeZone = TimeZone(secondsFromGMT: 0)
cookieDate.dateFormat = "EEE, dd MMM yyyy HH:mm:ss 'GMT'"
let accessExpiry = cookieDate.string(from: Date().addingTimeInterval(900))
let refreshExpiry = cookieDate.string(from: Date().addingTimeInterval(604_800))
let accessCookie = "cohesion_access_token=access; Path=/; Expires=\(accessExpiry); HttpOnly; Secure; SameSite=Lax"
let refreshCookie = "cohesion_refresh_token=refresh; Path=/api/auth; Expires=\(refreshExpiry); HttpOnly; Secure; SameSite=Lax"
let clearingCookie = "cohesion_refresh_token=; Path=/api/auth/refresh; Expires=Thu, 01 Jan 1970 00:00:00 GMT; Max-Age=0; HttpOnly; Secure; SameSite=Lax"
let expiredCookie = "cohesion_refresh_token=expired; Path=/api/auth/refresh; Expires=Thu, 01 Jan 1970 00:00:00 GMT; HttpOnly; Secure"
let identity = Data(#"{"user":{"id":1,"username":"test"}}"#.utf8)
let setCookies = [accessCookie, refreshCookie, clearingCookie]
for path in ["/api/auth/login", "/api/auth/refresh"] {
    for cookies in [setCookies, Array(setCookies.reversed()), [expiredCookie, refreshCookie, accessCookie]] {
        let headers = ["Set-Cookie": cookies.joined(separator: ", ")]
        let decoded = try Credentials.decode(origin: portOrigin, response: response(200, path: path, headers: headers), data: identity)
        precondition(decoded.account == credentials.account && decoded.access == "access" && decoded.refresh == "refresh")
        precondition(decoded.accessExpires.map { $0 > Date() } == true)
    }
}
try expectError(.authentication) {
    let headers = ["Set-Cookie": [accessCookie, expiredCookie, clearingCookie].joined(separator: ", ")]
    _ = try Credentials.decode(origin: portOrigin, response: response(200, headers: headers), data: identity)
}
print("PASS: v0.15.2 login and refresh cookies in both header orders; expired and clearing cookies rejected")

let now = Date(timeIntervalSince1970: 1_445_412_420)
let retryAt = now.addingTimeInterval(60)
let loginPath = "/api/auth/login"
let uploadResponse = { (status: Int) in response(status, path: endpoint) }
precondition(Server.responseError(response(401)) == .authentication)
precondition(Server.responseError(response(429, path: loginPath, headers: ["Retry-After": " 60 "]), now: now) == .rateLimited(retryAt: retryAt))
precondition(Server.responseError(response(429, path: loginPath, headers: ["retry-after": "Wed, 21 Oct 2015 07:28:00 GMT"]), now: now) == .rateLimited(retryAt: retryAt))
precondition(Server.responseError(response(429, headers: ["Retry-After": "Wed, 21 Oct 2015 07:26:00 GMT"]), now: now) == .rateLimited(retryAt: now))
for header in [[:], ["Retry-After": "later"], ["Retry-After": "-5"]] {
    precondition(Server.responseError(response(429, path: loginPath, headers: header), now: now) == .rateLimited(retryAt: nil))
}
precondition(MobileError.rateLimited(retryAt: nil).localizedDescription.contains("요청이 너무 많습니다"))
precondition(MobileError.quotaExceeded.localizedDescription.contains("저장 공간 한도"))

let space = Space(id: 1, name: "Test", canWrite: true)
func makeJob(filename: String = "test.bin") -> Job {
    Job(draft: Draft(id: UUID(), filename: filename, size: 20), credentials: credentials, space: space, path: "")
}

var job = makeJob()
job.sessionId = "current"
job.offset = 10
job.finishAttempted = false
let beforePublish = job
precondition(UploadEngine.responseFailure(uploadResponse(401), action: .chunk, job: &job) == .refreshAuthentication)
job.failures = 3
precondition(UploadEngine.responseFailure(uploadResponse(401), action: .chunk, job: &job) == .stop(.authentication))
precondition(UploadEngine.responseFailure(uploadResponse(507), action: .chunk, job: &job) == .stop(.quotaExceeded))
precondition(UploadEngine.responseFailure(uploadResponse(503), action: .inspect, job: &job) == .retry())
precondition(UploadEngine.responseFailure(uploadResponse(409), action: .chunk, job: &job) == .retry())
precondition(UploadEngine.responseFailure(uploadResponse(409), action: .finish, job: &job) == .stop(.http(409)))
let limited = response(429, path: endpoint, headers: ["Retry-After": "60"])
precondition(UploadEngine.responseFailure(limited, action: .chunk, job: &job, now: now) == .retry(after: retryAt, exhausted: .rateLimited(retryAt: retryAt)))
precondition(UploadEngine.responseFailure(uploadResponse(429), action: .finish, job: &job) == .retry(exhausted: .rateLimited(retryAt: nil)))
precondition(UploadEngine.earliestBeginDate(delay: 5, retryNotBefore: retryAt, now: now) == retryAt)
precondition(UploadEngine.earliestBeginDate(delay: 5, retryNotBefore: now, now: now) == now.addingTimeInterval(5))
precondition(UploadEngine.earliestBeginDate(delay: 0, retryNotBefore: retryAt, now: now) == retryAt)
precondition(UploadEngine.earliestBeginDate(delay: 0, retryNotBefore: nil, now: now) == nil)
print("PASS: 401 authentication mapping, 507 quota stop, and 429 Retry-After parsing and scheduling")

for action: Job.Action in [.inspect, .chunk] {
    job = beforePublish
    precondition(UploadEngine.responseFailure(uploadResponse(404), action: action, job: &job) == .stop(.uploadSessionReset))
    precondition(job.sessionId == nil && job.offset == 0)
    precondition(UploadEngine.responseFailure(uploadResponse(404), action: .create, job: &job) == .stop(.http(404)))
}
job = beforePublish
job.offset = job.size
precondition(UploadEngine.responseFailure(uploadResponse(404), action: .finish, job: &job) == .stop(.expiredSession))
precondition(job.sessionId == "current" && job.offset == job.size)
job.finishAttempted = true
job = try JSONDecoder().decode(Job.self, from: JSONEncoder().encode(job))
precondition(UploadEngine.responseFailure(uploadResponse(404), action: .inspect, job: &job) == .stop(.expiredSession))
precondition(job.sessionId == "current" && job.offset == job.size)
job.finishAttempted = nil
job = try JSONDecoder().decode(Job.self, from: JSONEncoder().encode(job))
precondition(UploadEngine.responseFailure(uploadResponse(404), action: .inspect, job: &job) == .stop(.expiredSession))
precondition(job.sessionId == "current" && job.offset == job.size)
print("PASS: pre-publish 404 resets session and offset; finish and receipt rechecks preserve both")

func testStore() throws {
    let files = FileManager.default
    let root = files.temporaryDirectory.appendingPathComponent("cohesion-ios-tests-\(UUID().uuidString)", isDirectory: true)
    try files.createDirectory(at: root, withIntermediateDirectories: false)
    defer { try? files.removeItem(at: root) }

    var paused = makeJob(filename: "paused.bin")
    paused.status = .paused
    paused.offset = 5
    paused.authenticationRequired = true
    let queued = makeJob(filename: "queued.bin")
    let pausedFolder = try Store.folder(paused.id, in: root)
    let queuedFolder = try Store.folder(queued.id, in: root)
    try files.createDirectory(at: pausedFolder, withIntermediateDirectories: false)
    try files.createDirectory(at: queuedFolder, withIntermediateDirectories: false)
    let staged = pausedFolder.appendingPathComponent("source")
    let body = pausedFolder.appendingPathComponent("request-1")
    let bytes = Data(repeating: 42, count: 20)
    try bytes.write(to: staged)
    try bytes.write(to: body)
    try bytes.write(to: queuedFolder.appendingPathComponent("source"))

    let journal = root.appendingPathComponent("batch-test.json")
    var original = paused
    original.status = .queued
    original.offset = 0
    try JSONEncoder().encode([original, queued]).write(to: journal)
    try Store.exclusive(in: root) { try Store.save(paused, in: root) }

    let restored = try Store.jobs(in: root)
    precondition(restored.contains(paused) && restored.contains(queued) && restored.count == 2)
    precondition(!files.fileExists(atPath: journal.path))
    precondition(queued.canResumeAfterSignIn && paused.canResumeAfterSignIn)
    var legacyPaused = paused
    legacyPaused.authenticationRequired = nil
    legacyPaused.message = MobileError.http(401).localizedDescription
    precondition(legacyPaused.canResumeAfterSignIn)
    legacyPaused.message = MobileError.quotaExceeded.localizedDescription
    precondition(!legacyPaused.canResumeAfterSignIn && legacyPaused.canDelete)
    try Store.exclusive(in: root) {
        try Store.requireIdleTransfers(in: root) { $0.belongs(to: credentials) }
    }
    let renamedAccount = Credentials(origin: portOrigin, account: Account(id: credentials.account.id, username: "renamed"),
                                     access: "new-access", refresh: "new-refresh", accessExpires: nil)
    precondition(paused.belongs(to: renamedAccount))

    var active = queued
    active.status = .transferring
    active.pending = Job.Pending(action: .create, task: 1, end: 0, body: nil)
    try Store.exclusive(in: root) { try Store.save(active, in: root) }
    try expectError(.busy) { try Store.exclusive(in: root) { try Store.requireIdleTransfers(in: root) { $0.belongs(to: credentials) } } }
    try expectError(.busy) { try Store.deleteJob(active.id, in: root) }

    // Deletion also replays a leftover journal so it cannot recreate the deleted job on the next poll.
    try JSONEncoder().encode([original, queued]).write(to: journal)
    try Store.deleteJob(paused.id, in: root)
    let manifest = try Store.manifest(paused.id, in: root)
    precondition(!files.fileExists(atPath: manifest.path) && !files.fileExists(atPath: staged.path) && !files.fileExists(atPath: body.path))
    let remaining = try Store.jobs(in: root)
    precondition(remaining == [active])

    var blocked = active
    blocked.status = .paused
    blocked.redirectBlocked = true
    blocked.pending = nil
    let legacySource = queuedFolder.appendingPathComponent("video")
    try files.removeItem(at: queuedFolder.appendingPathComponent("source"))
    try bytes.write(to: legacySource)
    try Store.exclusive(in: root) { try Store.save(blocked, in: root) }
    try Store.deleteJob(blocked.id, in: root)
    precondition(!files.fileExists(atPath: legacySource.path))
}
try testStore()
print("PASS: batch replay retains progress, queued and paused jobs allow logout, and deletion reclaims staged files")

UploadEngine.workQueue.addOperations([BlockOperation {
    let uploads = BackgroundUploads()
    let id = UUID()
    let first = uploads.engine(id)
    precondition(uploads.engine(id) === first)
    first.invalidate {
        precondition(first.invalidated)
        let replacement = uploads.engine(id)
        precondition(replacement !== first && !replacement.invalidated)
    }
    let replacement = uploads.engine(id)
    first.urlSession(URLSession.shared, didBecomeInvalidWithError: URLError(.networkConnectionLost))
    precondition(uploads.engine(id) === replacement)
    first.invalidate { fatalError("An engine should be invalidated only once") }
    replacement.urlSession(URLSession.shared, didBecomeInvalidWithError: nil)
    precondition(replacement.invalidated && uploads.engine(id) !== replacement)
}], waitUntilFinished: true)
print("PASS: synchronous engine eviction and late invalidation callback isolation")
