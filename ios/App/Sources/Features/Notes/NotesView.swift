import SwiftUI

struct NotesView: View {
    @Environment(AuthSession.self) private var session
    @State private var model = NotesModel()
    @State private var composing = false
    @State private var deleting: Note?
    private let notifications = Notifications.shared

    private var canPublish: Bool { session.user?.can(.publish) == true }

    var body: some View {
        NavigationStack {
            List {
                if let notice = model.notice {
                    Label(notice.text(), systemImage: "icloud.slash")
                        .font(.footnote)
                        .foregroundStyle(Palette.supportingText)
                }
                if let error = model.error {
                    Text(error).foregroundStyle(Palette.errorText)
                }
                ForEach(model.notes) { note in
                    row(note)
                }
                if model.nextCursor != nil {
                    Button("Load more") { Task { await model.loadMore() } }
                }
            }
            .overlay {
                if model.loaded, model.notes.isEmpty {
                    ContentUnavailableView("No notes yet", systemImage: "megaphone")
                }
            }
            .navigationTitle("Notes")
            .toolbar {
                if canPublish {
                    ToolbarItem(placement: .primaryAction) {
                        Button("Publish note", systemImage: "plus") { composing = true }
                    }
                }
            }
            .refreshable { await model.load() }
            .task(id: notifications.taps) { await model.load() }
            .sheet(isPresented: $composing) {
                NoteEditorSheet(publish: model.publish)
            }
            .confirmationDialog(
                "Delete this note?",
                isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
                titleVisibility: .visible,
                presenting: deleting
            ) { note in
                Button("Delete", role: .destructive) { Task { await model.delete(note) } }
            } message: { note in
                Text(note.title)
            }
        }
    }

    private func row(_ note: Note) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline) {
                Text(note.title).font(.headline)
                Spacer()
                if Flags.noteShare {
                    ShareLink(item: "\(note.title)\n\n\(note.body)") {
                        Image(systemName: "square.and.arrow.up").touchTarget()
                    }
                    .accessibilityLabel("Share note")
                }
                if canPublish {
                    Button(role: .destructive) { deleting = note } label: {
                        Image(systemName: "trash").touchTarget()
                    }
                    .accessibilityLabel("Delete note")
                }
            }
            if !note.body.isEmpty { Text(note.body) }
            Text(note.createdAt, format: .dateTime.day().month().hour().minute())
                .font(.caption)
                .foregroundStyle(Palette.supportingText)
        }
        // Sem isto, o toque na linha aciona todos os botões dela.
        .buttonStyle(.borderless)
        .padding(.vertical, 4)
    }
}
