import { AbilityConstant, Want } from '@kit.AbilityKit';
import { FlutterAbility, FlutterEngine } from '@ohos/flutter_ohos';
import { GeneratedPluginRegistrant } from '../plugins/GeneratedPluginRegistrant';
import { NomiOhosPlugin } from '../plugins/NomiOhosPlugin';

export default class EntryAbility extends FlutterAbility {
  private nomiPlugin: NomiOhosPlugin = new NomiOhosPlugin();
  private initialUri: string = '';

  onCreate(want: Want, launchParam: AbilityConstant.LaunchParam): void {
    super.onCreate(want, launchParam);
    if (want.uri) {
      this.initialUri = want.uri;
      this.nomiPlugin.setInitialLink(want.uri);
    }
  }

  onNewWant(want: Want, launchParam: AbilityConstant.LaunchParam): void {
    super.onNewWant(want, launchParam);
    if (want.uri) {
      this.nomiPlugin.emitDeepLink(want.uri);
    }
  }

  configureFlutterEngine(flutterEngine: FlutterEngine): void {
    super.configureFlutterEngine(flutterEngine);
    GeneratedPluginRegistrant.registerWith(flutterEngine);
    this.nomiPlugin.attach(this.context, flutterEngine);
    if (this.initialUri.length > 0) {
      this.nomiPlugin.setInitialLink(this.initialUri);
    }
  }

  onDestroy(): void {
    this.nomiPlugin.detach();
    super.onDestroy();
  }
}
