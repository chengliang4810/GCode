// Offline recognizer adapted from Alma Artifacts/LocalASR.swift.
import AVFoundation
import SwiftUI
import UIKit
import SherpaOnnxC

private final class CStrings {
    private var owned: [UnsafeMutablePointer<CChar>] = []
    func callAsFunction(_ s: String) -> UnsafePointer<CChar> {
        let p = strdup(s)!
        owned.append(p)
        return UnsafePointer(p)
    }
    deinit { owned.forEach { free($0) } }
}

/// A model that hears a whole stretch of audio at once.
final class OfflineASR: @unchecked Sendable {
    private let handle: OpaquePointer

    private init?(threads: Int32, _ configure: (inout SherpaOnnxOfflineRecognizerConfig, CStrings) -> Void) {
        let c = CStrings()
        var config = SherpaOnnxOfflineRecognizerConfig()
        config.feat_config.sample_rate = 16000
        config.feat_config.feature_dim = 80
        config.model_config.num_threads = threads
        config.model_config.provider = c("cpu")
        config.model_config.debug = 0
        config.decoding_method = c("greedy_search")
        configure(&config, c)
        guard let handle = SherpaOnnxCreateOfflineRecognizer(&config) else { return nil }
        self.handle = handle
    }

    static func senseVoice() -> OfflineASR? {
        guard let path = Bundle.main.path(forResource: "model.int8", ofType: "onnx"),
              let tokens = Bundle.main.path(forResource: "tokens", ofType: "txt") else { return nil }
        return OfflineASR(threads: 2) { config, c in
            config.model_config.sense_voice.model = c(path)
            config.model_config.sense_voice.language = c("auto")
            config.model_config.sense_voice.use_itn = 1
            config.model_config.tokens = c(tokens)
        }
    }

    deinit { SherpaOnnxDestroyOfflineRecognizer(handle) }

    func transcribe(_ samples: [Float]) -> String {
        guard let stream = SherpaOnnxCreateOfflineStream(handle) else { return "" }
        defer { SherpaOnnxDestroyOfflineStream(stream) }
        samples.withUnsafeBufferPointer { buf in
            SherpaOnnxAcceptWaveformOffline(stream, 16000, buf.baseAddress, Int32(buf.count))
        }
        SherpaOnnxDecodeOfflineStream(handle, stream)
        guard let result = SherpaOnnxGetOfflineStreamResult(stream) else { return "" }
        defer { SherpaOnnxDestroyOfflineRecognizerResult(result) }
        guard let text = result.pointee.text else { return "" }
        return String(cString: text).trimmingCharacters(in: .whitespacesAndNewlines)
    }
}


struct LocalDictation: View {
    @Binding var draft: String
    @Environment(\.scenePhase) private var phase
    @State private var recorder: AVAudioRecorder?
    @State private var job: Task<Void, Never>?
    @State private var problem = ""

    @FocusState.Binding var editing: Bool
    @State private var holding = false

    var body: some View {
        TextField(holding ? "松开转文字" : editing ? "发送消息" : "轻点输入，按住说话",
                  text: $draft, axis: .vertical)
            .lineLimit(1...6).textFieldStyle(.plain).focused($editing)
            .foregroundStyle(Theme.Text.primary).frame(minHeight: 44)
            .overlay {
                if !editing {
                    DictationTouch(tap: { editing = true }, hold: { state in
                        switch state {
                        case .began:
                            guard job == nil else { return }
                            holding = true
                            start()
                        case .ended:
                            guard holding else { return }
                            holding = false
                            if recorder != nil { finish() } else { cancel() }
                        case .cancelled, .failed:
                            if holding { cancel() }
                        default: break
                        }
                    }).accessibilityHidden(true)
                }
            }
        Button {
            if recorder != nil { finish() } else { start() }
        } label: {
            if recorder != nil { Image(systemName: "stop.circle.fill").foregroundStyle(.red) }
            else if job != nil { ProgressView() }
            else { Image(systemName: "mic") }
        }
        .buttonStyle(ComposerPressStyle())
        .accessibilityLabel(recorder == nil ? "本地语音输入" : "停止录音并转写")
        .disabled(holding || (job != nil && recorder == nil))
        .onDisappear { cancel() }
        .onChange(of: phase) { _, next in if next == .background { cancel() } }
        .alert("语音输入", isPresented: Binding(get: { !problem.isEmpty }, set: { if !$0 { problem = "" } })) {
            Button("确定") { problem = "" }
        } message: { Text(problem) }
    }

    func cancel() {
        holding = false
        job?.cancel()
        job = nil
        if let recorder {
            recorder.stop()
            recorder.deleteRecording()
            self.recorder = nil
            try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
        }
    }

    func start() {
        job = Task { @MainActor in
            let allowed = await AVAudioApplication.requestRecordPermission()
            guard !Task.isCancelled else { return }
            guard allowed else { holding = false; problem = "请允许麦克风权限"; job = nil; return }
            let session = AVAudioSession.sharedInstance()
            do {
                try session.setCategory(.record, mode: .measurement)
                try session.setActive(true)
                let url = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString + ".wav")
                let r = try AVAudioRecorder(url: url, settings: [
                    AVFormatIDKey: kAudioFormatLinearPCM, AVSampleRateKey: 16000,
                    AVNumberOfChannelsKey: 1, AVLinearPCMBitDepthKey: 16
                ])
                recorder = r
                guard r.record(forDuration: 30) else { throw CocoaError(.fileWriteUnknown) }
                try await Task.sleep(for: .seconds(30))
                if !Task.isCancelled { finish() }
            } catch is CancellationError {} catch {
                cancel()
                try? session.setActive(false)
                problem = error.localizedDescription
            }
        }
    }

    func finish() {
        guard let r = recorder else { return }
        holding = false
        job?.cancel()
        r.stop()
        recorder = nil
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
        let url = r.url
        job = Task { @MainActor in
            let text = await Task.detached {
                defer { try? FileManager.default.removeItem(at: url) }
                guard let file = try? AVAudioFile(forReading: url),
                      file.length > 3200,
                      let buffer = AVAudioPCMBuffer(pcmFormat: file.processingFormat, frameCapacity: AVAudioFrameCount(file.length)),
                      (try? file.read(into: buffer)) != nil,
                      let data = buffer.floatChannelData?[0],
                      let engine = OfflineASR.senseVoice() else { return "" }
                return engine.transcribe(Array(UnsafeBufferPointer(start: data, count: Int(buffer.frameLength))))
            }.value
            guard !Task.isCancelled else { return }
            job = nil
            if text.isEmpty { problem = "未识别到语音" } else { draft += text }
        }
    }
}

private struct DictationTouch: UIViewRepresentable {
    var tap: () -> Void
    var hold: (UIGestureRecognizer.State) -> Void

    final class Coordinator: NSObject {
        var owner: DictationTouch
        init(_ owner: DictationTouch) { self.owner = owner }
        @objc func tapped() { owner.tap() }
        @objc func pressed(_ gesture: UILongPressGestureRecognizer) { owner.hold(gesture.state) }
    }

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeUIView(context: Context) -> UIView {
        let view = UIView()
        let press = UILongPressGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.pressed(_:)))
        let tap = UITapGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.tapped))
        tap.require(toFail: press)
        view.addGestureRecognizer(press)
        view.addGestureRecognizer(tap)
        return view
    }

    func updateUIView(_ view: UIView, context: Context) { context.coordinator.owner = self }
}
