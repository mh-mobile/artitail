import PencilKit
import SwiftUI

/// Handwriting for a board, full screen (a sheet would close on a stroke down): a finger or Apple Pencil on white
/// paper. Done gives what was written, cropped, as a PNG on white drawn light whatever the phone's mode (dark ink
/// shows on a light page and a dark one alike), and its size in points. Only the picture is kept: PencilKit's own
/// data, which anyone on the tailnet could put in a version, can crash the app as it is read.
struct BoardInk: View {
    let done: (Data, CGSize) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var canvas = PKCanvasView()
    @State private var picker = PKToolPicker()
    @State private var empty = true
    @State private var asking = false

    var body: some View {
        NavigationStack {
            InkCanvas(canvas: canvas, picker: picker, empty: $empty)
                .ignoresSafeArea(edges: .bottom)
                .navigationTitle("手書き")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("キャンセル") { if empty { dismiss() } else { asking = true } }
                            .confirmationDialog("手書きを捨てますか？", isPresented: $asking, titleVisibility: .visible) {
                                Button("捨てる", role: .destructive) { dismiss() }
                            }
                    }
                    ToolbarItem(placement: .confirmationAction) {
                        Button("完了") { finish() }.disabled(empty)
                    }
                }
        }
        .preferredColorScheme(.light) // white paper, in this cover only
        .task { canvas.becomeFirstResponder() } // the tool picker shows with it
    }

    private func finish() {
        let d = canvas.drawing
        let r = d.bounds.insetBy(dx: -16, dy: -16)
        let f = UIGraphicsImageRendererFormat()
        f.scale = min(2, 2048 / max(r.width, r.height)) // sharp at the board's 2× zoom, 2048 px across at most
        f.opaque = true
        f.preferredRange = .standard // 8 bits a channel: a wide-color 16 is twice the bytes for black on white
        let png = UIGraphicsImageRenderer(size: r.size, format: f).pngData { c in
            UIColor.white.setFill()
            c.fill(CGRect(origin: .zero, size: r.size))
            UITraitCollection(userInterfaceStyle: .light).performAsCurrent { d.image(from: r, scale: f.scale).draw(at: .zero) }
        }
        done(png, r.size)
        dismiss()
    }
}

/// PencilKit's canvas: any finger draws (by default only Apple Pencil does while the tool picker is hidden)
private struct InkCanvas: UIViewRepresentable {
    let canvas: PKCanvasView
    let picker: PKToolPicker
    @Binding var empty: Bool

    func makeUIView(context: Context) -> PKCanvasView {
        canvas.drawingPolicy = .anyInput
        canvas.overrideUserInterfaceStyle = .light
        canvas.backgroundColor = .white
        canvas.isOpaque = true
        canvas.delegate = context.coordinator
        picker.colorUserInterfaceStyle = .light
        picker.overrideUserInterfaceStyle = .light
        picker.addObserver(canvas)
        picker.setVisible(true, forFirstResponder: canvas)
        return canvas
    }

    func updateUIView(_ canvas: PKCanvasView, context: Context) {}

    func makeCoordinator() -> Coordinator { Coordinator(empty: $empty) }

    @MainActor final class Coordinator: NSObject, PKCanvasViewDelegate {
        let empty: Binding<Bool>
        init(empty: Binding<Bool>) { self.empty = empty }
        func canvasViewDrawingDidChange(_ canvas: PKCanvasView) { empty.wrappedValue = canvas.drawing.strokes.isEmpty }
    }
}
