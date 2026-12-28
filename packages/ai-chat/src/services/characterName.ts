/**
 * 当前角色名（docs/character-pack/CONTRACT.md、docs/BRAND.md）：界面里指桌面上那个角色的地方
 * 用它，不写死官方角色名；产品名用 `@nomi-ai/types` 的 `brand.appName`。
 *
 * 来源是内核的人设（契约 `persona.get` / `persona.changed`，已按界面语言取好），跟着角色包与语言变化。
 * 零内置角色态下 `characterId === 'none'`：返回通用称呼「桌面角色」，`hasInstalledCharacter()` 为 false。
 */
import { pronounForms } from '@nomi-ai/character-contract';
import { getLocale, t } from '@nomi-ai/ui';
import { useSyncExternalStore } from 'react';

import { api, hasTransport } from './api';

interface Names {
  characterId: string;
  full: string;
  short: string;
  /** 角色包给的代词（当前界面语言）；空时用通用的「它」/ it */
  pronoun: string;
}

let names: Names = { characterId: 'none', full: '', short: '', pronoun: '' };
let started = false;
const subs = new Set<() => void>();

const str = (v: unknown): string => (typeof v === 'string' ? v.trim() : '');

function set(
  p:
    | { characterId?: unknown; displayName?: unknown; shortName?: unknown; pronoun?: unknown }
    | undefined,
): void {
  const characterId = str(p?.characterId) || 'none';
  const full = characterId === 'none' ? '' : str(p?.displayName);
  const short = characterId === 'none' ? '' : str(p?.shortName) || full;
  const pronoun = characterId === 'none' ? '' : str(p?.pronoun);
  if (
    characterId === names.characterId &&
    full === names.full &&
    short === names.short &&
    pronoun === names.pronoun
  ) {
    return;
  }
  names = { characterId, full, short, pronoun };
  subs.forEach((f) => f());
}

function start(): void {
  if (started) return;
  started = true;
  if (!hasTransport()) return;
  api.persona
    .get()
    .then((p) => set(p))
    .catch(() => undefined);
  const off = api.on('persona.changed', (p) => set(p));
  import.meta.hot?.dispose(off);
}

/** 是否已安装并激活了桌面角色包（无角色态下返回 false） */
export function hasInstalledCharacter(): boolean {
  start();
  return names.characterId !== '' && names.characterId !== 'none';
}

/** React 组件用：订阅是否安装了桌面角色包 */
export function useHasCharacter(): boolean {
  start();
  const cur = useSyncExternalStore(
    (fn) => {
      subs.add(fn);
      return () => {
        subs.delete(fn);
      };
    },
    () => names,
  );
  return cur.characterId !== '' && cur.characterId !== 'none';
}

/** 当前角色的简称（当前界面语言）；拿不到或无角色时为通用称呼 */
export function characterName(): string {
  start();
  return names.short || t('ui.mascot-theme.the-mascot');
}

/** 当前角色的全名（第一次提到时用）；拿不到或无角色时为通用称呼 */
export function characterFullName(): string {
  start();
  return names.full || t('ui.mascot-theme.the-mascot');
}

/**
 * 指代当前角色的代词，放进句子用：`object` 宾格，`possessive` 所有格。
 */
export function characterPronoun(form: 'object' | 'possessive'): string {
  start();
  return pronounForms(getLocale(), names.pronoun || t('ui.mascot-theme.the-mascot-pronoun'))[form];
}

/** React 组件用：角色名变化（换角色包、换语言）时重新渲染；返回简称 */
export function useCharacterName(): string {
  start();
  useSyncExternalStore(
    (fn) => {
      subs.add(fn);
      return () => {
        subs.delete(fn);
      };
    },
    () => names,
  );
  return characterName();
}

/** 测试用：直接设定角色名与代词 */
export function setCharacterNameForTest(
  short: string,
  full: string = short,
  pronoun = '',
  characterId?: string,
): void {
  const id = characterId ?? (short ? 'test' : 'none');
  names = {
    characterId: id,
    full: id === 'none' ? '' : full,
    short: id === 'none' ? '' : short,
    pronoun,
  };
  subs.forEach((f) => f());
}
