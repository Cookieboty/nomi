import { common, wantAgent } from '@kit.AbilityKit';
import { backgroundTaskManager } from '@kit.BackgroundTasksKit';
import { notificationManager } from '@kit.NotificationKit';
import { liveViewManager } from '@kit.LiveViewKit';
import { BinaryMessenger, MethodCall, MethodChannel, MethodResult } from '@ohos/flutter_ohos';

/**
 * Coordinates HarmonyOS NEXT background keep-alive (`nomi/background`), local approval notices,
 * and Live View capsule updates (`nomi/live_activity`, falling back gracefully to notifications
 * when the developer account does not yet hold Live View entitlement).
 */
export class KeepAliveAndLiveViewBridge {
  private context?: common.UIAbilityContext;
  private bgChannel?: MethodChannel;
  private delayId: number = -1;
  private continuousActive = false;

  attach(context: common.UIAbilityContext, messenger: BinaryMessenger): void {
    this.context = context;
    this.bgChannel = new MethodChannel(messenger, 'nomi/background');
    this.bgChannel.setMethodCallHandler({
      onMethodCall: async (call: MethodCall, result: MethodResult): Promise<void> => {
        switch (call.method) {
          case 'beginBackgroundTask':
            result.success(this.beginSuspendDelay());
            return;
          case 'endBackgroundTask':
            this.endSuspendDelay();
            result.success(true);
            return;
          case 'startForegroundService':
            result.success(await this.startContinuousTask());
            return;
          case 'stopForegroundService':
            await this.stopContinuousTask();
            result.success(true);
            return;
          case 'setKeepAlivePolicy':
          case 'isForegroundServiceRunning':
            result.success(this.continuousActive);
            return;
          case 'notifyReminder':
            result.success(await this.publishNotice(
              String(call.argument('title') ?? 'Nomi'),
              String(call.argument('body') ?? ''),
              String(call.argument('sessionId') ?? '')
            ));
            return;
          default:
            result.notImplemented();
        }
      }
    });

    const liveCh = new MethodChannel(messenger, 'nomi/live_activity');
    liveCh.setMethodCallHandler({
      onMethodCall: async (call: MethodCall, result: MethodResult): Promise<void> => {
        switch (call.method) {
          case 'isSupported':
            result.success(await this.isLiveViewEnabled());
            return;
          case 'getCapabilities':
            result.success({
              notificationGranted: true,
              canPostPromoted: await this.isLiveViewEnabled(),
              nativeLiveUpdatesSupported: await this.isLiveViewEnabled(),
              ignoringBatteryOptimizations: this.continuousActive,
              oemFamily: 'harmonyos',
              manufacturer: 'HUAWEI',
              brand: 'HUAWEI',
              sdkInt: 12
            });
            return;
          case 'start':
          case 'update':
            result.success(await this.updateLiveView(call));
            return;
          case 'end':
            result.success(await this.stopLiveView());
            return;
          case 'requestPermission':
            try {
              await notificationManager.requestEnableNotification(this.context);
              result.success(true);
            } catch (_) {
              result.success(false);
            }
            return;
          default:
            result.success(false);
        }
      }
    });
  }

  detach(): void {
    this.endSuspendDelay();
    this.stopContinuousTask();
  }

  private beginSuspendDelay(): boolean {
    this.endSuspendDelay();
    try {
      const info = backgroundTaskManager.requestSuspendDelay('nomi.mobile.keepalive', () => {
        this.bgChannel?.invokeMethod('onBackgroundExpiring', null);
        this.endSuspendDelay();
      });
      this.delayId = info.requestId;
      return true;
    } catch (_) {
      return false;
    }
  }

  private endSuspendDelay(): void {
    if (this.delayId >= 0) {
      try {
        backgroundTaskManager.cancelSuspendDelay(this.delayId);
      } catch (_) {
        // ignore
      }
      this.delayId = -1;
    }
  }

  private async startContinuousTask(): Promise<boolean> {
    const ctx = this.context;
    if (!ctx || this.continuousActive) return this.continuousActive;
    try {
      const agent = await wantAgent.getWantAgent({
        wants: [{ bundleName: ctx.abilityInfo.bundleName, abilityName: 'EntryAbility' }],
        operationType: wantAgent.OperationType.START_ABILITY,
        requestCode: 0
      });
      await backgroundTaskManager.startBackgroundRunning(
        ctx,
        backgroundTaskManager.BackgroundMode.DATA_TRANSFER,
        agent
      );
      this.continuousActive = true;
      return true;
    } catch (_) {
      return false;
    }
  }

  private async stopContinuousTask(): Promise<void> {
    const ctx = this.context;
    if (!ctx || !this.continuousActive) return;
    try {
      await backgroundTaskManager.stopBackgroundRunning(ctx);
    } catch (_) {
      // ignore
    }
    this.continuousActive = false;
  }

  private async isLiveViewEnabled(): Promise<boolean> {
    try {
      return await liveViewManager.isLiveViewEnabled();
    } catch (_) {
      return false;
    }
  }

  private async updateLiveView(call: MethodCall): Promise<boolean> {
    const title = String(call.argument('sessionTitle') ?? 'Nomi Agent');
    const step = String(call.argument('stepSummary') ?? '');
    const sessionId = String(call.argument('sessionId') ?? '');
    const enabled = await this.isLiveViewEnabled();
    if (!enabled) {
      // Graceful fallback to normal notification when Live View entitlement is absent.
      return this.publishNotice(title, step.length > 0 ? step : 'Task active', sessionId);
    }
    try {
      await liveViewManager.startLiveView({
        id: 4201,
        event: 'WORK_PROGRESS',
        liveViewData: {
          primary: {
            title,
            content: [{ text: step.length > 0 ? step : 'Running' }],
            keepTime: 15
          },
          capsule: {
            type: liveViewManager.CapsuleType.CAPSULE_TYPE_TEXT,
            status: 1,
            backgroundColor: '#9D3F29',
            title: 'Nomi',
            content: String(call.argument('badgeText') ?? 'Active')
          }
        }
      });
      return true;
    } catch (_) {
      return this.publishNotice(title, step.length > 0 ? step : 'Task active', sessionId);
    }
  }

  private async stopLiveView(): Promise<boolean> {
    try {
      await liveViewManager.stopLiveView({ id: 4201, event: 'WORK_PROGRESS', liveViewData: { primary: { title: 'Nomi', content: [{ text: 'Done' }], keepTime: 0 } } });
      return true;
    } catch (_) {
      return false;
    }
  }

  private async publishNotice(title: string, body: string, sessionId: string): Promise<boolean> {
    const ctx = this.context;
    if (!ctx || body.length === 0) return false;
    try {
      const uri = sessionId.length > 0 ? `nomi-phone://session?sessionId=${encodeURIComponent(sessionId)}` : 'nomi-phone://open';
      const agent = await wantAgent.getWantAgent({
        wants: [{ bundleName: ctx.abilityInfo.bundleName, abilityName: 'EntryAbility', uri }],
        operationType: wantAgent.OperationType.START_ABILITY,
        requestCode: 4202
      });
      await notificationManager.publish({
        id: 4202,
        content: {
          notificationContentType: notificationManager.ContentType.NOTIFICATION_CONTENT_BASIC_TEXT,
          normal: { title, text: body }
        },
        wantAgent: agent
      });
      return true;
    } catch (_) {
      return false;
    }
  }
}
