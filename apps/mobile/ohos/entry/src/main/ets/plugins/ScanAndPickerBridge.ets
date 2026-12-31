import { common } from '@kit.AbilityKit';
import { fileIo as fs, picker } from '@kit.CoreFileKit';
import { photoAccessHelper } from '@kit.MediaLibraryKit';
import { scanBarcode, scanCore } from '@kit.ScanKit';
import { BinaryMessenger, MethodCall, MethodChannel, MethodResult } from '@ohos/flutter_ohos';
import { CallbackMethodHandler } from './NomiOhosPlugin';

const DEFAULT_MAX_BYTES = 25 * 1024 * 1024;

/**
 * Bridges HarmonyOS `@kit.ScanKit` native QR scanning and zero-permission system pickers
 * (`DocumentViewPicker` / `PhotoViewPicker`).
 */
export class ScanAndPickerBridge {
  private context?: common.UIAbilityContext;

  attach(context: common.UIAbilityContext, messenger: BinaryMessenger): void {
    this.context = context;

    const scanCh = new MethodChannel(messenger, 'nomi/scanner');
    scanCh.setMethodCallHandler(
      new CallbackMethodHandler(async (call: MethodCall, result: MethodResult): Promise<void> => {
        if (call.method !== 'scanQr') {
          result.notImplemented();
          return;
        }
        try {
          const ctx = this.context;
          if (!ctx) {
            result.success(null);
            return;
          }
          const options: scanBarcode.ScanOptions = {
            scanTypes: [scanCore.ScanType.QR_CODE],
            enableMultiMode: false,
            enableAlbum: true,
          };
          const res = await scanBarcode.startScanForResult(ctx, options);
          result.success(res.originalValue ?? null);
        } catch (err) {
          result.error('SCAN_ERROR', String(err), null);
        }
      })
    );

    const pickCh = new MethodChannel(messenger, 'nomi/picker');
    pickCh.setMethodCallHandler(
      new CallbackMethodHandler(async (call: MethodCall, result: MethodResult): Promise<void> => {
        try {
          const maxBytes = Number(call.argument('maxBytes') ?? DEFAULT_MAX_BYTES);
          if (call.method === 'pickImages') {
            result.success(await this.pickImages());
            return;
          }
          if (call.method === 'pickFiles') {
            result.success(await this.pickFiles());
            return;
          }
          if (call.method === 'readBytes') {
            const uri = String(call.argument('uri') ?? '');
            result.success(this.readBytes(uri, maxBytes));
            return;
          }
          if (call.method === 'saveFile') {
            const name = String(call.argument('name') ?? 'file');
            const rawBytes = call.argument('bytes') as Uint8Array;
            result.success(await this.saveFile(name, rawBytes));
            return;
          }
          result.notImplemented();
        } catch (err) {
          result.error('PICK_ERROR', String(err), null);
        }
      })
    );
  }

  private async pickImages(): Promise<Array<Map<string, Object>>> {
    const viewPicker = new photoAccessHelper.PhotoViewPicker();
    const opts = new photoAccessHelper.PhotoSelectOptions();
    opts.MIMEType = photoAccessHelper.PhotoViewMIMETypes.IMAGE_TYPE;
    opts.maxSelectNumber = 4;
    const res = await viewPicker.select(opts);
    return this.describeUris(res.photoUris, 'image/*');
  }

  private async pickFiles(): Promise<Array<Map<string, Object>>> {
    const ctx = this.context;
    const docPicker = ctx ? new picker.DocumentViewPicker(ctx) : new picker.DocumentViewPicker();
    const opts = new picker.DocumentSelectOptions();
    opts.maxSelectNumber = 4;
    const uris = await docPicker.select(opts);
    return this.describeUris(uris, 'application/octet-stream');
  }

  private describeUris(uris: string[], defaultMime: string): Array<Map<string, Object>> {
    const out: Array<Map<string, Object>> = [];
    for (const uri of uris) {
      try {
        const file = fs.openSync(uri, fs.OpenMode.READ_ONLY);
        const stat = fs.statSync(file.fd);
        fs.closeSync(file);
        const rawName = decodeURIComponent(uri.split('/').pop() ?? 'file');
        const entry = new Map<string, Object>();
        entry.set('name', rawName);
        entry.set('uri', uri);
        entry.set('size', stat.size);
        entry.set('mime', defaultMime);
        out.push(entry);
      } catch (_) {
        // Skip unreadable URI.
      }
    }
    return out;
  }

  private readBytes(uri: string, maxBytes: number): Uint8Array {
    const file = fs.openSync(uri, fs.OpenMode.READ_ONLY);
    try {
      const stat = fs.statSync(file.fd);
      if (stat.size > maxBytes) {
        throw new Error('file exceeds 25 MiB limit');
      }
      const buf = new ArrayBuffer(stat.size);
      fs.readSync(file.fd, buf);
      return new Uint8Array(buf);
    } finally {
      fs.closeSync(file);
    }
  }

  private async saveFile(name: string, bytes: Uint8Array): Promise<boolean> {
    if (!bytes || bytes.byteLength === 0) {
      return false;
    }
    const ctx = this.context;
    const docPicker = ctx ? new picker.DocumentViewPicker(ctx) : new picker.DocumentViewPicker();
    const opts = new picker.DocumentSaveOptions();
    opts.newFileNames = [name.length > 0 ? name : 'file'];
    const uris = await docPicker.save(opts);
    if (!uris || uris.length === 0) {
      return false;
    }
    const dest = fs.openSync(uris[0], fs.OpenMode.WRITE_ONLY | fs.OpenMode.TRUNC);
    try {
      const copy = bytes.slice(0);
      fs.writeSync(dest.fd, copy.buffer);
      return true;
    } finally {
      fs.closeSync(dest);
    }
  }
}
