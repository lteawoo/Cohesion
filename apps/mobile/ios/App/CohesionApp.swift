import SwiftUI

final class AppDelegate: NSObject, UIApplicationDelegate {
    func application(_ application: UIApplication, handleEventsForBackgroundURLSession identifier: String,
                     completionHandler: @escaping () -> Void) {
        BackgroundUploads.shared.reconnect(identifier: identifier, completion: completionHandler)
    }
}

@main
struct CohesionApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate

    var body: some Scene {
        WindowGroup { TransferHome() }
    }
}

private struct TransferHome: View {
    @Environment(\.scenePhase) private var scenePhase
    @State private var credentials = try? Vault.read()
    @State private var address = ""
    @State private var username = ""
    @State private var password = ""
    @State private var jobs: [Job] = []
    @State private var error: String?
    @State private var signingIn = false
    @State private var retrying: UUID?

    var body: some View {
        NavigationStack {
            Form {
                if let credentials {
                    Section("서버 계정") {
                        Text(credentials.account.username).font(.headline)
                        Link("웹 탐색기 열기", destination: credentials.origin.url)
                        Button("로그아웃", action: signOut)
                    }
                } else {
                    Section("서버 로그인") {
                        TextField("https://server.example", text: $address)
                            .textContentType(.URL)
                            .keyboardType(.URL)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .accessibilityIdentifier("server-address")
                        TextField("아이디", text: $username)
                            .textContentType(.username)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .accessibilityIdentifier("server-username")
                        SecureField("비밀번호", text: $password)
                            .textContentType(.password)
                            .accessibilityIdentifier("server-password")
                        Button("로그인") { Task { await signIn() } }
                            .disabled(address.isEmpty || username.isEmpty || password.isEmpty || signingIn)
                            .accessibilityIdentifier("server-sign-in")
                        if signingIn { ProgressView() }
                    }
                }

                if let error { Section { Text(error).foregroundStyle(.red) } }

                Section("파일 전송") {
                    if jobs.isEmpty { Text("사진 또는 파일 앱에서 파일을 공유하고 Cohesion을 선택하세요.") }
                    ForEach(jobs) { job in
                        VStack(alignment: .leading, spacing: 8) {
                            Text(job.publishedName ?? job.filename)
                                .font(.headline)
                            Text(job.path.isEmpty ? job.spaceName : "\(job.spaceName) / \(job.path)")
                                .foregroundStyle(.secondary)
                            Text(label(job.status))
                            if !job.completed {
                                ProgressView(value: Double(job.offset), total: max(1, Double(job.size)))
                                if let message = job.message { Text(message).foregroundStyle(.secondary) }
                                if !job.redirectBlocked {
                                    Button("전송 다시 확인") { Task { await retry(job) } }
                                        .disabled(retrying != nil)
                                }
                                if job.canDelete {
                                    Button("전송 삭제", role: .destructive) { delete(job) }
                                        .disabled(retrying == job.id)
                                }
                            }
                        }
                        .padding(.vertical, 4)
                    }
                }
            }
            .navigationTitle("Cohesion")
        }
        .task {
            try? Store.cleanAbandonedFiles()
            while !Task.isCancelled {
                updateJobs()
                try? await Task.sleep(for: .seconds(1))
            }
        }
        .task(id: scenePhase) {
            guard scenePhase == .active else { return }
            updateJobs()
            if let credentials {
                let _: Account? = try? await Server.get("/api/auth/me", account: credentials)
                updateJobs()
            }
        }
    }

    private func updateJobs() {
        let saved = try? Vault.read()
        if saved == nil, let previous = credentials {
            address = previous.origin.url.absoluteString
            username = previous.account.username
            password = ""
            error = "서버 세션이 만료됐습니다. 다시 로그인하세요."
        }
        credentials = saved
        guard let saved else {
            jobs = []
            return
        }
        if let current = try? Store.jobs() {
            jobs = current.filter { $0.belongs(to: saved) }
        }
    }

    private func signIn() async {
        signingIn = true
        error = nil
        do {
            credentials = try await Server.login(origin: Origin(address), username: username, password: password)
            password = ""
            updateJobs()
            let resumable = jobs.filter(\.canResumeAfterSignIn)
            signingIn = false
            for job in resumable {
                guard let credentials, job.belongs(to: credentials) else { break }
                _ = try? await BackgroundUploads.shared.start(job.id)
                updateJobs()
            }
        } catch {
            signingIn = false
            self.error = error.localizedDescription
        }
    }

    private func signOut() {
        do {
            try Store.exclusive {
                if let saved = try? Vault.read() { try Store.requireIdleAccount(saved) }
                UploadCookies.remove()
                Vault.remove()
            }
            credentials = nil
            jobs = []
            password = ""
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func delete(_ job: Job) {
        error = nil
        defer { updateJobs() }
        do {
            try Store.deleteJob(job.id)
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func retry(_ job: Job) async {
        retrying = job.id
        error = nil
        defer { retrying = nil; updateJobs() }
        do {
            try await BackgroundUploads.shared.start(job.id)
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func label(_ status: Job.Status) -> String {
        switch status {
        case .queued: return "대기 중"
        case .transferring: return "전송 중"
        case .paused: return "전송 일시 중지"
        case .uploaded: return "업로드 완료"
        case .skipped: return "건너뜀"
        }
    }
}
