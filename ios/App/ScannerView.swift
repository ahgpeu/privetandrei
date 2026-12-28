import AVFoundation
import SwiftUI

/// The camera looking for a QR code: gives the first one's text, once.
struct ScannerView: View {
    let found: (String) -> Void
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        ZStack(alignment: .bottom) {
            Camera(found: found).ignoresSafeArea()
            VStack(spacing: 16) {
                Text("Наведите камеру на QR-код").font(.headline).foregroundStyle(.white).shadow(radius: 4)
                Button("Отмена") { dismiss() }.buttonStyle(AppButton(kind: .tonal))
            }
            .padding(24)
        }
        .background(.black)
    }
}

private struct Camera: UIViewRepresentable {
    let found: (String) -> Void

    func makeCoordinator() -> Reader { Reader(found: found) }

    func makeUIView(context: Context) -> Preview {
        let view = Preview()
        view.layer.session = context.coordinator.session
        view.layer.videoGravity = .resizeAspectFill
        context.coordinator.start()
        return view
    }

    func updateUIView(_ view: Preview, context: Context) {}

    static func dismantleUIView(_ view: Preview, coordinator: Reader) { coordinator.stop() }

    final class Preview: UIView {
        override static var layerClass: AnyClass { AVCaptureVideoPreviewLayer.self }
        override var layer: AVCaptureVideoPreviewLayer { super.layer as! AVCaptureVideoPreviewLayer }
    }

    final class Reader: NSObject, AVCaptureMetadataOutputObjectsDelegate {
        let session = AVCaptureSession()
        private let queue = DispatchQueue(label: "scanner") // starting and stopping block for a while
        private var found: ((String) -> Void)?

        init(found: @escaping (String) -> Void) { self.found = found }

        func start() {
            queue.async { [self] in
                let output = AVCaptureMetadataOutput()
                guard let camera = AVCaptureDevice.default(for: .video), let input = try? AVCaptureDeviceInput(device: camera),
                      session.canAddInput(input), session.canAddOutput(output) else { return }
                session.beginConfiguration()
                if session.canSetSessionPreset(.hd1920x1080) { session.sessionPreset = .hd1920x1080 } // a link makes a dense code
                session.addInput(input)
                session.addOutput(output)
                output.setMetadataObjectsDelegate(self, queue: .main)
                output.metadataObjectTypes = [.qr]
                session.commitConfiguration()
                session.startRunning()
            }
        }

        func stop() { queue.async { [self] in session.stopRunning() } }

        func metadataOutput(_ output: AVCaptureMetadataOutput, didOutput objects: [AVMetadataObject], from connection: AVCaptureConnection) {
            guard let text = objects.lazy.compactMap({ ($0 as? AVMetadataMachineReadableCodeObject)?.stringValue }).first, let found else { return }
            self.found = nil // the same code is seen many times a second
            found(text)
        }
    }
}
