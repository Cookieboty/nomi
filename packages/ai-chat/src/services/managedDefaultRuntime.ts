import type { ManagedSwitchInput, RuntimeChoiceView } from '../components/ManagedRuntimeDock/types';
import { isInteractiveOnly } from '../utils/cliCaps';

import { api, hasTransport } from './api';
import { getManagedDefaultRuntime, type ManagedBackendDefaultPref } from './chatPrefs';
import { notifyConversationsChanged, type ConversationStore } from './conversationStore';
import { gatewayClientAvailable, gatewayClient, type GatewayState } from './gatewayClient';
import { updateManagedConversationMeta } from './managedMainChat';
import { gatewayStateSnapshot, nomiMainRef, splitRef } from './nomiModel';
import { clampThinkingLevel, thinkingProfileOf } from './thinkingDepth';

const IDLE_PHASES = new Set(['idle', 'completed', 'canceled', 'failed-pre-submit']);

const pendingDefaultApply = new Map<string, { promise: Promise<void>; cancel: () => void }>();

/** 后台为新建会话套用默认托管运行时：若用户在完成前手动切端或立即发送，可取消或等待它收尾 */
export function scheduleManagedDefaultApply(
  convoId: string | undefined,
  store?: Partial<ManagedPrefStore> | null,
): void {
  if (!convoId) return;
  cancelManagedDefaultApply(convoId);
  let cancelled = false;
  const entry = {
    cancel: () => {
      cancelled = true;
    },
    promise: Promise.resolve(),
  };
  entry.promise = (async () => {
    try {
      await store?.flush?.();
      if (cancelled) return;
      await applyManagedDefaultToConversation(convoId, store, { isCancelled: () => cancelled });
    } catch {
      // 后台收尾失败不影响已经打开的新会话：没落盘的内容还在写队列里，下次 flush 再写。
    } finally {
      if (pendingDefaultApply.get(convoId) === entry) {
        pendingDefaultApply.delete(convoId);
      }
    }
  })();
  pendingDefaultApply.set(convoId, entry);
}

/** 用户显式切换执行方式时取消尚未落地的默认运行时后台套用，避免覆盖用户选择 */
export function cancelManagedDefaultApply(convoId: string | undefined): void {
  if (!convoId) return;
  const entry = pendingDefaultApply.get(convoId);
  if (!entry) return;
  entry.cancel();
  pendingDefaultApply.delete(convoId);
}

export function hasPendingManagedDefault(convoId: string | undefined): boolean {
  return Boolean(convoId && pendingDefaultApply.has(convoId));
}

export async function waitPendingManagedDefault(convoId: string | undefined): Promise<void> {
  if (!convoId) return;
  const entry = pendingDefaultApply.get(convoId);
  if (!entry) return;
  await entry.promise.catch(() => undefined);
}

type ManagedPrefStore = Pick<
  ConversationStore,
  'flush' | 'hasMessages' | 'isManaged' | 'refreshManaged'
> &
  Partial<Pick<ConversationStore, 'get' | 'updateMeta'>>;

async function resolveGatewayStateForApiPref(): Promise<GatewayState | null> {
  if (gatewayClientAvailable()) {
    const fresh = await gatewayClient.state().catch(() => null);
    if (fresh && Array.isArray(fresh.providers)) {
      return fresh;
    }
  }
  return gatewayStateSnapshot();
}

function isEnabledGatewayModel(gw: GatewayState, ref: string): boolean {
  const parts = splitRef(ref);
  if (!parts) return false;
  const provider = gw.providers.find((p) => p.id === parts.provider);
  if (!provider || provider.enabled === false) return false;
  const model = provider.models.find((m) => m.id === parts.model);
  return Boolean(model && model.enabled !== false);
}

const PREFERRED_MANAGED_MODES = ['auto', 'acceptEdits', 'ask'] as const;

export function defaultManagedPermissionMode(
  modes: readonly string[] | undefined,
): string | undefined {
  if (!modes?.length) return undefined;
  for (const want of PREFERRED_MANAGED_MODES) {
    if (modes.includes(want)) return want;
  }
  return modes[0];
}

export function buildManagedRuntimeInitFromPref(
  pref: ManagedBackendDefaultPref | undefined,
  choice?: Pick<RuntimeChoiceView, 'permissionModes' | 'hasLocalLogin'>,
  options?: { includePermissionMode?: boolean },
): Partial<Omit<ManagedSwitchInput, 'backend'>> {
  if (!pref) return {};
  const out: Partial<Omit<ManagedSwitchInput, 'backend'>> = {};
  if (pref.source === 'local' || pref.source === 'official' || pref.source === 'thirdParty') {
    if (!(pref.source === 'local' && choice?.hasLocalLogin === false)) {
      out.source = pref.source;
    }
  }
  if (pref.model && pref.model !== 'cli-default' && pref.model !== 'chat-route') {
    out.model = pref.model;
  }
  if (pref.effort && pref.effort !== 'default') {
    out.effort = pref.effort;
  }
  if (
    (!out.source || out.source === 'official') &&
    pref.accountId &&
    pref.accountId !== 'default' &&
    pref.accountId !== 'local' &&
    pref.accountId !== 'thirdParty' &&
    !pref.accountId.startsWith('config-source:')
  ) {
    out.accountId = pref.accountId;
  }
  if (
    options?.includePermissionMode !== false &&
    pref.permissionMode &&
    pref.permissionMode !== 'bypass' &&
    (!choice?.permissionModes?.length || choice.permissionModes.includes(pref.permissionMode))
  ) {
    out.permissionMode = pref.permissionMode;
  }
  return out;
}

export async function applyManagedDefaultToConversation(
  convoId: string | undefined,
  store?: Partial<ManagedPrefStore> | null,
  options?: { isCancelled?: () => boolean },
): Promise<boolean> {
  try {
    if (
      !convoId ||
      options?.isCancelled?.() ||
      !hasTransport() ||
      typeof api.conversations?.runtimeCapabilities !== 'function'
    ) {
      return false;
    }
    if (store?.hasMessages?.(convoId)) {
      return false;
    }
    await store?.flush?.();
    if (options?.isCancelled?.() || store?.hasMessages?.(convoId)) {
      return false;
    }
    const pref = getManagedDefaultRuntime();
    if (!pref) {
      return false;
    }
    const caps = await api.conversations.runtimeCapabilities({ id: convoId });
    if (!caps.supported || options?.isCancelled?.() || store?.hasMessages?.(convoId)) {
      return false;
    }
    let managed = store?.isManaged?.(convoId);
    if (managed === undefined) {
      const snap = await api.conversations.state();
      managed = (snap.managed ?? []).includes(convoId);
    }

    if (pref.backend === 'api') {
      let changed = false;
      if (managed) {
        const st = await api.conversations.runtimeState({ id: convoId });
        if (st.backend !== 'api') {
          if (!IDLE_PHASES.has(st.phase) || st.pendingSwitch || isInteractiveOnly(st.backend)) {
            return false;
          }
          await api.conversations.runtimeSwitch({
            id: convoId,
            backend: 'api',
            confirm: true,
            expectedGeneration: st.generation,
          });
          await store?.refreshManaged?.(convoId);
          changed = true;
        }
      }
      const apiPref = pref.perBackend?.api;
      if (apiPref?.effort) {
        const gw = await resolveGatewayStateForApiPref();
        let targetEffort: string | undefined;
        if (gw) {
          const targetModelRef = nomiMainRef(gw);
          if (targetModelRef && isEnabledGatewayModel(gw, targetModelRef)) {
            const profile = thinkingProfileOf(gw, targetModelRef);
            targetEffort = profile ? clampThinkingLevel(apiPref.effort, profile.levels) : undefined;
          }
        } else {
          targetEffort = apiPref.effort;
        }
        if (targetEffort && !store?.hasMessages?.(convoId)) {
          const existingMeta = store?.get?.(convoId);
          if (!existingMeta || existingMeta.reasoningEffort !== targetEffort) {
            const nowManaged = store?.isManaged?.(convoId) ?? managed;
            if (options?.isCancelled?.() || store?.hasMessages?.(convoId)) return false;
            if (nowManaged && typeof api.conversations?.runtimeUpdateMeta === 'function') {
              await updateManagedConversationMeta(api, convoId, {
                reasoningEffort: targetEffort,
              });
              await store?.refreshManaged?.(convoId);
              notifyConversationsChanged();
              changed = true;
            } else if (typeof store?.updateMeta === 'function') {
              store.updateMeta(convoId, { reasoningEffort: targetEffort });
              notifyConversationsChanged();
              changed = true;
            }
          }
        }
      }
      return changed;
    }

    const choice = (caps.choices as RuntimeChoiceView[]).find((c) => c.id === pref.backend);
    if (!choice || !choice.available) {
      return false;
    }
    const initPayload = buildManagedRuntimeInitFromPref(pref.perBackend?.[pref.backend], choice, {
      includePermissionMode: false,
    });
    const hasInit = Object.keys(initPayload).length > 0;

    if (!managed) {
      if (options?.isCancelled?.() || store?.hasMessages?.(convoId)) {
        return false;
      }
      try {
        await api.conversations.runtimeAdopt({
          id: convoId,
          backend: pref.backend,
          confirm: true,
          ...initPayload,
        });
      } catch (err) {
        if (!hasInit) throw err;
        await api.conversations.runtimeAdopt({
          id: convoId,
          backend: pref.backend,
          confirm: true,
        });
      }
      await store?.refreshManaged?.(convoId);
      return true;
    }

    const st = await api.conversations.runtimeState({ id: convoId });
    if (!IDLE_PHASES.has(st.phase) || st.pendingSwitch) {
      return false;
    }
    if (
      st.backend !== pref.backend &&
      (isInteractiveOnly(st.backend) || isInteractiveOnly(pref.backend))
    ) {
      return false;
    }
    const curModel =
      st.model && st.model !== 'cli-default' && st.model !== 'chat-route' ? st.model : undefined;
    const curEffort = st.effort && st.effort !== 'default' ? st.effort : undefined;
    const curAccount =
      st.source === 'official' && st.accountId && st.accountId !== 'default'
        ? st.accountId
        : undefined;
    const sameBackend = st.backend === pref.backend;
    const sameConfig =
      sameBackend &&
      (!initPayload.source || st.source === initPayload.source) &&
      (initPayload.model ? curModel === initPayload.model : !curModel) &&
      (initPayload.effort ? curEffort === initPayload.effort : !curEffort) &&
      (!initPayload.accountId || curAccount === initPayload.accountId) &&
      (!initPayload.permissionMode || st.permissionMode === initPayload.permissionMode);
    if (sameConfig || options?.isCancelled?.() || store?.hasMessages?.(convoId)) {
      return false;
    }

    const resetPatch = sameBackend
      ? {
          ...(!initPayload.model && curModel ? { model: 'cli-default' } : {}),
          ...(!initPayload.effort && curEffort ? { effort: 'default' } : {}),
        }
      : {};

    try {
      await api.conversations.runtimeSwitch({
        id: convoId,
        backend: pref.backend,
        confirm: true,
        expectedGeneration: st.generation,
        ...resetPatch,
        ...initPayload,
      });
    } catch (err) {
      if (sameBackend || !hasInit) throw err;
      await api.conversations.runtimeSwitch({
        id: convoId,
        backend: pref.backend,
        confirm: true,
        expectedGeneration: st.generation,
      });
    }
    await store?.refreshManaged?.(convoId);
    return true;
  } catch {
    return false;
  }
}
