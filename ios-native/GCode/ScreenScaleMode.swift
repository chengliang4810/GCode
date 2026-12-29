// Adapted from Alma ScreenDisplayMode.swift (MIT).
import SwiftUI
enum ScreenScaleMode: String, CaseIterable, Identifiable, Sendable {
    case fit
    case fill
    case original

    var id: String { rawValue }

    var title: String {
        switch self {
        case .fit: "适应"
        case .fill: "填充"
        case .original: "1:1"
        }
    }
    /// Base picture size at `zoom.scale == 1` inside `room` (points).
    /// Always preserves `aspect` so both JPEG stills and WebRTC video layers
    /// fill the picture box edge to edge without distortion or inner bars.
    nonisolated func contentSize(aspect: CGFloat, in room: CGSize, displaySize: CGSize) -> CGSize {
        guard room.width > 0, room.height > 0, aspect > 0, aspect.isFinite else { return .zero }
        switch self {
        case .fit:
            if room.width / room.height > aspect {
                return CGSize(width: room.height * aspect, height: room.height)
            }
            return CGSize(width: room.width, height: room.width / aspect)
        case .fill:
            if room.width / room.height > aspect {
                return CGSize(width: room.width, height: room.width / aspect)
            }
            return CGSize(width: room.height * aspect, height: room.height)
        case .original:
            guard displaySize.width > 0, displaySize.height > 0 else {
                return Self.fit.contentSize(aspect: aspect, in: room, displaySize: .zero)
            }
            let displayAspect = displaySize.width / displaySize.height
            if abs(displayAspect - aspect) <= aspect * 0.02 {
                return displaySize
            }
            return CGSize(width: displaySize.width, height: displaySize.width / aspect)
        }
    }
}
