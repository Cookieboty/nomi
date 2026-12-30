import { asset } from '@kit.AssetStoreKit';
import { util } from '@kit.ArkTS';
import { BinaryMessenger, MethodCall, MethodChannel, MethodResult } from '@ohos/flutter_ohos';
import { CallbackMethodHandler } from './NomiOhosPlugin';

/**
 * Hardware-backed credential storage via HarmonyOS `@kit.AssetStoreKit`.
 * Credentials stay on this device only, accessible after first unlock, never synced to cloud.
 */
export class AssetSecretBridge {
  private textEncoder = new util.TextEncoder();
  private textDecoder = util.TextDecoder.create('utf-8');

  attach(messenger: BinaryMessenger): void {
    const ch = new MethodChannel(messenger, 'nomi/secure_store');
    ch.setMethodCallHandler(
      new CallbackMethodHandler(async (call: MethodCall, result: MethodResult): Promise<void> => {
        const key = String(call.argument('key') ?? '');
        const service = String(call.argument('service') ?? 'agents.nomi.nomi_mobile');
        const alias = `${service}:${key}`;
        if (key.length === 0) {
          result.error('BAD_INPUT', 'secret key is required', null);
          return;
        }
        try {
          switch (call.method) {
            case 'read': {
              const val = await this.read(alias);
              result.success(val);
              return;
            }
            case 'write': {
              const value = String(call.argument('value') ?? '');
              await this.write(alias, value);
              result.success(true);
              return;
            }
            case 'delete': {
              await this.remove(alias);
              result.success(true);
              return;
            }
            default:
              result.notImplemented();
          }
        } catch (err) {
          result.error('ASSET_ERROR', String(err), null);
        }
      })
    );
  }

  private async read(alias: string): Promise<string | null> {
    const query: asset.AssetMap = new Map();
    query.set(asset.Tag.ALIAS, this.textEncoder.encodeInto(alias));
    query.set(asset.Tag.RETURN_TYPE, asset.ReturnType.ALL);
    try {
      const items = await asset.query(query);
      if (items.length === 0) {
        return null;
      }
      const raw = items[0].get(asset.Tag.SECRET) as Uint8Array;
      return raw ? this.textDecoder.decodeToString(raw) : null;
    } catch (_) {
      return null;
    }
  }

  private async write(alias: string, value: string): Promise<void> {
    await this.remove(alias);
    const attr: asset.AssetMap = new Map();
    attr.set(asset.Tag.ALIAS, this.textEncoder.encodeInto(alias));
    attr.set(asset.Tag.SECRET, this.textEncoder.encodeInto(value));
    attr.set(asset.Tag.ACCESSIBILITY, asset.Accessibility.DEVICE_FIRST_UNLOCKED);
    attr.set(asset.Tag.IS_PERSISTENT, false);
    attr.set(asset.Tag.SYNC_TYPE, asset.SyncType.NEVER);
    await asset.add(attr);
  }

  private async remove(alias: string): Promise<void> {
    const query: asset.AssetMap = new Map();
    query.set(asset.Tag.ALIAS, this.textEncoder.encodeInto(alias));
    try {
      await asset.remove(query);
    } catch (_) {
      // Ignore not-found on delete.
    }
  }
}
