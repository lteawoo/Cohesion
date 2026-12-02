import Foundation

final class BackgroundUploads {
    static let shared = BackgroundUploads()
    private static let prefix = "io.cohesion.mobile.upload."
    private let lock = NSLock()
    private var engines: [UUID: UploadEngine] = [:]

    private func engine(_ id: UUID) -> UploadEngine {
        lock.lock()
        defer { lock.unlock() }
        if let engine = engines[id] { return engine }
        let engine = UploadEngine(id: id, identifier: Self.prefix + id.uuidString) { [weak self] engine in
            guard let self else { return }
            self.lock.lock()
            if self.engines[id] === engine { self.engines.removeValue(forKey: id) }
            self.lock.unlock()
        }
        engines[id] = engine
        return engine
    }

    func start(_ id: UUID) async throws {
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            engine(id).start { continuation.resume(with: $0) }
        }
    }

    func reconnect(identifier: String, completion: @escaping () -> Void) {
        guard identifier.hasPrefix(Self.prefix),
              let id = UUID(uuidString: String(identifier.dropFirst(Self.prefix.count))) else {
            completion()
            return
        }
        engine(id).reconnect(completion: completion)
    }
}

private final class UploadEngine: NSObject, URLSessionDataDelegate, URLSessionDownloadDelegate, @unchecked Sendable {
    private static let chunkSize: Int64 = 4 * 1024 * 1024
    private let id: UUID
    private let identifier: String
    private let onInvalidation: (UploadEngine) -> Void
    private let queue = OperationQueue()
    private var responseBodies: [Int: Data] = [:]
    private var overflowed = Set<Int>()
    private var completions: [() -> Void] = []
    private var finishedEvents = false
    private var refreshing = false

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
        queue.maxConcurrentOperationCount = 1
        super.init()
    }

    func start(completion: @escaping (Result<Void, Error>) -> Void) {
        queue.addOperation {
            self.session.getAllTasks { tasks in
                self.queue.addOperation {
                    guard !self.refreshing else {
                        completion(.failure(MobileError.busy))
                        return
                    }
                    do {
                        var job = try Store.read(self.id)
                        guard !job.completed else {
                            completion(.success(()))
                            return
                        }
                        if let task = tasks.first(where: { $0.taskIdentifier == job.pending?.task }) {
                            guard task.state == .suspended else {
                                completion(.failure(MobileError.busy))
                                return
                            }
                            try Store.exclusive {
                                try UploadCookies.install(job.credentials(), for: job.endpoint)
                                task.resume()
                            }
                            completion(.success(()))
                            return
                        }
                        guard tasks.allSatisfy({ $0.state == .suspended }) else {
                            completion(.failure(MobileError.busy))
                            return
                        }
                        tasks.forEach { $0.cancel() }
                        self.removeBody(job.pending)
                        job.pending = nil
                        job.failures = 0
                        try self.continueUpload(job, action: job.sessionId == nil ? .create : .inspect)
                        completion(.success(()))
                    } catch {
                        if let job = try? Store.read(self.id), !job.completed { self.pause(job, error) }
                        completion(.failure(error))
                    }
                }
            }
        }
    }

    func reconnect(completion: @escaping () -> Void) {
        queue.addOperation {
            self.completions.append(completion)
            _ = self.session
            self.deliverCompletions()
        }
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
        if let error, (error as? URLError)?.code != .backgroundSessionInUseByAnotherProcess,
           let job = try? Store.read(id), !job.completed { pause(job, error, invalidate: false) }
        finishedEvents = true
        deliverCompletions()
        onInvalidation(self)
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
        let key = task.taskIdentifier
        let data = responseBodies.removeValue(forKey: key) ?? Data()
        let tooLarge = overflowed.remove(key) != nil
        guard var job = try? Store.read(id), let pending = job.pending, pending.task == key else { return }
        removeBody(pending)
        job.pending = nil
        do {
            if tooLarge { throw MobileError.invalidResponse }
            if let error {
                if canRetry(error) { try recover(job, action: pending.action); return }
                throw error
            }
            guard let response = task.response as? HTTPURLResponse else { throw MobileError.invalidResponse }
            // Background URLSession follows redirects itself. Accept state from this origin only.
            guard job.origin.matches(response.url), job.origin.matches(task.currentRequest?.url) else {
                job.redirectBlocked = true
                throw MobileError.originChanged
            }
            if response.statusCode == 401, job.failures < 3 {
                job.failures += 1
                try recoverAuthentication(job, action: job.sessionId == nil ? .create : .inspect)
                return
            }
            if (response.statusCode == 409 && pending.action == .chunk) ||
                [408, 429].contains(response.statusCode) || (500...599).contains(response.statusCode) {
                try recover(job, action: pending.action)
                return
            }
            if response.statusCode == 404, job.sessionId != nil { throw MobileError.expiredSession }
            guard (200...299).contains(response.statusCode) else { throw MobileError.http(response.statusCode) }
            let result = try JSONDecoder().decode(UploadResponse.self, from: data)
            try confirm(result, job: &job, pending: pending)
        } catch {
            pause(job, error)
        }
    }

    private func confirm(_ result: UploadResponse, job: inout Job, pending: Job.Pending) throws {
        if let sessionId = job.sessionId, result.id != sessionId { throw MobileError.invalidResponse }
        switch result.status {
        case .active:
            guard let id = result.id, !id.isEmpty, (0...job.size).contains(result.offset),
                  pending.action != .finish,
                  pending.action != .chunk || result.offset == pending.end else { throw MobileError.invalidOffset }
            if result.offset > job.offset { job.failures = 0 }
            job.sessionId = id
            job.offset = result.offset
            try Store.save(job)
            try continueUpload(job, action: job.offset == job.size ? .finish : .chunk)
        case .uploaded, .skipped:
            job.status = result.status == .uploaded ? .uploaded : .skipped
            job.publishedName = result.filename ?? job.filename
            job.offset = result.status == .uploaded ? job.size : job.offset
            job.message = nil
            try Store.save(job)
            if let directory = try? Store.folder(job.id) {
                try? FileManager.default.removeItem(at: directory.appendingPathComponent("video"))
            }
            session.finishTasksAndInvalidate()
        }
    }

    private func canRetry(_ error: Error) -> Bool {
        guard let urlError = error as? URLError else { return false }
        return [.networkConnectionLost, .notConnectedToInternet, .timedOut, .cannotConnectToHost, .cannotFindHost]
            .contains(urlError.code)
    }

    private func recover(_ previous: Job, action: Job.Action) throws {
        var job = previous
        guard job.failures < 4 else { throw MobileError.retryLimit }
        job.failures += 1
        let delay = Double(5 * (1 << (job.failures - 1)))
        try continueUpload(job, action: job.sessionId == nil ? .create : .inspect, delay: action == .chunk ? min(delay, 10) : delay)
    }

    private func recoverAuthentication(_ previous: Job, action: Job.Action, delay: TimeInterval = 0) throws {
        let credentials = try previous.credentials()
        try Store.save(previous)
        refreshing = true
        Task {
            let result: Result<Credentials, Error>
            do { result = .success(try await Server.refresh(credentials)) }
            catch { result = .failure(error) }
            queue.addOperation {
                self.refreshing = false
                do {
                    _ = try result.get()
                    try self.schedule(previous, action: action, delay: delay)
                } catch {
                    self.pause(previous, error)
                }
                self.deliverCompletions()
            }
        }
    }

    private func continueUpload(_ job: Job, action: Job.Action, delay: TimeInterval = 0) throws {
        if job.redirectBlocked { throw MobileError.originChanged }
        let credentials = try job.credentials()
        if credentials.accessNeedsRefresh {
            try recoverAuthentication(job, action: action, delay: delay)
            return
        }
        try schedule(job, action: action, delay: delay)
    }

    private func schedule(_ previous: Job, action: Job.Action, delay: TimeInterval) throws {
        try Store.exclusive {
            try scheduleLocked(previous, action: action, credentials: previous.credentials(), delay: delay)
        }
    }

    private func scheduleLocked(_ previous: Job, action: Job.Action, credentials: Credentials, delay: TimeInterval) throws {
        var job = previous
        guard !job.redirectBlocked else { throw MobileError.originChanged }
        let query = job.sessionId.map { [URLQueryItem(name: "id", value: $0)] } ?? []
        try UploadCookies.install(credentials, for: job.endpoint)
        let dir = try Store.folder(job.id)
        var end = job.offset
        var filename: String?
        let task: URLSessionTask
        switch action {
        case .inspect:
            var request = Server.request(job.origin, job.endpoint, query: query)
            request.httpShouldHandleCookies = true
            task = session.downloadTask(with: request)
        case .create, .chunk, .finish:
            let name = "request-\(UUID().uuidString)"
            let file = dir.appendingPathComponent(name)
            let data: Data
            var request = Server.request(job.origin, job.endpoint, method: action == .chunk ? "PATCH" : "POST", query: query)
            request.httpShouldHandleCookies = true
            switch action {
            case .create:
                data = try JSONEncoder().encode(CreateUpload(job))
                request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            case .chunk:
                end = min(job.offset + Self.chunkSize, job.size)
                let input = try FileHandle(forReadingFrom: dir.appendingPathComponent("video"))
                defer { try? input.close() }
                try input.seek(toOffset: UInt64(job.offset))
                guard let chunk = try input.read(upToCount: Int(end - job.offset)),
                      !chunk.isEmpty, Int64(chunk.count) == end - job.offset else { throw MobileError.fileUnavailable }
                data = chunk
                request.setValue(String(job.offset), forHTTPHeaderField: "Upload-Offset")
                request.setValue("application/octet-stream", forHTTPHeaderField: "Content-Type")
            case .finish:
                data = Data()
            case .inspect:
                throw MobileError.invalidResponse
            }
            try data.write(to: file, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
            filename = name
            task = session.uploadTask(with: request, fromFile: file)
        }

        guard job.origin.matches(task.originalRequest?.url) else {
            task.cancel()
            throw MobileError.originChanged
        }
        if delay > 0 { task.earliestBeginDate = Date().addingTimeInterval(delay) }
        let pending = Job.Pending(action: action, task: task.taskIdentifier, end: end, body: filename)
        job.status = .transferring
        job.pending = pending
        job.message = nil
        do {
            try Store.save(job)
            task.resume()
        } catch {
            task.cancel()
            removeBody(pending)
            throw error
        }
    }

    private func removeBody(_ pending: Job.Pending?) {
        guard let name = pending?.body, let dir = try? Store.folder(id) else { return }
        try? FileManager.default.removeItem(at: dir.appendingPathComponent(name))
    }

    private func pause(_ previous: Job, _ error: Error, invalidate: Bool = true) {
        var job = previous
        removeBody(job.pending)
        job.pending = nil
        job.status = .paused
        job.message = error.localizedDescription
        try? Store.save(job)
        if invalidate { session.finishTasksAndInvalidate() }
    }
}
