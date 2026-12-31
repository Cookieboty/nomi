import AVFoundation
import Flutter
import Network
import Speech
import UIKit
import UserNotifications
#if canImport(ActivityKit)
import ActivityKit
#endif

private final class ReminderNotificationDelegate: NSObject, UNUserNotificationCenterDelegate {
  weak var fallback: UNUserNotificationCenterDelegate?
  var onSelectSession: ((String) -> Void)?

  func userNotificationCenter(
    _ center: UNUserNotificationCenter,
    willPresent notification: UNNotification,
    withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void
  ) {
    if notification.request.identifier.hasPrefix("nomi.reminder.") {
      completionHandler([])
      return
    }
    if let fallback = fallback, fallback.responds(to: #selector(UNUserNotificationCenterDelegate.userNotificationCenter(_:willPresent:withCompletionHandler:))) {
      fallback.userNotificationCenter?(center, willPresent: notification, withCompletionHandler: completionHandler)
      return
    }
    if #available(iOS 14.0, *) {
      completionHandler([.banner, .sound])
    } else {
      completionHandler([.alert, .sound])
    }
  }

  func userNotificationCenter(
    _ center: UNUserNotificationCenter,
    didReceive response: UNNotificationResponse,
    withCompletionHandler completionHandler: @escaping () -> Void
  ) {
    let info = response.notification.request.content.userInfo
    if let sid = info["sessionId"] as? String, !sid.isEmpty {
      onSelectSession?(sid)
      completionHandler()
      return
    }
    if let fallback = fallback, fallback.responds(to: #selector(UNUserNotificationCenterDelegate.userNotificationCenter(_:didReceive:withCompletionHandler:))) {
      fallback.userNotificationCenter?(center, didReceive: response, withCompletionHandler: completionHandler)
      return
    }
    completionHandler()
  }
}

@main
@objc class AppDelegate: FlutterAppDelegate, FlutterImplicitEngineDelegate {
  private var liveChannel: FlutterMethodChannel?
  private var backgroundChannel: FlutterMethodChannel?
  private var speechChannel: FlutterMethodChannel?
  private var networkChannel: FlutterMethodChannel?
  private var pickerChannel: FlutterMethodChannel?
  private var reminderDelegate: ReminderNotificationDelegate?
  private var pendingOpenSessionId: String?
  private var pathMonitor: Any?
  private var lastNetworkSignature: String?
  private var bgTaskId: UIBackgroundTaskIdentifier = .invalid

  private var audioEngine: AVAudioEngine?
  private var audioRecorder: AVAudioRecorder?
  private var recordedWavUrl: URL?
  private var recognitionRequest: SFSpeechAudioBufferRecognitionRequest?
  private var recognitionTask: SFSpeechRecognitionTask?
  private var recognizer: SFSpeechRecognizer?

  override func application(
    _ application: UIApplication,
    didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?
  ) -> Bool {
    let center = UNUserNotificationCenter.current()
    let delegate = ReminderNotificationDelegate()
    delegate.fallback = center.delegate
    delegate.onSelectSession = { [weak self] sid in
      DispatchQueue.main.async {
        guard let self = self else { return }
        if let ch = self.liveChannel {
          ch.invokeMethod("onOpenSession", arguments: ["sessionId": sid])
        } else {
          self.pendingOpenSessionId = sid
        }
      }
    }
    self.reminderDelegate = delegate
    center.delegate = delegate
    return super.application(application, didFinishLaunchingWithOptions: launchOptions)
  }

  func didInitializeImplicitFlutterEngine(_ engineBridge: FlutterImplicitEngineBridge) {
    GeneratedPluginRegistrant.register(with: engineBridge.pluginRegistry)
    let messenger = engineBridge.applicationRegistrar.messenger()

    let live = FlutterMethodChannel(name: "nomi/live_activity", binaryMessenger: messenger)
    self.liveChannel = live
    live.setMethodCallHandler { [weak self] call, result in
      self?.handleLiveActivity(call: call, result: result)
    }

    let bg = FlutterMethodChannel(name: "nomi/background", binaryMessenger: messenger)
    self.backgroundChannel = bg
    bg.setMethodCallHandler { [weak self] call, result in
      self?.handleBackground(call: call, result: result)
    }

    let speech = FlutterMethodChannel(name: "nomi/speech", binaryMessenger: messenger)
    self.speechChannel = speech
    speech.setMethodCallHandler { [weak self] call, result in
      self?.handleSpeech(call: call, result: result)
    }

    let picker = FlutterMethodChannel(name: "nomi/picker", binaryMessenger: messenger)
    self.pickerChannel = picker
    picker.setMethodCallHandler { [weak self] call, result in
      self?.handlePicker(call: call, result: result)
    }

    let net = FlutterMethodChannel(name: "nomi/network", binaryMessenger: messenger)
    self.networkChannel = net
    startNetworkMonitor()

    if let sid = pendingOpenSessionId, !sid.isEmpty {
      pendingOpenSessionId = nil
      DispatchQueue.main.async {
        live.invokeMethod("onOpenSession", arguments: ["sessionId": sid])
      }
    }
  }

  private func startNetworkMonitor() {
    if #available(iOS 12.0, *) {
      if pathMonitor != nil { return }
      let monitor = NWPathMonitor()
      monitor.pathUpdateHandler = { [weak self] path in
        guard let self = self else { return }
        let hasNetwork = path.status == .satisfied
        let transport: String
        if !hasNetwork {
          transport = "none"
        } else if path.usesInterfaceType(.wifi) {
          transport = "wifi"
        } else if path.usesInterfaceType(.wiredEthernet) {
          transport = "ethernet"
        } else if path.usesInterfaceType(.cellular) {
          transport = "cellular"
        } else {
          transport = "other"
        }
        let ifaces = path.availableInterfaces.map { $0.name }.sorted().joined(separator: ",")
        let sig = "\(hasNetwork):\(transport):\(ifaces)"
        DispatchQueue.main.async {
          if self.lastNetworkSignature == nil {
            // Skip initial baseline callback at cold start; notify only on actual transitions.
            self.lastNetworkSignature = sig
            return
          }
          if self.lastNetworkSignature == sig { return }
          self.lastNetworkSignature = sig
          self.networkChannel?.invokeMethod("onNetworkChanged", arguments: [
            "hasNetwork": hasNetwork,
            "transport": transport,
          ])
        }
      }
      monitor.start(queue: DispatchQueue(label: "agents.nomi.networkMonitor"))
      self.pathMonitor = monitor
    }
  }

  // MARK: - Background Keep-Alive & Local Reminders

  private func handleBackground(call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "beginBackgroundTask":
      DispatchQueue.main.async { [weak self] in
        guard let self = self else {
          result(false)
          return
        }
        self.endIosBackgroundTask()
        var taskId: UIBackgroundTaskIdentifier = .invalid
        taskId = UIApplication.shared.beginBackgroundTask(withName: "nomi.mobile.keepalive") { [weak self] in
          DispatchQueue.main.async {
            guard let self = self else { return }
            self.backgroundChannel?.invokeMethod("onBackgroundExpiring", arguments: nil)
            if self.bgTaskId == taskId && taskId != .invalid {
              UIApplication.shared.endBackgroundTask(taskId)
              self.bgTaskId = .invalid
            } else if taskId != .invalid {
              UIApplication.shared.endBackgroundTask(taskId)
            }
          }
        }
        self.bgTaskId = taskId
        result(taskId != .invalid)
      }
    case "endBackgroundTask":
      DispatchQueue.main.async { [weak self] in
        self?.endIosBackgroundTask()
        result(true)
      }
    case "startForegroundService":
      result(false)
    case "stopForegroundService":
      result(true)
    case "notifyReminder":
      guard let args = call.arguments as? [String: Any] else {
        result(false)
        return
      }
      let sessionId = args["sessionId"] as? String ?? ""
      let title = (args["title"] as? String)?.isEmpty == false ? (args["title"] as! String) : "Nomi"
      let body = args["body"] as? String ?? ""
      guard !body.isEmpty else {
        result(false)
        return
      }
      let center = UNUserNotificationCenter.current()
      center.getNotificationSettings { settings in
        let ok = settings.authorizationStatus == .authorized || settings.authorizationStatus == .provisional
        guard ok else {
          result(false)
          return
        }
        let content = UNMutableNotificationContent()
        content.title = title
        content.body = body
        content.sound = .default
        if !sessionId.isEmpty {
          content.userInfo = ["sessionId": sessionId]
        }
        let req = UNNotificationRequest(
          identifier: "nomi.reminder.\(sessionId)",
          content: content,
          trigger: nil
        )
        center.add(req) { err in
          result(err == nil)
        }
      }
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  private func endIosBackgroundTask() {
    if bgTaskId != .invalid {
      UIApplication.shared.endBackgroundTask(bgTaskId)
      bgTaskId = .invalid
    }
  }

  // MARK: - Live Activity & Dynamic Island

  private func queryLiveCapabilities(completion: @escaping ([String: Any]) -> Void) {
    UNUserNotificationCenter.current().getNotificationSettings { settings in
      let notifGranted: Bool
      if #available(iOS 14.0, *) {
        notifGranted = settings.authorizationStatus == .authorized
          || settings.authorizationStatus == .provisional
          || settings.authorizationStatus == .ephemeral
      } else {
        notifGranted = settings.authorizationStatus == .authorized
          || settings.authorizationStatus == .provisional
      }
      var liveEnabled = false
      #if canImport(ActivityKit)
      if #available(iOS 16.2, *) {
        liveEnabled = ActivityAuthorizationInfo().areActivitiesEnabled
      }
      #endif
      DispatchQueue.main.async {
        completion([
          "notificationGranted": notifGranted,
          "canPostPromoted": liveEnabled,
          "nativeLiveUpdates": liveEnabled,
          "ignoringBatteryOptimizations": false,
          "manufacturer": "Apple",
          "brand": "Apple",
          "oemFamily": "apple",
          "sdkInt": 0,
        ])
      }
    }
  }

  private func openAppSettings(result: @escaping FlutterResult) {
    DispatchQueue.main.async {
      guard let url = URL(string: UIApplication.openSettingsURLString),
            UIApplication.shared.canOpenURL(url) else {
        result(false)
        return
      }
      UIApplication.shared.open(url, options: [:]) { ok in
        result(ok)
      }
    }
  }

  private func handleLiveActivity(call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "isSupported":
      #if canImport(ActivityKit)
      if #available(iOS 16.2, *) {
        result(ActivityAuthorizationInfo().areActivitiesEnabled)
        return
      }
      #endif
      result(false)
    case "getCapabilities":
      queryLiveCapabilities { caps in
        result(caps)
      }
    case "requestPermission":
      UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound]) { [weak self] granted, _ in
        self?.queryLiveCapabilities { caps in
          self?.liveChannel?.invokeMethod("onCapabilitiesChanged", arguments: caps)
          let liveEnabled = (caps["nativeLiveUpdates"] as? Bool) ?? false
          result(granted || liveEnabled)
        }
      }
    case "openAppDetailsSettings", "openPromotedSettings", "openOemBackgroundSettings":
      openAppSettings(result: result)
    case "sync":
      guard let args = call.arguments as? [String: Any] else {
        result(false)
        return
      }
      syncLiveActivity(args: args, result: result)
    case "end":
      endLiveActivities(result: result)
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  private func syncLiveActivity(args: [String: Any], result: @escaping FlutterResult) {
    #if canImport(ActivityKit)
    if #available(iOS 16.2, *) {
      guard ActivityAuthorizationInfo().areActivitiesEnabled else {
        result(false)
        return
      }
      let state = NomiActivityAttributes.ContentState(
        status: args["status"] as? String ?? "idle",
        sessionId: args["sessionId"] as? String ?? "",
        sessionTitle: args["sessionTitle"] as? String ?? "",
        backend: args["backend"] as? String ?? "",
        hostName: args["hostName"] as? String ?? "",
        stepSummary: args["stepSummary"] as? String ?? "",
        runningCount: args["runningCount"] as? Int ?? 0,
        approvalCount: args["approvalCount"] as? Int ?? 0,
        canQuickApprove: args["canQuickApprove"] as? Bool ?? false,
        badgeText: args["badgeText"] as? String ?? "",
        updatedAtMs: (args["updatedAtMs"] as? NSNumber)?.int64Value
          ?? Int64(Date().timeIntervalSince1970 * 1000)
      )
      Task {
        let existing = Activity<NomiActivityAttributes>.activities
        if let first = existing.first {
          await first.update(ActivityContent(state: state, staleDate: Date().addingTimeInterval(300)))
          result(true)
          return
        }
        do {
          _ = try Activity.request(
            attributes: NomiActivityAttributes(appName: "Nomi"),
            content: ActivityContent(state: state, staleDate: Date().addingTimeInterval(300)),
            pushType: nil
          )
          result(true)
        } catch {
          result(false)
        }
      }
      return
    }
    #endif
    result(false)
  }

  private func endLiveActivities(result: @escaping FlutterResult) {
    #if canImport(ActivityKit)
    if #available(iOS 16.2, *) {
      let activities = Activity<NomiActivityAttributes>.activities
      if activities.isEmpty {
        result(true)
        return
      }
      Task {
        for activity in activities {
          await activity.end(nil, dismissalPolicy: .immediate)
        }
        result(true)
      }
      return
    }
    #endif
    result(true)
  }

  // MARK: - Native Speech Recognition & WAV Fallback

  private func handleSpeech(call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "isAvailable":
      result(true)
    case "start":
      let loc = (call.arguments as? [String: Any])?["locale"] as? String
      startSpeech(localeId: loc, result: result)
    case "stop":
      stopSpeechEngine(cancel: false)
      result(true)
    case "cancel":
      stopSpeechEngine(cancel: true)
      result(true)
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  private func requestMicPermission(completion: @escaping (Bool) -> Void) {
    #if compiler(>=5.9)
    if #available(iOS 17.0, *) {
      AVAudioApplication.requestRecordPermission { micGranted in
        completion(micGranted)
      }
      return
    }
    #endif
    AVAudioSession.sharedInstance().requestRecordPermission { micGranted in
      completion(micGranted)
    }
  }

  private func startSpeech(localeId: String?, result: @escaping FlutterResult) {
    requestMicPermission { [weak self] micGranted in
      guard let self = self else { return }
      guard micGranted else {
        DispatchQueue.main.async {
          result(FlutterError(code: "PERMISSION_DENIED", message: "Microphone permission denied", details: nil))
        }
        return
      }
      SFSpeechRecognizer.requestAuthorization { authStatus in
        DispatchQueue.main.async {
          let locale = Locale(identifier: (localeId?.isEmpty == false) ? localeId! : Locale.current.identifier)
          if authStatus == .authorized,
             let speechRec = SFSpeechRecognizer(locale: locale),
             speechRec.isAvailable {
            self.beginSpeechSession(speechRec: speechRec, result: result)
          } else {
            self.beginWavFallbackRecording(result: result)
          }
        }
      }
    }
  }

  private func beginWavFallbackRecording(result: @escaping FlutterResult) {
    stopSpeechEngine(cancel: true)
    let tmpUrl = FileManager.default.temporaryDirectory
      .appendingPathComponent("nomi-speech-\(Int(Date().timeIntervalSince1970 * 1000)).wav")
    do {
      let session = AVAudioSession.sharedInstance()
      try session.setCategory(.record, mode: .measurement, options: .duckOthers)
      try session.setActive(true, options: .notifyOthersOnDeactivation)

      let settings: [String: Any] = [
        AVFormatIDKey: Int(kAudioFormatLinearPCM),
        AVSampleRateKey: 16000.0,
        AVNumberOfChannelsKey: 1,
        AVLinearPCMBitDepthKey: 16,
        AVLinearPCMIsBigEndianKey: false,
        AVLinearPCMIsFloatKey: false,
      ]
      let recorder = try AVAudioRecorder(url: tmpUrl, settings: settings)
      guard recorder.record() else {
        result(FlutterError(code: "START_FAILED", message: "Audio recorder failed to start", details: nil))
        return
      }
      self.audioRecorder = recorder
      self.recordedWavUrl = tmpUrl
      self.speechChannel?.invokeMethod("onSpeechState", arguments: "listening")
      result(true)
    } catch {
      try? FileManager.default.removeItem(at: tmpUrl)
      stopSpeechEngine(cancel: true)
      result(FlutterError(code: "START_FAILED", message: error.localizedDescription, details: nil))
    }
  }

  private func beginSpeechSession(speechRec: SFSpeechRecognizer, result: @escaping FlutterResult) {
    stopSpeechEngine(cancel: true)
    self.recognizer = speechRec

    do {
      let session = AVAudioSession.sharedInstance()
      try session.setCategory(.record, mode: .measurement, options: .duckOthers)
      try session.setActive(true, options: .notifyOthersOnDeactivation)

      let engine = AVAudioEngine()
      let request = SFSpeechAudioBufferRecognitionRequest()
      request.shouldReportPartialResults = true
      if #available(iOS 16.0, *) {
        request.addsPunctuation = true
      }

      self.audioEngine = engine
      self.recognitionRequest = request

      let inputNode = engine.inputNode
      let format = inputNode.outputFormat(forBus: 0)
      inputNode.removeTap(onBus: 0)
      inputNode.installTap(onBus: 0, bufferSize: 1024, format: format) { buffer, _ in
        request.append(buffer)
      }

      engine.prepare()
      try engine.start()

      self.recognitionTask = speechRec.recognitionTask(with: request) { [weak self] recResult, error in
        guard let self = self else { return }
        if let recResult = recResult {
          DispatchQueue.main.async {
            self.speechChannel?.invokeMethod("onSpeechResult", arguments: [
              "text": recResult.bestTranscription.formattedString,
              "isFinal": recResult.isFinal,
            ])
          }
          if recResult.isFinal {
            self.stopSpeechEngine(cancel: false)
          }
        } else if let error = error {
          DispatchQueue.main.async {
            self.speechChannel?.invokeMethod("onSpeechError", arguments: error.localizedDescription)
          }
          self.stopSpeechEngine(cancel: true)
        }
      }
      result(true)
    } catch {
      stopSpeechEngine(cancel: true)
      result(FlutterError(code: "START_FAILED", message: error.localizedDescription, details: nil))
    }
  }

  private func stopSpeechEngine(cancel: Bool) {
    if let recorder = audioRecorder {
      recorder.stop()
      audioRecorder = nil
      let wavUrl = recordedWavUrl
      recordedWavUrl = nil
      if let wavUrl = wavUrl {
        if !cancel, let data = try? Data(contentsOf: wavUrl), !data.isEmpty {
          DispatchQueue.main.async {
            self.speechChannel?.invokeMethod("onSpeechAudio", arguments: FlutterStandardTypedData(bytes: data))
          }
        }
        try? FileManager.default.removeItem(at: wavUrl)
      }
      DispatchQueue.main.async {
        self.speechChannel?.invokeMethod("onSpeechState", arguments: "idle")
      }
    }
    if let engine = audioEngine {
      if engine.isRunning {
        engine.stop()
      }
      engine.inputNode.removeTap(onBus: 0)
      audioEngine = nil
    }
    recognitionRequest?.endAudio()
    recognitionRequest = nil
    if cancel {
      recognitionTask?.cancel()
    } else {
      recognitionTask?.finish()
    }
    recognitionTask = nil
    try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
  }

  // MARK: - Received File Export / Share Sheet

  private func handlePicker(call: FlutterMethodCall, result: @escaping FlutterResult) {
    guard call.method == "saveFile" else {
      result(FlutterMethodNotImplemented)
      return
    }
    guard let args = call.arguments as? [String: Any] else {
      result(false)
      return
    }
    let rawName = (args["name"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? "file"
    let safeName = rawName.isEmpty ? "file" : URL(fileURLWithPath: rawName).lastPathComponent
    let rawPath = (args["path"] as? String) ?? ""
    let typedBytes = args["bytes"] as? FlutterStandardTypedData

    DispatchQueue.main.async {
      var shareURL: URL?
      var createdTemp = false
      if !rawPath.isEmpty && FileManager.default.fileExists(atPath: rawPath) {
        shareURL = URL(fileURLWithPath: rawPath)
      } else if let data = typedBytes?.data, !data.isEmpty {
        let tmp = FileManager.default.temporaryDirectory.appendingPathComponent(safeName)
        do {
          try data.write(to: tmp, options: .atomic)
          shareURL = tmp
          createdTemp = true
        } catch {
          result(false)
          return
        }
      }
      guard let url = shareURL, let presenter = Self.topViewController() else {
        if createdTemp, let u = shareURL {
          try? FileManager.default.removeItem(at: u)
        }
        result(false)
        return
      }
      let activity = UIActivityViewController(activityItems: [url], applicationActivities: nil)
      if let pop = activity.popoverPresentationController {
        pop.sourceView = presenter.view
        pop.sourceRect = CGRect(x: presenter.view.bounds.midX, y: presenter.view.bounds.midY, width: 0, height: 0)
        pop.permittedArrowDirections = []
      }
      activity.completionWithItemsHandler = { _, completed, _, _ in
        if createdTemp {
          try? FileManager.default.removeItem(at: url)
        }
        result(completed)
      }
      presenter.present(activity, animated: true)
    }
  }

  private static func topViewController() -> UIViewController? {
    let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
    let root = scenes.first(where: { $0.activationState == .foregroundActive })?.windows.first(where: { $0.isKeyWindow })?.rootViewController
      ?? scenes.first?.windows.first?.rootViewController
    var cur = root
    while let presented = cur?.presentedViewController {
      cur = presented
    }
    return cur
  }
}
