import PhotosUI
import SwiftUI

/// O nome e a foto. É tarefa com começo e fim, e por isso folha (ADR 08).
struct EditProfileSheet: View {
    @Environment(AuthSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var photo = AuthSession.PhotoChange.keep
    @State private var selection: PhotosPickerItem?
    @State private var error: String?
    @State private var sending = false

    private var picked: UIImage? {
        if case let .replace(data) = photo { UIImage(data: data) } else { nil }
    }

    private var hasPhoto: Bool {
        switch photo {
        case .keep: session.user?.photoUrl != nil
        case .remove: false
        case .replace: true
        }
    }

    private var changed: Bool { name != session.user?.name || photo != .keep }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Avatar(url: photo == .remove ? nil : session.user?.photoUrl, name: name, picked: picked, size: 96)
                        .frame(maxWidth: .infinity)
                    // O seletor do sistema: o app só recebe a foto escolhida, e não pede acesso à galeria.
                    PhotosPicker("Choose a photo", selection: $selection, matching: .images)
                    if hasPhoto {
                        Button("Remove photo", role: .destructive) {
                            photo = .remove
                            selection = nil
                        }
                    }
                }
                Section {
                    TextField("Name", text: $name).textContentType(.name)
                    if let error { Text(error).foregroundStyle(Palette.errorText) }
                }
            }
            .navigationTitle("Edit profile")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save") { Task { await submit() } }.disabled(!changed || sending)
                }
            }
        }
        .interactiveDismissDisabled(changed)
        .onAppear { name = session.user?.name ?? "" }
        .onChange(of: selection) { _, item in
            guard let item else { return }
            Task { await load(item) }
        }
    }

    private func load(_ item: PhotosPickerItem) async {
        error = nil
        guard let data = try? await item.loadTransferable(type: Data.self), let jpeg = AvatarImage.jpeg(from: data) else {
            error = String(localized: "Could not open this photo. Choose another one.")
            return
        }
        photo = .replace(jpeg)
    }

    private func submit() async {
        sending = true
        error = nil
        defer { sending = false }
        do {
            try await session.updateProfile(name: name, photo: photo)
            dismiss()
        } catch {
            self.error = error.screenPhrase()
        }
    }
}
