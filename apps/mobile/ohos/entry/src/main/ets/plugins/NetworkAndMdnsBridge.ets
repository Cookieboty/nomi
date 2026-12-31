import { common } from '@kit.AbilityKit';
import { connection, mdns } from '@kit.NetworkKit';
import { BinaryMessenger, MethodCall, MethodChannel, MethodResult } from '@ohos/flutter_ohos';
import { CallbackMethodHandler } from './NomiOhosPlugin';

/**
 * Monitors connectivity transitions via `@kit.NetworkKit` (`nomi/network`) and provides native
 * `_nomimobilecp._tcp` mDNS fallback (`nomi/mdns`).
 */
export class NetworkAndMdnsBridge {
  private netConn?: connection.NetConnection;
  private netChannel?: MethodChannel;
  private context?: common.UIAbilityContext;

  attach(context: common.UIAbilityContext, messenger: BinaryMessenger): void {
    this.context = context;
    this.netChannel = new MethodChannel(messenger, 'nomi/network');
    this.startNetworkMonitor();

    const mdnsCh = new MethodChannel(messenger, 'nomi/mdns');
    mdnsCh.setMethodCallHandler(
      new CallbackMethodHandler(async (call: MethodCall, result: MethodResult): Promise<void> => {
        if (call.method !== 'discover') {
          result.notImplemented();
          return;
        }
        const serviceType = String(call.argument('serviceType') ?? '_nomimobilecp._tcp');
        result.success(await this.discover(serviceType));
      })
    );
  }

  detach(): void {
    if (this.netConn) {
      this.netConn.unregister(() => {});
      this.netConn = undefined;
    }
  }

  private startNetworkMonitor(): void {
    try {
      const nc = connection.createNetConnection();
      nc.on('netAvailable', (data: connection.NetHandle) => {
        connection.getNetCapabilities(data, (_err, caps) => {
          let transport = 'other';
          if (caps && caps.bearerTypes.includes(connection.NetBearType.BEARER_WIFI)) {
            transport = 'wifi';
          } else if (caps && caps.bearerTypes.includes(connection.NetBearType.BEARER_ETHERNET)) {
            transport = 'ethernet';
          } else if (caps && caps.bearerTypes.includes(connection.NetBearType.BEARER_CELLULAR)) {
            transport = 'cellular';
          }
          const payload = new Map<string, Object>();
          payload.set('hasNetwork', true);
          payload.set('transport', transport);
          this.netChannel?.invokeMethod('onNetworkChanged', payload);
        });
      });
      nc.on('netLost', () => {
        const payload = new Map<string, Object>();
        payload.set('hasNetwork', false);
        payload.set('transport', 'none');
        this.netChannel?.invokeMethod('onNetworkChanged', payload);
      });
      nc.register(() => {});
      this.netConn = nc;
    } catch (_) {
      // Ignore network monitor failure on unsupported emulators.
    }
  }

  private async discover(serviceType: string): Promise<Array<Map<string, Object>>> {
    const ctx = this.context;
    if (!ctx) {
      return [];
    }
    const found: Array<Map<string, Object>> = [];
    const ds = mdns.createDiscoveryService(ctx, serviceType);
    return new Promise<Array<Map<string, Object>>>((resolve) => {
      ds.on('serviceFound', (info: mdns.LocalServiceInfo) => {
        mdns.resolveLocalService(ctx, info, (err, resolved) => {
          if (err || !resolved || !resolved.host || !resolved.port) {
            return;
          }
          const txt = new Map<string, string>();
          const attrs = resolved.serviceAttribute ?? [];
          for (const a of attrs) {
            txt.set(a.key, String(a.value));
          }
          const entry = new Map<string, Object>();
          entry.set('host', resolved.host.address);
          entry.set('port', resolved.port);
          entry.set('txt', txt);
          found.push(entry);
        });
      });
      try {
        ds.startSearchingMDNS();
      } catch (_) {
        resolve([]);
        return;
      }
      setTimeout(() => {
        try {
          ds.stopSearchingMDNS();
        } catch (_) {
          // ignore
        }
        resolve(found);
      }, 2800);
    });
  }
}
