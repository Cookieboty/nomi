import { createLogger, t } from '@nomi-ai/ui';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import { api, hasTransport } from '../../services/api';
import { onHostTransportReconnect } from '../../services/hostReconnect';
import type { RunnerSpecValue } from '../RunnerModelPicker';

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
    modelRef?: string,
    runner?: RunnerSpecValue,
  ) => Promise<{ bot: BotSpec; validation: ValidationResult } | null>;
  triggerManual: (
    botId: string,
    payload?: Record<string, unknown>,
    workflowId?: string,
  ) => Promise<BotRun | null>;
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

type RefreshDomain =
  'bots' | 'templates' | 'inbox' | 'dlq' | 'boards' | 'connectors' | 'botScope' | 'boardScope';

const EVENT_BATCH_DELAY_MS = 150;

function mergeBotList(prev: BotSpec[], saved: BotSpec): BotSpec[] {
  if (!saved.id) return prev;
  const idx = prev.findIndex((b) => b.id === saved.id);
  if (idx >= 0) {
    const next = [...prev];
    next[idx] = saved;
    return next;
  }
  return [...prev, saved];
}

function mergeBoardList(prev: Blackboard[], saved: Blackboard): Blackboard[] {
  if (!saved.id) return prev;
  const idx = prev.findIndex((b) => b.id === saved.id);
  if (idx >= 0) {
    const next = [...prev];
    next[idx] = saved;
    return next;
  }
  return [...prev, saved];
}

function mergeConnectorList(prev: ConnectorConfig[], saved: ConnectorConfig): ConnectorConfig[] {
  if (!saved.id) return prev;
  const idx = prev.findIndex((c) => c.id === saved.id);
  if (idx >= 0) {
    const next = [...prev];
    next[idx] = saved;
    return next;
  }
  return [...prev, saved];
}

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
  const domainSeqRef = useRef({
    bots: 0,
    templates: 0,
    inbox: 0,
    dlq: 0,
    boards: 0,
    connectors: 0,
  });
  const pendingDomainsRef = useRef<Set<RefreshDomain>>(new Set());
  const batchTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const activeBotIdRef = useRef(activeBotId);
  const activeBoardIdRef = useRef(activeBoardId);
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
  const effectiveBoardIdRef = useRef(effectiveBoardId);

  useEffect(() => {
    activeBotIdRef.current = activeBotId;
    activeBoardIdRef.current = activeBoardId;
    effectiveBotIdRef.current = effectiveBotId;
    effectiveBoardIdRef.current = effectiveBoardId;
  }, [activeBotId, activeBoardId, effectiveBotId, effectiveBoardId]);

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

  const refreshDomains = useCallback(
    async (domains: ReadonlySet<RefreshDomain>) => {
      if (!hasTransport() || domains.size === 0) return;

      const tasks: Promise<void>[] = [];
      let nextResolvedBot = effectiveBotIdRef.current;
      let nextResolvedBoard = effectiveBoardIdRef.current;

      if (domains.has('bots')) {
        const seq = ++domainSeqRef.current.bots;
        tasks.push(
          api.bots
            .list()
            .then((bList) => {
              if (seq !== domainSeqRef.current.bots) return;
              setBots(bList);
              const cur = activeBotIdRef.current;
              nextResolvedBot = (cur && bList.some((b) => b.id === cur) ? cur : bList[0]?.id) ?? '';
            })
            .catch((err: unknown) => {
              if (seq === domainSeqRef.current.bots) captureErr('refreshBots', err);
            }),
        );
      }

      if (domains.has('templates')) {
        const seq = ++domainSeqRef.current.templates;
        tasks.push(
          api.bots
            .listTemplates()
            .then((tList) => {
              if (seq === domainSeqRef.current.templates) setTemplates(tList);
            })
            .catch((err: unknown) => {
              if (seq === domainSeqRef.current.templates) captureErr('refreshTemplates', err);
            }),
        );
      }

      if (domains.has('inbox')) {
        const seq = ++domainSeqRef.current.inbox;
        tasks.push(
          api.bots
            .listInbox({ status: 'pending' })
            .then((iList) => {
              if (seq === domainSeqRef.current.inbox) setInbox(iList);
            })
            .catch((err: unknown) => {
              if (seq === domainSeqRef.current.inbox) captureErr('refreshInbox', err);
            }),
        );
      }

      if (domains.has('dlq')) {
        const seq = ++domainSeqRef.current.dlq;
        tasks.push(
          api.bots
            .listDlq({ status: 'open' })
            .then((dList) => {
              if (seq === domainSeqRef.current.dlq) setDlq(dList);
            })
            .catch((err: unknown) => {
              if (seq === domainSeqRef.current.dlq) captureErr('refreshDlq', err);
            }),
        );
      }

      if (domains.has('boards')) {
        const seq = ++domainSeqRef.current.boards;
        tasks.push(
          api.blackboards
            .list()
            .then((bbList) => {
              if (seq !== domainSeqRef.current.boards) return;
              setBoards(bbList);
              const cur = activeBoardIdRef.current;
              nextResolvedBoard =
                (cur && bbList.some((b) => b.id === cur) ? cur : bbList[0]?.id) ?? '';
            })
            .catch((err: unknown) => {
              if (seq === domainSeqRef.current.boards) captureErr('refreshBoards', err);
            }),
        );
      }

      if (domains.has('connectors')) {
        const seq = ++domainSeqRef.current.connectors;
        tasks.push(
          Promise.all([api.connectors.list(), api.connectors.webhookStatus()])
            .then(([cList, whStat]) => {
              if (seq !== domainSeqRef.current.connectors) return;
              setConnectors(cList);
              setWebhookStatus(whStat);
            })
            .catch((err: unknown) => {
              if (seq === domainSeqRef.current.connectors) captureErr('refreshConnectors', err);
            }),
        );
      }

      await Promise.all(tasks);
      setError(null);

      const scopeTasks: Promise<void>[] = [];
      if (
        domains.has('botScope') ||
        (domains.has('bots') && nextResolvedBot !== lastLoadedBotRef.current)
      ) {
        lastLoadedBotRef.current = nextResolvedBot;
        scopeTasks.push(loadBotScope(nextResolvedBot));
      }
      if (
        domains.has('boardScope') ||
        (domains.has('boards') && nextResolvedBoard !== lastLoadedBoardRef.current)
      ) {
        lastLoadedBoardRef.current = nextResolvedBoard;
        scopeTasks.push(loadBoardScope(nextResolvedBoard));
      }
      if (scopeTasks.length > 0) {
        await Promise.all(scopeTasks);
      }
    },
    [captureErr, loadBoardScope, loadBotScope],
  );

  const flushBatch = useCallback(() => {
    if (batchTimerRef.current) {
      clearTimeout(batchTimerRef.current);
      batchTimerRef.current = null;
    }
    const batch = new Set(pendingDomainsRef.current);
    pendingDomainsRef.current.clear();
    if (batch.size > 0) {
      void refreshDomains(batch);
    }
  }, [refreshDomains]);

  const scheduleRefresh = useCallback(
    (...domains: RefreshDomain[]) => {
      if (!hasTransport()) return;
      for (const d of domains) pendingDomainsRef.current.add(d);
      if (batchTimerRef.current) return;
      batchTimerRef.current = setTimeout(() => {
        flushBatch();
      }, EVENT_BATCH_DELAY_MS);
    },
    [flushBatch],
  );

  const reloadAll = useCallback(async () => {
    if (!hasTransport()) return;
    if (batchTimerRef.current) {
      clearTimeout(batchTimerRef.current);
      batchTimerRef.current = null;
    }
    pendingDomainsRef.current.clear();
    await refreshDomains(
      new Set<RefreshDomain>([
        'bots',
        'templates',
        'inbox',
        'dlq',
        'boards',
        'connectors',
        'botScope',
        'boardScope',
      ]),
    );
  }, [refreshDomains]);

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
    const pendingDomains = pendingDomainsRef.current;
    const timer = setTimeout(() => {
      void reloadAll();
    }, 0);
    const unsubs = [
      api.on('bots.changed', () => scheduleRefresh('bots')),
      api.on('bots.runUpdated', (payload) => {
        const currentBotId = effectiveBotIdRef.current;
        if (!currentBotId) return;
        const evBotId =
          payload && typeof payload === 'object' && 'botId' in payload ? payload.botId : undefined;
        if (typeof evBotId === 'string' && evBotId && evBotId !== currentBotId) {
          return;
        }
        scheduleRefresh('botScope');
      }),
      api.on('bots.inboxChanged', () => scheduleRefresh('inbox')),
      api.on('bots.dlqChanged', () => scheduleRefresh('dlq')),
      api.on('bots.loopPrevented', (payload) => {
        const summary = typeof payload === 'string' ? payload : JSON.stringify(payload ?? {});
        log.warn('bots.loopPrevented', summary);
        setLoopAlert(String(t('ui.bots.loop-prevented-warning', summary)));
      }),
      api.on('blackboards.changed', () => scheduleRefresh('boards', 'boardScope')),
      api.on('connectors.changed', () => scheduleRefresh('connectors')),
      onHostTransportReconnect(() => {
        void reloadAll();
      }),
    ];
    return () => {
      clearTimeout(timer);
      if (batchTimerRef.current) {
        clearTimeout(batchTimerRef.current);
        batchTimerRef.current = null;
      }
      pendingDomains.clear();
      for (const u of unsubs) u();
    };
  }, [enabled, reloadAll, scheduleRefresh]);

  const runMutation = useCallback(
    async <T>(op: string, fn: () => Promise<T>): Promise<T> => {
      try {
        const res = await fn();
        setError(null);
        return res;
      } catch (err) {
        captureErr(op, err);
        throw err;
      }
    },
    [captureErr],
  );

  const createBot = useCallback<BotsDataController['createBot']>(
    (bot) =>
      runMutation('createBot', async () => {
        if (!hasTransport()) return null;
        const saved = await api.bots.create(bot);
        if (saved) {
          setBots((prev) => mergeBotList(prev, saved));
        }
        return saved;
      }),
    [runMutation],
  );

  const updateBot = useCallback<BotsDataController['updateBot']>(
    (bot) =>
      runMutation('updateBot', async () => {
        if (!hasTransport()) return null;
        const saved = await api.bots.update(bot);
        if (saved) {
          setBots((prev) => mergeBotList(prev, saved));
        }
        return saved;
      }),
    [runMutation],
  );

  const deleteBot = useCallback<BotsDataController['deleteBot']>(
    (id) =>
      runMutation('deleteBot', async () => {
        if (!hasTransport()) return;
        await api.bots.delete({ id });
        setBots((prev) => prev.filter((b) => b.id !== id));
        setDlq((prev) => prev.filter((d) => d.botId !== id));
        setInbox((prev) => prev.filter((i) => i.botId !== id));
      }),
    [runMutation],
  );

  const setBotEnabled = useCallback<BotsDataController['setBotEnabled']>(
    (id, val) =>
      runMutation('setBotEnabled', async () => {
        if (!hasTransport()) return;
        await api.bots.setEnabled({ id, enabled: val });
        setBots((prev) => prev.map((b) => (b.id === id ? { ...b, enabled: val } : b)));
      }),
    [runMutation],
  );

  const validateDag = useCallback<BotsDataController['validateDag']>(
    async (dag, budget, capabilities) => {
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
    [captureErr],
  );

  const generateFromPrompt = useCallback<BotsDataController['generateFromPrompt']>(
    (prompt, modelRef, runner) =>
      runMutation('generateFromPrompt', async () => {
        if (!hasTransport()) return null;
        return await api.bots.generateFromPrompt({
          prompt,
          modelRef,
          runner: runner && {
            cli: runner.cli,
            source: runner.source,
            accountId: runner.accountId ?? undefined,
            model: runner.model ?? undefined,
            reasoningEffort: runner.reasoningEffort ?? undefined,
          },
        });
      }),
    [runMutation],
  );

  const triggerManual = useCallback<BotsDataController['triggerManual']>(
    (botId, payload, workflowId) =>
      runMutation('triggerManual', async () => {
        if (!hasTransport()) return null;
        const run = await api.bots.triggerManual({ botId, payload, workflowId });
        scheduleRefresh('botScope');
        return run;
      }),
    [runMutation, scheduleRefresh],
  );

  const getRunDetail = useCallback<BotsDataController['getRunDetail']>(
    (runId) =>
      runMutation('getRunDetail', async () => {
        if (!hasTransport()) return null;
        return await api.bots.getRunDetail({ id: runId });
      }),
    [runMutation],
  );

  const cancelRun = useCallback<BotsDataController['cancelRun']>(
    (runId) =>
      runMutation('cancelRun', async () => {
        if (!hasTransport()) return;
        await api.bots.cancelRun({ id: runId });
        if (effectiveBotIdRef.current) scheduleRefresh('botScope');
      }),
    [runMutation, scheduleRefresh],
  );

  const replayFromStep = useCallback<BotsDataController['replayFromStep']>(
    (runId, nodeId) =>
      runMutation('replayFromStep', async () => {
        if (!hasTransport()) return null;
        const run = await api.bots.replayFromStep({ runId, nodeId });
        if (effectiveBotIdRef.current) scheduleRefresh('botScope');
        return run;
      }),
    [runMutation, scheduleRefresh],
  );

  const instantiateTemplate = useCallback<BotsDataController['instantiateTemplate']>(
    (templateId, nameOverride) =>
      runMutation('instantiateTemplate', async () => {
        if (!hasTransport()) return [];
        const res = await api.bots.instantiateTemplate({ templateId, nameOverride });
        if (res.length > 0) {
          setBots((prev) => res.reduce((acc, item) => mergeBotList(acc, item), prev));
        }
        return res;
      }),
    [runMutation],
  );

  const upsertLedger = useCallback<BotsDataController['upsertLedger']>(
    (rec) =>
      runMutation('upsertLedger', async () => {
        if (!hasTransport()) return;
        await api.bots.upsertLedger(rec);
        await loadBotScope(rec.botId);
      }),
    [loadBotScope, runMutation],
  );

  const deleteLedger = useCallback<BotsDataController['deleteLedger']>(
    (botId, entityKey) =>
      runMutation('deleteLedger', async () => {
        if (!hasTransport()) return;
        await api.bots.deleteLedger({ botId, entityKey });
        await loadBotScope(botId);
      }),
    [loadBotScope, runMutation],
  );

  const resolveInbox = useCallback<BotsDataController['resolveInbox']>(
    (id, resolution) =>
      runMutation('resolveInbox', async () => {
        if (!hasTransport()) return;
        await api.bots.resolveInbox({ id, resolution });
        setInbox((prev) => prev.filter((item) => item.id !== id));
        scheduleRefresh('inbox', 'botScope');
      }),
    [runMutation, scheduleRefresh],
  );

  const replayDlq = useCallback<BotsDataController['replayDlq']>(
    (id, payloadOverride) =>
      runMutation('replayDlq', async () => {
        if (!hasTransport()) return;
        await api.bots.replayDlq({ id, payloadOverride });
        setDlq((prev) => prev.filter((item) => item.id !== id));
      }),
    [runMutation],
  );

  const dismissDlq = useCallback<BotsDataController['dismissDlq']>(
    (id) =>
      runMutation('dismissDlq', async () => {
        if (!hasTransport()) return;
        await api.bots.dismissDlq({ id });
        setDlq((prev) => prev.filter((item) => item.id !== id));
      }),
    [runMutation],
  );

  const createBoard = useCallback<BotsDataController['createBoard']>(
    (board) =>
      runMutation('createBoard', async () => {
        if (!hasTransport()) return null;
        const b = await api.blackboards.create(board);
        if (b) setBoards((prev) => mergeBoardList(prev, b));
        return b;
      }),
    [runMutation],
  );

  const updateBoard = useCallback<NonNullable<BotsDataController['updateBoard']>>(
    (board) =>
      runMutation('updateBoard', async () => {
        if (!hasTransport()) return null;
        const b = await api.blackboards.update(board);
        if (b) setBoards((prev) => mergeBoardList(prev, b));
        return b;
      }),
    [runMutation],
  );

  const deleteBoard = useCallback<BotsDataController['deleteBoard']>(
    (id) =>
      runMutation('deleteBoard', async () => {
        if (!hasTransport()) return;
        await api.blackboards.delete({ id });
        setBoards((prev) => prev.filter((b) => b.id !== id));
      }),
    [runMutation],
  );

  const putBoardEntry = useCallback<BotsDataController['putBoardEntry']>(
    (input) =>
      runMutation('putBoardEntry', async () => {
        if (!hasTransport()) return;
        await api.blackboards.putEntry(input);
        await loadBoardScope(input.boardId);
      }),
    [loadBoardScope, runMutation],
  );

  const deleteBoardEntry = useCallback<NonNullable<BotsDataController['deleteBoardEntry']>>(
    (boardId, key) =>
      runMutation('deleteBoardEntry', async () => {
        if (!hasTransport()) return;
        await api.blackboards.deleteEntry({ boardId, key });
        await loadBoardScope(boardId);
      }),
    [loadBoardScope, runMutation],
  );

  const releaseBoardLease = useCallback<BotsDataController['releaseBoardLease']>(
    (boardId, key) =>
      runMutation('releaseBoardLease', async () => {
        if (!hasTransport()) return;
        await api.blackboards.releaseLease({ boardId, key });
        await loadBoardScope(boardId);
      }),
    [loadBoardScope, runMutation],
  );

  const createConnector = useCallback<BotsDataController['createConnector']>(
    (input) =>
      runMutation('createConnector', async () => {
        if (!hasTransport()) return null;
        const c = await api.connectors.create(input);
        if (c) setConnectors((prev) => mergeConnectorList(prev, c));
        return c;
      }),
    [runMutation],
  );

  const updateConnector = useCallback<NonNullable<BotsDataController['updateConnector']>>(
    (input) =>
      runMutation('updateConnector', async () => {
        if (!hasTransport()) return null;
        const c = await api.connectors.update(input);
        if (c) setConnectors((prev) => mergeConnectorList(prev, c));
        return c;
      }),
    [runMutation],
  );

  const deleteConnector = useCallback<BotsDataController['deleteConnector']>(
    (id) =>
      runMutation('deleteConnector', async () => {
        if (!hasTransport()) return;
        await api.connectors.delete({ id });
        setConnectors((prev) => prev.filter((c) => c.id !== id));
      }),
    [runMutation],
  );

  const testConnector = useCallback<BotsDataController['testConnector']>(
    (id) =>
      runMutation('testConnector', async () => {
        if (!hasTransport()) return { ok: false, message: 'offline' };
        return await api.connectors.test({ id });
      }),
    [runMutation],
  );

  const setTunnelBaseUrl = useCallback<BotsDataController['setTunnelBaseUrl']>(
    (url) =>
      runMutation('setTunnelBaseUrl', async () => {
        if (!hasTransport()) return;
        const st = await api.connectors.setTunnelBaseUrl({ url });
        setWebhookStatus(st);
      }),
    [runMutation],
  );

  const rotateWebhookSecret = useCallback<BotsDataController['rotateWebhookSecret']>(
    (id) =>
      runMutation('rotateWebhookSecret', async () => {
        if (!hasTransport()) return null;
        const res = await api.connectors.rotateWebhookSecret({ id });
        scheduleRefresh('connectors');
        return res;
      }),
    [runMutation, scheduleRefresh],
  );

  return useMemo(
    () => ({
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
      createBot,
      updateBot,
      deleteBot,
      setBotEnabled,
      validateDag,
      generateFromPrompt,
      triggerManual,
      getRunDetail,
      cancelRun,
      replayFromStep,
      instantiateTemplate,
      upsertLedger,
      deleteLedger,
      resolveInbox,
      replayDlq,
      dismissDlq,
      createBoard,
      updateBoard,
      deleteBoard,
      putBoardEntry,
      deleteBoardEntry,
      releaseBoardLease,
      createConnector,
      updateConnector,
      deleteConnector,
      testConnector,
      setTunnelBaseUrl,
      rotateWebhookSecret,
    }),
    [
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
      createBot,
      updateBot,
      deleteBot,
      setBotEnabled,
      validateDag,
      generateFromPrompt,
      triggerManual,
      getRunDetail,
      cancelRun,
      replayFromStep,
      instantiateTemplate,
      upsertLedger,
      deleteLedger,
      resolveInbox,
      replayDlq,
      dismissDlq,
      createBoard,
      updateBoard,
      deleteBoard,
      putBoardEntry,
      deleteBoardEntry,
      releaseBoardLease,
      createConnector,
      updateConnector,
      deleteConnector,
      testConnector,
      setTunnelBaseUrl,
      rotateWebhookSecret,
    ],
  );
}
