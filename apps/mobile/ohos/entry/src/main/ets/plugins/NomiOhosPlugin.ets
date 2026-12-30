import { common } from '@kit.AbilityKit';
import { FlutterEngine, MethodCall, MethodCallHandler, MethodChannel, MethodResult } from '@ohos/flutter_ohos';
import { AssetSecretBridge } from './AssetSecretBridge';
import { KeepAliveAndLiveViewBridge } from './KeepAliveAndLiveViewBridge';
import { NetworkAndMdnsBridge } from './NetworkAndMdnsBridge';
import { ScanAndPickerBridge } from './ScanAndPickerBridge';
import { SpeechAudioBridge } from './SpeechAudioBridge';

/**
 * Class-based MethodCallHandler helper compatible with strict ArkTS (`ets2bundle`).
 */
export class CallbackMethodHandler implements MethodCallHandler {
  private fn: (call: MethodCall, result: MethodResult) => void | Promise<void>;

  constructor(fn: (call: MethodCall, result: MethodResult) => void | Promise<void>) {
    this.fn = fn;
  }

  onMethodCall(call: MethodCall, result: MethodResult): void {
    this.fn(call, result);
  }
}

/**
 * Registers all Nomi native HarmonyOS NEXT MethodChannels:
 * - nomi/deeplink
 * - nomi/ohos_system   (app dirs + external URL launch fallback)
 * - nomi/secure_store  (@kit.AssetStoreKit)
 * - nomi/scanner       (@kit.ScanKit)
 * - nomi/picker        (@kit.CoreFileKit / @kit.MediaLibraryKit)
 * - nomi/network       (@kit.NetworkKit connection monitor)
 * - nomi/mdns          (@kit.NetworkKit native mDNS discovery)
 * - nomi/speech        (@kit.AudioKit 16kHz WAV capture for desktop transcription)
 * - nomi/background    (@kit.BackgroundTasksKit suspend delay + dataTransfer continuous task)
 * - nomi/live_activity (@kit.NotificationKit fallback)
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
    this.deepLinkChannel.setMethodCallHandler(
      new CallbackMethodHandler((call: MethodCall, result: MethodResult): void => {
        if (call.method === 'getInitialLink') {
          const val = this.initialLink;
          this.initialLink = '';
          result.success(val.length > 0 ? val : null);
          return;
        }
        result.notImplemented();
      })
    );

    const sysCh = new MethodChannel(messenger, 'nomi/ohos_system');
    sysCh.setMethodCallHandler(
      new CallbackMethodHandler(async (call: MethodCall, result: MethodResult): Promise<void> => {
        if (call.method === 'getDirs') {
          const dirs = new Map<string, Object>();
          dirs.set('filesDir', context.filesDir);
          dirs.set('cacheDir', context.cacheDir);
          dirs.set('tempDir', context.tempDir);
          result.success(dirs);
          return;
        }
        if (call.method === 'openUrl') {
          const url = String(call.argument('url') ?? '');
          if (url.length === 0) {
            result.success(false);
            return;
          }
          try {
            await context.startAbility({
              action: 'ohos.want.action.viewData',
              entities: ['entity.system.browsable'],
              uri: url,
            });
            result.success(true);
          } catch (_) {
            result.success(false);
          }
          return;
        }
        result.notImplemented();
      })
    );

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
