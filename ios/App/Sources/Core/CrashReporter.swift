import Foundation
import MetricKit

/// Conta ao servidor que o app caiu (ADR 16). Quem percebe a queda é o sistema: o MetricKit entrega
/// o diagnóstico na abertura seguinte. No simulador ele não entrega nada.
final class CrashReporter: NSObject, MXMetricManagerSubscriber {
    static let shared = CrashReporter()

    private static let pendingKey = "crash_reports"
    private let api: APIClient
    private let store: UserDefaults

    init(api: APIClient = .shared, store: UserDefaults = .standard) {
        self.api = api
        self.store = store
    }

    func start() {
        MXMetricManager.shared.add(self)
        Task { await deliver([]) }
    }

    func didReceive(_ payloads: [MXDiagnosticPayload]) {
        let reports = payloads.flatMap { $0.crashDiagnostics ?? [] }.map(CrashReport.init)
        Task { await deliver(reports) }
    }

    /// O sistema entrega cada diagnóstico uma vez só: o que não saiu do aparelho fica guardado.
    @MainActor
    func deliver(_ new: [CrashReport]) async {
        let saved = store.data(forKey: Self.pendingKey).flatMap { try? JSONDecoder().decode([CrashReport].self, from: $0) } ?? []
        let reports = (saved + new).suffix(10)
        guard !reports.isEmpty else { return }
        store.set(try? JSONEncoder().encode(Array(reports)), forKey: Self.pendingKey)
        var left: [CrashReport] = []
        for report in reports {
            do {
                let _: APIClient.Empty = try await api.send("POST", "/v1/crashes", body: report, auth: .none)
            } catch {
                left.append(report)
            }
        }
        store.set(left.isEmpty ? nil : try? JSONEncoder().encode(left), forKey: Self.pendingKey)
    }
}

extension CrashReport {
    init(_ crash: MXCrashDiagnostic) {
        self.init(
            platform: "ios",
            appVersion: "\(crash.applicationVersion) (\(crash.metaData.applicationBuildVersion))",
            system: crash.metaData.osVersion,
            title: crash.exceptionReason?.exceptionName ?? Self.signalName(crash.signal?.intValue),
            stack: Self.stack(
                from: crash.callStackTree.jsonRepresentation(), app: Bundle.main.object(forInfoDictionaryKey: "CFBundleExecutable") as? String ?? ""
            )
        )
    }

    static func signalName(_ signal: Int?) -> String {
        let names = [SIGABRT: "SIGABRT", SIGBUS: "SIGBUS", SIGFPE: "SIGFPE", SIGILL: "SIGILL", SIGKILL: "SIGKILL", SIGSEGV: "SIGSEGV", SIGTRAP: "SIGTRAP"]
        guard let signal else { return "Crash" }
        return names[Int32(signal)] ?? "Signal \(signal)"
    }

    /// A pilha da linha que caiu, uma moldura por linha. Só a do app leva o endereço: o do sistema
    /// muda a cada versão do iOS, e separaria a mesma falha em várias.
    static func stack(from json: Data, app: String) -> String {
        struct Frame: Decodable {
            let binaryName: String?
            let offsetIntoBinaryTextSegment: UInt64?
            let subFrames: [Frame]?
        }
        struct Stack: Decodable {
            let threadAttributed: Bool?
            let callStackRootFrames: [Frame]
        }
        struct Tree: Decodable { let callStacks: [Stack] }

        guard let stacks = try? JSONDecoder().decode(Tree.self, from: json).callStacks,
              let crashed = stacks.first(where: { $0.threadAttributed == true }) ?? stacks.first
        else { return "" }
        var lines: [String] = []
        var frame = crashed.callStackRootFrames.first
        while let current = frame, lines.count < 100 {
            let name = current.binaryName ?? "?"
            if name == app, let offset = current.offsetIntoBinaryTextSegment {
                lines.append("\(name) 0x\(String(offset, radix: 16))")
            } else if lines.last != name {
                lines.append(name)
            }
            frame = current.subFrames?.first
        }
        return lines.joined(separator: "\n")
    }
}
