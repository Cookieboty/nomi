import { useCallback, useMemo, useState, useSyncExternalStore } from 'react';

import {
  getCustomAgents,
  saveCustomAgent,
  subscribeCustomAgents,
  type CustomAgent,
} from '../../../services/customAgents';
import {
  getExternalAgentDrivers,
  saveExternalAgentDriver,
  subscribeExternalAgentDrivers,
  type ExternalAgentDriver,
} from '../../../services/extAgents';
import {
  getHookRules,
  saveHookRule,
  subscribeHookRules,
  type HookRule,
} from '../../../services/hooks';

function isSameJson(a: unknown, b: unknown): boolean {
  return JSON.stringify(a) === JSON.stringify(b);
}

let agentDraftStore: Record<string, CustomAgent> = {};
let driverDraftStore: Record<string, ExternalAgentDriver> = {};
let hookDraftStore: Record<string, HookRule> = {};
let draftRev = 0;
const draftListeners = new Set<() => void>();

function notifyDrafts(): void {
  draftRev += 1;
  for (const fn of draftListeners) fn();
}

function subscribeDrafts(listener: () => void): () => void {
  draftListeners.add(listener);
  return () => draftListeners.delete(listener);
}

function getDraftRev(): number {
  return draftRev;
}

export function resetStudioDraftsForTest(): void {
  agentDraftStore = {};
  driverDraftStore = {};
  hookDraftStore = {};
  notifyDrafts();
}

export interface StudioDraftsController {
  agents: CustomAgent[];
  drivers: ExternalAgentDriver[];
  hooks: HookRule[];
  getAgent: (base: CustomAgent) => CustomAgent;
  isAgentDirty: (id: string) => boolean;
  patchAgent: (id: string, base: CustomAgent, patch: Partial<CustomAgent>) => void;
  saveAgent: (agent: CustomAgent) => Promise<void>;
  discardAgent: (id: string) => void;
  getDriver: (base: ExternalAgentDriver) => ExternalAgentDriver;
  isDriverDirty: (id: string) => boolean;
  patchDriver: (id: string, base: ExternalAgentDriver, patch: Partial<ExternalAgentDriver>) => void;
  saveDriver: (driver: ExternalAgentDriver) => Promise<void>;
  discardDriver: (id: string) => void;
  getHook: (base: HookRule) => HookRule;
  isHookDirty: (id: string) => boolean;
  patchHook: (id: string, base: HookRule, patch: Partial<HookRule>) => void;
  saveHook: (rule: HookRule) => Promise<void>;
  discardHook: (id: string) => void;
  saveAgentAndDriverDrafts: () => Promise<void>;
  discardAgentAndDriverDrafts: () => void;
  saveDirtyHooks: () => Promise<void>;
  discardHookDrafts: () => void;
  dirtyByTab: {
    agents: boolean;
    hooks: boolean;
  };
  dirtyAgentCount: number;
  dirtyHookCount: number;
  totalDirtyCount: number;
  savingAll: boolean;
  saveAllError: string;
  saveAllDrafts: () => Promise<void>;
  discardAllDrafts: () => void;
}

export function useStudioDrafts(): StudioDraftsController {
  const rev = useSyncExternalStore(subscribeDrafts, getDraftRev);
  const agents = useSyncExternalStore(subscribeCustomAgents, getCustomAgents);
  const drivers = useSyncExternalStore(subscribeExternalAgentDrivers, getExternalAgentDrivers);
  const hooks = useSyncExternalStore(subscribeHookRules, getHookRules);

  const [savingAll, setSavingAll] = useState(false);
  const [saveAllError, setSaveAllError] = useState('');

  const dirtyAgentList = useMemo(() => {
    void rev;
    return agents
      .map((base) => ({ base, draft: agentDraftStore[base.id] }))
      .filter(
        (item): item is { base: CustomAgent; draft: CustomAgent } =>
          Boolean(item.draft) && !isSameJson(item.base, item.draft),
      );
  }, [agents, rev]);

  const dirtyDriverList = useMemo(() => {
    void rev;
    return drivers
      .map((base) => ({ base, draft: driverDraftStore[base.id] }))
      .filter(
        (item): item is { base: ExternalAgentDriver; draft: ExternalAgentDriver } =>
          Boolean(item.draft) && !isSameJson(item.base, item.draft),
      );
  }, [drivers, rev]);

  const dirtyHookList = useMemo(() => {
    void rev;
    return hooks
      .map((base) => ({ base, draft: hookDraftStore[base.id] }))
      .filter(
        (item): item is { base: HookRule; draft: HookRule } =>
          Boolean(item.draft) && !isSameJson(item.base, item.draft),
      );
  }, [hooks, rev]);

  const dirtyAgentIds = useMemo(
    () => new Set(dirtyAgentList.map((x) => x.base.id)),
    [dirtyAgentList],
  );
  const dirtyDriverIds = useMemo(
    () => new Set(dirtyDriverList.map((x) => x.base.id)),
    [dirtyDriverList],
  );
  const dirtyHookIds = useMemo(() => new Set(dirtyHookList.map((x) => x.base.id)), [dirtyHookList]);

  const patchAgent = useCallback((id: string, base: CustomAgent, patch: Partial<CustomAgent>) => {
    const next = { ...(agentDraftStore[id] ?? base), ...patch };
    const copy = { ...agentDraftStore };
    if (isSameJson(next, base)) delete copy[id];
    else copy[id] = next;
    agentDraftStore = copy;
    notifyDrafts();
  }, []);

  const discardAgent = useCallback((id: string) => {
    if (!(id in agentDraftStore)) return;
    const copy = { ...agentDraftStore };
    delete copy[id];
    agentDraftStore = copy;
    notifyDrafts();
  }, []);

  const saveAgent = useCallback(
    async (agent: CustomAgent) => {
      await saveCustomAgent(agent);
      discardAgent(agent.id);
    },
    [discardAgent],
  );

  const patchDriver = useCallback(
    (id: string, base: ExternalAgentDriver, patch: Partial<ExternalAgentDriver>) => {
      const next = { ...(driverDraftStore[id] ?? base), ...patch };
      const copy = { ...driverDraftStore };
      if (isSameJson(next, base)) delete copy[id];
      else copy[id] = next;
      driverDraftStore = copy;
      notifyDrafts();
    },
    [],
  );

  const discardDriver = useCallback((id: string) => {
    if (!(id in driverDraftStore)) return;
    const copy = { ...driverDraftStore };
    delete copy[id];
    driverDraftStore = copy;
    notifyDrafts();
  }, []);

  const saveDriver = useCallback(
    async (driver: ExternalAgentDriver) => {
      await saveExternalAgentDriver(driver);
      discardDriver(driver.id);
    },
    [discardDriver],
  );

  const patchHook = useCallback((id: string, base: HookRule, patch: Partial<HookRule>) => {
    const next = { ...(hookDraftStore[id] ?? base), ...patch };
    const copy = { ...hookDraftStore };
    if (isSameJson(next, base)) delete copy[id];
    else copy[id] = next;
    hookDraftStore = copy;
    notifyDrafts();
  }, []);

  const discardHook = useCallback((id: string) => {
    if (!(id in hookDraftStore)) return;
    const copy = { ...hookDraftStore };
    delete copy[id];
    hookDraftStore = copy;
    notifyDrafts();
  }, []);

  const saveHook = useCallback(
    async (rule: HookRule) => {
      await saveHookRule(rule);
      discardHook(rule.id);
    },
    [discardHook],
  );

  const saveAgentAndDriverDrafts = useCallback(async () => {
    setSavingAll(true);
    setSaveAllError('');
    try {
      for (const item of dirtyAgentList) await saveAgent(item.draft);
      for (const item of dirtyDriverList) await saveDriver(item.draft);
    } catch (err) {
      setSaveAllError(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingAll(false);
    }
  }, [dirtyAgentList, dirtyDriverList, saveAgent, saveDriver]);

  const discardAgentAndDriverDrafts = useCallback(() => {
    setSaveAllError('');
    agentDraftStore = {};
    driverDraftStore = {};
    notifyDrafts();
  }, []);

  const saveDirtyHooks = useCallback(async () => {
    setSavingAll(true);
    setSaveAllError('');
    try {
      for (const item of dirtyHookList) {
        await saveHook(item.draft);
      }
    } catch (err) {
      setSaveAllError(err instanceof Error ? err.message : String(err));
      throw err;
    } finally {
      setSavingAll(false);
    }
  }, [dirtyHookList, saveHook]);

  const discardHookDrafts = useCallback(() => {
    setSaveAllError('');
    hookDraftStore = {};
    notifyDrafts();
  }, []);

  const saveAllDrafts = useCallback(async () => {
    setSavingAll(true);
    setSaveAllError('');
    try {
      for (const item of dirtyAgentList) await saveAgent(item.draft);
      for (const item of dirtyDriverList) await saveDriver(item.draft);
      for (const item of dirtyHookList) await saveHook(item.draft);
    } catch (err) {
      setSaveAllError(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingAll(false);
    }
  }, [dirtyAgentList, dirtyDriverList, dirtyHookList, saveAgent, saveDriver, saveHook]);

  const discardAllDrafts = useCallback(() => {
    setSaveAllError('');
    agentDraftStore = {};
    driverDraftStore = {};
    hookDraftStore = {};
    notifyDrafts();
  }, []);

  const dirtyAgentCount = dirtyAgentList.length + dirtyDriverList.length;
  const dirtyHookCount = dirtyHookList.length;
  const totalDirtyCount = dirtyAgentCount + dirtyHookCount;

  return {
    agents,
    drivers,
    hooks,
    getAgent: (base) => {
      void rev;
      return agentDraftStore[base.id] ?? base;
    },
    isAgentDirty: (id) => dirtyAgentIds.has(id),
    patchAgent,
    saveAgent,
    discardAgent,
    getDriver: (base) => {
      void rev;
      return driverDraftStore[base.id] ?? base;
    },
    isDriverDirty: (id) => dirtyDriverIds.has(id),
    patchDriver,
    saveDriver,
    discardDriver,
    getHook: (base) => {
      void rev;
      return hookDraftStore[base.id] ?? base;
    },
    isHookDirty: (id) => dirtyHookIds.has(id),
    patchHook,
    saveHook,
    discardHook,
    saveAgentAndDriverDrafts,
    discardAgentAndDriverDrafts,
    saveDirtyHooks,
    discardHookDrafts,
    dirtyByTab: {
      agents: dirtyAgentCount > 0,
      hooks: dirtyHookCount > 0,
    },
    dirtyAgentCount,
    dirtyHookCount,
    totalDirtyCount,
    savingAll,
    saveAllError,
    saveAllDrafts,
    discardAllDrafts,
  };
}
