import AVFoundation
import SwiftUI
import UIKit
import WebKit

struct ContentView: View {
    var body: some View {
        ChronoWebView()
            .background(Color(red: 10.0 / 255.0, green: 14.0 / 255.0, blue: 23.0 / 255.0))
    }
}

struct ChronoWebView: UIViewRepresentable {
    func makeCoordinator() -> Coordinator {
        Coordinator()
    }

    func makeUIView(context: Context) -> WKWebView {
        let contentController = WKUserContentController()
        contentController.add(context.coordinator, name: "chronoIOS")

        let config = WKWebViewConfiguration()
        config.userContentController = contentController
        config.allowsInlineMediaPlayback = true
        config.mediaTypesRequiringUserActionForPlayback = []

        let webView = WKWebView(frame: .zero, configuration: config)
        webView.isOpaque = false
        webView.backgroundColor = UIColor(red: 10.0 / 255.0, green: 14.0 / 255.0, blue: 23.0 / 255.0, alpha: 1.0)
        webView.scrollView.backgroundColor = webView.backgroundColor
        context.coordinator.webView = webView

        if let htmlURL = Bundle.main.url(forResource: "index", withExtension: "html") {
            webView.loadFileURL(htmlURL, allowingReadAccessTo: htmlURL.deletingLastPathComponent())
        }
        return webView
    }

    func updateUIView(_ uiView: WKWebView, context: Context) {}

    final class Coordinator: NSObject, WKScriptMessageHandler {
        weak var webView: WKWebView?
        private let synthesizer = AVSpeechSynthesizer()

        func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
            guard let body = message.body as? [String: Any],
                  let action = body["action"] as? String else { return }

            switch action {
            case "keepScreenOn":
                let enabled = body["enabled"] as? Bool ?? false
                DispatchQueue.main.async {
                    UIApplication.shared.isIdleTimerDisabled = enabled
                }
            case "speak":
                if let text = body["text"] as? String, !text.isEmpty {
                    DispatchQueue.main.async {
                        self.synthesizer.stopSpeaking(at: .immediate)
                        let utterance = AVSpeechUtterance(string: text)
                        utterance.voice = AVSpeechSynthesisVoice(language: "zh-CN")
                        utterance.rate = 0.54
                        self.synthesizer.speak(utterance)
                    }
                }
            case "vibrate":
                DispatchQueue.main.async {
                    let generator = UIImpactFeedbackGenerator(style: .heavy)
                    generator.prepare()
                    generator.impactOccurred()
                }
            default:
                break
            }
        }
    }
}
