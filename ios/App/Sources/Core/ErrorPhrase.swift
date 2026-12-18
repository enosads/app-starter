import Foundation

/// Erro que é **nosso**, e cuja frase já foi escrita em português para a tela.
///
/// Existe porque `localizedDescription` não distingue o nosso do sistema: um
/// `DecodingError` responde com o texto dele, escrito para quem programa. Só quem
/// adota este protocolo fala direto com a tela; o resto vira a frase da operação.
protocol UserFacingError: LocalizedError {}

extension Error {
    /// Verdadeiro quando o pedido foi cancelado, e não quando falhou: `.refreshable`
    /// e `.task(id:)` cancelam o que está em voo o tempo todo.
    var isCancellation: Bool {
        self is CancellationError || (self as? URLError)?.code == .cancelled
    }

    /// A frase deste erro para a tela, ou `nil` quando a tela deve calar.
    func screenPhrase(fallback: String = "Não foi possível concluir. Tente de novo.") -> String? {
        if isCancellation { return nil }
        if let ours = self as? UserFacingError, let phrase = ours.errorDescription { return phrase }
        return fallback
    }
}
