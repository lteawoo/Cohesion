import SwiftUI
import UniformTypeIdentifiers

class ShareViewController: UIViewController {
    override func viewDidLoad() {
        super.viewDidLoad()
        let inputs = extensionContext?.inputItems.compactMap { $0 as? NSExtensionItem } ?? []
        let providers = inputs.flatMap { $0.attachments ?? [] }
        show(ShareLoading(controller: self, providers: providers))
    }

    private func show(_ content: some View) {
        let child = UIHostingController(rootView: content)
        addChild(child)
        view.addSubview(child.view)
        child.view.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            child.view.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            child.view.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            child.view.topAnchor.constraint(equalTo: view.topAnchor),
            child.view.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
        child.didMove(toParent: self)
    }

    fileprivate func cancel() {
        extensionContext?.cancelRequest(withError: NSError(domain: NSCocoaErrorDomain, code: NSUserCancelledError))
    }

    fileprivate func complete() {
        extensionContext?.completeRequest(returningItems: nil)
    }
}

private struct ShareLoading: View {
    private static let maximumAttachments = 20

    weak var controller: ShareViewController?
    let providers: [NSItemProvider]
    @State private var drafts: [Draft] = []
    @State private var failed: [String] = []
    @State private var error: String?
    @State private var stagedCount = 0
    @State private var finished = false
    @State private var canceled = false

    var body: some View {
        Group {
            if finished, !drafts.isEmpty {
                SharePicker(drafts: drafts, failed: failed, cancel: cancel) { controller?.complete() }
            } else {
                VStack(alignment: .leading, spacing: 16) {
                    if let error {
                        Text(error)
                    } else {
                        ProgressView("파일 준비 중 (\(stagedCount)/\(providers.count))")
                    }
                    Button("취소", action: cancel)
                }
                .padding(24)
            }
        }
        .task { await prepare() }
    }

    private func prepare() async {
        guard (1...Self.maximumAttachments).contains(providers.count) else {
            error = "파일을 한 개 이상, 최대 \(Self.maximumAttachments)개 선택하세요."
            return
        }
        for (index, provider) in providers.enumerated() {
            if canceled || Task.isCancelled { return }
            do {
                let draft = try await stage(provider)
                if canceled || Task.isCancelled {
                    Store.deleteDraft(draft.id)
                    return
                }
                drafts.append(draft)
            } catch {
                failed.append(provider.suggestedName ?? "파일 \(index + 1)")
            }
            stagedCount += 1
        }
        if drafts.isEmpty { error = "공유된 파일을 준비할 수 없습니다." }
        finished = true
    }

    private func stage(_ provider: NSItemProvider) async throws -> Draft {
        let known = provider.registeredTypeIdentifiers.compactMap { UTType($0) }
        let fileTypes = known.filter { $0.conforms(to: .data) && !$0.conforms(to: .url) }
        let type = fileTypes.first(where: { $0.preferredFilenameExtension != nil }) ?? fileTypes.first
        let fileURL = provider.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier)
        guard type != nil || fileURL else { throw MobileError.fileUnavailable }
        do {
            return try await stage(provider, type: type)
        } catch {
            if type != nil, fileURL { return try await stage(provider, type: nil) }
            if let alternative = fileTypes.first(where: { $0 != type }) {
                return try await stage(provider, type: alternative)
            }
            throw error
        }
    }

    private func stage(_ provider: NSItemProvider, type: UTType?) async throws -> Draft {
        let name = provider.suggestedName
        let fallback = type?.conforms(to: .movie) == true ? "Video" : type?.conforms(to: .image) == true ? "Photo" : "File"
        let fallbackExtension = type?.preferredFilenameExtension
        let useLocalName = type == nil

        return try await withCheckedThrowingContinuation { continuation in
            let copy: @Sendable (URL?, Error?) -> Void = { url, error in
                do {
                    guard let url else { throw error ?? MobileError.fileUnavailable }
                    let original = name ?? (useLocalName ? url.lastPathComponent : nil)
                    continuation.resume(returning: try Store.stage(url: url, suggestedName: original,
                                                                   fallbackName: fallback,
                                                                   fallbackExtension: fallbackExtension))
                } catch {
                    continuation.resume(throwing: error)
                }
            }

            if let type {
                provider.loadFileRepresentation(forTypeIdentifier: type.identifier, completionHandler: copy)
            } else {
                provider.loadItem(forTypeIdentifier: UTType.fileURL.identifier, options: nil) { item, error in
                    let url = (item as? URL) ?? (item as? Data).flatMap { URL(dataRepresentation: $0, relativeTo: nil) }
                    copy(url, error)
                }
            }
        }
    }

    private func cancel() {
        canceled = true
        drafts.forEach { Store.deleteDraft($0.id) }
        controller?.cancel()
    }
}
