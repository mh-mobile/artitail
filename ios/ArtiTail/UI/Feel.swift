import SwiftUI

/// A haptic for what just happened: each a new value, so the same one twice is felt twice
struct Feel: Equatable {
    let feedback: SensoryFeedback
    private let n = UUID()
    init(_ feedback: SensoryFeedback) { self.feedback = feedback }
}

extension View {
    /// Felt when it's set; an error shown (its alert) felt as one
    func feels(_ feel: Feel?, error: String? = nil) -> some View {
        sensoryFeedback(trigger: feel) { _, now in now?.feedback }
            .sensoryFeedback(.error, trigger: error) { _, now in now != nil }
    }
}
