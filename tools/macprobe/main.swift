// macprobe: window lookup and synthetic input for scripts/bench-memory-macos.sh (ticket #24).
// QA tooling only: it never ships and is not part of the Go module build.
//
//   macprobe wait  PID TIMEOUT_MS      print "epoch_ms windowID x y w h" when PID shows a window
//   macprobe click X Y                 left click at screen point (X, Y)
//   macprobe scroll X Y COUNT DELTA    COUNT pixel-scroll events of DELTA px at (X, Y)
//
// Posting input needs the Accessibility permission of the calling process; without it the
// events are dropped silently, which the driver script detects by checking the thread opened.
import CoreGraphics
import Foundation

func nowMillis() -> Int64 { Int64(Date().timeIntervalSince1970 * 1000) }

func number(_ value: Any?) -> Double { (value as? NSNumber)?.doubleValue ?? 0 }

/// The first on-screen normal-layer window of the process wider than a menu or tooltip.
func findWindow(pid: Int32) -> (id: Int, x: Double, y: Double, w: Double, h: Double)? {
    guard let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly], kCGNullWindowID) as? [[String: Any]] else {
        return nil
    }
    for window in list {
        guard Int32(number(window[kCGWindowOwnerPID as String])) == pid,
              Int(number(window[kCGWindowLayer as String])) == 0,
              let bounds = window[kCGWindowBounds as String] as? [String: Any],
              number(bounds["Width"]) >= 300
        else { continue }
        return (Int(number(window[kCGWindowNumber as String])),
                number(bounds["X"]), number(bounds["Y"]),
                number(bounds["Width"]), number(bounds["Height"]))
    }
    return nil
}

func post(_ event: CGEvent?) { event?.post(tap: .cghidEventTap) }

func move(to point: CGPoint) {
    post(CGEvent(mouseEventSource: nil, mouseType: .mouseMoved, mouseCursorPosition: point, mouseButton: .left))
    usleep(50_000)
}

let args = CommandLine.arguments
guard args.count >= 2 else {
    FileHandle.standardError.write(Data("usage: macprobe wait|click|scroll ...\n".utf8))
    exit(2)
}

switch args[1] {
case "wait" where args.count == 4:
    let pid = Int32(args[2]) ?? 0
    let deadline = nowMillis() + (Int64(args[3]) ?? 0)
    while nowMillis() < deadline {
        if let w = findWindow(pid: pid) {
            print("\(nowMillis()) \(w.id) \(Int(w.x)) \(Int(w.y)) \(Int(w.w)) \(Int(w.h))")
            exit(0)
        }
        usleep(5_000)
    }
    exit(1)
case "click" where args.count == 4:
    let point = CGPoint(x: Double(args[2]) ?? 0, y: Double(args[3]) ?? 0)
    move(to: point)
    post(CGEvent(mouseEventSource: nil, mouseType: .leftMouseDown, mouseCursorPosition: point, mouseButton: .left))
    usleep(50_000)
    post(CGEvent(mouseEventSource: nil, mouseType: .leftMouseUp, mouseCursorPosition: point, mouseButton: .left))
case "scroll" where args.count == 6:
    move(to: CGPoint(x: Double(args[2]) ?? 0, y: Double(args[3]) ?? 0))
    let count = Int(args[4]) ?? 0
    let delta = Int32(args[5]) ?? 0
    for _ in 0..<count {
        post(CGEvent(scrollWheelEvent2Source: nil, units: .pixel, wheelCount: 1, wheel1: delta, wheel2: 0, wheel3: 0))
        usleep(2_000)
    }
default:
    FileHandle.standardError.write(Data("bad arguments\n".utf8))
    exit(2)
}
