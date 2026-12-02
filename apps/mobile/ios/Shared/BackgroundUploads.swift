import Foundation

final class BackgroundUploads: @unchecked Sendable {
    static let shared = BackgroundUploads()
    private static let prefix = "io.cohesion.mobile.upload."
    private var engines: [UUID: UploadEngine] = [:]

    // Cache access and engine callbacks share the same serial operation queue.
    func engine(_ id: UUID) -> UploadEngine {
        if let engine = engines[id] { return engine }
        let engine = UploadEngine(id: id, identifier: Self.prefix + id.uuidString) { [weak self] engine in
            guard let self else { return }
            if self.engines[id] === engine { self.engines.removeValue(forKey: id) }
        }
        engines[id] = engine
        return engine
    }

    func start(_ id: UUID) async throws {
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            UploadEngine.workQueue.addOperation {
                self.start(id) { continuation.resume(with: $0) }
            }
        }
    }

    private func start(_ id: UUID, retryOnInvalidation: Bool = true, completion: @escaping (Result<Void, Error>) -> Void) {
        do {
            let job = try Store.read(id)
            guard !job.completed else { completion(.success(())); return }
            engine(id).start(job, completion: completion) {
                guard retryOnInvalidation else { completion(.failure(MobileError.busy)); return }
                self.start(id, retryOnInvalidation: false, completion: completion)
            }
        } catch {
            completion(.failure(error))
        }
    }

    func reconnect(identifier: String, completion: @escaping () -> Void) {
        guard identifier.hasPrefix(Self.prefix),
              let id = UUID(uuidString: String(identifier.dropFirst(Self.prefix.count))) else {
            completion()
            return
        }
        UploadEngine.workQueue.addOperation {
            self.engine(id).reconnect(completion: completion)
        }
    }
}

final class UploadEngine: NSObject, URLSessionDataDelegate, URLSessionDownloadDelegate, @unchecked Sendable {
    private static let chunkSize: Int64 = 4 * 1024 * 1024
    static let workQueue: OperationQueue = {
        let queue = OperationQueue()
        queue.maxConcurrentOperationCount = 1
        return queue
    }()
    private let id: UUID
    private let identifier: String
    private let onInvalidation: (UploadEngine) -> Void
    private let queue = UploadEngine.workQueue
    private var responseBodies: [Int: Data] = [:]
    private var overflowed = Set<Int>()
    private var completions: [() -> Void] = []
    private var finishedEvents = false
    private var refreshing = false
    private var starting = false
    private(set) var invalidated = false

    private lazy var session: URLSession = {
        let config = URLSessionConfiguration.background(withIdentifier: identifier)
        config.sharedContainerIdentifier = Store.group
        config.sessionSendsLaunchEvents = true
        config.isDiscretionary = false
        config.httpCookieStorage = UploadCookies.storage
        config.httpCookieAcceptPolicy = .never
        config.urlCredentialStorage = nil
        config.timeoutIntervalForResource = 24 * 60 * 60
        return URLSession(configuration: config, delegate: self, delegateQueue: queue)
    }()

    init(id: UUID, identifier: String, onInvalidation: @escaping (UploadEngine) -> Void) {
        self.id = id
        self.identifier = identifier
        self.onInvalidation = onInvalidation
        super.init()
    }

    func start(_ saved: Job, completion: @escaping (Result<Void, Error>) -> Void, ifInvalidated restart: @escaping () -> Void) {
        guard !starting, !refreshing else { completion(.failure(MobileError.busy)); return }
        starting = true
        session.getAllTasks { tasks in
            self.queue.addOperation {
                self.starting = false
                guard !self.invalidated else { restart(); return }
                var job = saved
                do {
                    if let task = tasks.first(where: { $0.taskIdentifier == saved.pending?.task }) {
                        guard task.state == .suspended else { throw MobileError.busy }
                        try Store.exclusive {
                            try self.requireCurrent(saved)
                            do {
                                try UploadCookies.install(saved.credentials(), for: saved.endpoint)
                            } catch {
                                task.cancel()
                                throw error
                            }
                            task.resume()
                        }
                        completion(.success(()))
                        return
                    }
                    guard tasks.allSatisfy({ $0.state == .suspended }) else { throw MobileError.busy }
                    tasks.forEach { $0.cancel() }
                    job.finishAttempted = saved.mayHavePublished
                    job.pending = nil
                    job.failures = 0
                    try self.continueUpload(job, replacing: saved, action: job.sessionId == nil ? .create : .inspect,
                                            onScheduled: completion)
                } catch MobileError.busy {
                    completion(.failure(MobileError.busy))
                } catch {
                    self.pause(job, error, replacing: saved)
                    completion(.failure(error))
                }
            }
        }
    }

    func reconnect(completion: @escaping () -> Void) {
        completions.append(completion)
        _ = session
        deliverCompletions()
    }

    private func deliverCompletions() {
        guard finishedEvents, !refreshing, !completions.isEmpty else { return }
        let callbacks = completions
        completions.removeAll()
        finishedEvents = false
        DispatchQueue.main.async { callbacks.forEach { $0() } }
    }

    func urlSessionDidFinishEvents(forBackgroundURLSession session: URLSession) {
        finishedEvents = true
        deliverCompletions()
    }

    func urlSession(_ session: URLSession, didBecomeInvalidWithError error: Error?) {
        invalidate {
            if let error, (error as? URLError)?.code != .backgroundSessionInUseByAnotherProcess,
               let job = try? Store.read(id), !job.completed {
                pause(job, error, replacing: job)
            }
        }
        finishedEvents = true
        deliverCompletions()
    }

    func invalidate(finishing finish: () -> Void) {
        guard !invalidated else { return }
        invalidated = true
        onInvalidation(self)
        finish()
    }

    private func finish() {
        invalidate { session.finishTasksAndInvalidate() }
    }

    func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive data: Data) {
        let key = dataTask.taskIdentifier
        guard !overflowed.contains(key) else { return }
        if (responseBodies[key]?.count ?? 0) + data.count > 64 * 1024 {
            responseBodies.removeValue(forKey: key)
            overflowed.insert(key)
            dataTask.cancel()
            return
        }
        responseBodies[key, default: Data()].append(data)
    }

    func urlSession(_ session: URLSession, downloadTask: URLSessionDownloadTask, didFinishDownloadingTo location: URL) {
        let maximum = 64 * 1024
        let size = try? location.resourceValues(forKeys: [.fileSizeKey]).fileSize
        guard let size, size <= maximum, let bytes = try? Data(contentsOf: location) else {
            overflowed.insert(downloadTask.taskIdentifier)
            return
        }
        responseBodies[downloadTask.taskIdentifier] = bytes
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        guard !invalidated else { return }
        let key = task.taskIdentifier
        let data = responseBodies.removeValue(forKey: key) ?? Data()
        let tooLarge = overflowed.remove(key) != nil
        guard var saved = try? Store.read(id), let pending = saved.pending, pending.task == key else { return }
        var job = saved
        job.finishAttempted = saved.mayHavePublished
        job.pending = nil
        do {
            if let error, !tooLarge {
                if canRetry(error) { try recover(job, replacing: saved, action: pending.action); return }
                throw error
            }
            guard let response = task.response as? HTTPURLResponse else { throw MobileError.invalidResponse }
            // Background URLSession follows redirects itself. Accept state from this origin only.
            guard job.origin.matches(response.url), job.origin.matches(task.currentRequest?.url) else {
                job.redirectBlocked = true
                throw MobileError.originChanged
            }
            switch Self.responseFailure(response, action: pending.action, job: &job) {
            case .refreshAuthentication:
                job.failures += 1
                try recoverAuthentication(job, replacing: saved, action: job.sessionId == nil ? .create : .inspect)
            case .retry(let retryAt, let exhausted):
                if let retryAt { job.retryNotBefore = max(job.retryNotBefore ?? retryAt, retryAt) }
                try recover(job, replacing: saved, action: pending.action, exhausted: exhausted)
            case .stop(let error):
                throw error
            case nil:
                guard !tooLarge else { throw MobileError.invalidResponse }
                let result = try JSONDecoder().decode(UploadResponse.self, from: data)
                try confirm(result, job: &job, replacing: &saved, pending: pending)
            }
        } catch MobileError.busy {
            // A newer manifest already owns the next step.
        } catch {
            pause(job, error, replacing: saved)
        }
    }

    enum ResponseFailure: Equatable {
        case refreshAuthentication
        case retry(after: Date? = nil, exhausted: MobileError = .retryLimit)
        case stop(MobileError)
    }

    static func responseFailure(_ response: HTTPURLResponse, action: Job.Action, job: inout Job,
                                now: Date = Date()) -> ResponseFailure? {
        guard let error = Server.responseError(response, now: now) else { return nil }
        switch error {
        case .authentication where job.failures < 3:
            return .refreshAuthentication
        case .rateLimited(let retryAt):
            return .retry(after: retryAt, exhausted: error)
        case .http(408), .http(500...599):
            return .retry()
        case .http(409) where action == .chunk:
            return .retry()
        case .http(404) where job.sessionId != nil:
            if action == .finish || job.mayHavePublished { return .stop(.expiredSession) }
            job.sessionId = nil
            job.offset = 0
            return .stop(.uploadSessionReset)
        default:
            return .stop(error)
        }
    }

    private func confirm(_ result: UploadResponse, job: inout Job, replacing saved: inout Job,
                         pending: Job.Pending) throws {
        if let sessionId = job.sessionId, result.id != sessionId { throw MobileError.invalidResponse }
        job.retryNotBefore = nil
        switch result.status {
        case .active:
            guard let id = result.id, !id.isEmpty, result.offset >= 0, result.offset <= job.size,
                  pending.action != .finish,
                  pending.action != .chunk || result.offset == pending.end else { throw MobileError.invalidOffset }
            if result.offset > job.offset { job.failures = 0 }
            job.sessionId = id
            job.offset = result.offset
            try commit(job, replacing: saved)
            saved = job
            try continueUpload(job, replacing: saved, action: job.offset == job.size ? .finish : .chunk)
        case .uploaded, .skipped:
            job.status = result.status == .uploaded ? .uploaded : .skipped
            job.publishedName = result.filename ?? job.filename
            job.offset = result.status == .uploaded ? job.size : job.offset
            job.message = nil
            try commit(job, replacing: saved)
            if let directory = try? Store.folder(job.id) {
                try? FileManager.default.removeItem(at: Store.source(in: directory))
            }
            finish()
        }
    }

    private func canRetry(_ error: Error) -> Bool {
        guard let urlError = error as? URLError else { return false }
        return [.networkConnectionLost, .notConnectedToInternet, .timedOut, .cannotConnectToHost, .cannotFindHost]
            .contains(urlError.code)
    }

    private func recover(_ previous: Job, replacing saved: Job, action: Job.Action,
                         exhausted: MobileError = .retryLimit) throws {
        var job = previous
        guard job.failures < 4 else { throw exhausted }
        job.failures += 1
        let delay = Double(5 * (1 << (job.failures - 1)))
        try continueUpload(job, replacing: saved, action: job.sessionId == nil ? .create : .inspect,
                           delay: action == .chunk ? min(delay, 10) : delay)
    }

    private func recoverAuthentication(_ job: Job, replacing saved: Job, action: Job.Action, delay: TimeInterval = 0,
                                       onScheduled: ((Result<Void, Error>) -> Void)? = nil) throws {
        let credentials = try job.credentials()
        var refreshingJob = job
        refreshingJob.status = .transferring
        try commit(refreshingJob, replacing: saved)
        let previous = refreshingJob
        refreshing = true
        Task {
            let result: Result<Credentials, Error>
            do { result = .success(try await Server.refresh(credentials)) }
            catch { result = .failure(error) }
            queue.addOperation {
                self.refreshing = false
                defer { self.deliverCompletions() }
                guard !self.invalidated else {
                    onScheduled?(.failure(MobileError.busy))
                    return
                }
                do {
                    _ = try result.get()
                    try self.schedule(previous, replacing: previous, action: action, delay: delay)
                    onScheduled?(.success(()))
                } catch {
                    self.pause(previous, error, replacing: previous)
                    onScheduled?(.failure(error))
                }
            }
        }
    }

    private func continueUpload(_ job: Job, replacing saved: Job, action: Job.Action, delay: TimeInterval = 0,
                                onScheduled: ((Result<Void, Error>) -> Void)? = nil) throws {
        if job.redirectBlocked { throw MobileError.originChanged }
        let credentials = try job.credentials()
        if credentials.accessNeedsRefresh {
            try recoverAuthentication(job, replacing: saved, action: action, delay: delay, onScheduled: onScheduled)
            return
        }
        try schedule(job, replacing: saved, action: action, delay: delay)
        onScheduled?(.success(()))
    }

    private func schedule(_ previous: Job, replacing saved: Job, action: Job.Action, delay: TimeInterval) throws {
        var job = previous
        guard !job.redirectBlocked else { throw MobileError.originChanged }
        let query = job.sessionId.map { [URLQueryItem(name: "id", value: $0)] } ?? []
        let dir = try Store.folder(job.id)
        let method = action == .inspect ? "GET" : action == .chunk ? "PATCH" : "POST"
        var request = Server.request(job.origin, job.endpoint, method: method, query: query)
        request.httpShouldHandleCookies = true
        var end = job.offset
        let data: Data?
        switch action {
        case .inspect:
            data = nil
        case .create:
            data = try JSONEncoder().encode(CreateUpload(job))
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        case .chunk:
            guard job.offset >= 0, job.offset < job.size else { throw MobileError.invalidOffset }
            end = job.offset + min(Self.chunkSize, job.size - job.offset)
            let input = try FileHandle(forReadingFrom: Store.source(in: dir))
            defer { try? input.close() }
            try input.seek(toOffset: UInt64(job.offset))
            guard let chunk = try input.read(upToCount: Int(end - job.offset)),
                  Int64(chunk.count) == end - job.offset else { throw MobileError.fileUnavailable }
            data = chunk
            request.setValue(String(job.offset), forHTTPHeaderField: "Upload-Offset")
            request.setValue("application/octet-stream", forHTTPHeaderField: "Content-Type")
        case .finish:
            data = Data()
        }

        let body: URL?
        if let data {
            let file = dir.appendingPathComponent("request-\(UUID().uuidString)")
            try data.write(to: file, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
            body = file
        } else {
            body = nil
        }

        do {
            try Store.exclusive {
                try requireCurrent(saved)
                try UploadCookies.install(job.credentials(), for: job.endpoint)
                let task = body.map { session.uploadTask(with: request, fromFile: $0) } ?? session.downloadTask(with: request)
                do {
                    guard job.origin.matches(task.originalRequest?.url) else { throw MobileError.originChanged }
                    task.earliestBeginDate = Self.earliestBeginDate(delay: delay, retryNotBefore: job.retryNotBefore)
                    job.pending = Job.Pending(action: action, task: task.taskIdentifier, end: end, body: body?.lastPathComponent)
                    job.status = .transferring
                    job.message = nil
                    job.authenticationRequired = nil
                    if action == .finish { job.finishAttempted = true }
                    try Store.save(job)
                    task.resume()
                } catch {
                    task.cancel()
                    throw error
                }
            }
        } catch {
            if let body { try? FileManager.default.removeItem(at: body) }
            throw error
        }
        removeBody(saved.pending)
    }

    static func earliestBeginDate(delay: TimeInterval, retryNotBefore: Date?, now: Date = Date()) -> Date? {
        let earliest = max(now.addingTimeInterval(delay), retryNotBefore ?? now)
        return earliest > now ? earliest : nil
    }

    private func requireCurrent(_ expected: Job) throws {
        guard (try? Store.read(id)) == expected else { throw MobileError.busy }
    }

    private func commit(_ job: Job, replacing saved: Job) throws {
        try Store.exclusive {
            try requireCurrent(saved)
            try Store.save(job)
        }
        removeBody(saved.pending)
    }

    private func removeBody(_ pending: Job.Pending?) {
        guard let name = pending?.body, let dir = try? Store.folder(id) else { return }
        try? FileManager.default.removeItem(at: dir.appendingPathComponent(name))
    }

    private func pause(_ previous: Job, _ error: Error, replacing saved: Job) {
        var job = previous
        job.finishAttempted = job.mayHavePublished
        job.pending = nil
        job.status = .paused
        job.message = error.localizedDescription
        job.authenticationRequired = (error as? MobileError) == .authentication ? true : nil
        do {
            try commit(job, replacing: saved)
        } catch MobileError.busy {
            return
        } catch {
            // Leave the saved task and its request body available for recovery.
        }
        finish()
    }
}
