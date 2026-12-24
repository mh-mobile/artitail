import SwiftUI

/// Writing at the bottom of a sheet, as Messages: a glass field that grows up to `lines`, then scrolls, and a round button beside it
struct ComposeBar<Action: View>: View {
    @Binding var text: String
    let prompt: Text
    var lines = 1...5
    @ViewBuilder let action: Action

    var body: some View {
        HStack(alignment: .bottom, spacing: 8) {
            TextField(text: $text, prompt: prompt, axis: .vertical) { prompt }
                .lineLimit(lines)
                .padding(.horizontal, 14).padding(.vertical, 9)
                .glassEffect(.regular.interactive(), in: .rect(cornerRadius: 20))
            action
        }
        .padding(.horizontal).padding(.vertical, 8)
    }
}

/// The round button: send (the accent), or stop
struct RoundButton: View {
    let symbol: String
    let label: LocalizedStringKey
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol).font(.body.weight(.semibold)).frame(width: 26, height: 26)
        }
        .buttonStyle(.glassProminent).tint(.filled)
        .buttonBorderShape(.circle)
        .accessibilityLabel(Text(label))
    }
}
