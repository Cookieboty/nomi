import { abilityAccessCtrl, common } from '@kit.AbilityKit';
import { audio } from '@kit.AudioKit';
import { BinaryMessenger, MethodCall, MethodChannel, MethodResult } from '@ohos/flutter_ohos';
import { CallbackMethodHandler } from './NomiOhosPlugin';

/**
 * Records 16 kHz mono 16-bit PCM via `@kit.AudioKit` and wraps it into a standard WAV buffer
 * pushed to Dart via `onSpeechAudio` so desktop `voice.transcribe` handles recognition.
 */
export class SpeechAudioBridge {
  private context?: common.UIAbilityContext;
  private channel?: MethodChannel;
  private capturer?: audio.AudioCapturer;
  private chunks: Uint8Array[] = [];
  private totalBytes = 0;

  attach(context: common.UIAbilityContext, messenger: BinaryMessenger): void {
    this.context = context;
    this.channel = new MethodChannel(messenger, 'nomi/speech');
    this.channel.setMethodCallHandler(
      new CallbackMethodHandler(async (call: MethodCall, result: MethodResult): Promise<void> => {
        switch (call.method) {
          case 'isAvailable':
            result.success(true);
            return;
          case 'start':
            result.success(await this.start());
            return;
          case 'stop':
            await this.stop(true);
            result.success(null);
            return;
          case 'cancel':
            await this.stop(false);
            result.success(null);
            return;
          default:
            result.notImplemented();
        }
      })
    );
  }

  detach(): void {
    this.stop(false);
  }

  private async ensureMicPermission(): Promise<boolean> {
    const ctx = this.context;
    if (!ctx) return false;
    try {
      const atManager = abilityAccessCtrl.createAtManager();
      const res = await atManager.requestPermissionsFromUser(ctx, ['ohos.permission.MICROPHONE']);
      return res.authResults.length > 0 && res.authResults[0] === 0;
    } catch (_) {
      return false;
    }
  }

  private async start(): Promise<boolean> {
    if (!(await this.ensureMicPermission())) {
      this.channel?.invokeMethod('onSpeechError', 'PERMISSION_DENIED');
      return false;
    }
    try {
      await this.stop(false);
      this.chunks = [];
      this.totalBytes = 0;
      const cap = await audio.createAudioCapturer({
        streamInfo: {
          samplingRate: audio.AudioSamplingRate.SAMPLE_RATE_16000,
          channels: audio.AudioChannel.CHANNEL_1,
          sampleFormat: audio.AudioSampleFormat.SAMPLE_FORMAT_S16LE,
          encodingType: audio.AudioEncodingType.ENCODING_TYPE_RAW
        },
        capturerInfo: {
          source: audio.SourceType.SOURCE_TYPE_MIC,
          capturerFlags: 0
        }
      });
      cap.on('readData', (buf: ArrayBuffer) => {
        const copy = new Uint8Array(buf.slice(0));
        this.chunks.push(copy);
        this.totalBytes += copy.length;
      });
      await cap.start();
      this.capturer = cap;
      this.channel?.invokeMethod('onSpeechState', 'listening');
      return true;
    } catch (err) {
      this.channel?.invokeMethod('onSpeechError', String(err));
      return false;
    }
  }

  private async stop(emitAudio: boolean): Promise<void> {
    const cap = this.capturer;
    this.capturer = undefined;
    if (cap) {
      try {
        await cap.stop();
        await cap.release();
      } catch (_) {
        // ignore release errors
      }
    }
    if (emitAudio && this.totalBytes > 0) {
      const wav = this.encodeWav(this.chunks, this.totalBytes, 16000);
      this.channel?.invokeMethod('onSpeechAudio', wav);
    }
    this.chunks = [];
    this.totalBytes = 0;
    this.channel?.invokeMethod('onSpeechState', 'idle');
  }

  private encodeWav(chunks: Uint8Array[], dataLen: number, sampleRate: number): Uint8Array {
    const out = new Uint8Array(44 + dataLen);
    const dv = new DataView(out.buffer);
    const writeStr = (off: number, s: string): void => {
      for (let i = 0; i < s.length; i++) out[off + i] = s.charCodeAt(i);
    };
    writeStr(0, 'RIFF');
    dv.setUint32(4, 36 + dataLen, true);
    writeStr(8, 'WAVE');
    writeStr(12, 'fmt ');
    dv.setUint32(16, 16, true);
    dv.setUint16(20, 1, true); // PCM
    dv.setUint16(22, 1, true); // mono
    dv.setUint32(24, sampleRate, true);
    dv.setUint32(28, sampleRate * 2, true);
    dv.setUint16(32, 2, true);
    dv.setUint16(34, 16, true);
    writeStr(36, 'data');
    dv.setUint32(40, dataLen, true);
    let pos = 44;
    for (const c of chunks) {
      out.set(c, pos);
      pos += c.length;
    }
    return out;
  }
}
