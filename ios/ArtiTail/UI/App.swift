import AVFoundation
import SwiftUI

@main
struct ArtiTailApp: App {
    @State private var server = Server()

    init() {
        // Videos keep playing in picture in picture, and with the ring switch on silent
        try? AVAudioSession.sharedInstance().setCategory(.playback, mode: .moviePlayback)
    }

    var body: some Scene {
        WindowGroup {
            if let library = server.library {
                RootView()
                    .environment(server)
                    .environment(library)
                    .id(server.url) // another server: nothing of the last one's kept
            } else {
                SetupView().environment(server)
            }
        }
    }
}

/// The list and the artifact picked: side by side on an unfolded phone, one at a time folded.
struct RootView: View {
    @Environment(Library.self) private var library
    @Environment(\.scenePhase) private var scenePhase
    @State private var selected: Row.ID?

    var body: some View {
        NavigationSplitView {
            ListView(selected: $selected)
        } detail: {
            if let id = selected {
                ArtifactView(id: id, select: { selected = $0 }).id(id)
            } else {
                ContentUnavailableView("左の一覧から選んでください", systemImage: "sidebar.left")
            }
        }
        .task {
            // A new artifact or version shows up within half a minute while the app is open (the list reads its
            // first page itself, with its filters)
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(30))
                await library.refresh()
            }
        }
        .onChange(of: scenePhase) { _, now in
            if now == .active { Task { await library.refresh() } }
        }
        .onOpenURL { url in // artitail://open?id=<id> (a notification)
            if let id = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems?.first(where: { $0.name == "id" })?.value {
                selected = id
            }
        }
    }
}

/// The first launch: which ArtiTail (the address Safari opens it at).
struct SetupView: View {
    @Environment(Server.self) private var server
    @State private var text = ""
    @State private var error: String?
    @State private var trying = false

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("artitail.example.ts.net", text: $text)
                        .textContentType(.URL)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .onSubmit(go)
                } header: {
                    Text("ArtiTail のアドレス")
                } footer: {
                    Text("Safari で開いているアドレスです。Tailscale をオンにしてから接続してください。")
                }
                if let error { Text(error).foregroundStyle(.red) }
                Button(action: go) {
                    if trying { ProgressView() } else { Text("接続") }
                }
                .disabled(trying || text.trimmingCharacters(in: .whitespaces).isEmpty)
            }
            .navigationTitle("ArtiTail")
        }
    }

    private func go() {
        trying = true
        error = nil
        Task {
            do { try await server.connect(text) } catch { self.error = Library.say(error) }
            trying = false
        }
    }
}

extension Color {
    /// "#rrggbb" (the server's colors); anything else: gray
    init(hex: String) {
        let v = UInt32(hex.dropFirst(), radix: 16) ?? 0x8e8e93
        self.init(red: Double(v >> 16 & 0xff) / 255, green: Double(v >> 8 & 0xff) / 255, blue: Double(v & 0xff) / 255)
    }
}
