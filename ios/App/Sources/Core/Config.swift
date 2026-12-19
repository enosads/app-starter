import Foundation

enum Config {
    // Três alvos, e a ordem dos ramos importa: a `Homolog` é a de depuração com um
    // sinalizador a mais, então `DEBUG` também vale lá. Testar `HOMOLOG` primeiro é
    // o que impede o ensaio de cair em `localhost`.
    //
    // Constante de compilação, e não ajuste na tela (ADR 06): um seletor de servidor
    // dentro do app seria um caminho para o build de loja apontar para outro lugar.
    #if HOMOLOG
    static let apiBaseURL = URL(string: "https://starter-homolog.fly.dev")!
    #elseif DEBUG
    static let apiBaseURL = URL(string: "http://localhost:8080")!
    #else
    static let apiBaseURL = URL(string: "https://starter-api.fly.dev")!
    #endif

    /// As páginas que as lojas pedem (ADR 13).
    static let privacyURL = apiBaseURL.appendingPathComponent("privacy")
    static let termsURL = apiBaseURL.appendingPathComponent("terms")
}
