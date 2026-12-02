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

    static func exclusive<T>(in root: URL? = nil, _ operation: () throws -> T) throws -> T {
        let file = try (root ?? directory()).appendingPathComponent("session.lock")
        let fd = open(file.path, O_CREAT | O_RDWR, S_IRUSR | S_IWUSR)
        guard fd >= 0 else { throw MobileError.storage }
        defer { close(fd) }
        guard flock(fd, LOCK_EX) == 0 else { throw MobileError.storage }
        defer { flock(fd, LOCK_UN) }
        return try operation()
    }

    static func folder(_ id: UUID, in root: URL? = nil) throws -> URL {
        try (root ?? directory()).appendingPathComponent(id.uuidString, isDirectory: true)
    }

    static func stage(url: URL, suggestedName: String?, fallbackName: String, fallbackExtension: String?) throws -> Draft {
        guard url.isFileURL else { throw MobileError.fileUnavailable }
        let accessed = url.startAccessingSecurityScopedResource()
        defer { if accessed { url.stopAccessingSecurityScopedResource() } }
        guard try url.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile == true else {
            throw MobileError.fileUnavailable
        }

        let id = UUID()
        let dir = try folder(id)
        let files = FileManager.default
        try files.createDirectory(at: dir, withIntermediateDirectories: false,
                                  attributes: [.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication])
        let source = dir.appendingPathComponent("source")
        do {
            try files.copyItem(at: url, to: source)
            try files.setAttributes([.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication], ofItemAtPath: source.path)
            let values = try source.resourceValues(forKeys: [.isRegularFileKey, .fileSizeKey])
            guard values.isRegularFile == true, let size = values.fileSize else { throw MobileError.fileUnavailable }
            return Draft(id: id, filename: filename(suggestedName: suggestedName, file: url,
                                                    fallbackName: fallbackName, fallbackExtension: fallbackExtension),
                         size: Int64(size))
        } catch {
            try? files.removeItem(at: dir)
            throw error
        }
    }

    static func filename(suggestedName: String?, file: URL, fallbackName: String, fallbackExtension: String?) -> String {
        let extensionName = file.pathExtension.isEmpty ? fallbackExtension : file.pathExtension
        let trimmed = suggestedName?.trimmingCharacters(in: .whitespacesAndNewlines)
        let name: String
        if let trimmed, !trimmed.isEmpty, !trimmed.hasPrefix("."),
           !trimmed.contains(where: { $0 == "/" || $0 == "\\" || $0 == "\0" }) {
            name = trimmed
        } else {
            name = fallbackName
        }
        if (name as NSString).pathExtension.isEmpty, let extensionName { return "\(name).\(extensionName)" }
        return name
    }

    static func source(in dir: URL) -> URL {
        let file = dir.appendingPathComponent("source")
        if FileManager.default.fileExists(atPath: file.path) { return file }
        return dir.appendingPathComponent("video")
    }

    static func manifest(_ id: UUID, in root: URL? = nil) throws -> URL {
        try folder(id, in: root).appendingPathComponent("job.json")
    }

    // The caller holds the store lock when saving manifests.
    static func save(_ job: Job, in root: URL? = nil) throws {
        try JSONEncoder().encode(job).write(to: manifest(job.id, in: root),
                                            options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
    }

    static func register(_ proposed: [Job]) throws -> [Job] {
        let root = try directory()
        return try exclusive(in: root) {
            try restoreCommittedBatches(in: root)
            let newJobs = try proposed.filter { item in
                _ = try item.credentials()
                if FileManager.default.fileExists(atPath: try manifest(item.id, in: root).path) {
                    let existing = try read(item.id, in: root)
                    guard existing.origin == item.origin, existing.account.id == item.account.id,
                          existing.spaceId == item.spaceId, existing.path == item.path else {
                        throw MobileError.busy
                    }
                    return false
                }
                let dir = try folder(item.id, in: root)
                guard FileManager.default.fileExists(atPath: source(in: dir).path) else {
                    throw MobileError.fileUnavailable
                }
                return true
            }
            if !newJobs.isEmpty {
                let journal = root.appendingPathComponent("batch-\(UUID().uuidString).json")
                try JSONEncoder().encode(newJobs).write(to: journal, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
                try materialize(journal, in: root)
            }
            return try proposed.map { try read($0.id, in: root) }
        }
    }

    private static func restoreCommittedBatches(in root: URL) throws {
        let files = try FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: nil)
        for journal in files where journal.lastPathComponent.hasPrefix("batch-") && journal.pathExtension == "json" {
            try materialize(journal, in: root)
        }
    }

    private static func materialize(_ journal: URL, in root: URL) throws {
        let jobs = try JSONDecoder().decode([Job].self, from: Data(contentsOf: journal))
        for job in jobs where !FileManager.default.fileExists(atPath: try manifest(job.id, in: root).path) {
            try save(job, in: root)
        }
        try FileManager.default.removeItem(at: journal)
    }

    static func requireIdleAccount(_ credentials: Credentials) throws {
        try requireIdleTransfers { $0.belongs(to: credentials) }
    }

    // Authentication changes call this under the store lock.
    static func requireIdleTransfers(in root: URL? = nil, matching account: (Job) -> Bool) throws {
        let root = try root ?? directory()
        if try jobsLocked(in: root).contains(where: { $0.status == .transferring && $0.pending != nil && account($0) }) {
            throw MobileError.busy
        }
    }

    static func read(_ id: UUID, in root: URL? = nil) throws -> Job {
        try JSONDecoder().decode(Job.self, from: Data(contentsOf: manifest(id, in: root)))
    }

    static func jobs(in root: URL? = nil) throws -> [Job] {
        let root = try root ?? directory()
        return try exclusive(in: root) { try jobsLocked(in: root) }
    }

    private static func jobsLocked(in root: URL) throws -> [Job] {
        try restoreCommittedBatches(in: root)
        return try FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: nil)
            .compactMap { UUID(uuidString: $0.lastPathComponent) }
            .compactMap { try? read($0, in: root) }
            .sorted { $0.created > $1.created }
    }

    static func deleteJob(_ id: UUID, in root: URL? = nil) throws {
        let root = try root ?? directory()
        try exclusive(in: root) {
            try restoreCommittedBatches(in: root)
            guard try read(id, in: root).canDelete else { throw MobileError.busy }
            try FileManager.default.removeItem(at: folder(id, in: root))
        }
    }

    static func deleteDraft(_ id: UUID) {
        guard let root = try? directory() else { return }
        try? exclusive(in: root) {
            try restoreCommittedBatches(in: root)
            let dir = try folder(id, in: root)
            if !FileManager.default.fileExists(atPath: dir.appendingPathComponent("job.json").path) {
                try FileManager.default.removeItem(at: dir)
            }
        }
    }

    static func cleanAbandonedFiles() throws {
        let root = try directory()
        try exclusive(in: root) {
            try restoreCommittedBatches(in: root)
            let cutoff = Date().addingTimeInterval(-24 * 60 * 60)
            let fs = FileManager.default
            let contents = try fs.contentsOfDirectory(at: root, includingPropertiesForKeys: [.contentModificationDateKey])
            for dir in contents {
                guard let id = UUID(uuidString: dir.lastPathComponent) else { continue }
                let manifestExists = fs.fileExists(atPath: dir.appendingPathComponent("job.json").path)
                if !manifestExists, isOlder(dir, than: cutoff) {
                    try? fs.removeItem(at: dir)
                } else if let job = try? read(id, in: root) {
                    if job.completed { try? fs.removeItem(at: source(in: dir)) }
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

struct Draft: Identifiable, Sendable {
    let id: UUID
    let filename: String
    let size: Int64
}

struct Job: Codable, Equatable, Identifiable, Sendable {
    enum Status: String, Codable { case queued, transferring, paused, uploaded, skipped }
    enum Action: String, Codable { case create, inspect, chunk, finish }

    struct Pending: Codable, Equatable, Sendable {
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
    var authenticationRequired: Bool?
    var finishAttempted: Bool?
    var retryNotBefore: Date?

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
    var canDelete: Bool { !completed && pending == nil && (status == .paused || redirectBlocked) }
    var canResumeAfterSignIn: Bool {
        guard !redirectBlocked else { return false }
        if status == .queued { return true }
        guard status == .paused else { return false }
        return authenticationRequired == true || message == MobileError.authentication.localizedDescription ||
            message == MobileError.http(401).localizedDescription
    }
    var mayHavePublished: Bool {
        // Earlier manifests did not record finish attempts after clearing the pending task.
        finishAttempted ?? (pending?.action == .finish || (sessionId != nil && offset == size))
    }

    func belongs(to credentials: Credentials) -> Bool {
        credentials.belongs(to: origin, account: account)
    }

    func credentials() throws -> Credentials {
        let current = try Vault.read()
        guard belongs(to: current) else { throw MobileError.authentication }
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
