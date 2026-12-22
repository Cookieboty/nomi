import { codingProcedures } from '@nomi-ai/contract/app';

import type { ManagedRuntimeView } from '../components/ManagedRuntimeDock/types';
import type { ConvMessage } from '../types/conversation';

import { api } from './api';
import { splitFileAttachments } from './fileAttachments';
import type { HarnessTabMeta } from './harnessClient';
import { splitRef } from './nomiModel';

type Target = Parameters<typeof api.cliAccount.suggestPrompt>[0] extends infer I
  ? Omit<I, 'user' | 'assistant'>
  : never;

type Tab = Pick<
  HarnessTabMeta,
  'backend' | 'source' | 'accountId' | 'modelOverride' | 'lastServedRef'
>;
type View = Pick<ManagedRuntimeView, 'managed' | 'backend' | 'source' | 'accountId' | 'model'>;

/** 标签和托管对话都按实际来源分流，官方账号缺失时绝不转交给 API。 */
export function suggestionTarget(tab: Tab | null, view?: View | null): Target | null {
  if (!tab && !view) return null;
  if (!tab && (!view?.managed || view.backend === 'api')) {
    if (view?.managed && view.backend === 'api' && view.model) {
      const model = splitRef(view.model);
      if (model && model.provider.trim() && model.model.trim()) {
        return {
          kind: 'api',
          source: 'gateway',
          provider: model.provider,
          model: model.model,
        };
      }
    }
    return { kind: 'api', source: 'gateway' };
  }
  const runtime = tab ?? view!;
  const source = runtime.source;
  if (source === 'thirdParty') {
    const ref = tab ? tab.modelOverride || tab.lastServedRef : view?.model;
    const model = ref && splitRef(ref);
    return model && model.provider.trim() && model.model.trim()
      ? { kind: 'api', source: 'gateway', provider: model.provider, model: model.model }
      : null;
  }
  const kind = codingProcedures['cliAccount.suggestPrompt'].input.shape.kind.safeParse(
    runtime.backend,
  );
  if (
    !kind.success ||
    kind.data === 'api' ||
    !(source === 'official' || source === 'local' || (!source && tab))
  ) {
    return null;
  }
  return {
    kind: kind.data,
    source: source === 'local' ? 'local' : 'official',
    accountId: source === 'local' ? undefined : runtime.accountId || undefined,
  };
}

export function cleanSuggestion(raw: string): string | null {
  const text = raw
    .trim()
    .replace(/^["“](.+)["”]$/, '$1')
    .trim();
  if (
    text.length < 2 ||
    text.length > 80 ||
    /[\r\n`*<>…[\]{}]|\.\.\.|https?:\/\/|[，、：,:]$/i.test(text) ||
    /^(?:[$/@#>-]|\d+[.)]|sudo\b|(?:git|npm|pnpm|curl|rm)\s)/i.test(text) ||
    /^(?:(?:我|可以|确认|好的?[，,]?\s*)?(?:同意|批准|授权|允许)|(?:I\s+)?(?:approve|allow|agree|authorize|yes)\b)/i.test(
      text,
    ) ||
    /^(?:none\b|null\b|n\/a\b|无$|建议[:：]|助手[:：]|用户[:：]|assistant:|user:|I (?:can|will)\b|我(?:可以|会|将))/i.test(
      text,
    )
  )
    return null;
  return text;
}

function excerpt(s: string, limit: number) {
  const text = splitFileAttachments(s).text.trim();
  if (text.length <= limit) return text;
  return text.slice(0, limit / 2 - 2) + '…' + text.slice(-limit / 2);
}

/** 全部预测请求统一走 Go 内核 cliAccount.suggestPrompt，由内核负责脱敏、限流与清洗。 */
export async function generatePromptSuggestion(
  target: Target,
  request: ConvMessage,
  reply: ConvMessage,
  signal?: AbortSignal,
): Promise<string | null> {
  const breaks = reply.textBreaks;
  const user = excerpt(request.text, 1000);
  const assistant = excerpt(reply.text.slice(breaks?.[breaks.length - 1] ?? 0), 2400);
  if (!user || !assistant || user.startsWith('/')) return null;
  const raw = await api.cliAccount.suggestPrompt({ ...target, user, assistant }, { signal });
  const text = cleanSuggestion(raw);
  return text && text !== user && text !== assistant ? text : null;
}
