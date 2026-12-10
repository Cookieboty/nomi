import { useCallback, useEffect, useState } from 'react';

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
  ConnectorConfig,
  PlaybookDAG,
  ValidationResult,
  WebhookRouteStatus,
} from './DagEditor/types';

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
  reloadAll: () => Promise<void>;
  loadBotScope: (botId: string) => Promise<void>;
  loadBoardScope: (boardId: string) => Promise<void>;
  createBot: (bot: BotSpec) => Promise<BotSpec | null>;
  updateBot: (bot: BotSpec) => Promise<BotSpec | null>;
  deleteBot: (id: string) => Promise<void>;
  setBotEnabled: (id: string, enabled: boolean) => Promise<void>;
  validateDag: (dag: PlaybookDAG) => Promise<ValidationResult>;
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
  deleteBoard: (id: string) => Promise<void>;
  putBoardEntry: (input: {
    boardId: string;
    key: string;
    kind?: string;
    value?: unknown;
    reason?: string;
  }) => Promise<void>;
  releaseBoardLease: (boardId: string, key: string) => Promise<void>;
  createConnector: (input: {
    provider: string;
    name: string;
    enabled: boolean;
    settings: Record<string, unknown>;
    secret?: string;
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

  const loadBotScope = useCallback(async (botId: string) => {
    if (!hasTransport() || !botId) {
      setRuns([]);
      setLedger([]);
      return;
    }
    const [rList, lList] = await Promise.all([
      api.bots.listRuns({ botId, limit: 30 }).catch(() => []),
      api.bots.listLedger({ botId, limit: 200 }).catch(() => []),
    ]);
    setRuns(rList as unknown as BotRun[]);
    setLedger(lList as unknown as BotLedgerRecord[]);
  }, []);

  const loadBoardScope = useCallback(async (boardId: string) => {
    if (!hasTransport() || !boardId) {
      setBoardEntries([]);
      setBoardLeases([]);
      setBoardRevisions([]);
      return;
    }
    const [entries, leases, revs] = await Promise.all([
      api.blackboards.listEntries({ boardId, limit: 200 }).catch(() => []),
      api.blackboards.listLeases({ boardId }).catch(() => []),
      api.blackboards.listRevisions({ boardId, limit: 50 }).catch(() => []),
    ]);
    setBoardEntries(entries as unknown as BlackboardEntry[]);
    setBoardLeases(leases as unknown as BlackboardLease[]);
    setBoardRevisions(revs as unknown as BlackboardRevision[]);
  }, []);

  const reloadAll = useCallback(async () => {
    if (!hasTransport()) return;
    const [bList, tList, iList, dList, bbList, cList, whStat] = await Promise.all([
      api.bots.list().catch(() => []),
      api.bots.listTemplates().catch(() => []),
      api.bots.listInbox({ status: 'pending' }).catch(() => []),
      api.bots.listDlq({ status: 'open' }).catch(() => []),
      api.blackboards.list().catch(() => []),
      api.connectors.list().catch(() => []),
      api.connectors.webhookStatus().catch(() => null),
    ]);
    setBots(bList as unknown as BotSpec[]);
    setTemplates(tList as unknown as BotTemplate[]);
    setInbox(iList as unknown as BotHITLInboxItem[]);
    setDlq(dList as unknown as BotDLQEntry[]);
    setBoards(bbList as unknown as Blackboard[]);
    setConnectors(cList as unknown as ConnectorConfig[]);
    setWebhookStatus(whStat as unknown as WebhookRouteStatus | null);
    if (activeBotId) await loadBotScope(activeBotId);
    if (activeBoardId) await loadBoardScope(activeBoardId);
  }, [activeBotId, activeBoardId, loadBoardScope, loadBotScope]);

  useEffect(() => {
    if (!enabled || !hasTransport()) return;
    const timer = setTimeout(() => {
      void reloadAll();
    }, 0);
    const unsubs = [
      api.on('bots.changed', () => void reloadAll()),
      api.on('bots.runUpdated', () => {
        if (activeBotId) void loadBotScope(activeBotId);
      }),
      api.on('bots.inboxChanged', () => void reloadAll()),
      api.on('bots.dlqChanged', () => void reloadAll()),
      api.on('blackboards.changed', () => {
        void reloadAll();
        if (activeBoardId) void loadBoardScope(activeBoardId);
      }),
      api.on('connectors.changed', () => void reloadAll()),
    ];
    return () => {
      clearTimeout(timer);
      for (const u of unsubs) u();
    };
  }, [enabled, reloadAll, activeBotId, activeBoardId, loadBotScope, loadBoardScope]);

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
    reloadAll,
    loadBotScope,
    loadBoardScope,
    createBot: async (bot) => {
      if (!hasTransport()) return null;
      const saved = (await api.bots.create(bot as never)) as unknown as BotSpec;
      await reloadAll();
      return saved;
    },
    updateBot: async (bot) => {
      if (!hasTransport()) return null;
      const saved = (await api.bots.update(bot as never)) as unknown as BotSpec;
      await reloadAll();
      return saved;
    },
    deleteBot: async (id) => {
      if (!hasTransport()) return;
      await api.bots.delete({ id });
      await reloadAll();
    },
    setBotEnabled: async (id, val) => {
      if (!hasTransport()) return;
      await api.bots.setEnabled({ id, enabled: val });
      await reloadAll();
    },
    validateDag: async (dag) => {
      if (!hasTransport()) return { valid: true, issues: [] };
      return (await api.bots.validateDag({
        playbook: dag as never,
      })) as unknown as ValidationResult;
    },
    generateFromPrompt: async (prompt) => {
      if (!hasTransport()) return null;
      return (await api.bots.generateFromPrompt({ prompt })) as unknown as {
        bot: BotSpec;
        validation: ValidationResult;
      };
    },
    triggerManual: async (botId, payload) => {
      if (!hasTransport()) return null;
      const run = (await api.bots.triggerManual({ botId, payload })) as unknown as BotRun | null;
      await loadBotScope(botId);
      return run;
    },
    getRunDetail: async (runId) => {
      if (!hasTransport()) return null;
      return (await api.bots.getRunDetail({ id: runId })) as unknown as BotRunDetail;
    },
    cancelRun: async (runId) => {
      if (!hasTransport()) return;
      await api.bots.cancelRun({ id: runId });
      if (activeBotId) await loadBotScope(activeBotId);
    },
    replayFromStep: async (runId, nodeId) => {
      if (!hasTransport()) return null;
      const run = (await api.bots.replayFromStep({ runId, nodeId })) as unknown as BotRun;
      if (activeBotId) await loadBotScope(activeBotId);
      return run;
    },
    instantiateTemplate: async (templateId, nameOverride) => {
      if (!hasTransport()) return [];
      const res = (await api.bots.instantiateTemplate({
        templateId,
        nameOverride,
      })) as unknown as BotSpec[];
      await reloadAll();
      return res;
    },
    upsertLedger: async (rec) => {
      if (!hasTransport()) return;
      await api.bots.upsertLedger(rec as never);
      await loadBotScope(rec.botId);
    },
    deleteLedger: async (botId, entityKey) => {
      if (!hasTransport()) return;
      await api.bots.deleteLedger({ botId, entityKey });
      await loadBotScope(botId);
    },
    resolveInbox: async (id, resolution) => {
      if (!hasTransport()) return;
      await api.bots.resolveInbox({ id, resolution });
      await reloadAll();
    },
    replayDlq: async (id, payloadOverride) => {
      if (!hasTransport()) return;
      await api.bots.replayDlq({ id, payloadOverride });
      await reloadAll();
    },
    dismissDlq: async (id) => {
      if (!hasTransport()) return;
      await api.bots.dismissDlq({ id });
      await reloadAll();
    },
    createBoard: async (board) => {
      if (!hasTransport()) return null;
      const b = (await api.blackboards.create(board as never)) as unknown as Blackboard;
      await reloadAll();
      return b;
    },
    deleteBoard: async (id) => {
      if (!hasTransport()) return;
      await api.blackboards.delete({ id });
      await reloadAll();
    },
    putBoardEntry: async (input) => {
      if (!hasTransport()) return;
      await api.blackboards.putEntry(input);
      await loadBoardScope(input.boardId);
    },
    releaseBoardLease: async (boardId, key) => {
      if (!hasTransport()) return;
      await api.blackboards.releaseLease({ boardId, key });
      await loadBoardScope(boardId);
    },
    createConnector: async (input) => {
      if (!hasTransport()) return null;
      const c = (await api.connectors.create(input)) as unknown as ConnectorConfig;
      await reloadAll();
      return c;
    },
    deleteConnector: async (id) => {
      if (!hasTransport()) return;
      await api.connectors.delete({ id });
      await reloadAll();
    },
    testConnector: async (id) => {
      if (!hasTransport()) return { ok: false, message: 'offline' };
      return (await api.connectors.test({ id })) as unknown as { ok: boolean; message: string };
    },
    setTunnelBaseUrl: async (url) => {
      if (!hasTransport()) return;
      const st = (await api.connectors.setTunnelBaseUrl({ url })) as unknown as WebhookRouteStatus;
      setWebhookStatus(st);
    },
    rotateWebhookSecret: async (id) => {
      if (!hasTransport()) return null;
      const res = (await api.connectors.rotateWebhookSecret({ id })) as unknown as {
        secret: string;
      };
      await reloadAll();
      return res;
    },
  };
}
