# Character Pack Contract (v1)

Freeze list for a character pack shipped inside a `.nomiplugin` package (or an optional OEM
`CHARACTER_PACK` build). Clip / action / file **names** stay stable unless the contract bumps.

The main Nomi repository ships **no built-in character** (Zero-Character Core). The official
character `Nomi·诺米` is distributed as the standalone plugin `com.nomi.character.nomi` from
`nomi-agents/nomi-characters`.

Plugin authoring and import steps: [`REPLACING.md`](./REPLACING.md).
Architecture overview: [`../design/character-plugin-decoupling.md`](../design/character-plugin-decoupling.md).

## Source of truth

The contract lives in the [`@nomi-ai/character-contract`](../../packages/character-contract/README.md) package:

| File                                                                 | Content                                                                                           |
| -------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------- |
| [`contract.json`](../../packages/character-contract/contract.json)   | Machine-readable contract (modes, clip / action ids, hitbox ids, semantic vocabulary, file names) |
| [`voice-ids.json`](../../packages/character-contract/voice-ids.json) | Stable voice clip ids ⇄ legacy i18n keys                                                          |
| `src/schemas.ts`                                                     | zod schemas + types for `manifest.json`, `persona.json`, `mapping.json`, `locales/*.json`         |
| `validatePack()` / `validatePackDir()` (`/node`)                     | Structured errors / warnings + normalized pack                                                    |
| `migrate*()`                                                         | Pure migrations (`skirt → hem`, legacy voice keys, legacy `copy/` / `persona/` / `layout/` files) |

Packs contain **data only** — no code. Engines are app-side plugins selected by `assets.mode`.

## Pack layout

```text
my-character.pack/
  manifest.json        id, contractVersion, assets.mode, capabilities, layout
  persona.json         displayName, shortName?, pronoun?, systemPromptIdentity, addressUser?, greetings[], tips?
  mapping.json         semantic emotion / activity / gesture → engine resource ids (optional)
  locales/zh.json      character copy: lines, wakePhrase, persona overrides
  locales/en.json
  rive/ sprite/ static/ (static supports .webp, .png, .svg; optional alongside rive/sprite)
  voice/<locale>/manifest.json + {id}.mp3 (optional)
  onboarding/{welcome,profile,provider,privacy}.webp (optional)
  CREDITS.md / LICENSE
```

`manifest.credits` (`{ author, license, source }`, optional) feeds the bundled model list and the
licence check; the official pack must carry an allow-listed licence.

## manifest.json

| Field                 | Required | Notes                                                                                               |
| --------------------- | -------- | --------------------------------------------------------------------------------------------------- |
| `schema`              | yes      | `1`                                                                                                 |
| `id`                  | yes      | lowercase letters, digits, `-`, `_` (≤ 64)                                                          |
| `contractVersion`     | yes\*    | integer; packs newer than the app's `CHARACTER_CONTRACT_VERSION` are rejected                       |
| `assets.mode`         | yes\*    | `rive` (default) / `sprite` / `static`                                                              |
| `assets.*`            | no       | relative paths inside the pack (`rive`, `sprite`, `static`, `voice`, `onboarding`)                  |
| `capabilities`        | no       | `riveMotions`, `spriteActions`, `expressions`, `voiceClipIds`, `lipSync`, `blink`; runtime degrades |
| `layout.window`       | no       | `{ width, height }` in px                                                                           |
| `layout.hitboxes`     | no       | `{ head \| face \| body \| hand \| hem: { top, bottom, left, right } }`, ratios of the box          |
| `layout.bubbleAnchor` | no       | `{ x, y }`, ratios of the box                                                                       |
| `rive`                | no       | `{ artboard, stateMachine }` overrides                                                              |
| `catalog`             | no       | model-list entry: `displayName`, `description`, `author`, `tags`, `version`, `lastUpdated`          |

\* Filled in by migration for legacy packs: `contractVersion` from `engines.nomiPack` (else `1`),
top-level `mode` moves to `assets.mode`, `layout/hitboxes.json` (`{ regions, bubbleAnchor }`)
merges into `manifest.layout`.

## persona.json

The single source of the character's identity (system prompt identity, greetings).
Product name / appId stay in the host brand and are never taken from the pack.

```json
{
  "displayName": "Nomi·诺米",
  "shortName": "Nomi",
  "pronoun": "她",
  "systemPromptIdentity": "你是 Nomi（诺米），住在用户桌面上的 AI 伙伴。",
  "addressUser": "你",
  "greetings": ["你好呀，今天想聊点什么？"],
  "tips": ["记得多喝水。"]
}
```

`displayName`, `systemPromptIdentity` and `greetings` are required (`greetings` may be empty —
validation warns). `displayName` is the full name, used where the UI first names the character
(「你好，我是 Nomi·诺米」); `shortName` (optional, defaults to `displayName`) is used for later
mentions (「显示 Nomi」「Nomi 大小」). A locale override that sets `displayName` without
`shortName` uses that `displayName` as its short name too. Per-language overrides go in `locales/<lang>.json` → `persona`.
`pronoun` (optional) is how the UI refers to the character in a sentence (「点她的『AI 对话』」,
"click her “AI chat”"). Give it per language — Chinese in `persona.json`, English in
`locales/en.json` → `persona.pronoun` as the subject form (`she` / `he` / `it` / `they`; the UI
derives her / him / its / their). A language without its own value gets the neutral 「它」/ `it`;
the Chinese value is never reused for English. The official pack uses 「她」/ `she`.
Legacy packs without `persona.json` are migrated from `copy/<lang>.json` and
`persona/system-prompt.md` (first non-empty line), with a warning.

## mapping.json

AI and character only exchange **semantic** events (`emotion(name, weight)`, `activity(name)`,
`gesture(name)`); the pack maps them to its own resources. `emotions` point at expressions,
`activities` and `gestures` at motions. Values are one resource id or a list (runtime picks one).
Names outside the vocabulary and names the pack does not map are ignored. A pack **without**
`mapping.json` gets the engine default mapping (the same as the official pack,
[`characters/nomi/mapping.json`](../../characters/nomi/mapping.json)); a pack with one gets exactly
what it maps.

```json
{
  "emotions": { "happy": "smile_02", "sad": ["tears", "sigh"] },
  "activities": { "thinking": "think", "toolRunning": "typing_loop" },
  "gestures": { "wave": "wave", "thumbsUp": "thumbs_up" }
}
```

Vocabulary (`contract.json` → `mapping`, typed as `SEMANTIC_*` in `@nomi-ai/character-contract`):

| Section      | Names                                                                                                                                                                                                                                                                                                                                                                                                                         |
| ------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `emotions`   | `neutral` `happy` `sad` `angry` `surprised` `relaxed` `shy` `confused` `sleepy`                                                                                                                                                                                                                                                                                                                                               |
| `activities` | `idle` `thinking` `toolRunning` (`idle` ends the held pose and needs no mapping)                                                                                                                                                                                                                                                                                                                                              |
| `gestures`   | `wave` `greet` `nod` `shakeHead` `bow` `salute` `pray` `okHand` `think` `explain` `eureka` `puzzled` `listen` `lookAround` `lookLeftRight` `peek` `heart` `blowKiss` `shy` `coverFace` `apologize` `surprise` `startle` `sigh` `smug` `aggrieved` `tears` `angry` `coldSweat` `daze` `cheer` `thumbsUp` `peace` `celebrate` `clap` `hop` `wink` `tongue` `cute` `reachOut` `work` `yawn` `stretch` `goodnight` `hum` `random` |

`random` as a target is reserved for the engine (pick a random gesture). Unknown names and targets
not declared in `capabilities` (`expressions` for emotions, `riveMotions` / `spriteActions` for the
rest) produce warnings, not errors.

A pack without `mapping.json` gets the engine default mapping (`DEFAULT_AVATAR_MAPPING` in
`@nomi-ai/avatar-runtime`); a pack with one gets exactly what it maps.

## locales/

Character copy (lines, prompts, voice subtitles) **belongs to the pack**, not the app's
global i18n catalog. Primary locale `zh`; `zh` and `en` are both recommended.

```json
{
  "persona": { "displayName": "Nomi", "systemPromptIdentity": "You are Nomi, …" },
  "wakePhrase": "Hi, Nomi",
  "lines": { "greet-hello": "Hi, I'm Nomi!", "tip-ask-me-anything": "Ask me anything." }
}
```

`lines` keys are stable voice clip ids (legacy i18n keys resolve via `voice-ids.json`). The mascot's
tips and greetings (`packages/renderer/src/mascot/tips.ts` lists which ids it uses) are read from
here; a pack without a line stays silent there instead of falling back to another character.
`pnpm check:i18n` checks that every pack under `characters/` has the same lines (and persona
identity fields) in `zh` and `en`. At run time lines fall back to the primary locale. Validation warns when a non-primary locale misses keys
present in `zh`. Legacy `copy/<lang>.json` (`displayName`, `wakePhrase`, `systemPromptIdentity`)
is migrated with a warning.

## Modes

| `manifest.assets.mode` | Required assets                   | Notes                                                                                                       |
| ---------------------- | --------------------------------- | ----------------------------------------------------------------------------------------------------------- |
| `rive` (default)       | `rive/character.riv`              | Primary animated path; optional `static/character.{svg,webp,png}` recommended for default low-resource mode |
| `sprite`               | `sprite/` layered rig             | May be primary or fallback                                                                                  |
| `static`               | `static/character.{webp,png,svg}` | No `.riv`, no 43 actions required                                                                           |

## Rive

| Field         | Default              | Override                     |
| ------------- | -------------------- | ---------------------------- |
| Artboard      | file default (`""`)  | `manifest.rive.artboard`     |
| State machine | file default (`""`)  | `manifest.rive.stateMachine` |
| File          | `rive/character.riv` | `manifest.assets.rive`       |

Native motion clip names: see `contract.json` → `rive.nativeMotions`.
Missing clips may be listed under `manifest.capabilities.riveMotions` omissions;
runtime skips unknown ids.

## Sprite (43 actions)

When sprite is provided (or mode is `sprite`), action ids in
`contract.json` → `sprite.actionIds` must exist (or be declared missing).

## Voice

Clip ids are **stable name-agnostic ids** (see [`voice-ids.json`](../../packages/character-contract/voice-ids.json)).
Manifest entries use `id` + `i18nKey`; file name = `{id}.mp3`.
Legacy i18n-key aliases resolve for **one release** (`resolveVoiceClipId()` / `contract.voice.legacyKeyAlias`).

Required locale for official pack: `zh` (see `voice.requiredClipIds`; `validatePack(…, { requireCompleteVoice: true })`).

## Onboarding (optional)

Optional files under pack `onboarding/` (`welcome.webp`, `profile.webp`, `provider.webp`,
`privacy.webp`). Missing onboarding illustrations no longer fail validation; they are only checked
with warnings when `assets.onboarding` is explicitly declared or any file exists in `onboarding/`.

## Hitboxes

Ids: `head` / `face` / `body` / `hand` / `hem` (lower garment; formerly `skirt`).
Declared in `manifest.layout.hitboxes` (ratios of the character box) + optional `layout.bubbleAnchor`.
Without hitboxes the renderer classifies touches with its geometry heuristic (the official
`characters/nomi` pack declares none).
Legacy `layout/hitboxes.json` is still read and merged; packs that still ship `skirt` are
normalized to `hem` on load (`migrateHitboxIds()`).

## Remote assets

`assets.remote` lists asset kinds that are not shipped with the app and are downloaded on demand
(currently `"rive"`). A declared remote asset may be missing from the pack directory; the
normalized pack reports it in `assets.remote`.

## Loading

Build time: by default the app performs a **Zero-Character build** (`virtual:character-pack` and
`virtual:character-static-art` export `null`). OEM builds may pass `CHARACTER_PACK=<dir>` to embed
one pack at build time (`scripts/character/vite-plugin.mjs`).

Run time (`CharacterService`): resolves candidates in order:

1. `userData/character-pack` (developer local override)
2. Enabled `.nomiplugin` plugins contributing `contributes.characters` (selected by `settings.mascot.activeCharacter`; first installed character auto-activates when none is active)
3. `resources/character-pack` / optional OEM built-in pack
4. `source: "none"` (no active character; UI adapts cleanly)

Every candidate goes through `validatePack`; invalid packs are skipped (logged). Overlays and plugin
packs are validated with `lenient: true`. Active assets are served via `character-pack://pack/…` and
the views subscribe to `character.packChanged` for zero-restart switching. See [`REPLACING.md`](./REPLACING.md).

## Out of pack

`appId`, product name, update channel, UI copy (global i18n catalog).
Character plugins may additionally bundle companion `backgrounds/` and `themes/` via `.nomiplugin` `contributes`.

## Attribution

Ship `CREDITS.md` / `LICENSE*` inside the pack; they travel with it into the build output.
In-repository packs are covered by `assets-licenses.json` (`pnpm check:licenses`).
