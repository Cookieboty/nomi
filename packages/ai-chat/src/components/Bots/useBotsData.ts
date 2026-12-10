import { createLogger, t } from '@nomi-ai/ui';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import { api, hasTransport } from '../../services/api';

import type {
  Blackboard,
  BlackboardEntry,
  BlackboardLease,
  BlackboardRevision,
  BotDLQEntry,
  BotHITLInboxItem,
  BotLedgerRecord,
  BotRun,
  BotRunDetail,
  BotSpec,
  BotTemplate,
  BudgetPolicy,
  CapabilityGrant,
  ConnectorConfig,
  PlaybookDAG,
  ValidationResult,
  WebhookRouteStatus,
} from './DagEditor/types';

const log = createLogger('bots');

function errMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

export interface BotsDataController {
  bots: BotSpec[];
  templates: BotTemplate[];
  inbox: BotHITLInboxItem[];
  dlq: BotDLQEntry[];
  runs: BotRun[];
  ledger: LedgerState;
  boards: Blackboard[];
  boardEntries: BlackboardEntry[];
  boardLeases: BlackboardLease[];
  boardRevisions: BlackboardRevision[];
  connectors: ConnectorConfig[];
  webhookStatus: WebhookRouteStatus | null;
  error?: string | null;
  clearError?: () => void;
  loopAlert?: string | null;
  clearLoopAlert?: () => void;
  reloadAll: () => Promise<void>;
  loadBotScope: (botId: string) => Promise<void>;
  loadBoardScope: (boardId: string) => Promise<void>;
  createBot: (bot: BotSpec) => Promise<BotSpec | null>;
  updateBot: (bot: BotSpec) => Promise<BotSpec | null>;
  deleteBot: (id: string) => Promise<void>;
  setBotEnabled: (id: string, enabled: boolean) => Promise<void>;
  validateDag: (
    dag: PlaybookDAG,
    budget?: BudgetPolicy,
    capabilities?: CapabilityGrant,
  ) => Promise<ValidationResult>;
  generateFromPrompt: (
    prompt: string,
  ) => Promise<{ bot: BotSpec; validation: ValidationResult } | null>;
  triggerManual: (botId: string, payload?: Record<string, unknown>) => Promise<BotRun | null>;
  getRunDetail: (runId: string) => Promise<BotRunDetail | null>;
  cancelRun: (runId: string) => Promise<void>;
  replayFromStep: (runId: string, nodeId: string) => Promise<BotRun | null>;
  instantiateTemplate: (templateId: string, nameOverride?: string) => Promise<BotSpec[]>;
  upsertLedger: (rec: BotLedgerRecord) => Promise<void>;
  deleteLedger: (botId: string, entityKey: string) => Promise<void>;
  resolveInbox: (
    id: string,
    resolution: { action: string; feedback?: string; payload?: Record<string, unknown> },
  ) => Promise<void>;
  replayDlq: (id: string, payloadOverride?: Record<string, unknown>) => Promise<void>;
  dismissDlq: (id: string) => Promise<void>;
  createBoard: (b: Blackboard) => Promise<Blackboard | null>;
  updateBoard?: (b: Blackboard) => Promise<Blackboard | null>;
  deleteBoard: (id: string) => Promise<void>;
  putBoardEntry: (input: {
    boardId: string;
    key: string;
    kind?: string;
    value?: unknown;
    reason?: string;
  }) => Promise<void>;
  deleteBoardEntry?: (boardId: string, key: string) => Promise<void>;
  releaseBoardLease: (boardId: string, key: string) => Promise<void>;
  createConnector: (input: {
    provider: string;
    name: string;
    enabled: boolean;
    settings: Record<string, unknown>;
    secret?: string;
  }) => Promise<ConnectorConfig | null>;
  updateConnector?: (input: {
    id: string;
    name?: string;
    enabled?: boolean;
    settings?: Record<string, unknown>;
    secret?: string;
    webhookSecret?: string;
    clearSecret?: boolean;
  }) => Promise<ConnectorConfig | null>;
  deleteConnector: (id: string) => Promise<void>;
  testConnector: (id: string) => Promise<{ ok: boolean; message: string }>;
  setTunnelBaseUrl: (url: string) => Promise<void>;
  rotateWebhookSecret: (id: string) => Promise<{ secret: string } | null>;
}

type LedgerState = BotLedgerRecord[];

export function useBotsData(
  enabled = true,
  activeBotId = '',
  activeBoardId = '',
): BotsDataController {
  const [bots, setBots] = useState<BotSpec[]>([]);
  const [templates, setTemplates] = useState<BotTemplate[]>([]);
  const [inbox, setInbox] = useState<BotHITLInboxItem[]>([]);
  const [dlq, setDlq] = useState<BotDLQEntry[]>([]);
  const [runs, setRuns] = useState<BotRun[]>([]);
  const [ledger, setLedger] = useState<BotLedgerRecord[]>([]);
  const [boards, setBoards] = useState<Blackboard[]>([]);
  const [boardEntries, setBoardEntries] = useState<BlackboardEntry[]>([]);
  const [boardLeases, setBoardLeases] = useState<BlackboardLease[]>([]);
  const [boardRevisions, setBoardRevisions] = useState<BlackboardRevision[]>([]);
  const [connectors, setConnectors] = useState<ConnectorConfig[]>([]);
  const [webhookStatus, setWebhookStatus] = useState<WebhookRouteStatus | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loopAlert, setLoopAlert] = useState<string | null>(null);

  const botScopeSeqRef = useRef(0);
  const boardScopeSeqRef = useRef(0);
  const reloadSeqRef = useRef(0);
  const activeBotIdRef = useRef(activeBotId);
  activeBotIdRef.current = activeBotId;
  const activeBoardIdRef = useRef(activeBoardId);
  activeBoardIdRef.current = activeBoardId;
  const lastLoadedBotRef = useRef<string>('');
  const lastLoadedBoardRef = useRef<string>('');

  const effectiveBotId = useMemo(() => {
    if (activeBotId && bots.some((b) => b.id === activeBotId)) {
      return activeBotId;
    }
    return bots[0]?.id ?? '';
  }, [activeBotId, bots]);

  const effectiveBoardId = useMemo(() => {
    if (activeBoardId && boards.some((b) => b.id === activeBoardId)) {
      return activeBoardId;
    }
    return boards[0]?.id ?? '';
  }, [activeBoardId, boards]);

  const effectiveBotIdRef = useRef(effectiveBotId);
  effectiveBotIdRef.current = effectiveBotId;
  const effectiveBoardIdRef = useRef(effectiveBoardId);
  effectiveBoardIdRef.current = effectiveBoardId;

  const clearError = useCallback(() => setError(null), []);
  const clearLoopAlert = useCallback(() => setLoopAlert(null), []);

  const captureErr = useCallback((op: string, err: unknown) => {
    const msg = errMessage(err);
    log.warn(`${op} failed`, msg);
    setError(msg);
  }, []);

  const loadBotScope = useCallback(
    async (botId: string) => {
      const seq = ++botScopeSeqRef.current;
      if (!hasTransport() || !botId) {
        setRuns([]);
        setLedger([]);
        return;
      }
      try {
        const [rList, lList] = await Promise.all([
          api.bots.listRuns({ botId, limit: 30 }),
          api.bots.listLedger({ botId, limit: 200 }),
        ]);
        if (seq !== botScopeSeqRef.current) return;
        setRuns(rList);
        setLedger(lList);
      } catch (err) {
        if (seq === botScopeSeqRef.current) {
          captureErr('loadBotScope', err);
        }
      }
    },
    [captureErr],
  );

  const loadBoardScope = useCallback(
    async (boardId: string) => {
      lastLoadedBoardRef.current = boardId;
      const seq = ++boardScopeSeqRef.current;
      if (!hasTransport() || !boardId) {
        setBoardEntries([]);
        setBoardLeases([]);
        setBoardRevisions([]);
        return;
      }
      try {
        const [entries, leases, revs] = await Promise.all([
          api.blackboards.listEntries({ boardId, limit: 200 }),
          api.blackboards.listLeases({ boardId }),
          api.blackboards.listRevisions({ boardId, limit: 50 }),
        ]);
        if (seq !== boardScopeSeqRef.current) return;
        setBoardEntries(entries);
        setBoardLeases(leases);
        setBoardRevisions(revs);
      } catch (err) {
        if (seq === boardScopeSeqRef.current) {
          captureErr('loadBoardScope', err);
        }
      }
    },
    [captureErr],
  );

  const reloadAll = useCallback(async () => {
    if (!hasTransport()) return;
    const seq = ++reloadSeqRef.current;
    try {
      const [bList, tList, iList, dList, bbList, cList, whStat] = await Promise.all([
        api.bots.list(),
        api.bots.listTemplates(),
        api.bots.listInbox({ status: 'pending' }),
        api.bots.listDlq({ status: 'open' }),
        api.blackboards.list(),
        api.connectors.list(),
        api.connectors.webhookStatus(),
      ]);
      if (seq !== reloadSeqRef.current) return;
      setBots(bList);
      setTemplates(tList);
      setInbox(iList);
      setDlq(dList);
      setBoards(bbList);
      setConnectors(cList);
      setWebhookStatus(whStat);
      setError(null);

      const curActiveBot = activeBotIdRef.current;
      const curActiveBoard = activeBoardIdRef.current;
      const resolvedBot =
        (curActiveBot && bList.some((b) => b.id === curActiveBot) ? curActiveBot : bList[0]?.id) ??
        '';
      const resolvedBoard =
        (curActiveBoard && bbList.some((b) => b.id === curActiveBoard)
          ? curActiveBoard
          : bbList[0]?.id) ?? '';
      lastLoadedBotRef.current = resolvedBot;
      lastLoadedBoardRef.current = resolvedBoard;
      await Promise.all([loadBotScope(resolvedBot), loadBoardScope(resolvedBoard)]);
    } catch (err) {
      if (seq === reloadSeqRef.current) {
        captureErr('reloadAll', err);
      }
    }
  }, [captureErr, loadBoardScope, loadBotScope]);

  // Reload scoped data only when switching to a different Bot ID.
  useEffect(() => {
    if (!enabled || !hasTransport() || !effectiveBotId) return;
    if (effectiveBotId === lastLoadedBotRef.current) return;
    lastLoadedBotRef.current = effectiveBotId;
    void loadBotScope(effectiveBotId);
  }, [enabled, effectiveBotId, loadBotScope]);

  // Reload scoped data only when switching to a different Blackboard ID.
  useEffect(() => {
    if (!enabled || !hasTransport() || !effectiveBoardId) return;
    if (effectiveBoardId === lastLoadedBoardRef.current) return;
    lastLoadedBoardRef.current = effectiveBoardId;
    void loadBoardScope(effectiveBoardId);
  }, [enabled, effectiveBoardId, loadBoardScope]);

  useEffect(() => {
    if (!enabled || !hasTransport()) return;
    const timer = setTimeout(() => {
      void reloadAll();
    }, 0);
    const unsubs = [
      api.on('bots.changed', () => void reloadAll()),
      api.on('bots.runUpdated', () => {
        if (effectiveBotIdRef.current) void loadBotScope(effectiveBotIdRef.current);
      }),
      api.on('bots.inboxChanged', () => void reloadAll()),
      api.on('bots.dlqChanged', () => void reloadAll()),
      api.on('bots.loopPrevented', (payload) => {
        const summary = typeof payload === 'string' ? payload : JSON.stringify(payload ?? {});
        log.warn('bots.loopPrevented', summary);
        setLoopAlert(String(t('ui.bots.loop-prevented-warning', summary)));
      }),
      api.on('blackboards.changed', () => void reloadAll()),
      api.on('connectors.changed', () => void reloadAll()),
    ];
    return () => {
      clearTimeout(timer);
      for (const u of unsubs) u();
    };
  }, [enabled, reloadAll, loadBotScope]);

  const runMutation = async <T>(op: string, fn: () => Promise<T>): Promise<T> => {
    try {
      const res = await fn();
      setError(null);
      return res;
    } catch (err) {
      captureErr(op, err);
      throw err;
    }
  };

  return {
    bots,
    templates,
    inbox,
    dlq,
    runs,
    ledger,
    boards,
    boardEntries,
    boardLeases,
    boardRevisions,
    connectors,
    webhookStatus,
    error,
    clearError,
    loopAlert,
    clearLoopAlert,
    reloadAll,
    loadBotScope,
    loadBoardScope,
    createBot: (bot) =>
      runMutation('createBot', async () => {
        if (!hasTransport()) return null;
        const saved = await api.bots.create(bot);
        await reloadAll();
        return saved;
      }),
    updateBot: (bot) =>
      runMutation('updateBot', async () => {
        if (!hasTransport()) return null;
        const saved = await api.bots.update(bot);
        await reloadAll();
        return saved;
      }),
    deleteBot: (id) =>
      runMutation('deleteBot', async () => {
        if (!hasTransport()) return;
        await api.bots.delete({ id });
        await reloadAll();
      }),
    setBotEnabled: (id, val) =>
      runMutation('setBotEnabled', async () => {
        if (!hasTransport()) return;
        await api.bots.setEnabled({ id, enabled: val });
        await reloadAll();
      }),
    validateDag: async (dag, budget, capabilities) => {
      if (!hasTransport()) return { valid: true, issues: [] };
      try {
        return await api.bots.validateDag({ playbook: dag, budget, capabilities });
      } catch (err) {
        captureErr('validateDag', err);
        return {
          valid: false,
          issues: [{ severity: 'error', code: 'validate_failed', message: errMessage(err) }],
        };
      }
    },
    generateFromPrompt: (prompt) =>
      runMutation('generateFromPrompt', async () => {
        if (!hasTransport()) return null;
        return await api.bots.generateFromPrompt({ prompt });
      }),
    triggerManual: (botId, payload) =>
      runMutation('triggerManual', async () => {
        if (!hasTransport()) return null;
        const run = await api.bots.triggerManual({ botId, payload });
        await loadBotScope(botId);
        return run;
      }),
    getRunDetail: (runId) =>
      runMutation('getRunDetail', async () => {
        if (!hasTransport()) return null;
        return await api.bots.getRunDetail({ id: runId });
      }),
    cancelRun: (runId) =>
      runMutation('cancelRun', async () => {
        if (!hasTransport()) return;
        await api.bots.cancelRun({ id: runId });
        if (effectiveBotIdRef.current) await loadBotScope(effectiveBotIdRef.current);
      }),
    replayFromStep: (runId, nodeId) =>
      runMutation('replayFromStep', async () => {
        if (!hasTransport()) return null;
        const run = await api.bots.replayFromStep({ runId, nodeId });
        if (effectiveBotIdRef.current) await loadBotScope(effectiveBotIdRef.current);
        return run;
      }),
    instantiateTemplate: (templateId, nameOverride) =>
      runMutation('instantiateTemplate', async () => {
        if (!hasTransport()) return [];
        const res = await api.bots.instantiateTemplate({ templateId, nameOverride });
        await reloadAll();
        return res;
      }),
    upsertLedger: (rec) =>
      runMutation('upsertLedger', async () => {
        if (!hasTransport()) return;
        await api.bots.upsertLedger(rec);
        await loadBotScope(rec.botId);
      }),
    deleteLedger: (botId, entityKey) =>
      runMutation('deleteLedger', async () => {
        if (!hasTransport()) return;
        await api.bots.deleteLedger({ botId, entityKey });
        await loadBotScope(botId);
      }),
    resolveInbox: (id, resolution) =>
      runMutation('resolveInbox', async () => {
        if (!hasTransport()) return;
        await api.bots.resolveInbox({ id, resolution });
        await reloadAll();
      }),
    replayDlq: (id, payloadOverride) =>
      runMutation('replayDlq', async () => {
        if (!hasTransport()) return;
        await api.bots.replayDlq({ id, payloadOverride });
        await reloadAll();
      }),
    dismissDlq: (id) =>
      runMutation('dismissDlq', async () => {
        if (!hasTransport()) return;
        await api.bots.dismissDlq({ id });
        await reloadAll();
      }),
    createBoard: (board) =>
      runMutation('createBoard', async () => {
        if (!hasTransport()) return null;
        const b = await api.blackboards.create(board);
        await reloadAll();
        return b;
      }),
    updateBoard: (board) =>
      runMutation('updateBoard', async () => {
        if (!hasTransport()) return null;
        const b = await api.blackboards.update(board);
        await reloadAll();
        return b;
      }),
    deleteBoard: (id) =>
      runMutation('deleteBoard', async () => {
        if (!hasTransport()) return;
        await api.blackboards.delete({ id });
        await reloadAll();
      }),
    putBoardEntry: (input) =>
      runMutation('putBoardEntry', async () => {
        if (!hasTransport()) return;
        await api.blackboards.putEntry(input);
        await loadBoardScope(input.boardId);
      }),
    deleteBoardEntry: (boardId, key) =>
      runMutation('deleteBoardEntry', async () => {
        if (!hasTransport()) return;
        await api.blackboards.deleteEntry({ boardId, key });
        await loadBoardScope(boardId);
      }),
    releaseBoardLease: (boardId, key) =>
      runMutation('releaseBoardLease', async () => {
        if (!hasTransport()) return;
        await api.blackboards.releaseLease({ boardId, key });
        await loadBoardScope(boardId);
      }),
    createConnector: (input) =>
      runMutation('createConnector', async () => {
        if (!hasTransport()) return null;
        const c = await api.connectors.create(input);
        await reloadAll();
        return c;
      }),
    updateConnector: (input) =>
      runMutation('updateConnector', async () => {
        if (!hasTransport()) return null;
        const c = await api.connectors.update(input);
        await reloadAll();
        return c;
      }),
    deleteConnector: (id) =>
      runMutation('deleteConnector', async () => {
        if (!hasTransport()) return;
        await api.connectors.delete({ id });
        await reloadAll();
      }),
    testConnector: (id) =>
      runMutation('testConnector', async () => {
        if (!hasTransport()) return { ok: false, message: 'offline' };
        return await api.connectors.test({ id });
      }),
    setTunnelBaseUrl: (url) =>
      runMutation('setTunnelBaseUrl', async () => {
        if (!hasTransport()) return;
        const st = await api.connectors.setTunnelBaseUrl({ url });
        setWebhookStatus(st);
      }),
    rotateWebhookSecret: (id) =>
      runMutation('rotateWebhookSecret', async () => {
        if (!hasTransport()) return null;
        const res = await api.connectors.rotateWebhookSecret({ id });
        await reloadAll();
        return res;
      }),
  };
}
