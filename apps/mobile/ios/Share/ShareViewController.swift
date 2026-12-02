import SwiftUI
import UniformTypeIdentifiers

class ShareViewController: UIViewController {
    override func viewDidLoad() {
        super.viewDidLoad()
        let inputs = extensionContext?.inputItems.compactMap { $0 as? NSExtensionItem } ?? []
        let videos = inputs.flatMap { $0.attachments ?? [] }
            .filter { $0.hasItemConformingToTypeIdentifier(UTType.movie.identifier) }
        show(ShareLoading(controller: self, provider: videos.count == 1 ? videos.first : nil))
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
    weak var controller: ShareViewController?
    let provider: NSItemProvider?
    @State private var draft: Draft?
    @State private var error: String?
    @State private var canceled = false

    var body: some View {
        Group {
            if let draft {
                SharePicker(draft: draft, cancel: cancel) { controller?.complete() }
            } else {
                VStack(alignment: .leading, spacing: 16) {
                    if let error {
                        Text(error)
                    } else {
                        ProgressView("동영상 준비 중")
                    }
                    Button("취소", action: cancel)
                }
                .padding(24)
            }
        }
        .task {
            guard let provider else {
                error = "동영상 파일 한 개를 선택하세요."
                return
            }
            do {
                let staged: Draft = try await withCheckedThrowingContinuation { continuation in
                    let name = provider.suggestedName
                    provider.loadFileRepresentation(forTypeIdentifier: UTType.movie.identifier) { url, error in
                        do {
                            guard let url else { throw error ?? MobileError.fileUnavailable }
                            continuation.resume(returning: try Store.stage(url: url, suggestedName: name))
                        } catch {
                            continuation.resume(throwing: error)
                        }
                    }
                }
                if canceled || Task.isCancelled { Store.deleteDraft(staged.id) }
                else { draft = staged }
            } catch {
                self.error = error.localizedDescription
            }
        }
    }

    private func cancel() {
        canceled = true
        if let draft { Store.deleteDraft(draft.id) }
        controller?.cancel()
    }
}
