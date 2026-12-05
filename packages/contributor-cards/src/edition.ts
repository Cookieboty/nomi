import editionJson from './edition.json' with { type: 'json' };
import { emptyEdition, sanitizeEdition } from './render';
import type { CardEdition } from './types';

export const bundledEdition: CardEdition = sanitizeEdition(editionJson) ?? emptyEdition();
