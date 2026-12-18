import SwiftUI

/// O servidor não atende mais esta versão (ADR 10). Toma o lugar do app inteiro.
struct UpdateRequiredView: View {
    let storeURL: URL?
    @Environment(\.openURL) private var openURL

    var body: some View {
        ContentUnavailableView {
            Label("Update the app", systemImage: "arrow.down.app")
        } description: {
            Text("This version no longer works. Install the latest one to continue.")
        } actions: {
            if let storeURL {
                Button("Update") { openURL(storeURL) }.buttonStyle(.borderedProminent)
            }
        }
    }
}
