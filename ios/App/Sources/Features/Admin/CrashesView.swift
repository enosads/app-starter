import SwiftUI

/// As falhas dos apps, somadas pelo servidor (ADR 16).
struct CrashesView: View {
    @State private var model = AdminModel()

    var body: some View {
        List {
            if let error = model.error { Text(error).foregroundStyle(Palette.errorText) }
            ForEach(model.crashes) { crash in
                NavigationLink { CrashView(crash: crash) } label: {
                    VStack(alignment: .leading) {
                        Text(crash.title)
                        Text("\(crash.system), version \(crash.appVersion)")
                            .font(.footnote).foregroundStyle(Palette.supportingText)
                    }
                    .badge(crash.times)
                }
            }
        }
        .overlay {
            if model.loaded, model.crashes.isEmpty {
                ContentUnavailableView("No crashes", systemImage: "checkmark.circle")
            }
        }
        .navigationTitle("Crashes")
        .refreshable { await model.loadCrashes() }
        .task { await model.loadCrashes() }
    }
}

private struct CrashView: View {
    let crash: Crash

    var body: some View {
        List {
            LabeledContent("Version", value: crash.appVersion)
            LabeledContent("System", value: crash.system)
            LabeledContent("Times", value: crash.times.formatted())
            LabeledContent("Last seen", value: crash.lastSeenAt.formatted(date: .abbreviated, time: .shortened))
            Text(crash.stack).font(.footnote.monospaced()).textSelection(.enabled)
        }
        .navigationTitle(crash.title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar { ShareLink(item: "\(crash.title), \(crash.system), \(crash.appVersion)\n\(crash.stack)") }
    }
}
