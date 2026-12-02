import Foundation

enum Store {
    static let group = "group.io.cohesion.mobile"

    static func directory() throws -> URL {
        guard var root = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: group)?
            .appendingPathComponent("Uploads", isDirectory: true) else { throw MobileError.storage }
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true,
                                                attributes: [.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication])
        var attributes = URLResourceValues()
        attributes.isExcludedFromBackup = true
        try root.setResourceValues(attributes)
        return root
    }

    static func exclusive<T>(_ operation: () throws -> T) throws -> T {
        let file = try directory().appendingPathComponent("session.lock")
        let fd = open(file.path, O_CREAT | O_RDWR, S_IRUSR | S_IWUSR)
        guard fd >= 0 else { throw MobileError.storage }
        defer { close(fd) }
        guard flock(fd, LOCK_EX) == 0 else { throw MobileError.storage }
        defer { flock(fd, LOCK_UN) }
        return try operation()
    }

    static func folder(_ id: UUID) throws -> URL {
        try directory().appendingPathComponent(id.uuidString, isDirectory: true)
    }

    static func stage(url: URL, suggestedName: String?) throws -> Draft {
        let accessed = url.startAccessingSecurityScopedResource()
        defer { if accessed { url.stopAccessingSecurityScopedResource() } }

        let id = UUID()
        let dir = try folder(id)
        let files = FileManager.default
        try files.createDirectory(at: dir, withIntermediateDirectories: false,
                                  attributes: [.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication])
        let source = dir.appendingPathComponent("video")
        do {
            try files.copyItem(at: url, to: source)
            try files.setAttributes([.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication], ofItemAtPath: source.path)
            let values = try source.resourceValues(forKeys: [.isRegularFileKey, .fileSizeKey])
            guard values.isRegularFile == true, let size = values.fileSize, size > 0 else { throw MobileError.fileUnavailable }
            return Draft(id: id, filename: filename(suggestedName: suggestedName, file: url), size: Int64(size))
        } catch {
            try? files.removeItem(at: dir)
            throw error
        }
    }

    static func filename(suggestedName: String?, file: URL) -> String {
        let extensionName = file.pathExtension.isEmpty ? "mov" : file.pathExtension
        guard let name = suggestedName?.trimmingCharacters(in: .whitespacesAndNewlines), !name.isEmpty,
              !name.hasPrefix("."), !name.contains(where: { $0 == "/" || $0 == "\\" || $0 == "\0" }) else {
            return "Video.\(extensionName)"
        }
        return (name as NSString).pathExtension.isEmpty ? "\(name).\(extensionName)" : name
    }

    static func manifest(_ id: UUID) throws -> URL {
        try folder(id).appendingPathComponent("job.json")
    }

    static func save(_ job: Job) throws {
        try JSONEncoder().encode(job).write(to: manifest(job.id), options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
    }

    static func register(_ proposed: Job) throws -> Job {
        try exclusive {
            _ = try proposed.credentials()
            let path = try manifest(proposed.id)
            if FileManager.default.fileExists(atPath: path.path) {
                let existing = try read(proposed.id)
                guard existing.origin == proposed.origin, existing.account == proposed.account,
                      existing.spaceId == proposed.spaceId, existing.path == proposed.path else {
                    throw MobileError.busy
                }
                return existing
            }
            try save(proposed)
            return proposed
        }
    }

    static func requireIdleAccount(_ credentials: Credentials) throws {
        if try jobs().contains(where: {
            $0.origin == credentials.origin && $0.account == credentials.account &&
            ($0.status == .queued || $0.status == .transferring)
        }) {
            throw MobileError.busy
        }
    }

    static func read(_ id: UUID) throws -> Job {
        try JSONDecoder().decode(Job.self, from: Data(contentsOf: manifest(id)))
    }

    static func jobs() throws -> [Job] {
        try FileManager.default.contentsOfDirectory(at: directory(), includingPropertiesForKeys: nil)
            .compactMap { UUID(uuidString: $0.lastPathComponent) }
            .compactMap { try? read($0) }
            .sorted { $0.created > $1.created }
    }

    static func deleteDraft(_ id: UUID) {
        guard let dir = try? folder(id), !FileManager.default.fileExists(atPath: dir.appendingPathComponent("job.json").path) else { return }
        try? FileManager.default.removeItem(at: dir)
    }

    static func cleanAbandonedFiles() throws {
        try exclusive {
            let cutoff = Date().addingTimeInterval(-24 * 60 * 60)
            let fs = FileManager.default
            let contents = try fs.contentsOfDirectory(at: directory(), includingPropertiesForKeys: [.contentModificationDateKey])
            for dir in contents {
                guard let id = UUID(uuidString: dir.lastPathComponent) else { continue }
                let manifestExists = fs.fileExists(atPath: dir.appendingPathComponent("job.json").path)
                if !manifestExists, isOlder(dir, than: cutoff) {
                    try? fs.removeItem(at: dir)
                } else if let job = try? read(id) {
                    if job.completed { try? fs.removeItem(at: dir.appendingPathComponent("video")) }
                    let files = (try? fs.contentsOfDirectory(at: dir, includingPropertiesForKeys: [.contentModificationDateKey])) ?? []
                    for file in files where file.lastPathComponent.hasPrefix("request-") &&
                        file.lastPathComponent != job.pending?.body && isOlder(file, than: cutoff) {
                        try? fs.removeItem(at: file)
                    }
                }
            }
        }
    }

    private static func isOlder(_ url: URL, than date: Date) -> Bool {
        guard let modified = try? url.resourceValues(forKeys: [.contentModificationDateKey]).contentModificationDate else {
            return false
        }
        return modified < date
    }
}

struct Draft: Sendable {
    let id: UUID
    let filename: String
    let size: Int64
}

struct Job: Codable, Identifiable, Sendable {
    enum Status: String, Codable { case queued, transferring, paused, uploaded, skipped }
    enum Action: String, Codable { case create, inspect, chunk, finish }

    struct Pending: Codable, Sendable {
        let action: Action
        let task: Int
        let end: Int64
        let body: String?
    }

    let id: UUID
    let filename: String
    let size: Int64
    let created: Date
    let origin: Origin
    let account: Account
    let spaceId: Int64
    let spaceName: String
    let path: String
    var status: Status = .queued
    var sessionId: String?
    var offset: Int64 = 0
    var pending: Pending?
    var failures = 0
    var redirectBlocked = false
    var message: String?
    var publishedName: String?

    init(draft: Draft, credentials: Credentials, space: Space, path: String) {
        id = draft.id
        filename = draft.filename
        size = draft.size
        created = Date()
        origin = credentials.origin
        account = credentials.account
        spaceId = space.id
        spaceName = space.name
        self.path = path
    }

    var endpoint: String { "/api/spaces/\(spaceId)/files/upload-sessions" }
    var completed: Bool { status == .uploaded || status == .skipped }

    func credentials() throws -> Credentials {
        let current = try Vault.read()
        guard origin == current.origin, account == current.account else { throw MobileError.authentication }
        return current
    }
}

struct UploadResponse: Decodable {
    enum Status: String, Decodable { case active, uploaded, skipped }

    let id: String?
    let status: Status
    let filename: String?
    let offset: Int64
}

struct CreateUpload: Encodable {
    let path: String
    let filename: String
    let size: Int64
    let conflictPolicy = "rename"

    init(_ job: Job) {
        path = job.path
        filename = job.filename
        size = job.size
    }
}
