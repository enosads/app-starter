import SwiftUI

/// Tarefa com começo e fim: é folha, e não tela (ADR 08).
struct NoteEditorSheet: View {
    let publish: (_ title: String, _ body: String) async throws -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var title = ""
    @State private var text = ""
    @State private var error: String?
    @State private var sending = false

    private var trimmedTitle: String { title.trimmingCharacters(in: .whitespacesAndNewlines) }

    var body: some View {
        NavigationStack {
            Form {
                TextField("Título", text: $title)
                TextField("Texto", text: $text, axis: .vertical).lineLimit(5 ... 12)
                if let error { Text(error).foregroundStyle(.red) }
            }
            .navigationTitle("Novo aviso")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancelar") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Publicar") { Task { await send() } }
                        .disabled(trimmedTitle.isEmpty || sending)
                }
            }
        }
        .interactiveDismissDisabled(!title.isEmpty || !text.isEmpty)
    }

    private func send() async {
        sending = true
        defer { sending = false }
        do {
            try await publish(trimmedTitle, text)
            dismiss()
        } catch {
            self.error = error.screenPhrase(fallback: "Não foi possível publicar o aviso.")
        }
    }
}
