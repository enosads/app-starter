import Foundation

/// O retrato em disco da última lista de avisos (ADR 07).
///
/// **Não é banco, não é fila e não é histórico**: é o que a tela desenhou por último,
/// gravado inteiro e lido inteiro. Nada aqui lança: leitura que falha devolve nulo,
/// gravação que falha não grava, e a tela nunca fica sabendo. Perder o arquivo degrada
/// para a tela vazia sem rede.
actor ReadCache {
    static let shared = ReadCache()

    /// A forma do que está em disco. Subir este número invalida o guardado, o que é mais
    /// barato do que migrar cache. Não é a versão do build, de propósito.
    static let version = 1
    /// Passou disso, o guardado não serve mais nem como retrato.
    static let maxAge: TimeInterval = 7 * 24 * 3600
    static let notesFile = "notes.json"

    struct Notes: Codable {
        let version: Int
        let savedAt: Date
        let notes: [Note]
    }

    private let directory: URL?

    /// `nil` é o diretório de verdade; o teste passa o dele.
    init(directory: URL? = nil) {
        self.directory = directory ?? FileManager.default
            .urls(for: .cachesDirectory, in: .userDomainMask).first?
            .appendingPathComponent("ReadCache", isDirectory: true)
    }

    func notes(now: Date = Date()) -> Notes? {
        guard let url = directory?.appendingPathComponent(Self.notesFile),
              let data = try? Data(contentsOf: url),
              let record = try? JSONDecoder.api.decode(Notes.self, from: data),
              record.version == Self.version,
              Self.isFresh(record.savedAt, now: now)
        else { return nil }
        return record
    }

    /// O cursor **não** atravessa o disco: ele é posição numa lista que o servidor segura.
    /// O efeito é que, sem rede, não aparece "carregar mais".
    func store(notes: [Note], savedAt: Date = Date()) {
        guard let directory,
              let data = try? JSONEncoder.api.encode(
                  Notes(version: Self.version, savedAt: savedAt, notes: notes)
              )
        else { return }
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        try? data.write(to: directory.appendingPathComponent(Self.notesFile), options: .atomic)
    }

    /// Chamada em **toda porta que deixa a conta**, e ao entrar. Sessão expirada não passa
    /// por aqui: a tela não se esvazia atrás da folha de login (ADR 05).
    func clear() {
        guard let directory else { return }
        try? FileManager.default.removeItem(at: directory.appendingPathComponent(Self.notesFile))
    }

    /// **Valor absoluto de propósito**: idade negativa é relógio que andou para trás, e um
    /// retrato do futuro seria servido para sempre.
    static func isFresh(_ savedAt: Date, now: Date) -> Bool {
        abs(now.timeIntervalSince(savedAt)) <= maxAge
    }
}

/// A faixa que diz que a tela mostra o retrato, e de quando. Nasce quando o disco
/// respondeu e a rede não; morre quando a rede responde.
struct CacheNotice: Equatable {
    let offline: Bool
    let savedAt: Date

    func text(now: Date = Date(), calendar: Calendar = .current) -> String {
        let prefix = offline ? "No connection" : "Could not refresh"
        return "\(prefix) — showing what you saw \(Self.relativeTime(savedAt, now: now, calendar: calendar))"
    }

    /// `today at 19:00`, `yesterday at 19:00`, `on Sep 20 at 19:00`.
    static func relativeTime(_ instant: Date, now: Date, calendar: Calendar) -> String {
        let yesterday = calendar.date(byAdding: .day, value: -1, to: now)
        let day = if calendar.isDate(instant, inSameDayAs: now) {
            "today"
        } else if let yesterday, calendar.isDate(instant, inSameDayAs: yesterday) {
            "yesterday"
        } else {
            "on \(monthAndDay(instant, calendar: calendar))"
        }
        return String(format: "%@ at %02d:00", day, calendar.component(.hour, from: instant))
    }

    /// Em inglês fixo, como o resto da frase: no idioma do aparelho ela sairia misturada.
    private static func monthAndDay(_ instant: Date, calendar: Calendar) -> String {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.calendar = calendar
        formatter.timeZone = calendar.timeZone
        formatter.dateFormat = "MMM d"
        return formatter.string(from: instant)
    }
}
