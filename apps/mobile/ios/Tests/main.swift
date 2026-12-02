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
assert(Store.filename(suggestedName: "여행 영상", file: file) == "여행 영상.mp4")
assert(Store.filename(suggestedName: "../unsafe.mov", file: file) == "Video.mp4")
print("PASS: canonical HTTPS origin, system cookie selection, shared video naming")
