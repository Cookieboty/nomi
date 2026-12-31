/**
 * ↑ 找回上一条提问（MessageInput 的键盘处理调用）：
 * 把已发出消息里的内部标记（<attached-file> 块、原图查阅说明）拆掉，附件还给输入框自己的附件列表，
 * 重发时原图说明按实际附件（可能是换过图的新编号）重新生成。
 */
import { restoreChatImages } from '../../services/chatImages';
import { splitRecalledMessage } from '../../services/fileAttachments';

import { addFilesToList, addImagesToList } from './fileHandlers';
import type { RecallableChatMessage } from './keyboardHandlers';

export interface RecallComposerDeps {
  setMessage: (text: string) => void;
  setFiles: (
    updater: (cur: Parameters<typeof addFilesToList>[0]) => Parameters<typeof addFilesToList>[0],
  ) => void;
  setImages: (
    updater: (cur: Parameters<typeof addImagesToList>[0]) => Parameters<typeof addImagesToList>[0],
  ) => void;
  setImgErr: (msg: string) => void;
  conversationId: () => string | undefined;
}

export function toRecallableMessages(
  messages: ReadonlyArray<{
    role: string;
    content?: string;
    text?: string;
    images?: RecallableChatMessage['images'];
  }>,
): RecallableChatMessage[] {
  return messages.map((m) => ({
    role: m.role,
    content: m.content ?? m.text ?? '',
    images: m.images,
  }));
}

export function recallComposerMessage(last: RecallableChatMessage, deps: RecallComposerDeps): void {
  const recalled = splitRecalledMessage(last.content);
  deps.setMessage(recalled.text);
  if (recalled.files.length) {
    deps.setFiles((cur) => addFilesToList(cur, recalled.files, deps.setImgErr));
  }
  if (!last.images?.length) return;
  void restoreChatImages(last.images, deps.conversationId())
    .then((restored) => {
      if (restored.length) deps.setImages((cur) => addImagesToList(cur, restored, deps.setImgErr));
    })
    .catch(() => undefined);
}
