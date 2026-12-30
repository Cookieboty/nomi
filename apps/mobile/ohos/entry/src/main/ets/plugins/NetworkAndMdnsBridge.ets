import { common } from '@kit.AbilityKit';
import { connection, mdns } from '@kit.NetworkKit';
import { BinaryMessenger, MethodCall, MethodChannel, MethodResult } from '@ohos/flutter_ohos';

interface MdnsEntry {
  host: string;
  port: number;
  txt: Record<string, string>;
}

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
    mdnsCh.setMethodCallHandler({
      onMethodCall: async (call: MethodCall, result: MethodResult): Promise<void> => {
        if (call.method !== 'discover') {
          result.notImplemented();
          return;
        }
        const serviceType = String(call.argument('serviceType') ?? '_nomimobilecp._tcp');
        result.success(await this.discover(serviceType));
      }
    });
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
          this.netChannel?.invokeMethod('onNetworkChanged', {
            hasNetwork: true,
            transport
          });
        });
      });
      nc.on('netLost', () => {
        this.netChannel?.invokeMethod('onNetworkChanged', {
          hasNetwork: false,
          transport: 'none'
        });
      });
      nc.register(() => {});
      this.netConn = nc;
    } catch (_) {
      // Ignore network monitor failure on unsupported emulators.
    }
  }

  private async discover(serviceType: string): Promise<MdnsEntry[]> {
    const ctx = this.context;
    if (!ctx) {
      return [];
    }
    const found: MdnsEntry[] = [];
    const ds = mdns.createDiscoveryService(ctx, serviceType);
    return new Promise<MdnsEntry[]>((resolve) => {
      ds.on('serviceFound', (info: mdns.LocalServiceInfo) => {
        mdns.resolveLocalService(ctx, info, (err, resolved) => {
          if (err || !resolved || !resolved.host || !resolved.port) {
            return;
          }
          const txt: Record<string, string> = {};
          const attrs = resolved.serviceAttribute ?? [];
          for (const a of attrs) {
            txt[a.key] = String(a.value);
          }
          found.push({
            host: resolved.host.address,
            port: resolved.port,
            txt
          });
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
