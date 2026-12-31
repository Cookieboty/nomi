import { common, wantAgent } from '@kit.AbilityKit';
import { backgroundTaskManager } from '@kit.BackgroundTasksKit';
import { notificationManager } from '@kit.NotificationKit';
import { BinaryMessenger, MethodCall, MethodChannel, MethodResult } from '@ohos/flutter_ohos';
import { CallbackMethodHandler } from './NomiOhosPlugin';

/**
 * Coordinates HarmonyOS NEXT background keep-alive (`nomi/background`) and local notifications
 * (`nomi/live_activity` fallback using `@kit.NotificationKit` so builds require no HMS LiveView
 * entitlement or closed-source headers).
 */
export class KeepAliveAndLiveViewBridge {
  private context?: common.UIAbilityContext;
  private bgChannel?: MethodChannel;
  private liveChannel?: MethodChannel;
  private delayId: number = -1;
  private continuousActive: boolean = false;

  attach(context: common.UIAbilityContext, messenger: BinaryMessenger): void {
    this.context = context;
    this.bgChannel = new MethodChannel(messenger, 'nomi/background');
    this.bgChannel.setMethodCallHandler(
      new CallbackMethodHandler(async (call: MethodCall, result: MethodResult): Promise<void> => {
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
            result.success(
              await this.publishNotice(
                4202,
                String(call.argument('title') ?? 'Nomi'),
                String(call.argument('body') ?? ''),
                String(call.argument('sessionId') ?? '')
              )
            );
            return;
          default:
            result.notImplemented();
        }
      })
    );

    const liveCh = new MethodChannel(messenger, 'nomi/live_activity');
    this.liveChannel = liveCh;
    liveCh.setMethodCallHandler(
      new CallbackMethodHandler(async (call: MethodCall, result: MethodResult): Promise<void> => {
        switch (call.method) {
          case 'isSupported':
            result.success(true);
            return;
          case 'getCapabilities':
            result.success(this.buildCapabilities());
            return;
          case 'sync':
          case 'start':
          case 'update': {
            const rawTitle = String(call.argument('sessionTitle') ?? 'Nomi Agent');
            const badge = String(call.argument('badgeText') ?? '');
            const title = badge.length > 0 ? `${badge} · ${rawTitle}` : rawTitle;
            const step = String(call.argument('stepSummary') ?? '');
            const status = String(call.argument('status') ?? '');
            const sessionId = String(call.argument('sessionId') ?? '');
            const fallbackBody = status === 'waitingApproval' ? 'Waiting for approval' : 'Task active';
            result.success(
              await this.publishNotice(4201, title, step.length > 0 ? step : fallbackBody, sessionId)
            );
            return;
          }
          case 'end':
            result.success(await this.cancelNotice(4201));
            return;
          case 'requestPermission':
            try {
              if (this.context) {
                if (!this.isNotificationEnabled()) {
                  await notificationManager.requestEnableNotification(this.context);
                }
                const enabled = this.isNotificationEnabled();
                this.liveChannel?.invokeMethod('onCapabilitiesChanged', this.buildCapabilities());
                result.success(enabled);
              } else {
                result.success(false);
              }
            } catch (_) {
              const enabled = this.isNotificationEnabled();
              this.liveChannel?.invokeMethod('onCapabilitiesChanged', this.buildCapabilities());
              result.success(enabled);
            }
            return;
          case 'openAppDetailsSettings':
          case 'openPromotedSettings':
          case 'openOemBackgroundSettings':
            result.success(await this.openSystemAppSettings());
            return;
          default:
            result.success(false);
        }
      })
    );
  }

  private isNotificationEnabled(): boolean {
    try {
      return notificationManager.isNotificationEnabledSync();
    } catch (_) {
      return false;
    }
  }

  private buildCapabilities(): Map<string, Object> {
    const caps = new Map<string, Object>();
    caps.set('notificationGranted', this.isNotificationEnabled());
    caps.set('canPostPromoted', false);
    caps.set('nativeLiveUpdates', false);
    caps.set('ignoringBatteryOptimizations', this.continuousActive);
    caps.set('oemFamily', 'harmonyos');
    caps.set('manufacturer', 'HUAWEI');
    caps.set('brand', 'HUAWEI');
    caps.set('sdkInt', 12);
    return caps;
  }

  private async openSystemAppSettings(): Promise<boolean> {
    const ctx = this.context;
    if (!ctx) return false;
    try {
      await ctx.startAbility({
        bundleName: 'com.huawei.hmos.settings',
        abilityName: 'com.huawei.hmos.settings.MainAbility',
        uri: 'application_info_entry',
        parameters: {
          pushParams: ctx.abilityInfo.bundleName,
        },
      });
      return true;
    } catch (_) {
      return false;
    }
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
      const info: wantAgent.WantAgentInfo = {
        wants: [{ bundleName: ctx.abilityInfo.bundleName, abilityName: 'EntryAbility' }],
        operationType: wantAgent.OperationType.START_ABILITY,
        requestCode: 0,
      };
      const agent = await wantAgent.getWantAgent(info);
      await backgroundTaskManager.startBackgroundRunning(
        ctx,
        backgroundTaskManager.BackgroundMode.DATA_TRANSFER,
        agent
      );
      this.continuousActive = true;
      this.bgChannel?.invokeMethod('onForegroundServiceStarted', null);
      return true;
    } catch (_) {
      this.bgChannel?.invokeMethod('onForegroundServiceFailed', null);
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
    this.bgChannel?.invokeMethod('onForegroundServiceStopped', null);
  }

  private async cancelNotice(id: number): Promise<boolean> {
    try {
      await notificationManager.cancel(id);
      return true;
    } catch (_) {
      return false;
    }
  }

  private async publishNotice(id: number, title: string, body: string, sessionId: string): Promise<boolean> {
    const ctx = this.context;
    if (!ctx || body.length === 0) return false;
    try {
      const uri =
        sessionId.length > 0
          ? `nomi-phone://session?sessionId=${encodeURIComponent(sessionId)}`
          : 'nomi-phone://open';
      const agentInfo: wantAgent.WantAgentInfo = {
        wants: [{ bundleName: ctx.abilityInfo.bundleName, abilityName: 'EntryAbility', uri }],
        operationType: wantAgent.OperationType.START_ABILITY,
        requestCode: id,
      };
      const agent = await wantAgent.getWantAgent(agentInfo);
      const req: notificationManager.NotificationRequest = {
        id,
        content: {
          notificationContentType: notificationManager.ContentType.NOTIFICATION_CONTENT_BASIC_TEXT,
          normal: { title, text: body },
        },
        wantAgent: agent,
      };
      await notificationManager.publish(req);
      return true;
    } catch (_) {
      return false;
    }
  }
}
