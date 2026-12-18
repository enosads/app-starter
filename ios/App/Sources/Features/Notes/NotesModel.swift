import Foundation
import Observation

/// A lista de avisos: disco primeiro, rede por cima (ADR 07).
@MainActor
@Observable
final class NotesModel {
    private(set) var notes: [Note] = []
    private(set) var nextCursor: String?
    private(set) var notice: CacheNotice?
    private(set) var loaded = false
    var error: String?

    private let api: APIClient
    private let cache: ReadCache

    init(api: APIClient = .shared, cache: ReadCache = .shared) {
        self.api = api
        self.cache = cache
    }

    func load() async {
        let saved = loaded ? nil : await cache.notes()
        if let saved { notes = saved.notes }
        do {
            let page: NotePage = try await api.get("/v1/notes")
            notes = page.notes
            nextCursor = page.nextCursor
            notice = nil
            error = nil
            loaded = true
            await cache.store(notes: page.notes)
        } catch {
            if error.isCancellation { return }
            // Com algo na tela, a faixa toma o lugar da linha de erro.
            if let snapshot = await cache.notes(), !notes.isEmpty {
                nextCursor = nil
                notice = CacheNotice(offline: error as? APIError == .offline, savedAt: snapshot.savedAt)
            } else {
                self.error = error.screenPhrase(fallback: String(localized: "Could not load the notes."))
            }
        }
    }

    func loadMore() async {
        guard let cursor = nextCursor else { return }
        nextCursor = nil
        do {
            let page: NotePage = try await api.get("/v1/notes", query: ["cursor": cursor])
            notes += page.notes
            nextCursor = page.nextCursor
        } catch {
            nextCursor = cursor
            self.error = error.screenPhrase(fallback: String(localized: "Could not load more notes."))
        }
    }

    func publish(title: String, body: String) async throws {
        let note: Note = try await api.send("POST", "/v1/notes", body: NoteRequest(title: title, body: body))
        notes.insert(note, at: 0)
        await cache.store(notes: notes)
    }

    func delete(_ note: Note) async {
        do {
            let _: APIClient.Empty = try await api.send("DELETE", "/v1/notes/\(note.id.uuidString.lowercased())")
            notes.removeAll { $0.id == note.id }
            await cache.store(notes: notes)
        } catch {
            self.error = error.screenPhrase(fallback: String(localized: "Could not delete the note."))
        }
    }
}
