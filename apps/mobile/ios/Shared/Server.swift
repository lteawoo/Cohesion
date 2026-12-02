import Foundation
import Security

enum MobileError: LocalizedError, Equatable {
    case invalidOrigin, storage, authentication, invalidLogin, invalidResponse, originChanged
    case http(Int), rateLimited(retryAt: Date?), quotaExceeded
    case fileUnavailable, invalidOffset, expiredSession, uploadSessionReset, retryLimit, busy

    var errorDescription: String? {
        switch self {
        case .invalidOrigin: return "HTTPS 서버 주소를 입력하세요. 경로와 로그인 정보는 제외하세요."
        case .storage: return "공유 저장소를 열 수 없습니다."
        case .authentication: return "이 전송을 시작한 서버에 해당 계정으로 로그인하세요."
        case .invalidLogin: return "아이디와 비밀번호를 확인하세요."
        case .invalidResponse: return "서버 응답을 확인할 수 없습니다."
        case .originChanged: return "요청이 지정한 서버 주소에서 벗어났습니다."
        case .http(let status): return "서버 요청이 실패했습니다 (HTTP \(status))."
        case .rateLimited(let retryAt):
            if let retryAt, retryAt > Date() {
                return "요청이 너무 많습니다. \(retryAt.formatted(date: .abbreviated, time: .shortened)) 이후에 다시 시도하세요."
            }
            return "요청이 너무 많습니다. 잠시 후 다시 시도하세요."
        case .quotaExceeded: return "스페이스의 저장 공간 한도를 초과했습니다. 공간을 확보한 뒤 다시 시도하세요."
        case .fileUnavailable: return "공유된 파일을 읽을 수 없습니다."
        case .invalidOffset: return "서버가 확인한 전송 위치가 올바르지 않습니다."
        case .expiredSession: return "서버 전송 세션 또는 완료 기록이 만료됐습니다. 원래 대상 폴더에서 파일을 확인하세요."
        case .uploadSessionReset: return "서버 전송 세션이 만료됐습니다. ‘전송 다시 확인’을 누르면 처음부터 다시 전송합니다."
        case .retryLimit: return "연결을 확인한 뒤 ‘전송 다시 확인’을 선택하세요."
        case .busy: return "시스템에서 이미 전송을 처리하고 있습니다."
        }
    }
}

struct Origin: Codable, Equatable, Sendable {
    let url: URL

    init(_ address: String) throws {
        guard var parts = URLComponents(string: address.trimmingCharacters(in: .whitespacesAndNewlines)),
              parts.scheme?.lowercased() == "https",
              let host = parts.host, !host.isEmpty,
              parts.user == nil, parts.password == nil,
              parts.query == nil, parts.fragment == nil,
              parts.percentEncodedPath.isEmpty || parts.percentEncodedPath == "/",
              parts.port.map({ (1...65535).contains($0) }) ?? true else {
            throw MobileError.invalidOrigin
        }
        parts.scheme = "https"
        parts.host = host.lowercased()
        if parts.port == 443 { parts.port = nil }
        parts.path = ""
        guard let url = parts.url else { throw MobileError.invalidOrigin }
        self.url = url
    }

    func matches(_ candidate: URL?) -> Bool {
        guard let candidate,
              var parts = URLComponents(url: candidate, resolvingAgainstBaseURL: false),
              parts.user == nil, parts.password == nil else { return false }
        parts.path = ""
        parts.query = nil
        parts.fragment = nil
        guard let raw = parts.string else { return false }
        return (try? Origin(raw)) == self
    }

    func endpoint(_ path: String, query: [URLQueryItem] = []) -> URL {
        var parts = URLComponents(url: url, resolvingAgainstBaseURL: false)!
        parts.path = path
        parts.queryItems = query.isEmpty ? nil : query
        return parts.url!
    }
}

struct Account: Codable, Equatable, Sendable {
    let id: Int64
    let username: String
}

struct Credentials: Codable, Sendable {
    static let accessName = "cohesion_access_token"
    static let refreshName = "cohesion_refresh_token"

    let origin: Origin
    let account: Account
    let access: String
    let refresh: String
    let accessExpires: Date?

    var accessNeedsRefresh: Bool {
        accessExpires.map { $0.timeIntervalSinceNow < 60 } ?? false
    }

    func belongs(to origin: Origin, account: Account) -> Bool {
        self.origin == origin && self.account.id == account.id
    }

    static func decode(origin: Origin, response: HTTPURLResponse, data: Data) throws -> Self {
        struct Identity: Decodable { let user: Account }
        guard let url = response.url, origin.matches(url) else { throw MobileError.originChanged }
        let headers = response.allHeaderFields.reduce(into: [String: String]()) { result, item in
            if let name = item.key as? String, let value = item.value as? String {
                result[name] = value
            }
        }
        let now = Date()
        let cookies = HTTPCookie.cookies(withResponseHeaderFields: headers, for: url).filter {
            !$0.value.isEmpty && ($0.expiresDate.map { $0 > now } ?? true)
        }
        guard let access = cookies.first(where: { $0.name == accessName }),
              let refresh = cookies.first(where: { $0.name == refreshName }),
              access.isSecure, refresh.isSecure else { throw MobileError.authentication }
        return try Self(origin: origin, account: JSONDecoder().decode(Identity.self, from: data).user,
                        access: access.value, refresh: refresh.value, accessExpires: access.expiresDate)
    }

    func cookieHeader(refreshing: Bool = false) -> String {
        refreshing ? "\(Self.refreshName)=\(refresh)" : "\(Self.accessName)=\(access)"
    }
}

enum Vault {
    private static var query: [String: Any] {
        let group = Bundle.main.object(forInfoDictionaryKey: "CohesionKeychainGroup") as? String ?? ""
        return [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: "io.cohesion.mobile.session",
            kSecAttrAccount as String: "active",
            kSecAttrAccessGroup as String: group,
        ]
    }

    static func read() throws -> Credentials {
        var lookup = query
        lookup[kSecReturnData as String] = true
        lookup[kSecMatchLimit as String] = kSecMatchLimitOne
        var value: CFTypeRef?
        guard SecItemCopyMatching(lookup as CFDictionary, &value) == errSecSuccess,
              let data = value as? Data else { throw MobileError.authentication }
        return try JSONDecoder().decode(Credentials.self, from: data)
    }

    static func save(_ credentials: Credentials) throws {
        let fields: [String: Any] = [
            kSecValueData as String: try JSONEncoder().encode(credentials),
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
        ]
        let status = SecItemUpdate(query as CFDictionary, fields as CFDictionary)
        if status == errSecSuccess { return }
        guard status == errSecItemNotFound,
              SecItemAdd(query.merging(fields) { _, replacement in replacement } as CFDictionary, nil) == errSecSuccess else {
            throw MobileError.storage
        }
    }

    static func remove() {
        SecItemDelete(query as CFDictionary)
    }
}

enum UploadCookies {
    static var storage: HTTPCookieStorage { .sharedCookieStorage(forGroupContainerIdentifier: Store.group) }

    static func install(_ credentials: Credentials, for endpoint: String) throws {
        storage.setCookie(try accessCookie(credentials, for: endpoint))
    }

    static func accessCookie(_ credentials: Credentials, for endpoint: String) throws -> HTTPCookie {
        let origin = credentials.origin.url
        var properties: [HTTPCookiePropertyKey: Any] = [
            .originURL: origin.absoluteString,
            .name: Credentials.accessName,
            .value: credentials.access,
            .path: endpoint,
            .secure: "TRUE",
            .port: String(origin.port ?? 443),
        ]
        if let expires = credentials.accessExpires { properties[.expires] = expires }
        guard let cookie = HTTPCookie(properties: properties) else { throw MobileError.authentication }
        return cookie
    }

    static func remove() {
        for cookie in storage.cookies ?? [] where cookie.name == Credentials.accessName {
            storage.deleteCookie(cookie)
        }
    }
}

private final class NoRedirect: NSObject, URLSessionTaskDelegate {
    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void) {
        completionHandler(nil)
    }
}

struct Space: Decodable, Identifiable {
    let id: Int64
    let name: String
    let canWrite: Bool

    enum CodingKeys: String, CodingKey {
        case id
        case name = "space_name"
        case canWrite = "can_write_files"
    }
}

struct Folder: Decodable, Identifiable {
    let name: String
    let path: String
    let isDir: Bool
    var id: String { path }
}

enum Server {
    private static let client: URLSession = {
        let config = URLSessionConfiguration.ephemeral
        config.httpCookieStorage = nil
        config.httpShouldSetCookies = false
        config.timeoutIntervalForRequest = 15
        return URLSession(configuration: config, delegate: NoRedirect(), delegateQueue: nil)
    }()

    static func request(_ origin: Origin, _ endpoint: String, method: String = "GET",
                        query: [URLQueryItem] = [], cookie: String? = nil) -> URLRequest {
        var request = URLRequest(url: origin.endpoint(endpoint, query: query))
        request.httpMethod = method
        request.httpShouldHandleCookies = false
        request.setValue(cookie, forHTTPHeaderField: "Cookie")
        return request
    }

    static func responseError(_ response: HTTPURLResponse, now: Date = Date()) -> MobileError? {
        switch response.statusCode {
        case 200...299: return nil
        case 401: return .authentication
        case 429: return .rateLimited(retryAt: retryAfter(response.value(forHTTPHeaderField: "Retry-After"), now: now))
        case 507: return .quotaExceeded
        default: return .http(response.statusCode)
        }
    }

    private static func retryAfter(_ value: String?, now: Date) -> Date? {
        guard let value = value?.trimmingCharacters(in: .whitespacesAndNewlines), !value.isEmpty else { return nil }
        if value.utf8.allSatisfy({ (48...57).contains($0) }), let seconds = UInt64(value) {
            return now.addingTimeInterval(TimeInterval(seconds))
        }
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.timeZone = TimeZone(secondsFromGMT: 0)
        for format in ["EEE, dd MMM yyyy HH:mm:ss 'GMT'", "EEEE, dd-MMM-yy HH:mm:ss 'GMT'", "EEE MMM d HH:mm:ss yyyy"] {
            formatter.dateFormat = format
            if let date = formatter.date(from: value) { return max(now, date) }
        }
        return nil
    }

    private static func send(_ origin: Origin, _ request: URLRequest) async throws -> (Data, HTTPURLResponse) {
        guard origin.matches(request.url) else { throw MobileError.originChanged }
        let (data, response) = try await client.data(for: request)
        guard let http = response as? HTTPURLResponse else { throw MobileError.invalidResponse }
        guard origin.matches(http.url) else { throw MobileError.originChanged }
        if let error = responseError(http) { throw error }
        return (data, http)
    }

    static func login(origin: Origin, username: String, password: String) async throws -> Credentials {
        var request = request(origin, "/api/auth/login", method: "POST")
        request.httpBody = try JSONEncoder().encode(["username": username, "password": password])
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        let data: Data
        let response: HTTPURLResponse
        do {
            (data, response) = try await send(origin, request)
        } catch MobileError.authentication {
            throw MobileError.invalidLogin
        }
        let credentials = try Credentials.decode(origin: origin, response: response, data: data)
        try Store.exclusive {
            try Store.requireIdleTransfers { $0.origin == credentials.origin && !$0.belongs(to: credentials) }
            if let prior = try? Vault.read(), !prior.belongs(to: credentials.origin, account: credentials.account) {
                try Store.requireIdleAccount(prior)
                UploadCookies.remove()
            }
            try Vault.save(credentials)
        }
        return credentials
    }

    static func refresh(_ previous: Credentials) async throws -> Credentials {
        let request = request(previous.origin, "/api/auth/refresh", method: "POST",
                              cookie: previous.cookieHeader(refreshing: true))
        let data: Data
        let response: HTTPURLResponse
        do {
            (data, response) = try await send(previous.origin, request)
        } catch MobileError.authentication {
            return try acceptRefresh(nil, previous: previous)
        }
        let refreshed = try Credentials.decode(origin: previous.origin, response: response, data: data)
        return try acceptRefresh(refreshed, previous: previous)
    }

    private static func acceptRefresh(_ refreshed: Credentials?, previous: Credentials) throws -> Credentials {
        try Store.exclusive {
            let current = try Vault.read()
            guard current.belongs(to: previous.origin, account: previous.account) else { throw MobileError.authentication }
            // A reply for an older token must not replace or delete a newer login.
            if current.refresh != previous.refresh || current.access != previous.access { return current }
            guard let refreshed else {
                Vault.remove()
                UploadCookies.remove()
                throw MobileError.authentication
            }
            guard refreshed.belongs(to: current.origin, account: current.account) else { throw MobileError.authentication }
            try Vault.save(refreshed)
            return refreshed
        }
    }

    static func get<T: Decodable>(_ endpoint: String, query: [URLQueryItem] = [],
                                 account: Credentials) async throws -> T {
        let saved = try Vault.read()
        guard saved.belongs(to: account.origin, account: account.account) else {
            throw MobileError.authentication
        }
        let initial = saved.accessNeedsRefresh ? try await refresh(saved) : saved
        func fetch(_ credentials: Credentials) async throws -> T {
            let urlRequest = request(credentials.origin, endpoint, query: query, cookie: credentials.cookieHeader())
            let (data, _) = try await send(credentials.origin, urlRequest)
            return try JSONDecoder().decode(T.self, from: data)
        }
        do {
            return try await fetch(initial)
        } catch MobileError.authentication {
            return try await fetch(try await refresh(initial))
        }
    }
}
