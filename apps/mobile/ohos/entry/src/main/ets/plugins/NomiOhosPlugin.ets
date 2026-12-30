import { common } from '@kit.AbilityKit';
import { FlutterEngine, MethodCall, MethodChannel, MethodResult } from '@ohos/flutter_ohos';
import { AssetSecretBridge } from './AssetSecretBridge';
import { KeepAliveAndLiveViewBridge } from './KeepAliveAndLiveViewBridge';
import { NetworkAndMdnsBridge } from './NetworkAndMdnsBridge';
import { ScanAndPickerBridge } from './ScanAndPickerBridge';
import { SpeechAudioBridge } from './SpeechAudioBridge';

/**
 * Registers all Nomi native HarmonyOS NEXT MethodChannels:
 * - nomi/deeplink
 * - nomi/secure_store  (@kit.AssetStoreKit)
 * - nomi/scanner       (@kit.ScanKit)
 * - nomi/picker        (@kit.CoreFileKit / @kit.MediaLibraryKit)
 * - nomi/network       (@kit.NetworkKit connection monitor)
 * - nomi/mdns          (@kit.NetworkKit native mDNS discovery)
 * - nomi/speech        (@kit.AudioKit 16kHz WAV capture for desktop transcription)
 * - nomi/background    (@kit.BackgroundTasksKit suspend delay + dataTransfer continuous task)
 * - nomi/live_activity (@kit.PushKit liveViewManager + @kit.NotificationKit fallback)
 */
export class NomiOhosPlugin {
  private deepLinkChannel?: MethodChannel;
  private initialLink: string = '';

  private assetBridge = new AssetSecretBridge();
  private scanPickerBridge = new ScanAndPickerBridge();
  private networkBridge = new NetworkAndMdnsBridge();
  private speechBridge = new SpeechAudioBridge();
  private bgLiveBridge = new KeepAliveAndLiveViewBridge();

  setInitialLink(uri: string): void {
    this.initialLink = uri;
  }

  emitDeepLink(uri: string): void {
    if (this.deepLinkChannel && uri.length > 0) {
      this.deepLinkChannel.invokeMethod('onLink', uri);
    }
  }

  attach(context: common.UIAbilityContext, engine: FlutterEngine): void {
    const messenger = engine.dartExecutor.getBinaryMessenger();

    this.deepLinkChannel = new MethodChannel(messenger, 'nomi/deeplink');
    this.deepLinkChannel.setMethodCallHandler({
      onMethodCall: (call: MethodCall, result: MethodResult): void => {
        if (call.method === 'getInitialLink') {
          const val = this.initialLink;
          this.initialLink = '';
          result.success(val.length > 0 ? val : null);
          return;
        }
        result.notImplemented();
      }
    });

    this.assetBridge.attach(messenger);
    this.scanPickerBridge.attach(context, messenger);
    this.networkBridge.attach(context, messenger);
    this.speechBridge.attach(context, messenger);
    this.bgLiveBridge.attach(context, messenger);
  }

  detach(): void {
    this.networkBridge.detach();
    this.speechBridge.detach();
    this.bgLiveBridge.detach();
  }
}
