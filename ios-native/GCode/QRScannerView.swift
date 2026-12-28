// Full-screen QR scanner. AVFoundation only; the preview is a bare
// UIView-backed layer and the reticle is drawn by SwiftUI on top.

import AVFoundation
import SwiftUI
import UIKit

struct QRScannerView: View {
    let onCode: @MainActor (String) -> Void
    let onCancel: () -> Void
    @State private var denied = false

    var body: some View {
        ZStack {
            Color.black.ignoresSafeArea()
            if denied {
                VStack(spacing: 12) {
                    Image(systemName: "camera.fill").font(.largeTitle).foregroundStyle(.secondary)
                    Text("无法使用相机").font(.headline)
                    Text("请在设置中允许相机权限，或返回粘贴配对链接。")
                        .font(.subheadline).foregroundStyle(.secondary).multilineTextAlignment(.center)
                    Button("打开设置") {
                        if let url = URL(string: UIApplication.openSettingsURLString) { UIApplication.shared.open(url) }
                    }.buttonStyle(.bordered)
                }
                .foregroundStyle(.white)
                .padding(32)
            } else {
                CameraPreview(onCode: onCode, onDenied: { denied = true })
                    .ignoresSafeArea()
                Reticle()
            }
            VStack {
                HStack {
                    Button(action: onCancel) {
                        Image(systemName: "xmark")
                            .font(.body.weight(.semibold))
                            .foregroundStyle(.white)
                            .frame(width: 36, height: 36)
                            .background(.black.opacity(0.4), in: Circle())
                    }
                    .padding()
                    Spacer()
                }
                Spacer()
                Text("扫描电脑上 GCode 的配对二维码")
                    .font(.footnote)
                    .foregroundStyle(.white.opacity(0.85))
                    .padding(.bottom, 40)
            }
        }
        .statusBarHidden()
    }
}

private struct Reticle: View {
    var body: some View {
        RoundedRectangle(cornerRadius: 24, style: .continuous)
            .strokeBorder(.white.opacity(0.9), lineWidth: 2)
            .frame(width: 240, height: 240)
    }
}

private struct CameraPreview: UIViewRepresentable {
    let onCode: @MainActor (String) -> Void
    let onDenied: @MainActor () -> Void

    func makeCoordinator() -> Coordinator { Coordinator(onCode: onCode, onDenied: onDenied) }

    func makeUIView(context: Context) -> PreviewView {
        let view = PreviewView()
        context.coordinator.start(in: view)
        return view
    }

    func updateUIView(_ uiView: PreviewView, context: Context) {}

    static func dismantleUIView(_ uiView: PreviewView, coordinator: Coordinator) {
        coordinator.stop()
    }

    final class PreviewView: UIView {
        override class var layerClass: AnyClass { AVCaptureVideoPreviewLayer.self }
        var previewLayer: AVCaptureVideoPreviewLayer { layer as! AVCaptureVideoPreviewLayer }
    }

    final class Coordinator: NSObject, AVCaptureMetadataOutputObjectsDelegate {
        private let session = AVCaptureSession()
        private let queue = DispatchQueue(label: "dev.gcode.mobile.qr")
        private let onCode: @MainActor (String) -> Void
        private let onDenied: @MainActor () -> Void
        private var fired = false
        private var stopped = false

        init(onCode: @escaping @MainActor (String) -> Void, onDenied: @escaping @MainActor () -> Void) {
            self.onCode = onCode
            self.onDenied = onDenied
        }

        func start(in view: PreviewView) {
            view.previewLayer.session = session
            view.previewLayer.videoGravity = .resizeAspectFill
            AVCaptureDevice.requestAccess(for: .video) { [weak self] granted in
                guard let self else { return }
                guard granted else { DispatchQueue.main.async(execute: self.onDenied); return }
                self.queue.async { self.configure() }
            }
        }

        private func configure() {
            guard !stopped else { return }
            session.beginConfiguration()
            defer { session.commitConfiguration() }
            guard let device = AVCaptureDevice.default(for: .video),
                  let input = try? AVCaptureDeviceInput(device: device),
                  session.canAddInput(input) else { DispatchQueue.main.async(execute: onDenied); return }
            session.addInput(input)
            let output = AVCaptureMetadataOutput()
            guard session.canAddOutput(output) else { DispatchQueue.main.async(execute: onDenied); return }
            session.addOutput(output)
            output.setMetadataObjectsDelegate(self, queue: .main)
            output.metadataObjectTypes = [.qr]
            queue.async { if !self.stopped { self.session.startRunning() } }
        }

        func stop() {
            fired = true
            queue.async { self.stopped = true; if self.session.isRunning { self.session.stopRunning() } }
        }

        func metadataOutput(_ output: AVCaptureMetadataOutput,
                            didOutput objects: [AVMetadataObject],
                            from connection: AVCaptureConnection) {
            guard !fired,
                  let obj = objects.first as? AVMetadataMachineReadableCodeObject,
                  let value = obj.stringValue else { return }
            fired = true
            stop()
            let onCode = onCode
            Task { @MainActor in
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
                onCode(value)
            }
        }
    }
}
