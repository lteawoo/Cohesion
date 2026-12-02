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
                            .disabled(jobs.contains { $0.status == .queued || $0.status == .transferring })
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

                Section("동영상 전송") {
                    if jobs.isEmpty { Text("사진 또는 파일 앱에서 동영상 한 개를 공유하고 Cohesion을 선택하세요.") }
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
    }

    private func updateJobs() {
        guard let credentials else {
            jobs = []
            return
        }
        if let current = try? Store.jobs() {
            jobs = current.filter { $0.origin == credentials.origin && $0.account == credentials.account }
        }
    }

    private func signIn() async {
        signingIn = true
        error = nil
        defer { signingIn = false }
        do {
            credentials = try await Server.login(origin: Origin(address), username: username, password: password)
            password = ""
            updateJobs()
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func signOut() {
        do {
            try Store.exclusive {
                try Store.requireIdleAccount(Vault.read())
                UploadCookies.remove()
                Vault.remove()
            }
            credentials = nil
            jobs = []
            password = ""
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
