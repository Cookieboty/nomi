import { getDictionary } from './catalog';
import { createTranslatorWith, type Locale, type Translate } from './runtime';

export { DICTIONARIES, getDictionary } from './catalog';
export type { Language, TranslationKey } from './catalog';
export {
  createTranslatorWith,
  format,
  isLocalePref,
  languageForLocale,
  resolveLocale,
  spaceAround,
  type Locale,
  type LocalePref,
  type Translate,
} from './runtime';

export function createTranslator(getLocale: () => Locale): Translate {
  return createTranslatorWith(getDictionary, getLocale);
}
