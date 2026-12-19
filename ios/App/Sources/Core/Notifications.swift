import Observation
import OSLog
import UIKit
import UserNotifications

/// As notificações push (ADR 14), sem SDK: o app fala com o sistema, e o servidor, com a Apple.
@MainActor
@Observable
final class Notifications: NSObject {
    static let shared = Notifications()

    enum Permission { case notAsked, denied, allowed }

    private(set) var permission: Permission?
    /// O servidor tem como enviar para iPhone. Sem isso, ligar seria prometer o que não chega.
    var offered = false
    /// O token deste aparelho. Muda sozinho, e por isso se pede de novo a cada abertura.
    private(set) var deviceToken: String?
    /// A tela que a notificação tocada pede. Quem a abre é a `RootView`.
    var screenToOpen: String?
    /// Quantas já foram tocadas. A lista que estava na tela se busca de novo a cada uma.
    private(set) var taps = 0

    /// Ao abrir e ao voltar do segundo plano: a permissão pode ter mudado nos Ajustes.
    func refresh() async {
        UNUserNotificationCenter.current().delegate = self
        let settings = await UNUserNotificationCenter.current().notificationSettings()
        switch settings.authorizationStatus {
        case .notDetermined: permission = .notAsked
        case .denied: permission = .denied
        default:
            permission = .allowed
            UIApplication.shared.registerForRemoteNotifications()
        }
    }

    /// Só quando a pessoa toca em "Ligar": o iOS pergunta **uma vez na vida**, e quem recusa sem
    /// entender nunca mais vê a pergunta.
    func turnOn() async {
        if permission == .denied {
            if let settings = URL(string: UIApplication.openNotificationSettingsURLString) {
                await UIApplication.shared.open(settings)
            }
            return
        }
        _ = try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound])
        await refresh()
    }

    fileprivate func received(_ token: Data) {
        // O servidor espera hexadecimal, o formato da URL da Apple.
        deviceToken = token.map { String(format: "%02x", $0) }.joined()
    }
}

extension Notifications: UNUserNotificationCenterDelegate {
    /// Com o app aberto o sistema esconderia a notificação.
    func userNotificationCenter(
        _: UNUserNotificationCenter, willPresent _: UNNotification
    ) async -> UNNotificationPresentationOptions { [.banner, .sound, .list] }

    func userNotificationCenter(_: UNUserNotificationCenter, didReceive response: UNNotificationResponse) async {
        taps += 1
        screenToOpen = response.notification.request.content.userInfo["screen"] as? String
    }
}

/// Existe só porque o token do aparelho chega por aqui.
final class AppDelegate: NSObject, UIApplicationDelegate {
    func application(
        _: UIApplication, didFinishLaunchingWithOptions _: [UIApplication.LaunchOptionsKey: Any]? = nil
    ) -> Bool {
        // Cedo assim, senão o toque que **abriu** o app se perde.
        UNUserNotificationCenter.current().delegate = Notifications.shared
        CrashReporter.shared.start()
        return true
    }

    func application(_: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        Notifications.shared.received(deviceToken)
    }

    /// Normal no simulador sem assinatura. Num aparelho, é a única pista de um perfil sem push.
    func application(_: UIApplication, didFailToRegisterForRemoteNotificationsWithError error: Error) {
        Logger(subsystem: Bundle.main.bundleIdentifier ?? "app", category: "push")
            .error("Apple refused the registration: \(String(describing: error), privacy: .public)")
    }
}
