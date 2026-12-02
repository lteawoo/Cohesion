import SwiftUI

struct SharePicker: View {
    let draft: Draft
    let cancel: () -> Void
    let complete: () -> Void
    @State private var account: Credentials?
    @State private var spaces: [Space] = []
    @State private var loading = true
    @State private var error: String?

    var body: some View {
        NavigationStack {
            List {
                Section("전송할 동영상") {
                    Text(draft.filename)
                    Text(ByteCountFormatter.string(fromByteCount: draft.size, countStyle: .file))
                        .foregroundStyle(.secondary)
                }
                Section("쓰기 가능한 스페이스") {
                    if loading { ProgressView() }
                    if let error { Text(error) }
                    if !loading, error == nil, spaces.isEmpty {
                        Text("이 계정으로 업로드할 수 있는 스페이스가 없습니다.")
                    }
                    if let account {
                        ForEach(spaces) { space in
                            NavigationLink(space.name) {
                                FolderPicker(draft: draft, account: account, space: space,
                                             path: "", title: space.name, complete: complete)
                            }
                        }
                    }
                }
            }
            .navigationTitle("Cohesion에 업로드")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("취소", action: cancel) }
            }
            .task {
                do {
                    let credentials = try Vault.read()
                    let all: [Space] = try await Server.get("/api/spaces", account: credentials)
                    spaces = all.filter(\.canWrite)
                    account = credentials
                } catch MobileError.authentication {
                    error = "Cohesion 앱에서 HTTPS 서버에 로그인한 후 다시 공유하세요."
                } catch {
                    self.error = error.localizedDescription
                }
                loading = false
            }
        }
    }
}

private struct FolderPicker: View {
    let draft: Draft
    let account: Credentials
    let space: Space
    let path: String
    let title: String
    let complete: () -> Void

    @State private var folders: [Folder] = []
    @State private var loading = true
    @State private var folderError: String?
    @State private var sending = false
    @State private var sendError: String?

    var body: some View {
        List {
            Section {
                Button("이 폴더로 업로드") {
                    Task { await queueUpload() }
                }
                .disabled(loading || folderError != nil || sending)
                .accessibilityIdentifier("upload-selected-folder")
                if sending { ProgressView() }
                if let sendError { Text(sendError) }
            }
            Section("하위 폴더") {
                if loading { ProgressView() }
                if let folderError { Text(folderError) }
                ForEach(folders) { folder in
                    NavigationLink(folder.name) {
                        FolderPicker(draft: draft, account: account, space: space,
                                     path: folder.path, title: folder.name, complete: complete)
                    }
                }
                if !loading, folderError == nil, folders.isEmpty { Text("하위 폴더가 없습니다.") }
            }
        }
        .navigationTitle(title)
        .navigationBarBackButtonHidden(sending)
        .task {
            do {
                let listing: [Folder] = try await Server.get("/api/spaces/\(space.id)/browse",
                                                             query: [.init(name: "path", value: path)], account: account)
                folders = listing.filter(\.isDir)
            } catch {
                folderError = error.localizedDescription
            }
            loading = false
        }
    }

    private func queueUpload() async {
        guard !sending else { return }
        sending = true
        sendError = nil
        do {
            let writable: [Space] = try await Server.get("/api/spaces", account: account)
            guard writable.contains(where: { $0.id == space.id && $0.canWrite }) else {
                throw MobileError.http(403)
            }
            let job = try Store.register(Job(draft: draft, credentials: account, space: space, path: path))
            try await BackgroundUploads.shared.start(job.id)
            complete()
        } catch {
            sendError = error.localizedDescription
            sending = false
        }
    }
}
