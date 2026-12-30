import { t as tr, useLocale } from '@nomi-ai/ui';
import React, {
  memo,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useState,
  useRef,
  useId,
} from 'react';

import {
  selectError,
  selectBusyHere,
  selectStreamingHere,
  selectViewConvoId,
  useAiChatActions,
  useAiChatSelector,
} from '../../contexts/aiChatStore';
import { useLibrary } from '../../contexts/ArtifactLibrary';
import { useManagedRuntime } from '../../contexts/ManagedRuntimeContext';
import { useAiPromptSuggestion } from '../../hooks/useAiPromptSuggestion';
import { useComposerDraftBinding } from '../../hooks/useComposerDraftBinding';
import { useNextDelegate } from '../../hooks/useNextDelegate';
import { useNextSwarm, useSwarmJoinables } from '../../hooks/useSwarm';
import { SHARED_UNSENT, createComposerDraftStore } from '../../services/composerDrafts';
import {
  delegateClient,
  setNextDelegate,
  type DelegateCli,
  type RunnerPreset,
} from '../../services/delegateClient';
import { pasteTextAttachment, shouldPasteAsFile } from '../../services/fileAttachments';
import { currentVision } from '../../services/modelCapability';
import { gatewayStateSnapshot } from '../../services/nomiModel';
import { type ImageAttachment } from '../../services/screenClient';
import { useShortcutBindings } from '../../services/shortcuts';
import { addPendingSwarmPeer, setNextSwarm, swarmClient } from '../../services/swarmClient';
import { acpCommandsToSlashCommands } from '../../slash/acpCommands';
import { agentArgQuery, filterAgents, type AgentOption } from '../../slash/agentComplete';
import {
  atPathToken,
  filterAtPathOptions,
  formatAtPathInsert,
  replaceAtPathToken,
  type AtPathOption,
  type AtPathScope,
} from '../../slash/atPathComplete';
import { filterModelOptions, modelArgQuery } from '../../slash/modelComplete';
import { argPhase, paletteQuery } from '../../slash/parse';
import { findCommand, flattenGroups, searchCommands } from '../../slash/registry';
import { withLiveContext } from '../../slash/tokens';
import type { ModelArgOption, SlashCommand } from '../../slash/types';
import { useAtPathOptions } from '../../slash/useAtPathOptions';
import { useAtPeerOptions } from '../../slash/useAtPeerOptions';
import { resolveCliGhostCompletion } from '../../utils/cliTaskCompletion';
import {
  isInsideWorkspace,
  resolveDragPath,
  type FilePathDragPayload,
} from '../../utils/filePathDrag';
import {
  CHAT_REFERENCE_FILE_EVENT,
  fileReferenceMarkdown,
  type FileReferenceRequest,
} from '../../utils/fileReference';
import {
  editJoinableRolePrompt,
  toggleJoinableWithRolePrompt,
} from '../../utils/joinableRolePrompt';
import { ArtifactComposer } from '../AssetLibrary/ArtifactComposer';
import { PermissionTip } from '../EndpointControls';
import { ErrorHint } from '../ErrorHint';
import { ComposerChangesPill } from '../SessionWorkspace/ComposerChangesPill';
import { VoiceSettingsModal, VoiceStatusRow, useChatVoice } from '../VoiceInput';

import { AttachRow } from './AttachRow';
import { ComposerBar } from './ComposerBar';
import { ComposerPalettes } from './ComposerPalettes';
import { recallComposerMessage } from './composerRecall';
import { ComposerReferenceLinks } from './ComposerReferenceLinks';
import {
  processImageFiles,
  processOtherFiles,
  addImagesToList,
  addFilesToList,
  processHostDroppedFiles,
} from './fileHandlers';
import { ImageLightbox } from './ImageLightbox';
import styles from './index.module.css';
import { createKeyDownHandler, type RecallableChatMessage } from './keyboardHandlers';
import { createSendHandler } from './sendHandlers';
import { buildAllCommands, commandsToSlashCommands, buildCommandRegistry } from './slashCommands';
import type { MessageInputProps } from './types';
import { useAutoHeight } from './useAutoHeight';
import { useCompactComposerLayout } from './useCompactComposerLayout';
import { useComposing } from './useComposing';
import { useDeliveryTarget } from './useDeliveryTarget';
import { useDragDrop } from './useDragDrop';
import { useFilePathDrop } from './useFilePathDrop';
import { useKnowledgeMode } from './useKnowledgeMode';
import {
  useReferenceDraft,
  type DraftInsertCursor,
  type DraftInsertFocus,
} from './useReferenceDraft';
import { useUncontrolledValue } from './useUncontrolledValue';

/** 发文框随内容长高（Codex 式）：空着时两行高（14px × 1.6 行高，一行字 + 留白），超过 COMPOSER_MAX 后框内滚动。 */
export const COMPOSER_MIN_HEIGHT_PX = 44;
export const COMPOSER_MAX_HEIGHT_PX = 240;

const MessageInputImpl: React.FC<MessageInputProps> = ({
  onBeforeSend,
  artifactChat,
  onSend,
  busyOverride,
  imageCapability,
  imageUnsupportedReason,
  placeholder = tr('ui.knowledge-local.type-a-message'),
  queue,
  disabled = false,
  compact = false,
  floating = false,
  hideChangesPill = false,
  onProvidersClick,
  onDesktopClick,
  onHubClick,
  onExtClick,
  onLocalClick,
  onSettingsClick,
  slash,
  onPluginsClick,
  contextMessages,
  contextModel,
  fill,
  cwd,
  roots,
  delegate,
  draftStore,
  draftKey,
  draftLock,
  endpointTab,
  modelControl,
  dropZoneRef,
  dropEvent,
  taskCompletions,
  suggestionTab,
}) => {
  // 语言切换时重渲染：memo 挡住了根组件的更新，这里自己订阅（#140）
  useLocale();
  const bindings = useShortcutBindings();
  // 单测等未传 draftStore 时用组件内私有桶，行为等同原来的本地 useState
  const [localDraftStore] = useState(createComposerDraftStore);
  const activeDraftStore = draftStore ?? localDraftStore;
  const activeDraftKey = draftKey ?? SHARED_UNSENT;
  const library = useLibrary();
  const [picker, setPicker] = useState<string>();
  const pickerKey = JSON.stringify([activeDraftKey, library?.sessionId, library?.projectId]);
  // 锁住的草稿（放回等确认期间）：这个输入栏读写它自己的那份，不改已经交出去的那份
  const {
    text: rawDraft,
    setText: setRawDraft,
    images,
    setImages,
    files,
    setFiles,
    clearActive,
  } = useComposerDraftBinding(activeDraftStore, activeDraftKey, draftLock);
  const linkedDraft = useReferenceDraft(rawDraft, setRawDraft);
  const { text: message, setText: setMessage } = linkedDraft;
  const [menuOpen, setMenuOpen] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const [slashIdx, setSlashIdx] = useState(0);
  const [slashClosed, setSlashClosed] = useState<string | null>(null);
  const [agentIdx, setAgentIdx] = useState(0);
  /** `/model ` 补全：候选（null = 还在读）、高亮项、按 Esc 关掉时的输入 */
  const [modelOpts, setModelOpts] = useState<ModelArgOption[] | null>(null);
  const [modelIdx, setModelIdx] = useState(0);
  const [modelClosed, setModelClosed] = useState<string | null>(null);
  /** 按 Esc 关掉助手列表时的输入；输入一变就重新出现 */
  const [agentClosed, setAgentClosed] = useState<string | null>(null);
  /** `/agent ` 补全用的已安装 agent（委派设置里的检测结果）；null = 还没读到 */
  const [agentInstalled, setAgentInstalled] = useState<DelegateCli[] | null>(null);
  const [agentPresets, setAgentPresets] = useState<RunnerPreset[]>([]);
  /** @ 路径补全：光标、高亮项、Esc 关闭快照、面板内搜索与范围过滤 */
  const [caret, setCaret] = useState(0);
  const [atIdx, setAtIdx] = useState(0);
  const [atClosed, setAtClosed] = useState<string | null>(null);
  const [atPanelQuery, setAtPanelQuery] = useState('');
  const [atScope, setAtScope] = useState<AtPathScope>('all');
  const [dismissedGhost, setDismissedGhost] = useState<string | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const { deliveryTarget, toggleDeliveryTarget, clearDeliveryTarget } = useDeliveryTarget(
    activeDraftKey,
    Boolean(artifactChat && library?.enabled),
    textareaRef,
  );
  const fileInputId = useId();
  const composerDropTargetId = useId();
  const containerRef = useRef<HTMLDivElement>(null);
  const segmentRefs = useRef<Map<number, HTMLTextAreaElement>>(new Map());
  const activeCursorRef = useRef<DraftInsertCursor | null>(null);
  const pendingFocusRef = useRef<DraftInsertFocus | null>(null);
  const [focusTick, setFocusTick] = useState(0);
  const refCountRef = useRef(linkedDraft.references.length);
  useLayoutEffect(() => {
    refCountRef.current = linkedDraft.references.length;
  }, [linkedDraft.references.length]);
  const userCaretTouchedRef = useRef(false);
  useEffect(() => {
    userCaretTouchedRef.current = false;
    activeCursorRef.current = null;
  }, [activeDraftKey]);
  useEffect(() => {
    if (!rawDraft) activeCursorRef.current = null;
  }, [rawDraft]);
  const multiline = useCompactComposerLayout(textareaRef, message, compact && floating);

  // 组字状态（IME）：组字期间不写文本、不量高度；漏 compositionend 时能自愈。
  // 这两个 hook 必须排在下面的光标恢复 effect 之前：先写 DOM，再摆光标。
  const {
    composingRef,
    clearComposing,
    markComposing,
    onCompositionStart,
    onCompositionEnd,
    isCompositionEvent,
    isComposing,
  } = useComposing(textareaRef, (el) => {
    setMessage(el.value);
    if (el.value !== message) setDismissedGhost(null);
    const start = el.selectionStart ?? el.value.length;
    const end = el.selectionEnd ?? start;
    setCaret(start);
    activeCursorRef.current = {
      segmentIndex: refCountRef.current,
      start,
      end,
    };
  });

  // 输入框是非受控的：DOM 自己持有文本，React 只在外部改值且不在组字时写回。
  useUncontrolledValue(textareaRef, message, isComposing, clearComposing);
  const pendingCaret = useRef<number | null>(null);
  // 列向 flex 里 flex:1 的基准高度是 0，行内 height 不生效，所以这里按内容写回，并封顶。
  useAutoHeight(
    textareaRef,
    message,
    compact || floating ? 24 : COMPOSER_MIN_HEIGHT_PX,
    COMPOSER_MAX_HEIGHT_PX,
  );
  useLayoutEffect(() => {
    const el = textareaRef.current;
    if (!el) return;
    const datasetCaret = el.dataset.newlineCaret;
    const caret = pendingCaret.current ?? (datasetCaret ? Number(datasetCaret) : null);
    if (caret === null || !Number.isFinite(caret)) return;
    pendingCaret.current = null;
    delete el.dataset.newlineCaret;
    el.setSelectionRange(caret, caret);
    if (caret === el.value.length) el.scrollTop = el.scrollHeight;
  }, [message]);
  // 挂载时已有的请求视为处理过（切标签重挂载不再重复填入）
  const seenFill = useRef(fill?.nonce);
  const fillNonce = fill?.nonce;
  // 图片附件操作需要在填充 effect 之前声明，避免渲染期间闭包引用后置声明。
  const [viewing, setViewing] = useState<ImageAttachment | null>(null);
  const closeViewer = useCallback(() => setViewing(null), []);
  const [imgErr, setImgErr] = useState('');
  const addImages = useCallback(
    (list: ImageAttachment[]) => {
      setImgErr('');
      setImages((cur) => addImagesToList(cur, list, setImgErr));
      requestAnimationFrame(() => textareaRef.current?.focus());
    },
    [setImages],
  );
  useEffect(() => {
    if (!fill || fill.nonce === seenFill.current) return;
    seenFill.current = fill.nonce;
    if (fill.text) {
      const cursor = userCaretTouchedRef.current ? activeCursorRef.current : null;
      linkedDraft.insert(fill.text, cursor, (focus) => {
        pendingFocusRef.current = focus;
      });
      userCaretTouchedRef.current = true;
    } else {
      pendingFocusRef.current = {
        segmentIndex: refCountRef.current,
        caret: textareaRef.current?.value.length ?? message.length,
      };
    }
    // Fill is an imperative handoff from the quote/reference picker. Keep the update in
    // this effect so the newly inserted comment receives focus before the caller continues.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    if (fill.images?.length) addImages(fill.images);
    setFocusTick((n) => n + 1);
  }, [fillNonce]); // eslint-disable-line react-hooks/exhaustive-deps -- 只按 nonce 触发

  useLayoutEffect(() => {
    const pending = pendingFocusRef.current;
    if (!pending) return;
    pendingFocusRef.current = null;
    const applyFocus = () => {
      const target =
        pending.segmentIndex >= refCountRef.current
          ? textareaRef.current
          : (segmentRefs.current.get(pending.segmentIndex) ?? textareaRef.current);
      if (!target) return;
      const pos = Math.max(0, Math.min(pending.caret, target.value.length));
      target.focus();
      target.setSelectionRange(pos, pos);
      if (pos === target.value.length) target.scrollTop = target.scrollHeight;
      activeCursorRef.current = {
        segmentIndex: pending.segmentIndex,
        start: pos,
        end: pos,
      };
      if (target === textareaRef.current) setCaret(pos);
    };
    applyFocus();
    requestAnimationFrame(applyFocus);
  }, [rawDraft, linkedDraft.references.length, focusTick]);
  // slices only: streamed frames (message content) do not rerender the composer
  const { dispatch, actions, store: chatStore } = useAiChatActions();
  // 只看当前展示的会话：别的会话在回复时，这里照常可以发送，也不显示停止键
  const isLoading = useAiChatSelector(selectBusyHere);
  const streaming = useAiChatSelector(selectStreamingHere);
  const chatError = useAiChatSelector(selectError);
  const viewConvoId = useAiChatSelector(selectViewConvoId);
  const swarmJoinables = useSwarmJoinables();
  // 知识库问答模式（Ctrl/Cmd+Shift+K 切换），记住上次的选择
  // `/cli 名字`：下一个需求交给哪个 agent（输入栏上的 chip，点 × 取消）
  const nextDelegate = useNextDelegate();
  const nextSwarm = useNextSwarm();
  const { kbMode, kbAvailable, toggleKb } = useKnowledgeMode(textareaRef);

  // ───── 图片附件：粘贴 / 拖入（images/files 由 draft binding 持有）─────
  const addFiles = useCallback(
    async (files: File[]) => {
      const imgs = await processImageFiles(files, setImgErr);
      if (imgs.length) addImages(imgs);
      return imgs.length > 0;
    },
    [addImages],
  );
  const addOtherFiles = useCallback(
    async (list: File[]) => {
      const out = await processOtherFiles(list, setImgErr);
      if (!out.length) return;
      setFiles((cur) => addFilesToList(cur, out, setImgErr));
      requestAnimationFrame(() => textareaRef.current?.focus());
    },
    [setFiles],
  );
  const takeFiles = useCallback(
    (list: File[]) => {
      if (!list.length) return false;
      const imgs = list.filter((f) => f.type.startsWith('image/'));
      const others = list.filter((f) => !f.type.startsWith('image/'));
      if (imgs.length) void addFiles(imgs);
      if (others.length) void addOtherFiles(others);
      return true;
    },
    [addFiles, addOtherFiles],
  );
  /**
   * 粘贴入口：文件优先（图 / 其它附件），否则看是不是长文本。
   * 长文本不当正文塞进输入框，而是当成一份「黏贴文本」附件（见 shouldPasteAsFile）；
   * 返回 true 表示已接管这次粘贴（调用方 preventDefault，不让它默认插进 textarea）。
   */
  const takePaste = useCallback(
    ({ files, text }: { files: File[]; text: string }) => {
      if (files.length) return takeFiles(files);
      if (!text || !shouldPasteAsFile(text)) return false;
      setFiles((cur) => addFilesToList(cur, [pasteTextAttachment(text)], setImgErr));
      requestAnimationFrame(() => textareaRef.current?.focus());
      return true;
    },
    [takeFiles, setFiles],
  );
  // 只有元数据明确说不支持看图才提示；没有元数据（undefined）不吓用户，也不按名字猜
  const visionKnown = currentVision();
  // agent 标签由调用方给出发图能力（当前 CLI 模型），不能拿 Nomi 自己的模型去判断
  const visionWarn =
    images.length > 0 &&
    (imageCapability !== undefined ? imageCapability === 'none' : visionKnown === false);

  const handleSend = createSendHandler(
    {
      actions,
      library: artifactChat ? library : null,
      currentSession: () => chatStore.get()?.ipcClient?.ensureConversationId?.(),
      canRestore: () => {
        const draft = activeDraftStore.read(activeDraftKey);
        return !draft.text && !draft.images.length && !draft.files.length;
      },
      conversationId: () => viewConvoId ?? chatStore.get()?.ipcClient?.ensureConversationId?.(),
      onBeforeSend,
      onSend,
      busyOverride,
      imageCapability,
      imageUnsupportedReason,
      kbMode,
      kbAvailable,
      deliveryTarget,
      clearDeliveryTarget,
      busy: busyOverride ?? isLoading,
      queue,
      slash,
      getRegistry,
      clearActive,
      setImgErr,
      setImages,
      setFiles,
      setMessage,
    },
    linkedDraft,
    images,
    files,
  );

  const syncCaret = () => {
    const el = textareaRef.current;
    if (el == null) return;
    const len = el.value.length;
    const start = Math.min(el.selectionStart ?? len, len);
    const end = Math.min(el.selectionEnd ?? start, len);
    if (el.value.includes('@') || start === len) setCaret(start);
    activeCursorRef.current = { segmentIndex: refCountRef.current, start, end };
  };

  const handleSegmentCursor = useCallback((cursor: DraftInsertCursor) => {
    userCaretTouchedRef.current = true;
    activeCursorRef.current = cursor;
  }, []);

  const handleChange = (e: React.ChangeEvent<HTMLTextAreaElement>) => {
    // 组字中途不把文本写进 React：一写就会覆盖半截的组字内容，高度测量也会把候选条带走。
    if (isCompositionEvent(e.nativeEvent as InputEvent)) {
      // 漏了 compositionstart 就在这里补标记，自动高度才不会在半路重排
      if (!composingRef.current) markComposing(e.target);
      return;
    }
    // 确认不是组字：标记还挂着（漏了 compositionend）就顺手清掉，输入框不会一直哑着。
    clearComposing(e.target);
    userCaretTouchedRef.current = true;
    const len = e.target.value.length;
    const start = Math.min(e.target.selectionStart ?? len, len);
    const end = Math.min(e.target.selectionEnd ?? start, len);
    setMessage(e.target.value);
    setCaret(start);
    activeCursorRef.current = {
      segmentIndex: refCountRef.current,
      start,
      end,
    };
    setSlashIdx(0);
    setAgentIdx(0);
    setAtIdx(0);
    setDismissedGhost(null);
    // 刚敲下一个新的 `@`：重新读工作区树（文件可能刚被助手改过）
    const tok = atPathToken(e.target.value, e.target.selectionStart ?? e.target.value.length);
    if (tok && tok.query === '' && e.target.value.length > message.length) atPaths.reload();
    // 刚敲下 `/`：重新读一次项目 / 用户命令目录（文件可能刚被改过）
    if (e.target.value === '/') slash?.refresh();
  };

  const busy = busyOverride ?? isLoading;
  const isDisabled =
    disabled ||
    (busyOverride !== undefined ? (queue ? false : busyOverride) : queue ? false : isLoading);

  const appendRef = linkedDraft.append;

  const insertDroppedFilePath = (payload: FilePathDragPayload) => {
    const abs = resolveDragPath(payload.path, cwd);
    if (!abs) return;
    appendRef(fileReferenceMarkdown(abs, payload.kind));
    requestAnimationFrame(() => textareaRef.current?.focus());
  };

  async function takeHostFiles(list: Parameters<typeof processHostDroppedFiles>[0]) {
    if (isDisabled || containerRef.current?.closest('[hidden]')) return;
    // 目录和工作区文件引用原路径，工作区外的普通文件仍作为附件。
    const references: string[] = [];
    const outside: typeof list = [];
    for (const f of list) {
      const abs = resolveDragPath(f.path, cwd);
      if (abs && (f.isDir || isInsideWorkspace(abs, cwd))) {
        references.push(fileReferenceMarkdown(abs, f.isDir ? 'dir' : 'file'));
      } else if (!f.isDir) outside.push(f);
    }
    if (references.length) {
      appendRef(references.join('\n'));
      requestAnimationFrame(() => textareaRef.current?.focus());
    }
    if (!outside.length) return;
    const { images: imgs, files: fileList } = await processHostDroppedFiles(outside, setImgErr);
    if (imgs.length) void addFiles(imgs);
    if (fileList.length) {
      setFiles((cur) => addFilesToList(cur, fileList, setImgErr));
      requestAnimationFrame(() => textareaRef.current?.focus());
    }
  }
  const dragOver = useDragDrop(takeFiles, takeHostFiles, containerRef, composerDropTargetId);

  const pathDragOver = useFilePathDrop({
    zoneRef: dropZoneRef ?? containerRef,
    disabled: isDisabled,
    onDrop: insertDroppedFilePath,
    eventName: dropEvent,
  });

  /**
   * 文件菜单「添加到当前对话」：把文件加成一个**引用卡片**，不是 `@路径` 文本。
   * 菜单可能挂在顶栏 / 胶囊 / 侧边栏（不在输入框的 React 树里），所以走 window 事件。
   * append 走的是草稿解析器，插进去就是一行 `[文件名](/绝对路径)`，渲染成胶囊。
   */
  useEffect(() => {
    const onRef = (e: Event) => {
      const detail = (e as CustomEvent<FileReferenceRequest>).detail;
      if (!detail?.path || (detail.kind !== 'file' && detail.kind !== 'dir')) return;
      appendRef(fileReferenceMarkdown(detail.path, detail.kind));
      requestAnimationFrame(() => textareaRef.current?.focus());
    };
    window.addEventListener(CHAT_REFERENCE_FILE_EVENT, onRef);
    return () => window.removeEventListener(CHAT_REFERENCE_FILE_EVENT, onRef);
  }, [appendRef]);

  // 停止：Nomi 流式生成中，或 agent 标签自带的停止；输入为空才显示（有字时发送键是「排队」）
  const stopFn =
    busyOverride === undefined ? (streaming ? actions.stopGeneration : undefined) : queue?.onStop;
  // 仅在运行中（busy）才可能出现停止键：排队模式下输入为空才停止（有字时发送键是「排队」）。
  // 旧写法缺 busy 前置条件，导致 CLI 标签空闲时也显示停止键（点击 tabs.cancel 空操作）。
  const canStop =
    !!stopFn &&
    busy &&
    (!queue || (!linkedDraft.serialized.trim() && !images.length && !files.length));

  // 语音：自动发送（对话空闲时）或填入输入框
  const busyRef = useRef(false);
  useEffect(() => {
    busyRef.current = isDisabled || busy;
  }, [isDisabled, busy]);
  const onVoiceText = useCallback(
    (text: string, autoSend: boolean) => {
      if (autoSend && !busyRef.current && (!onBeforeSend || onBeforeSend())) {
        void (onSend
          ? Promise.resolve(onSend(text))
          : kbMode && kbAvailable
            ? actions.askKnowledge(text)
            : actions.sendStreamMessage(text));
        return;
      }
      setMessage((m) => (m ? `${m} ${text}` : text));
      requestAnimationFrame(() => textareaRef.current?.focus());
    },
    [onBeforeSend, onSend, actions, kbMode, kbAvailable, setMessage],
  );
  const cv = useChatVoice({ disabled, onText: onVoiceText });

  const onAttach = useCallback(() => {
    document.getElementById(fileInputId)?.click();
  }, [fileInputId]);
  const openArtifactsPicker = useCallback(() => setPicker(pickerKey), [pickerKey]);
  const openCvSettings = useCallback(() => cv.setShowSettings(true), [cv]);
  const artifactOn = Boolean(artifactChat && library?.enabled);
  const commands = buildAllCommands(
    {
      onAttach,
      onArtifacts: artifactOn ? openArtifactsPicker : undefined,
      onDeliveryTarget: artifactOn ? toggleDeliveryTarget : undefined,
      onProvidersClick,
      onDesktopClick,
      onHubClick,
      onExtClick,
      onLocalClick,
      onSettingsClick,
      onPluginsClick,
      toggleKb,
      insertAt,
    },
    {
      bindings,
      kbMode,
      kbAvailable,
      deliveryTarget,
      artifactDeliveryAvailable: artifactOn,
      cwd,
      delegate,
      cvReady: cv.ready,
      cvAvailable: cv.v.available,
      onCvSettings: openCvSettings,
    },
  ).filter((c) => c.show);
  const uiSlash = commandsToSlashCommands(commands);
  const managed = useManagedRuntime();
  const managedCommands = !onSend && managed?.isManagedActive ? managed.view?.commands : undefined;
  const managedSlash = useMemo(
    () => acpCommandsToSlashCommands(managedCommands),
    [managedCommands],
  );
  const managedCtxTokens =
    !onSend && managed?.isManagedActive ? managed.view?.contextTokens : undefined;
  const managedCtxWindow =
    !onSend && managed?.isManagedActive ? managed.view?.contextWindow : undefined;
  const effectiveContextMessages = useMemo(() => {
    if (managedCtxTokens !== undefined && managedCtxTokens > 0) {
      return withLiveContext(contextMessages ?? [], {
        tokens: managedCtxTokens,
        ...(managedCtxWindow ? { window: managedCtxWindow } : {}),
      });
    }
    return contextMessages;
  }, [contextMessages, managedCtxTokens, managedCtxWindow]);
  const managedModel =
    !onSend &&
    managed?.isManagedActive &&
    managed.view?.model &&
    managed.view.model !== 'cli-default' &&
    managed.view.model !== 'chat-route'
      ? managed.view.model
      : undefined;
  const effectiveContextModel = contextModel ?? managedModel;
  // 函数声明（提升）：handleSend 在渲染期就捕获了这个引用
  function getRegistry() {
    return buildCommandRegistry([...uiSlash, ...managedSlash], slash);
  }
  const inSlash = !linkedDraft.references.length && message.startsWith('/');
  const registry = inSlash ? getRegistry() : [];
  const slashQuery = paletteQuery(message);
  const slashGroups = slashQuery === null ? [] : searchCommands(registry, slashQuery);
  const slashFlat = flattenGroups(slashGroups);
  const blockedSlash =
    slashQuery &&
    slashFlat.length === 0 &&
    findCommand(registry, slashQuery)?.kind === 'unsupported'
      ? slashQuery
      : undefined;
  const slashOpen =
    slashQuery !== null &&
    slashClosed !== message &&
    (slashFlat.length > 0 || (!!slash && slashQuery !== ''));
  const agentQuery = slash ? agentArgQuery(message, registry) : null;
  const agentOptions =
    agentQuery === null
      ? []
      : filterAgents(agentInstalled, agentQuery, agentPresets, gatewayStateSnapshot());
  const agentOpen = agentQuery !== null && agentClosed !== message;
  /** 从助手列表选中：补成 `/agent <id> ` */
  function pickAgent(o: AgentOption) {
    const a = argPhase(message);
    if (!a) return;
    setMessage(`/${a.name} ${o.id} `);
    setAgentIdx(0);
    textareaRef.current?.focus();
  }
  const agentPhase = agentQuery !== null;
  useEffect(() => {
    if (!agentPhase || !delegateClient.available()) return;
    let live = true;
    void delegateClient
      .settings()
      .then((v) => {
        if (!live) return;
        setAgentInstalled(Array.isArray(v?.installed) ? v.installed : []);
        setAgentPresets(v?.enabled && Array.isArray(v?.presets) ? v.presets : []);
      })
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, [agentPhase]);
  const modelQuery = slash ? modelArgQuery(message, registry) : null;
  const modelOptions = modelQuery === null ? [] : filterModelOptions(modelOpts, modelQuery);
  const modelOpen = modelQuery !== null && modelClosed !== message && !!slash?.modelOptions;
  /** 从模型列表选中：补成 `/model <value>` */
  function pickModelArg(o: ModelArgOption) {
    const a = argPhase(message);
    if (!a) return;
    setMessage(`/${a.name} ${o.value}`);
    setModelIdx(0);
    textareaRef.current?.focus();
  }
  // 进入 `/model ` 参数阶段时读一次候选（会话的模型目录 / 网关模型），离开时清掉
  const modelPhase = modelQuery !== null;
  const loadModelOptions = slash?.modelOptions;
  useEffect(() => {
    if (!modelPhase || !loadModelOptions) return;
    let live = true;
    void loadModelOptions()
      .then((v) => live && setModelOpts(v))
      .catch(() => live && setModelOpts([]));
    return () => {
      live = false;
      setModelOpts(null);
      setModelIdx(0);
    };
  }, [modelPhase, loadModelOptions]);
  const atToken = atPathToken(message, caret);
  const chatState = chatStore.get();
  const curIpc = chatState?.ipcClient;
  const curConvoId = viewConvoId ?? curIpc?.currentConversationId?.();
  const curMeta = curConvoId ? curIpc?.conversationStore?.()?.get(curConvoId) : undefined;
  const curJoinableEntry = curConvoId ? swarmJoinables.get(curConvoId) : undefined;
  const canToggleJoinable = Boolean(delegate && curConvoId && swarmClient.available());
  const curProjectId = typeof curMeta?.projectId === 'string' ? curMeta.projectId : undefined;
  const atCandidateReady =
    atToken !== null && !slashOpen && !agentOpen && !modelOpen && atClosed !== message;
  const peerAtOptions = useAtPeerOptions(
    atCandidateReady,
    curIpc,
    curConvoId,
    curProjectId,
    cwd ?? undefined,
  );
  const atOpen = atCandidateReady && (Boolean(cwd) || peerAtOptions.length > 0);
  const atPaths = useAtPathOptions(atOpen && Boolean(cwd), cwd, roots);
  const visibleAtPanelQuery = atOpen ? atPanelQuery : '';
  const visibleAtScope = atOpen ? atScope : 'all';
  const effectiveAtQuery = [atToken?.query ?? '', visibleAtPanelQuery].filter(Boolean).join(' ');
  const atOptions = useMemo(
    () =>
      atToken
        ? filterAtPathOptions(
            [...peerAtOptions, ...atPaths.options],
            effectiveAtQuery,
            50,
            visibleAtScope,
          )
        : [],
    [atToken, peerAtOptions, atPaths.options, effectiveAtQuery, visibleAtScope],
  );
  const atHasPeers = peerAtOptions.length > 0;
  const atHasSameDirPeers = peerAtOptions.some((o) => o.sameWorkspace);
  const atHasFiles = Boolean(cwd && atPaths.options.length > 0);

  function pickAtPath(o: AtPathOption) {
    const token = atPathToken(message, caret);
    if (!token) return;
    if (o.kind === 'nomi' && o.conversationId) {
      addPendingSwarmPeer(o.conversationId, curConvoId);
      if (!nextSwarm) {
        setNextSwarm({ preferredCLIs: [] });
      }
    }
    const insert = formatAtPathInsert(o);
    const next = replaceAtPathToken(message, token, insert);
    setMessage(next.text);
    setCaret(next.caret);
    setAtIdx(0);
    // Dismiss so caret at end of @path does not keep atOpen (mirrors Esc/atClosed)
    setAtClosed(next.text);
    requestAnimationFrame(() => {
      const el = textareaRef.current;
      if (!el) return;
      el.focus();
      el.setSelectionRange(next.caret, next.caret);
    });
  }

  function handleAtSearchKeyDown(e: React.KeyboardEvent<HTMLInputElement>) {
    const n = atOptions.length;
    if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && n) {
      e.preventDefault();
      const d = e.key === 'ArrowDown' ? 1 : -1;
      setAtIdx((i) => (i + d + n) % n);
      return;
    }
    const o = n ? atOptions[Math.min(atIdx, n - 1)] : undefined;
    if (o && (e.key === 'Enter' || e.key === 'Tab')) {
      e.preventDefault();
      pickAtPath(o);
      return;
    }
    if (e.key === 'Escape') {
      e.preventDefault();
      setAtClosed(message);
      requestAnimationFrame(() => textareaRef.current?.focus());
    }
  }

  const argState = slash ? argPhase(message) : null;
  const argCmd = argState ? findCommand(registry, argState.name) : null;
  // 命令名已定、正在输参数：显示参数提示
  const argHint =
    argCmd?.args && !argCmd.disabled && !argState?.args && !agentOpen && !modelOpen ? argCmd : null;
  /** 「引用文件」：在光标处插入 `@`（前面不是空白时先补一个空格），打开工作区文件面板 */
  function insertAt() {
    const el = textareaRef.current;
    const at = el?.selectionStart ?? message.length;
    const before = message.slice(0, at);
    const ins = before && !/\s$/.test(before) ? ' @' : '@';
    const next = before + ins + message.slice(at);
    const pos = at + ins.length;
    setMessage(next);
    setCaret(pos);
    setAtIdx(0);
    setAtPanelQuery('');
    setAtScope('all');
    atPaths.reload();
    requestAnimationFrame(() => {
      el?.focus();
      el?.setSelectionRange(pos, pos);
    });
  }
  /** 从面板选中命令：需要参数的先补全成 `/name `，其余直接执行 */
  function pickCommand(c: SlashCommand, mode: 'run' | 'complete') {
    // 被禁用的同名项没有可补的参数：直接执行，让执行层给出不能发送的说明
    const needsArgs =
      !c.disabled &&
      !!c.args &&
      (c.kind === 'passthrough' || c.kind === 'expand' || c.args.hint.startsWith('<'));
    if (mode === 'complete' || (needsArgs && slash)) {
      setMessage(`/${c.name} `);
      setSlashIdx(0);
      textareaRef.current?.focus();
      return;
    }
    setMenuOpen(false);
    setMessage('');
    if (slash) void slash.run(`/${c.name}`, getRegistry());
    else void c.run('', undefined as never);
  }

  const aiSuggestion = useAiPromptSuggestion({
    tab: compact || disabled ? undefined : suggestionTab,
    view: managed?.view,
    messages: contextMessages,
    scope: activeDraftKey,
    busy,
    editing: !!rawDraft || images.length > 0 || files.length > 0,
    isComposing,
    dismissed: dismissedGhost,
  });
  const suggestions = aiSuggestion ? [aiSuggestion, ...(taskCompletions ?? [])] : taskCompletions;
  const candidate =
    suggestions?.length &&
    images.length === 0 &&
    files.length === 0 &&
    !isDisabled &&
    !busy &&
    !compact &&
    !slashOpen &&
    !agentOpen &&
    !modelOpen &&
    !atOpen &&
    linkedDraft.references.length === 0 &&
    (message === '' || caret === message.length)
      ? resolveCliGhostCompletion(message, suggestions)
      : null;
  // 空草稿在会话间相同，Esc 只针对当前会话、轮次和候选。
  const ghostKey =
    candidate &&
    JSON.stringify([
      activeDraftKey,
      candidate.suggestion.turnId,
      candidate.suggestion.id,
      candidate.fullText,
    ]);
  const ghostCompletion = dismissedGhost === ghostKey ? null : candidate;

  function applyCompletionText(nextText: string) {
    pendingCaret.current = nextText.length;
    setMessage(nextText);
    setCaret(nextText.length);
    setDismissedGhost(null);
  }

  /** ↑ 找回上一条提问：正文与附件拆开，附件还给输入框自己的附件列表（重发时原图说明按实际附件重新生成） */
  const recallLastMessage = (last: RecallableChatMessage) =>
    recallComposerMessage(last, {
      setMessage,
      setFiles,
      setImages,
      setImgErr,
      conversationId: () => viewConvoId ?? chatStore.get()?.ipcClient?.ensureConversationId?.(),
    });

  // The factory only stores event callbacks. None of the ref-backed callbacks run during render.
  // eslint-disable-next-line react-hooks/refs
  const handleKeyDown = createKeyDownHandler({
    agentOpen,
    agentOptions,
    agentIdx,
    agentQuery,
    setAgentIdx,
    setAgentClosed,
    pickAgent,
    modelOpen,
    modelOptions,
    modelIdx,
    modelQuery,
    setModelIdx,
    setModelClosed,
    pickModelArg,
    slashOpen,
    slashFlat,
    slashIdx,
    setSlashIdx,
    setSlashClosed,
    pickCommand,
    setMessage,
    atOpen,
    atOptions,
    atIdx,
    setAtIdx,
    setAtClosed,
    pickAtPath,
    message,
    hasReferences: linkedDraft.references.length > 0,
    busy,
    handleSend,
    getChatMessages: () =>
      onSend && contextMessages
        ? contextMessages.map((m) => ({
            role: m.role,
            content:
              (m as { content?: string; text?: string }).content ??
              (m as { text?: string }).text ??
              '',
          }))
        : chatStore.get().messages,
    recallLastMessage,
    ghostCompletion,
    acceptGhostCompletion: ghostCompletion
      ? () => applyCompletionText(ghostCompletion.fullText)
      : undefined,
    dismissGhostCompletion: ghostCompletion ? () => setDismissedGhost(ghostKey) : undefined,
  });

  const onComposerDelegate = (
    target: Parameters<typeof setNextDelegate>[0],
    meta: Parameters<typeof setNextDelegate>[1],
  ) => {
    setNextDelegate(target, meta);
    requestAnimationFrame(() => textareaRef.current?.focus());
  };
  const onComposerClearDelegate = () => setNextDelegate(null);
  const onComposerSelectSwarm = (enabled: boolean) => {
    setNextSwarm(enabled ? { preferredCLIs: [] } : null);
    requestAnimationFrame(() => textareaRef.current?.focus());
  };
  const onComposerSend = () => {
    void handleSend(queue ? 'queue' : undefined);
  };
  const onComposerInsert = () => {
    void handleSend('steer');
  };
  const onComposerQueue = () => {
    void handleSend('queue');
  };

  return (
    <div
      ref={containerRef}
      className={styles.messageInputContainer}
      data-nomi-part="composer"
      data-file-drop-target=""
      data-nomi-composer-drop-target={composerDropTargetId}
    >
      {chatError && (
        <ErrorHint
          error={chatError}
          onDismiss={() => dispatch({ type: 'SET_ERROR', payload: undefined })}
        />
      )}

      <div className={styles.voiceRow}>
        <VoiceStatusRow cv={cv} />
      </div>
      {!compact && !modelControl && <PermissionTip tab={endpointTab} />}
      {viewing && images.some((x) => x.id === viewing.id) && (
        <ImageLightbox image={viewing} onClose={closeViewer} />
      )}
      {!hideChangesPill && contextMessages?.length ? (
        <ComposerChangesPill messages={contextMessages} />
      ) : null}
      <div
        className={`${styles.inputWrapper} ${compact ? styles.compact : ''} ${floating ? styles.floating : ''} ${multiline ? styles.multiline : ''} ${dragOver || pathDragOver ? styles.dragOver : ''}`}
        data-nomi-part="composer-box"
        data-compact={compact || undefined}
        data-active={isLoading || streaming || busyOverride ? 'true' : undefined}
      >
        {pathDragOver && (
          <div className={styles.pathDropHint} data-testid="chat-path-drop-hint" aria-live="polite">
            {tr('ui.session-workspace.drop-path-to-insert')}
          </div>
        )}
        <ComposerPalettes
          slashOpen={slashOpen}
          slashGroups={slashGroups}
          slashFlatLength={slashFlat.length}
          slashIdx={slashIdx}
          slashQuery={slashQuery}
          blockedSlash={blockedSlash}
          onPickCommand={(c) => pickCommand(c, 'run')}
          onHoverCommand={setSlashIdx}
          agentOpen={agentOpen}
          agentOptions={agentOptions}
          agentIdx={agentIdx}
          onPickAgent={pickAgent}
          onHoverAgent={setAgentIdx}
          modelOpen={modelOpen}
          modelOptions={modelOptions}
          modelLoading={modelOpts === null}
          modelIdx={modelIdx}
          onPickModel={pickModelArg}
          onHoverModel={setModelIdx}
          atOpen={atOpen}
          atOptions={atOptions}
          atIdx={atIdx}
          onPickAtPath={pickAtPath}
          onHoverAtPath={setAtIdx}
          atSearchQuery={visibleAtPanelQuery}
          onAtSearchChange={(q) => {
            setAtPanelQuery(q);
            setAtIdx(0);
          }}
          atScope={visibleAtScope}
          onAtScopeChange={(sc) => {
            setAtScope(sc);
            setAtIdx(0);
          }}
          atHasPeers={atHasPeers}
          atHasSameDirPeers={atHasSameDirPeers}
          atHasFiles={atHasFiles}
          onAtSearchKeyDown={handleAtSearchKeyDown}
          argHint={argHint}
        />
        {(images.length > 0 || files.length > 0 || imgErr) && (
          <AttachRow
            images={images}
            files={files}
            imgErr={imgErr}
            visionWarn={visionWarn}
            imageCapability={imageCapability}
            imageUnsupportedReason={imageUnsupportedReason}
            onView={setViewing}
            onRemoveImage={(id) => setImages((c) => c.filter((x) => x.id !== id))}
            onRemoveFile={(id) => setFiles((c) => c.filter((x) => x.id !== id))}
          />
        )}
        {artifactChat && library && (
          <ArtifactComposer
            key={pickerKey}
            open={picker === pickerKey}
            close={() => setPicker(undefined)}
            recent={!rawDraft && !contextMessages?.length && !images.length && !files.length}
          />
        )}
        <ComposerReferenceLinks
          draft={linkedDraft}
          disabled={isDisabled}
          busy={busy}
          queue={queue}
          onSend={handleSend}
          onPaste={takePaste}
          segmentRefs={segmentRefs}
          onSegmentCursor={handleSegmentCursor}
        />
        <div className={styles.textareaWrap} data-ghost={ghostCompletion ? 'true' : undefined}>
          {ghostCompletion && (
            <div
              className={styles.ghostLayer}
              aria-hidden="true"
              data-testid="cli-ghost-completion"
            >
              <span className={styles.ghostTyped}>{message}</span>
              <span className={styles.ghostSuffix}>{ghostCompletion.suffix}</span>
              <kbd className={styles.ghostTab}>
                {tr('ui.session-workspace.cli-task-completion-tab-hint')}
              </kbd>
            </div>
          )}
          <textarea
            ref={textareaRef}
            // 非受控：见上方同步 effect。受控 value 在组字期间回写会吞掉刚打的字。
            defaultValue={message}
            onChange={handleChange}
            onKeyDown={handleKeyDown}
            onSelect={syncCaret}
            onFocus={() => {
              userCaretTouchedRef.current = true;
              syncCaret();
            }}
            onKeyUp={() => {
              userCaretTouchedRef.current = true;
              syncCaret();
            }}
            onClick={() => {
              userCaretTouchedRef.current = true;
              syncCaret();
            }}
            onCompositionStart={onCompositionStart}
            onCompositionEnd={onCompositionEnd}
            onBlur={(e) => clearComposing(e.currentTarget)}
            onPaste={(e) => {
              const files = Array.from(e.clipboardData.files);
              const text = e.clipboardData.getData('text/plain');
              if (takePaste({ files, text })) e.preventDefault();
            }}
            placeholder={
              ghostCompletion && !message
                ? ''
                : queue && busy
                  ? queue.steerable
                    ? tr('ui.usage-tools.running-enter-inserts-ctrl-enter-queues')
                    : // 底座不支持插入（capabilities.steer !== true）：诚实提示只能排队
                      tr('ui.usage-tools.running-queue-only')
                  : busyOverride !== undefined
                    ? placeholder
                    : kbMode && kbAvailable
                      ? tr('ui.knowledge-local.ask-the-knowledge-base-answers-include-citations')
                      : placeholder
            }
            disabled={isDisabled}
            className={styles.messageTextarea}
            aria-label={tr('ui.mascot-theme.message-input')}
            aria-autocomplete={ghostCompletion ? 'inline' : undefined}
            aria-description={
              ghostCompletion
                ? tr(
                    'ui.session-workspace.cli-task-completion-description',
                    ghostCompletion.fullText,
                  )
                : undefined
            }
            data-testid="chat-input"
            rows={1}
          />
        </div>

        <ComposerBar
          commands={commands}
          menuOpen={menuOpen}
          onMenuOpenChange={setMenuOpen}
          fileInputRef={fileInputRef}
          fileInputId={fileInputId}
          onFiles={takeFiles}
          onDelegate={onComposerDelegate}
          kbMode={kbMode}
          kbAvailable={kbAvailable}
          toggleKb={toggleKb}
          deliveryTarget={deliveryTarget}
          onClearDeliveryTarget={clearDeliveryTarget}
          nextDelegate={nextDelegate}
          onClearDelegate={onComposerClearDelegate}
          showTopologyToggle={Boolean(delegate && delegateClient.available())}
          swarmActive={Boolean(delegate && nextSwarm)}
          onSelectSwarm={onComposerSelectSwarm}
          joinable={Boolean(curJoinableEntry)}
          joinableRolePrompt={curJoinableEntry?.rolePrompt}
          onToggleJoinable={
            canToggleJoinable
              ? () => {
                  void toggleJoinableWithRolePrompt({
                    conversationId: curConvoId!,
                    currentJoinable: Boolean(curJoinableEntry),
                    currentRolePrompt: curJoinableEntry?.rolePrompt,
                  }).catch(() => undefined);
                }
              : undefined
          }
          onEditJoinableRole={
            canToggleJoinable && curJoinableEntry
              ? () => {
                  void editJoinableRolePrompt({
                    conversationId: curConvoId!,
                    currentRolePrompt: curJoinableEntry.rolePrompt,
                  }).catch(() => undefined);
                }
              : undefined
          }
          compact={compact}
          modelControl={modelControl}
          endpointTab={endpointTab}
          cv={cv}
          disabled={disabled}
          contextMessages={effectiveContextMessages}
          contextModel={effectiveContextModel}
          canStop={canStop}
          stopFn={stopFn}
          // 运行中（「排队」/「插入」）的发送键语义与图标一致：Agent 标签走 queue（Ctrl+Enter 同义），
          // Nomi 主对话的支持插入时插入，否则也排队；从不按「插入」默认
          onSend={onComposerSend}
          sendDisabled={
            isDisabled || (!linkedDraft.serialized.trim() && !images.length && !files.length)
          }
          queueActive={!!queue && busy}
          canSteer={queue?.steerable === true}
          onInsert={onComposerInsert}
          onQueue={onComposerQueue}
          // 只有运行中且带着待发列表（能真的排队）时，发送键才按「排队」走；CLI 标签没有列表时直接派发
          queueUpCanQueue={!!queue && !busyOverride}
          busy={busy}
        />
      </div>
      <VoiceSettingsModal cv={cv} />
    </div>
  );
};

/** Memoized: App rerenders (tabs, panels) do not rerender the composer unless its props change. */
export const MessageInput = memo(MessageInputImpl);
